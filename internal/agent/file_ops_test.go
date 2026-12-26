package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/model"
)

type capturedFrame struct {
	frameType byte
	sessionID uint32
	payload   []byte
}

type testFrameCollector struct {
	mu     sync.Mutex
	frames []capturedFrame
	ch     chan capturedFrame
}

func newTestFrameCollector() *testFrameCollector {
	return &testFrameCollector{
		ch: make(chan capturedFrame, 256),
	}
}

func (c *testFrameCollector) send(_ context.Context, frameType byte, sessionID uint32, payload []byte) error {
	cp := append([]byte(nil), payload...)
	f := capturedFrame{frameType: frameType, sessionID: sessionID, payload: cp}
	c.mu.Lock()
	c.frames = append(c.frames, f)
	c.mu.Unlock()
	c.ch <- f
	return nil
}

func (c *testFrameCollector) next(t *testing.T) capturedFrame {
	t.Helper()
	select {
	case f := <-c.ch:
		return f
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for emitted frame")
		return capturedFrame{}
	}
}

func TestFileOpsListAndStat(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".secret"), []byte("hidden"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("alpha.txt", filepath.Join(dir, "link-alpha")); err != nil {
		t.Fatal(err)
	}

	fc := newTestFrameCollector()
	eng := newFileOpsEngine(func() string { return dir }, fc.send)

	// List without hidden
	reqBytes, _ := json.Marshal(model.FileListReq{Path: "", ShowHidden: false})
	eng.HandleFrame(model.FrameFileListReq, 10, reqBytes)
	f := fc.next(t)
	if f.frameType != model.FrameFileListResp || f.sessionID != 10 {
		t.Fatalf("unexpected list response frame: %+v", f)
	}
	var listResp model.FileListResp
	if err := json.Unmarshal(f.payload, &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Error != "" || listResp.Path != dir || listResp.Home != dir {
		t.Fatalf("unexpected list metadata: %+v", listResp)
	}
	if len(listResp.Entries) != 3 {
		t.Fatalf("expected 3 visible entries (subdir, alpha.txt, link-alpha), got %d: %+v", len(listResp.Entries), listResp.Entries)
	}
	if listResp.Entries[0].Name != "subdir" || listResp.Entries[0].Type != "dir" {
		t.Fatalf("expected directory sorted first, got %+v", listResp.Entries[0])
	}
	foundLink := false
	for _, e := range listResp.Entries {
		if e.Name == "link-alpha" {
			foundLink = true
			if e.Type != "symlink" || e.LinkTarget != "alpha.txt" {
				t.Fatalf("expected symlink metadata, got %+v", e)
			}
		}
	}
	if !foundLink {
		t.Fatalf("missing symlink entry in %+v", listResp.Entries)
	}

	// List with hidden enabled
	reqHidden, _ := json.Marshal(model.FileListReq{Path: dir, ShowHidden: true})
	eng.HandleFrame(model.FrameFileListReq, 11, reqHidden)
	fh := fc.next(t)
	var hiddenResp model.FileListResp
	_ = json.Unmarshal(fh.payload, &hiddenResp)
	if len(hiddenResp.Entries) != 4 {
		t.Fatalf("expected 4 entries with hidden shown, got %d", len(hiddenResp.Entries))
	}

	// Stat symlink
	statReq, _ := json.Marshal(model.FileStatReq{Path: filepath.Join(dir, "link-alpha")})
	eng.HandleFrame(model.FrameFileStatReq, 12, statReq)
	fs := fc.next(t)
	var statResp model.FileStatResp
	_ = json.Unmarshal(fs.payload, &statResp)
	if statResp.Entry == nil || statResp.Entry.Type != "symlink" || filepath.Base(statResp.RealPath) != "alpha.txt" {
		t.Fatalf("unexpected stat response: %+v", statResp)
	}
}

func TestFileOpsListTruncation(t *testing.T) {
	dir := t.TempDir()
	// Create 5010 empty files to trigger the 5000-entry bounded ReadDir cap
	for i := 0; i < 5010; i++ {
		name := filepath.Join(dir, fmt.Sprintf("f-%04d", i))
		f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}

	fc := newTestFrameCollector()
	eng := newFileOpsEngine(func() string { return dir }, fc.send)
	reqBytes, _ := json.Marshal(model.FileListReq{Path: dir, ShowHidden: false})
	eng.HandleFrame(model.FrameFileListReq, 21, reqBytes)

	f := fc.next(t)
	var resp model.FileListResp
	if err := json.Unmarshal(f.payload, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Truncated || len(resp.Entries) != fileListMaxEntries {
		t.Fatalf("expected truncated=true and %d entries, got truncated=%v len=%d", fileListMaxEntries, resp.Truncated, len(resp.Entries))
	}
}

func TestFileOpsDownloadMultiChunkAndRejectDir(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "adir")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	// 640 KiB (> 512 KiB initial 16*32 KiB window) to verify FrameFileAck replenishment
	payload := make([]byte, 640*1024+123)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(filePath, payload, 0644); err != nil {
		t.Fatal(err)
	}

	fc := newTestFrameCollector()
	eng := newFileOpsEngine(func() string { return dir }, fc.send)

	// 1. Reject directory download
	openDirReq, _ := json.Marshal(model.FileOpenReq{Op: "download", Path: subDir})
	eng.HandleFrame(model.FrameFileOpen, 31, openDirReq)
	ackDir := fc.next(t)
	var ack model.FileOpenAck
	_ = json.Unmarshal(ackDir.payload, &ack)
	if ack.OK || ack.ErrCode != "not_regular_file" {
		t.Fatalf("expected not_regular_file error for directory, got %+v", ack)
	}

	// 2. Download >512 KiB regular file
	openFileReq, _ := json.Marshal(model.FileOpenReq{Op: "download", Path: filePath})
	eng.HandleFrame(model.FrameFileOpen, 32, openFileReq)

	ackFrame := fc.next(t)
	if ackFrame.frameType != model.FrameFileOpenAck {
		t.Fatalf("expected OpenAck, got %x", ackFrame.frameType)
	}
	var openAck model.FileOpenAck
	_ = json.Unmarshal(ackFrame.payload, &openAck)
	if !openAck.OK || openAck.Size != int64(len(payload)) || openAck.Name != "big.bin" {
		t.Fatalf("unexpected openAck: %+v", openAck)
	}

	var got bytes.Buffer
	var chunksSinceAck uint32
	for {
		fr := fc.next(t)
		switch fr.frameType {
		case model.FrameFileData:
			if len(fr.payload) > model.TunnelDataChunkSize {
				t.Fatalf("chunk size %d exceeds max %d", len(fr.payload), model.TunnelDataChunkSize)
			}
			got.Write(fr.payload)
			chunksSinceAck++
			if chunksSinceAck >= 4 {
				eng.HandleFrame(model.FrameFileAck, 32, model.EncodeUint32(chunksSinceAck))
				chunksSinceAck = 0
			}
		case model.FrameFileEOF:
			total, ok := model.DecodeUint64(fr.payload)
			if !ok || int(total) != len(payload) {
				t.Fatalf("EOF mismatch: total=%d ok=%v", total, ok)
			}
		case model.FrameFileClose:
			var cl model.FileCloseMsg
			_ = json.Unmarshal(fr.payload, &cl)
			if !cl.OK {
				t.Fatalf("expected clean close, got %+v", cl)
			}
			if !bytes.Equal(got.Bytes(), payload) {
				t.Fatalf("downloaded bytes differ from source (got=%d want=%d)", got.Len(), len(payload))
			}
			return
		default:
			t.Fatalf("unexpected frame type %x", fr.frameType)
		}
	}
}

func TestFileOpsUploadOverwriteCancelAndTraversal(t *testing.T) {
	dir := t.TempDir()
	existingPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(existingPath, []byte(`{"orig":true}`), 0644); err != nil {
		t.Fatal(err)
	}

	fc := newTestFrameCollector()
	eng := newFileOpsEngine(func() string { return dir }, fc.send)

	// 1. Upload with overwrite=false must reject existing file immediately
	noOverwriteReq, _ := json.Marshal(model.FileOpenReq{Op: "upload", Path: existingPath, Overwrite: false, Size: 5})
	eng.HandleFrame(model.FrameFileOpen, 41, noOverwriteReq)
	var ack1 model.FileOpenAck
	_ = json.Unmarshal(fc.next(t).payload, &ack1)
	if ack1.OK || ack1.ErrCode != "already_exists" {
		t.Fatalf("expected already_exists, got %+v", ack1)
	}

	// 2. Upload empty 0-byte file
	emptyPath := filepath.Join(dir, "empty.txt")
	emptyReq, _ := json.Marshal(model.FileOpenReq{Op: "upload", Path: emptyPath, Overwrite: false, Size: 0})
	eng.HandleFrame(model.FrameFileOpen, 42, emptyReq)
	var ackEmpty model.FileOpenAck
	_ = json.Unmarshal(fc.next(t).payload, &ackEmpty)
	if !ackEmpty.OK {
		t.Fatalf("expected empty upload open ok, got %+v", ackEmpty)
	}
	eng.HandleFrame(model.FrameFileEOF, 42, model.EncodeUint64(0))
	var closeEmpty model.FileCloseMsg
	_ = json.Unmarshal(fc.next(t).payload, &closeEmpty)
	if !closeEmpty.OK {
		t.Fatalf("expected empty upload commit ok, got %+v", closeEmpty)
	}
	bEmpty, err := os.ReadFile(emptyPath)
	if err != nil || len(bEmpty) != 0 {
		t.Fatalf("expected 0-byte file on disk, err=%v len=%d", err, len(bEmpty))
	}

	// 3. Multi-chunk (> 512 KiB) overwrite=true upload
	bigData := bytes.Repeat([]byte("Q"), 600*1024+7)
	overReq, _ := json.Marshal(model.FileOpenReq{Op: "upload", Path: existingPath, Overwrite: true, Size: int64(len(bigData))})
	eng.HandleFrame(model.FrameFileOpen, 43, overReq)
	var ackOver model.FileOpenAck
	_ = json.Unmarshal(fc.next(t).payload, &ackOver)
	if !ackOver.OK {
		t.Fatalf("expected overwrite open ok, got %+v", ackOver)
	}
	for off := 0; off < len(bigData); off += model.TunnelDataChunkSize {
		end := off + model.TunnelDataChunkSize
		if end > len(bigData) {
			end = len(bigData)
		}
		eng.HandleFrame(model.FrameFileData, 43, bigData[off:end])
	}
	eng.HandleFrame(model.FrameFileEOF, 43, model.EncodeUint64(uint64(len(bigData))))

	// Drain intermediate FrameFileAck credits until FrameFileClose
	for {
		fr := fc.next(t)
		if fr.frameType == model.FrameFileAck {
			continue
		}
		if fr.frameType != model.FrameFileClose {
			t.Fatalf("expected FrameFileClose, got %x", fr.frameType)
		}
		var cl model.FileCloseMsg
		_ = json.Unmarshal(fr.payload, &cl)
		if !cl.OK {
			t.Fatalf("expected commit ok, got %+v", cl)
		}
		break
	}
	diskData, err := os.ReadFile(existingPath)
	if err != nil || !bytes.Equal(diskData, bigData) {
		t.Fatalf("uploaded file mismatch: err=%v len=%d", err, len(diskData))
	}

	// 4. Cancel deletes temp file
	cancelPath := filepath.Join(dir, "canceled.bin")
	cancelReq, _ := json.Marshal(model.FileOpenReq{Op: "upload", Path: cancelPath, Overwrite: false, Size: 100})
	eng.HandleFrame(model.FrameFileOpen, 44, cancelReq)
	var ackCancel model.FileOpenAck
	_ = json.Unmarshal(fc.next(t).payload, &ackCancel)
	if !ackCancel.OK {
		t.Fatal("expected cancel upload open ok")
	}
	eng.HandleFrame(model.FrameFileData, 44, []byte("partial"))
	eng.HandleFrame(model.FrameFileClose, 44, nil)
	time.Sleep(50 * time.Millisecond)
	entries, _ := os.ReadDir(dir)
	for _, de := range entries {
		if strings.HasPrefix(de.Name(), ".qy-upload-") || de.Name() == "canceled.bin" {
			t.Fatalf("temp/canceled artifact leaked after cancel: %s", de.Name())
		}
	}

	// 5. Reject bad upload names like ".."
	badReq, _ := json.Marshal(model.FileOpenReq{Op: "upload", Path: dir + "/..", Size: 1})
	eng.HandleFrame(model.FrameFileOpen, 45, badReq)
	var ackBad model.FileOpenAck
	_ = json.Unmarshal(fc.next(t).payload, &ackBad)
	if ackBad.OK || ackBad.ErrCode != "bad_request" {
		t.Fatalf("expected bad_request for '..' upload name, got %+v", ackBad)
	}
}

func TestRunInternalFileWorkerPipeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "worker.txt"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	workerDone := make(chan error, 1)
	go func() {
		workerDone <- RunInternalFileWorker(inR, outW)
	}()

	reqBytes, _ := json.Marshal(model.FileListReq{Path: dir})
	frame := model.EncodeFrame(model.FrameFileListReq, 99, reqBytes)
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(frame)))
	if _, err := inW.Write(hdr[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := inW.Write(frame); err != nil {
		t.Fatal(err)
	}

	var respHdr [4]byte
	if _, err := io.ReadFull(outR, respHdr[:]); err != nil {
		t.Fatal(err)
	}
	respLen := binary.BigEndian.Uint32(respHdr[:])
	respBuf := make([]byte, respLen)
	if _, err := io.ReadFull(outR, respBuf); err != nil {
		t.Fatal(err)
	}
	ft, sid, payload, ok := model.DecodeFrame(respBuf)
	if !ok || ft != model.FrameFileListResp || sid != 99 {
		t.Fatalf("unexpected worker response frame: ok=%v ft=%x sid=%d", ok, ft, sid)
	}
	var listResp model.FileListResp
	if err := json.Unmarshal(payload, &listResp); err != nil || len(listResp.Entries) != 1 || listResp.Entries[0].Name != "worker.txt" {
		t.Fatalf("unexpected worker list payload: err=%v resp=%+v", err, listResp)
	}

	_ = inW.Close()
	if err := <-workerDone; err != nil {
		t.Fatalf("worker exited with error: %v", err)
	}
}

func TestUnixFileManagerFailClosedOnUserLookupError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}

	origGeteuid := ptyGeteuid
	origLookup := ptyLookupUser
	t.Cleanup(func() {
		ptyGeteuid = origGeteuid
		ptyLookupUser = origLookup
	})
	t.Setenv("TERM_USER", "nonexistent-user-for-fail-closed-test")
	ptyGeteuid = func() int { return 0 }
	ptyLookupUser = func(name string) (*user.User, error) { return nil, errors.New("not found") }

	fc := newTestFrameCollector()
	mgr := newAgentFileManager(fc.send)
	reqBytes, _ := json.Marshal(model.FileListReq{Path: "/tmp"})
	mgr.HandleFrame(model.FrameFileListReq, 101, reqBytes)

	f := fc.next(t)
	if f.frameType != model.FrameFileListResp || f.sessionID != 101 {
		t.Fatalf("unexpected frame: %+v", f)
	}
	var resp model.FileListResp
	if err := json.Unmarshal(f.payload, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ErrCode != "user_resolve_failed" {
		t.Fatalf("expected user_resolve_failed fail-closed error, got %+v", resp)
	}
}

