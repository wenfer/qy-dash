package e2e

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"qy-dash/internal/plugin/installer"
	"qy-dash/internal/plugin/market"
	"qy-dash/internal/store"
	"qy-dash/tests/e2e/harness"

	_ "modernc.org/sqlite"
)

func setupM3AdversarialTestDB(t *testing.T) (*sql.DB, *store.PluginRepository) {
	t.Helper()
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "adversarial_m3.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("setupM3AdversarialTestDB: InitDB failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, store.NewPluginRepository(db)
}

func buildAdversarialZip(files map[string][]byte) []byte {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	for name, content := range files {
		f, err := zw.Create(name)
		if err != nil {
			panic(fmt.Sprintf("buildAdversarialZip failed on entry %s: %v", name, err))
		}
		_, _ = f.Write(content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

// ============================================================================
// 1. MALICIOUS ZIP PACKAGES: ZIP-SLIP PATH TRAVERSAL VARIANTS
// ============================================================================

func TestAdversarialM3_ZipSlipVariants(t *testing.T) {
	destDir := t.TempDir()

	testVariants := []struct {
		name      string
		entryPath string
	}{
		{name: "standard dot-dot unix", entryPath: "../../etc/passwd"},
		{name: "deep nested escape", entryPath: "../../../../tmp/pwn.sh"},
		{name: "middle dot-dot traversal", entryPath: "foo/../../bar.txt"},
		{name: "absolute unix root", entryPath: "/tmp/pwn"},
		{name: "absolute windows backslash root", entryPath: "\\windows\\win.ini"},
		{name: "windows drive letter uppercase backslash", entryPath: "C:\\windows\\win.ini"},
		{name: "windows drive letter lowercase forward slash", entryPath: "d:/system32/cmd.exe"},
		{name: "windows drive letter no slash", entryPath: "C:foo.txt"},
		{name: "complex mixed separator traversal", entryPath: "sub\\dir/../../../../etc/shadow"},
		{name: "dot dot in directory entry", entryPath: "assets/../../escape_dir/"},
	}

	for _, tc := range testVariants {
		t.Run(tc.name, func(t *testing.T) {
			cleanSubDest := filepath.Join(destDir, "subtest-"+strings.ReplaceAll(tc.name, " ", "_"))
			_ = os.MkdirAll(cleanSubDest, 0755)

			zipBytes := buildAdversarialZip(map[string][]byte{
				"plugin.json": []byte(`{"id":"slip-plugin","name":"Slip","version":"1.0.0","main":"bin/run"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
				tc.entryPath:  []byte("malicious injected payload"),
			})

			// 1. Direct unpacker validation
			_, _, err := installer.UnpackZipBytes(zipBytes, cleanSubDest, installer.DefaultUnpackOptions())
			if err == nil {
				t.Fatalf("[%s] expected ErrSecurityViolation for entry %q, but got nil", tc.name, tc.entryPath)
			}
			if !errors.Is(err, installer.ErrSecurityViolation) {
				t.Fatalf("[%s] expected errors.Is(err, ErrSecurityViolation), got %v", tc.name, err)
			}
			if !strings.Contains(err.Error(), "zip-slip") {
				t.Fatalf("[%s] expected error message to mention 'zip-slip', got %v", tc.name, err)
			}

			// 2. Strict Invariant: NO files from the package may be extracted into cleanSubDest
			entries, _ := os.ReadDir(cleanSubDest)
			if len(entries) > 0 {
				var names []string
				for _, e := range entries {
					names = append(names, e.Name())
				}
				t.Fatalf("[%s] files were extracted before rejection! entries found: %v", tc.name, names)
			}
		})
	}
}

func TestAdversarialM3_ZipSlipSymlinkEscape(t *testing.T) {
	destDir := t.TempDir()

	// Build zip containing a symlink that points outside the extraction root
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)

	// Add plugin.json
	fManifest, _ := zw.Create("plugin.json")
	_, _ = fManifest.Write([]byte(`{"id":"symlink-escape","name":"Symlink Escape","version":"1.0.0","main":"bin/run"}`))

	// Add bin/run
	fBin, _ := zw.Create("bin/run")
	_, _ = fBin.Write([]byte("#!/bin/sh\nexit 0"))

	// Add malicious symlink pointing to /etc/passwd
	symHeader := &zip.FileHeader{
		Name: "link_to_etc",
	}
	symHeader.SetMode(os.ModeSymlink | 0777)
	symWriter, _ := zw.CreateHeader(symHeader)
	_, _ = symWriter.Write([]byte("../../etc/passwd"))

	_ = zw.Close()

	_, _, err := installer.UnpackZipBytes(buf.Bytes(), destDir, installer.DefaultUnpackOptions())
	if err == nil {
		t.Fatalf("expected symlink escape rejection, got nil")
	}
	if !errors.Is(err, installer.ErrSecurityViolation) {
		t.Fatalf("expected ErrSecurityViolation for symlink escape, got: %v", err)
	}

	entries, _ := os.ReadDir(destDir)
	if len(entries) > 0 {
		t.Fatalf("files extracted despite symlink escape violation: %d entries", len(entries))
	}
}

// ============================================================================
// 2. MALICIOUS ZIP PACKAGES: CORRUPTED, TRUNCATED & EMPTY ARCHIVES
// ============================================================================

func TestAdversarialM3_EmptyAndCorruptedArchives(t *testing.T) {
	destDir := t.TempDir()
	_, repo := setupM3AdversarialTestDB(t)

	inst, err := installer.NewPluginInstaller(installer.Config{
		PluginsDir: filepath.Join(destDir, "installed_plugins"),
		PluginRepo: repo,
	})
	if err != nil {
		t.Fatalf("NewPluginInstaller failed: %v", err)
	}

	// 1. 0-byte archive (empty file / slice)
	t.Run("zero-byte archive", func(t *testing.T) {
		emptyBytes := []byte{}
		_, _, err := installer.UnpackZipBytes(emptyBytes, destDir, installer.DefaultUnpackOptions())
		if err == nil {
			t.Fatalf("expected failure on 0-byte zip, got nil")
		}

		ctx := context.Background()
		_, err = inst.InstallFromZip(ctx, bytes.NewReader(emptyBytes), 0, "")
		if err == nil {
			t.Fatalf("expected InstallFromZip to reject 0-byte archive, got nil")
		}
	})

	// 2. Corrupted zip header (plain text / invalid magic)
	t.Run("corrupted zip magic header", func(t *testing.T) {
		corruptedData := []byte("PK\x00\x00_NOT_A_VALID_ZIP_ARCHIVE_HEADER_CORRUPTED_1234567890")
		_, _, err := installer.UnpackZipBytes(corruptedData, destDir, installer.DefaultUnpackOptions())
		if err == nil {
			t.Fatalf("expected failure on corrupted zip header, got nil")
		}

		ctx := context.Background()
		h := sha256.Sum256(corruptedData)
		_, err = inst.InstallFromZip(ctx, bytes.NewReader(corruptedData), int64(len(corruptedData)), hex.EncodeToString(h[:]))
		if err == nil {
			t.Fatalf("expected InstallFromZip to reject corrupted header, got nil")
		}
	})

	// 3. Truncated zip archive
	t.Run("truncated zip archive", func(t *testing.T) {
		validZip := buildAdversarialZip(map[string][]byte{
			"plugin.json": []byte(`{"id":"p-trunc","name":"Trunc","version":"1.0.0","main":"bin/run"}`),
			"bin/run":     bytes.Repeat([]byte("#!/bin/sh\necho ok\n"), 200),
		})

		// Cut the zip in the middle
		truncatedZip := validZip[:len(validZip)/2]

		_, _, err := installer.UnpackZipBytes(truncatedZip, destDir, installer.DefaultUnpackOptions())
		if err == nil {
			t.Fatalf("expected failure on truncated zip bytes, got nil")
		}

		ctx := context.Background()
		h := sha256.Sum256(truncatedZip)
		_, err = inst.InstallFromZip(ctx, bytes.NewReader(truncatedZip), int64(len(truncatedZip)), hex.EncodeToString(h[:]))
		if err == nil {
			t.Fatalf("expected InstallFromZip to reject truncated archive, got nil")
		}
	})
}

// ============================================================================
// 3. MISSING OR MALFORMED PLUGIN.JSON MANIFESTS
// ============================================================================

func TestAdversarialM3_ManifestValidationFailures(t *testing.T) {
	destDir := t.TempDir()

	testCases := []struct {
		name          string
		files         map[string][]byte
		expectedError error
		errorContains string
	}{
		{
			name: "missing plugin.json entirely",
			files: map[string][]byte{
				"bin/run": []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestMissing,
			errorContains: "missing plugin.json",
		},
		{
			name: "malformed json syntax",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "bad-json", "name": `),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "invalid plugin.json",
		},
		{
			name: "missing id field",
			files: map[string][]byte{
				"plugin.json": []byte(`{"name": "No ID", "version": "1.0.0", "main": "bin/run"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "missing required field: id",
		},
		{
			name: "invalid id with spaces or path characters",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "invalid id/with/slashes", "name": "Bad", "version": "1.0.0", "main": "bin/run"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "invalid plugin id",
		},
		{
			name: "missing name field",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "p-noname", "version": "1.0.0", "main": "bin/run"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "missing required field: name",
		},
		{
			name: "missing version field",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "p-nover", "name": "No Ver", "main": "bin/run"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "missing required field: version",
		},
		{
			name: "missing main field",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "p-nomain", "name": "No Main", "version": "1.0.0"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "missing required field: main",
		},
		{
			name: "main field attempts path traversal",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "p-traversal-main", "name": "Bad Main", "version": "1.0.0", "main": "../escape"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "must be a relative path within plugin",
		},
		{
			name: "main field is absolute path",
			files: map[string][]byte{
				"plugin.json": []byte(`{"id": "p-abs-main", "name": "Bad Main", "version": "1.0.0", "main": "/usr/bin/python3"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			},
			expectedError: installer.ErrManifestInvalid,
			errorContains: "must be a relative path within plugin",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			zipBytes := buildAdversarialZip(tc.files)
			cleanSubDest := filepath.Join(destDir, "manifest-test-"+strings.ReplaceAll(tc.name, " ", "_"))

			_, _, err := installer.UnpackZipBytes(zipBytes, cleanSubDest, installer.DefaultUnpackOptions())
			if err == nil {
				t.Fatalf("[%s] expected manifest validation error, got nil", tc.name)
			}
			if tc.expectedError != nil && !errors.Is(err, tc.expectedError) {
				t.Fatalf("[%s] expected error %v, got %v", tc.name, tc.expectedError, err)
			}
			if tc.errorContains != "" && !strings.Contains(err.Error(), tc.errorContains) {
				t.Fatalf("[%s] expected error to contain %q, got: %v", tc.name, tc.errorContains, err)
			}
		})
	}
}

// ============================================================================
// 4. CLAIMED BINARY NOT PRESENT IN ARCHIVE OR IS A DIRECTORY
// ============================================================================

func TestAdversarialM3_ClaimedBinaryNotFoundOrIsDir(t *testing.T) {
	destDir := t.TempDir()
	_, repo := setupM3AdversarialTestDB(t)

	pluginsDir := filepath.Join(destDir, "plugins")
	inst, err := installer.NewPluginInstaller(installer.Config{
		PluginsDir: pluginsDir,
		PluginRepo: repo,
	})
	if err != nil {
		t.Fatalf("NewPluginInstaller failed: %v", err)
	}

	// 1. Main binary totally missing from archive
	t.Run("main binary missing", func(t *testing.T) {
		zipBytes := buildAdversarialZip(map[string][]byte{
			"plugin.json": []byte(`{"id":"p-ghost-bin","name":"Ghost","version":"1.0.0","main":"bin/ghost"}`),
			"bin/other":   []byte("#!/bin/sh\necho wrong"),
		})

		_, _, err := installer.UnpackZipBytes(zipBytes, filepath.Join(destDir, "unpack_ghost"), installer.DefaultUnpackOptions())
		if err == nil || !errors.Is(err, installer.ErrBinaryNotFound) {
			t.Fatalf("expected ErrBinaryNotFound, got: %v", err)
		}

		ctx := context.Background()
		h := sha256.Sum256(zipBytes)
		_, err = inst.InstallFromZip(ctx, bytes.NewReader(zipBytes), int64(len(zipBytes)), hex.EncodeToString(h[:]))
		if err == nil || !errors.Is(err, installer.ErrBinaryNotFound) {
			t.Fatalf("expected installer to reject missing binary with ErrBinaryNotFound, got: %v", err)
		}

		// Verify atomic rollback: no staging directory remains in pluginsDir
		entries, _ := os.ReadDir(pluginsDir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".staging-pkg-") || e.Name() == "p-ghost-bin" {
				t.Fatalf("leftover directory after binary-not-found rollback: %s", e.Name())
			}
		}

		// Verify SQLite record was not saved
		stored, _ := repo.GetByID("p-ghost-bin")
		if stored != nil {
			t.Fatalf("p-ghost-bin was unexpectedly persisted in SQLite")
		}
	})

	// 2. Main binary entry is actually a directory (directory trick)
	t.Run("main binary is a directory", func(t *testing.T) {
		buf := new(bytes.Buffer)
		zw := zip.NewWriter(buf)

		fManifest, _ := zw.Create("plugin.json")
		_, _ = fManifest.Write([]byte(`{"id":"p-dir-bin","name":"DirBin","version":"1.0.0","main":"bin/run"}`))

		// Create bin/run/ as a directory instead of a regular executable file
		_, _ = zw.Create("bin/run/")
		_ = zw.Close()

		zipBytes := buf.Bytes()
		_, _, err := installer.UnpackZipBytes(zipBytes, filepath.Join(destDir, "unpack_dirbin"), installer.DefaultUnpackOptions())
		if err == nil || !errors.Is(err, installer.ErrBinaryNotFound) {
			t.Fatalf("expected ErrBinaryNotFound when main is a directory, got: %v", err)
		}
	})
}

// ============================================================================
// 5. SHA-256 TAMPERING & STREAMING + ZERO INODE LEAK STRESS HARNESS
// ============================================================================

func TestAdversarialM3_SHA256TamperingAndInodeLeakVerification(t *testing.T) {
	stagingDir := t.TempDir()
	_, repo := setupM3AdversarialTestDB(t)

	// Valid zip package
	validZip := buildAdversarialZip(map[string][]byte{
		"plugin.json": []byte(`{"id":"tamper-target","name":"Tamper Target","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     bytes.Repeat([]byte("#!/bin/sh\necho run\n"), 100),
	})
	hValid := sha256.Sum256(validZip)
	validSHA256 := hex.EncodeToString(hValid[:])

	// 1. Single byte modification test
	t.Run("single byte flip in payload causes strict mismatch rejection", func(t *testing.T) {
		// Flip a single byte at offset 50
		tamperedZip := make([]byte, len(validZip))
		copy(tamperedZip, validZip)
		tamperedZip[50] ^= 0xFF

		inst, err := installer.NewPluginInstaller(installer.Config{
			PluginsDir: filepath.Join(stagingDir, "plugins_1"),
			PluginRepo: repo,
		})
		if err != nil {
			t.Fatalf("NewPluginInstaller: %v", err)
		}

		ctx := context.Background()
		_, err = inst.InstallFromZip(ctx, bytes.NewReader(tamperedZip), int64(len(tamperedZip)), validSHA256)
		if err == nil {
			t.Fatalf("expected ErrChecksumMismatch on 1-byte tamper, got nil")
		}
		if !errors.Is(err, installer.ErrChecksumMismatch) && !strings.Contains(err.Error(), "sha256 mismatch") {
			t.Fatalf("expected ErrChecksumMismatch, got: %v", err)
		}

		// Ensure nothing registered in DB
		p, _ := repo.GetByID("tamper-target")
		if p != nil {
			t.Fatalf("tampered package found in database")
		}
	})

	// 2. High-iteration Inode & Temp File Leak Stress Harness
	t.Run("zero inode and zero temp file leak under consecutive checksum mismatch attacks", func(t *testing.T) {
		fetchTempDir := filepath.Join(stagingDir, "fetcher_temp")
		_ = os.MkdirAll(fetchTempDir, 0700)

		// Create mock HTTP server serving tampered bytes
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tampered := make([]byte, len(validZip))
			copy(tampered, validZip)
			tampered[10] ^= 0x01 // tamper 1 byte
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(tampered)))
			_, _ = w.Write(tampered)
		}))
		defer server.Close()

		fetcher := market.NewReleaseFetcher(market.FetcherConfig{
			TempDir:       fetchTempDir,
			MirrorTimeout: 2 * time.Second,
			DirectTimeout: 5 * time.Second,
		}, nil, server.Client())

		// Count initial entries in fetchTempDir
		initialEntries, err := os.ReadDir(fetchTempDir)
		if err != nil {
			t.Fatalf("ReadDir failed: %v", err)
		}
		initialCount := len(initialEntries)

		const stressIterations = 30
		for i := 0; i < stressIterations; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, fErr := fetcher.FetchRelease(ctx, market.FetchRequest{
				PluginID:       fmt.Sprintf("leak-test-%d", i),
				DownloadURL:    server.URL + "/release.zip",
				ExpectedSHA256: validSHA256,
			})
			cancel()

			if fErr == nil {
				t.Fatalf("iteration %d: expected checksum mismatch error, got nil", i)
			}
			var chkErr *market.ErrChecksumMismatch
			if !errors.As(fErr, &chkErr) {
				t.Fatalf("iteration %d: expected *market.ErrChecksumMismatch, got %v", i, fErr)
			}
		}

		// Verify zero file leakage
		postEntries, err := os.ReadDir(fetchTempDir)
		if err != nil {
			t.Fatalf("post ReadDir failed: %v", err)
		}
		postCount := len(postEntries)

		if postCount != initialCount {
			t.Fatalf("INODE / TEMP FILE LEAK DETECTED! Initial files: %d, Post files: %d (leaked %d files)",
				initialCount, postCount, postCount-initialCount)
		}
	})
}

// ============================================================================
// 6. MIRROR RESILIENCY & NETWORK ADVERSITY: HANGING MIRROR (504 / TIMEOUT)
// ============================================================================

func TestAdversarialM3_HangingMirrorFallbackToDirect(t *testing.T) {
	validZip := buildAdversarialZip(map[string][]byte{
		"plugin.json": []byte(`{"id":"p-hanging","name":"Hanging","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	hValid := sha256.Sum256(validZip)
	validSHA256 := hex.EncodeToString(hValid[:])

	var directHits int32
	var mirrorHits int32

	// Direct server serving healthy zip
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&directHits, 1)
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
		_, _ = w.Write(validZip)
	}))
	defer directServer.Close()

	// Mirror proxy simulating 504 / timeout by hanging for 3 seconds
	mirrorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&mirrorHits, 1)
		// Hang until client cancels / times out
		select {
		case <-time.After(3 * time.Second):
			http.Error(w, "Gateway Timeout", http.StatusGatewayTimeout)
		case <-r.Context().Done():
			// Client disconnected
			return
		}
	}))
	defer mirrorServer.Close()

	mirrorMgr := market.NewMirrorManager(market.MirrorConfig{
		Prefix:  mirrorServer.URL,
		Enabled: true,
	}, nil)

	// Configure fetcher with very short MirrorTimeout (150ms) to rapidly trip fallback
	fetcher := market.NewReleaseFetcher(market.FetcherConfig{
		TempDir:       t.TempDir(),
		MirrorTimeout: 150 * time.Millisecond,
		DirectTimeout: 3 * time.Second,
	}, mirrorMgr, http.DefaultClient)

	startTime := time.Now()
	res, err := fetcher.FetchRelease(context.Background(), market.FetchRequest{
		PluginID:       "p-hanging",
		DownloadURL:    directServer.URL + "/release.zip",
		ExpectedSHA256: validSHA256,
	})
	duration := time.Since(startTime)

	if err != nil {
		t.Fatalf("expected seamless fallback to direct download, got: %v", err)
	}
	defer os.Remove(res.StagedPath)

	if res.DownloadedViaMirror {
		t.Fatalf("expected DownloadedViaMirror to be false after mirror timeout")
	}
	if res.SHA256 != validSHA256 {
		t.Fatalf("expected SHA %s, got %s", validSHA256, res.SHA256)
	}
	if atomic.LoadInt32(&mirrorHits) == 0 {
		t.Fatalf("mirror server was not contacted")
	}
	if atomic.LoadInt32(&directHits) == 0 {
		t.Fatalf("direct server was not contacted upon fallback")
	}
	if duration > 2*time.Second {
		t.Fatalf("fallback took too long (%v), mirror timeout SLA violated", duration)
	}
}

// ============================================================================
// 7. MIRROR RESILIENCY & NETWORK ADVERSITY: 502 BAD GATEWAY
// ============================================================================

func TestAdversarialM3_Mirror502BadGatewayFallback(t *testing.T) {
	validZip := buildAdversarialZip(map[string][]byte{
		"plugin.json": []byte(`{"id":"p-502","name":"502 Test","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	hValid := sha256.Sum256(validZip)
	validSHA256 := hex.EncodeToString(hValid[:])

	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
		_, _ = w.Write(validZip)
	}))
	defer directServer.Close()

	// Mirror returns 502 Bad Gateway
	mirrorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Bad Gateway: Upstream GitHub Down", http.StatusBadGateway)
	}))
	defer mirrorServer.Close()

	mirrorMgr := market.NewMirrorManager(market.MirrorConfig{
		Prefix:  mirrorServer.URL,
		Enabled: true,
	}, nil)

	fetcher := market.NewReleaseFetcher(market.FetcherConfig{
		TempDir:       t.TempDir(),
		MirrorTimeout: 2 * time.Second,
		DirectTimeout: 5 * time.Second,
	}, mirrorMgr, http.DefaultClient)

	res, err := fetcher.FetchRelease(context.Background(), market.FetchRequest{
		PluginID:       "p-502",
		DownloadURL:    directServer.URL + "/release.zip",
		ExpectedSHA256: validSHA256,
	})
	if err != nil {
		t.Fatalf("expected fallback to direct server on 502, got error: %v", err)
	}
	defer os.Remove(res.StagedPath)

	if res.DownloadedViaMirror {
		t.Fatalf("expected DownloadedViaMirror to be false on 502 fallback")
	}
	if res.SHA256 != validSHA256 {
		t.Fatalf("checksum mismatch on fallback: %s vs %s", res.SHA256, validSHA256)
	}
}

// ============================================================================
// 8. MIRROR RESILIENCY & NETWORK ADVERSITY: TRUNCATED CHUNKED STREAMS
// ============================================================================

func TestAdversarialM3_TruncatedStreams(t *testing.T) {
	validZip := buildAdversarialZip(map[string][]byte{
		"plugin.json": []byte(`{"id":"p-trunc-stream","name":"Trunc Stream","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     bytes.Repeat([]byte("#!/bin/sh\nexit 0\n"), 200),
	})
	hValid := sha256.Sum256(validZip)
	validSHA256 := hex.EncodeToString(hValid[:])

	// 1. Direct server aborts midway: should fail with ErrTruncatedStream and clean up staged temp file
	t.Run("direct server disconnects midway", func(t *testing.T) {
		tempDir := t.TempDir()
		directAbortingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			// Advertise full length
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
			// Send only 64 bytes and close connection abruptly
			_, _ = w.Write(validZip[:64])
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, _ := hj.Hijack()
				if conn != nil {
					_ = conn.Close()
				}
			}
		}))
		defer directAbortingServer.Close()

		fetcher := market.NewReleaseFetcher(market.FetcherConfig{
			TempDir:       tempDir,
			MirrorTimeout: 1 * time.Second,
			DirectTimeout: 2 * time.Second,
		}, nil, directAbortingServer.Client())

		_, err := fetcher.FetchRelease(context.Background(), market.FetchRequest{
			PluginID:       "p-trunc-stream",
			DownloadURL:    directAbortingServer.URL + "/abort.zip",
			ExpectedSHA256: validSHA256,
		})
		if err == nil {
			t.Fatalf("expected error on truncated stream, got nil")
		}

		// Ensure no temp file remained in tempDir
		entries, _ := os.ReadDir(tempDir)
		if len(entries) > 0 {
			t.Fatalf("temp file leaked after truncated stream error: %d entries", len(entries))
		}
	})

	// 2. Mirror server sends truncated stream, direct server is healthy: seamless fallback succeeds!
	t.Run("mirror sends truncated stream but direct succeeds", func(t *testing.T) {
		directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
			_, _ = w.Write(validZip)
		}))
		defer directServer.Close()

		mirrorTruncServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
			_, _ = w.Write(validZip[:32])
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, _ := hj.Hijack()
				if conn != nil {
					_ = conn.Close()
				}
			}
		}))
		defer mirrorTruncServer.Close()

		mirrorMgr := market.NewMirrorManager(market.MirrorConfig{
			Prefix:  mirrorTruncServer.URL,
			Enabled: true,
		}, nil)

		fetcher := market.NewReleaseFetcher(market.FetcherConfig{
			TempDir:       t.TempDir(),
			MirrorTimeout: 2 * time.Second,
			DirectTimeout: 5 * time.Second,
		}, mirrorMgr, http.DefaultClient)

		res, err := fetcher.FetchRelease(context.Background(), market.FetchRequest{
			PluginID:       "p-trunc-stream-fallback",
			DownloadURL:    directServer.URL + "/release.zip",
			ExpectedSHA256: validSHA256,
		})
		if err != nil {
			t.Fatalf("expected fallback to direct server after mirror truncated stream, got: %v", err)
		}
		defer os.Remove(res.StagedPath)

		if res.DownloadedViaMirror {
			t.Fatalf("expected DownloadedViaMirror to be false")
		}
		if res.SHA256 != validSHA256 {
			t.Fatalf("SHA mismatch: %s vs %s", res.SHA256, validSHA256)
		}
	})
}

