package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CatalogConfig configures the marketplace catalog client.
type CatalogConfig struct {
	IndexURL      string              // Remote URL for index.json
	CacheTTL      time.Duration       // Duration to keep in-memory cache valid (default 10m)
	DiskCachePath string              // Path to persist cached index for offline resilience
	HostVersion   string              // Host version to enforce min_host_version (e.g. "1.0.0")
	HTTPTimeout   time.Duration       // Timeout for HTTP requests (default 15s)
	RepoManager   *RepositoryManager // Optional repository manager for multi-repo aggregation
}

// CatalogClient queries, caches, and filters the marketplace index.
type CatalogClient struct {
	cfg        CatalogConfig
	mirrorMgr  *MirrorManager
	repoMgr    *RepositoryManager
	httpClient *http.Client

	mu            sync.RWMutex
	cachedCatalog *MarketCatalog
	cachedAt      time.Time
}

// NewCatalogClient creates a new CatalogClient.
func NewCatalogClient(cfg CatalogConfig, mirrorMgr *MirrorManager, client *http.Client) *CatalogClient {
	if cfg.IndexURL == "" {
		cfg.IndexURL = DefaultCatalogURL
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 10 * time.Minute
	}
	if cfg.HostVersion == "" {
		cfg.HostVersion = "1.0.0"
	}
	if cfg.HTTPTimeout <= 0 {
		cfg.HTTPTimeout = 15 * time.Second
	}
	if client == nil {
		client = &http.Client{Timeout: cfg.HTTPTimeout}
	}

	return &CatalogClient{
		cfg:        cfg,
		mirrorMgr:  mirrorMgr,
		repoMgr:    cfg.RepoManager,
		httpClient: client,
	}
}

// RepoManager returns the configured RepositoryManager if present.
func (c *CatalogClient) RepoManager() *RepositoryManager {
	return c.repoMgr
}

// FetchCatalog retrieves the marketplace catalog, honoring in-memory TTL and disk cache fallback.
func (c *CatalogClient) FetchCatalog(ctx context.Context, forceRefresh bool) (*MarketCatalog, error) {
	c.mu.RLock()
	if !forceRefresh && c.cachedCatalog != nil && time.Since(c.cachedAt) < c.cfg.CacheTTL {
		cat := *c.cachedCatalog
		c.mu.RUnlock()
		return &cat, nil
	}
	c.mu.RUnlock()

	// Multi-repository aggregation path
	if c.repoMgr != nil {
		repos := c.repoMgr.List()
		var aggregatedPlugins []MarketPlugin
		var lastErr error
		successCount := 0

		for _, repo := range repos {
			if !repo.Enabled {
				continue
			}
			cat, err := c.fetchRemoteURL(ctx, repo.URL, forceRefresh)
			if err != nil {
				log.Printf("[CatalogClient] Fetch from repository %s (%s) failed: %v", repo.Name, repo.URL, err)
				c.repoMgr.UpdateStatus(repo.ID, 0, err.Error())
				lastErr = err
				continue
			}

			if cat.Version > SupportedCatalogVersion {
				errStr := fmt.Sprintf("unsupported schema version %d", cat.Version)
				c.repoMgr.UpdateStatus(repo.ID, 0, errStr)
				continue
			}

			c.repoMgr.UpdateStatus(repo.ID, len(cat.Plugins), "")
			for _, p := range cat.Plugins {
				if p.Releases == nil {
					p.Releases = make([]MarketRelease, 0)
				}
				p.RepoID = repo.ID
				p.RepoName = repo.Name
				p.RepoURL = repo.URL
				aggregatedPlugins = append(aggregatedPlugins, p)
			}
			successCount++
		}

		if successCount == 0 {
			log.Printf("[CatalogClient] All enabled repositories failed, attempting disk cache fallback")
			diskCat, diskErr := c.readDiskCache()
			if diskErr == nil && diskCat != nil {
				c.mu.Lock()
				c.cachedCatalog = diskCat
				c.cachedAt = time.Now()
				c.mu.Unlock()
				return diskCat, nil
			}
			c.mu.RLock()
			if c.cachedCatalog != nil {
				cached := *c.cachedCatalog
				c.mu.RUnlock()
				return &cached, nil
			}
			c.mu.RUnlock()
			if lastErr != nil {
				return nil, fmt.Errorf("failed to fetch from plugin repositories: %w", lastErr)
			}
			return nil, errors.New("no enabled plugin repositories configured")
		}

		cat := &MarketCatalog{
			Version:   SupportedCatalogVersion,
			UpdatedAt: time.Now().Format(time.RFC3339),
			Plugins:   aggregatedPlugins,
		}

		c.mu.Lock()
		c.cachedCatalog = cat
		c.cachedAt = time.Now()
		c.mu.Unlock()

		c.writeDiskCache(cat)
		return cat, nil
	}

	// Single remote index fallback (when repoMgr is nil)
	cat, err := c.fetchRemote(ctx, forceRefresh)
	if err != nil {
		log.Printf("[CatalogClient] Remote catalog fetch failed: %v, attempting disk cache fallback", err)
		diskCat, diskErr := c.readDiskCache()
		if diskErr == nil && diskCat != nil {
			log.Printf("[CatalogClient] Using fallback disk cache from %s", c.cfg.DiskCachePath)
			c.mu.Lock()
			c.cachedCatalog = diskCat
			c.cachedAt = time.Now()
			c.mu.Unlock()
			return diskCat, nil
		}
		// If in-memory cache exists even if expired, use as last resort
		c.mu.RLock()
		if c.cachedCatalog != nil {
			cached := *c.cachedCatalog
			c.mu.RUnlock()
			return &cached, nil
		}
		c.mu.RUnlock()
		return nil, fmt.Errorf("failed to fetch marketplace catalog and no cache available: %w", err)
	}

	// 2. Validate schema version
	if cat.Version > SupportedCatalogVersion {
		return nil, &ErrUnsupportedCatalogVersion{
			Version:   cat.Version,
			Supported: SupportedCatalogVersion,
		}
	}

	// 3. Normalize releases slice
	for i := range cat.Plugins {
		if cat.Plugins[i].Releases == nil {
			cat.Plugins[i].Releases = make([]MarketRelease, 0)
		}
	}

	// 4. Update memory cache
	c.mu.Lock()
	c.cachedCatalog = cat
	c.cachedAt = time.Now()
	c.mu.Unlock()

	// 5. Persist to disk cache
	c.writeDiskCache(cat)

	return cat, nil
}

