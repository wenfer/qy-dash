package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

// Minimal IPC definitions matching internal/plugin/ipc
const (
	magic              uint32 = 0x5159504C // "QYPL"
	version            uint8  = 0x01
	typeHandshakeReq          = 0x01
	typeHandshakeResp         = 0x02
	typePing                  = 0x03
	typePong                  = 0x04
	typeSubscribeReq          = 0x20
	typeSubscribeResp         = 0x21
	typeMetricsEvent          = 0x22
	typeStorageSetReq         = 0x32
	typeStorageSetResp        = 0x33
	typeShutdownReq           = 0x50
	typeShutdownResp          = 0x51
)

type BehaviorConfig struct {
	Mode                 string  `json:"mode"`                   // "normal", "crash_on_start", "crash_after_packets", "hang", "fail_init"
	CrashPacketThreshold int     `json:"crash_packet_threshold"` // crash when received packet count reaches this
	CrashSignal          string  `json:"crash_signal"`           // "SIGKILL", "SIGSEGV", or exit code like "EXIT_1"
	HandshakeDelayMs     int     `json:"handshake_delay_ms"`
	BadAuthToken         bool    `json:"bad_auth_token"`
	IgnoreSIGTERM        bool    `json:"ignore_sigterm"`
	SendCorruptMagic     bool    `json:"send_corrupt_magic"`
	SendOversizedPayload bool    `json:"send_oversized_payload"`
	HeartbeatDelayMs     int     `json:"heartbeat_delay_ms"`
	AutoWriteKVKey       string  `json:"auto_write_kv_key"`
	AutoWriteKVVal       string  `json:"auto_write_kv_val"`
	DumpEnvOnStart       bool    `json:"dump_env_on_start"`
	SpawnGrandchild      bool    `json:"spawn_grandchild"`
	GrandchildPIDFile    string  `json:"grandchild_pid_file"`
	PrintLogLines        int     `json:"print_log_lines"`
	ComputeEWMA          bool    `json:"compute_ewma"`
	EWMAAlpha            float64 `json:"ewma_alpha"`
	FlushEWMAAfterCount  int     `json:"flush_ewma_after_count"`
}

