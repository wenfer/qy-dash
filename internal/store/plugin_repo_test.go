package store

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qy-dash/internal/model"
)

func setupTestPluginDB(t *testing.T) (*PluginRepository, func()) {
	t.Helper()
	tempDir, err := os.MkdirTemp("", "qy-plugin-store-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	dbPath := filepath.Join(tempDir, "test_plugins.db")
	db, err := InitDB(dbPath)
	if err != nil {
		os.RemoveAll(tempDir)
		t.Fatalf("failed to init db: %v", err)
	}

	repo := NewPluginRepository(db)
	cleanup := func() {
		_ = db.Close()
		_ = os.RemoveAll(tempDir)
	}
	return repo, cleanup
}

func TestPluginMigrationIdempotency(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "qy-plugin-migrate-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "idempotent.db")
	db, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// Calling migratePluginSchema again must succeed idempotently
	if err := migratePluginSchema(db); err != nil {
		t.Fatalf("subsequent migratePluginSchema failed: %v", err)
	}
}

func TestPluginCRUD(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	now := time.Now().UTC().Truncate(time.Second)
	p := &model.Plugin{
		ID:            "metrics-analyzer",
		Name:          "Metrics Analyzer",
		Version:       "1.2.0",
		Description:   "Real-time EWMA traffic and metrics processor",
		Author:        "QY Core Team",
		Homepage:      "https://example.com/plugin",
		Repository:    "https://github.com/qy-dash/plugin-metrics-analyzer",
		Status:        model.PluginStatusInstalled,
		ManifestJSON:  `{"name":"metrics-analyzer","version":"1.2.0"}`,
		BinaryPath:    "/usr/local/bin/metrics-analyzer",
		UIBundlePath:  "/var/www/plugins/metrics-analyzer.js",
		InstallType:   model.PluginInstallTypeMarketplace,
		InstallSource: "https://github.com/qy-dash/plugin-metrics-analyzer/releases/v1.2.0.zip",
		ConfigJSON:    `{"sample_rate":60}`,
	}

	// 1. Create
	if err := repo.Create(p); err != nil {
		t.Fatalf("Create plugin failed: %v", err)
	}

	// Duplicate create should fail
	if err := repo.Create(p); err == nil {
		t.Fatalf("expected error on duplicate plugin creation, got nil")
	}

	// 2. GetByID
	fetched, err := repo.GetByID("metrics-analyzer")
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if fetched == nil {
		t.Fatalf("expected fetched plugin, got nil")
	}
	if fetched.ID != p.ID || fetched.Name != p.Name || fetched.Version != p.Version {
		t.Errorf("plugin field mismatch: got %+v, want %+v", fetched, p)
	}
	if fetched.Status != model.PluginStatusInstalled {
		t.Errorf("expected status %s, got %s", model.PluginStatusInstalled, fetched.Status)
	}

	// Non-existent ID returns nil, nil
	missing, err := repo.GetByID("non-existent")
	if err != nil || missing != nil {
		t.Fatalf("expected nil, nil for missing plugin, got %v, %v", missing, err)
	}

	// 3. List
	all, err := repo.List()
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("expected 1 plugin in list, got %d", len(all))
	}

	// 4. UpdateStatus
	if err := repo.UpdateStatus(p.ID, model.PluginStatusEnabled, ""); err != nil {
		t.Fatalf("UpdateStatus failed: %v", err)
	}
	fetched, _ = repo.GetByID(p.ID)
	if fetched.Status != model.PluginStatusEnabled {
		t.Errorf("expected status %s, got %s", model.PluginStatusEnabled, fetched.Status)
	}
	if fetched.LastStartedAt == nil {
		t.Errorf("expected LastStartedAt to be populated")
	}

	// ListByStatus
	enabledList, err := repo.ListByStatus(model.PluginStatusEnabled)
	if err != nil || len(enabledList) != 1 {
		t.Fatalf("ListByStatus(ENABLED) failed: %v, count=%d", err, len(enabledList))
	}
	stoppedList, err := repo.ListByStatus(model.PluginStatusStopped)
	if err != nil || len(stoppedList) != 0 {
		t.Fatalf("ListByStatus(STOPPED) expected 0, got %d", len(stoppedList))
	}

	// UpdateStatus to Stopped
	if err := repo.UpdateStatus(p.ID, model.PluginStatusStopped, "graceful shutdown"); err != nil {
		t.Fatalf("UpdateStatus to STOPPED failed: %v", err)
	}
	fetched, _ = repo.GetByID(p.ID)
	if fetched.Status != model.PluginStatusStopped || fetched.LastError != "graceful shutdown" {
		t.Errorf("expected status STOPPED and last_error, got %+v", fetched)
	}
	if fetched.LastStoppedAt == nil {
		t.Errorf("expected LastStoppedAt to be populated")
	}

	// 5. Update metadata
	fetched.Name = "Updated Metrics Analyzer"
	fetched.Version = "1.2.1"
	if err := repo.Update(fetched); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	fetched, _ = repo.GetByID(p.ID)
	if fetched.Name != "Updated Metrics Analyzer" || fetched.Version != "1.2.1" {
		t.Errorf("update fields failed: %+v", fetched)
	}

	// 6. UpdateConfig
	newCfg := `{"sample_rate":30,"alerts_enabled":true}`
	if err := repo.UpdateConfig(p.ID, newCfg); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	fetched, _ = repo.GetByID(p.ID)
	if fetched.ConfigJSON != newCfg {
		t.Errorf("expected ConfigJSON %s, got %s", newCfg, fetched.ConfigJSON)
	}

	// 7. RestartCount
	c1, err := repo.IncrementRestartCount(p.ID)
	if err != nil || c1 != 1 {
		t.Fatalf("IncrementRestartCount expected 1, got %d, err=%v", c1, err)
	}
	c2, err := repo.IncrementRestartCount(p.ID)
	if err != nil || c2 != 2 {
		t.Fatalf("IncrementRestartCount expected 2, got %d, err=%v", c2, err)
	}
	if err := repo.ResetRestartCount(p.ID); err != nil {
		t.Fatalf("ResetRestartCount failed: %v", err)
	}
	fetched, _ = repo.GetByID(p.ID)
	if fetched.RestartCount != 0 {
		t.Errorf("expected RestartCount 0 after reset, got %d", fetched.RestartCount)
	}

	_ = now
}

