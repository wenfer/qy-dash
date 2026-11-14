package store

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"qy-dash/internal/model"
)

// ============================================================================
// SUITE 1: Cross-Plugin Isolation Stress Test
// ============================================================================

func TestStressStorageCrossPluginIsolation(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	tenants := []string{
		"tenant-alpha",
		"tenant-beta",
		"tenant-gamma",
		"tenant-delta",
		"tenant-alpha-extra", // Substring prefix collision test
	}

	for _, tid := range tenants {
		p := &model.Plugin{
			ID:      tid,
			Name:    "Plugin " + tid,
			Version: "1.0.0",
		}
		if err := repo.Create(p); err != nil {
			t.Fatalf("Failed to register tenant %s: %v", tid, err)
		}
	}

	// 1. Write overlapping keys across all tenants with tenant-unique values
	commonKeys := []string{
		"config",
		"token",
		"state/current",
		"cache/user:100",
		"app:settings",
	}

	for _, tid := range tenants {
		for _, key := range commonKeys {
			val := []byte(fmt.Sprintf("secret-payload-for-%s-on-%s", tid, key))
			if err := repo.StorageSet(tid, key, val); err != nil {
				t.Fatalf("[%s] StorageSet(%s) failed: %v", tid, key, err)
			}
		}
	}

	// 2. Strict read-back verification: no tenant should ever read another tenant's value
	for _, tid := range tenants {
		for _, key := range commonKeys {
			expectedVal := []byte(fmt.Sprintf("secret-payload-for-%s-on-%s", tid, key))
			gotVal, err := repo.StorageGet(tid, key)
			if err != nil {
				t.Fatalf("[%s] StorageGet(%s) error: %v", tid, key, err)
			}
			if !bytes.Equal(gotVal, expectedVal) {
				t.Errorf("[%s] Isolation breach! Got %q, want %q", tid, string(gotVal), string(expectedVal))
			}
		}
	}

	// 3. Count isolation: each tenant must have exactly len(commonKeys)
	for _, tid := range tenants {
		count, err := repo.StorageCount(tid)
		if err != nil {
			t.Fatalf("[%s] StorageCount failed: %v", tid, err)
		}
		if count != len(commonKeys) {
			t.Errorf("[%s] Expected %d items, got %d", tid, len(commonKeys), count)
		}
	}

	// 4. Overwrite isolation: modifying Alpha's key must not touch Beta's key
	alphaNewVal := []byte("alpha-modified-value")
	if err := repo.StorageSet("tenant-alpha", "config", alphaNewVal); err != nil {
		t.Fatalf("StorageSet update on tenant-alpha failed: %v", err)
	}

	// Verify Alpha has new value
	gotAlpha, _ := repo.StorageGet("tenant-alpha", "config")
	if !bytes.Equal(gotAlpha, alphaNewVal) {
		t.Errorf("tenant-alpha config update failed, got: %s", string(gotAlpha))
	}

	// Verify Beta still has its original value
	gotBeta, _ := repo.StorageGet("tenant-beta", "config")
	expectedBeta := []byte("secret-payload-for-tenant-beta-on-config")
	if !bytes.Equal(gotBeta, expectedBeta) {
		t.Errorf("tenant-beta config was corrupted by tenant-alpha overwrite! got: %s", string(gotBeta))
	}

	// 5. Delete isolation: deleting Alpha's key must not affect Beta
	if err := repo.StorageDelete("tenant-alpha", "config"); err != nil {
		t.Fatalf("StorageDelete failed: %v", err)
	}
	gotAlphaAfter, _ := repo.StorageGet("tenant-alpha", "config")
	if gotAlphaAfter != nil {
		t.Errorf("expected tenant-alpha config to be deleted, got %s", string(gotAlphaAfter))
	}
	gotBetaAfter, _ := repo.StorageGet("tenant-beta", "config")
	if !bytes.Equal(gotBetaAfter, expectedBeta) {
		t.Errorf("tenant-beta config was deleted by tenant-alpha delete! got: %s", string(gotBetaAfter))
	}

	// 6. Clear isolation: clearing Gamma must leave Delta intact
	if err := repo.StorageClear("tenant-gamma"); err != nil {
		t.Fatalf("StorageClear failed: %v", err)
	}
	gammaCount, _ := repo.StorageCount("tenant-gamma")
	if gammaCount != 0 {
		t.Errorf("tenant-gamma count expected 0, got %d", gammaCount)
	}
	deltaCount, _ := repo.StorageCount("tenant-delta")
	if deltaCount != len(commonKeys) {
		t.Errorf("tenant-delta was corrupted by tenant-gamma clear! count=%d", deltaCount)
	}

	// 7. Prefix list isolation: tenant-alpha vs tenant-alpha-extra
	alphaKeys, err := repo.StorageListKeys("tenant-alpha", "")
	if err != nil {
		t.Fatalf("StorageListKeys failed: %v", err)
	}
	for _, k := range alphaKeys {
		if k == "config" {
			t.Errorf("tenant-alpha returned deleted key 'config'")
		}
	}
	extraKeys, err := repo.StorageListKeys("tenant-alpha-extra", "")
	if err != nil {
		t.Fatalf("StorageListKeys failed: %v", err)
	}
	if len(extraKeys) != len(commonKeys) {
		t.Errorf("tenant-alpha-extra keys count mismatch: got %d, want %d", len(extraKeys), len(commonKeys))
	}
}

