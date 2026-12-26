package agent

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

const (
	fileListMaxEntries    = 5000
	fileListMaxPayload    = 960 * 1024 // < 1 MiB JSON cap
	fileInitialCredits    = 16         // 16 * 32 KiB = 512 KiB
	fileAckBatchChunks    = 4
	fileStallTimeout      = 30 * time.Second
	defaultFileMaxSizeMB  = 512
	fileUploadInChanDepth = 32
)

type fileFrameSender func(ctx context.Context, frameType byte, sessionID uint32, payload []byte) error

type agentFileDownload struct {
	cancel  context.CancelFunc
	credits *model.CreditWindow
}

type uploadInMsg struct {
	frameType byte
	payload   []byte
}

type agentFileUpload struct {
	sessionID uint32
	inCh      chan uploadInMsg
	cancel    context.CancelFunc
	closed    chan struct{}
	closeOnce sync.Once
}

func (u *agentFileUpload) abort() {
	u.closeOnce.Do(func() {
		if u.cancel != nil {
			u.cancel()
		}
		close(u.closed)
	})
}

// fileOpsEngine implements 0x70-0x79 file operations either directly in-process
// or inside the privilege-dropped --internal-file-worker subprocess.
type fileOpsEngine struct {
	homeResolver func() string
	maxFileSize  int64
	send         fileFrameSender

	mu        sync.Mutex
	downloads map[uint32]*agentFileDownload
	uploads   map[uint32]*agentFileUpload
}

func newFileOpsEngine(homeResolver func() string, send fileFrameSender) *fileOpsEngine {
	return &fileOpsEngine{
		homeResolver: homeResolver,
		maxFileSize:  resolveAgentFileMaxBytes(),
		send:         send,
		downloads:    make(map[uint32]*agentFileDownload),
		uploads:      make(map[uint32]*agentFileUpload),
	}
}

func resolveAgentFileMaxBytes() int64 {
	raw := strings.TrimSpace(os.Getenv("QY_FILE_MAX_SIZE_MB"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("FILE_MAX_SIZE_MB"))
	}
	if raw != "" {
		if mb, err := strconv.ParseInt(raw, 10, 64); err == nil && mb > 0 {
			return mb << 20
		}
	}
	return defaultFileMaxSizeMB << 20
}

