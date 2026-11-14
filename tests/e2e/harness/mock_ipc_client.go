package harness

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"
)

// Protocol Framing Constants matching specification
const (
	Magic          uint32 = 0x5159504C // "QYPL"
	Version        uint8  = 0x01
	HeaderSize            = 16
	MaxPayloadSize        = 16 * 1024 * 1024 // 16 MB
)

// MsgType defines the 1-byte message type identifier.
type MsgType uint8

const (
	TypeHandshakeReq           MsgType = 0x01
	TypeHandshakeResp          MsgType = 0x02
	TypePing                   MsgType = 0x03
	TypePong                   MsgType = 0x04
	TypeGetServerListReq       MsgType = 0x10
	TypeGetServerListResp      MsgType = 0x11
	TypeGetServerReq           MsgType = 0x12
	TypeGetServerResp          MsgType = 0x13
	TypeSubscribeMetricsReq    MsgType = 0x20
	TypeSubscribeMetricsResp   MsgType = 0x21
	TypeMetricsEvent           MsgType = 0x22
	TypeUnsubscribeMetricsReq  MsgType = 0x23
	TypeUnsubscribeMetricsResp MsgType = 0x24
	TypeStorageGetReq          MsgType = 0x30
	TypeStorageGetResp         MsgType = 0x31
	TypeStorageSetReq          MsgType = 0x32
	TypeStorageSetResp         MsgType = 0x33
	TypeStorageDeleteReq       MsgType = 0x34
	TypeStorageDeleteResp      MsgType = 0x35
	TypeStorageListReq         MsgType = 0x36
	TypeStorageListResp        MsgType = 0x37
	TypeSendNotificationReq    MsgType = 0x40
	TypeSendNotificationResp   MsgType = 0x41
	TypeShutdownReq            MsgType = 0x50
	TypeShutdownResp           MsgType = 0x51
	TypeErrorResp              MsgType = 0xF0
)

// Flag defines bit flags for the 1-byte Flags header field.
type Flag uint8

const (
	FlagNone       Flag = 0x00
	FlagJSON       Flag = 0x01
	FlagCompressed Flag = 0x02
	FlagError      Flag = 0x04
)

// Frame represents a 16-byte header IPC packet.
type Frame struct {
	Magic    uint32
	Version  uint8
	MsgType  MsgType
	Flags    Flag
	Reserved uint8
	SeqID    uint32
	Length   uint32
	Payload  []byte
}

type HandshakeReq struct {
	PluginID   string `json:"plugin_id"`
	Version    string `json:"version"`
	Token      string `json:"token"`
	AuthToken  string `json:"auth_token"`
	PID        int    `json:"pid"`
	APIVersion string `json:"api_version,omitempty"`
}