// ============================================================================
// SUITE 2: SQL Injection Attacks in Keys and Plugin IDs
// ============================================================================

func TestStressStorageSQLInjection(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	p := &model.Plugin{ID: "sqli-victim", Name: "SQLi Victim", Version: "1.0.0"}
	if err := repo.Create(p); err != nil {
		t.Fatalf("Create plugin failed: %v", err)
	}

	// Populate a baseline secret
	baselineKey := "real_secret"
	baselineVal := []byte("top_secret_database_flag")
	if err := repo.StorageSet(p.ID, baselineKey, baselineVal); err != nil {
		t.Fatalf("StorageSet failed: %v", err)
	}

	// Adversarial injection payloads for Keys
	injectionKeys := []string{
		"' OR '1'='1",
		"' OR 1=1 --",
		"'; DROP TABLE plugin_storage; --",
		"'; DROP TABLE plugins; --",
		"'; DELETE FROM plugin_storage; --",
		"admin'--",
		"' UNION SELECT id, name FROM plugins --",
		"' UNION SELECT key, value FROM plugin_storage --",
		"\" OR \"1\"=\"1",
		"\" OR 1=1 --",
		"/* inline comment */",
		"k' AND (SELECT count(*) FROM plugins) > 0 --",
		"k\x00ey_with_null",
		"k\n\r\t_with_newlines",
		"\\'; DROP TABLE plugins; --",
		"%'; DROP TABLE plugins; --",
		"_%' OR '%'='",
		"’ OR ‘1’=‘1", // Unicode homoglyphs
		"'; VACUUM; --",
	}

	for i, evilKey := range injectionKeys {
		t.Run(fmt.Sprintf("KeyPayload_%d", i), func(t *testing.T) {
			evilVal := []byte(fmt.Sprintf("evil-payload-%d", i))

			// Attempt StorageSet with SQLi key
			err := repo.StorageSet(p.ID, evilKey, evilVal)
			if err != nil {
				// If validation rejected it (e.g. whitespace or length), that's fine
				t.Logf("Key %q rejected by validator: %v", evilKey, err)
				return
			}

			// Read back using exact key
			readVal, err := repo.StorageGet(p.ID, evilKey)
			if err != nil {
				t.Fatalf("StorageGet failed for evil key %q: %v", evilKey, err)
			}
			if !bytes.Equal(readVal, evilVal) {
				t.Errorf("StorageGet returned mismatched value for evil key %q: got %q, want %q", evilKey, string(readVal), string(evilVal))
			}

			// Verify baseline key was NOT tampered with or dropped
			baseVal, err := repo.StorageGet(p.ID, baselineKey)
			if err != nil || !bytes.Equal(baseVal, baselineVal) {
				t.Fatalf("Baseline secret was corrupted by SQLi key %q! baseVal=%s, err=%v", evilKey, string(baseVal), err)
			}

			// Test prefix list with injection key
			_, err = repo.StorageListKeys(p.ID, evilKey)
			if err != nil {
				t.Logf("StorageListKeys with evil prefix %q returned error: %v", evilKey, err)
			}

			// Clean up the evil key
			_ = repo.StorageDelete(p.ID, evilKey)
		})
	}

	// Test SQL Injection in Plugin ID
	sqliPluginIDs := []string{
		"' OR '1'='1",
		"sqli-victim' OR '1'='1",
		"sqli-victim'; DROP TABLE plugins; --",
		"sqli-victim'--",
		"\" OR \"1\"=\"1",
	}

	for i, evilPID := range sqliPluginIDs {
		t.Run(fmt.Sprintf("PluginIDPayload_%d", i), func(t *testing.T) {
			// None of these should access sqli-victim's data
			val, err := repo.StorageGet(evilPID, baselineKey)
			if err != nil {
				// Foreign key or not found error is expected
				return
			}
			if val != nil {
				t.Errorf("SQLi Plugin ID %q successfully accessed victim data: %s", evilPID, string(val))
			}
		})
	}

	// Verify plugin_storage and plugins tables still exist and are healthy
	count, err := repo.StorageCount(p.ID)
	if err != nil || count != 1 {
		t.Fatalf("Table integrity check failed after SQLi attacks: count=%d, err=%v", count, err)
	}
	fetchedPlugin, err := repo.GetByID(p.ID)
	if err != nil || fetchedPlugin == nil {
		t.Fatalf("plugins table corrupted after SQLi attacks: err=%v", err)
	}
}

