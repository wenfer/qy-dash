package market

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/store"
)

// RepositoryManager manages default and third-party plugin repository sources.
type RepositoryManager struct {
	mu           sync.RWMutex
	settingsRepo *store.SettingsRepository
	repos        []PluginRepository
}

// NewRepositoryManager initializes a new RepositoryManager with SQLite persistence.
func NewRepositoryManager(settingsRepo *store.SettingsRepository) *RepositoryManager {
	mgr := &RepositoryManager{
		settingsRepo: settingsRepo,
		repos:        []PluginRepository{DefaultRepository()},
	}

	if settingsRepo != nil {
		mgr.loadFromSettings()
	}

	return mgr
}

func (m *RepositoryManager) loadFromSettings() {
	if m.settingsRepo == nil {
		return
	}

	val, err := m.settingsRepo.Get(SettingKeyPluginRepositories)
	if err != nil || len(val) == 0 {
		return
	}

	var stored []PluginRepository
	if err := json.Unmarshal(val, &stored); err != nil {
		return
	}

	// Ensure official default repository always exists in list
	hasDefault := false
	for i := range stored {
		if stored[i].ID == "official" || stored[i].IsDefault {
			stored[i].ID = "official"
			stored[i].IsDefault = true
			if stored[i].URL == "" {
				stored[i].URL = DefaultCatalogURL
			}
			hasDefault = true
			break
		}
	}

	if !hasDefault {
		stored = append([]PluginRepository{DefaultRepository()}, stored...)
	}

	m.repos = stored
}

func (m *RepositoryManager) saveToSettingsLocked() error {
	if m.settingsRepo == nil {
		return nil
	}
	data, err := json.Marshal(m.repos)
	if err != nil {
		return err
	}
	return m.settingsRepo.Set(SettingKeyPluginRepositories, data)
}

// List returns a copy of all configured repositories.
func (m *RepositoryManager) List() []PluginRepository {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]PluginRepository, len(m.repos))
	copy(result, m.repos)
	return result
}

// Get finds a repository by ID.
func (m *RepositoryManager) Get(id string) (*PluginRepository, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, r := range m.repos {
		if r.ID == id {
			res := r
			return &res, true
		}
	}
	return nil, false
}

// Add appends a new third-party repository.
func (m *RepositoryManager) Add(repo PluginRepository) (*PluginRepository, error) {
	name := strings.TrimSpace(repo.Name)
	if name == "" {
		return nil, errors.New("插件源名称不能为空")
	}

	rawURL := strings.TrimSpace(repo.URL)
	if rawURL == "" {
		return nil, errors.New("插件源地址不能为空")
	}

	normURL, err := NormalizeRepositoryURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("无效的插件源地址: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Check duplicates
	for _, existing := range m.repos {
		if existing.URL == normURL {
			return nil, fmt.Errorf("已存在相同地址的插件源: %s", existing.Name)
		}
	}

	id := strings.TrimSpace(repo.ID)
	if id == "" || id == "official" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		id = fmt.Sprintf("repo_%s", hex.EncodeToString(b))
	}

	// Verify ID uniqueness
	for _, existing := range m.repos {
		if existing.ID == id {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			id = fmt.Sprintf("repo_%s", hex.EncodeToString(b))
			break
		}
	}

	newRepo := PluginRepository{
		ID:        id,
		Name:      name,
		URL:       normURL,
		Enabled:   repo.Enabled,
		IsDefault: false,
		UpdatedAt: time.Now().Format(time.RFC3339),
	}

	m.repos = append(m.repos, newRepo)
	if err := m.saveToSettingsLocked(); err != nil {
		return nil, err
	}

	return &newRepo, nil
}

// Update modifies an existing repository.
func (m *RepositoryManager) Update(repo PluginRepository) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, existing := range m.repos {
		if existing.ID == repo.ID {
			if existing.IsDefault {
				// Official repository can update Enabled, Name, and custom URL mirror
				if repo.Name != "" {
					m.repos[i].Name = strings.TrimSpace(repo.Name)
				}
				if repo.URL != "" {
					normURL, err := NormalizeRepositoryURL(repo.URL)
					if err != nil {
						return err
					}
					m.repos[i].URL = normURL
				}
				m.repos[i].Enabled = repo.Enabled
				return m.saveToSettingsLocked()
			}

			name := strings.TrimSpace(repo.Name)
			if name != "" {
				m.repos[i].Name = name
			}

			if repo.URL != "" {
				normURL, err := NormalizeRepositoryURL(repo.URL)
				if err != nil {
					return err
				}
				m.repos[i].URL = normURL
			}

			m.repos[i].Enabled = repo.Enabled
			m.repos[i].UpdatedAt = time.Now().Format(time.RFC3339)
			return m.saveToSettingsLocked()
		}
	}

	return fmt.Errorf("插件源不存在: %s", repo.ID)
}

