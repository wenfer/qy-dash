package scripts

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
)

const (
	defaultScanInterval     = 60 * time.Second
	maxSubscriptionScripts  = 50
	defaultFetchTimeoutSec  = 20
)

// Manager 负责脚本库 URL 导入、脚本订阅同步以及后台定时自动更新。
type Manager struct {
	repo     *store.ScriptRepository
	fetcher  *subscriber.Fetcher
	interval time.Duration

	mu       sync.Mutex
	inflight map[string]struct{}

	stopOnce sync.Once
	stopChan chan struct{}
}

func NewManager(repo *store.ScriptRepository) *Manager {
	return NewManagerWithFetcher(repo, subscriber.NewFetcher())
}

// NewManagerWithFetcher 允许测试注入自定义 Fetcher（例如放行 loopback 的 httptest）。
func NewManagerWithFetcher(repo *store.ScriptRepository, fetcher *subscriber.Fetcher) *Manager {
	if fetcher == nil {
		fetcher = subscriber.NewFetcher()
	}
	return &Manager{
		repo:     repo,
		fetcher:  fetcher,
		interval: defaultScanInterval,
		inflight: make(map[string]struct{}),
		stopChan: make(chan struct{}),
	}
}

// Start 启动后台脚本订阅自动更新循环。
func (m *Manager) Start(ctx context.Context) {
	if m.repo == nil {
		return
	}
	go m.loop(ctx)
}

// Stop 优雅终止后台循环。
func (m *Manager) Stop() {
	m.stopOnce.Do(func() {
		close(m.stopChan)
	})
}

func (m *Manager) loop(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-m.stopChan:
			return
		case <-ticker.C:
			m.scanDueSubscriptions(ctx)
		}
	}
}

func (m *Manager) scanDueSubscriptions(ctx context.Context) {
	subs, err := m.repo.ListSubscriptions()
	if err != nil {
		log.Printf("[ScriptLibrary] 查询脚本订阅失败: %v", err)
		return
	}
	now := time.Now().UTC()
	for _, sub := range subs {
		if !sub.Enabled || !sub.AutoUpdate {
			continue
		}
		interval := time.Duration(sub.UpdateIntervalMin) * time.Minute
		if interval < 5*time.Minute {
			interval = 5 * time.Minute
		}
		if sub.LastSyncAt != nil && now.Sub(*sub.LastSyncAt) < interval {
			continue
		}
		if _, _, err := m.SyncSubscription(ctx, sub.ID); err != nil {
			log.Printf("[ScriptLibrary] 自动更新订阅 %q (%s) 失败: %v", sub.Name, sub.ID, err)
		}
	}
}

func (m *Manager) tryAcquireSync(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, busy := m.inflight[id]; busy {
		return false
	}
	m.inflight[id] = struct{}{}
	return true
}

func (m *Manager) releaseSync(id string) {
	m.mu.Lock()
	delete(m.inflight, id)
	m.mu.Unlock()
}

// ImportFromURL 从远程 URL 导入单个 Shell 脚本到脚本库。
func (m *Manager) ImportFromURL(ctx context.Context, rawURL, customName, description, tags string) (*model.ShellScript, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("脚本链接不能为空")
	}
	resolvedURL := normalizeRawScriptURL(rawURL)
	headers := map[string]string{"User-Agent": "qy-dash-script-library/1.0"}
	res, err := m.fetcher.Fetch(ctx, resolvedURL, headers, "", defaultFetchTimeoutSec)
	if err != nil {
		return nil, err
	}
	content := strings.ReplaceAll(res.Content, "\r\n", "\n")
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("远程脚本内容为空")
	}

	name := strings.TrimSpace(customName)
	if name == "" {
		name = deriveScriptName(resolvedURL, "imported-script")
	}

	script := &model.ShellScript{
		Name:        name,
		Description: strings.TrimSpace(description),
		Content:     content,
		Tags:        strings.TrimSpace(tags),
		SourceType:  model.ScriptSourceImport,
		SourceURL:   resolvedURL,
	}
	if err := m.repo.CreateScript(script); err != nil {
		return nil, err
	}
	return script, nil
}

