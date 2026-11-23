package store

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
)

func TestAgentRepository(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	settingsRepo := NewSettingsRepository(db)
	agentRepo := NewAgentRepository(db, settingsRepo)

	crypto, err := config.NewCryptoService(filepath.Join(tempDir, "master.key"))
	if err != nil {
		t.Fatalf("NewCryptoService failed: %v", err)
	}

	// 1. Test AI Config Save and Get with masking
	cfg := &model.AIAgentConfig{
		BaseURL:         "https://api.openai.com/v1",
		APIKey:          "sk-test-secret-12345678",
		Model:           "gpt-4o",
		ContextWindow:   64000,
		MaxOutputTokens: 2048,
		Temperature:     0.3,
		Headers:         `{"X-Custom":"test"}`,
		PromptVersion:   "v0.2",
	}
	if err := agentRepo.SaveAIConfig(cfg, crypto); err != nil {
		t.Fatalf("SaveAIConfig failed: %v", err)
	}

	loadedCfg, err := agentRepo.GetAIConfig(crypto)
	if err != nil {
		t.Fatalf("GetAIConfig failed: %v", err)
	}
	if loadedCfg.BaseURL != cfg.BaseURL {
		t.Errorf("expected BaseURL %s, got %s", cfg.BaseURL, loadedCfg.BaseURL)
	}
	if loadedCfg.Model != cfg.Model {
		t.Errorf("expected Model %s, got %s", cfg.Model, loadedCfg.Model)
	}
	if loadedCfg.APIKey != "...5678" {
		t.Errorf("expected masked APIKey ...5678, got %s", loadedCfg.APIKey)
	}
	if loadedCfg.ContextWindow != 64000 {
		t.Errorf("expected ContextWindow 64000, got %d", loadedCfg.ContextWindow)
	}

	rawKey, err := agentRepo.GetRawAPIKey(crypto)
	if err != nil {
		t.Fatalf("GetRawAPIKey failed: %v", err)
	}
	if rawKey != "sk-test-secret-12345678" {
		t.Errorf("expected raw API key sk-test-secret-12345678, got %s", rawKey)
	}

	// 2. Test Feedback
	fb := &model.AgentFeedback{
		ID:              "fb-1",
		TraceID:         "tr-1",
		SessionID:       "sess-1",
		PlanID:          "plan-1",
		StepSeq:         1,
		Verdict:         "adopt",
		Reason:          "all good",
		Model:           "gpt-4o",
		PromptVersion:   "v0.2",
		SkillSetVersion: "v0.2",
	}
	if err := agentRepo.CreateFeedback(fb); err != nil {
		t.Fatalf("CreateFeedback failed: %v", err)
	}

	// 3. Test Trace
	trace := &model.AgentTrace{
		TraceID:        "tr-1",
		SessionID:      "sess-1",
		RequestTokens:  500,
		ResponseTokens: 200,
		Skills:         `["list_sources"]`,
		DurationMS:     150,
	}
	if err := agentRepo.RecordTrace(trace); err != nil {
		t.Fatalf("RecordTrace failed: %v", err)
	}

	// 4. Test MCP Tokens & Limit (max 5)
	for i := 1; i <= 5; i++ {
		hash := sha256.Sum256([]byte(string(rune(i))))
		token := &model.AgentMCPToken{
			ID:          string(rune('a' + i)),
			UserID:      "admin",
			TokenPrefix: "prefix",
			TokenHash:   hex.EncodeToString(hash[:]),
			Scope:       "readonly",
			TTLSec:      3600,
			ExpiresAt:   time.Now().UTC().Add(time.Hour),
			Note:        "test",
		}
		if err := agentRepo.CreateMCPToken(token); err != nil {
			t.Fatalf("CreateMCPToken %d failed: %v", i, err)
		}
	}

	// 6th token should fail
	hash6 := sha256.Sum256([]byte("6"))
	token6 := &model.AgentMCPToken{
		ID:          "token-6",
		UserID:      "admin",
		TokenPrefix: "prefix6",
		TokenHash:   hex.EncodeToString(hash6[:]),
		Scope:       "readonly",
		TTLSec:      3600,
		ExpiresAt:   time.Now().UTC().Add(time.Hour),
	}
	if err := agentRepo.CreateMCPToken(token6); err == nil {
		t.Fatalf("expected error when creating 6th active token, got nil")
	}

	// Revoke one and create again
	if err := agentRepo.RevokeMCPToken(string(rune('a' + 1))); err != nil {
		t.Fatalf("RevokeMCPToken failed: %v", err)
	}
	if err := agentRepo.CreateMCPToken(token6); err != nil {
		t.Fatalf("CreateMCPToken 6th after revoke failed: %v", err)
	}

	// 5. Test Confirmation lifecycle & replay attack prevention
	conf := &model.AgentConfirmation{
		ConfirmID:  "conf-1",
		TokenID:    "token-6",
		PlanDigest: "Create 1 rule, 1 output",
		PlanData:   `{"steps":[]}`,
		Status:     "pending",
		ExpiresAt:  time.Now().UTC().Add(5 * time.Minute),
	}
	if err := agentRepo.CreateConfirmation(conf); err != nil {
		t.Fatalf("CreateConfirmation failed: %v", err)
	}

	// Consuming before approval must fail
	if err := agentRepo.ConsumeConfirmation("conf-1"); err == nil {
		t.Fatalf("expected error consuming pending confirmation, got nil")
	}

	// Approve
	if err := agentRepo.ApproveConfirmation("conf-1"); err != nil {
		t.Fatalf("ApproveConfirmation failed: %v", err)
	}

	// Consume once succeeds
	if err := agentRepo.ConsumeConfirmation("conf-1"); err != nil {
		t.Fatalf("ConsumeConfirmation failed: %v", err)
	}

	// Consume second time (replay) must fail
	if err := agentRepo.ConsumeConfirmation("conf-1"); err == nil {
		t.Fatalf("expected replay consume confirmation to fail, got nil")
	}
}
