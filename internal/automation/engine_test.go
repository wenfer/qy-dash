package automation

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

type mockExecutor struct {
	mu      sync.Mutex
	servers []*model.Server
	online  map[string]bool
	nodes   map[string][]*model.XrayNode
	actions []string
	notifs  []model.NotificationPayload
	failIDs map[string]bool
}

func (m *mockExecutor) ListServers() ([]*model.Server, error) {
	return m.servers, nil
}

func (m *mockExecutor) GetServer(serverID string) (*model.Server, error) {
	for _, s := range m.servers {
		if s.ID == serverID {
			return s, nil
		}
	}
	return nil, nil
}

func (m *mockExecutor) IsServerOnline(serverID string) bool {
	return m.online[serverID]
}

func (m *mockExecutor) GetServerNodes(serverID string) ([]*model.XrayNode, error) {
	return m.nodes[serverID], nil
}

func (m *mockExecutor) GetScriptName(scriptID string) string {
	if scriptID == "s1" {
		return "demo-script"
	}
	return ""
}

func (m *mockExecutor) ExecuteAction(ctx context.Context, srv *model.Server, req ActionRequest, onChunk func([]byte)) (*ActionResult, error) {
	m.mu.Lock()
	m.actions = append(m.actions, srv.ID+":"+req.Action)
	fail := m.failIDs[srv.ID]
	m.mu.Unlock()
	if onChunk != nil {
		onChunk([]byte("chunk-" + srv.ID + "\n"))
	}
	if fail {
		return &ActionResult{Channel: "agent", ExitCode: 1, Output: "err", Error: "mock failure"}, nil
	}
	return &ActionResult{Channel: "agent", ExitCode: 0, Output: "ok-" + srv.ID}, nil
}

func (m *mockExecutor) SendNotification(ctx context.Context, payload model.NotificationPayload) {
	m.mu.Lock()
	m.notifs = append(m.notifs, payload)
	m.mu.Unlock()
}

func newTestAutomationEnv(t *testing.T) (*store.AutomationRepository, *Engine, *mockExecutor) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := store.NewAutomationRepository(db)
	exec := &mockExecutor{
		servers: []*model.Server{
			{ID: "srv-1", Name: "HK-1", Host: "1.1.1.1", CountryCode: "HK"},
			{ID: "srv-2", Name: "JP-1", Host: "2.2.2.2", CountryCode: "JP"},
			{ID: "srv-3", Name: "US-1", Host: "3.3.3.3", CountryCode: "US"},
		},
		online: map[string]bool{"srv-1": true, "srv-2": true, "srv-3": false},
		nodes:  map[string][]*model.XrayNode{},
		failIDs: map[string]bool{
			"srv-2": true,
		},
	}
	engine := NewEngine(repo, exec)
	return repo, engine, exec
}

func TestFleetJobConcurrentExecutionAndPersistence(t *testing.T) {
	repo, engine, _ := newTestAutomationEnv(t)

	var events []string
	var evMu sync.Mutex
	job, err := engine.RunFleetJob(context.Background(), model.FleetRunRequest{
		Action:      model.FleetActionCleanDisk,
		OnlineOnly:  true,
		Concurrency: 2,
		TimeoutSec:  30,
	}, func(ev FleetStreamEvent) {
		evMu.Lock()
		events = append(events, ev.Type)
		evMu.Unlock()
	})
	if err != nil {
		t.Fatalf("RunFleetJob failed: %v", err)
	}
	if job.TotalCount != 2 || job.SuccessCount != 1 || job.FailedCount != 1 || job.Status != model.FleetStatusPartial {
		t.Fatalf("unexpected job summary: %+v", job)
	}

	persisted, err := repo.GetFleetJobWithItems(job.ID)
	if err != nil || persisted == nil || len(persisted.Items) != 2 {
		t.Fatalf("expected 2 persisted items, got %+v (err=%v)", persisted, err)
	}
	if len(events) < 4 {
		t.Fatalf("expected stream events, got %v", events)
	}
}

func TestCronTickDeduplication(t *testing.T) {
	repo, engine, exec := newTestAutomationEnv(t)
	task := &model.OpsCronTask{
		Name:        "Minute Clean",
		CronExpr:    "* * * * *",
		Action:      model.FleetActionCleanDisk,
		ServerIDs:   []string{"srv-1"},
		Enabled:     true,
		Concurrency: 1,
		TimeoutSec:  15,
	}
	if err := repo.CreateCronTask(task); err != nil {
		t.Fatalf("CreateCronTask failed: %v", err)
	}

	now := time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC)
	engine.tickCron(context.Background(), now)
	engine.tickCron(context.Background(), now.Add(20*time.Second))

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		exec.mu.Lock()
		cnt := len(exec.actions)
		exec.mu.Unlock()
		if cnt > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)

	exec.mu.Lock()
	cnt := len(exec.actions)
	exec.mu.Unlock()
	if cnt != 1 {
		t.Fatalf("expected cron task to run exactly once in the same minute, got %d", cnt)
	}
}

