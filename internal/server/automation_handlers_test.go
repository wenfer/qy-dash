package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func TestAutomationFleetCronAndHealAPI(t *testing.T) {
	srv, cleanup := setupTestServer(t)
	defer cleanup()

	router := srv.Router()

	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin123",
	})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var loginResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginResp); err != nil || loginResp.Token == "" {
		t.Fatalf("parse login token failed: %v", err)
	}

	authedReq := func(method, target string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, target, &buf)
		req.Header.Set("Authorization", "Bearer "+loginResp.Token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Create 2 servers and 1 script
	s1 := &model.Server{
		ID:          "auto-srv-1",
		Name:        "HK-Auto-1",
		Host:        "10.0.0.1",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		CountryCode: "HK",
		Status:      model.ServerStatusOnline,
	}
	s2 := &model.Server{
		ID:          "auto-srv-2",
		Name:        "JP-Auto-2",
		Host:        "10.0.0.2",
		SSHPort:     22,
		AuthType:    model.AuthTypeAgent,
		NetworkType: model.NetworkTypeIPv4Only,
		CountryCode: "JP",
		Status:      model.ServerStatusOnline,
	}
	if err := srv.serverRepo.Create(s1); err != nil {
		t.Fatalf("create s1: %v", err)
	}
	if err := srv.serverRepo.Create(s2); err != nil {
		t.Fatalf("create s2: %v", err)
	}

	sc := &model.ShellScript{
		Name:       "fleet-uname",
		Content:    "#!/bin/sh\nuname -n\n",
		SourceType: model.ScriptSourceManual,
	}
	if err := srv.scriptRepo.CreateScript(sc); err != nil {
		t.Fatalf("create script: %v", err)
	}

	srv.runnerProvider = func(ctx context.Context, target *model.Server) (func(string) (string, error), string, error) {
		return func(script string) (string, error) {
			return "ok:" + target.Name + "\n", nil
		}, "", nil
	}

	// 1. Fleet Run (sync JSON)
	fleetRec := authedReq(http.MethodPost, "/api/v1/automation/fleet/run", model.FleetRunRequest{
		Action:      model.FleetActionRunScript,
		ScriptID:    sc.ID,
		ServerIDs:   []string{s1.ID, s2.ID},
		Concurrency: 2,
		TimeoutSec:  30,
	})
	if fleetRec.Code != http.StatusOK {
		t.Fatalf("fleet run failed: %d %s", fleetRec.Code, fleetRec.Body.String())
	}
	var job model.FleetJob
	if err := json.Unmarshal(fleetRec.Body.Bytes(), &job); err != nil {
		t.Fatalf("decode fleet job: %v", err)
	}
	if job.TotalCount != 2 || job.SuccessCount != 2 || job.Status != model.FleetStatusSuccess {
		t.Fatalf("unexpected fleet job summary: %+v", job)
	}

	// 2. Fleet Run (SSE stream)
	streamRec := authedReq(http.MethodPost, "/api/v1/automation/fleet/run?stream=1", model.FleetRunRequest{
		Action:      model.FleetActionRunScript,
		ScriptID:    sc.ID,
		CountryCodes: []string{"HK"},
		Concurrency: 1,
		TimeoutSec:  30,
	})
	if streamRec.Code != http.StatusOK {
		t.Fatalf("fleet stream failed: %d %s", streamRec.Code, streamRec.Body.String())
	}
	streamBody := streamRec.Body.String()
	if !strings.Contains(streamBody, "event: job_start") || !strings.Contains(streamBody, "event: job_done") {
		t.Fatalf("expected SSE events in stream output, got: %s", streamBody)
	}

	// 3. Cron validation + CRUD
	badCronRec := authedReq(http.MethodPost, "/api/v1/automation/cron", map[string]any{
		"name":      "Bad Cron",
		"cron_expr": "invalid-expr",
		"action":    model.FleetActionCleanDisk,
	})
	if badCronRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid cron, got %d", badCronRec.Code)
	}

	goodCronRec := authedReq(http.MethodPost, "/api/v1/automation/cron", map[string]any{
		"name":        "Daily Check",
		"cron_expr":   "0 4 * * *",
		"action":      model.FleetActionRunScript,
		"script_id":   sc.ID,
		"server_ids":  []string{s1.ID},
		"enabled":     true,
		"concurrency": 2,
		"timeout_sec": 30,
	})
	if goodCronRec.Code != http.StatusCreated {
		t.Fatalf("create cron failed: %d %s", goodCronRec.Code, goodCronRec.Body.String())
	}
	var cronTask model.OpsCronTask
	_ = json.Unmarshal(goodCronRec.Body.Bytes(), &cronTask)
	if cronTask.NextRunAt == nil {
		t.Fatalf("expected next_run_at to be populated")
	}

	// 4. Heal rule enforces server-side risk level even if client tries to spoof "safe"
	createRuleRec := authedReq(http.MethodPost, "/api/v1/automation/heal/rules", map[string]any{
		"name":         "GFW Auto Quarantine",
		"enabled":      true,
		"trigger_type": model.HealTriggerGFWBlocked,
		"action":       model.HealActionDisableSubNode,
		"risk_level":   "safe", // attempted spoof
		"cooldown_min": 5,
	})
	if createRuleRec.Code != http.StatusCreated {
		t.Fatalf("create heal rule failed: %d %s", createRuleRec.Code, createRuleRec.Body.String())
	}
	var healRule model.HealRule
	_ = json.Unmarshal(createRuleRec.Body.Bytes(), &healRule)
	if healRule.RiskLevel != model.RiskLevelMutating || healRule.ExecMode != model.HealExecConfirm {
		t.Fatalf("expected server to force mutating/confirm, got risk=%s mode=%s", healRule.RiskLevel, healRule.ExecMode)
	}

	// 5. Trigger GFW blocked -> creates pending_approval -> approve via HTTP API
	gfwRec := authedReq(http.MethodPost, "/api/v1/servers/"+s1.ID+"/gfw-status", map[string]any{
		"ipv4_status": model.GFWStatusBlocked,
	})
	if gfwRec.Code != http.StatusOK {
		t.Fatalf("gfw-status update failed: %d %s", gfwRec.Code, gfwRec.Body.String())
	}

	var pendingRunID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runsRec := authedReq(http.MethodGet, "/api/v1/automation/heal/runs?status=pending_approval&rule_id="+healRule.ID, nil)
		if runsRec.Code == http.StatusOK {
			var runs []model.HealRun
			_ = json.Unmarshal(runsRec.Body.Bytes(), &runs)
			if len(runs) > 0 {
				pendingRunID = runs[0].ID
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if pendingRunID == "" {
		t.Fatalf("expected pending_approval run after GFW blocked transition")
	}

	summaryRec := authedReq(http.MethodGet, "/api/v1/automation/summary", nil)
	if summaryRec.Code != http.StatusOK {
		t.Fatalf("summary failed: %d", summaryRec.Code)
	}
	var sum model.AutomationSummary
	_ = json.Unmarshal(summaryRec.Body.Bytes(), &sum)
	if sum.PendingApprovals < 1 {
		t.Fatalf("expected at least 1 pending approval in summary, got %+v", sum)
	}

	approveRec := authedReq(http.MethodPost, "/api/v1/automation/heal/runs/"+pendingRunID+"/approve", nil)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve heal run failed: %d %s", approveRec.Code, approveRec.Body.String())
	}
	var approved model.HealRun
	_ = json.Unmarshal(approveRec.Body.Bytes(), &approved)
	if approved.Status != model.HealRunSuccess {
		t.Fatalf("expected approved heal run to succeed, got %+v", approved)
	}
}
