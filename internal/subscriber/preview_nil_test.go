package subscriber

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// ============================================================
// 预览接口的 nil 切片回归测试
//
// 线上事故：界面报 TypeError: Cannot read properties of null (reading 'length')。
//
// 根因：PreviewSource / PreviewOutput 都有多条提前返回分支（源不存在、
// 请求头非法、拉取失败、解析失败、输出不存在……），这些分支不经过末尾的
// Samples/Nodes 赋值，于是 nil 切片被序列化成 `"samples": null`。
// 前端 `sourcePreview?.samples.length` 的 `?.` 只保护了外层对象，
// samples 自身为 null 时照样抛异常。
//
// 契约：这两个接口的切片字段在任何分支下都必须序列化为 []，而非 null。
// ============================================================

func newPreviewManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	db, err := store.InitDB(filepath.Join(dir, "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	cs, err := config.NewCryptoService("preview-test", dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(
		store.NewSubscriptionSourceRepo(db, cs),
		store.NewConversionRuleRepo(db),
		store.NewSubscriptionOutputRepo(db),
		store.NewSubCacheRepo(db),
		store.NewNodeRepository(db),
		store.NewSubProfileRepo(db),
	)
	// 放行 loopback，让测试能指向本地 httptest 服务
	m.SetFetcher(NewFetcherWithIPGuard(func(net.IP) error { return nil }))
	return m
}

// assertNoNullArrays 断言 JSON 中不含 null 数组。
// 这是前端不崩的直接契约，比检查 Go 结构体字段更贴近真实故障路径。
func assertNoNullArrays(t *testing.T, label string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s 序列化失败: %v", label, err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("%s 反序列化失败: %v", label, err)
	}
	for key, val := range generic {
		if val == nil {
			t.Errorf("%s 字段 %q 序列化为 null，前端取 .length 会崩:\n%s", label, key, raw)
		}
	}
	t.Logf("%s OK: %s", label, string(raw))
}

