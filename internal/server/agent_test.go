package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qy-xray/internal/config"
	"qy-xray/internal/model"
	"qy-xray/internal/probe"
	"qy-xray/internal/store"
)

func setupAgentTestServer(t *testing.T) (*Server, *store.ServerRepository) {
	db, err := store.InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	serverRepo := store.NewServerRepository(db)
	nodeRepo := store.NewNodeRepository(db)
	settingsRepo := store.NewSettingsRepository(db)
	crypto, _ := config.NewCryptoService("test-secret-key-32-bytes-long!!")
	probeManager := probe.NewManager(serverRepo, nodeRepo, crypto, 1*time.Second)

	cfg := Config{
		Secret:  "test-agent-secret",
		WebUser: "admin",
		WebPass: "admin123",
	}

	srv := NewServer(cfg, serverRepo, nodeRepo, settingsRepo, crypto, probeManager)
	return srv, serverRepo
}

func TestAgentInstallScriptEndpoint(t *testing.T) {
	srv, _ := setupAgentTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Host = "panel.test.com:2026"
	rec := httptest.NewRecorder()

	srv.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()
	if !bytes.Contains([]byte(body), []byte("SERVER_URL=\"http://panel.test.com:2026\"")) {
		t.Errorf("script does not contain expected server url: %s", body)
	}
	if !bytes.Contains([]byte(body), []byte("qy-agent")) {
		t.Errorf("script does not mention qy-agent")
	}
	if !bytes.Contains([]byte(body), []byte("#!/bin/sh")) {
		t.Errorf("script does not use #!/bin/sh shebang")
	}
	if !bytes.Contains([]byte(body), []byte("rc-service")) || !bytes.Contains([]byte(body), []byte("/etc/init.d/qy-agent")) {
		t.Errorf("script does not contain Alpine OpenRC support")
	}
	if bytes.Contains([]byte(body), []byte("[[")) {
		t.Errorf("script contains non-POSIX [[ syntax")
	}
	if bytes.Contains([]byte(body), []byte("$EUID")) {
		t.Errorf("script contains bash-specific $EUID")
	}
	if bytes.Contains([]byte(body), []byte("&>/dev/null")) {
		t.Errorf("script contains non-POSIX &>/dev/null redirection")
	}
}

func TestAgentReportAndAutoRegister(t *testing.T) {
	srv, serverRepo := setupAgentTestServer(t)

	report := model.AgentReport{
		ClientID: "test-node-12345",
		Secret:   "test-agent-secret",
		Name:     "HK-Node-01",
		IPv4:     "103.1.2.3",
		Stats: &model.ProbeStats{
			HostName:      "debian-vps",
			OS:            "Debian 12",
			Kernel:        "6.1.0",
			Arch:          "amd64",
			CPUModel:      "Intel Xeon",
			CPUCores:      2,
			UptimeSeconds: 3600,
			CPUPercent:    15.5,
			MemTotal:      2048 * 1024 * 1024,
			MemUsed:       512 * 1024 * 1024,
			MemPercent:    25.0,
			PingLatencyMs: 12,
		},
	}

	payload, _ := json.Marshal(report)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/report", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	srv.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify server was auto-registered in repository
	s, err := serverRepo.GetByID("test-node-12345")
	if err != nil || s == nil {
		t.Fatalf("node test-node-12345 not found in repository: %v", err)
	}

	if s.Name != "HK-Node-01" {
		t.Errorf("expected name HK-Node-01, got %s", s.Name)
	}
	if s.AuthType != model.AuthTypeAgent {
		t.Errorf("expected AuthTypeAgent, got %s", s.AuthType)
	}
	if s.Status != model.ServerStatusOnline {
		t.Errorf("expected online status, got %s", s.Status)
	}
}

func TestAgentHubPassiveTerminal(t *testing.T) {
	srv, _ := setupAgentTestServer(t)

	// Initially offline
	if srv.agentHub.IsAgentOnline("test-client-1") {
		t.Errorf("expected agent to be offline initially")
	}

	// Requesting terminal when offline should fail immediately
	_, _, err := srv.agentHub.CreateTerminalSession("test-client-1", nil, 120, 36)
	if err == nil {
		t.Fatalf("expected error when requesting terminal from offline agent, got nil")
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		v1   string
		v2   string
		want int
	}{
		{"2.0.6", "2.0.5", 1},
		{"2.0.6", "2.0.6", 0},
		{"2.0.5", "2.0.6", -1},
		{"v2.0.6", "2.0.5", 1},
		{"2.0.6", "v2.0.6", 0},
		{"2.1.0", "2.0.9", 1},
		{"2.0.6", "2.1.0", -1},
		{"2.0.6", "dev", 0},
		{"dev", "dev", 0},
		{"", "2.0.6", 0},
	}

	for _, tc := range tests {
		got := compareVersions(tc.v1, tc.v2)
		if got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.v1, tc.v2, got, tc.want)
		}
	}
}