type HandshakeResp struct {
	Success      bool     `json:"success"`
	Error        string   `json:"error,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type StorageGetReq struct {
	Key string `json:"key"`
}

type StorageGetResp struct {
	Found bool   `json:"found"`
	Key   string `json:"key"`
	Value []byte `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

type StorageSetReq struct {
	Key   string `json:"key"`
	Value []byte `json:"value"`
}

type StorageSetResp struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

type StorageDeleteReq struct {
	Key string `json:"key"`
}

type StorageDeleteResp struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

type StorageListReq struct {
	Prefix string `json:"prefix"`
}

type StorageListResp struct {
	Keys  []string `json:"keys"`
	Error string   `json:"error,omitempty"`
}

type NotificationReq struct {
	Title    string         `json:"title"`
	Message  string         `json:"message"`
	Level    string         `json:"level,omitempty"`
	Event    string         `json:"event,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

type NotificationResp struct {
	Dispatched bool   `json:"dispatched"`
	Error      string `json:"error,omitempty"`
}

// MockIPCClient provides direct in-process UDS framing access for protocol testing.
type MockIPCClient struct {
	T        *testing.T
	Conn     net.Conn
	SockPath string
	seqID    uint32

	readMu  sync.Mutex
	writeMu sync.Mutex
}

// ConnectUDS establishes a direct UDS connection to sockPath.
func ConnectUDS(t *testing.T, sockPath string) *MockIPCClient {
	t.Helper()

	var conn net.Conn
	var err error
	deadline := time.Now().Add(2 * time.Second)

	for time.Now().Before(deadline) {
		conn, err = net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err != nil {
		t.Fatalf("failed to connect to UDS at %s: %v", sockPath, err)
	}

	c := &MockIPCClient{
		T:        t,
		Conn:     conn,
		SockPath: sockPath,
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	return c
}

// NextSeqID returns monotonic sequence ID.
func (c *MockIPCClient) NextSeqID() uint32 {
	c.seqID++
	return c.seqID
}

// SendFrame writes a standard 16-byte framed message.
func (c *MockIPCClient) SendFrame(msgType MsgType, flags Flag, seqID uint32, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	hdr := make([]byte, 16)
	binary.BigEndian.PutUint32(hdr[0:4], Magic)
	hdr[4] = Version
	hdr[5] = byte(msgType)
	hdr[6] = byte(flags)
	hdr[7] = 0x00 // reserved
	binary.BigEndian.PutUint32(hdr[8:12], seqID)
	binary.BigEndian.PutUint32(hdr[12:16], uint32(len(payload)))

	if _, err := c.Conn.Write(hdr); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := c.Conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

// SendRawBytes writes arbitrary bytes to the socket (useful for malformed header tests).
func (c *MockIPCClient) SendRawBytes(raw []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	_, err := c.Conn.Write(raw)
	return err
}

// ReadFrame reads a single 16-byte framed message from the connection.
func (c *MockIPCClient) ReadFrame(timeout time.Duration) (*Frame, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if timeout > 0 {
		_ = c.Conn.SetReadDeadline(time.Now().Add(timeout))
	} else {
		_ = c.Conn.SetReadDeadline(time.Time{})
	}

	hdr := make([]byte, 16)
	if _, err := io.ReadFull(c.Conn, hdr); err != nil {
		return nil, err
	}

	magicVal := binary.BigEndian.Uint32(hdr[0:4])
	if magicVal != Magic {
		return nil, fmt.Errorf("invalid magic: 0x%08X", magicVal)
	}

	versionVal := hdr[4]
	msgType := MsgType(hdr[5])
	flags := Flag(hdr[6])
	seqID := binary.BigEndian.Uint32(hdr[8:12])
	length := binary.BigEndian.Uint32(hdr[12:16])

	var payload []byte
	if length > 0 {
		if length > MaxPayloadSize {
			return nil, errors.New("payload exceeds max limit")
		}
		payload = make([]byte, length)
		if _, err := io.ReadFull(c.Conn, payload); err != nil {
			return nil, err
		}
	}

	return &Frame{
		Magic:   magicVal,
		Version: versionVal,
		MsgType: msgType,
		Flags:   flags,
		SeqID:   seqID,
		Length:  length,
		Payload: payload,
	}, nil
}

// PerformHandshake executes the standard HandshakeReq/Resp sequence.
func (c *MockIPCClient) PerformHandshake(pluginID, token string) (*HandshakeResp, error) {
	req := HandshakeReq{
		PluginID:   pluginID,
		Version:    "1.0.0",
		Token:      token,
		AuthToken:  token,
		PID:        os.Getpid(),
		APIVersion: "1.0.0",
	}
	data, _ := json.Marshal(req)
	seq := c.NextSeqID()

	if err := c.SendFrame(TypeHandshakeReq, FlagJSON, seq, data); err != nil {
		return nil, err
	}

	frame, err := c.ReadFrame(2 * time.Second)
	if err != nil {
		return nil, err
	}
	if frame.MsgType != TypeHandshakeResp {
		return nil, fmt.Errorf("expected HandshakeResp (0x02), got 0x%02X", frame.MsgType)
	}

	var resp HandshakeResp
	if err := json.Unmarshal(frame.Payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Close closes the socket connection.
func (c *MockIPCClient) Close() error {
	if c.Conn != nil {
		return c.Conn.Close()
	}
	return nil
}