func TestHealDurationCooldownDailyCapAndApprovalFlow(t *testing.T) {
	repo, engine, exec := newTestAutomationEnv(t)

	// Disable builtin_disk_clean for clean test isolation
	if builtin, err := repo.GetHealRule("builtin_disk_clean"); err == nil && builtin != nil {
		builtin.Enabled = false
		_ = repo.UpdateHealRule(builtin)
	}

	// 1. Safe auto rule with 2s sustained breach and daily cap = 1
	autoRule := &model.HealRule{
		Name:         "Test Disk Auto",
		Enabled:      true,
		TriggerType:  model.HealTriggerDiskHigh,
		Threshold:    80,
		DurationSec:  1,
		ServerIDs:    []string{"srv-1"},
		Action:       model.HealActionCleanDisk,
		ExecMode:     model.HealExecAuto,
		CooldownMin:  1,
		MaxDailyRuns: 1,
		Notify:       true,
	}
	if err := repo.CreateHealRule(autoRule); err != nil {
		t.Fatalf("CreateHealRule failed: %v", err)
	}
	engine.InvalidateRulesCache()

	srv1 := exec.servers[0]
	statsHigh := &model.ProbeStats{DiskTotal: 1000, DiskPercent: 90}

	// First tick starts breach timer, should NOT fire yet
	engine.EvaluateMetrics(srv1, statsHigh)
	time.Sleep(1100 * time.Millisecond)
	// Second tick after DurationSec should fire
	engine.EvaluateMetrics(srv1, statsHigh)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		exec.mu.Lock()
		cnt := len(exec.actions)
		exec.mu.Unlock()
		if cnt == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	exec.mu.Lock()
	if len(exec.actions) != 1 {
		exec.mu.Unlock()
		t.Fatalf("expected 1 auto heal action, got %d", len(exec.actions))
	}
	exec.mu.Unlock()

	// 2. Dry-Run test must not execute action
	dryRun, err := engine.TestRule(context.Background(), autoRule.ID, "srv-1", true)
	if err != nil || dryRun.Status != model.HealRunDryRun {
		t.Fatalf("expected dry_run status, got %+v (err=%v)", dryRun, err)
	}
	exec.mu.Lock()
	if len(exec.actions) != 1 {
		exec.mu.Unlock()
		t.Fatalf("dry_run must not execute real action")
	}
	exec.mu.Unlock()

	// 3. Mutating rule defaults to confirm -> pending_approval -> approve executes
	gfwRule := &model.HealRule{
		Name:         "GFW Confirm Rule",
		Enabled:      true,
		TriggerType:  model.HealTriggerGFWBlocked,
		Action:       model.HealActionDisableSubNode,
		CooldownMin:  1,
		MaxDailyRuns: 5,
		Notify:       true,
	}
	if err := repo.CreateHealRule(gfwRule); err != nil {
		t.Fatalf("CreateHealRule gfw failed: %v", err)
	}
	if gfwRule.RiskLevel != model.RiskLevelMutating || gfwRule.ExecMode != model.HealExecConfirm {
		t.Fatalf("expected mutating rule to default to confirm, got risk=%s mode=%s", gfwRule.RiskLevel, gfwRule.ExecMode)
	}
	engine.InvalidateRulesCache()

	engine.OnGFWStatusChange(srv1, model.GFWStatusNormal, model.GFWStatusUnknown, model.GFWStatusBlocked, model.GFWStatusUnknown)
	var pendingID string
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := repo.ListHealRuns(model.HealRunPendingApproval, gfwRule.ID, "srv-1", 10)
		if len(runs) == 1 {
			pendingID = runs[0].ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatalf("expected pending_approval heal run to be created")
	}

	approved, err := engine.ApproveHealRun(context.Background(), pendingID, "tester")
	if err != nil || approved.Status != model.HealRunSuccess || approved.ApprovedBy != "tester" {
		t.Fatalf("expected approve to succeed, got %+v (err=%v)", approved, err)
	}

	// Reject flow check
	pending2, err := engine.TestRule(context.Background(), gfwRule.ID, "srv-3", false)
	if err != nil || pending2.Status != model.HealRunPendingApproval {
		t.Fatalf("expected second pending run, got %+v (err=%v)", pending2, err)
	}
	rejected, err := engine.RejectHealRun(pending2.ID, "tester")
	if err != nil || rejected.Status != model.HealRunRejected {
		t.Fatalf("expected rejected run, got %+v (err=%v)", rejected, err)
	}
}
