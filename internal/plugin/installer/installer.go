package installer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// Config configures the central PluginInstaller.
type Config struct {
	PluginsDir    string
	PluginRepo    *store.PluginRepository
	MarketService MarketService
	MirrorService MirrorService
	HTTPClient    *http.Client
}

// PluginInstaller orchestrates all plugin installation vectors with security and rollback guarantees.
type PluginInstaller struct {
	mu  sync.Mutex
	cfg Config
}

// NewPluginInstaller creates a new PluginInstaller.
func NewPluginInstaller(cfg Config) (*PluginInstaller, error) {
	if cfg.PluginsDir == "" {
		cfg.PluginsDir = "./plugins"
	}
	if err := os.MkdirAll(cfg.PluginsDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create plugins directory %s: %w", cfg.PluginsDir, err)
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 60 * time.Second}
	}
	return &PluginInstaller{cfg: cfg}, nil
}

// PluginsDir returns the root directory configured for plugin storage.
func (i *PluginInstaller) PluginsDir() string {
	if i == nil || i.cfg.PluginsDir == "" {
		return "./plugins"
	}
	return i.cfg.PluginsDir
}

// Vector 1: 1-Click Marketplace Installation
func (i *PluginInstaller) InstallFromMarketplace(ctx context.Context, pluginID, version string) (*model.Plugin, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.cfg.MarketService == nil {
		return nil, fmt.Errorf("marketplace service not configured")
	}

	// 1. Query market catalog for plugin release and SHA-256
	release, err := i.cfg.MarketService.GetRelease(ctx, pluginID, version)
	if err != nil {
		return nil, fmt.Errorf("marketplace lookup failed for %s: %w", pluginID, err)
	}

	// 2. Download release archive with streaming SHA-256 computation
	tempZip, _, err := i.cfg.MarketService.DownloadRelease(ctx, release.DownloadURL, release.SHA256)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tempZip)

	// 3. Extract and install from verified zip file
	return i.installFromVerifiedZip(ctx, tempZip, model.PluginInstallTypeMarketplace, release.DownloadURL)
}

// Vector 2: GitHub Repository URL Installation
func (i *PluginInstaller) InstallFromGitHub(ctx context.Context, repoURL, version string) (*model.Plugin, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	// 1. Resolve release asset URL and SHA-256 from GitHub API or direct release link
	downloadURL, expectedSHA256, err := ResolveGitHubReleaseAsset(ctx, i.cfg.HTTPClient, i.cfg.MirrorService, repoURL, version)
	if err != nil {
		return nil, err
	}

	// 2. Download with mirror acceleration and streaming SHA-256 verification
	tempZip, err := i.downloadToTemp(ctx, downloadURL, expectedSHA256)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tempZip)

	// 3. Extract and install
	return i.installFromVerifiedZip(ctx, tempZip, model.PluginInstallTypeGit, repoURL)
}