// TestPreviewSourceNeverReturnsNullArrays 覆盖 PreviewSource 的全部提前返回分支。
func TestPreviewSourceNeverReturnsNullArrays(t *testing.T) {
	m := newPreviewManager(t)
	ctx := context.Background()

	t.Run("源不存在", func(t *testing.T) {
		p := m.PreviewSource(ctx, "not-exist")
		if p == nil {
			t.Fatal("PreviewSource 不得返回 nil")
		}
		if p.Error == "" {
			t.Error("应记录错误信息")
		}
		if p.Samples == nil {
			t.Error("Samples 为 nil 切片")
		}
		assertNoNullArrays(t, "源不存在", p)
	})

	t.Run("请求头非法", func(t *testing.T) {
		dir := t.TempDir()
		db, err := store.InitDB(filepath.Join(dir, "hdr.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		cs, _ := config.NewCryptoService("t", dir)
		repo := store.NewSubscriptionSourceRepo(db, cs)

		src := &model.SubscriptionSource{
			Name:           "坏请求头",
			SourceType:     model.SubSourceRemote,
			URLPlain:       "http://127.0.0.1:1/sub",
			Format:         model.SubFormatAuto,
			Enabled:        true,
			RequestHeaders: "这不是合法 JSON",
		}
		if err := repo.Create(src); err != nil {
			t.Fatal(err)
		}

		m2 := NewManager(repo, store.NewConversionRuleRepo(db),
			store.NewSubscriptionOutputRepo(db), store.NewSubCacheRepo(db),
			store.NewNodeRepository(db), store.NewSubProfileRepo(db))
		m2.SetFetcher(NewFetcherWithIPGuard(func(net.IP) error { return nil }))

		p := m2.PreviewSource(ctx, src.ID)
		if p.Error == "" {
			t.Error("请求头非法时应记录错误")
		}
		assertNoNullArrays(t, "请求头非法", p)
	})

	t.Run("拉取失败", func(t *testing.T) {
		dir := t.TempDir()
		db, err := store.InitDB(filepath.Join(dir, "fetch.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		cs, _ := config.NewCryptoService("t", dir)
		repo := store.NewSubscriptionSourceRepo(db, cs)

		// 指向一个必定连接失败的端口
		src := &model.SubscriptionSource{
			Name:       "不可达",
			SourceType: model.SubSourceRemote,
			URLPlain:   "http://127.0.0.1:9/nope",
			Format:     model.SubFormatAuto,
			Enabled:    true,
			TimeoutSec: 2,
		}
		if err := repo.Create(src); err != nil {
			t.Fatal(err)
		}

		m2 := NewManager(repo, store.NewConversionRuleRepo(db),
			store.NewSubscriptionOutputRepo(db), store.NewSubCacheRepo(db),
			store.NewNodeRepository(db), store.NewSubProfileRepo(db))
		m2.SetFetcher(NewFetcherWithIPGuard(func(net.IP) error { return nil }))

		p := m2.PreviewSource(ctx, src.ID)
		if p.Error == "" {
			t.Error("拉取失败时应记录错误")
		}
		assertNoNullArrays(t, "拉取失败", p)
	})
}

// TestPreviewOutputNeverReturnsNullArrays 覆盖 PreviewOutput 的提前返回分支。
func TestPreviewOutputNeverReturnsNullArrays(t *testing.T) {
	m := newPreviewManager(t)
	ctx := context.Background()

	t.Run("输出不存在", func(t *testing.T) {
		p := m.PreviewOutput(ctx, "not-exist", "")
		if p == nil {
			t.Fatal("PreviewOutput 不得返回 nil")
		}
		if p.Error == "" {
			t.Error("应记录错误信息")
		}
		if p.Nodes == nil {
			t.Error("Nodes 为 nil 切片")
		}
		assertNoNullArrays(t, "输出不存在", p)
	})

	t.Run("输出禁用或格式非法", func(t *testing.T) {
		dir := t.TempDir()
		db, err := store.InitDB(filepath.Join(dir, "out.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		cs, _ := config.NewCryptoService("t", dir)
		outRepo := store.NewSubscriptionOutputRepo(db)

		out := &model.SubscriptionOutput{
			Name:        "无源输出",
			Format:      model.OutputFormatV2ray,
			SourceIDs:   []string{},
			RuleIDs:     []string{},
			CacheTTLSec: 300,
			Enabled:     true,
		}
		if err := outRepo.Create(out); err != nil {
			t.Fatal(err)
		}

		m2 := NewManager(store.NewSubscriptionSourceRepo(db, cs),
			store.NewConversionRuleRepo(db), outRepo,
			store.NewSubCacheRepo(db), store.NewNodeRepository(db),
			store.NewSubProfileRepo(db))
		m2.SetFetcher(NewFetcherWithIPGuard(func(net.IP) error { return nil }))

		// 源列表为空 → 转换必然失败，提前返回
		p := m2.PreviewOutput(ctx, out.ID, "")
		assertNoNullArrays(t, "空源输出", p)
	})
}

// TestPreviewSuccessPathStillWorks 确认修复没有破坏正常路径：
// 有节点时 samples 必须真的有内容，且 truncated 标记正确。
func TestPreviewSuccessPathStillWorks(t *testing.T) {
	dir := t.TempDir()
	db, err := store.InitDB(filepath.Join(dir, "ok.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cs, _ := config.NewCryptoService("t", dir)
	repo := store.NewSubscriptionSourceRepo(db, cs)

	// 启动本地服务返回一条 base64 编码的 vless 链接
	// （SubFormatV2ray 要求 base64 封装，明文会触发嗅探回退并报错）
	raw := "vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?encryption=none&security=tls&type=ws#HK"
	ln := startTestUpstream(t, base64.StdEncoding.EncodeToString([]byte(raw)))

	src := &model.SubscriptionSource{
		Name:       "正常源",
		SourceType: model.SubSourceRemote,
		URLPlain:   ln,
		Format:     model.SubFormatV2ray,
		Enabled:    true,
		TimeoutSec: 5,
	}
	if err := repo.Create(src); err != nil {
		t.Fatal(err)
	}

	m := NewManager(repo, store.NewConversionRuleRepo(db),
		store.NewSubscriptionOutputRepo(db), store.NewSubCacheRepo(db),
		store.NewNodeRepository(db), store.NewSubProfileRepo(db))
	m.SetFetcher(NewFetcherWithIPGuard(func(net.IP) error { return nil }))

	p := m.PreviewSource(context.Background(), src.ID)
	if p.Error != "" {
		t.Fatalf("正常源不应报错: %s", p.Error)
	}
	if !p.OK {
		t.Error("OK 应为 true")
	}
	if len(p.Samples) != 1 {
		t.Fatalf("应解析出 1 个节点, got %d", len(p.Samples))
	}
	if p.NodeCount != 1 {
		t.Errorf("NodeCount 应为 1, got %d", p.NodeCount)
	}
	if len(p.ProtocolBreakdown) != 1 || p.ProtocolBreakdown["vless"] != 1 {
		t.Errorf("协议统计错误: %v", p.ProtocolBreakdown)
	}
	assertNoNullArrays(t, "正常路径", p)
}

// startTestUpstream 起一个返回固定内容的本地 HTTP 服务，返回其 URL。
func startTestUpstream(t *testing.T, content string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(content))
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + ln.Addr().String() + "/sub"
}

// TestPreviewErrorMessageNotLeakingURLCredentials 确认错误信息不回显
// 含凭据的上游 URL——预览接口是管理端功能，但日志与 UI 仍不应泄漏凭据。
func TestPreviewErrorMessageNotLeakingURLCredentials(t *testing.T) {
	m := newPreviewManager(t)
	p := m.PreviewSource(context.Background(), "https://user:secret@nonexistent.invalid/sub")
	if p.Error == "" {
		t.Fatal("应记录错误")
	}
	if strings.Contains(p.Error, "secret") {
		t.Errorf("错误信息泄漏了 URL 凭据: %s", p.Error)
	}
	t.Logf("错误信息: %s", p.Error)
}
