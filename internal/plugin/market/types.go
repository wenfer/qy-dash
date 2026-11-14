package market

import (
	"fmt"
	"time"
)

// SupportedCatalogVersion is the currently supported schema version for index.json.
const SupportedCatalogVersion = 1

// DefaultCatalogURL points to the official qy-plugins index repository.
const DefaultCatalogURL = "https://raw.githubusercontent.com/wenfer/qy-plugins/main/index.json"

// SettingKeyPluginRepositories is the SQLite settings key for custom plugin repositories.
const SettingKeyPluginRepositories = "plugin_repositories"

// PluginRepository defines a configured marketplace repository source.
type PluginRepository struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Enabled     bool   `json:"enabled"`
	IsDefault   bool   `json:"is_default"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	PluginCount int    `json:"plugin_count,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

// DefaultRepository returns the official default repository definition.
func DefaultRepository() PluginRepository {
	return PluginRepository{
		ID:        "official",
		Name:      "官方插件源 (wenfer/qy-plugins)",
		URL:       DefaultCatalogURL,
		Enabled:   true,
		IsDefault: true,
	}
}

// MarketRelease defines a platform-specific downloadable archive in index.json.
type MarketRelease struct {
	Version     string `json:"version"`
	TargetOS    string `json:"target_os"`
	TargetArch  string `json:"target_arch"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256"`
	PublishedAt string `json:"published_at,omitempty"`
	SizeBytes   int64  `json:"size_bytes,omitempty"`
}

// MarketPlugin defines a plugin entry in index.json.
type MarketPlugin struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Version        string          `json:"version"`
	Description    string          `json:"description"`
	Author         string          `json:"author,omitempty"`
	Homepage       string          `json:"homepage,omitempty"`
	Repository     string          `json:"repository,omitempty"`
	License        string          `json:"license,omitempty"`
	Tags           []string        `json:"tags,omitempty"`
	MinHostVersion string          `json:"min_host_version,omitempty"`
	Releases       []MarketRelease `json:"releases"`

	// Multi-repository provenance
	RepoID   string `json:"repo_id,omitempty"`
	RepoName string `json:"repo_name,omitempty"`
	RepoURL  string `json:"repo_url,omitempty"`
}

// MarketCatalog defines the root structure of index.json.
type MarketCatalog struct {
	Version   int            `json:"version"`
	UpdatedAt string         `json:"updated_at"`
	Plugins   []MarketPlugin `json:"plugins"`
}

// FetchRequest encapsulates parameters for downloading and validating a release.
type FetchRequest struct {
	PluginID       string
	Version        string
	DownloadURL    string
	ExpectedSHA256 string
	TargetOS       string
	TargetArch     string
}

// FetchResult summarizes a completed and verified download.
type FetchResult struct {
	StagedPath          string
	SHA256              string
	SizeBytes           int64
	DownloadedViaMirror bool
	EffectiveURL        string
	DownloadedAt        time.Time
}

// Typed Domain Errors

// ErrChecksumMismatch is returned when the downloaded archive's SHA-256 does not match expected.
type ErrChecksumMismatch struct {
	PluginID string
	Expected string
	Actual   string
}

func (e *ErrChecksumMismatch) Error() string {
	return fmt.Sprintf("market: integrity checksum mismatch for plugin %q: expected %s, got %s (sha256 mismatch)", e.PluginID, e.Expected, e.Actual)
}

// ErrUnsupportedCatalogVersion is returned when catalog schema version exceeds supported.
type ErrUnsupportedCatalogVersion struct {
	Version   int
	Supported int
}

func (e *ErrUnsupportedCatalogVersion) Error() string {
	return fmt.Sprintf("market: unsupported catalog schema version %d (supported: %d)", e.Version, e.Supported)
}

// ErrPluginNotFound is returned when plugin ID is not present in catalog.
type ErrPluginNotFound struct {
	PluginID string
}

func (e *ErrPluginNotFound) Error() string {
	return fmt.Sprintf("market: plugin %q not found in marketplace catalog", e.PluginID)
}

// ErrReleaseNotFound is returned when no matching release matches version/OS/Arch.
type ErrReleaseNotFound struct {
	PluginID   string
	Version    string
	TargetOS   string
	TargetArch string
}

func (e *ErrReleaseNotFound) Error() string {
	return fmt.Sprintf("market: no compatible release found for plugin %q (version: %s, os: %s, arch: %s)", e.PluginID, e.Version, e.TargetOS, e.TargetArch)
}

// ErrIncompatibleHostVersion is returned when min_host_version exceeds current host.
type ErrIncompatibleHostVersion struct {
	PluginID       string
	MinHostVersion string
	HostVersion    string
}

func (e *ErrIncompatibleHostVersion) Error() string {
	return fmt.Sprintf("market: plugin %q requires host version >= %s, current host is %s", e.PluginID, e.MinHostVersion, e.HostVersion)
}

// ErrDownloadFailed is returned on non-200 HTTP responses.
type ErrDownloadFailed struct {
	StatusCode int
	URL        string
	Reason     string
}

func (e *ErrDownloadFailed) Error() string {
	return fmt.Sprintf("market: download failed with HTTP %d for URL %s: %s", e.StatusCode, e.URL, e.Reason)
}

// ErrTruncatedStream is returned when stream terminates before advertised Content-Length.
type ErrTruncatedStream struct {
	ExpectedBytes int64
	ActualBytes   int64
}

func (e *ErrTruncatedStream) Error() string {
	return fmt.Sprintf("market: download stream truncated: expected %d bytes, got %d bytes", e.ExpectedBytes, e.ActualBytes)
}