func (c *CatalogClient) fetchRemote(ctx context.Context, forceRefresh bool) (*MarketCatalog, error) {
	return c.fetchRemoteURL(ctx, c.cfg.IndexURL, forceRefresh)
}

func (c *CatalogClient) fetchRemoteURL(ctx context.Context, targetURL string, forceRefresh bool) (*MarketCatalog, error) {
	if c.mirrorMgr != nil && c.mirrorMgr.IsEnabled() {
		mirrorURL := c.mirrorMgr.Rewrite(targetURL)
		// Limit mirror attempt for index.json to 4s to prevent UI freeze before falling back
		mirrorCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		cat, err := c.doFetch(mirrorCtx, mirrorURL, forceRefresh)
		cancel()
		if err == nil {
			return cat, nil
		}
		log.Printf("[CatalogClient] Mirror fetch for catalog failed (%v), falling back to direct URL %s", err, targetURL)
	}
	return c.doFetch(ctx, targetURL, forceRefresh)
}

func (c *CatalogClient) doFetch(ctx context.Context, targetURL string, forceRefresh bool) (*MarketCatalog, error) {
	reqURL := targetURL
	if forceRefresh {
		sep := "?"
		if strings.Contains(reqURL, "?") {
			sep = "&"
		}
		reqURL = fmt.Sprintf("%s%s_t=%d", reqURL, sep, time.Now().UnixMilli())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if forceRefresh {
		req.Header.Set("Cache-Control", "no-cache, no-store, must-revalidate")
		req.Header.Set("Pragma", "no-cache")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, &ErrDownloadFailed{
			StatusCode: resp.StatusCode,
			URL:        targetURL,
			Reason:     "failed to download index.json",
		}
	}

	var cat MarketCatalog
	if err := json.NewDecoder(resp.Body).Decode(&cat); err != nil {
		return nil, fmt.Errorf("malformed index.json: %w", err)
	}
	return &cat, nil
}

func (c *CatalogClient) readDiskCache() (*MarketCatalog, error) {
	if c.cfg.DiskCachePath == "" {
		return nil, fmt.Errorf("disk cache not configured")
	}
	data, err := os.ReadFile(c.cfg.DiskCachePath)
	if err != nil {
		return nil, err
	}
	var cat MarketCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, err
	}
	return &cat, nil
}

