package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/plugin/installer"
	"qy-dash/internal/plugin/market"
	"qy-dash/internal/plugin/supervisor"
)

// MarketServiceAdapter bridges CatalogClient & ReleaseFetcher to installer.MarketService.
type MarketServiceAdapter struct {
	Catalog *market.CatalogClient
	Fetcher *market.ReleaseFetcher
}

func (a *MarketServiceAdapter) GetRelease(ctx context.Context, pluginID, version string) (*installer.MarketReleaseInfo, error) {
	rel, p, err := a.Catalog.ResolveRelease(ctx, pluginID, version, "", "")
	if err != nil {
		return nil, err
	}
	return &installer.MarketReleaseInfo{
		PluginID:    p.ID,
		Name:        p.Name,
		Version:     rel.Version,
		DownloadURL: rel.DownloadURL,
		SHA256:      rel.SHA256,
	}, nil
}

func (a *MarketServiceAdapter) DownloadRelease(ctx context.Context, downloadURL, expectedSHA256 string) (string, string, error) {
	res, err := a.Fetcher.FetchRelease(ctx, market.FetchRequest{
		PluginID:       "pkg",
		DownloadURL:    downloadURL,
		ExpectedSHA256: expectedSHA256,
	})
	if err != nil {
		return "", "", err
	}
	return res.StagedPath, res.SHA256, nil
}

type pluginProcessMetrics struct {
	Running        bool    `json:"running"`
	PID            int     `json:"pid"`
	UptimeSeconds  int64   `json:"uptime_seconds"`
	CPUPercent     float64 `json:"cpu_percent"`
	MemoryRSSBytes int64   `json:"memory_rss_bytes"`
}

type pluginResponseItem struct {
	*model.Plugin
	Manifest any                  `json:"manifest,omitempty"`
	Process  pluginProcessMetrics `json:"process"`
}

// GET /api/v1/plugins
func (s *Server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginRepo == nil {
		s.writeJSON(w, http.StatusOK, []any{})
		return
	}

	statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))

	plugins, err := s.pluginRepo.List()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to list plugins: %v", err))
		return
	}

	items := make([]pluginResponseItem, 0, len(plugins))
	for _, p := range plugins {
		if statusFilter != "" && strings.ToUpper(string(p.Status)) != statusFilter {
			continue
		}

		var manifestObj any
		if p.ManifestJSON != "" {
			_ = json.Unmarshal([]byte(p.ManifestJSON), &manifestObj)
		}

		var sup *supervisor.Supervisor
		if s.pluginEngine != nil {
			sup = s.pluginEngine.GetSupervisor(p.ID)
		}

		proc := getPluginProcessMetrics(sup, p)

		items = append(items, pluginResponseItem{
			Plugin:   p,
			Manifest: manifestObj,
			Process:  proc,
		})
	}

	s.writeJSON(w, http.StatusOK, items)
}

type installRequest struct {
	SourceType string `json:"source_type"` // market, url, symlink, upload
	PluginID   string `json:"plugin_id"`
	Version    string `json:"version"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256"`
	SourcePath string `json:"source_path"`
	Enable     bool   `json:"enable"`
}

