package model

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Multiplexed Tunnel Frame Types
const (
	FramePing       byte = 0x01 // Heartbeat Ping
	FramePong       byte = 0x02 // Heartbeat Pong
	FrameReport     byte = 0x03 // Agent metrics/status report payload
	FrameTermOpen   byte = 0x10 // Server -> Agent: Request new terminal PTY
	FrameTermData   byte = 0x11 // Bidirectional: Terminal I/O binary data
	FrameTermResize byte = 0x12 // Server -> Agent: Resize PTY window
	FrameTermClose  byte = 0x13 // Bidirectional: Terminal session terminated
	FrameUpgrade    byte = 0x20 // Server -> Agent: Request remote upgrade (payload is binary download URL)
	FrameExecCmd    byte = 0x30 // Server -> Agent: Request command/script execution
	FrameExecResp   byte = 0x31 // Agent -> Server: Command execution result (exit code + output)
	FrameExecOutput byte = 0x32 // Agent -> Server: Streaming stdout/stderr chunk during command execution
	FrameFetchReq   byte = 0x40 // Server -> Agent: Request remote HTTP fetch
	FrameFetchResp  byte = 0x41 // Agent -> Server: Remote HTTP fetch response
	FramePingTask   byte = 0x50 // Server -> Agent: Dispatch scheduled ping probe tasks
	FramePingResult byte = 0x51 // Agent -> Server: Report ping probe task results
	FrameConfigPush byte = 0x60 // Server -> Agent: Push runtime agent reporting/stealth config

	// File Management Frames (0x70-0x7F)
	FrameFileListReq  byte = 0x70 // Server -> Agent: List directory
	FrameFileListResp byte = 0x71 // Agent -> Server: Directory listing JSON
	FrameFileStatReq  byte = 0x72 // Server -> Agent: Stat path
	FrameFileStatResp byte = 0x73 // Agent -> Server: File stat JSON
	FrameFileOpen     byte = 0x74 // Server -> Agent: Open download/upload transfer stream
	FrameFileOpenAck  byte = 0x75 // Agent -> Server: Confirm transfer stream ready/error
	FrameFileData     byte = 0x76 // Bidirectional: Streaming file chunk (<= 32 KiB)
	FrameFileAck      byte = 0x77 // Bidirectional: Credit window replenishment (uint32 BE chunks)
	FrameFileEOF        byte = 0x78 // Bidirectional: Transfer EOF + uint64 BE total bytes
	FrameFileClose      byte = 0x79 // Bidirectional: Commit ack / cancel / error JSON
	FrameFileMutateReq  byte = 0x7A // Server -> Agent: Mutate filesystem entry (mkdir/rename/delete)
	FrameFileMutateResp byte = 0x7B // Agent -> Server: Mutate response JSON

	// Port Forward Stream Tunnel Frames (0x80-0x8F)
	FrameTunnelOpen       byte = 0x80 // Server -> Agent: Dial 127.0.0.1:<port>
	FrameTunnelOpenAck    byte = 0x81 // Agent -> Server: Dial status + optional error
	FrameTunnelData       byte = 0x82 // Bidirectional: Raw TCP stream bytes (<= 32 KiB)
	FrameTunnelWindow     byte = 0x83 // Bidirectional: Credit window replenishment (uint32 BE bytes)
	FrameTunnelClose      byte = 0x84 // Bidirectional: Stream closed (reason + optional msg)
	FrameTunnelCloseWrite byte = 0x85 // Bidirectional: TCP half-close (CloseWrite)
)

const (
	// TunnelDataChunkSize caps individual file/tunnel bulk frames so they never starve heartbeats or PTY I/O.
	TunnelDataChunkSize = 32 * 1024
	// AgentMaxWSReadLimit caps incoming control WS frames at 16 MiB (preserves 10 MiB FrameFetchResp).
	AgentMaxWSReadLimit int64 = 16 << 20

	AgentCapFile    = "file"
	AgentCapFileOps = "file_ops"
	AgentCapTunnel  = "tunnel"
)

// Tunnel open ack status codes (FrameTunnelOpenAck)
const (
	TunnelStatusOK          byte = 0
	TunnelStatusRefused     byte = 1
	TunnelStatusTimeout     byte = 2
	TunnelStatusInvalidPort byte = 3
	TunnelStatusStreamLimit byte = 4
	TunnelStatusDisabled    byte = 5
)

// Tunnel close reason codes (FrameTunnelClose)
const (
	TunnelCloseNormal      byte = 0
	TunnelCloseError       byte = 1
	TunnelCloseRevoked     byte = 2
	TunnelCloseExpired     byte = 3
	TunnelCloseIdleTimeout byte = 4
)

