//go:build windows

package agent

import (
	"os"
	"sync"
)

type agentFileManager struct {
	send   fileFrameSender
	mu     sync.Mutex
	engine *fileOpsEngine
}

func newAgentFileManager(send fileFrameSender) *agentFileManager {
	return &agentFileManager{send: send}
}

func resolveWindowsHome() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return `C:\`
}

func (m *agentFileManager) HandleFrame(frameType byte, sessionID uint32, payload []byte) {
	m.mu.Lock()
	if m.engine == nil {
		m.engine = newFileOpsEngine(resolveWindowsHome, m.send)
	}
	eng := m.engine
	m.mu.Unlock()
	eng.HandleFrame(frameType, sessionID, payload)
}

func (m *agentFileManager) CloseAll() {
	m.mu.Lock()
	eng := m.engine
	m.mu.Unlock()
	if eng != nil {
		eng.CloseAll()
	}
}
