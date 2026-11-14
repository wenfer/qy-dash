package installer

import (
	"context"
	"regexp"
)

var validPluginID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// Manifest defines the schema for plugin.json located at the archive/directory root.
type Manifest struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Version        string              `json:"version"`
	Description    string              `json:"description,omitempty"`
	Author         string              `json:"author,omitempty"`
	Homepage       string              `json:"homepage,omitempty"`
	Repository     string              `json:"repository,omitempty"`
	License        string              `json:"license,omitempty"`
	MinHostVersion string              `json:"min_host_version,omitempty"`
	Main           string              `json:"main"`
	Entrypoint     *ManifestEntrypoint `json:"entrypoint,omitempty"`
	UI             *ManifestUI         `json:"ui,omitempty"`
	Frontend       *ManifestFrontend   `json:"frontend,omitempty"`
	Permissions    []string            `json:"permissions,omitempty"`
	Capabilities   []string            `json:"capabilities,omitempty"`
}

// ManifestEntrypoint specifies binary execution parameters.
type ManifestEntrypoint struct {
	Binary string            `json:"binary"`
	Args   []string          `json:"args,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
}

// ManifestUI specifies frontend legacy configuration.
type ManifestUI struct {
	Entrypoint string `json:"entrypoint,omitempty"`
}

// ManifestFrontend specifies ESM entrypoint and slots.
type ManifestFrontend struct {
	ESM string `json:"esm,omitempty"`
}

// GetMain returns the relative path of the backend executable binary.
func (m *Manifest) GetMain() string {
	if m.Main != "" {
		return m.Main
	}
	if m.Entrypoint != nil && m.Entrypoint.Binary != "" {
		return m.Entrypoint.Binary
	}
	return ""
}

// GetUIEntry returns the relative path of the frontend ESM bundle.
func (m *Manifest) GetUIEntry() string {
	if m.Frontend != nil && m.Frontend.ESM != "" {
		return m.Frontend.ESM
	}
	if m.UI != nil && m.UI.Entrypoint != "" {
		return m.UI.Entrypoint
	}
	return ""
}

// MarketReleaseInfo holds release metadata from marketplace index.
type MarketReleaseInfo struct {
	PluginID    string
	Name        string
	Version     string
	DownloadURL string
	SHA256      string
}

// MarketService defines interface for marketplace release queries and downloads.
type MarketService interface {
	GetRelease(ctx context.Context, pluginID, version string) (*MarketReleaseInfo, error)
	DownloadRelease(ctx context.Context, downloadURL, expectedSHA256 string) (tempFilePath string, actualSHA256 string, err error)
}

// MirrorService defines interface for rewriting GitHub URLs to proxy mirrors.
type MirrorService interface {
	RewriteURL(originalURL string) string
	GetMirrorURL() string
}

// UnpackOptions defines resource limits for safe decompression.
type UnpackOptions struct {
	MaxFileSize   int64 // Max uncompressed bytes for any single file (default: 50MB)
	MaxTotalBytes int64 // Max total uncompressed bytes for entire archive (default: 200MB)
	MaxFiles      int   // Max count of files in archive (default: 1000)
}

// DefaultUnpackOptions returns recommended resource limits.
func DefaultUnpackOptions() UnpackOptions {
	return UnpackOptions{
		MaxFileSize:   50 * 1024 * 1024,  // 50 MB
		MaxTotalBytes: 200 * 1024 * 1024, // 200 MB
		MaxFiles:      1000,
	}
}
