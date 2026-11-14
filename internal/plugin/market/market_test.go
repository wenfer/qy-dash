package market

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMirrorManager_Rewriting(t *testing.T) {
	mgr := NewMirrorManager(MirrorConfig{
		Prefix:  "https://ghproxy.net",
		Enabled: true,
	}, nil)

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "relative release path",
			input:    "/releases/foo-1.0.0.zip",
			expected: "https://ghproxy.net/releases/foo-1.0.0.zip",
		},
		{
			name:     "full github url",
			input:    "https://github.com/org/repo/releases/download/v1.0.0/foo.zip",
			expected: "https://ghproxy.net/https://github.com/org/repo/releases/download/v1.0.0/foo.zip",
		},
		{
			name:     "already prefixed url",
			input:    "https://ghproxy.net/https://github.com/org/repo/releases/download/v1.0.0/foo.zip",
			expected: "https://ghproxy.net/https://github.com/org/repo/releases/download/v1.0.0/foo.zip",
		},
		{
			name:     "empty input",
			input:    "",
			expected: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mgr.Rewrite(tc.input)
			if got != tc.expected {
				t.Fatalf("expected %q, got %q", tc.expected, got)
			}
		})
	}

	// Test with mirror disabled
	mgr.SetConfig("https://ghproxy.net", false)
	if got := mgr.Rewrite("/releases/foo.zip"); got != "/releases/foo.zip" {
		t.Fatalf("expected untouched url when disabled, got %q", got)
	}

	// Test prefix trailing slash normalization
	mgr.SetConfig("https://ghproxy.net///", true)
	if mgr.GetPrefix() != "https://ghproxy.net" {
		t.Fatalf("expected trailing slashes trimmed, got %q", mgr.GetPrefix())
	}
}

func TestCatalogClient_FetchAndCache(t *testing.T) {
	var requestCount int32
	validCatalog := MarketCatalog{
		Version:   1,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Plugins: []MarketPlugin{
			{
				ID:             "metrics-analyzer",
				Name:           "Metrics Analyzer",
				Version:        "1.0.0",
				MinHostVersion: "1.0.0",
				Tags:           []string{"metrics", "analysis"},
				Releases: []MarketRelease{
					{
						Version:     "1.0.0",
						TargetOS:    runtime.GOOS,
						TargetArch:  runtime.GOARCH,
						DownloadURL: "/releases/analyzer.zip",
						SHA256:      "abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234",
					},
					{
						Version:     "1.0.0",
						TargetOS:    "otheros",
						TargetArch:  "otherarch",
						DownloadURL: "/releases/other.zip",
						SHA256:      "11111234abcd1234abcd1234abcd1234abcd1234abcd1234abcd1234abcd1111",
					},
				},
			},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requestCount, 1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(validCatalog)
	}))
	defer server.Close()

	tempDir := t.TempDir()
	diskCachePath := filepath.Join(tempDir, "disk_catalog.json")

	client := NewCatalogClient(CatalogConfig{
		IndexURL:      server.URL,
		CacheTTL:      5 * time.Minute,
		DiskCachePath: diskCachePath,
		HostVersion:   "1.0.0",
	}, nil, server.Client())

	ctx := context.Background()

	// First fetch: hits remote server
	cat1, err := client.FetchCatalog(ctx, false)
	if err != nil {
		t.Fatalf("FetchCatalog failed: %v", err)
	}
	if len(cat1.Plugins) != 1 || cat1.Plugins[0].ID != "metrics-analyzer" {
		t.Fatalf("unexpected catalog content: %+v", cat1)
	}
	if atomic.LoadInt32(&requestCount) != 1 {
		t.Fatalf("expected 1 HTTP request, got %d", atomic.LoadInt32(&requestCount))
	}

	// Second fetch: in-memory cache hit (no new request)
	cat2, err := client.FetchCatalog(ctx, false)
	if err != nil {
		t.Fatalf("cached FetchCatalog failed: %v", err)
	}
	if cat2.Plugins[0].ID != "metrics-analyzer" {
		t.Fatalf("unexpected cached catalog content")
	}
	if atomic.LoadInt32(&requestCount) != 1 {
		t.Fatalf("expected still 1 HTTP request due to cache, got %d", atomic.LoadInt32(&requestCount))
	}

	// Verify disk cache file was written
	time.Sleep(50 * time.Millisecond) // wait for write
	if _, err := os.Stat(diskCachePath); err != nil {
		t.Fatalf("disk cache was not created at %s", diskCachePath)
	}

	// Test ResolveRelease for current OS/Arch
	rel, p, err := client.ResolveRelease(ctx, "metrics-analyzer", "1.0.0", "", "")
	if err != nil {
		t.Fatalf("ResolveRelease failed: %v", err)
	}
	if rel.TargetOS != runtime.GOOS || rel.TargetArch != runtime.GOARCH {
		t.Fatalf("resolved wrong platform release: %+v", rel)
	}
	if p.ID != "metrics-analyzer" {
		t.Fatalf("wrong plugin returned")
	}

	// Test ListPlugins query
	matches, err := client.ListPlugins(ctx, "analyzer", "metrics")
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected 1 match for query, got %d (err: %v)", len(matches), err)
	}
}

