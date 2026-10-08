package model

import (
	"bytes"
	"testing"
)

func TestMultiplexFrameEncoding(t *testing.T) {
	payload := []byte("hello world terminal output")
	sessionID := uint32(42)

	encoded := EncodeFrame(FrameTermData, sessionID, payload)
	if len(encoded) != 5+len(payload) {
		t.Fatalf("unexpected encoded length: %d", len(encoded))
	}

	frameType, sid, decPayload, ok := DecodeFrame(encoded)
	if !ok {
		t.Fatalf("decode failed")
	}
	if frameType != FrameTermData {
		t.Errorf("expected frame type %x, got %x", FrameTermData, frameType)
	}
	if sid != sessionID {
		t.Errorf("expected session id %d, got %d", sessionID, sid)
	}
	if !bytes.Equal(decPayload, payload) {
		t.Errorf("payload mismatch")
	}
}

func TestWindowSizeEncoding(t *testing.T) {
	cols, rows := 140, 48
	payload := EncodeWindowSize(cols, rows)
	decCols, decRows, ok := DecodeWindowSize(payload)
	if !ok {
		t.Fatalf("decode window size failed")
	}
	if decCols != cols || decRows != rows {
		t.Errorf("expected %dx%d, got %dx%d", cols, rows, decCols, decRows)
	}
}