// ============================================================================
// 9. ROGUE / TAMPERING MIRROR: IMMEDIATE REJECTION WITHOUT FALLBACK
// ============================================================================

func TestAdversarialM3_RogueMirrorTamperingRejection(t *testing.T) {
	// A rogue mirror serves poisoned bytes under the expected URL.
	// The fetcher must detect the SHA-256 mismatch and abort immediately,
	// rather than treating it as a transient network error.
	validZip := buildAdversarialZip(map[string][]byte{
		"plugin.json": []byte(`{"id":"p-rogue","name":"Rogue","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	hValid := sha256.Sum256(validZip)
	validSHA256 := hex.EncodeToString(hValid[:])

	rogueMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		poisoned := make([]byte, len(validZip))
		copy(poisoned, validZip)
		poisoned[20] ^= 0xEE // poison byte
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(poisoned)))
		_, _ = w.Write(poisoned)
	}))
	defer rogueMirror.Close()

	directCalled := false
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directCalled = true
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(validZip)))
		_, _ = w.Write(validZip)
	}))
	defer directServer.Close()

	mirrorMgr := market.NewMirrorManager(market.MirrorConfig{
		Prefix:  rogueMirror.URL,
		Enabled: true,
	}, nil)

	fetcher := market.NewReleaseFetcher(market.FetcherConfig{
		TempDir:       t.TempDir(),
		MirrorTimeout: 2 * time.Second,
		DirectTimeout: 5 * time.Second,
	}, mirrorMgr, http.DefaultClient)

	_, err := fetcher.FetchRelease(context.Background(), market.FetchRequest{
		PluginID:       "p-rogue",
		DownloadURL:    directServer.URL + "/release.zip",
		ExpectedSHA256: validSHA256,
	})
	if err == nil {
		t.Fatalf("expected immediate rejection on poisoned mirror payload, got nil")
	}

	var chkErr *market.ErrChecksumMismatch
	if !errors.As(err, &chkErr) {
		t.Fatalf("expected *market.ErrChecksumMismatch, got %v", err)
	}

	// Security requirement: Must NOT fall back to direct when mirror served tampered payload!
	if directCalled {
		t.Fatalf("SECURITY VIOLATION: fetcher fell back to direct server after mirror checksum mismatch!")
	}
}

// ============================================================================
// 10. END-TO-END HOST ADVERSARIAL STRESS TEST
// ============================================================================

func TestAdversarialM3_FullHostEndToEndAdversity(t *testing.T) {
	host := harness.NewTestHost(t)

	// 1. Host rejects ZipSlip package and leaves 0 files in plugins dir
	builder := harness.NewPluginZipBuilder("host-slip")
	builder.WithZipSlip("../../escape.txt", []byte("leak"))
	zipBytes, sha, err := builder.Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	_, err = host.InstallPluginArchive(zipBytes, sha)
	if err == nil || !strings.Contains(err.Error(), "zip-slip") {
		t.Fatalf("expected host to reject zip-slip, got: %v", err)
	}

	// Verify escape.txt did not land anywhere
	escapeTarget := filepath.Join(host.PluginsDir, "escape.txt")
	if _, err := os.Stat(escapeTarget); !os.IsNotExist(err) {
		t.Fatalf("CRITICAL SECURITY HOLE: escape.txt was written outside destination: %v", err)
	}

	// 2. Host rejects 1-byte tampered package
	builderTamper := harness.NewPluginZipBuilder("host-tamper")
	builderTamper.WithTamperedSHA256()
	zipTamper, shaTamper, _ := builderTamper.Build()

	_, err = host.InstallPluginArchive(zipTamper, shaTamper)
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected host to reject tampered sha, got: %v", err)
	}

	// Verify plugin record does not exist
	p, _ := host.GetPlugin("host-tamper")
	if p != nil {
		t.Fatalf("tampered plugin registered in SQLite")
	}
}