// ============================================================================
// SUITE 3: Boundary Enforcement (256B Keys, 4MB Values, Binaries)
// ============================================================================

func TestStressStorageBoundaries(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	p := &model.Plugin{ID: "boundary-tester", Name: "Boundary", Version: "1.0.0"}
	if err := repo.Create(p); err != nil {
		t.Fatalf("Create plugin failed: %v", err)
	}

	// --- 1. KEY BOUNDARY TESTS ---
	t.Run("Key_Boundaries", func(t *testing.T) {
		// Empty key
		if err := repo.StorageSet(p.ID, "", []byte("v")); err == nil {
			t.Errorf("Expected error for empty key, got nil")
		}

		// Spaces only
		if err := repo.StorageSet(p.ID, "   \t\n  ", []byte("v")); err == nil {
			t.Errorf("Expected error for whitespace-only key, got nil")
		}

		// 1-byte key
		k1 := "a"
		if err := repo.StorageSet(p.ID, k1, []byte("v1")); err != nil {
			t.Errorf("Failed to set 1-byte key: %v", err)
		}

		// Exactly 255-byte key
		k255 := strings.Repeat("k", 255)
		if err := repo.StorageSet(p.ID, k255, []byte("v255")); err != nil {
			t.Errorf("Failed to set 255-byte key: %v", err)
		}

		// Exactly 256-byte key (MaxStorageKeyLength)
		k256 := strings.Repeat("k", 256)
		if err := repo.StorageSet(p.ID, k256, []byte("v256")); err != nil {
			t.Errorf("Failed to set 256-byte key: %v", err)
		}
		val256, err := repo.StorageGet(p.ID, k256)
		if err != nil || string(val256) != "v256" {
			t.Errorf("Get 256-byte key failed: val=%s, err=%v", string(val256), err)
		}

		// Exactly 257-byte key (MaxStorageKeyLength + 1) -> MUST FAIL
		k257 := strings.Repeat("k", 257)
		if err := repo.StorageSet(p.ID, k257, []byte("v257")); err == nil {
			t.Errorf("Expected error for 257-byte key, got nil")
		}

		// 1024-byte key -> MUST FAIL
		k1024 := strings.Repeat("k", 1024)
		if err := repo.StorageSet(p.ID, k1024, []byte("v1024")); err == nil {
			t.Errorf("Expected error for 1024-byte key, got nil")
		}
	})

	// --- 2. VALUE BOUNDARY TESTS ---
	t.Run("Value_Boundaries", func(t *testing.T) {
		// nil slice -> stored as empty byte slice
		if err := repo.StorageSet(p.ID, "nil-val", nil); err != nil {
			t.Errorf("StorageSet with nil value failed: %v", err)
		}
		valNil, err := repo.StorageGet(p.ID, "nil-val")
		if err != nil {
			t.Errorf("StorageGet for nil-val failed: %v", err)
		}
		// If valNil == nil, it is indistinguishable from sql.ErrNoRows (non-existent key)
		if valNil == nil {
			t.Errorf("DEFECT: StorageGet for existing key with nil/empty value returned nil (indistinguishable from sql.ErrNoRows)")
		}

		// 0-byte slice []byte{}
		if err := repo.StorageSet(p.ID, "empty-slice", []byte{}); err != nil {
			t.Errorf("StorageSet with []byte{} failed: %v", err)
		}
		valEmpty, err := repo.StorageGet(p.ID, "empty-slice")
		if err != nil {
			t.Errorf("StorageGet for empty-slice failed: %v", err)
		}
		if valEmpty == nil {
			t.Errorf("DEFECT: StorageGet for existing key with 0-byte slice returned nil (indistinguishable from sql.ErrNoRows)")
		}

		// Exactly 4 MB (4194304 bytes)
		fourMB := make([]byte, MaxStorageValueLength)
		// fill with non-zero pseudorandom bytes to ensure real storage
		for i := range fourMB {
			fourMB[i] = byte(i % 251)
		}
		t.Logf("Writing 4MB value...")
		start := time.Now()
		if err := repo.StorageSet(p.ID, "four-mb-val", fourMB); err != nil {
			t.Fatalf("StorageSet 4MB value failed: %v", err)
		}
		t.Logf("4MB write completed in %v", time.Since(start))

		// Read back 4MB and verify byte-for-byte
		start = time.Now()
		valRead, err := repo.StorageGet(p.ID, "four-mb-val")
		if err != nil {
			t.Fatalf("StorageGet 4MB value failed: %v", err)
		}
		t.Logf("4MB read completed in %v", time.Since(start))
		if len(valRead) != MaxStorageValueLength {
			t.Errorf("4MB read length mismatch: got %d, want %d", len(valRead), MaxStorageValueLength)
		}
		if !bytes.Equal(valRead, fourMB) {
			t.Errorf("4MB read byte content corrupted!")
		}

		// 4 MB + 1 byte (4194305 bytes) -> MUST FAIL
		fourMBPlusOne := make([]byte, MaxStorageValueLength+1)
		if err := repo.StorageSet(p.ID, "four-mb-plus-one", fourMBPlusOne); err == nil {
			t.Errorf("Expected error for 4MB + 1 byte value, got nil")
		} else {
			t.Logf("4MB + 1 byte properly rejected with: %v", err)
		}
	})

	// --- 3. BINARY INTEGRITY TESTS ---
	t.Run("Binary_Integrity", func(t *testing.T) {
		// Value with null bytes, 0xFF, high-bit bytes, control characters
		binaryPayload := []byte{
			0x00, 0x00, 0x01, 0xFF, 0xFE, 0x00, 0x7F, 0x80,
			0x1B, 0x0A, 0x0D, 0x00, 0xDE, 0xAD, 0xBE, 0xEF,
		}
		if err := repo.StorageSet(p.ID, "bin-data", binaryPayload); err != nil {
			t.Fatalf("StorageSet binary payload failed: %v", err)
		}

		binRead, err := repo.StorageGet(p.ID, "bin-data")
		if err != nil {
			t.Fatalf("StorageGet binary payload failed: %v", err)
		}
		if !bytes.Equal(binRead, binaryPayload) {
			t.Errorf("Binary payload corrupted! Got %v, want %v", binRead, binaryPayload)
		}
	})

	// --- 4. MULTI-BYTE UTF-8 PREFIX INVESTIGATION ---
	t.Run("UTF8_Prefix_Investigation", func(t *testing.T) {
		// Test multi-byte prefix: e.g. "用户:" or "指标:"
		utf8Prefix := "指标:"
		k1 := "指标:cpu"
		k2 := "指标:memory"
		k3 := "其他:disk"

		_ = repo.StorageSet(p.ID, k1, []byte("cpu-data"))
		_ = repo.StorageSet(p.ID, k2, []byte("mem-data"))
		_ = repo.StorageSet(p.ID, k3, []byte("disk-data"))

		keys, err := repo.StorageListKeys(p.ID, utf8Prefix)
		if err != nil {
			t.Fatalf("StorageListKeys failed: %v", err)
		}

		runeCount := utf8.RuneCountInString(utf8Prefix)
		byteCount := len(utf8Prefix)
		t.Logf("Prefix: %q, byte count: %d, rune count: %d, returned keys: %v", utf8Prefix, byteCount, runeCount, keys)

		// Check whether keys were found
		if len(keys) != 2 {
			t.Errorf("CRITICAL BUG FOUND: UTF-8 prefix %q (rune count=%d, byte count=%d) failed to match keys %v! Got: %v",
				utf8Prefix, runeCount, byteCount, []string{k1, k2}, keys)
		}
	})
}