func TestStorageMultiTenantIsolation(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	// Create two distinct plugins
	p1 := &model.Plugin{ID: "plugin-alpha", Name: "Alpha Plugin", Version: "1.0.0"}
	p2 := &model.Plugin{ID: "plugin-beta", Name: "Beta Plugin", Version: "1.0.0"}
	if err := repo.Create(p1); err != nil {
		t.Fatalf("create p1 failed: %v", err)
	}
	if err := repo.Create(p2); err != nil {
		t.Fatalf("create p2 failed: %v", err)
	}

	// 1. Write same key "config" with different values
	valAlpha := []byte(`{"role":"alpha-exclusive-secret"}`)
	valBeta := []byte(`{"role":"beta-exclusive-secret"}`)

	if err := repo.StorageSet("plugin-alpha", "config", valAlpha); err != nil {
		t.Fatalf("StorageSet alpha failed: %v", err)
	}
	if err := repo.StorageSet("plugin-beta", "config", valBeta); err != nil {
		t.Fatalf("StorageSet beta failed: %v", err)
	}

	// 2. Read back and verify strict isolation
	gotAlpha, err := repo.StorageGet("plugin-alpha", "config")
	if err != nil || !bytes.Equal(gotAlpha, valAlpha) {
		t.Fatalf("alpha got unexpected value: %s, err=%v", string(gotAlpha), err)
	}

	gotBeta, err := repo.StorageGet("plugin-beta", "config")
	if err != nil || !bytes.Equal(gotBeta, valBeta) {
		t.Fatalf("beta got unexpected value: %s, err=%v", string(gotBeta), err)
	}

	// Non-existent key for alpha returns nil, nil
	missing, err := repo.StorageGet("plugin-alpha", "non-existent")
	if err != nil || missing != nil {
		t.Fatalf("expected nil for missing key, got %v, err=%v", missing, err)
	}

	// 3. Prefix search isolation
	_ = repo.StorageSet("plugin-alpha", "cache:user:1", []byte("user1"))
	_ = repo.StorageSet("plugin-alpha", "cache:user:2", []byte("user2"))
	_ = repo.StorageSet("plugin-alpha", "setting:mode", []byte("dark"))

	_ = repo.StorageSet("plugin-beta", "cache:user:99", []byte("user99"))

	alphaKeys, err := repo.StorageListKeys("plugin-alpha", "cache:")
	if err != nil {
		t.Fatalf("StorageListKeys failed: %v", err)
	}
	if len(alphaKeys) != 2 || alphaKeys[0] != "cache:user:1" || alphaKeys[1] != "cache:user:2" {
		t.Errorf("unexpected alphaKeys: %v", alphaKeys)
	}

	// Beta should only see its own cache key
	betaKeys, err := repo.StorageListKeys("plugin-beta", "cache:")
	if err != nil {
		t.Fatalf("StorageListKeys for beta failed: %v", err)
	}
	if len(betaKeys) != 1 || betaKeys[0] != "cache:user:99" {
		t.Errorf("unexpected betaKeys: %v", betaKeys)
	}

	// 4. StorageList entries
	alphaEntries, err := repo.StorageList("plugin-alpha", "cache:")
	if err != nil {
		t.Fatalf("StorageList failed: %v", err)
	}
	if len(alphaEntries) != 2 || string(alphaEntries["cache:user:1"]) != "user1" {
		t.Errorf("unexpected alphaEntries: %v", alphaEntries)
	}

	// 5. StorageCount
	countAlpha, err := repo.StorageCount("plugin-alpha")
	if err != nil || countAlpha != 4 {
		t.Errorf("expected 4 alpha items (config, cache:1, cache:2, setting:mode), got %d, err=%v", countAlpha, err)
	}

	// 6. Delete key
	if err := repo.StorageDelete("plugin-alpha", "setting:mode"); err != nil {
		t.Fatalf("StorageDelete failed: %v", err)
	}
	countAlphaAfter, _ := repo.StorageCount("plugin-alpha")
	if countAlphaAfter != 3 {
		t.Errorf("expected 3 items after delete, got %d", countAlphaAfter)
	}

	// 7. Clear
	if err := repo.StorageClear("plugin-alpha"); err != nil {
		t.Fatalf("StorageClear failed: %v", err)
	}
	countAlphaCleared, _ := repo.StorageCount("plugin-alpha")
	if countAlphaCleared != 0 {
		t.Errorf("expected 0 items after clear, got %d", countAlphaCleared)
	}

	// Beta items should be untouched
	countBeta, _ := repo.StorageCount("plugin-beta")
	if countBeta != 2 {
		t.Errorf("expected beta items untouched (count=2), got %d", countBeta)
	}
}

