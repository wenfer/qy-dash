package market

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FetcherConfig configures the release archive fetcher.
type FetcherConfig struct {
	TempDir         string        // Staging directory for downloads
	MirrorTimeout   time.Duration // Timeout for mirror attempt (default 15s)
	DirectTimeout   time.Duration // Timeout for direct download (default 60s)
	MaxDownloadSize int64         // Maximum allowed zip package size (default 250MB)
}

// ReleaseFetcher downloads release archives with streaming SHA-256 integrity verification.
type ReleaseFetcher struct {
	cfg        FetcherConfig
	mirrorMgr  *MirrorManager
	httpClient *http.Client
}

// NewReleaseFetcher creates a new ReleaseFetcher.
func NewReleaseFetcher(cfg FetcherConfig, mirrorMgr *MirrorManager, client *http.Client) *ReleaseFetcher {
	if cfg.TempDir == "" {
		cfg.TempDir = filepath.Join(os.TempDir(), "qy-plugin-downloads")
	}
	if cfg.MirrorTimeout <= 0 {
		cfg.MirrorTimeout = 15 * time.Second
	}
	if cfg.DirectTimeout <= 0 {
		cfg.DirectTimeout = 60 * time.Second
	}
	if cfg.MaxDownloadSize <= 0 {
		cfg.MaxDownloadSize = 250 * 1024 * 1024 // 250 MB
	}
	if client == nil {
		client = http.DefaultClient
	}

	_ = os.MkdirAll(cfg.TempDir, 0700)

	return &ReleaseFetcher{
		cfg:        cfg,
		mirrorMgr:  mirrorMgr,
		httpClient: client,
	}
}

// FetchRelease downloads a release package, streaming through SHA-256 verification concurrently.
// Uses mirror acceleration with automatic direct fallback.
func (f *ReleaseFetcher) FetchRelease(ctx context.Context, req FetchRequest) (*FetchResult, error) {
	if strings.TrimSpace(req.ExpectedSHA256) == "" {
		return nil, fmt.Errorf("market: expected SHA-256 checksum cannot be empty")
	}
	if strings.TrimSpace(req.DownloadURL) == "" {
		return nil, fmt.Errorf("market: download URL cannot be empty")
	}

	// Step 1: Try Mirror Acceleration if configured
	if f.mirrorMgr != nil && f.mirrorMgr.IsEnabled() {
		mirrorURL := f.mirrorMgr.Rewrite(req.DownloadURL)
		mirrorCtx, cancel := context.WithTimeout(ctx, f.cfg.MirrorTimeout)
		res, err := f.downloadAndVerify(mirrorCtx, mirrorURL, req, true)
		cancel()

		if err == nil {
			return res, nil
		}

		// If error is checksum mismatch, reject immediately without falling back
		var chkErr *ErrChecksumMismatch
		if errors.As(err, &chkErr) {
			log.Printf("[ReleaseFetcher] Checksum mismatch via mirror: %v. Rejecting immediately.", chkErr)
			return nil, chkErr
		}

		log.Printf("[ReleaseFetcher] Mirror download failed (%v), falling back to direct URL %s", err, req.DownloadURL)
	}

	// Step 2: Fallback to Direct Download
	directCtx, cancel := context.WithTimeout(ctx, f.cfg.DirectTimeout)
	defer cancel()

	return f.downloadAndVerify(directCtx, req.DownloadURL, req, false)
}

func (f *ReleaseFetcher) downloadAndVerify(ctx context.Context, targetURL string, req FetchRequest, isMirror bool) (*FetchResult, error) {
	if err := os.MkdirAll(f.cfg.TempDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create staging directory %s: %w", f.cfg.TempDir, err)
	}

	tempFile, err := os.CreateTemp(f.cfg.TempDir, fmt.Sprintf("qy-plugin-%s-*.zip.tmp", req.PluginID))
	if err != nil {
		return nil, fmt.Errorf("failed to create staging file: %w", err)
	}
	stagedPath := tempFile.Name()

	success := false
	defer func() {
		_ = tempFile.Close()
		if !success {
			_ = os.Remove(stagedPath)
		}
	}()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := f.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, &ErrDownloadFailed{
			StatusCode: resp.StatusCode,
			URL:        targetURL,
			Reason:     fmt.Sprintf("HTTP status %s", resp.Status),
		}
	}

	// Setup streaming SHA-256 calculation concurrently with disk staging
	hasher := sha256.New()
	writer := io.MultiWriter(tempFile, hasher)

	// Stream copy with max size guard
	limitReader := io.LimitReader(resp.Body, f.cfg.MaxDownloadSize+1)
	written, err := io.Copy(writer, limitReader)
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, &ErrTruncatedStream{
				ExpectedBytes: resp.ContentLength,
				ActualBytes:   written,
			}
		}
		return nil, fmt.Errorf("stream copy error during download: %w", err)
	}
	if written > f.cfg.MaxDownloadSize {
		return nil, fmt.Errorf("market: package size exceeds maximum limit of %d bytes", f.cfg.MaxDownloadSize)
	}

	// Check for truncated stream if Content-Length was advertised
	if resp.ContentLength > 0 && written != resp.ContentLength {
		return nil, &ErrTruncatedStream{
			ExpectedBytes: resp.ContentLength,
			ActualBytes:   written,
		}
	}

	// Compute final digest
	actualHash := hex.EncodeToString(hasher.Sum(nil))

	// Verify checksum (case-insensitive)
	if !strings.EqualFold(actualHash, strings.TrimSpace(req.ExpectedSHA256)) {
		return nil, &ErrChecksumMismatch{
			PluginID: req.PluginID,
			Expected: strings.ToLower(req.ExpectedSHA256),
			Actual:   strings.ToLower(actualHash),
		}
	}

	// Ensure file is flushed to disk
	_ = tempFile.Sync()
	_ = tempFile.Close()

	success = true
	return &FetchResult{
		StagedPath:          stagedPath,
		SHA256:              actualHash,
		SizeBytes:           written,
		DownloadedViaMirror: isMirror,
		EffectiveURL:        targetURL,
		DownloadedAt:        time.Now().UTC(),
	}, nil
}