// POST /api/v1/plugins/install
func (s *Server) handlePluginInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginInstaller == nil {
		s.writeError(w, http.StatusInternalServerError, "Plugin installer not initialized")
		return
	}

	var p *model.Plugin
	var installErr error
	shouldEnable := false

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		// Vector 3: Multipart Form Upload (Offline Zip)
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Failed to parse multipart form: %v", err))
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "Missing 'file' multipart field")
			return
		}
		defer file.Close()

		enableStr := r.FormValue("enable")
		shouldEnable = enableStr == "true" || enableStr == "1"
		expectedSHA := r.FormValue("sha256")

		p, installErr = s.pluginInstaller.InstallFromZip(r.Context(), file, header.Size, expectedSHA)
	} else {
		// JSON Request (Marketplace, URL, Symlink)
		var req installRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON request body: %v", err))
			return
		}
		shouldEnable = req.Enable

		switch strings.ToLower(req.SourceType) {
		case "market", "marketplace":
			if req.PluginID == "" {
				s.writeError(w, http.StatusBadRequest, "Missing 'plugin_id' for marketplace installation")
				return
			}
			p, installErr = s.pluginInstaller.InstallFromMarketplace(r.Context(), req.PluginID, req.Version)

		case "url", "git", "github":
			if req.URL == "" {
				s.writeError(w, http.StatusBadRequest, "Missing 'url' for URL installation")
				return
			}
			p, installErr = s.pluginInstaller.InstallFromGitHub(r.Context(), req.URL, req.Version)

		case "symlink", "dev":
			if req.SourcePath == "" {
				s.writeError(w, http.StatusBadRequest, "Missing 'source_path' for symlink installation")
				return
			}
			p, installErr = s.pluginInstaller.InstallFromDevSymlink(r.Context(), req.SourcePath)

		default:
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Unsupported source_type: %q (expected market, url, symlink, or upload)", req.SourceType))
			return
		}
	}

	if installErr != nil {
		s.mapInstallError(w, installErr)
		return
	}

	// Auto-enable if requested
	if shouldEnable && p != nil && s.pluginEngine != nil {
		if err := s.pluginEngine.Enable(r.Context(), p.ID); err != nil {
			log.Printf("[Server] Auto-enable failed for newly installed plugin %s: %v", p.ID, err)
		} else if s.pluginRepo != nil {
			if refreshed, err := s.pluginRepo.GetByID(p.ID); err == nil && refreshed != nil {
				p = refreshed
			}
		}
	}

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"message": fmt.Sprintf("Plugin %s installed successfully", p.ID),
		"plugin":  p,
	})
}

func (s *Server) mapInstallError(w http.ResponseWriter, err error) {
	msg := err.Error()
	switch {
	case errors.Is(err, installer.ErrPluginAlreadyExists) || strings.Contains(msg, "already exists"):
		s.writeError(w, http.StatusConflict, msg)
	case errors.Is(err, installer.ErrSecurityViolation) || strings.Contains(msg, "zip-slip"):
		s.writeError(w, http.StatusUnprocessableEntity, msg)
	case errors.Is(err, installer.ErrChecksumMismatch) || strings.Contains(msg, "sha256 mismatch") || strings.Contains(msg, "checksum"):
		s.writeError(w, http.StatusUnprocessableEntity, msg)
	case errors.Is(err, installer.ErrManifestMissing) || strings.Contains(msg, "missing plugin.json"):
		s.writeError(w, http.StatusBadRequest, msg)
	case errors.Is(err, installer.ErrManifestInvalid) || strings.Contains(msg, "manifest"):
		s.writeError(w, http.StatusBadRequest, msg)
	case errors.Is(err, installer.ErrBinaryNotFound) || strings.Contains(msg, "binary"):
		s.writeError(w, http.StatusBadRequest, msg)
	case errors.Is(err, installer.ErrInvalidSource):
		s.writeError(w, http.StatusBadRequest, msg)
	case errors.Is(err, installer.ErrUnsupportedPlatform):
		s.writeError(w, http.StatusBadRequest, msg)
	default:
		s.writeError(w, http.StatusInternalServerError, msg)
	}
}

// Router dispatcher for /api/v1/plugins/*
func (s *Server) handlePluginByID(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/plugins/")
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		s.handlePlugins(w, r)
		return
	}

	parts := strings.Split(trimmed, "/")
	id := parts[0]

	// Handle special exact endpoints dispatched via prefix match
	if id == "install" {
		if len(parts) != 1 {
			s.writeError(w, http.StatusNotFound, "Not found")
			return
		}
		s.handlePluginInstall(w, r)
		return
	}
	if id == "market" {
		if len(parts) == 1 {
			s.handlePluginMarket(w, r)
			return
		}
		if len(parts) == 2 && parts[1] == "mirror" {
			s.handlePluginMarketMirror(w, r)
			return
		}
		if len(parts) >= 2 && parts[1] == "repositories" {
			s.handlePluginMarketRepositories(w, r, parts[2:])
			return
		}
		s.writeError(w, http.StatusNotFound, "Not found")
		return
	}

	// Single plugin resource (/api/v1/plugins/:id)
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			s.handleGetPluginByID(w, r, id)
		case http.MethodDelete:
			s.handlePluginDelete(w, r, id)
		default:
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		}
		return
	}

	// Sub-resource (/api/v1/plugins/:id/:action)
	action := parts[1]
	switch action {
	case "enable":
		s.handlePluginEnable(w, r, id)
	case "disable":
		s.handlePluginDisable(w, r, id)
	case "storage":
		s.handlePluginStorage(w, r, id)
	case "assets", "ui":
		s.handlePluginAssets(w, r, id, action, parts[2:])
	default:
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("Unknown plugin action %q", action))
	}
}