func TestStorageBoundaryGuards(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	_ = repo.Create(&model.Plugin{ID: "guard-test", Name: "Guard", Version: "1.0.0"})

	// Empty plugin_id
	if err := repo.StorageSet("", "valid-key", []byte("val")); err == nil {
		t.Errorf("expected error for empty plugin_id")
	}

	// Empty key
	if err := repo.StorageSet("guard-test", "", []byte("val")); err == nil {
		t.Errorf("expected error for empty key")
	}

	// Key exceeds MaxStorageKeyLength (256 bytes)
	longKey := strings.Repeat("k", MaxStorageKeyLength+1)
	if err := repo.StorageSet("guard-test", longKey, []byte("val")); err == nil {
		t.Errorf("expected error for oversized key")
	}

	// Value exceeds MaxStorageValueLength (4MB)
	largeVal := make([]byte, MaxStorageValueLength+1)
	if err := repo.StorageSet("guard-test", "large-val", largeVal); err == nil {
		t.Errorf("expected error for oversized value")
	}
}

func TestCascadingForeignKeysOnPluginDeletion(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	p := &model.Plugin{ID: "cascade-plugin", Name: "Cascade", Version: "1.0.0"}
	if err := repo.Create(p); err != nil {
		t.Fatalf("create failed: %v", err)
	}

	if err := repo.StorageSet("cascade-plugin", "key1", []byte("v1")); err != nil {
		t.Fatalf("set key1 failed: %v", err)
	}
	if err := repo.StorageSet("cascade-plugin", "key2", []byte("v2")); err != nil {
		t.Fatalf("set key2 failed: %v", err)
	}

	cnt, err := repo.StorageCount("cascade-plugin")
	if err != nil || cnt != 2 {
		t.Fatalf("expected count 2, got %d, err=%v", cnt, err)
	}

	// Delete plugin record
	if err := repo.Delete("cascade-plugin"); err != nil {
		t.Fatalf("Delete plugin failed: %v", err)
	}

	// Because of ON DELETE CASCADE and PRAGMA foreign_keys=ON, storage items must be gone
	cntAfter, err := repo.StorageCount("cascade-plugin")
	if err != nil || cntAfter != 0 {
		t.Errorf("expected 0 storage entries after cascade delete, got %d, err=%v", cntAfter, err)
	}
}