func (e *fileOpsEngine) defaultHome() string {
	if e.homeResolver != nil {
		if h := strings.TrimSpace(e.homeResolver()); h != "" {
			return h
		}
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "/"
}

func (e *fileOpsEngine) HandleFrame(frameType byte, sessionID uint32, payload []byte) {
	switch frameType {
	case model.FrameFileListReq:
		cp := append([]byte(nil), payload...)
		go e.handleList(sessionID, cp)
	case model.FrameFileStatReq:
		cp := append([]byte(nil), payload...)
		go e.handleStat(sessionID, cp)
	case model.FrameFileOpen:
		cp := append([]byte(nil), payload...)
		go e.handleOpen(sessionID, cp)
	case model.FrameFileMutateReq:
		cp := append([]byte(nil), payload...)
		go e.handleMutate(sessionID, cp)
	case model.FrameFileAck:
		if credits, ok := model.DecodeUint32(payload); ok {
			e.mu.Lock()
			dl := e.downloads[sessionID]
			e.mu.Unlock()
			if dl != nil {
				dl.credits.Add(int64(credits))
			}
		}
	case model.FrameFileData, model.FrameFileEOF:
		cp := append([]byte(nil), payload...)
		e.mu.Lock()
		up := e.uploads[sessionID]
		e.mu.Unlock()
		if up == nil {
			return
		}
		select {
		case up.inCh <- uploadInMsg{frameType: frameType, payload: cp}:
		case <-up.closed:
		default:
			up.abort()
			e.removeUpload(sessionID, up)
			e.sendClose(sessionID, false, "flow_overflow", "上传缓冲区溢出")
		}
	case model.FrameFileClose:
		e.cancelSession(sessionID)
	}
}

func (e *fileOpsEngine) CloseAll() {
	e.mu.Lock()
	dls := make([]*agentFileDownload, 0, len(e.downloads))
	for sid, dl := range e.downloads {
		dls = append(dls, dl)
		delete(e.downloads, sid)
	}
	ups := make([]*agentFileUpload, 0, len(e.uploads))
	for sid, up := range e.uploads {
		ups = append(ups, up)
		delete(e.uploads, sid)
	}
	e.mu.Unlock()

	for _, dl := range dls {
		dl.cancel()
		dl.credits.Close(model.ErrTunnelWriterClosed)
	}
	for _, up := range ups {
		up.abort()
	}
}

func (e *fileOpsEngine) cancelSession(sessionID uint32) {
	e.mu.Lock()
	dl := e.downloads[sessionID]
	if dl != nil {
		delete(e.downloads, sessionID)
	}
	up := e.uploads[sessionID]
	if up != nil {
		delete(e.uploads, sessionID)
	}
	e.mu.Unlock()

	if dl != nil {
		dl.cancel()
		dl.credits.Close(context.Canceled)
	}
	if up != nil {
		up.abort()
	}
}

func (e *fileOpsEngine) removeUpload(sessionID uint32, target *agentFileUpload) {
	e.mu.Lock()
	if cur, ok := e.uploads[sessionID]; ok && cur == target {
		delete(e.uploads, sessionID)
	}
	e.mu.Unlock()
}

func (e *fileOpsEngine) removeDownload(sessionID uint32, target *agentFileDownload) {
	e.mu.Lock()
	if cur, ok := e.downloads[sessionID]; ok && cur == target {
		delete(e.downloads, sessionID)
	}
	e.mu.Unlock()
}

func (e *fileOpsEngine) sendJSON(frameType byte, sessionID uint32, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = e.send(ctx, frameType, sessionID, data)
}

func (e *fileOpsEngine) sendClose(sessionID uint32, ok bool, errCode, errMsg string) {
	e.sendJSON(model.FrameFileClose, sessionID, model.FileCloseMsg{
		OK:      ok,
		ErrCode: errCode,
		Error:   errMsg,
	})
}

func mapFileErrCode(err error) string {
	switch {
	case os.IsNotExist(err):
		return "not_found"
	case os.IsExist(err):
		return "already_exists"
	case os.IsPermission(err):
		return "permission_denied"
	default:
		return "io_error"
	}
}

func buildFileEntry(fullPath string, name string, info os.FileInfo) model.FileEntry {
	entryType := "file"
	var linkTarget string
	size := info.Size()
	if info.Mode()&os.ModeSymlink != 0 {
		entryType = "symlink"
		size = 0
		if t, err := os.Readlink(fullPath); err == nil {
			linkTarget = t
		}
	} else if info.IsDir() {
		entryType = "dir"
		size = 0
	}
	return model.FileEntry{
		Name:       name,
		Type:       entryType,
		LinkTarget: linkTarget,
		Size:       size,
		Mode:       info.Mode().String(),
		ModTime:    info.ModTime().Unix(),
	}
}

func (e *fileOpsEngine) handleList(sessionID uint32, payload []byte) {
	var req model.FileListReq
	_ = json.Unmarshal(payload, &req)

	home := e.defaultHome()
	target := strings.TrimSpace(req.Path)
	if target == "" {
		target = home
	}
	target = filepath.Clean(target)

	f, err := os.Open(target)
	if err != nil {
		e.sendJSON(model.FrameFileListResp, sessionID, model.FileListResp{
			Path:    target,
			Home:    home,
			Error:   err.Error(),
			ErrCode: mapFileErrCode(err),
		})
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil || !st.IsDir() {
		errCode := "not_directory"
		errMsg := "目标路径不是目录"
		if err != nil {
			errCode = mapFileErrCode(err)
			errMsg = err.Error()
		}
		e.sendJSON(model.FrameFileListResp, sessionID, model.FileListResp{
			Path:    target,
			Home:    home,
			Error:   errMsg,
			ErrCode: errCode,
		})
		return
	}

	dirEntries, readErr := f.ReadDir(fileListMaxEntries + 1)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		e.sendJSON(model.FrameFileListResp, sessionID, model.FileListResp{
			Path:    target,
			Home:    home,
			Error:   readErr.Error(),
			ErrCode: mapFileErrCode(readErr),
		})
		return
	}

	truncated := false
	if len(dirEntries) > fileListMaxEntries {
		truncated = true
		dirEntries = dirEntries[:fileListMaxEntries]
	}

	entries := make([]model.FileEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !req.ShowHidden && strings.HasPrefix(name, ".") {
			continue
		}
		info, iErr := de.Info()
		if iErr != nil {
			continue
		}
		entries = append(entries, buildFileEntry(filepath.Join(target, name), name, info))
	}

	sort.Slice(entries, func(i, j int) bool {
		iDir := entries[i].Type == "dir"
		jDir := entries[j].Type == "dir"
		if iDir != jDir {
			return iDir
		}
		li := strings.ToLower(entries[i].Name)
		lj := strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})

	resp := model.FileListResp{
		Path:      target,
		Home:      home,
		Entries:   entries,
		Truncated: truncated,
	}

	encoded, mErr := json.Marshal(resp)
	if mErr != nil {
		e.sendJSON(model.FrameFileListResp, sessionID, model.FileListResp{
			Path:    target,
			Home:    home,
			Error:   mErr.Error(),
			ErrCode: "marshal_error",
		})
		return
	}

	// Enforce < 1 MiB JSON cap via binary search if entry names/targets are huge
	if len(encoded) > fileListMaxPayload && len(entries) > 0 {
		resp.Truncated = true
		lo, hi := 0, len(entries)
		for lo < hi {
			mid := (lo + hi + 1) / 2
			resp.Entries = entries[:mid]
			b, err := json.Marshal(resp)
			if err == nil && len(b) <= fileListMaxPayload {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		resp.Entries = entries[:lo]
		encoded, _ = json.Marshal(resp)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = e.send(ctx, model.FrameFileListResp, sessionID, encoded)
}

func (e *fileOpsEngine) handleStat(sessionID uint32, payload []byte) {
	var req model.FileStatReq
	_ = json.Unmarshal(payload, &req)

	target := strings.TrimSpace(req.Path)
	if target == "" {
		target = e.defaultHome()
	}
	target = filepath.Clean(target)

	info, err := os.Lstat(target)
	if err != nil {
		e.sendJSON(model.FrameFileStatResp, sessionID, model.FileStatResp{
			Error:   err.Error(),
			ErrCode: mapFileErrCode(err),
		})
		return
	}
	entry := buildFileEntry(target, filepath.Base(target), info)
	realPath, _ := filepath.EvalSymlinks(target)
	e.sendJSON(model.FrameFileStatResp, sessionID, model.FileStatResp{
		Entry:    &entry,
		RealPath: realPath,
	})
}

func (e *fileOpsEngine) handleMutate(sessionID uint32, payload []byte) {
	fail := func(errCode, errMsg string) {
		e.sendJSON(model.FrameFileMutateResp, sessionID, model.FileMutateResp{
			OK:      false,
			ErrCode: errCode,
			Error:   errMsg,
		})
	}

	var req model.FileMutateReq
	if err := json.Unmarshal(payload, &req); err != nil {
		fail("bad_request", err.Error())
		return
	}

	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		fail("bad_request", "目标路径不能为空")
		return
	}
	cleanPath := filepath.Clean(rawPath)
	dirPart := filepath.Dir(cleanPath)
	baseName := filepath.Base(cleanPath)

	openParentRoot := func() (*os.Root, bool) {
		resolvedDir, err := filepath.EvalSymlinks(filepath.Clean(dirPart))
		if err != nil {
			fail(mapFileErrCode(err), err.Error())
			return nil, false
		}
		dirInfo, err := os.Stat(resolvedDir)
		if err != nil {
			fail(mapFileErrCode(err), err.Error())
			return nil, false
		}
		if !dirInfo.IsDir() {
			fail("not_directory", "父路径不是目录")
			return nil, false
		}
		root, err := os.OpenRoot(resolvedDir)
		if err != nil {
			fail(mapFileErrCode(err), err.Error())
			return nil, false
		}
		return root, true
	}

	switch req.Op {
	case "mkdir":
		if cleanPath == dirPart || !validateUploadFileName(baseName) {
			fail("bad_request", "非法文件夹名称")
			return
		}
		root, ok := openParentRoot()
		if !ok {
			return
		}
		defer root.Close()

		if _, err := root.Lstat(baseName); err == nil {
			fail("already_exists", "同名文件或文件夹已存在")
			return
		}
		if err := root.Mkdir(baseName, 0755); err != nil {
			fail(mapFileErrCode(err), err.Error())
			return
		}
		e.sendJSON(model.FrameFileMutateResp, sessionID, model.FileMutateResp{
			OK:   true,
			Path: filepath.Join(filepath.Clean(dirPart), baseName),
		})

	case "rename":
		newName := strings.TrimSpace(req.NewName)
		if cleanPath == dirPart || !validateUploadFileName(baseName) || !validateUploadFileName(newName) {
			fail("bad_request", "非法路径或名称")
			return
		}
		if baseName == newName {
			e.sendJSON(model.FrameFileMutateResp, sessionID, model.FileMutateResp{
				OK:   true,
				Path: cleanPath,
			})
			return
		}
		root, ok := openParentRoot()
		if !ok {
			return
		}
		defer root.Close()

		if _, err := root.Lstat(baseName); err != nil {
			fail(mapFileErrCode(err), err.Error())
			return
		}
		if _, err := root.Lstat(newName); err == nil {
			fail("already_exists", "目标名称已存在")
			return
		}
		if err := root.Rename(baseName, newName); err != nil {
			fail(mapFileErrCode(err), err.Error())
			return
		}
		e.sendJSON(model.FrameFileMutateResp, sessionID, model.FileMutateResp{
			OK:   true,
			Path: filepath.Join(filepath.Clean(dirPart), newName),
		})

	case "delete":
		if cleanPath == dirPart || cleanPath == "/" || cleanPath == "." {
			fail("bad_request", "禁止删除根目录")
			return
		}
		if !validateUploadFileName(baseName) {
			fail("bad_request", "非法目标名称")
			return
		}
		root, ok := openParentRoot()
		if !ok {
			return
		}
		defer root.Close()

		info, err := root.Lstat(baseName)
		if err != nil {
			fail(mapFileErrCode(err), err.Error())
			return
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			err = root.Remove(baseName)
		} else if req.Recursive {
			err = root.RemoveAll(baseName)
		} else {
			err = root.Remove(baseName)
		}
		if err != nil {
			fail(mapFileErrCode(err), err.Error())
			return
		}
		e.sendJSON(model.FrameFileMutateResp, sessionID, model.FileMutateResp{
			OK:   true,
			Path: cleanPath,
		})

	default:
		fail("bad_request", "未知文件操作")
	}
}

func (e *fileOpsEngine) handleOpen(sessionID uint32, payload []byte) {
	var req model.FileOpenReq
	if err := json.Unmarshal(payload, &req); err != nil {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "bad_request",
			Error:   err.Error(),
		})
		return
	}

	switch req.Op {
	case "download":
		e.startDownload(sessionID, req)
	case "upload":
		e.startUpload(sessionID, req)
	default:
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "bad_request",
			Error:   "未知文件操作",
		})
	}
}