// ============================================================================
// SUITE 4: Cascading Deletes and Foreign Key Enforcement
// ============================================================================

func TestStressStorageCascadingDeletes(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	// 1. Foreign Key Enforcement: Attempting StorageSet for non-existent plugin
	t.Run("FK_Rejection_For_NonExistent_Plugin", func(t *testing.T) {
		err := repo.StorageSet("ghost-plugin-does-not-exist", "some_key", []byte("some_val"))
		if err == nil {
			t.Errorf("SECURITY RISK: StorageSet succeeded for non-existent plugin ID! Foreign key constraints are NOT being enforced.")
		} else {
			t.Logf("StorageSet for non-existent plugin properly rejected: %v", err)
		}
	})

	// 2. Cascading Delete Test
	t.Run("Cascade_On_Plugin_Delete", func(t *testing.T) {
		victim := &model.Plugin{ID: "victim-plugin", Name: "Victim", Version: "1.0.0"}
		survivor := &model.Plugin{ID: "survivor-plugin", Name: "Survivor", Version: "1.0.0"}

		if err := repo.Create(victim); err != nil {
			t.Fatalf("Create victim failed: %v", err)
		}
		if err := repo.Create(survivor); err != nil {
			t.Fatalf("Create survivor failed: %v", err)
		}

		// Insert 50 entries into victim and survivor
		for i := 0; i < 50; i++ {
			k := fmt.Sprintf("key_%03d", i)
			v := []byte(fmt.Sprintf("val_%03d", i))
			_ = repo.StorageSet(victim.ID, k, v)
			_ = repo.StorageSet(survivor.ID, k, v)
		}

		vCount, _ := repo.StorageCount(victim.ID)
		sCount, _ := repo.StorageCount(survivor.ID)
		if vCount != 50 || sCount != 50 {
			t.Fatalf("Setup count mismatch: victim=%d, survivor=%d", vCount, sCount)
		}

		// Delete victim plugin
		if err := repo.Delete(victim.ID); err != nil {
			t.Fatalf("Delete victim plugin failed: %v", err)
		}

		// Confirm victim plugin is gone from plugins table
		p, err := repo.GetByID(victim.ID)
		if err != nil || p != nil {
			t.Fatalf("Victim plugin still exists in plugins table: %v", p)
		}

		// Confirm CASCADE eliminated all victim storage entries
		vCountAfter, err := repo.StorageCount(victim.ID)
		if err != nil {
			t.Fatalf("StorageCount failed: %v", err)
		}
		if vCountAfter != 0 {
			t.Errorf("CASCADE FAILED! Victim plugin storage entries were not cascaded: count=%d", vCountAfter)
		}

		// Confirm survivor storage entries are 100% untouched
		sCountAfter, _ := repo.StorageCount(survivor.ID)
		if sCountAfter != 50 {
			t.Errorf("Survivor storage was corrupted by victim deletion! count=%d", sCountAfter)
		}

		// Direct raw SQL verification: verify no orphaned rows in plugin_storage
		var orphanedCount int
		err = repo.db.QueryRow("SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = ?", victim.ID).Scan(&orphanedCount)
		if err != nil || orphanedCount != 0 {
			t.Errorf("Raw SQL found %d orphaned rows in plugin_storage for deleted plugin %s", orphanedCount, victim.ID)
		}
	})
}