func TestScopedStorage(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	p := &model.Plugin{ID: "scoped-plugin", Name: "Scoped", Version: "1.0.0"}
	_ = repo.Create(p)

	scoped := repo.Scoped("scoped-plugin")
	if scoped.PluginID() != "scoped-plugin" {
		t.Errorf("expected PluginID 'scoped-plugin', got %s", scoped.PluginID())
	}

	if err := scoped.Set("user_token", []byte("tok123")); err != nil {
		t.Fatalf("scoped.Set failed: %v", err)
	}

	val, err := scoped.Get("user_token")
	if err != nil || string(val) != "tok123" {
		t.Errorf("scoped.Get failed: val=%s, err=%v", string(val), err)
	}

	keys, err := scoped.ListKeys("")
	if err != nil || len(keys) != 1 || keys[0] != "user_token" {
		t.Errorf("scoped.ListKeys failed: keys=%v, err=%v", keys, err)
	}

	entries, err := scoped.List("")
	if err != nil || string(entries["user_token"]) != "tok123" {
		t.Errorf("scoped.List failed: entries=%v, err=%v", entries, err)
	}

	count, err := scoped.Count()
	if err != nil || count != 1 {
		t.Errorf("scoped.Count expected 1, got %d, err=%v", count, err)
	}

	if err := scoped.Delete("user_token"); err != nil {
		t.Fatalf("scoped.Delete failed: %v", err)
	}

	countAfter, _ := scoped.Count()
	if countAfter != 0 {
		t.Errorf("scoped.Count expected 0, got %d", countAfter)
	}
}