func (e *fileOpsEngine) startDownload(sessionID uint32, req model.FileOpenReq) {
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "bad_request",
			Error:   "文件路径不能为空",
		})
		return
	}
	cleanPath := filepath.Clean(rawPath)
	realPath, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}
	st, err := os.Stat(realPath)
	if err != nil {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}
	if !st.Mode().IsRegular() {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "not_regular_file",
			Error:   "仅支持下载常规文件",
		})
		return
	}
	if st.Size() > e.maxFileSize {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "file_too_large",
			Error:   fmt.Sprintf("文件超过单文件上限 (%d MiB)", e.maxFileSize>>20),
		})
		return
	}

	root, err := os.OpenRoot(filepath.Dir(realPath))
	if err != nil {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}
	f, err := root.Open(filepath.Base(realPath))
	if err != nil {
		_ = root.Close()
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > e.maxFileSize {
		_ = f.Close()
		_ = root.Close()
		errMsg := "无法读取目标文件"
		errCode := "not_regular_file"
		if err != nil {
			errMsg = err.Error()
			errCode = mapFileErrCode(err)
		} else if fi.Size() > e.maxFileSize {
			errMsg = fmt.Sprintf("文件超过单文件上限 (%d MiB)", e.maxFileSize>>20)
			errCode = "file_too_large"
		}
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: errCode,
			Error:   errMsg,
		})
		return
	}

	dlCtx, cancel := context.WithCancel(context.Background())
	dl := &agentFileDownload{
		cancel:  cancel,
		credits: model.NewCreditWindow(fileInitialCredits),
	}
	e.mu.Lock()
	e.downloads[sessionID] = dl
	e.mu.Unlock()

	defer func() {
		cancel()
		dl.credits.Close(context.Canceled)
		e.removeDownload(sessionID, dl)
		_ = f.Close()
		_ = root.Close()
	}()

	e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
		OK:      true,
		Size:    fi.Size(),
		ModTime: fi.ModTime().Unix(),
		Name:    filepath.Base(cleanPath),
	})

	buf := make([]byte, model.TunnelDataChunkSize)
	var sentTotal uint64
	for {
		n, rErr := f.Read(buf)
		if n > 0 {
			if err := dl.credits.AcquireExact(dlCtx, 1, fileStallTimeout); err != nil {
				e.sendClose(sessionID, false, "canceled", "下载流控超时或已取消")
				return
			}
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if err := e.send(dlCtx, model.FrameFileData, sessionID, chunk); err != nil {
				return
			}
			sentTotal += uint64(n)
		}
		if rErr == io.EOF {
			_ = e.send(dlCtx, model.FrameFileEOF, sessionID, model.EncodeUint64(sentTotal))
			e.sendClose(sessionID, true, "", "")
			return
		}
		if rErr != nil {
			e.sendClose(sessionID, false, mapFileErrCode(rErr), rErr.Error())
			return
		}
	}
}