func (c *CatalogClient) writeDiskCache(cat *MarketCatalog) {
	if c.cfg.DiskCachePath == "" || cat == nil {
		return
	}
	data, err := json.Marshal(cat)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(c.cfg.DiskCachePath), 0755)
	_ = os.WriteFile(c.cfg.DiskCachePath, data, 0644)
}

// GetPlugin searches catalog for a plugin by ID, optionally scoped to a repository via "id@repo_id".
func (c *CatalogClient) GetPlugin(ctx context.Context, id string) (*MarketPlugin, error) {
	cat, err := c.FetchCatalog(ctx, false)
	if err != nil {
		return nil, err
	}

	targetID := id
	targetRepo := ""
	if strings.Contains(id, "@") {
		parts := strings.SplitN(id, "@", 2)
		targetID = parts[0]
		targetRepo = parts[1]
	}

	for _, p := range cat.Plugins {
		if p.ID == targetID {
			if targetRepo == "" || p.RepoID == targetRepo || p.RepoID == "" {
				res := p
				return &res, nil
			}
		}
	}
	return nil, &ErrPluginNotFound{PluginID: id}
}

// ResolveRelease finds the matching release asset for the requested plugin, version, and platform.
func (c *CatalogClient) ResolveRelease(ctx context.Context, pluginID, version, targetOS, targetArch string) (*MarketRelease, *MarketPlugin, error) {
	p, err := c.GetPlugin(ctx, pluginID)
	if err != nil {
		return nil, nil, err
	}

	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}

	// Check min host version compatibility
	if p.MinHostVersion != "" && !isHostCompatible(c.cfg.HostVersion, p.MinHostVersion) {
		return nil, nil, &ErrIncompatibleHostVersion{
			PluginID:       pluginID,
			MinHostVersion: p.MinHostVersion,
			HostVersion:    c.cfg.HostVersion,
		}
	}

	for _, r := range p.Releases {
		if (version == "" || version == "latest" || r.Version == version) &&
			r.TargetOS == targetOS && r.TargetArch == targetArch {
			rel := r
			return &rel, p, nil
		}
	}

	return nil, nil, &ErrReleaseNotFound{
		PluginID:   pluginID,
		Version:    version,
		TargetOS:   targetOS,
		TargetArch: targetArch,
	}
}

// ListPlugins returns plugins matching query and/or tag filters.
func (c *CatalogClient) ListPlugins(ctx context.Context, query, tag string) ([]MarketPlugin, error) {
	cat, err := c.FetchCatalog(ctx, false)
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	tag = strings.ToLower(strings.TrimSpace(tag))

	var results []MarketPlugin
	for _, p := range cat.Plugins {
		if query != "" {
			nameMatch := strings.Contains(strings.ToLower(p.Name), query)
			descMatch := strings.Contains(strings.ToLower(p.Description), query)
			idMatch := strings.Contains(strings.ToLower(p.ID), query)
			if !nameMatch && !descMatch && !idMatch {
				continue
			}
		}
		if tag != "" {
			tagFound := false
			for _, t := range p.Tags {
				if strings.ToLower(t) == tag {
					tagFound = true
					break
				}
			}
			if !tagFound {
				continue
			}
		}
		results = append(results, p)
	}
	return results, nil
}

// isHostCompatible checks whether currentHost meets or exceeds minHost.
// Supports both 8-digit CalVer (YYYYWWNN, e.g. 20264903) and SemVer (e.g. 1.2.3).
func isHostCompatible(currentHost, minHost string) bool {
	if strings.TrimSpace(minHost) == "" {
		return true
	}
	cParts := parseVersionSegments(currentHost)
	mParts := parseVersionSegments(minHost)
	for i := 0; i < 3; i++ {
		if cParts[i] != mParts[i] {
			return cParts[i] > mParts[i]
		}
	}
	return true
}

func parseVersionSegments(v string) [3]int {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	segs := strings.Split(v, ".")
	for i := 0; i < len(segs) && i < 3; i++ {
		n, err := strconv.Atoi(strings.TrimSpace(segs[i]))
		if err == nil {
			out[i] = n
		}
	}
	return out
}
