package market

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/store"
)

// SettingKeyPluginMirrorURL and SettingKeyPluginMirrorEnabled define database keys for mirror config.
const (
	SettingKeyPluginMirrorURL     = "plugin_mirror_url"
	SettingKeyPluginMirrorEnabled = "plugin_mirror_enabled"
	DefaultMirrorURL              = "https://ghproxy.net"
)

// MirrorConfig configures the GitHub proxy mirror accelerator.
type MirrorConfig struct {
	Prefix  string        // e.g. "https://ghproxy.net"
	Enabled bool          // whether mirror rewriting is globally active
	Timeout time.Duration // timeout for mirror requests before falling back to direct
}

// MirrorManager provides thread-safe URL rewriting for GitHub acceleration.
type MirrorManager struct {
	mu           sync.RWMutex
	cfg          MirrorConfig
	settingsRepo *store.SettingsRepository
	httpClient   *http.Client
}

// NewMirrorManager initializes a new MirrorManager.
func NewMirrorManager(cfg MirrorConfig, settingsRepo *store.SettingsRepository) *MirrorManager {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	cfg.Prefix = strings.TrimRight(strings.TrimSpace(cfg.Prefix), "/")
	if cfg.Prefix == "" {
		cfg.Prefix = DefaultMirrorURL
	}

	mgr := &MirrorManager{
		cfg:          cfg,
		settingsRepo: settingsRepo,
		httpClient:   &http.Client{Timeout: cfg.Timeout},
	}

	// Try reading persisted settings if repository is present
	if settingsRepo != nil {
		mgr.loadFromSettings()
	}

	return mgr
}

func (m *MirrorManager) loadFromSettings() {
	if m.settingsRepo == nil {
		return
	}
	if val, err := m.settingsRepo.Get(SettingKeyPluginMirrorURL); err == nil && len(val) > 0 {
		m.cfg.Prefix = strings.TrimRight(strings.TrimSpace(string(val)), "/")
	}
	if val, err := m.settingsRepo.Get(SettingKeyPluginMirrorEnabled); err == nil && len(val) > 0 {
		m.cfg.Enabled = string(val) == "true" || string(val) == "1"
	}
}

// GetPrefix returns the configured mirror prefix.
func (m *MirrorManager) GetPrefix() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Prefix
}

// IsEnabled returns whether mirror rewriting is enabled and non-empty.
func (m *MirrorManager) IsEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Enabled && m.cfg.Prefix != ""
}

// Timeout returns the request timeout for mirror downloads.
func (m *MirrorManager) Timeout() time.Duration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Timeout
}

// SetConfig updates the mirror prefix and active state in memory and database.
func (m *MirrorManager) SetConfig(prefix string, enabled bool) error {
	m.mu.Lock()
	m.cfg.Prefix = strings.TrimRight(strings.TrimSpace(prefix), "/")
	m.cfg.Enabled = enabled
	m.mu.Unlock()

	if m.settingsRepo != nil {
		_ = m.settingsRepo.Set(SettingKeyPluginMirrorURL, []byte(m.cfg.Prefix))
		enabledStr := "false"
		if enabled {
			enabledStr = "true"
		}
		_ = m.settingsRepo.Set(SettingKeyPluginMirrorEnabled, []byte(enabledStr))
	}
	return nil
}

// Rewrite transforms rawURL into a mirror-accelerated URL if mirror is active.
// Handles trailing/leading slash variations and preserves relative paths used in testing.
func (m *MirrorManager) Rewrite(rawURL string) string {
	m.mu.RLock()
	prefix := m.cfg.Prefix
	enabled := m.cfg.Enabled
	m.mu.RUnlock()

	rawURL = strings.TrimSpace(rawURL)
	if !enabled || prefix == "" || rawURL == "" {
		return rawURL
	}

	cleanPrefix := strings.TrimRight(prefix, "/")

	// If rawURL is already prefixed with mirror, return as-is
	if strings.HasPrefix(rawURL, cleanPrefix+"/") || rawURL == cleanPrefix {
		return rawURL
	}

	// Case 1: Relative path (e.g. /releases/foo.zip)
	if strings.HasPrefix(rawURL, "/") {
		return cleanPrefix + rawURL
	}

	// Case 2: Full URL (e.g. https://github.com/owner/repo/...)
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return cleanPrefix + "/" + rawURL
	}

	// Case 3: Other relative path
	return cleanPrefix + "/" + rawURL
}

// RewriteURL is an alias for Rewrite to satisfy generic mirror interfaces.
func (m *MirrorManager) RewriteURL(originalURL string) string {
	return m.Rewrite(originalURL)
}

// GetMirrorURL returns the current mirror URL.
func (m *MirrorManager) GetMirrorURL() string {
	return m.GetPrefix()
}

// TestConnectivity checks if the mirror endpoint is reachable and reports latency.
func (m *MirrorManager) TestConnectivity(ctx context.Context, testURL string) (time.Duration, error) {
	if testURL == "" {
		testURL = "https://raw.githubusercontent.com/wenfer/qy-plugins/main/index.json"
	}
	target := m.Rewrite(testURL)

	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return 0, err
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("mirror connection failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("mirror returned HTTP %d", resp.StatusCode)
	}
	return time.Since(start), nil
}