// SyncAllEnabled 立即同步所有已启用的脚本订阅。
func (m *Manager) SyncAllEnabled(ctx context.Context) (int, int) {
	subs, err := m.repo.ListSubscriptions()
	if err != nil {
		return 0, 0
	}
	synced, failed := 0, 0
	for _, sub := range subs {
		if !sub.Enabled {
			continue
		}
		if _, _, err := m.SyncSubscription(ctx, sub.ID); err != nil {
			failed++
		} else {
			synced++
		}
	}
	return synced, failed
}

type syncedItem struct {
	RemoteKey   string
	Name        string
	Description string
	Tags        string
	SourceURL   string
	Content     string
}

// SyncSubscription 立即拉取并同步指定的脚本订阅链接。
// 已存在且被用户重命名过的脚本会保留用户自定义的 Name，仅更新内容与元数据。
func (m *Manager) SyncSubscription(ctx context.Context, subID string) (*model.ScriptSubscription, int, error) {
	sub, err := m.repo.GetSubscriptionByID(subID)
	if err != nil {
		return nil, 0, err
	}
	if sub == nil {
		return nil, 0, fmt.Errorf("脚本订阅不存在")
	}
	if !m.tryAcquireSync(subID) {
		return sub, sub.ScriptCount, fmt.Errorf("该订阅正在同步中，请稍候")
	}
	defer m.releaseSync(subID)

	now := time.Now().UTC()
	sub.LastSyncAt = &now

	items, newETag, notModified, syncErr := m.fetchSubscriptionItems(ctx, sub)
	if syncErr != nil {
		sub.LastStatus = model.ScriptSubStatusError
		sub.LastError = syncErr.Error()
		_ = m.repo.UpdateSubscription(sub)
		return sub, sub.ScriptCount, syncErr
	}

	if notModified {
		sub.LastStatus = model.ScriptSubStatusUnchanged
		sub.LastError = ""
		sub.LastSuccessAt = &now
		if newETag != "" {
			sub.LastETag = newETag
		}
		if cnt, err := m.repo.CountScriptsBySubscription(sub.ID); err == nil {
			sub.ScriptCount = cnt
		}
		_ = m.repo.UpdateSubscription(sub)
		return sub, sub.ScriptCount, nil
	}

	seenKeys := make(map[string]struct{}, len(items))
	for _, item := range items {
		seenKeys[item.RemoteKey] = struct{}{}
		existing, err := m.repo.FindScriptBySubscriptionKey(sub.ID, item.RemoteKey)
		if err != nil {
			sub.LastStatus = model.ScriptSubStatusError
			sub.LastError = err.Error()
			_ = m.repo.UpdateSubscription(sub)
			return sub, sub.ScriptCount, err
		}
		if existing != nil {
			// 保留用户重命名后的 Name，仅更新内容与来源信息
			existing.Content = item.Content
			existing.SourceURL = item.SourceURL
			if existing.Description == "" && item.Description != "" {
				existing.Description = item.Description
			}
			if existing.Tags == "" && item.Tags != "" {
				existing.Tags = item.Tags
			}
			if err := m.repo.UpdateScript(existing); err != nil {
				return sub, sub.ScriptCount, err
			}
		} else {
			newScript := &model.ShellScript{
				Name:           item.Name,
				Description:    item.Description,
				Content:        item.Content,
				Tags:           item.Tags,
				SourceType:     model.ScriptSourceSubscription,
				SubscriptionID: sub.ID,
				SourceURL:      item.SourceURL,
				RemoteKey:      item.RemoteKey,
			}
			if err := m.repo.CreateScript(newScript); err != nil {
				return sub, sub.ScriptCount, err
			}
		}
	}

	// 清理已从远端清单/目录中移除的旧脚本
	if existingScripts, err := m.repo.ListScripts(sub.ID); err == nil {
		for _, sc := range existingScripts {
			if _, ok := seenKeys[sc.RemoteKey]; !ok {
				_ = m.repo.DeleteScript(sc.ID)
			}
		}
	}

	sub.LastStatus = model.ScriptSubStatusOK
	sub.LastError = ""
	sub.LastSuccessAt = &now
	if newETag != "" {
		sub.LastETag = newETag
	}
	sub.ScriptCount = len(items)
	if err := m.repo.UpdateSubscription(sub); err != nil {
		return sub, len(items), err
	}
	return sub, len(items), nil
}