func validateUploadFileName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	return true
}

func randomUploadTmpName() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return ".qy-upload-" + hex.EncodeToString(b[:]) + ".tmp"
}

func (e *fileOpsEngine) startUpload(sessionID uint32, req model.FileOpenReq) {
	if req.Size > e.maxFileSize {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "file_too_large",
			Error:   fmt.Sprintf("文件超过单文件上限 (%d MiB)", e.maxFileSize>>20),
		})
		return
	}

	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "bad_request",
			Error:   "上传路径不能为空",
		})
		return
	}
	dirPart := filepath.Dir(rawPath)
	baseName := filepath.Base(rawPath)
	if !validateUploadFileName(baseName) {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: "bad_request",
			Error:   "非法文件名",
		})
		return
	}

	resolvedDir, err := filepath.EvalSymlinks(filepath.Clean(dirPart))
	if err != nil {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}
	dirInfo, err := os.Stat(resolvedDir)
	if err != nil || !dirInfo.IsDir() {
		errMsg := "目标目录不存在"
		errCode := "not_directory"
		if err != nil {
			errMsg = err.Error()
			errCode = mapFileErrCode(err)
		}
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: errCode,
			Error:   errMsg,
		})
		return
	}

	root, err := os.OpenRoot(resolvedDir)
	if err != nil {
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}

	if existingInfo, lErr := root.Lstat(baseName); lErr == nil {
		if existingInfo.IsDir() {
			_ = root.Close()
			e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
				OK:      false,
				ErrCode: "is_directory",
				Error:   "目标路径是目录，无法覆盖写入",
			})
			return
		}
		if existingInfo.Mode()&os.ModeSymlink != 0 && !req.Overwrite {
			_ = root.Close()
			e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
				OK:      false,
				ErrCode: "already_exists",
				Error:   "文件已存在",
			})
			return
		}
		if existingInfo.Mode()&os.ModeSymlink != 0 {
			_ = root.Close()
			e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
				OK:      false,
				ErrCode: "symlink_target",
				Error:   "拒绝通过符号链接覆盖写入",
			})
			return
		}
		if !req.Overwrite {
			_ = root.Close()
			e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
				OK:      false,
				ErrCode: "already_exists",
				Error:   "文件已存在",
			})
			return
		}
	}

	tmpName := randomUploadTmpName()
	f, err := root.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		_ = root.Close()
		e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
			OK:      false,
			ErrCode: mapFileErrCode(err),
			Error:   err.Error(),
		})
		return
	}

	upCtx, cancel := context.WithCancel(context.Background())
	up := &agentFileUpload{
		sessionID: sessionID,
		inCh:      make(chan uploadInMsg, fileUploadInChanDepth),
		cancel:    cancel,
		closed:    make(chan struct{}),
	}
	e.mu.Lock()
	e.uploads[sessionID] = up
	e.mu.Unlock()

	e.sendJSON(model.FrameFileOpenAck, sessionID, model.FileOpenAck{
		OK:   true,
		Name: baseName,
	})

	committed := false
	defer func() {
		up.abort()
		e.removeUpload(sessionID, up)
		_ = f.Close()
		if !committed {
			_ = root.Remove(tmpName)
		}
		_ = root.Close()
	}()

	var written int64
	var pendingAck uint32
	idleTimer := time.NewTimer(fileStallTimeout)
	defer idleTimer.Stop()

	for {
		if !idleTimer.Stop() {
			select {
			case <-idleTimer.C:
			default:
			}
		}
		idleTimer.Reset(fileStallTimeout)

		select {
		case <-up.closed:
			return
		case <-idleTimer.C:
			e.sendClose(sessionID, false, "timeout", "上传数据接收超时")
			return
		case msg := <-up.inCh:
			switch msg.frameType {
			case model.FrameFileData:
				n := int64(len(msg.payload))
				if written+n > e.maxFileSize {
					e.sendClose(sessionID, false, "file_too_large", fmt.Sprintf("文件超过单文件上限 (%d MiB)", e.maxFileSize>>20))
					return
				}
				if n > 0 {
					wn, wErr := f.Write(msg.payload)
					if wErr != nil || wn != len(msg.payload) {
						if wErr == nil {
							wErr = io.ErrShortWrite
						}
						e.sendClose(sessionID, false, mapFileErrCode(wErr), wErr.Error())
						return
					}
					written += int64(wn)
				}
				pendingAck++
				if pendingAck >= fileAckBatchChunks {
					_ = e.send(upCtx, model.FrameFileAck, sessionID, model.EncodeUint32(pendingAck))
					pendingAck = 0
				}

			case model.FrameFileEOF:
				expected, ok := model.DecodeUint64(msg.payload)
				if !ok || expected != uint64(written) {
					e.sendClose(sessionID, false, "size_mismatch", "上传字节数校验失败")
					return
				}
				if err := f.Sync(); err != nil {
					e.sendClose(sessionID, false, mapFileErrCode(err), err.Error())
					return
				}
				if err := f.Close(); err != nil {
					e.sendClose(sessionID, false, mapFileErrCode(err), err.Error())
					return
				}
				errCode, errMsg := commitUploadedFile(root, tmpName, baseName, req.Overwrite)
				if errCode != "" {
					e.sendClose(sessionID, false, errCode, errMsg)
					return
				}
				committed = true
				e.sendClose(sessionID, true, "", "")
				return
			}
		}
	}
}

