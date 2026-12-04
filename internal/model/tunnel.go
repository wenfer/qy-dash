package model

import "encoding/binary"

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
)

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
