package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"qy-dash/internal/model"
)

const (
	MaxStorageKeyLength   = 256
	MaxStorageValueLength = 4 * 1024 * 1024 // 4 MB

	pluginSelectColumns = `id, name, version, description, author, homepage, repository,
		status, manifest_json, binary_path, ui_bundle_path,
		install_type, install_source, restart_count, last_error, config_json,
		last_started_at, last_stopped_at, created_at, updated_at`
)

// PluginRepository provides persistence operations for plugins and multi-tenant isolated KV storage.
type PluginRepository struct {
	db *sql.DB
}

// NewPluginRepository creates a new PluginRepository instance.
func NewPluginRepository(db *sql.DB) *PluginRepository {
	return &PluginRepository{db: db}
}

// scanPlugin scans a single plugin record from query rows.
func scanPlugin(row interface{ Scan(...any) error }) (*model.Plugin, error) {
	var p model.Plugin
	var status, installType string
	var desc, author, homepage, repo, manifest, binPath, uiBundle, installSrc, lastErr, cfgJSON sql.NullString
	var lastStartedAt, lastStoppedAt sql.NullTime

	if err := row.Scan(
		&p.ID, &p.Name, &p.Version, &desc, &author, &homepage, &repo,
		&status, &manifest, &binPath, &uiBundle,
		&installType, &installSrc, &p.RestartCount, &lastErr, &cfgJSON,
		&lastStartedAt, &lastStoppedAt, &p.CreatedAt, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}

	p.Status = model.PluginStatus(status)
	p.InstallType = model.PluginInstallType(installType)
	if desc.Valid {
		p.Description = desc.String
	}
	if author.Valid {
		p.Author = author.String
	}
	if homepage.Valid {
		p.Homepage = homepage.String
	}
	if repo.Valid {
		p.Repository = repo.String
	}
	if manifest.Valid {
		p.ManifestJSON = manifest.String
	}
	if binPath.Valid {
		p.BinaryPath = binPath.String
	}
	if uiBundle.Valid {
		p.UIBundlePath = uiBundle.String
	}
	if installSrc.Valid {
		p.InstallSource = installSrc.String
	}
	if lastErr.Valid {
		p.LastError = lastErr.String
	}
	if cfgJSON.Valid {
		p.ConfigJSON = cfgJSON.String
	}
	if lastStartedAt.Valid {
		t := lastStartedAt.Time
		p.LastStartedAt = &t
	}
	if lastStoppedAt.Valid {
		t := lastStoppedAt.Time
		p.LastStoppedAt = &t
	}
	return &p, nil
}