func TestStorage_UTF8PrefixAndEmptyValue(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	pluginID := "utf8-test-plugin"
	p := &model.Plugin{ID: pluginID, Name: "UTF8 Test", Version: "1.0.0"}
	if err := repo.Create(p); err != nil {
		t.Fatalf("failed to create plugin: %v", err)
	}

	t.Run("MultiByte_UTF8_Prefix_Queries", func(t *testing.T) {
		testEntries := map[string][]byte{
			"指标:cpu":          []byte("cpu-metric"),
			"指标:memory":       []byte("mem-metric"),
			"指标:disk":         []byte("disk-metric"),
			"指标_other":        []byte("other-metric"),
			"🔥:firewall_hits": []byte("100"),
			"🔥:flow_rate":     []byte("200"),
			"🧊:freeze_count":  []byte("5"),
			"üöä:umlaut_a":    []byte("val_a"),
			"üöä:umlaut_b":    []byte("val_b"),
			"тест:key1":       []byte("val_cyr1"),
			"тест:key2":       []byte("val_cyr2"),
			"ascii:only":      []byte("val_ascii"),
		}

		for k, v := range testEntries {
			if err := repo.StorageSet(pluginID, k, v); err != nil {
				t.Fatalf("StorageSet failed for key %q: %v", k, err)
			}
		}

		cases := []struct {
			prefix       string
			expectedKeys []string
		}{
			{
				prefix:       "指标:",
				expectedKeys: []string{"指标:cpu", "指标:disk", "指标:memory"},
			},
			{
				prefix:       "🔥:",
				expectedKeys: []string{"🔥:firewall_hits", "🔥:flow_rate"},
			},
			{
				prefix:       "üöä:",
				expectedKeys: []string{"üöä:umlaut_a", "üöä:umlaut_b"},
			},
			{
				prefix:       "тест:",
				expectedKeys: []string{"тест:key1", "тест:key2"},
			},
			{
				prefix:       "nonexistent:",
				expectedKeys: []string{},
			},
		}

		for _, tc := range cases {
			// Test StorageListKeys
			keys, err := repo.StorageListKeys(pluginID, tc.prefix)
			if err != nil {
				t.Errorf("StorageListKeys failed for prefix %q: %v", tc.prefix, err)
			}
			if len(keys) != len(tc.expectedKeys) {
				t.Errorf("prefix %q: expected %d keys, got %d (%v)", tc.prefix, len(tc.expectedKeys), len(keys), keys)
			} else {
				for i, expectedKey := range tc.expectedKeys {
					if keys[i] != expectedKey {
						t.Errorf("prefix %q at index %d: expected %s, got %s", tc.prefix, i, expectedKey, keys[i])
					}
				}
			}

			// Test StorageList (key-value map)
			entries, err := repo.StorageList(pluginID, tc.prefix)
			if err != nil {
				t.Errorf("StorageList failed for prefix %q: %v", tc.prefix, err)
			}
			if len(entries) != len(tc.expectedKeys) {
				t.Errorf("StorageList prefix %q: expected %d entries, got %d", tc.prefix, len(tc.expectedKeys), len(entries))
			}
			for _, expectedKey := range tc.expectedKeys {
				if val, ok := entries[expectedKey]; !ok {
					t.Errorf("StorageList prefix %q missing key %s", tc.prefix, expectedKey)
				} else if !bytes.Equal(val, testEntries[expectedKey]) {
					t.Errorf("StorageList prefix %q key %s value mismatch: got %s, want %s",
						tc.prefix, expectedKey, string(val), string(testEntries[expectedKey]))
				}
			}
		}

		// Empty prefix returns all 12 keys sorted
		allKeys, err := repo.StorageListKeys(pluginID, "")
		if err != nil || len(allKeys) != len(testEntries) {
			t.Errorf("StorageListKeys with empty prefix failed: got %d keys, expected %d, err=%v", len(allKeys), len(testEntries), err)
		}
	})

	t.Run("Empty_Value_Distinguishability", func(t *testing.T) {
		// 1. Explicitly set empty slice []byte{}
		if err := repo.StorageSet(pluginID, "empty_slice_key", []byte{}); err != nil {
			t.Fatalf("StorageSet empty slice failed: %v", err)
		}

		valEmpty, err := repo.StorageGet(pluginID, "empty_slice_key")
		if err != nil {
			t.Fatalf("StorageGet empty_slice_key failed: %v", err)
		}
		if valEmpty == nil {
			t.Errorf("expected non-nil slice for existing empty key, got nil (cannot distinguish from not-found)")
		}
		if len(valEmpty) != 0 {
			t.Errorf("expected 0-length slice, got len=%d", len(valEmpty))
		}

		// 2. Set nil value (should be stored and retrieved as empty []byte{})
		if err := repo.StorageSet(pluginID, "nil_val_key", nil); err != nil {
			t.Fatalf("StorageSet nil val failed: %v", err)
		}

		valNil, err := repo.StorageGet(pluginID, "nil_val_key")
		if err != nil {
			t.Fatalf("StorageGet nil_val_key failed: %v", err)
		}
		if valNil == nil {
			t.Errorf("expected non-nil slice for existing nil_val_key, got nil")
		}
		if len(valNil) != 0 {
			t.Errorf("expected 0-length slice, got len=%d", len(valNil))
		}

		// 3. Query non-existent key (MUST return nil, nil)
		valMissing, err := repo.StorageGet(pluginID, "strictly_non_existent_key")
		if err != nil {
			t.Fatalf("StorageGet non-existent key returned error: %v", err)
		}
		if valMissing != nil {
			t.Errorf("expected nil for non-existent key, got %v (len=%d)", valMissing, len(valMissing))
		}

		// 4. ScopedStorage check
		scoped := repo.Scoped(pluginID)
		scopedVal, err := scoped.Get("empty_slice_key")
		if err != nil || scopedVal == nil || len(scopedVal) != 0 {
			t.Errorf("scoped.Get failed for empty key: val=%v, err=%v", scopedVal, err)
		}

		scopedMissing, err := scoped.Get("strictly_non_existent_key")
		if err != nil || scopedMissing != nil {
			t.Errorf("scoped.Get failed for missing key: val=%v, err=%v", scopedMissing, err)
		}

		// 5. StorageList with empty values
		listEntries, err := repo.StorageList(pluginID, "empty_")
		if err != nil {
			t.Fatalf("StorageList failed: %v", err)
		}
		if v, ok := listEntries["empty_slice_key"]; !ok || v == nil || len(v) != 0 {
			t.Errorf("StorageList entry for empty key invalid: val=%v, ok=%v", v, ok)
		}
	})
}