// ============================================================================
// SUITE 5: High-Concurrency Stress Test
// ============================================================================

func TestStressStorageConcurrency(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	const (
		numTenants    = 8
		numGoroutines = 24
		numOpsPerRout = 50
	)

	// Create tenants
	tenants := make([]string, numTenants)
	for i := 0; i < numTenants; i++ {
		tenants[i] = fmt.Sprintf("concurrent-tenant-%02d", i)
		p := &model.Plugin{ID: tenants[i], Name: "Tenant " + tenants[i], Version: "1.0.0"}
		if err := repo.Create(p); err != nil {
			t.Fatalf("Create tenant %s failed: %v", tenants[i], err)
		}
	}

	var wg sync.WaitGroup
	errCh := make(chan error, numGoroutines*numOpsPerRout)

	startSignal := make(chan struct{})

	t.Logf("Launching %d goroutines across %d tenants (total ops: %d)...",
		numGoroutines, numTenants, numGoroutines*numOpsPerRout)

	for g := 0; g < numGoroutines; g++ {
		wg.Add(1)
		routID := g
		tenantID := tenants[g%numTenants]

		go func() {
			defer wg.Done()
			<-startSignal

			for op := 0; op < numOpsPerRout; op++ {
				key := fmt.Sprintf("k_%d_%d", routID, op%10)
				val := []byte(fmt.Sprintf("val_from_g%d_op%d_time%d", routID, op, time.Now().UnixNano()))

				switch op % 4 {
				case 0, 1: // Write / Upsert
					if err := repo.StorageSet(tenantID, key, val); err != nil {
						errCh <- fmt.Errorf("[%s] Set error: %w", tenantID, err)
						return
					}
				case 2: // Read
					_, err := repo.StorageGet(tenantID, key)
					if err != nil {
						errCh <- fmt.Errorf("[%s] Get error: %w", tenantID, err)
						return
					}
				case 3: // List / Count
					_, err := repo.StorageListKeys(tenantID, "k_")
					if err != nil {
						errCh <- fmt.Errorf("[%s] ListKeys error: %w", tenantID, err)
						return
					}
				}
			}
		}()
	}

	startTime := time.Now()
	close(startSignal) // Unleash all goroutines at once
	wg.Wait()
	close(errCh)
	duration := time.Since(startTime)

	t.Logf("Completed %d concurrent operations in %v (throughput: %.1f ops/sec)",
		numGoroutines*numOpsPerRout, duration,
		float64(numGoroutines*numOpsPerRout)/duration.Seconds())

	// Check if any errors occurred
	var errCount int
	for err := range errCh {
		t.Errorf("Concurrency operation failed: %v", err)
		errCount++
		if errCount > 10 {
			t.Fatalf("Too many concurrency errors (%d+), aborting check", errCount)
		}
	}
	if errCount > 0 {
		t.Fatalf("Total concurrency errors: %d", errCount)
	}

	// Verify tenant isolation post-concurrency:
	// Verify that all keys stored in tenant X indeed belong to tenant X
	for _, tid := range tenants {
		keys, err := repo.StorageListKeys(tid, "")
		if err != nil {
			t.Fatalf("Post-concurrency list for %s failed: %v", tid, err)
		}
		for _, k := range keys {
			val, err := repo.StorageGet(tid, k)
			if err != nil || val == nil {
				t.Errorf("[%s] Key %s has nil/error value after concurrent load: %v", tid, k, err)
			}
		}
	}
}

