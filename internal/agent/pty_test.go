package agent

import (
	"strings"
	"testing"
	"time"
)

func TestStartPTY(t *testing.T) {
	pty, err := StartPTY(80, 24)
	if err != nil {
		t.Fatalf("StartPTY failed: %v", err)
	}
	defer pty.Close()

	// Send an echo command to the shell
	_, err = pty.Write([]byte("echo PTY_TEST_OK\n"))
	if err != nil {
		t.Fatalf("Failed to write to PTY: %v", err)
	}

	buf := make([]byte, 1024)
	found := false
	start := time.Now()

	for time.Since(start) < 3*time.Second {
		n, err := pty.Read(buf)
		if n > 0 {
			out := string(buf[:n])
			if strings.Contains(out, "PTY_TEST_OK") {
				found = true
				break
			}
		}
		if err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if !found {
		t.Errorf("Did not receive expected echo output from PTY shell")
	}
}
