package subscriber

import (
	"context"
	"encoding/base64"
	"testing"

	"qy-dash/internal/model"
)

func TestSourceEffectivePrefix(t *testing.T) {
	// 1. 显式配置前缀
	srcWithPrefix := &model.SubscriptionSource{
		Name:   "主力机场",
		Prefix: "[VIP] ",
	}
	if srcWithPrefix.EffectivePrefix() != "[VIP] " {
		t.Errorf("expected '[VIP] ', got %q", srcWithPrefix.EffectivePrefix())
	}

	// 2. 未填写前缀（空字符串）默认使用包装后的 Name 作为前缀
	srcNoPrefix := &model.SubscriptionSource{
		Name:   "主力机场",
		Prefix: "",
	}
	if srcNoPrefix.EffectivePrefix() != "[主力机场]" {
		t.Errorf("expected '[主力机场]', got %q", srcNoPrefix.EffectivePrefix())
	}

	// 3. 纯空白字符视同未填写，默认使用包装后的 Name 作为前缀
	srcWhitespacePrefix := &model.SubscriptionSource{
		Name:   "主力机场",
		Prefix: "   ",
	}
	if srcWhitespacePrefix.EffectivePrefix() != "[主力机场]" {
		t.Errorf("expected '[主力机场]', got %q", srcWhitespacePrefix.EffectivePrefix())
	}

	// 4. nil 指针防御
	var nilSrc *model.SubscriptionSource
	if nilSrc.EffectivePrefix() != "" {
		t.Errorf("expected empty string for nil source, got %q", nilSrc.EffectivePrefix())
	}

	// 5. 若名称已包含方括号包装，避免二次包装
	srcAlreadyBracketed := &model.SubscriptionSource{
		Name:   "[主力机场]",
		Prefix: "",
	}
	if srcAlreadyBracketed.EffectivePrefix() != "[主力机场]" {
		t.Errorf("expected '[主力机场]', got %q", srcAlreadyBracketed.EffectivePrefix())
	}

	srcFullWidthBracketed := &model.SubscriptionSource{
		Name:   "【主力机场】",
		Prefix: "",
	}
	if srcFullWidthBracketed.EffectivePrefix() != "【主力机场】" {
		t.Errorf("expected '【主力机场】', got %q", srcFullWidthBracketed.EffectivePrefix())
	}

	// 6. 显式填写未带方括号前缀，自动包装为 [前缀]
	srcUnbracketed := &model.SubscriptionSource{
		Name:   "主力机场",
		Prefix: "scrapper",
	}
	if srcUnbracketed.EffectivePrefix() != "[scrapper]" {
		t.Errorf("expected '[scrapper]', got %q", srcUnbracketed.EffectivePrefix())
	}
}

func TestSourcePrefixAnnotate(t *testing.T) {
	nodes := []model.ProxyNode{
		{Name: "香港 01", Protocol: "vless", Host: "hk01.example.com", Port: 443},
		{Name: "日本 01", Protocol: "hysteria2", Host: "jp01.example.com", Port: 4443},
	}

	// 带有显式前缀
	srcWithPrefix := &model.SubscriptionSource{Name: "机场A", Prefix: "[VIP] "}
	annotated := annotate(nodes, "src-1", srcWithPrefix.Name, 1, srcWithPrefix.EffectivePrefix())
	if len(annotated) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(annotated))
	}
	if annotated[0].Name != "[VIP] 香港 01" {
		t.Errorf("expected '[VIP] 香港 01', got %q", annotated[0].Name)
	}
	if annotated[1].Name != "[VIP] 日本 01" {
		t.Errorf("expected '[VIP] 日本 01', got %q", annotated[1].Name)
	}

	// 未填写前缀，默认使用包装后的 Name 作为前缀
	srcNoPrefix := &model.SubscriptionSource{Name: "机场B", Prefix: ""}
	nodesNoPrefix := []model.ProxyNode{
		{Name: "美国 01", Protocol: "trojan", Host: "us01.example.com", Port: 443},
	}
	annotatedNoPrefix := annotate(nodesNoPrefix, "src-2", srcNoPrefix.Name, 2, srcNoPrefix.EffectivePrefix())
	if annotatedNoPrefix[0].Name != "[机场B]美国 01" {
		t.Errorf("expected '[机场B]美国 01', got %q", annotatedNoPrefix[0].Name)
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

	// 1. 显式前缀源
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

	// 2. 未填写前缀的源：自动以包装后的源名称作为前缀
	srcDefault := &model.SubscriptionSource{
		Name:       "备用源",
		Prefix:     "",
		SourceType: model.SubSourceRemote,
		URLPlain:   url,
		Format:     model.SubFormatV2ray,
		Enabled:    true,
		TimeoutSec: 15,
	}
	if err := f.sourceRepo.Create(srcDefault); err != nil {
		t.Fatalf("create default prefix source failed: %v", err)
	}

	previewDefault := f.mgr.PreviewSource(context.Background(), srcDefault.ID)
	if !previewDefault.OK {
		t.Fatalf("preview failed: %s", previewDefault.Error)
	}
	if len(previewDefault.Samples) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(previewDefault.Samples))
	}
	if previewDefault.Samples[0].Name != "[备用源]HK-01" {
		t.Errorf("expected sample name '[备用源]HK-01', got %q", previewDefault.Samples[0].Name)
	}
	if previewDefault.Samples[1].Name != "[备用源]JP-01" {
		t.Errorf("expected sample name '[备用源]JP-01', got %q", previewDefault.Samples[1].Name)
	}

	// 3. 测试 nodesOfSource 解析
	nodes, degraded, err := f.mgr.nodesOfSource(context.Background(), srcDefault)
	if err != nil {
		t.Fatalf("nodesOfSource failed: %v", err)
	}
	if degraded {
		t.Fatalf("expected non-degraded nodes")
	}
	if len(nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(nodes))
	}
	if nodes[0].Name != "[备用源]HK-01" {
		t.Errorf("expected '[备用源]HK-01', got %q", nodes[0].Name)
	}
	if nodes[1].Name != "[备用源]JP-01" {
		t.Errorf("expected '[备用源]JP-01', got %q", nodes[1].Name)
	}
}