// Vector 3: Local Offline Zip Installation
func (i *PluginInstaller) InstallFromZip(ctx context.Context, r io.Reader, size int64, expectedSHA256 string) (*model.Plugin, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	// Save incoming stream to temporary file while calculating SHA-256
	tempFile, err := os.CreateTemp("", "plugin-upload-*.zip")
	if err != nil {
		return nil, err
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	hasher := sha256.New()
	mw := io.MultiWriter(tempFile, hasher)

	if _, err := io.Copy(mw, r); err != nil {
		_ = tempFile.Close()
		return nil, fmt.Errorf("failed to save uploaded zip: %w", err)
	}
	_ = tempFile.Close()

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && !strings.EqualFold(actualSHA, expectedSHA256) {
		return nil, fmt.Errorf("%w: expected %s, got %s", ErrChecksumMismatch, expectedSHA256, actualSHA)
	}

	return i.installFromVerifiedZip(ctx, tempPath, model.PluginInstallTypeZip, "upload")
}

// Vector 4: Local Development Directory Symlink Mode
func (i *PluginInstaller) InstallFromDevSymlink(ctx context.Context, devSourceDir string) (*model.Plugin, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	rollback := NewRollbackStack()
	defer rollback.Rollback()

	// 1. Establish and verify symlink
	manifest, manifestData, symlinkTarget, err := InstallDevSymlink(devSourceDir, i.cfg.PluginsDir)
	if err != nil {
		return nil, err
	}
	rollback.Add(func() error { return RemoveDevSymlink(symlinkTarget) })

	// 2. Check if plugin already exists in database
	if i.cfg.PluginRepo != nil {
		if existing, _ := i.cfg.PluginRepo.GetByID(manifest.ID); existing != nil {
			return nil, fmt.Errorf("%w: plugin %s is already registered", ErrPluginAlreadyExists, manifest.ID)
		}
	}

	// 3. Persist plugin record in SQLite
	p := &model.Plugin{
		ID:            manifest.ID,
		Name:          manifest.Name,
		Version:       manifest.Version,
		Description:   manifest.Description,
		Author:        manifest.Author,
		Homepage:      manifest.Homepage,
		Repository:    manifest.Repository,
		Status:        model.PluginStatusInstalled,
		ManifestJSON:  string(manifestData),
		BinaryPath:    filepath.Join(symlinkTarget, manifest.GetMain()),
		UIBundlePath:  filepath.Join(symlinkTarget, manifest.GetUIEntry()),
		InstallType:   model.PluginInstallTypeSymlink,
		InstallSource: devSourceDir,
	}

	if i.cfg.PluginRepo != nil {
		if err := i.cfg.PluginRepo.Create(p); err != nil {
			return nil, fmt.Errorf("failed to register symlink plugin in database: %w", err)
		}
		rollback.Add(func() error { return i.cfg.PluginRepo.Delete(manifest.ID) })
	}

	rollback.Commit()
	return p, nil
}

// installFromVerifiedZip extracts a verified zip archive into a staging directory,
// validates the manifest, commits atomically, and registers the database record.
func (i *PluginInstaller) installFromVerifiedZip(ctx context.Context, zipPath string, installType model.PluginInstallType, source string) (*model.Plugin, error) {
	rollback := NewRollbackStack()
	defer rollback.Rollback()

	// 1. Create temporary staging directory
	stagingDir, err := os.MkdirTemp(i.cfg.PluginsDir, ".staging-pkg-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create staging directory: %w", err)
	}
	rollback.Add(func() error { return os.RemoveAll(stagingDir) })

	// 2. Safe unpack with Zip Slip guards, permission enforcement, and manifest check
	manifest, manifestData, err := UnpackZipFile(zipPath, stagingDir, DefaultUnpackOptions())
	if err != nil {
		return nil, err
	}

	// 3. Check for plugin ID conflict in database
	if i.cfg.PluginRepo != nil {
		if existing, _ := i.cfg.PluginRepo.GetByID(manifest.ID); existing != nil {
			return nil, fmt.Errorf("%w: plugin %s already exists", ErrPluginAlreadyExists, manifest.ID)
		}
	}

	finalDir := filepath.Join(i.cfg.PluginsDir, manifest.ID)

	// 4. Check for destination directory conflict
	if _, err := os.Stat(finalDir); err == nil {
		return nil, fmt.Errorf("%w: plugin directory %s already exists on disk", ErrPluginAlreadyExists, finalDir)
	}

	// 5. Atomic directory move from staging to final location
	if err := os.Rename(stagingDir, finalDir); err != nil {
		return nil, fmt.Errorf("failed to commit plugin directory: %w", err)
	}
	rollback.Add(func() error { return os.RemoveAll(finalDir) })

	// 6. Register in SQLite database
	p := &model.Plugin{
		ID:            manifest.ID,
		Name:          manifest.Name,
		Version:       manifest.Version,
		Description:   manifest.Description,
		Author:        manifest.Author,
		Homepage:      manifest.Homepage,
		Repository:    manifest.Repository,
		Status:        model.PluginStatusInstalled,
		ManifestJSON:  string(manifestData),
		BinaryPath:    filepath.Join(finalDir, manifest.GetMain()),
		UIBundlePath:  filepath.Join(finalDir, manifest.GetUIEntry()),
		InstallType:   installType,
		InstallSource: source,
	}

	if i.cfg.PluginRepo != nil {
		if err := i.cfg.PluginRepo.Create(p); err != nil {
			return nil, fmt.Errorf("failed to persist plugin metadata: %w", err)
		}
		rollback.Add(func() error { return i.cfg.PluginRepo.Delete(manifest.ID) })
	}

	rollback.Commit()
	return p, nil
}

// Uninstall cleanly stops and uninstalls a plugin.
func (i *PluginInstaller) Uninstall(ctx context.Context, pluginID string) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	var p *model.Plugin
	var err error
	if i.cfg.PluginRepo != nil {
		p, err = i.cfg.PluginRepo.GetByID(pluginID)
		if err != nil || p == nil {
			return fmt.Errorf("plugin %s not found", pluginID)
		}
	}

	// 1. Remove filesystem files / symlink
	targetPath := filepath.Join(i.cfg.PluginsDir, pluginID)
	if fi, err := os.Lstat(targetPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			// Dev symlink: remove only the symlink file, never the developer's source dir!
			_ = os.Remove(targetPath)
		} else {
			_ = os.RemoveAll(targetPath)
		}
	}

	// 2. Clear isolated storage
	if i.cfg.PluginRepo != nil {
		_ = i.cfg.PluginRepo.StorageClear(pluginID)
		return i.cfg.PluginRepo.Delete(pluginID)
	}

	return nil
}

// downloadToTemp downloads a URL to a temporary file while streaming through sha256.
func (i *PluginInstaller) downloadToTemp(ctx context.Context, rawURL, expectedSHA256 string) (string, error) {
	effectiveURL := rawURL
	if i.cfg.MirrorService != nil {
		effectiveURL = i.cfg.MirrorService.RewriteURL(rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, effectiveURL, nil)
	if err != nil {
		return "", err
	}

	resp, err := i.cfg.HTTPClient.Do(req)
	if (err != nil || resp.StatusCode != http.StatusOK) && i.cfg.MirrorService != nil && effectiveURL != rawURL {
		// Fallback to direct URL if mirror request failed
		if resp != nil {
			_ = resp.Body.Close()
		}
		reqDirect, errD := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if errD == nil {
			resp, err = i.cfg.HTTPClient.Do(reqDirect)
		}
	}
	if err != nil {
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download HTTP error %d: %s", resp.StatusCode, resp.Status)
	}

	tempFile, err := os.CreateTemp("", "plugin-dl-*.zip")
	if err != nil {
		return "", err
	}
	tempPath := tempFile.Name()

	hasher := sha256.New()
	mw := io.MultiWriter(tempFile, hasher)

	if _, err := io.Copy(mw, resp.Body); err != nil {
		_ = tempFile.Close()
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("error writing download: %w", err)
	}
	_ = tempFile.Close()

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && !strings.EqualFold(actualSHA, expectedSHA256) {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("%w: expected %s, got %s", ErrChecksumMismatch, expectedSHA256, actualSHA)
	}

	return tempPath, nil
}