func (s *Server) handleGetPluginByID(w http.ResponseWriter, r *http.Request, id string) {
	if s.pluginRepo == nil {
		s.writeError(w, http.StatusNotFound, "Plugin not found")
		return
	}

	p, err := s.pluginRepo.GetByID(id)
	if err != nil || p == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("Plugin %s not found", id))
		return
	}

	var manifestObj any
	if p.ManifestJSON != "" {
		_ = json.Unmarshal([]byte(p.ManifestJSON), &manifestObj)
	}

	var sup *supervisor.Supervisor
	if s.pluginEngine != nil {
		sup = s.pluginEngine.GetSupervisor(p.ID)
	}

	proc := getPluginProcessMetrics(sup, p)

	s.writeJSON(w, http.StatusOK, pluginResponseItem{
		Plugin:   p,
		Manifest: manifestObj,
		Process:  proc,
	})
}

// POST /api/v1/plugins/:id/enable
func (s *Server) handlePluginEnable(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginRepo == nil || s.pluginEngine == nil {
		s.writeError(w, http.StatusInternalServerError, "Plugin subsystem not initialized")
		return
	}

	p, err := s.pluginRepo.GetByID(id)
	if err != nil || p == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("Plugin %s not found", id))
		return
	}

	if err := s.pluginEngine.Enable(r.Context(), id); err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to enable plugin %s: %v", id, err))
		return
	}

	pid := 0
	if sup := s.pluginEngine.GetSupervisor(id); sup != nil {
		pid = sup.PID()
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": fmt.Sprintf("Plugin %s enabled successfully", id),
		"plugin": map[string]any{
			"id":              id,
			"status":          model.PluginStatusEnabled,
			"pid":             pid,
			"last_started_at": time.Now().UTC().Format(time.RFC3339),
		},
	})
}

// POST /api/v1/plugins/:id/disable
func (s *Server) handlePluginDisable(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginRepo == nil || s.pluginEngine == nil {
		s.writeError(w, http.StatusInternalServerError, "Plugin subsystem not initialized")
		return
	}

	p, err := s.pluginRepo.GetByID(id)
	if err != nil || p == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("Plugin %s not found", id))
		return
	}

	if err := s.pluginEngine.Disable(r.Context(), id); err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to disable plugin %s: %v", id, err))
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": fmt.Sprintf("Plugin %s disabled successfully", id),
		"plugin": map[string]any{
			"id":             id,
			"status":         model.PluginStatusDisabled,
			"last_stopped_at": time.Now().UTC().Format(time.RFC3339),
		},
	})
}

// DELETE /api/v1/plugins/:id
func (s *Server) handlePluginDelete(w http.ResponseWriter, r *http.Request, id string) {
	if s.pluginRepo == nil {
		s.writeError(w, http.StatusNotFound, "Plugin not found")
		return
	}

	p, err := s.pluginRepo.GetByID(id)
	if err != nil || p == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("Plugin %s not found", id))
		return
	}

	// 1. Stop if currently running
	if s.pluginEngine != nil && s.pluginEngine.IsRunning(id) {
		_ = s.pluginEngine.StopPlugin(id)
	}

	// 2. Perform safe uninstall via installer
	if s.pluginInstaller != nil {
		if err := s.pluginInstaller.Uninstall(r.Context(), id); err != nil {
			s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to uninstall plugin %s: %v", id, err))
			return
		}
	} else {
		_ = s.pluginRepo.StorageClear(id)
		_ = s.pluginRepo.Delete(id)
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": fmt.Sprintf("Plugin %s uninstalled and purged successfully", id),
	})
}

type enhancedMarketPlugin struct {
	market.MarketPlugin
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installed_version,omitempty"`
	UpdateAvailable  bool   `json:"update_available"`
}

