package host

import (
	"net"
	"sync"
	"time"

	"qy-dash/internal/plugin/ipc"
)

// Session represents an authenticated UDS connection bound to a specific plugin ID.
type Session struct {
	writeMu    sync.Mutex
	pluginID   string
	conn       net.Conn
	createdAt  time.Time
	lastActive time.Time
}

// NewSession creates an authenticated session.
func NewSession(pluginID string, conn net.Conn) *Session {
	now := time.Now().UTC()
	return &Session{
		pluginID:   pluginID,
		conn:       conn,
		createdAt:  now,
		lastActive: now,
	}
}

// PluginID returns the authenticated plugin ID.
func (s *Session) PluginID() string { return s.pluginID }

// RemoteAddr returns client address string.
func (s *Session) RemoteAddr() string {
	if s.conn == nil || s.conn.RemoteAddr() == nil {
		return ""
	}
	return s.conn.RemoteAddr().String()
}

// WriteFrame transmits an IPC frame over UDS with per-session mutual exclusion to prevent interleaving.
func (s *Session) WriteFrame(f *ipc.Frame) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.lastActive = time.Now().UTC()
	return ipc.WriteFrame(s.conn, f)
}

// Close terminates the UDS network connection.
func (s *Session) Close() error {
	if s.conn == nil {
		return nil
	}
	return s.conn.Close()
}