// Delete removes a third-party repository. The official default cannot be deleted.
func (m *RepositoryManager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, r := range m.repos {
		if r.ID == id {
			if r.IsDefault || r.ID == "official" {
				return errors.New("默认官方插件源不可删除")
			}
			m.repos = append(m.repos[:i], m.repos[i+1:]...)
			return m.saveToSettingsLocked()
		}
	}

	return fmt.Errorf("插件源不存在: %s", id)
}

// Toggle updates the enabled state of a repository.
func (m *RepositoryManager) Toggle(id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, r := range m.repos {
		if r.ID == id {
			m.repos[i].Enabled = enabled
			return m.saveToSettingsLocked()
		}
	}

	return fmt.Errorf("插件源不存在: %s", id)
}

// UpdateStatus records the last sync result and plugin count for a repository.
func (m *RepositoryManager) UpdateStatus(id string, count int, lastErr string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, r := range m.repos {
		if r.ID == id {
			m.repos[i].PluginCount = count
			m.repos[i].LastError = lastErr
			m.repos[i].UpdatedAt = time.Now().Format(time.RFC3339)
			_ = m.saveToSettingsLocked()
			return
		}
	}
}

// NormalizeRepositoryURL cleans and normalizes user-provided repository URLs.
// Supports GitHub repository links, blob links, raw links, and custom HTTP endpoints.
func NormalizeRepositoryURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty repository url")
	}

	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}

	host := strings.ToLower(u.Host)
	path := strings.Trim(u.Path, "/")

	// Handle github.com URLs
	if host == "github.com" {
		parts := strings.Split(path, "/")
		if len(parts) >= 2 {
			owner := parts[0]
			repo := strings.TrimSuffix(parts[1], ".git")

			// Case 1: https://github.com/owner/repo/blob/branch/path/index.json
			if len(parts) >= 5 && (parts[2] == "blob" || parts[2] == "raw") {
				branch := parts[3]
				subPath := strings.Join(parts[4:], "/")
				return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", owner, repo, branch, subPath), nil
			}

			// Case 2: https://github.com/owner/repo
			return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/main/index.json", owner, repo), nil
		}
	}

	// Normal raw.githubusercontent.com or custom domain
	if !strings.HasSuffix(u.Path, ".json") {
		if strings.HasSuffix(raw, "/") {
			raw = raw + "index.json"
		} else {
			raw = raw + "/index.json"
		}
	}

	return raw, nil
}

// TestRepository validates that targetURL serves a well-formed index.json.
func (m *RepositoryManager) TestRepository(ctx context.Context, rawURL string, client *http.Client, mirrorMgr *MirrorManager) (*MarketCatalog, string, error) {
	normURL, err := NormalizeRepositoryURL(rawURL)
	if err != nil {
		return nil, "", err
	}

	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	effectiveURL := normURL
	if mirrorMgr != nil && mirrorMgr.IsEnabled() {
		effectiveURL = mirrorMgr.Rewrite(normURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, effectiveURL, nil)
	if err != nil {
		return nil, normURL, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	req.Header.Set("Pragma", "no-cache")

	resp, err := client.Do(req)
	// Fallback to direct URL if mirror failed or returned non-200
	if err != nil || (effectiveURL != normURL && resp.StatusCode != http.StatusOK) {
		if resp != nil {
			_ = resp.Body.Close()
		}
		if effectiveURL != normURL {
			reqDirect, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, normURL, nil)
			if reqErr == nil {
				reqDirect.Header.Set("Accept", "application/json")
				if respDirect, errDirect := client.Do(reqDirect); errDirect == nil {
					defer respDirect.Body.Close()
					if respDirect.StatusCode == http.StatusOK {
						var cat MarketCatalog
						if err := json.NewDecoder(respDirect.Body).Decode(&cat); err == nil {
							if cat.Version > SupportedCatalogVersion {
								return nil, normURL, fmt.Errorf("不支持的索引版本 %d (最高支持 %d)", cat.Version, SupportedCatalogVersion)
							}
							return &cat, normURL, nil
						}
					}
				}
			}
		}
		if err != nil {
			return nil, normURL, fmt.Errorf("请求仓库地址失败: %w", err)
		}
		return nil, normURL, fmt.Errorf("仓库返回 HTTP %d (%s)", resp.StatusCode, resp.Status)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, normURL, fmt.Errorf("仓库返回 HTTP %d (%s)", resp.StatusCode, resp.Status)
	}

	var cat MarketCatalog
	if err := json.NewDecoder(resp.Body).Decode(&cat); err != nil {
		return nil, normURL, fmt.Errorf("解析 index.json 失败: %w", err)
	}

	if cat.Version > SupportedCatalogVersion {
		return nil, normURL, fmt.Errorf("不支持的索引版本 %d (最高支持 %d)", cat.Version, SupportedCatalogVersion)
	}

	return &cat, normURL, nil
}