// GET /api/v1/plugins/market
func (s *Server) handlePluginMarket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginMarket == nil {
		s.writeError(w, http.StatusInternalServerError, "Marketplace client not initialized")
		return
	}

	refresh := r.URL.Query().Get("refresh") == "true"
	tag := r.URL.Query().Get("tag")
	query := r.URL.Query().Get("q")
	repoFilter := strings.TrimSpace(r.URL.Query().Get("repo"))
	if repoFilter == "" {
		repoFilter = strings.TrimSpace(r.URL.Query().Get("repo_id"))
	}

	cat, err := s.pluginMarket.FetchCatalog(r.Context(), refresh)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to fetch marketplace catalog: %v", err))
		return
	}

	installedMap := make(map[string]*model.Plugin)
	if s.pluginRepo != nil {
		if list, err := s.pluginRepo.List(); err == nil {
			for _, item := range list {
				installedMap[item.ID] = item
			}
		}
	}

	plugins := make([]enhancedMarketPlugin, 0, len(cat.Plugins))
	for _, p := range cat.Plugins {
		if repoFilter != "" && repoFilter != "all" {
			if p.RepoID != repoFilter {
				continue
			}
		}

		if query != "" {
			qLower := strings.ToLower(query)
			if !strings.Contains(strings.ToLower(p.Name), qLower) &&
				!strings.Contains(strings.ToLower(p.Description), qLower) &&
				!strings.Contains(strings.ToLower(p.ID), qLower) {
				continue
			}
		}
		if tag != "" {
			hasTag := false
			for _, t := range p.Tags {
				if strings.EqualFold(t, tag) {
					hasTag = true
					break
				}
			}
			if !hasTag {
				continue
			}
		}

		inst, isInstalled := installedMap[p.ID]
		instVer := ""
		updateAvail := false
		if isInstalled && inst != nil {
			instVer = inst.Version
			updateAvail = p.Version != "" && instVer != "" && p.Version != instVer
		}

		plugins = append(plugins, enhancedMarketPlugin{
			MarketPlugin:     p,
			Installed:        isInstalled,
			InstalledVersion: instVer,
			UpdateAvailable:  updateAvail,
		})
	}

	var repos []market.PluginRepository
	if s.pluginRepoManager != nil {
		repos = s.pluginRepoManager.List()
	} else {
		repos = []market.PluginRepository{market.DefaultRepository()}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"catalog_version": cat.Version,
		"updated_at":      cat.UpdatedAt,
		"cached":          !refresh,
		"repositories":    repos,
		"plugins":         plugins,
	})
}

func (s *Server) handlePluginMarketRepositoriesRoute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/v1/plugins/market/repositories")
	trimmed = strings.Trim(trimmed, "/")
	var subpath []string
	if trimmed != "" {
		subpath = strings.Split(trimmed, "/")
	}
	s.handlePluginMarketRepositories(w, r, subpath)
}

