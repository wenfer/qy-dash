package model

import "time"

// PluginStatus represents the lifecycle state of a plugin subprocess.
type PluginStatus string

const (
	PluginStatusInstalled PluginStatus = "INSTALLED"
	PluginStatusEnabled   PluginStatus = "ENABLED"
	PluginStatusDisabled  PluginStatus = "DISABLED"
	PluginStatusCrashed   PluginStatus = "CRASHED"
	PluginStatusStopped   PluginStatus = "STOPPED"
)

// PluginInstallType represents how the plugin was installed.
type PluginInstallType string

const (
	PluginInstallTypeMarketplace PluginInstallType = "marketplace"
	PluginInstallTypeGit         PluginInstallType = "git"
	PluginInstallTypeZip         PluginInstallType = "zip"
	PluginInstallTypeSymlink     PluginInstallType = "symlink"
)

// Plugin represents an installed plugin's metadata, supervision state, and configuration.
type Plugin struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	Description   string            `json:"description"`
	Author        string            `json:"author"`
	Homepage      string            `json:"homepage"`
	Repository    string            `json:"repository"`
	Status        PluginStatus      `json:"status"`
	ManifestJSON  string            `json:"manifest_json"`
	BinaryPath    string            `json:"binary_path"`
	UIBundlePath  string            `json:"ui_bundle_path"`
	InstallType   PluginInstallType `json:"install_type"`
	InstallSource string            `json:"install_source"`
	RestartCount  int               `json:"restart_count"`
	LastError     string            `json:"last_error"`
	ConfigJSON    string            `json:"config_json"`
	LastStartedAt *time.Time        `json:"last_started_at,omitempty"`
	LastStoppedAt *time.Time        `json:"last_stopped_at,omitempty"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// PluginStorageEntry represents an isolated Key-Value pair for a plugin.
type PluginStorageEntry struct {
	PluginID  string    `json:"plugin_id"`
	Key       string    `json:"key"`
	Value     []byte    `json:"value"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
