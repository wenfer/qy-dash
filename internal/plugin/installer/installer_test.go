package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qy-dash/internal/model"
	"qy-dash/internal/store"

	_ "modernc.org/sqlite"
)

func setupTestDB(t *testing.T) (*sql.DB, *store.PluginRepository) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")
	db, err := store.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	repo := store.NewPluginRepository(db)
	return db, repo
}

// buildZipHelper creates an in-memory zip archive with given files.
func buildZipHelper(files map[string][]byte) []byte {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	for name, content := range files {
		f, _ := zw.Create(name)
		_, _ = f.Write(content)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestUnpack_ZipSlipRejection(t *testing.T) {
	destDir := t.TempDir()

	maliciousEntries := []string{
		"../../../../tmp/evil.sh",
		"../escape.txt",
		"sub/../../evil.sh",
		"/absolute/path/evil",
		"C:\\windows\\evil.exe",
	}

	for _, entry := range maliciousEntries {
		t.Run(entry, func(t *testing.T) {
			zipData := buildZipHelper(map[string][]byte{
				"plugin.json": []byte(`{"id":"p1","name":"P1","version":"1.0.0","main":"bin/run"}`),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
				entry:         []byte("malicious content"),
			})

			_, _, err := UnpackZipBytes(zipData, destDir, DefaultUnpackOptions())
			if err == nil {
				t.Fatalf("expected Zip-Slip rejection for entry %q, got nil", entry)
			}
			if !strings.Contains(err.Error(), "zip-slip") && !errors.Is(err, ErrSecurityViolation) {
				t.Fatalf("expected ErrSecurityViolation containing zip-slip, got: %v", err)
			}
		})
	}
}

func TestUnpack_PermissionsAndManifest(t *testing.T) {
	destDir := t.TempDir()

	// Archive with 0644 mode simulation (default in zip)
	zipData := buildZipHelper(map[string][]byte{
		"plugin.json": []byte(`{"id":"demo-plugin","name":"Demo","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\necho hello"),
		"ui/index.js": []byte("console.log('ui')"),
	})

	manifest, _, err := UnpackZipBytes(zipData, destDir, DefaultUnpackOptions())
	if err != nil {
		t.Fatalf("UnpackZipBytes failed: %v", err)
	}

	if manifest.ID != "demo-plugin" {
		t.Fatalf("expected plugin ID 'demo-plugin', got %s", manifest.ID)
	}

	// Verify bin/run has 0755 permissions
	binPath := filepath.Join(destDir, "bin/run")
	fi, err := os.Stat(binPath)
	if err != nil {
		t.Fatalf("stat bin/run: %v", err)
	}
	if fi.Mode().Perm() != 0755 {
		t.Fatalf("expected 0755 executable permissions, got %o", fi.Mode().Perm())
	}

	// Verify ui/index.js is readable
	uiPath := filepath.Join(destDir, "ui/index.js")
	if _, err := os.Stat(uiPath); err != nil {
		t.Fatalf("ui/index.js missing: %v", err)
	}
}

func TestUnpack_MissingManifestOrBinary(t *testing.T) {
	destDir := t.TempDir()

	// 1. Missing plugin.json
	noManifest := buildZipHelper(map[string][]byte{
		"bin/run": []byte("bin"),
	})
	_, _, err := UnpackZipBytes(noManifest, destDir, DefaultUnpackOptions())
	if err == nil || !strings.Contains(err.Error(), "missing plugin.json") {
		t.Fatalf("expected ErrManifestMissing, got: %v", err)
	}

	// 2. Missing binary declared in main
	missingBin := buildZipHelper(map[string][]byte{
		"plugin.json": []byte(`{"id":"p1","name":"P1","version":"1.0.0","main":"bin/nonexistent"}`),
	})
	_, _, err = UnpackZipBytes(missingBin, destDir, DefaultUnpackOptions())
	if err == nil || !errors.Is(err, ErrBinaryNotFound) {
		t.Fatalf("expected ErrBinaryNotFound, got: %v", err)
	}
}

func TestDevSymlink_InstallAndSafeUninstall(t *testing.T) {
	tempDir := t.TempDir()
	pluginsDir := filepath.Join(tempDir, "plugins")
	devDir := filepath.Join(tempDir, "dev-source-repo")
	_ = os.MkdirAll(devDir, 0755)
	_ = os.MkdirAll(filepath.Join(devDir, "bin"), 0755)

	manifestData := []byte(`{"id":"my-dev-plugin","name":"Dev Plugin","version":"0.1.0","main":"bin/run"}`)
	_ = os.WriteFile(filepath.Join(devDir, "plugin.json"), manifestData, 0644)
	sourceBinary := filepath.Join(devDir, "bin/run")
	_ = os.WriteFile(sourceBinary, []byte("#!/bin/sh\nexit 0"), 0755)

	_, repo := setupTestDB(t)
	inst, err := NewPluginInstaller(Config{
		PluginsDir: pluginsDir,
		PluginRepo: repo,
	})
	if err != nil {
		t.Fatalf("NewPluginInstaller failed: %v", err)
	}

	ctx := context.Background()

	// 1. Install via Dev Symlink
	p, err := inst.InstallFromDevSymlink(ctx, devDir)
	if err != nil {
		t.Fatalf("InstallFromDevSymlink failed: %v", err)
	}
	if p.InstallType != model.PluginInstallTypeSymlink {
		t.Fatalf("expected install type symlink, got %s", p.InstallType)
	}

	symlinkPath := filepath.Join(pluginsDir, "my-dev-plugin")
	fi, err := os.Lstat(symlinkPath)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink at %s", symlinkPath)
	}

	// 2. Uninstall: MUST remove symlink, NEVER touch devDir
	if err := inst.Uninstall(ctx, "my-dev-plugin"); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}

	// Symlink in pluginsDir is removed
	if _, err := os.Lstat(symlinkPath); !os.IsNotExist(err) {
		t.Fatalf("symlink still exists after uninstall")
	}

	// Developer's source directory and binary MUST STILL EXIST intact!
	if _, err := os.Stat(sourceBinary); err != nil {
		t.Fatalf("dev source files were destroyed by uninstall! %v", err)
	}
}

func TestInstall_FromZipUpload(t *testing.T) {
	_, repo := setupTestDB(t)
	tempDir := t.TempDir()
	pluginsDir := filepath.Join(tempDir, "plugins")

	inst, err := NewPluginInstaller(Config{
		PluginsDir: pluginsDir,
		PluginRepo: repo,
	})
	if err != nil {
		t.Fatalf("NewPluginInstaller failed: %v", err)
	}

	zipData := buildZipHelper(map[string][]byte{
		"plugin.json": []byte(`{"id":"zip-plugin","name":"Zip Plugin","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	h := sha256.Sum256(zipData)
	expectedSHA := hex.EncodeToString(h[:])

	ctx := context.Background()

	// Success case
	p, err := inst.InstallFromZip(ctx, bytes.NewReader(zipData), int64(len(zipData)), expectedSHA)
	if err != nil {
		t.Fatalf("InstallFromZip failed: %v", err)
	}
	if p.ID != "zip-plugin" || p.InstallType != model.PluginInstallTypeZip {
		t.Fatalf("unexpected plugin installed: %+v", p)
	}

	// Tampered checksum case
	tamperedZip := buildZipHelper(map[string][]byte{
		"plugin.json": []byte(`{"id":"tampered","name":"Tampered","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	wrongSHA := "1234567890123456789012345678901234567890123456789012345678901234"
	_, err = inst.InstallFromZip(ctx, bytes.NewReader(tamperedZip), int64(len(tamperedZip)), wrongSHA)
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("expected sha256 mismatch error, got: %v", err)
	}

	// Verify tampered plugin record was not created in DB
	stored, _ := repo.GetByID("tampered")
	if stored != nil {
		t.Fatalf("tampered plugin record must not exist in DB")
	}
}

type mockMarketSvc struct {
	releases map[string]*MarketReleaseInfo
	zipData  map[string][]byte
}

func (m *mockMarketSvc) GetRelease(ctx context.Context, pluginID, version string) (*MarketReleaseInfo, error) {
	rel, ok := m.releases[pluginID]
	if !ok {
		return nil, fmt.Errorf("plugin not found in mock market")
	}
	return rel, nil
}

func (m *mockMarketSvc) DownloadRelease(ctx context.Context, downloadURL, expectedSHA256 string) (string, string, error) {
	data, ok := m.zipData[downloadURL]
	if !ok {
		return "", "", fmt.Errorf("download url not found")
	}
	h := sha256.Sum256(data)
	actualSHA := hex.EncodeToString(h[:])

	tempFile, err := os.CreateTemp("", "mock-dl-*.zip")
	if err != nil {
		return "", "", err
	}
	defer tempFile.Close()
	_, _ = tempFile.Write(data)

	return tempFile.Name(), actualSHA, nil
}

func TestInstall_FromMarketplace(t *testing.T) {
	_, repo := setupTestDB(t)
	tempDir := t.TempDir()
	pluginsDir := filepath.Join(tempDir, "plugins")

	zipData := buildZipHelper(map[string][]byte{
		"plugin.json": []byte(`{"id":"mkt-plugin","name":"Marketplace Plugin","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
	})
	h := sha256.Sum256(zipData)
	shaHex := hex.EncodeToString(h[:])

	mockMkt := &mockMarketSvc{
		releases: map[string]*MarketReleaseInfo{
			"mkt-plugin": {
				PluginID:    "mkt-plugin",
				Name:        "Marketplace Plugin",
				Version:     "1.0.0",
				DownloadURL: "https://market.internal/mkt-plugin.zip",
				SHA256:      shaHex,
			},
		},
		zipData: map[string][]byte{
			"https://market.internal/mkt-plugin.zip": zipData,
		},
	}

	inst, err := NewPluginInstaller(Config{
		PluginsDir:    pluginsDir,
		PluginRepo:    repo,
		MarketService: mockMkt,
	})
	if err != nil {
		t.Fatalf("NewPluginInstaller failed: %v", err)
	}

	ctx := context.Background()
	p, err := inst.InstallFromMarketplace(ctx, "mkt-plugin", "1.0.0")
	if err != nil {
		t.Fatalf("InstallFromMarketplace failed: %v", err)
	}

	if p.ID != "mkt-plugin" || p.InstallType != model.PluginInstallTypeMarketplace {
		t.Fatalf("unexpected plugin metadata: %+v", p)
	}

	// Duplicate installation rejection
	_, err = inst.InstallFromMarketplace(ctx, "mkt-plugin", "1.0.0")
	if err == nil || !errors.Is(err, ErrPluginAlreadyExists) {
		t.Fatalf("expected ErrPluginAlreadyExists, got: %v", err)
	}
}

func forgeZipCentralDirectorySizes(zipBytes []byte, forgedSize uint32) []byte {
	out := make([]byte, len(zipBytes))
	copy(out, zipBytes)
	sig := []byte{0x50, 0x4b, 0x01, 0x02} // Central directory file header signature
	idx := 0
	for {
		pos := bytes.Index(out[idx:], sig)
		if pos == -1 {
			break
		}
		headerStart := idx + pos
		if headerStart+46 <= len(out) {
			nameLen := int(out[headerStart+28]) | int(out[headerStart+29])<<8
			nameStart := headerStart + 46
			if nameStart+nameLen <= len(out) {
				fileName := string(out[nameStart : nameStart+nameLen])
				if fileName != "plugin.json" {
					out[headerStart+24] = byte(forgedSize)
					out[headerStart+25] = byte(forgedSize >> 8)
					out[headerStart+26] = byte(forgedSize >> 16)
					out[headerStart+27] = byte(forgedSize >> 24)
				}
			}
		}
		idx = headerStart + 4
	}
	return out
}

func TestUnpack_DecompressionBombCumulativeLimits(t *testing.T) {
	destDir := t.TempDir()

	// 1. Pass 1 rejection when declared sizes exceed MaxTotalBytes
	optsSmall := UnpackOptions{
		MaxFiles:      10,
		MaxFileSize:   500,
		MaxTotalBytes: 600,
	}
	zipDeclaredOversize := buildZipHelper(map[string][]byte{
		"plugin.json": []byte(`{"id":"p-bomb","name":"Bomb","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     bytes.Repeat([]byte("A"), 250),
		"file1.txt":   bytes.Repeat([]byte("B"), 250),
		"file2.txt":   bytes.Repeat([]byte("C"), 250),
	})
	_, _, err := UnpackZipBytes(zipDeclaredOversize, destDir, optsSmall)
	if err == nil || !errors.Is(err, ErrSecurityViolation) {
		t.Fatalf("expected ErrSecurityViolation for declared total size exceed, got: %v", err)
	}

	// 2. Pass 2 rejection when zip header lies (decompression bomb with forged header)
	realFiles := map[string][]byte{
		"plugin.json": []byte(`{"id":"p-bomb2","name":"Bomb2","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     bytes.Repeat([]byte("A"), 350),
		"bomb1.txt":   bytes.Repeat([]byte("B"), 400),
		"bomb2.txt":   bytes.Repeat([]byte("C"), 400),
	}
	realZip := buildZipHelper(realFiles)
	forgedZip := forgeZipCentralDirectorySizes(realZip, 10)

	destDir2 := t.TempDir()
	_, _, err = UnpackZipBytes(forgedZip, destDir2, optsSmall)
	if err == nil || !errors.Is(err, ErrSecurityViolation) {
		t.Fatalf("expected ErrSecurityViolation during Pass 2 cumulative limit check, got: %v", err)
	}

	// 3. Pass 2 rejection when single file lies and exceeds MaxFileSize
	optsPerFile := UnpackOptions{
		MaxFiles:      10,
		MaxFileSize:   200,
		MaxTotalBytes: 2000,
	}
	singleBombFiles := map[string][]byte{
		"plugin.json": []byte(`{"id":"p-bomb3","name":"Bomb3","version":"1.0.0","main":"bin/run"}`),
		"bin/run":     []byte("#!/bin/sh\nexit 0"),
		"big.txt":     bytes.Repeat([]byte("X"), 500),
	}
	singleBombZip := buildZipHelper(singleBombFiles)
	forgedSingleBomb := forgeZipCentralDirectorySizes(singleBombZip, 10)

	destDir3 := t.TempDir()
	_, _, err = UnpackZipBytes(forgedSingleBomb, destDir3, optsPerFile)
	if err == nil || !errors.Is(err, ErrSecurityViolation) {
		t.Fatalf("expected ErrSecurityViolation when entry exceeds MaxFileSize in Pass 2, got: %v", err)
	}
}

func TestUnpack_ReservedPluginIDs(t *testing.T) {
	destDir := t.TempDir()
	reservedIDs := []string{"install", "market"}

	for _, id := range reservedIDs {
		t.Run(id, func(t *testing.T) {
			zipData := buildZipHelper(map[string][]byte{
				"plugin.json": []byte(fmt.Sprintf(`{"id":%q,"name":"Reserved","version":"1.0.0","main":"bin/run"}`, id)),
				"bin/run":     []byte("#!/bin/sh\nexit 0"),
			})
			_, _, err := UnpackZipBytes(zipData, destDir, DefaultUnpackOptions())
			if err == nil || !errors.Is(err, ErrManifestInvalid) {
				t.Fatalf("expected ErrManifestInvalid for reserved ID %q, got: %v", id, err)
			}
		})
	}
}

func TestUnpack_SymlinkRejection(t *testing.T) {
	destDir := t.TempDir()

	buildWithSymlink := func(links [][2]string) []byte {
		buf := new(bytes.Buffer)
		zw := zip.NewWriter(buf)
		add := func(name string, mode os.FileMode, data []byte) {
			hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
			hdr.SetMode(mode)
			w, _ := zw.CreateHeader(hdr)
			_, _ = w.Write(data)
		}
		add("plugin.json", 0644, []byte(`{"id":"sym-test","name":"Sym","version":"1.0.0","main":"bin/run"}`))
		add("bin/run", 0755, []byte("#!/bin/sh\nexit 0"))
		for _, l := range links {
			add(l[0], os.ModeSymlink|0777, []byte(l[1]))
		}
		_ = zw.Close()
		return buf.Bytes()
	}

	// Single symlink inside archive
	singleZip := buildWithSymlink([][2]string{{"ui/link", "index.js"}})
	if _, _, err := UnpackZipBytes(singleZip, destDir, DefaultUnpackOptions()); !errors.Is(err, ErrSecurityViolation) {
		t.Fatalf("expected ErrSecurityViolation for single symlink entry, got: %v", err)
	}

	// Chained symlink Zip Slip payload (dir/a -> .., dir/a/b -> ..)
	chainedZip := buildWithSymlink([][2]string{{"dir/a", ".."}, {"dir/a/b", ".."}})
	if _, _, err := UnpackZipBytes(chainedZip, destDir, DefaultUnpackOptions()); !errors.Is(err, ErrSecurityViolation) {
		t.Fatalf("expected ErrSecurityViolation for chained symlink entries, got: %v", err)
	}
}