func main() {
	pluginID := os.Getenv("QY_PLUGIN_ID")
	sockPath := os.Getenv("QY_PLUGIN_SOCKET")
	authToken := os.Getenv("QY_PLUGIN_TOKEN")
	if authToken == "" {
		authToken = os.Getenv("QY_PLUGIN_AUTH_TOKEN")
	}
	dataDir := os.Getenv("QY_PLUGIN_DATA_DIR")

	// Validate required environment variables
	if sockPath == "" || authToken == "" {
		fmt.Fprintf(os.Stderr, "missing required environment variables: QY_PLUGIN_SOCKET or QY_PLUGIN_TOKEN\n")
		os.Exit(1)
	}

	// Load behavior configuration if present
	var behavior BehaviorConfig
	configPath := filepath.Join(dataDir, "mock_behavior.json")
	if data, err := os.ReadFile(configPath); err == nil {
		_ = json.Unmarshal(data, &behavior)
	} else if envBehavior := os.Getenv("QY_MOCK_BEHAVIOR"); envBehavior != "" {
		_ = json.Unmarshal([]byte(envBehavior), &behavior)
	}

	// Dump environment if requested
	if behavior.DumpEnvOnStart || os.Getenv("QY_MOCK_DUMP_ENV") == "1" {
		fmt.Printf("QY_PLUGIN_ID=%s\n", pluginID)
		fmt.Printf("QY_PLUGIN_SOCKET=%s\n", sockPath)
		fmt.Printf("QY_PLUGIN_TOKEN=%s\n", authToken)
		fmt.Printf("QY_PLUGIN_DATA_DIR=%s\n", dataDir)
		_ = os.Stdout.Sync()
	}

	// Print log lines if requested
	if behavior.PrintLogLines > 0 {
		for i := 1; i <= behavior.PrintLogLines; i++ {
			fmt.Printf("Mock plugin log line %d to stdout\n", i)
			fmt.Fprintf(os.Stderr, "Mock plugin log line %d to stderr\n", i)
		}
		_ = os.Stdout.Sync()
		_ = os.Stderr.Sync()
	}

	// Track spawned child process
	var spawnedGrandchild *exec.Cmd
	if behavior.SpawnGrandchild {
		cmd := exec.Command("/bin/sleep", "60")
		if err := cmd.Start(); err == nil {
			spawnedGrandchild = cmd
			pidBytes := []byte(strconv.Itoa(cmd.Process.Pid))

			// Write PID file for test assertions
			if behavior.GrandchildPIDFile != "" {
				_ = os.WriteFile(behavior.GrandchildPIDFile, pidBytes, 0644)
			} else if dataDir != "" {
				_ = os.WriteFile(filepath.Join(dataDir, "grandchild.pid"), pidBytes, 0644)
			}
		}
	}

	cleanupChildren := func() {
		if spawnedGrandchild != nil && spawnedGrandchild.Process != nil {
			_ = spawnedGrandchild.Process.Kill()
			_ = spawnedGrandchild.Wait()
		}
	}

	// 1. Fail init if configured
	if behavior.Mode == "fail_init" {
		cleanupChildren()
		fmt.Fprintf(os.Stderr, "initialization failed: mock failure\n")
		os.Exit(1)
	}

	// 2. Crash immediately on start if configured
	if behavior.Mode == "crash_on_start" {
		cleanupChildren()
		if behavior.CrashSignal == "SIGKILL" {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		} else if behavior.CrashSignal == "SIGSEGV" {
			*(*int)(nil) = 0
		} else {
			os.Exit(1)
		}
	}

	// 3. Setup signal trapping
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGTERM, syscall.SIGINT)

	if behavior.IgnoreSIGTERM {
		go func() {
			for range sigChan {
				// Intentionally ignore SIGTERM to test supervisor escalation to SIGKILL
			}
		}()
	} else {
		go func() {
			<-sigChan
			cleanupChildren()
			os.Exit(0)
		}()
	}

	// 4. Connect to Host UDS Socket
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		if behavior.Mode == "hang" {
			// In hang mode, keep waiting for termination signal
			for {
				time.Sleep(1 * time.Hour)
			}
		}
		cleanupChildren()
		os.Exit(1)
	}
	defer conn.Close()

	// 5. Delay handshake if configured
	if behavior.HandshakeDelayMs > 0 {
		time.Sleep(time.Duration(behavior.HandshakeDelayMs) * time.Millisecond)
	}

	// 6. Send Handshake
	sendToken := authToken
	if behavior.BadAuthToken {
		sendToken = "invalid-corrupted-token"
	}

	// Aligned protocol payload providing both "token" and "auth_token"
	handshakeBody, _ := json.Marshal(map[string]any{
		"plugin_id":  pluginID,
		"version":    "1.0.0",
		"token":      sendToken,
		"auth_token": sendToken,
		"pid":        os.Getpid(),
	})

	sendFrame(conn, typeHandshakeReq, 1, handshakeBody, behavior.SendCorruptMagic, behavior.SendOversizedPayload)

	// 7. EWMA tracking and read loop
	ewmaMap := make(map[string]float64)
	alpha := behavior.EWMAAlpha
	if alpha <= 0 {
		alpha = 0.2
	}

	flushEWMA := func() {
		seq := uint32(5000)
		for sID, rate := range ewmaMap {
			seq++
			key := fmt.Sprintf("agg:traffic:%s:hourly", sID)
			snap := map[string]any{
				"server_id": sID,
				"ewma_rate": rate,
				"timestamp": time.Now().Unix(),
			}
			snapBytes, _ := json.Marshal(snap)
			kvReq, _ := json.Marshal(map[string]any{
				"key":   key,
				"value": snapBytes,
			})
			sendFrame(conn, typeStorageSetReq, seq, kvReq, false, false)
		}
	}

	var packetCounter int64
	hdr := make([]byte, 16)

	for {
		if _, err := io.ReadFull(conn, hdr); err != nil {
			if behavior.Mode == "hang" {
				// In hang mode, keep waiting for termination signal
				for {
					time.Sleep(1 * time.Hour)
				}
			}
			break
		}
		msgType := hdr[5]
		seqID := binary.BigEndian.Uint32(hdr[8:12])
		payloadLen := binary.BigEndian.Uint32(hdr[12:16])

		var payload []byte
		if payloadLen > 0 {
			payload = make([]byte, payloadLen)
			if _, err := io.ReadFull(conn, payload); err != nil {
				if behavior.Mode == "hang" {
					for {
						time.Sleep(1 * time.Hour)
					}
				}
				break
			}
		}

		switch msgType {
		case typeHandshakeResp:
			if behavior.AutoWriteKVKey != "" {
				kvReq, _ := json.Marshal(map[string]any{
					"key":   behavior.AutoWriteKVKey,
					"value": behavior.AutoWriteKVVal,
				})
				sendFrame(conn, typeStorageSetReq, 10, kvReq, false, false)
			}
			sendFrame(conn, typeSubscribeReq, 2, []byte(`{"server_ids":[]}`), false, false)

		case typePing:
			if behavior.HeartbeatDelayMs > 0 {
				time.Sleep(time.Duration(behavior.HeartbeatDelayMs) * time.Millisecond)
			}
			sendFrame(conn, typePong, seqID, payload, false, false)

		case typeMetricsEvent:
			cnt := atomic.AddInt64(&packetCounter, 1)

			if behavior.ComputeEWMA && len(payload) > 0 {
				var ev struct {
					ServerID string  `json:"server_id"`
					BytesIn  float64 `json:"bytes_in"`
					Seq      int     `json:"seq"`
				}
				if err := json.Unmarshal(payload, &ev); err == nil && ev.ServerID != "" {
					inRate := ev.BytesIn / 1024.0
					prev := ewmaMap[ev.ServerID]
					ewmaMap[ev.ServerID] = alpha*inRate + (1.0-alpha)*prev
				}
				if behavior.FlushEWMAAfterCount > 0 && int(cnt) == behavior.FlushEWMAAfterCount {
					flushEWMA()
				}
			}

			if behavior.Mode == "crash_after_packets" && int(cnt) >= behavior.CrashPacketThreshold {
				cleanupChildren()
				if behavior.CrashSignal == "SIGKILL" {
					_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
				} else if behavior.CrashSignal == "SIGSEGV" {
					*(*int)(nil) = 0
				} else {
					os.Exit(2)
				}
			}

		case typeShutdownReq:
			sendFrame(conn, typeShutdownResp, seqID, nil, false, false)
			cleanupChildren()
			os.Exit(0)
		}
	}

	cleanupChildren()
}

func sendFrame(w io.Writer, msgType uint8, seqID uint32, payload []byte, corruptMagic, oversized bool) {
	hdr := make([]byte, 16)
	m := magic
	if corruptMagic {
		m = 0xDEADBEEF
	}
	binary.BigEndian.PutUint32(hdr[0:4], m)
	hdr[4] = version
	hdr[5] = msgType
	hdr[6] = 0x01 // FlagJSON
	hdr[7] = 0x00
	binary.BigEndian.PutUint32(hdr[8:12], seqID)

	pLen := uint32(len(payload))
	if oversized {
		pLen = 17 * 1024 * 1024 // 17 MB
	}
	binary.BigEndian.PutUint32(hdr[12:16], pLen)

	_, _ = w.Write(hdr)
	if len(payload) > 0 && !oversized {
		_, _ = w.Write(payload)
	}
}