// Concurrent read-write on the exact same key by multiple goroutines
func TestStressStorageHotKeyContention(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	p := &model.Plugin{ID: "hotkey-tenant", Name: "HotKey", Version: "1.0.0"}
	if err := repo.Create(p); err != nil {
		t.Fatalf("Create plugin failed: %v", err)
	}

	const (
		numWriters = 10
		numReaders = 10
		iterations = 100
		hotKey     = "shared_hot_counter"
	)

	var wg sync.WaitGroup
	errCh := make(chan error, (numWriters+numReaders)*iterations)
	startSignal := make(chan struct{})

	// Writers
	for w := 0; w < numWriters; w++ {
		wg.Add(1)
		writerID := w
		go func() {
			defer wg.Done()
			<-startSignal

			for i := 0; i < iterations; i++ {
				val := []byte(fmt.Sprintf("w%d_seq%d", writerID, i))
				if err := repo.StorageSet(p.ID, hotKey, val); err != nil {
					errCh <- fmt.Errorf("Writer %d iteration %d failed: %w", writerID, i, err)
					return
				}
			}
		}()
	}

	// Readers
	for r := 0; r < numReaders; r++ {
		wg.Add(1)
		readerID := r
		go func() {
			defer wg.Done()
			<-startSignal

			for i := 0; i < iterations; i++ {
				val, err := repo.StorageGet(p.ID, hotKey)
				if err != nil {
					errCh <- fmt.Errorf("Reader %d iteration %d failed: %w", readerID, i, err)
					return
				}
				// If key is read, it must start with "w"
				if val != nil && !strings.HasPrefix(string(val), "w") {
					errCh <- fmt.Errorf("Corrupted hotkey read by reader %d: %q", readerID, string(val))
					return
				}
			}
		}()
	}

	close(startSignal)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("HotKey error: %v", err)
	}

	finalVal, err := repo.StorageGet(p.ID, hotKey)
	if err != nil || finalVal == nil {
		t.Fatalf("Final hotkey value missing or error: %v", err)
	}
	t.Logf("Final hotkey value after contention: %s", string(finalVal))
}