func TestFileOpsMutateMkdirRenameDelete(t *testing.T) {
	dir := t.TempDir()
	fc := newTestFrameCollector()
	eng := newFileOpsEngine(func() string { return dir }, fc.send)

	mutate := func(sid uint32, req model.FileMutateReq) model.FileMutateResp {
		t.Helper()
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		eng.HandleFrame(model.FrameFileMutateReq, sid, b)
		f := fc.next(t)
		if f.frameType != model.FrameFileMutateResp || f.sessionID != sid {
			t.Fatalf("unexpected mutate response frame: %+v", f)
		}
		var resp model.FileMutateResp
		if err := json.Unmarshal(f.payload, &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. mkdir success and duplicate conflict
	newDir := filepath.Join(dir, "sub")
	if r := mutate(201, model.FileMutateReq{Op: "mkdir", Path: newDir}); !r.OK {
		t.Fatalf("mkdir failed: %+v", r)
	}
	if r := mutate(202, model.FileMutateReq{Op: "mkdir", Path: newDir}); r.OK || r.ErrCode != "already_exists" {
		t.Fatalf("expected already_exists on duplicate mkdir, got %+v", r)
	}

	// 2. rename file, dir, conflict, and invalid name
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(fileA, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("world"), 0644); err != nil {
		t.Fatal(err)
	}
	if r := mutate(203, model.FileMutateReq{Op: "rename", Path: fileA, NewName: "b.txt"}); r.OK || r.ErrCode != "already_exists" {
		t.Fatalf("expected already_exists on rename conflict, got %+v", r)
	}
	if r := mutate(204, model.FileMutateReq{Op: "rename", Path: fileA, NewName: "../escape"}); r.OK || r.ErrCode != "bad_request" {
		t.Fatalf("expected bad_request on traversal rename, got %+v", r)
	}
	if r := mutate(205, model.FileMutateReq{Op: "rename", Path: fileA, NewName: "a-renamed.txt"}); !r.OK {
		t.Fatalf("rename file failed: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "a-renamed.txt")); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	if r := mutate(206, model.FileMutateReq{Op: "rename", Path: newDir, NewName: "sub-renamed"}); !r.OK {
		t.Fatalf("rename dir failed: %+v", r)
	}
	renamedDir := filepath.Join(dir, "sub-renamed")

	// 3. delete symlink without deleting target
	linkPath := filepath.Join(dir, "link-b")
	if err := os.Symlink(fileB, linkPath); err != nil {
		t.Fatal(err)
	}
	if r := mutate(207, model.FileMutateReq{Op: "delete", Path: linkPath}); !r.OK {
		t.Fatalf("delete symlink failed: %+v", r)
	}
	if _, err := os.Lstat(linkPath); !os.IsNotExist(err) {
		t.Fatalf("symlink still exists after delete: %v", err)
	}
	if _, err := os.Stat(fileB); err != nil {
		t.Fatalf("symlink target was wrongly deleted: %v", err)
	}

	// 4. delete regular file
	if r := mutate(208, model.FileMutateReq{Op: "delete", Path: fileB}); !r.OK {
		t.Fatalf("delete file failed: %+v", r)
	}

	// 5. delete non-empty dir: non-recursive fails, recursive succeeds
	nested := filepath.Join(renamedDir, "nested.txt")
	if err := os.WriteFile(nested, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if r := mutate(209, model.FileMutateReq{Op: "delete", Path: renamedDir, Recursive: false}); r.OK {
		t.Fatalf("expected non-recursive delete of non-empty dir to fail, got %+v", r)
	}
	if r := mutate(210, model.FileMutateReq{Op: "delete", Path: renamedDir, Recursive: true}); !r.OK {
		t.Fatalf("recursive delete failed: %+v", r)
	}
	if _, err := os.Stat(renamedDir); !os.IsNotExist(err) {
		t.Fatalf("dir still exists after recursive delete: %v", err)
	}

	// 6. deleting root path is rejected
	if r := mutate(211, model.FileMutateReq{Op: "delete", Path: "/"}); r.OK || r.ErrCode != "bad_request" {
		t.Fatalf("expected bad_request when deleting root, got %+v", r)
	}
}