func commitUploadedFile(root *os.Root, tmpName, destName string, overwrite bool) (string, string) {
	if !overwrite {
		// root.Link creates destName atomically without overwriting existing files.
		if err := root.Link(tmpName, destName); err == nil {
			_ = root.Remove(tmpName)
			return "", ""
		} else if errors.Is(err, os.ErrExist) {
			return "already_exists", "文件已存在"
		} else {
			// Fallback for filesystems without hardlinks (e.g. FAT/certain FUSE mounts)
			if _, stErr := root.Lstat(destName); stErr == nil {
				return "already_exists", "文件已存在"
			}
			if rErr := root.Rename(tmpName, destName); rErr != nil {
				return mapFileErrCode(rErr), rErr.Error()
			}
			return "", ""
		}
	}
	if err := root.Rename(tmpName, destName); err != nil {
		return mapFileErrCode(err), err.Error()
	}
	return "", ""
}

// RunInternalFileWorker runs inside a privilege-dropped child process (--internal-file-worker)
// reading framed requests from in and writing framed responses to out.
func RunInternalFileWorker(in io.Reader, out io.Writer) error {
	var writeMu sync.Mutex
	sendFn := func(_ context.Context, frameType byte, sessionID uint32, payload []byte) error {
		frame := model.EncodeFrame(frameType, sessionID, payload)
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], uint32(len(frame)))
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := out.Write(hdr[:]); err != nil {
			return err
		}
		_, err := out.Write(frame)
		return err
	}

	engine := newFileOpsEngine(nil, sendFn)
	defer engine.CloseAll()

	var lenBuf [4]byte
	for {
		if _, err := io.ReadFull(in, lenBuf[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		frameLen := binary.BigEndian.Uint32(lenBuf[:])
		if frameLen < 5 || int64(frameLen) > model.AgentMaxWSReadLimit {
			return fmt.Errorf("invalid worker frame length: %d", frameLen)
		}
		buf := make([]byte, frameLen)
		if _, err := io.ReadFull(in, buf); err != nil {
			return err
		}
		frameType, sessionID, payload, ok := model.DecodeFrame(buf)
		if !ok {
			continue
		}
		engine.HandleFrame(frameType, sessionID, payload)
	}
}