func (s *Server) handlePluginMarketRepositories(w http.ResponseWriter, r *http.Request, subpath []string) {
	if s.pluginRepoManager == nil {
		s.writeError(w, http.StatusInternalServerError, "Repository manager not initialized")
		return
	}

	// 1. Root: /api/v1/plugins/market/repositories
	if len(subpath) == 0 {
		switch r.Method {
		case http.MethodGet:
			s.writeJSON(w, http.StatusOK, map[string]any{
				"repositories": s.pluginRepoManager.List(),
			})
			return

		case http.MethodPost:
			var req struct {
				Name      string `json:"name"`
				URL       string `json:"url"`
				Enabled   *bool  `json:"enabled"`
				TestFirst bool   `json:"test_first"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON request body: %v", err))
				return
			}

			req.Name = strings.TrimSpace(req.Name)
			req.URL = strings.TrimSpace(req.URL)
			if req.Name == "" {
				s.writeError(w, http.StatusBadRequest, "插件源名称不能为空")
				return
			}
			if req.URL == "" {
				s.writeError(w, http.StatusBadRequest, "插件源地址不能为空")
				return
			}

			if req.TestFirst {
				_, _, testErr := s.pluginRepoManager.TestRepository(r.Context(), req.URL, nil, s.mirrorManager)
				if testErr != nil {
					s.writeError(w, http.StatusBadRequest, fmt.Sprintf("插件源连通性测试未通过: %v", testErr))
					return
				}
			}

			enabled := true
			if req.Enabled != nil {
				enabled = *req.Enabled
			}

			added, err := s.pluginRepoManager.Add(market.PluginRepository{
				Name:    req.Name,
				URL:     req.URL,
				Enabled: enabled,
			})
			if err != nil {
				s.writeError(w, http.StatusBadRequest, err.Error())
				return
			}

			if s.pluginMarket != nil {
				go func() {
					_, _ = s.pluginMarket.FetchCatalog(context.Background(), true)
				}()
			}

			s.writeJSON(w, http.StatusCreated, map[string]any{
				"repository": added,
			})
			return

		default:
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
	}

	// 2. /api/v1/plugins/market/repositories/test
	if len(subpath) == 1 && subpath[0] == "test" {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}

		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON request body: %v", err))
			return
		}

		if strings.TrimSpace(req.URL) == "" {
			s.writeError(w, http.StatusBadRequest, "Missing 'url' field")
			return
		}

		cat, normURL, err := s.pluginRepoManager.TestRepository(r.Context(), req.URL, nil, s.mirrorManager)
		if err != nil {
			s.writeJSON(w, http.StatusOK, map[string]any{
				"success":        false,
				"error":          err.Error(),
				"normalized_url": normURL,
			})
			return
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"success":         true,
			"normalized_url":  normURL,
			"catalog_version": cat.Version,
			"plugin_count":    len(cat.Plugins),
			"plugins":         cat.Plugins,
		})
		return
	}

	// 3. /api/v1/plugins/market/repositories/:id/toggle
	if len(subpath) == 2 && subpath[1] == "toggle" {
		if r.Method != http.MethodPost {
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		repoID := subpath[0]
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON request body: %v", err))
			return
		}

		if err := s.pluginRepoManager.Toggle(repoID, req.Enabled); err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		if s.pluginMarket != nil {
			go func() {
				_, _ = s.pluginMarket.FetchCatalog(context.Background(), true)
			}()
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"enabled": req.Enabled,
		})
		return
	}

	// 4. /api/v1/plugins/market/repositories/:id
	if len(subpath) == 1 {
		repoID := subpath[0]
		switch r.Method {
		case http.MethodGet:
			repo, found := s.pluginRepoManager.Get(repoID)
			if !found {
				s.writeError(w, http.StatusNotFound, "Repository not found")
				return
			}
			s.writeJSON(w, http.StatusOK, repo)
			return

		case http.MethodPut:
			var req struct {
				Name    string `json:"name"`
				URL     string `json:"url"`
				Enabled *bool  `json:"enabled"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON: %v", err))
				return
			}
			existing, found := s.pluginRepoManager.Get(repoID)
			if !found {
				s.writeError(w, http.StatusNotFound, "Repository not found")
				return
			}
			if req.Name != "" {
				existing.Name = req.Name
			}
			if req.URL != "" {
				existing.URL = req.URL
			}
			if req.Enabled != nil {
				existing.Enabled = *req.Enabled
			}
			if err := s.pluginRepoManager.Update(*existing); err != nil {
				s.writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if s.pluginMarket != nil {
				go func() {
					_, _ = s.pluginMarket.FetchCatalog(context.Background(), true)
				}()
			}
			s.writeJSON(w, http.StatusOK, existing)
			return

		case http.MethodDelete:
			if err := s.pluginRepoManager.Delete(repoID); err != nil {
				s.writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if s.pluginMarket != nil {
				go func() {
					_, _ = s.pluginMarket.FetchCatalog(context.Background(), true)
				}()
			}
			s.writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"message": "插件源已删除",
			})
			return

		default:
			s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
	}

	s.writeError(w, http.StatusNotFound, "Not found")
}

// GET / POST /api/v1/plugins/market/mirror
func (s *Server) handlePluginMarketMirror(w http.ResponseWriter, r *http.Request) {
	if s.mirrorManager == nil {
		s.writeError(w, http.StatusInternalServerError, "Mirror manager not initialized")
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.writeJSON(w, http.StatusOK, map[string]any{
			"mirror_url":         s.mirrorManager.GetPrefix(),
			"default_mirror_url": market.DefaultMirrorURL,
			"enabled":            s.mirrorManager.IsEnabled(),
		})

	case http.MethodPost:
		var req struct {
			MirrorURL string `json:"mirror_url"`
			Enabled   *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid JSON body: %v", err))
			return
		}

		newPrefix := strings.TrimSpace(req.MirrorURL)
		if newPrefix == "" {
			newPrefix = market.DefaultMirrorURL
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}

		_ = s.mirrorManager.SetConfig(newPrefix, enabled)

		s.writeJSON(w, http.StatusOK, map[string]any{
			"success":    true,
			"mirror_url": s.mirrorManager.GetPrefix(),
			"enabled":    s.mirrorManager.IsEnabled(),
			"message":    "Marketplace mirror URL updated successfully",
		})

	default:
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

// GET /api/v1/plugins/:id/storage
func (s *Server) handlePluginStorage(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginRepo == nil {
		s.writeError(w, http.StatusNotFound, "Plugin not found")
		return
	}

	p, err := s.pluginRepo.GetByID(id)
	if err != nil || p == nil {
		s.writeError(w, http.StatusNotFound, fmt.Sprintf("Plugin %s not found", id))
		return
	}

	key := r.URL.Query().Get("key")
	prefix := r.URL.Query().Get("prefix")

	if key != "" {
		val, err := s.pluginRepo.StorageGet(id, key)
		if err != nil || val == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{
				"plugin_id":  id,
				"key":        key,
				"value":      "",
				"size_bytes": 0,
			})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"plugin_id":  id,
			"key":        key,
			"value":      string(val),
			"size_bytes": len(val),
		})
		return
	}

	// Listing prefix
	entriesMap, err := s.pluginRepo.StorageList(id, prefix)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to list plugin storage: %v", err))
		return
	}

	type storageItem struct {
		Key       string `json:"key"`
		Value     string `json:"value"`
		SizeBytes int    `json:"size_bytes"`
	}

	items := make([]storageItem, 0, len(entriesMap))
	for k, v := range entriesMap {
		items = append(items, storageItem{
			Key:       k,
			Value:     string(v),
			SizeBytes: len(v),
		})
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"plugin_id": id,
		"count":     len(items),
		"entries":   items,
	})
}