// Concurrent cascading delete while writers and readers are actively operating
func TestStressStorageConcurrentCascadeDelete(t *testing.T) {
	repo, cleanup := setupTestPluginDB(t)
	defer cleanup()

	victim := &model.Plugin{ID: "doomed-plugin", Name: "Doomed", Version: "1.0.0"}
	if err := repo.Create(victim); err != nil {
		t.Fatalf("Create plugin failed: %v", err)
	}

	const (
		numWriters = 5
		numReaders = 5
		duration   = 200 * time.Millisecond
	)

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// Writers
	for w := 0; w < numWriters; w++ {
		wg.Add(1)
		wid := w
		go func() {
			defer wg.Done()
			seq := 0
			for {
				select {
				case <-stop:
					return
				default:
					k := fmt.Sprintf("k_%d_%d", wid, seq%10)
					v := []byte(fmt.Sprintf("v_%d", seq))
					_ = repo.StorageSet(victim.ID, k, v)
					seq++
					time.Sleep(500 * time.Microsecond)
				}
			}
		}()
	}

	// Readers
	for r := 0; r < numReaders; r++ {
		wg.Add(1)
		rid := r
		go func() {
			defer wg.Done()
			seq := 0
			for {
				select {
				case <-stop:
					return
				default:
					k := fmt.Sprintf("k_%d_%d", rid%numWriters, seq%10)
					_, _ = repo.StorageGet(victim.ID, k)
					seq++
					time.Sleep(500 * time.Microsecond)
				}
			}
		}()
	}

	// Let writers and readers generate load for 50ms, then trigger Delete(victim.ID)
	time.Sleep(50 * time.Millisecond)
	deleteErr := repo.Delete(victim.ID)
	if deleteErr != nil {
		t.Errorf("Concurrent delete failed: %v", deleteErr)
	}

	// Run a bit longer while delete has executed
	time.Sleep(50 * time.Millisecond)
	close(stop)
	wg.Wait()

	// Verify that victim is completely deleted
	countAfter, _ := repo.StorageCount(victim.ID)
	t.Logf("Storage count after concurrent cascade delete: %d", countAfter)
	if countAfter != 0 {
		t.Errorf("Orphaned storage rows remaining after concurrent cascade delete: %d", countAfter)
	}
}

// Pseudo-random helper
func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
