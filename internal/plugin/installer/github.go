package installer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
)

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName string               `json:"tag_name"`
	Assets  []githubReleaseAsset `json:"assets"`
	Body    string               `json:"body"`
}

// ResolveGitHubReleaseAsset queries GitHub API to find the release matching host OS/Arch.
func ResolveGitHubReleaseAsset(ctx context.Context, httpClient *http.Client, mirrorSvc MirrorService, repoURL, version string) (string, string, error) {
	// If URL already points to a direct zip file
	if strings.HasSuffix(strings.ToLower(repoURL), ".zip") {
		return repoURL, "", nil
	}

	owner, repo, err := parseGitHubRepo(repoURL)
	if err != nil {
		return "", "", err
	}

	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", owner, repo)
	if version != "" && version != "latest" {
		tag := version
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		apiURL = fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s", owner, repo, tag)
	}

	if mirrorSvc != nil {
		apiURL = mirrorSvc.RewriteURL(apiURL)
	}

	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("failed to query GitHub API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub API returned HTTP %d: %s", resp.StatusCode, resp.Status)
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", "", fmt.Errorf("failed to decode GitHub release: %w", err)
	}

	// Match asset for runtime.GOOS and runtime.GOARCH
	expectedTarget := fmt.Sprintf("%s-%s", runtime.GOOS, runtime.GOARCH)
	var matchedAsset *githubReleaseAsset
	var shaAsset *githubReleaseAsset

	for idx := range rel.Assets {
		asset := &rel.Assets[idx]
		nameLower := strings.ToLower(asset.Name)
		if strings.HasSuffix(nameLower, ".zip") {
			if strings.Contains(nameLower, expectedTarget) || strings.Contains(nameLower, runtime.GOOS) {
				matchedAsset = asset
			}
		}
		if strings.HasSuffix(nameLower, ".sha256") || strings.HasSuffix(nameLower, "checksums.txt") {
			shaAsset = asset
		}
	}

	if matchedAsset == nil {
		// Fallback: pick first zip asset
		for idx := range rel.Assets {
			if strings.HasSuffix(strings.ToLower(rel.Assets[idx].Name), ".zip") {
				matchedAsset = &rel.Assets[idx]
				break
			}
		}
	}

	if matchedAsset == nil {
		return "", "", fmt.Errorf("%w: no zip asset found in GitHub release %s", ErrUnsupportedPlatform, rel.TagName)
	}

	var expectedSHA string
	if shaAsset != nil {
		// Download checksum file to extract SHA-256
		expectedSHA, _ = fetchChecksumFromAsset(ctx, httpClient, shaAsset.BrowserDownloadURL, matchedAsset.Name)
	}

	return matchedAsset.BrowserDownloadURL, expectedSHA, nil
}

func parseGitHubRepo(rawURL string) (string, string, error) {
	trimmed := strings.TrimPrefix(rawURL, "https://")
	trimmed = strings.TrimPrefix(trimmed, "http://")
	trimmed = strings.TrimPrefix(trimmed, "github.com/")
	trimmed = strings.TrimSuffix(trimmed, ".git")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("%w: invalid GitHub repository URL %q", ErrInvalidSource, rawURL)
	}
	return parts[0], parts[1], nil
}

func fetchChecksumFromAsset(ctx context.Context, client *http.Client, url, targetAssetName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to fetch checksum file")
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	lines := strings.Split(string(bodyBytes), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.Contains(fields[1], targetAssetName) {
			return fields[0], nil
		}
		if len(fields) == 1 && len(fields[0]) == 64 {
			return fields[0], nil
		}
	}
	return "", nil
}
