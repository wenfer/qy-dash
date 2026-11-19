package subscriber

import (
	"context"
	"encoding/base64"
	"testing"

	"qy-dash/internal/model"
)

func TestSourcePrefixAnnotate(t *testing.T) {
	nodes := []model.ProxyNode{
		{Name: "香港 01", Protocol: "vless", Host: "hk01.example.com", Port: 443},
		{Name: "日本 01", Protocol: "hysteria2", Host: "jp01.example.com", Port: 4443},
	}

	annotated := annotate(nodes, "src-1", "机场A", 1, "[VIP] ")
	if len(annotated) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(annotated))
	}
	if annotated[0].Name != "[VIP] 香港 01" {
		t.Errorf("expected '[VIP] 香港 01', got %q", annotated[0].Name)
	}
	if annotated[1].Name != "[VIP] 日本 01" {
		t.Errorf("expected '[VIP] 日本 01', got %q", annotated[1].Name)
	}

	// 空前缀不应改变节点名称
	nodesNoPrefix := []model.ProxyNode{
		{Name: "美国 01", Protocol: "trojan", Host: "us01.example.com", Port: 443},
	}
	annotatedNoPrefix := annotate(nodesNoPrefix, "src-2", "机场B", 2, "")
	if annotatedNoPrefix[0].Name != "美国 01" {
		t.Errorf("expected '美国 01', got %q", annotatedNoPrefix[0].Name)
	}
}

func TestSourceConfigFingerprintIncludesPrefix(t *testing.T) {
	src1 := &model.SubscriptionSource{
		ID:         "src-1",
		Name:       "主力机场",
		Prefix:     "[专线] ",
		SourceType: model.SubSourceRemote,
		Format:     model.SubFormatAuto,
		Enabled:    true,
		SortOrder:  1,
		URLPlain:   "https://example.com/sub",
		TimeoutSec: 15,
	}

	src2 := &model.SubscriptionSource{
		ID:         "src-1",
		Name:       "主力机场",
		Prefix:     "[BGP] ",
		SourceType: model.SubSourceRemote,
		Format:     model.SubFormatAuto,
		Enabled:    true,
		SortOrder:  1,
		URLPlain:   "https://example.com/sub",
		TimeoutSec: 15,
	}

	srcNoPrefix := &model.SubscriptionSource{
		ID:         "src-1",
		Name:       "主力机场",
		Prefix:     "",
		SourceType: model.SubSourceRemote,
		Format:     model.SubFormatAuto,
		Enabled:    true,
		SortOrder:  1,
		URLPlain:   "https://example.com/sub",
		TimeoutSec: 15,
	}

	fp1 := sourceConfigFingerprint(src1)
	fp2 := sourceConfigFingerprint(src2)
	fpNoPrefix := sourceConfigFingerprint(srcNoPrefix)

	if fp1 == fp2 {
		t.Fatalf("different prefixes should produce different fingerprints: fp1=%s fp2=%s", fp1, fp2)
	}
	if fp1 == fpNoPrefix {
		t.Fatalf("prefix vs empty prefix should produce different fingerprints: fp1=%s fpNoPrefix=%s", fp1, fpNoPrefix)
	}
}

func TestSourcePrefixPreviewAndMerge(t *testing.T) {
	f := newMgrFixture(t)

	rawBody := base64.StdEncoding.EncodeToString([]byte("vless://user@1.1.1.1:443?security=none#HK-01\nvless://user@2.2.2.2:443?security=none#JP-01\n"))
	url := f.newUpstream(t, rawBody)

	src := &model.SubscriptionSource{
		Name:       "测试前缀源",
		Prefix:     "[前缀] ",
		SourceType: model.SubSourceRemote,
		URLPlain:   url,
		Format:     model.SubFormatV2ray,
		Enabled:    true,
		TimeoutSec: 15,
	}
	if err := f.sourceRepo.Create(src); err != nil {
		t.Fatalf("create source failed: %v", err)
	}

	// 1. 测试 PreviewSource
	preview := f.mgr.PreviewSource(context.Background(), src.ID)
	if !preview.OK {
		t.Fatalf("preview failed: %s", preview.Error)
	}
	if len(preview.Samples) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(preview.Samples))
	}
	if preview.Samples[0].Name != "[前缀] HK-01" {
		t.Errorf("expected sample name '[前缀] HK-01', got %q", preview.Samples[0].Name)
	}
	if preview.Samples[1].Name != "[前缀] JP-01" {
		t.Errorf("expected sample name '[前缀] JP-01', got %q", preview.Samples[1].Name)
	}

	// 2. 测试 nodesOfSource 与 mergeNodes 输出
	nodes, degraded, err := f.mgr.nodesOfSource(context.Background(), src)
	if err != nil {
		t.Fatalf("nodesOfSource failed: %v", err)
	}
	if degraded {
		t.Fatalf("expected non-degraded nodes")
	}
	if len(nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(nodes))
	}
	if nodes[0].Name != "[前缀] HK-01" {
		t.Errorf("expected '[前缀] HK-01', got %q", nodes[0].Name)
	}
	if nodes[1].Name != "[前缀] JP-01" {
		t.Errorf("expected '[前缀] JP-01', got %q", nodes[1].Name)
	}
}