// FileEntry describes a single filesystem entry returned by an agent.
type FileEntry struct {
	Name       string `json:"name"`
	Type       string `json:"type"` // "dir" | "file" | "symlink"
	LinkTarget string `json:"link_target,omitempty"`
	Size       int64  `json:"size"`
	Mode       string `json:"mode"`
	ModTime    int64  `json:"mtime"` // Unix seconds
}

// FileListReq requests directory entries from an agent.
type FileListReq struct {
	Path       string `json:"path"`
	ShowHidden bool   `json:"show_hidden"`
}

// FileListResp returns directory entries from an agent.
type FileListResp struct {
	Path      string      `json:"path"`
	Home      string      `json:"home"`
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated,omitempty"`
	Error     string      `json:"error,omitempty"`
	ErrCode   string      `json:"err_code,omitempty"`
}

// FileStatReq queries metadata for a single remote path.
type FileStatReq struct {
	Path string `json:"path"`
}

// FileStatResp returns metadata for a single remote path.
type FileStatResp struct {
	Entry    *FileEntry `json:"entry,omitempty"`
	RealPath string     `json:"real_path,omitempty"`
	Error    string     `json:"error,omitempty"`
	ErrCode  string     `json:"err_code,omitempty"`
}

// FileOpenReq opens a streaming upload or download session on the agent.
type FileOpenReq struct {
	Op        string `json:"op"` // "download" | "upload"
	Path      string `json:"path"`
	Overwrite bool   `json:"overwrite,omitempty"`
	Size      int64  `json:"size,omitempty"` // -1 when unknown on chunked PUT
}

// FileOpenAck confirms whether the transfer stream is ready.
type FileOpenAck struct {
	OK      bool   `json:"ok"`
	Size    int64  `json:"size,omitempty"`
	ModTime int64  `json:"mtime,omitempty"`
	Name    string `json:"name,omitempty"`
	Error   string `json:"error,omitempty"`
	ErrCode string `json:"err_code,omitempty"`
}

// FileCloseMsg signals stream completion, commit confirmation, or cancellation.
type FileCloseMsg struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	ErrCode string `json:"err_code,omitempty"`
}

// FileMutateReq requests a filesystem mutation (mkdir, rename, or delete) from an agent.
type FileMutateReq struct {
	Op        string `json:"op"` // "mkdir" | "rename" | "delete"
	Path      string `json:"path"`
	NewName   string `json:"new_name,omitempty"`
	Recursive bool   `json:"recursive,omitempty"`
}

// FileMutateResp reports the result of a filesystem mutation request.
type FileMutateResp struct {
	OK      bool   `json:"ok"`
	Path    string `json:"path,omitempty"`
	Error   string `json:"error,omitempty"`
	ErrCode string `json:"err_code,omitempty"`
}

// AgentRuntimeConfig carries live per-node reporting & stealth parameters pushed from the panel to the agent.
type AgentRuntimeConfig struct {
	StealthReport        bool `json:"stealth_report"`
	StealthIntervalSec   int  `json:"stealth_interval_sec"`
	StealthConnThreshold int  `json:"stealth_conn_threshold"`
	StealthNoTunnel      bool `json:"stealth_no_tunnel"`
}

