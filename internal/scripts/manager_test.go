package scripts

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
)

func setupTestManager(t *testing.T) (*store.ScriptRepository, *Manager, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "qy-scripts-test-*")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	db, err := store.InitDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("initdb: %v", err)
	}
	crypto, err := config.NewCryptoService("test-secret", dir)
	if err != nil {
		t.Fatalf("crypto: %v", err)
	}
	repo := store.NewScriptRepository(db, crypto)
	fetcher := subscriber.NewFetcherWithIPGuard(func(ip net.IP) error { return nil })
	mgr := NewManagerWithFetcher(repo, fetcher)
	return repo, mgr, func() {
		mgr.Stop()
		db.Close()
		os.RemoveAll(dir)
	}
}

func TestSyncSingleScriptPreservesRenameAndHandlesETag(t *testing.T) {
	repo, mgr, cleanup := setupTestManager(t)
	defer cleanup()

	var version atomic.Int32
	version.Store(1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := version.Load()
		etag := `"v1"`
		content := "#!/bin/sh\necho v1\n"
		if v == 2 {
			etag = `"v2"`
			content = "#!/bin/sh\necho v2\n"
		}
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()

	sub := &model.ScriptSubscription{
		Name:              "Test Sub",
		URL:               srv.URL + "/tools/check.sh",
		Enabled:           true,
		AutoUpdate:        true,
		UpdateIntervalMin: 60,
	}
	if err := repo.CreateSubscription(sub); err != nil {
		t.Fatalf("create sub: %v", err)
	}

	updatedSub, count, err := mgr.SyncSubscription(context.Background(), sub.ID)
	if err != nil {
		t.Fatalf("first sync failed: %v", err)
	}
	if count != 1 || updatedSub.LastStatus != model.ScriptSubStatusOK {
		t.Fatalf("unexpected sync result: count=%d status=%s", count, updatedSub.LastStatus)
	}

	scriptsList, err := repo.ListScripts(sub.ID)
	if err != nil || len(scriptsList) != 1 {
		t.Fatalf("expected 1 script, got %d (%v)", len(scriptsList), err)
	}
	if scriptsList[0].Name != "check" {
		t.Fatalf("expected derived name 'check', got %q", scriptsList[0].Name)
	}

	// User renames the script
	renamed, err := repo.RenameScript(scriptsList[0].ID, "我的自定义检测脚本")
	if err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	if renamed.Name != "我的自定义检测脚本" {
		t.Fatalf("unexpected renamed name: %q", renamed.Name)
	}

	// Second sync with same ETag -> 304 Not Modified
	updatedSub, _, err = mgr.SyncSubscription(context.Background(), sub.ID)
	if err != nil {
		t.Fatalf("304 sync failed: %v", err)
	}
	if updatedSub.LastStatus != model.ScriptSubStatusUnchanged {
		t.Fatalf("expected unchanged status, got %s", updatedSub.LastStatus)
	}

	// Upstream updates to v2 -> content updates while preserving user's custom name!
	version.Store(2)
	updatedSub, _, err = mgr.SyncSubscription(context.Background(), sub.ID)
	if err != nil {
		t.Fatalf("v2 sync failed: %v", err)
	}
	if updatedSub.LastStatus != model.ScriptSubStatusOK {
		t.Fatalf("expected ok status on v2, got %s", updatedSub.LastStatus)
	}

	after, err := repo.GetScriptByID(renamed.ID)
	if err != nil || after == nil {
		t.Fatalf("get script after update: %v", err)
	}
	if after.Name != "我的自定义检测脚本" {
		t.Fatalf("expected custom name to be preserved, got %q", after.Name)
	}
	if after.Content != "#!/bin/sh\necho v2\n" {
		t.Fatalf("expected updated content, got %q", after.Content)
	}
}

func TestSyncManifestAndImportURL(t *testing.T) {
	repo, mgr, cleanup := setupTestManager(t)
	defer cleanup()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"scripts": []map[string]string{
					{
						"key":         "bbr",
						"name":        "开启 BBR",
						"description": "启用 BBR 拥塞控制",
						"tags":        "网络,优化",
						"content":     "#!/bin/sh\nsysctl -p\n",
					},
					{
						"key":  "hello",
						"name": "测试脚本",
						"url":  srv.URL + "/raw/hello.sh",
					},
				},
			})
		case "/raw/hello.sh":
			_, _ = w.Write([]byte("#!/usr/bin/env bash\r\necho hello\r\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Import single URL
	imported, err := mgr.ImportFromURL(context.Background(), srv.URL+"/raw/hello.sh", "", "导入测试", "test")
	if err != nil {
		t.Fatalf("import from url failed: %v", err)
	}
	if imported.Name != "hello" || imported.Content != "#!/usr/bin/env bash\necho hello\n" {
		t.Fatalf("unexpected imported script: %+v", imported)
	}

	// Sync JSON manifest subscription
	sub := &model.ScriptSubscription{
		Name:              "Manifest Sub",
		URL:               srv.URL + "/manifest.json",
		Enabled:           true,
		AutoUpdate:        true,
		UpdateIntervalMin: 30,
	}
	if err := repo.CreateSubscription(sub); err != nil {
		t.Fatalf("create sub: %v", err)
	}
	_, count, err := mgr.SyncSubscription(context.Background(), sub.ID)
	if err != nil {
		t.Fatalf("sync manifest failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 scripts from manifest, got %d", count)
	}
}