func TestCatalogClient_DiskCacheFallback(t *testing.T) {
	tempDir := t.TempDir()
	diskCachePath := filepath.Join(tempDir, "fallback_catalog.json")

	cachedCat := MarketCatalog{
		Version:   1,
		UpdatedAt: "2026-11-12T00:00:00Z",
		Plugins: []MarketPlugin{
			{
				ID:      "offline-plugin",
				Name:    "Offline Plugin",
				Version: "1.0.0",
			},
		},
	}
	data, _ := json.Marshal(cachedCat)
	_ = os.WriteFile(diskCachePath, data, 0644)

	// Broken server URL
	client := NewCatalogClient(CatalogConfig{
		IndexURL:      "http://127.0.0.1:59999/non-existent-catalog.json",
		CacheTTL:      1 * time.Second,
		DiskCachePath: diskCachePath,
		HostVersion:   "1.0.0",
	}, nil, nil)

	cat, err := client.FetchCatalog(context.Background(), false)
	if err != nil {
		t.Fatalf("expected fallback to disk cache, got error: %v", err)
	}
	if len(cat.Plugins) != 1 || cat.Plugins[0].ID != "offline-plugin" {
		t.Fatalf("unexpected fallback content: %+v", cat)
	}
}

func TestCatalogClient_UnsupportedVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(MarketCatalog{
			Version: 99,
			Plugins: []MarketPlugin{},
		})
	}))
	defer server.Close()

	client := NewCatalogClient(CatalogConfig{
		IndexURL: server.URL,
	}, nil, server.Client())

	_, err := client.FetchCatalog(context.Background(), false)
	if err == nil {
		t.Fatalf("expected unsupported schema version error, got nil")
	}
	var verErr *ErrUnsupportedCatalogVersion
	if !errors.As(err, &verErr) {
		t.Fatalf("expected ErrUnsupportedCatalogVersion, got %T: %v", err, err)
	}
}

func TestReleaseFetcher_DownloadAndVerification(t *testing.T) {
	payload := []byte("hello-secure-release-archive-payload-bytes")
	h := sha256.Sum256(payload)
	expectedHash := hex.EncodeToString(h[:])

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	tempDir := t.TempDir()
	fetcher := NewReleaseFetcher(FetcherConfig{
		TempDir: tempDir,
	}, nil, server.Client())

	ctx := context.Background()

	// 1. Success case
	res, err := fetcher.FetchRelease(ctx, FetchRequest{
		PluginID:       "test-plugin",
		Version:        "1.0.0",
		DownloadURL:    server.URL,
		ExpectedSHA256: expectedHash,
	})
	if err != nil {
		t.Fatalf("FetchRelease failed: %v", err)
	}
	defer os.Remove(res.StagedPath)

	if !strings.EqualFold(res.SHA256, expectedHash) {
		t.Fatalf("hash mismatch: expected %s, got %s", expectedHash, res.SHA256)
	}
	if res.SizeBytes != int64(len(payload)) {
		t.Fatalf("size mismatch: expected %d, got %d", len(payload), res.SizeBytes)
	}

	// 2. Checksum mismatch case: verifies rejection and immediate deletion of temp file
	wrongHash := "0000000000000000000000000000000000000000000000000000000000000000"
	_, err = fetcher.FetchRelease(ctx, FetchRequest{
		PluginID:       "tampered-plugin",
		Version:        "1.0.0",
		DownloadURL:    server.URL,
		ExpectedSHA256: wrongHash,
	})
	if err == nil {
		t.Fatalf("expected checksum mismatch error, got nil")
	}
	var chkErr *ErrChecksumMismatch
	if !errors.As(err, &chkErr) {
		t.Fatalf("expected ErrChecksumMismatch, got: %v", err)
	}

	// Verify no orphaned temporary files remain in tempDir
	entries, _ := os.ReadDir(tempDir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "qy-plugin-tampered-plugin-") {
			t.Fatalf("temporary download file was not cleaned up on checksum mismatch: %s", entry.Name())
		}
	}
}

func TestReleaseFetcher_MirrorFallback(t *testing.T) {
	payload := []byte("mirror-fallback-payload")
	h := sha256.Sum256(payload)
	expectedHash := hex.EncodeToString(h[:])

	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer directServer.Close()

	// Mirror returns 502 Bad Gateway
	mirrorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Mirror Gateway Error", http.StatusBadGateway)
	}))
	defer mirrorServer.Close()

	mirrorMgr := NewMirrorManager(MirrorConfig{
		Prefix:  mirrorServer.URL,
		Enabled: true,
	}, nil)

	fetcher := NewReleaseFetcher(FetcherConfig{
		TempDir:       t.TempDir(),
		MirrorTimeout: 1 * time.Second,
		DirectTimeout: 5 * time.Second,
	}, mirrorMgr, directServer.Client())

	res, err := fetcher.FetchRelease(context.Background(), FetchRequest{
		PluginID:       "fallback-plugin",
		Version:        "1.0.0",
		DownloadURL:    directServer.URL,
		ExpectedSHA256: expectedHash,
	})
	if err != nil {
		t.Fatalf("expected fallback to direct server to succeed, got %v", err)
	}
	defer os.Remove(res.StagedPath)

	if res.DownloadedViaMirror {
		t.Fatalf("expected downloaded via direct URL, not mirror")
	}
}

func TestReleaseFetcher_TruncatedStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("only-20-bytes-here!"))
	}))
	defer server.Close()

	fetcher := NewReleaseFetcher(FetcherConfig{
		TempDir: t.TempDir(),
	}, nil, server.Client())

	_, err := fetcher.FetchRelease(context.Background(), FetchRequest{
		PluginID:       "truncated-plugin",
		Version:        "1.0.0",
		DownloadURL:    server.URL,
		ExpectedSHA256: "somehash",
	})
	if err == nil {
		t.Fatalf("expected error on truncated stream, got nil")
	}
	var truncErr *ErrTruncatedStream
	if !errors.As(err, &truncErr) {
		t.Fatalf("expected ErrTruncatedStream, got %v", err)
	}
}
