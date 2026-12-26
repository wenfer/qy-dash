//go:build !windows

package agent

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"qy-dash/internal/model"
)

const fileWorkerIdleTimeout = 60 * time.Second

type agentFileManager struct {
	send fileFrameSender

	mu           sync.Mutex
	directEngine *fileOpsEngine
	worker       *persistentFileWorker
	idleTimer    *time.Timer
	lastActivity time.Time
}

type persistentFileWorker struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	writeMu sync.Mutex
	closed  chan struct{}
	once    sync.Once
}

func (w *persistentFileWorker) sendFrame(frameType byte, sessionID uint32, payload []byte) error {
	frame := model.EncodeFrame(frameType, sessionID, payload)
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(frame)))
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if _, err := w.stdin.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.stdin.Write(frame)
	return err
}

func (w *persistentFileWorker) close() {
	w.once.Do(func() {
		close(w.closed)
		if w.stdin != nil {
			_ = w.stdin.Close()
		}
		if w.stdout != nil {
			_ = w.stdout.Close()
		}
		if w.cmd != nil && w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
			_ = w.cmd.Wait()
		}
	})
}

func newAgentFileManager(send fileFrameSender) *agentFileManager {
	return &agentFileManager{send: send}
}

func (m *agentFileManager) failClosed(frameType byte, sessionID uint32, errCode, errMsg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch frameType {
	case model.FrameFileListReq:
		b, _ := json.Marshal(model.FileListResp{ErrCode: errCode, Error: errMsg})
		_ = m.send(ctx, model.FrameFileListResp, sessionID, b)
	case model.FrameFileStatReq:
		b, _ := json.Marshal(model.FileStatResp{ErrCode: errCode, Error: errMsg})
		_ = m.send(ctx, model.FrameFileStatResp, sessionID, b)
	case model.FrameFileOpen:
		b, _ := json.Marshal(model.FileOpenAck{OK: false, ErrCode: errCode, Error: errMsg})
		_ = m.send(ctx, model.FrameFileOpenAck, sessionID, b)
	case model.FrameFileMutateReq:
		b, _ := json.Marshal(model.FileMutateResp{OK: false, ErrCode: errCode, Error: errMsg})
		_ = m.send(ctx, model.FrameFileMutateResp, sessionID, b)
	default:
		b, _ := json.Marshal(model.FileCloseMsg{OK: false, ErrCode: errCode, Error: errMsg})
		_ = m.send(ctx, model.FrameFileClose, sessionID, b)
	}
}

func (m *agentFileManager) HandleFrame(frameType byte, sessionID uint32, payload []byte) {
	target, err := resolvePTYUserTarget()
	if err != nil {
		// Fail closed: never fall back to root when TERM_USER lookup fails.
		m.failClosed(frameType, sessionID, "user_resolve_failed", err.Error())
		return
	}

	if target == nil {
		m.mu.Lock()
		if m.directEngine == nil {
			m.directEngine = newFileOpsEngine(getInitialDir, m.send)
		}
		eng := m.directEngine
		m.mu.Unlock()
		eng.HandleFrame(frameType, sessionID, payload)
		return
	}

	w, err := m.ensureWorker(target)
	if err != nil {
		m.failClosed(frameType, sessionID, "worker_spawn_failed", fmt.Sprintf("启动降权文件进程失败: %v", err))
		return
	}

	m.touchWorkerActivity()
	if err := w.sendFrame(frameType, sessionID, payload); err != nil {
		m.closeWorker()
		m.failClosed(frameType, sessionID, "worker_io_failed", err.Error())
	}
}

func (m *agentFileManager) ensureWorker(target *ptyUserTarget) (*persistentFileWorker, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.worker != nil {
		select {
		case <-m.worker.closed:
			m.worker = nil
		default:
			m.lastActivity = time.Now()
			return m.worker, nil
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if realExe, err := filepath.EvalSymlinks(exe); err == nil && realExe != "" {
		exe = realExe
	}

	cmd := exec.Command(exe, "--internal-file-worker")
	cmd.Dir = target.homeDir
	cmd.Env = getTerminalEnv(target.shell, target)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid:    target.uid,
			Gid:    target.gid,
			Groups: target.groups,
		},
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}

	w := &persistentFileWorker{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		closed: make(chan struct{}),
	}
	m.worker = w
	m.lastActivity = time.Now()
	m.resetIdleTimerLocked()

	go m.pumpWorkerStdout(w)
	return w, nil
}

func (m *agentFileManager) pumpWorkerStdout(w *persistentFileWorker) {
	defer func() {
		w.close()
		m.mu.Lock()
		if m.worker == w {
			m.worker = nil
		}
		m.mu.Unlock()
	}()

	var lenBuf [4]byte
	for {
		if _, err := io.ReadFull(w.stdout, lenBuf[:]); err != nil {
			return
		}
		frameLen := binary.BigEndian.Uint32(lenBuf[:])
		if frameLen < 5 || int64(frameLen) > model.AgentMaxWSReadLimit {
			return
		}
		buf := make([]byte, frameLen)
		if _, err := io.ReadFull(w.stdout, buf); err != nil {
			return
		}
		frameType, sessionID, payload, ok := model.DecodeFrame(buf)
		if !ok {
			continue
		}
		m.touchWorkerActivity()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = m.send(ctx, frameType, sessionID, payload)
		cancel()
	}
}

func (m *agentFileManager) touchWorkerActivity() {
	m.mu.Lock()
	m.lastActivity = time.Now()
	m.resetIdleTimerLocked()
	m.mu.Unlock()
}

func (m *agentFileManager) resetIdleTimerLocked() {
	if m.idleTimer != nil {
		m.idleTimer.Stop()
	}
	m.idleTimer = time.AfterFunc(fileWorkerIdleTimeout, func() {
		m.mu.Lock()
		w := m.worker
		idle := time.Since(m.lastActivity)
		if w != nil && idle >= fileWorkerIdleTimeout {
			m.worker = nil
			m.mu.Unlock()
			w.close()
			return
		}
		if w != nil {
			m.resetIdleTimerLocked()
		}
		m.mu.Unlock()
	})
}

func (m *agentFileManager) closeWorker() {
	m.mu.Lock()
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	w := m.worker
	m.worker = nil
	m.mu.Unlock()
	if w != nil {
		w.close()
	}
}

func (m *agentFileManager) CloseAll() {
	m.mu.Lock()
	eng := m.directEngine
	m.mu.Unlock()
	if eng != nil {
		eng.CloseAll()
	}
	m.closeWorker()
}
