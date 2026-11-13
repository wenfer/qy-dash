package subscriber

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

func TestServeOutputSpecializesBuiltinNodeCredentials(t *testing.T) {
	f := newMgrFixture(t)

	// Create server first for foreign key
	srvRepo := store.NewServerRepository(f.db)
	srv := &model.Server{
		Name: "Test-Server", Host: "node1.example.com", SSHPort: 22,
		AuthType: model.AuthTypePassword, SSHUser: "root", NetworkType: model.NetworkTypeDualStack,
	}
	if err := srvRepo.Create(srv); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	// Seed a builtin node
	baseUUID := "00000000-0000-0000-0000-000000000001"
	shareLink := "vless://" + baseUUID + "@node1.example.com:443?security=reality&sni=yahoo.com&pbk=pubkey&sid=shortid#Node1 [VLESS-REALITY]"
	node := &model.XrayNode{
		ID:         "node-test-1",
		ServerID:   srv.ID,
		Protocol:   model.ProtocolVLESSReality,
		ListenPort: 443,
		UUID:       baseUUID,
		ShareLink:  shareLink,
		IsRunning:  true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := f.nodeRepo.Create(node); err != nil {
		t.Fatalf("Create node failed: %v", err)
	}

	// Create a rule with embed_local_nodes = true
	rule := &model.ConversionRule{
		ID:              "rule-local",
		Name:            "Rule with local",
		EmbedLocalNodes: true,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	if err := f.ruleRepo.Create(rule); err != nil {
		t.Fatalf("Create rule failed: %v", err)
	}

	// Create Output A
	outA := &model.SubscriptionOutput{
		ID:        "out-A",
		Name:      "Output A",
		Token:     "tok-A",
		Format:    model.OutputFormatV2ray,
		RuleIDs:   []string{rule.ID},
		Enabled:   true,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := f.outputRepo.Create(outA); err != nil {
		t.Fatalf("Create outA failed: %v", err)
	}

	// Create Output B
	outB := &model.SubscriptionOutput{
		ID:        "out-B",
		Name:      "Output B",
		Token:     "tok-B",
		Format:    model.OutputFormatV2ray,
		RuleIDs:   []string{rule.ID},
		Enabled:   true,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := f.outputRepo.Create(outB); err != nil {
		t.Fatalf("Create outB failed: %v", err)
	}

	// Serve Output A
	servedA, err := f.mgr.ServeOutput(context.Background(), outA.ID, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("ServeOutput A failed: %v", err)
	}

	// Serve Output B
	servedB, err := f.mgr.ServeOutput(context.Background(), outB.ID, model.OutputFormatV2ray)
	if err != nil {
		t.Fatalf("ServeOutput B failed: %v", err)
	}

	expectedUUIDA := DeriveSubClientUUID(outA.ID, node.ID)
	expectedUUIDB := DeriveSubClientUUID(outB.ID, node.ID)

	if expectedUUIDA == expectedUUIDB {
		t.Fatalf("UUID A and UUID B must be different")
	}

	// Verify Output A content contains expectedUUIDA and NOT baseUUID or expectedUUIDB
	decodedABytes, err := base64.StdEncoding.DecodeString(servedA.Content)
	if err != nil {
		t.Fatalf("decode base64 A failed: %v", err)
	}
	contentA := string(decodedABytes)
	if !strings.Contains(contentA, expectedUUIDA) {
		t.Fatalf("Output A should contain specialized UUID %s, got %s", expectedUUIDA, contentA)
	}
	if strings.Contains(contentA, baseUUID) {
		t.Fatalf("Output A should NOT contain raw node baseUUID %s", baseUUID)
	}

	// Verify Output B content contains expectedUUIDB and NOT baseUUID or expectedUUIDA
	decodedBBytes, err := base64.StdEncoding.DecodeString(servedB.Content)
	if err != nil {
		t.Fatalf("decode base64 B failed: %v", err)
	}
	contentB := string(decodedBBytes)
	if !strings.Contains(contentB, expectedUUIDB) {
		t.Fatalf("Output B should contain specialized UUID %s, got %s", expectedUUIDB, contentB)
	}
	if strings.Contains(contentB, expectedUUIDA) {
		t.Fatalf("Output B should NOT contain Output A's UUID %s", expectedUUIDA)
	}

	// Also verify Clash Meta format
	servedClashA, err := f.mgr.ServeOutput(context.Background(), outA.ID, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("ServeOutput ClashMeta A failed: %v", err)
	}
	if !strings.Contains(servedClashA.Content, expectedUUIDA) {
		t.Fatalf("ClashMeta A should contain %s", expectedUUIDA)
	}

	// Also verify Singbox format
	servedSingboxA, err := f.mgr.ServeOutput(context.Background(), outA.ID, model.OutputFormatSingbox)
	if err != nil {
		t.Fatalf("ServeOutput Singbox A failed: %v", err)
	}
	if !strings.Contains(servedSingboxA.Content, expectedUUIDA) {
		t.Fatalf("Singbox A should contain %s", expectedUUIDA)
	}
}

func TestServeOutputSpecializesHysteria2Credentials(t *testing.T) {
	f := newMgrFixture(t)

	srvRepo := store.NewServerRepository(f.db)
	srv := &model.Server{
		Name: "Test-Server-Hy", Host: "hy.example.com", SSHPort: 22,
		AuthType: model.AuthTypePassword, SSHUser: "root", NetworkType: model.NetworkTypeDualStack,
	}
	if err := srvRepo.Create(srv); err != nil {
		t.Fatalf("Create server failed: %v", err)
	}

	basePass := "base-secret-12345"
	shareLink := "hysteria2://" + basePass + "@hy.example.com:8443?sni=hy.example.com&insecure=1#HyNode [HYSTERIA2]"
	node := &model.XrayNode{
		ID:         "node-hy-1",
		ServerID:   srv.ID,
		Protocol:   model.ProtocolHysteria2,
		ListenPort: 8443,
		ShareLink:  shareLink,
		IsRunning:  true,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := f.nodeRepo.Create(node); err != nil {
		t.Fatalf("Create node failed: %v", err)
	}

	rule := &model.ConversionRule{
		ID:              "rule-local-hy",
		Name:            "Rule local hy",
		EmbedLocalNodes: true,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	if err := f.ruleRepo.Create(rule); err != nil {
		t.Fatalf("Create rule failed: %v", err)
	}

	outA := &model.SubscriptionOutput{
		ID:        "out-hy-A",
		Name:      "Output Hy A",
		Token:     "tok-hy-A",
		Format:    model.OutputFormatClashMeta,
		RuleIDs:   []string{rule.ID},
		Enabled:   true,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := f.outputRepo.Create(outA); err != nil {
		t.Fatalf("Create outA failed: %v", err)
	}

	outB := &model.SubscriptionOutput{
		ID:        "out-hy-B",
		Name:      "Output Hy B",
		Token:     "tok-hy-B",
		Format:    model.OutputFormatClashMeta,
		RuleIDs:   []string{rule.ID},
		Enabled:   true,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := f.outputRepo.Create(outB); err != nil {
		t.Fatalf("Create outB failed: %v", err)
	}

	servedClashA, err := f.mgr.ServeOutput(context.Background(), outA.ID, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("ServeOutput ClashMeta A failed: %v", err)
	}
	servedClashB, err := f.mgr.ServeOutput(context.Background(), outB.ID, model.OutputFormatClashMeta)
	if err != nil {
		t.Fatalf("ServeOutput ClashMeta B failed: %v", err)
	}

	expectedPassA := DeriveSubClientPassword(outA.ID, node.ID, basePass)
	expectedPassB := DeriveSubClientPassword(outB.ID, node.ID, basePass)

	if expectedPassA == expectedPassB {
		t.Fatalf("Password A and B must differ")
	}
	if !strings.Contains(servedClashA.Content, expectedPassA) {
		t.Fatalf("Clash A should contain %s", expectedPassA)
	}
	if strings.Contains(servedClashA.Content, basePass) {
		t.Fatalf("Clash A should NOT contain raw basePass %s", basePass)
	}
	if !strings.Contains(servedClashB.Content, expectedPassB) {
		t.Fatalf("Clash B should contain %s", expectedPassB)
	}
	if strings.Contains(servedClashB.Content, expectedPassA) {
		t.Fatalf("Clash B should NOT contain expectedPassA %s", expectedPassA)
	}
}