func (m *Manager) fetchSubscriptionItems(ctx context.Context, sub *model.ScriptSubscription) ([]syncedItem, string, bool, error) {
	rawURL := strings.TrimSpace(sub.URL)
	if rawURL == "" {
		return nil, "", false, fmt.Errorf("订阅链接为空")
	}

	// 1. 如果是 GitHub 仓库/目录链接或 GitHub Contents API，按目录批量同步 .sh 脚本
	if apiURL, isDir := toGitHubContentsAPIURL(rawURL); isDir {
		headers := map[string]string{
			"User-Agent": "qy-dash-script-library/1.0",
			"Accept":     "application/vnd.github.v3+json",
		}
		res, err := m.fetcher.Fetch(ctx, apiURL, headers, sub.LastETag, defaultFetchTimeoutSec)
		if err != nil {
			return nil, "", false, err
		}
		if res.NotModified {
			return nil, res.ETag, true, nil
		}
		items, err := m.fetchFromGitHubContents(ctx, res.Content)
		return items, res.ETag, false, err
	}

	// 2. GitHub blob 单文件链接自动转为 raw.githubusercontent.com
	resolvedURL := normalizeRawScriptURL(rawURL)
	headers := map[string]string{"User-Agent": "qy-dash-script-library/1.0"}
	res, err := m.fetcher.Fetch(ctx, resolvedURL, headers, sub.LastETag, defaultFetchTimeoutSec)
	if err != nil {
		return nil, "", false, err
	}
	if res.NotModified {
		return nil, res.ETag, true, nil
	}

	// 3. 尝试按 JSON 脚本清单解析（支持对象数组或 {"scripts": [...]}）
	if entries, ok := tryParseScriptManifest(res.Content); ok {
		items, err := m.resolveManifestEntries(ctx, resolvedURL, entries)
		return items, res.ETag, false, err
	}

	// 4. 作为单个 Shell 脚本同步
	content := strings.ReplaceAll(res.Content, "\r\n", "\n")
	if strings.TrimSpace(content) == "" {
		return nil, "", false, fmt.Errorf("订阅返回的脚本内容为空")
	}
	name := deriveScriptName(resolvedURL, sub.Name)
	return []syncedItem{{
		RemoteKey: resolvedURL,
		Name:      name,
		SourceURL: resolvedURL,
		Content:   content,
	}}, res.ETag, false, nil
}

type manifestEntry struct {
	Key         string `json:"key"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Tags        string `json:"tags"`
	URL         string `json:"url"`
	Content     string `json:"content"`
}

func tryParseScriptManifest(raw string) ([]manifestEntry, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || (trimmed[0] != '[' && trimmed[0] != '{') {
		return nil, false
	}

	if trimmed[0] == '[' {
		var list []manifestEntry
		if err := json.Unmarshal([]byte(trimmed), &list); err == nil && len(list) > 0 {
			for _, it := range list {
				if it.Name != "" || it.URL != "" || it.Content != "" {
					return list, true
				}
			}
		}
		return nil, false
	}

	var wrapper struct {
		Scripts []manifestEntry `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(trimmed), &wrapper); err == nil && len(wrapper.Scripts) > 0 {
		return wrapper.Scripts, true
	}
	return nil, false
}

func (m *Manager) resolveManifestEntries(ctx context.Context, baseURL string, entries []manifestEntry) ([]syncedItem, error) {
	baseParsed, _ := url.Parse(baseURL)
	headers := map[string]string{"User-Agent": "qy-dash-script-library/1.0"}
	items := make([]syncedItem, 0, len(entries))

	for i, entry := range entries {
		if len(items) >= maxSubscriptionScripts {
			break
		}
		entryURL := strings.TrimSpace(entry.URL)
		if entryURL != "" && baseParsed != nil {
			if u, err := url.Parse(entryURL); err == nil && !u.IsAbs() {
				entryURL = baseParsed.ResolveReference(u).String()
			}
		}
		entryURL = normalizeRawScriptURL(entryURL)

		content := strings.ReplaceAll(entry.Content, "\r\n", "\n")
		if strings.TrimSpace(content) == "" && entryURL != "" {
			res, err := m.fetcher.Fetch(ctx, entryURL, headers, "", defaultFetchTimeoutSec)
			if err != nil {
				return nil, fmt.Errorf("拉取清单脚本 %q 失败: %w", entry.Name, err)
			}
			content = strings.ReplaceAll(res.Content, "\r\n", "\n")
		}
		if strings.TrimSpace(content) == "" {
			continue
		}

		name := strings.TrimSpace(entry.Name)
		if name == "" {
			name = deriveScriptName(entryURL, fmt.Sprintf("script-%d", i+1))
		}
		remoteKey := strings.TrimSpace(entry.Key)
		if remoteKey == "" {
			remoteKey = strings.TrimSpace(entry.ID)
		}
		if remoteKey == "" {
			if entryURL != "" {
				remoteKey = entryURL
			} else {
				remoteKey = name
			}
		}

		items = append(items, syncedItem{
			RemoteKey:   remoteKey,
			Name:        name,
			Description: strings.TrimSpace(entry.Description),
			Tags:        strings.TrimSpace(entry.Tags),
			SourceURL:   entryURL,
			Content:     content,
		})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("脚本清单中未包含有效脚本")
	}
	return items, nil
}

type githubContentEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Type        string `json:"type"`
	DownloadURL string `json:"download_url"`
}

func (m *Manager) fetchFromGitHubContents(ctx context.Context, rawJSON string) ([]syncedItem, error) {
	var entries []githubContentEntry
	if err := json.Unmarshal([]byte(rawJSON), &entries); err != nil {
		return nil, fmt.Errorf("解析 GitHub 目录列表失败: %w", err)
	}
	headers := map[string]string{"User-Agent": "qy-dash-script-library/1.0"}
	var items []syncedItem
	for _, entry := range entries {
		if len(items) >= maxSubscriptionScripts {
			break
		}
		if entry.Type != "file" || entry.DownloadURL == "" {
			continue
		}
		lower := strings.ToLower(entry.Name)
		if !strings.HasSuffix(lower, ".sh") && !strings.HasSuffix(lower, ".bash") && !strings.HasSuffix(lower, ".zsh") {
			continue
		}
		res, err := m.fetcher.Fetch(ctx, entry.DownloadURL, headers, "", defaultFetchTimeoutSec)
		if err != nil {
			return nil, fmt.Errorf("拉取 GitHub 脚本 %s 失败: %w", entry.Name, err)
		}
		content := strings.ReplaceAll(res.Content, "\r\n", "\n")
		if strings.TrimSpace(content) == "" {
			continue
		}
		name := strings.TrimSuffix(entry.Name, path.Ext(entry.Name))
		if name == "" {
			name = entry.Name
		}
		items = append(items, syncedItem{
			RemoteKey: entry.Path,
			Name:      name,
			SourceURL: entry.DownloadURL,
			Content:   content,
		})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("GitHub 目标目录下未找到 .sh / .bash / .zsh 脚本文件")
	}
	return items, nil
}

func normalizeRawScriptURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if strings.EqualFold(u.Host, "github.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		// github.com/{owner}/{repo}/blob/{branch}/{path...}
		if len(parts) >= 5 && parts[2] == "blob" {
			return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s",
				parts[0], parts[1], parts[3], strings.Join(parts[4:], "/"))
		}
	}
	return rawURL
}

func toGitHubContentsAPIURL(rawURL string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", false
	}
	if strings.EqualFold(u.Host, "api.github.com") && strings.Contains(u.Path, "/contents") {
		return rawURL, true
	}
	if !strings.EqualFold(u.Host, "github.com") {
		return "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// github.com/{owner}/{repo}
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		repo := strings.TrimSuffix(parts[1], ".git")
		return fmt.Sprintf("https://api.github.com/repos/%s/%s/contents", parts[0], repo), true
	}
	// github.com/{owner}/{repo}/tree/{branch}/{path...}
	if len(parts) >= 4 && parts[2] == "tree" {
		subPath := strings.Join(parts[4:], "/")
		api := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s?ref=%s",
			parts[0], parts[1], subPath, url.QueryEscape(parts[3]))
		return api, true
	}
	return "", false
}

func deriveScriptName(rawURL, fallback string) string {
	u, err := url.Parse(rawURL)
	if err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "." && base != "/" {
			ext := path.Ext(base)
			trimmed := strings.TrimSuffix(base, ext)
			if trimmed != "" {
				return trimmed
			}
			return base
		}
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	return "script"
}