// RemoteFetchReq represents a remote HTTP fetch request executed by an agent.
type RemoteFetchReq struct {
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
	ETag       string            `json:"etag,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
}

// RemoteFetchResp represents the result of a remote HTTP fetch executed by an agent.
type RemoteFetchResp struct {
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// EncodeFrame serializes a frame type, 32-bit session ID, and payload into a single binary slice
// Format: [1 byte Type] [4 bytes SessionID (big-endian)] [N bytes Payload]
func EncodeFrame(frameType byte, sessionID uint32, payload []byte) []byte {
	buf := make([]byte, 5+len(payload))
	buf[0] = frameType
	binary.BigEndian.PutUint32(buf[1:5], sessionID)
	if len(payload) > 0 {
		copy(buf[5:], payload)
	}
	return buf
}

// DecodeFrame deserializes a binary frame into its header components and payload
func DecodeFrame(data []byte) (frameType byte, sessionID uint32, payload []byte, ok bool) {
	if len(data) < 5 {
		return 0, 0, nil, false
	}
	frameType = data[0]
	sessionID = binary.BigEndian.Uint32(data[1:5])
	payload = data[5:]
	return frameType, sessionID, payload, true
}

// EncodeWindowSize serializes cols and rows as two big-endian uint16 values (4 bytes total)
func EncodeWindowSize(cols, rows int) []byte {
	buf := make([]byte, 4)
	binary.BigEndian.PutUint16(buf[0:2], uint16(cols))
	binary.BigEndian.PutUint16(buf[2:4], uint16(rows))
	return buf
}

// DecodeWindowSize parses cols and rows from a 4-byte payload
func DecodeWindowSize(payload []byte) (cols, rows int, ok bool) {
	if len(payload) < 4 {
		return 120, 36, false
	}
	cols = int(binary.BigEndian.Uint16(payload[0:2]))
	rows = int(binary.BigEndian.Uint16(payload[2:4]))
	return cols, rows, true
}

// EncodeUint32 encodes a big-endian uint32 into a 4-byte slice.
func EncodeUint32(v uint32) []byte {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], v)
	return buf[:]
}

// DecodeUint32 decodes a big-endian uint32 from at least 4 bytes.
func DecodeUint32(payload []byte) (uint32, bool) {
	if len(payload) < 4 {
		return 0, false
	}
	return binary.BigEndian.Uint32(payload[:4]), true
}

// EncodeUint64 encodes a big-endian uint64 into an 8-byte slice.
func EncodeUint64(v uint64) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	return buf[:]
}

// DecodeUint64 decodes a big-endian uint64 from at least 8 bytes.
func DecodeUint64(payload []byte) (uint64, bool) {
	if len(payload) < 8 {
		return 0, false
	}
	return binary.BigEndian.Uint64(payload[:8]), true
}

// EncodeTunnelOpen encodes FrameTunnelOpen payload: [2B Port BE][1B Flags].
func EncodeTunnelOpen(port uint16, flags byte) []byte {
	var buf [3]byte
	binary.BigEndian.PutUint16(buf[0:2], port)
	buf[2] = flags
	return buf[:]
}

// DecodeTunnelOpen parses FrameTunnelOpen payload.
func DecodeTunnelOpen(payload []byte) (port uint16, flags byte, ok bool) {
	if len(payload) < 3 {
		return 0, 0, false
	}
	return binary.BigEndian.Uint16(payload[0:2]), payload[2], true
}

// EncodeTunnelStatusMsg encodes [1B Code][optional UTF-8 message] for FrameTunnelOpenAck or FrameTunnelClose.
func EncodeTunnelStatusMsg(code byte, msg string) []byte {
	buf := make([]byte, 1+len(msg))
	buf[0] = code
	if msg != "" {
		copy(buf[1:], msg)
	}
	return buf
}

// DecodeTunnelStatusMsg decodes [1B Code][optional UTF-8 message].
func DecodeTunnelStatusMsg(payload []byte) (code byte, msg string, ok bool) {
	if len(payload) < 1 {
		return 0, "", false
	}
	return payload[0], string(payload[1:]), true
}

// ParseAgentCapabilities parses comma-separated capability names from X-Agent-Capabilities.
func ParseAgentCapabilities(header string) map[string]bool {
	caps := make(map[string]bool)
	for _, raw := range strings.Split(header, ",") {
		c := strings.ToLower(strings.TrimSpace(raw))
		if c != "" {
			caps[c] = true
		}
	}
	return caps
}

// IsBulkTunnelFrame reports whether frameType travels in the ordered bulk stream lane
// (preserving stream FIFO for Data -> EOF/CloseWrite -> Close while yielding to
// heartbeats, PTY I/O, RPC handshakes, and window ack credits).
func IsBulkTunnelFrame(frameType byte) bool {
	return frameType == FrameFileData ||
		frameType == FrameFileEOF ||
		frameType == FrameFileClose ||
		frameType == FrameTunnelData ||
		frameType == FrameTunnelClose ||
		frameType == FrameTunnelCloseWrite
}

// TunnelStatusError formats a human-readable error message from a FrameTunnelOpenAck status.
func TunnelStatusError(status byte, msg string) error {
	if msg != "" {
		return fmt.Errorf("%s", msg)
	}
	switch status {
	case TunnelStatusRefused:
		return fmt.Errorf("目标端口拒绝连接")
	case TunnelStatusTimeout:
		return fmt.Errorf("连接目标端口超时")
	case TunnelStatusInvalidPort:
		return fmt.Errorf("无效端口号")
	case TunnelStatusStreamLimit:
		return fmt.Errorf("节点并发映射连接数已达上限")
	case TunnelStatusDisabled:
		return fmt.Errorf("节点当前策略禁用隧道连接")
	default:
		return fmt.Errorf("隧道打开失败 (status=%d)", status)
	}
}