// GET /api/v1/plugins/:id/assets/* and /ui/*
func (s *Server) handlePluginAssets(w http.ResponseWriter, r *http.Request, id, subType string, pathParts []string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if s.pluginRepo == nil {
		http.NotFound(w, r)
		return
	}

	p, err := s.pluginRepo.GetByID(id)
	if err != nil || p == nil {
		http.NotFound(w, r)
		return
	}

	// Critical: Inactive / Disabled plugins MUST return 404
	if p.Status != model.PluginStatusEnabled {
		http.NotFound(w, r)
		return
	}

	relPath := strings.Join(pathParts, "/")
	if strings.Contains(relPath, "..") || strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, "\\") {
		s.writeError(w, http.StatusBadRequest, "Invalid asset path")
		return
	}

	// Extension allowlist: strictly limit served files to web frontend assets
	ext := strings.ToLower(filepath.Ext(relPath))
	allowedAssetExtensions := map[string]bool{
		".js":    true,
		".mjs":   true,
		".css":   true,
		".svg":   true,
		".png":   true,
		".jpg":   true,
		".jpeg":  true,
		".wasm":  true,
		".woff":  true,
		".woff2": true,
		".html":  true,
		".htm":   true,
		".json":  true,
		".map":   true,
		".ico":   true,
	}
	if !allowedAssetExtensions[ext] {
		http.NotFound(w, r)
		return
	}

	// Reject hidden files (e.g. .env, .git) and sensitive filenames
	baseName := strings.ToLower(filepath.Base(relPath))
	if strings.HasPrefix(baseName, ".") ||
		baseName == "plugin.json" ||
		baseName == "credentials.json" ||
		baseName == "secret.json" ||
		baseName == "private.key" {
		http.NotFound(w, r)
		return
	}

	// Determine root directory for plugin files (avoiding hardcoded ./plugins)
	var rootDir string
	if p.InstallType == model.PluginInstallTypeSymlink && p.InstallSource != "" {
		rootDir = p.InstallSource
	} else if s.pluginInstaller != nil && s.pluginInstaller.PluginsDir() != "" {
		rootDir = filepath.Join(s.pluginInstaller.PluginsDir(), id)
	} else if p.BinaryPath != "" {
		binDir := filepath.Dir(p.BinaryPath)
		if filepath.Base(binDir) == "bin" {
			rootDir = filepath.Dir(binDir)
		} else {
			rootDir = binDir
		}
	} else {
		rootDir = filepath.Join("./plugins", id)
	}

	// Candidate 1: relative to subType folder (e.g. plugins/id/ui/index.js, plugins/id/assets/logo.png)
	candidates := []string{
		filepath.Join(rootDir, subType, relPath),
	}

	// Candidate 2 (fallback): only allowed for subType == "ui" and safe UI bundles
	// (e.g. plugins/id/index.js if declared in UIBundlePath or matching allowed frontend asset)
	if subType == "ui" {
		isDeclaredBundle := p.UIBundlePath != "" && (relPath == p.UIBundlePath || relPath == filepath.Base(p.UIBundlePath))
		isSafeFrontendAsset := allowedAssetExtensions[ext] && !strings.HasPrefix(relPath, "bin/") && relPath != p.BinaryPath && relPath != filepath.Base(p.BinaryPath)
		if isDeclaredBundle || isSafeFrontendAsset {
			candidates = append(candidates, filepath.Join(rootDir, relPath))
		}
	}

	realRoot, err := filepath.EvalSymlinks(rootDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var foundPath string
	cleanRoot := filepath.Clean(rootDir) + string(os.PathSeparator)

	for _, cand := range candidates {
		cleanCand := filepath.Clean(cand)
		// Lexical traversal guard
		if !strings.HasPrefix(cleanCand, cleanRoot) && cleanCand != filepath.Clean(rootDir) {
			continue
		}
		realCand, evalErr := filepath.EvalSymlinks(cleanCand)
		if evalErr != nil {
			continue
		}
		// Symlink containment guard against resolved rootDir
		if realCand != realRoot && !strings.HasPrefix(realCand, realRoot+string(os.PathSeparator)) {
			continue
		}
		if fi, err := os.Stat(realCand); err == nil && !fi.IsDir() {
			foundPath = realCand
			break
		}
	}

	if foundPath == "" {
		http.NotFound(w, r)
		return
	}

	// Map Content-Type
	foundExt := strings.ToLower(filepath.Ext(foundPath))
	switch foundExt {
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".json", ".map":
		w.Header().Set("Content-Type", "application/json")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".jpg", ".jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
	case ".wasm":
		w.Header().Set("Content-Type", "application/wasm")
	case ".html", ".htm":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".woff":
		w.Header().Set("Content-Type", "font/woff")
	case ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	case ".ico":
		w.Header().Set("Content-Type", "image/x-icon")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if foundExt == ".html" || foundExt == ".htm" || foundExt == ".svg" {
		// Isolate active HTML/SVG assets from same-origin cookies/localStorage access
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=60")

	f, err := os.Open(foundPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	fi, _ := f.Stat()
	http.ServeContent(w, r, filepath.Base(foundPath), fi.ModTime(), f)
}

func getPluginProcessMetrics(sup *supervisor.Supervisor, p *model.Plugin) pluginProcessMetrics {
	if sup == nil || sup.PID() <= 0 {
		return pluginProcessMetrics{Running: false, PID: 0}
	}

	pid := sup.PID()
	var uptime int64
	if p.LastStartedAt != nil {
		uptime = int64(time.Since(*p.LastStartedAt).Seconds())
	}

	cpu, rss := sampleProcessMetrics(pid)

	return pluginProcessMetrics{
		Running:        true,
		PID:            pid,
		UptimeSeconds:  uptime,
		CPUPercent:     cpu,
		MemoryRSSBytes: rss,
	}
}

// sampleProcessMetrics runs a lightweight non-blocking query for CPU/RSS with a 150ms timeout.
func sampleProcessMetrics(pid int) (float64, int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "%cpu=,rss=")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return 0.0, 0
	}

	fields := strings.Fields(out.String())
	if len(fields) < 2 {
		return 0.0, 0
	}

	cpu, _ := strconv.ParseFloat(fields[0], 64)
	rssKB, _ := strconv.ParseInt(fields[1], 10, 64)

	return cpu, rssKB * 1024
}