// Create inserts a new plugin record.
func (r *PluginRepository) Create(p *model.Plugin) error {
	if strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("plugin id is required")
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("plugin name is required")
	}
	if strings.TrimSpace(p.Version) == "" {
		p.Version = "0.0.1"
	}
	if p.Status == "" {
		p.Status = model.PluginStatusInstalled
	}
	if p.InstallType == "" {
		p.InstallType = model.PluginInstallTypeMarketplace
	}
	if p.ManifestJSON == "" {
		p.ManifestJSON = "{}"
	}
	if p.ConfigJSON == "" {
		p.ConfigJSON = "{}"
	}

	now := time.Now().UTC()
	p.CreatedAt = now
	p.UpdatedAt = now

	query := `
	INSERT INTO plugins (
		id, name, version, description, author, homepage, repository,
		status, manifest_json, binary_path, ui_bundle_path,
		install_type, install_source, restart_count, last_error, config_json,
		last_started_at, last_stopped_at, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.db.Exec(query,
		p.ID, p.Name, p.Version, p.Description, p.Author, p.Homepage, p.Repository,
		string(p.Status), p.ManifestJSON, p.BinaryPath, p.UIBundlePath,
		string(p.InstallType), p.InstallSource, p.RestartCount, p.LastError, p.ConfigJSON,
		nullTime(p.LastStartedAt), nullTime(p.LastStoppedAt), p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert plugin %s failed: %w", p.ID, err)
	}
	return nil
}

// GetByID retrieves a plugin record by its identifier. Returns nil, nil if not found.
func (r *PluginRepository) GetByID(id string) (*model.Plugin, error) {
	query := `SELECT ` + pluginSelectColumns + ` FROM plugins WHERE id = ?`
	p, err := scanPlugin(r.db.QueryRow(query, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get plugin %s failed: %w", id, err)
	}
	return p, nil
}

// List returns all registered plugins ordered by created_at ASC, id ASC.
func (r *PluginRepository) List() ([]*model.Plugin, error) {
	query := `SELECT ` + pluginSelectColumns + ` FROM plugins ORDER BY created_at ASC, id ASC`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("list plugins failed: %w", err)
	}
	defer rows.Close()

	list := make([]*model.Plugin, 0)
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, fmt.Errorf("scan plugin row failed: %w", err)
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// ListByStatus returns all plugins matching the specified status.
func (r *PluginRepository) ListByStatus(status model.PluginStatus) ([]*model.Plugin, error) {
	query := `SELECT ` + pluginSelectColumns + ` FROM plugins WHERE status = ? ORDER BY created_at ASC, id ASC`
	rows, err := r.db.Query(query, string(status))
	if err != nil {
		return nil, fmt.Errorf("list plugins by status %s failed: %w", status, err)
	}
	defer rows.Close()

	list := make([]*model.Plugin, 0)
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, fmt.Errorf("scan plugin row failed: %w", err)
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// Update updates mutable metadata and paths of an existing plugin.
func (r *PluginRepository) Update(p *model.Plugin) error {
	p.UpdatedAt = time.Now().UTC()
	query := `
	UPDATE plugins SET
		name = ?, version = ?, description = ?, author = ?, homepage = ?, repository = ?,
		manifest_json = ?, binary_path = ?, ui_bundle_path = ?, install_type = ?, install_source = ?,
		updated_at = ?
	WHERE id = ?
	`
	res, err := r.db.Exec(query,
		p.Name, p.Version, p.Description, p.Author, p.Homepage, p.Repository,
		p.ManifestJSON, p.BinaryPath, p.UIBundlePath, string(p.InstallType), p.InstallSource,
		p.UpdatedAt, p.ID,
	)
	if err != nil {
		return fmt.Errorf("update plugin %s failed: %w", p.ID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("plugin %s not found", p.ID)
	}
	return nil
}

// UpdateStatus transitions the plugin status and records any error message.
func (r *PluginRepository) UpdateStatus(id string, status model.PluginStatus, lastError string) error {
	now := time.Now().UTC()
	var query string
	var args []any

	switch status {
	case model.PluginStatusEnabled:
		query = `UPDATE plugins SET status = ?, last_error = ?, last_started_at = ?, updated_at = ? WHERE id = ?`
		args = []any{string(status), lastError, now, now, id}
	case model.PluginStatusDisabled, model.PluginStatusStopped:
		query = `UPDATE plugins SET status = ?, last_error = ?, last_stopped_at = ?, updated_at = ? WHERE id = ?`
		args = []any{string(status), lastError, now, now, id}
	default:
		query = `UPDATE plugins SET status = ?, last_error = ?, updated_at = ? WHERE id = ?`
		args = []any{string(status), lastError, now, id}
	}

	res, err := r.db.Exec(query, args...)
	if err != nil {
		return fmt.Errorf("update plugin %s status to %s failed: %w", id, status, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("plugin %s not found", id)
	}
	return nil
}

// UpdateConfig persists updated configuration JSON for a plugin.
func (r *PluginRepository) UpdateConfig(id string, configJSON string) error {
	now := time.Now().UTC()
	query := `UPDATE plugins SET config_json = ?, updated_at = ? WHERE id = ?`
	res, err := r.db.Exec(query, configJSON, now, id)
	if err != nil {
		return fmt.Errorf("update plugin %s config failed: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("plugin %s not found", id)
	}
	return nil
}

// IncrementRestartCount increments the crash restart counter and returns the new count.
func (r *PluginRepository) IncrementRestartCount(id string) (int, error) {
	now := time.Now().UTC()
	query := `UPDATE plugins SET restart_count = restart_count + 1, updated_at = ? WHERE id = ? RETURNING restart_count`
	var count int
	err := r.db.QueryRow(query, now, id).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("increment restart count for %s failed: %w", id, err)
	}
	return count, nil
}

// ResetRestartCount resets the restart counter to zero.
func (r *PluginRepository) ResetRestartCount(id string) error {
	now := time.Now().UTC()
	query := `UPDATE plugins SET restart_count = 0, updated_at = ? WHERE id = ?`
	_, err := r.db.Exec(query, now, id)
	return err
}

// Delete removes a plugin record and cascades deletion to plugin_storage.
func (r *PluginRepository) Delete(id string) error {
	query := `DELETE FROM plugins WHERE id = ?`
	_, err := r.db.Exec(query, id)
	if err != nil {
		return fmt.Errorf("delete plugin %s failed: %w", id, err)
	}
	return nil
}

// ============================================================
// Multi-Tenant Isolated Key-Value Storage
// ============================================================

func validateStorageKey(pluginID, key string) error {
	if strings.TrimSpace(pluginID) == "" {
		return fmt.Errorf("plugin_id cannot be empty")
	}
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("storage key cannot be empty")
	}
	if len(key) > MaxStorageKeyLength {
		return fmt.Errorf("storage key exceeds maximum length of %d bytes", MaxStorageKeyLength)
	}
	return nil
}

// StorageGet retrieves an isolated value for the given plugin_id and key. Returns nil, nil if not found.
func (r *PluginRepository) StorageGet(pluginID, key string) ([]byte, error) {
	if err := validateStorageKey(pluginID, key); err != nil {
		return nil, err
	}
	query := `SELECT value FROM plugin_storage WHERE plugin_id = ? AND key = ?`
	var val []byte
	err := r.db.QueryRow(query, pluginID, key).Scan(&val)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get storage [%s:%s] failed: %w", pluginID, key, err)
	}
	if val == nil {
		val = []byte{}
	}
	return val, nil
}

// StorageSet creates or updates an isolated key-value pair for the specified plugin_id.
func (r *PluginRepository) StorageSet(pluginID, key string, value []byte) error {
	if err := validateStorageKey(pluginID, key); err != nil {
		return err
	}
	if len(value) > MaxStorageValueLength {
		return fmt.Errorf("storage value exceeds maximum size of %d bytes", MaxStorageValueLength)
	}
	if value == nil {
		value = []byte{}
	}

	query := `
	INSERT INTO plugin_storage (plugin_id, key, value, updated_at)
	VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	ON CONFLICT(plugin_id, key) DO UPDATE SET
		value = excluded.value,
		updated_at = CURRENT_TIMESTAMP
	`
	_, err := r.db.Exec(query, pluginID, key, value)
	if err != nil {
		return fmt.Errorf("set storage [%s:%s] failed: %w", pluginID, key, err)
	}
	return nil
}

// StorageDelete removes a specific key for the specified plugin_id.
func (r *PluginRepository) StorageDelete(pluginID, key string) error {
	if err := validateStorageKey(pluginID, key); err != nil {
		return err
	}
	query := `DELETE FROM plugin_storage WHERE plugin_id = ? AND key = ?`
	_, err := r.db.Exec(query, pluginID, key)
	if err != nil {
		return fmt.Errorf("delete storage [%s:%s] failed: %w", pluginID, key, err)
	}
	return nil
}

// StorageListKeys returns all storage keys for the given plugin_id matching the optional prefix.
func (r *PluginRepository) StorageListKeys(pluginID, prefix string) ([]string, error) {
	if strings.TrimSpace(pluginID) == "" {
		return nil, fmt.Errorf("plugin_id cannot be empty")
	}

	var query string
	var args []any
	if prefix == "" {
		query = `SELECT key FROM plugin_storage WHERE plugin_id = ? ORDER BY key ASC`
		args = []any{pluginID}
	} else {
		query = `SELECT key FROM plugin_storage WHERE plugin_id = ? AND substr(key, 1, ?) = ? ORDER BY key ASC`
		args = []any{pluginID, utf8.RuneCountInString(prefix), prefix}
	}

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list storage keys for %s failed: %w", pluginID, err)
	}
	defer rows.Close()

	keys := make([]string, 0)
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// StorageList returns all entries matching the optional prefix as a key-value map.
func (r *PluginRepository) StorageList(pluginID, prefix string) (map[string][]byte, error) {
	if strings.TrimSpace(pluginID) == "" {
		return nil, fmt.Errorf("plugin_id cannot be empty")
	}

	var query string
	var args []any
	if prefix == "" {
		query = `SELECT key, value FROM plugin_storage WHERE plugin_id = ? ORDER BY key ASC`
		args = []any{pluginID}
	} else {
		query = `SELECT key, value FROM plugin_storage WHERE plugin_id = ? AND substr(key, 1, ?) = ? ORDER BY key ASC`
		args = []any{pluginID, utf8.RuneCountInString(prefix), prefix}
	}

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list storage for %s failed: %w", pluginID, err)
	}
	defer rows.Close()

	entries := make(map[string][]byte)
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		if v == nil {
			v = []byte{}
		}
		entries[k] = v
	}
	return entries, rows.Err()
}

// StorageClear deletes all key-value entries belonging to the specified plugin_id.
func (r *PluginRepository) StorageClear(pluginID string) error {
	if strings.TrimSpace(pluginID) == "" {
		return fmt.Errorf("plugin_id cannot be empty")
	}
	query := `DELETE FROM plugin_storage WHERE plugin_id = ?`
	_, err := r.db.Exec(query, pluginID)
	return err
}

// StorageCount returns the total number of keys stored by the specified plugin_id.
func (r *PluginRepository) StorageCount(pluginID string) (int, error) {
	if strings.TrimSpace(pluginID) == "" {
		return 0, fmt.Errorf("plugin_id cannot be empty")
	}
	query := `SELECT COUNT(*) FROM plugin_storage WHERE plugin_id = ?`
	var count int
	err := r.db.QueryRow(query, pluginID).Scan(&count)
	return count, err
}

// ============================================================
// ScopedStorage: Bound Storage Handle for IPC Contexts
// ============================================================

// ScopedStorage locks storage operations strictly to a single plugin_id.
// It is handed to UDS connection handlers so that plugins can never tamper with
// or read other plugins' data.
type ScopedStorage struct {
	repo     *PluginRepository
	pluginID string
}

// Scoped returns a ScopedStorage handle bound to the given pluginID.
func (r *PluginRepository) Scoped(pluginID string) *ScopedStorage {
	return &ScopedStorage{
		repo:     r,
		pluginID: pluginID,
	}
}

func (s *ScopedStorage) PluginID() string {
	return s.pluginID
}

func (s *ScopedStorage) Get(key string) ([]byte, error) {
	return s.repo.StorageGet(s.pluginID, key)
}

func (s *ScopedStorage) Set(key string, value []byte) error {
	return s.repo.StorageSet(s.pluginID, key, value)
}

func (s *ScopedStorage) Delete(key string) error {
	return s.repo.StorageDelete(s.pluginID, key)
}

func (s *ScopedStorage) ListKeys(prefix string) ([]string, error) {
	return s.repo.StorageListKeys(s.pluginID, prefix)
}

func (s *ScopedStorage) List(prefix string) (map[string][]byte, error) {
	return s.repo.StorageList(s.pluginID, prefix)
}

func (s *ScopedStorage) Clear() error {
	return s.repo.StorageClear(s.pluginID)
}

func (s *ScopedStorage) Count() (int, error) {
	return s.repo.StorageCount(s.pluginID)
}
