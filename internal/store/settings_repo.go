package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
)

type SettingsRepository struct {
	db *sql.DB
}

func NewSettingsRepository(db *sql.DB) *SettingsRepository {
	return &SettingsRepository{db: db}
}

func (r *SettingsRepository) Set(key string, valEncrypted []byte) error {
	query := `
	INSERT INTO settings (key, value_encrypted, updated_at)
	VALUES (?, ?, ?)
	ON CONFLICT(key) DO UPDATE SET value_encrypted = excluded.value_encrypted, updated_at = excluded.updated_at
	`
	_, err := r.db.Exec(query, key, valEncrypted, time.Now().UTC())
	return err
}

func (r *SettingsRepository) Get(key string) ([]byte, error) {
	query := `SELECT value_encrypted FROM settings WHERE key = ?`
	var val []byte
	err := r.db.QueryRow(query, key).Scan(&val)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取配置 %s 失败: %w", key, err)
	}
	return val, nil
}

// SaveCloudflare encrypts and saves Cloudflare API credentials
func (r *SettingsRepository) SaveCloudflare(cfg *model.CloudflareConfig, crypto *config.CryptoService) error {
	fields := map[string]string{
		model.SettingKeyCFAPIToken: cfg.APIToken,
		model.SettingKeyCFZoneID:   cfg.ZoneID,
		model.SettingKeyCFZoneName: cfg.ZoneName,
		model.SettingKeyCFDomain:   cfg.Domain,
	}

	for k, v := range fields {
		encrypted, err := crypto.EncryptString(v)
		if err != nil {
			return fmt.Errorf("加密配置项 %s 失败: %w", k, err)
		}
		if err := r.Set(k, encrypted); err != nil {
			return err
		}
	}
	return nil
}

// GetCloudflare retrieves and decrypts Cloudflare API credentials
func (r *SettingsRepository) GetCloudflare(crypto *config.CryptoService) (*model.CloudflareConfig, error) {
	keys := []string{
		model.SettingKeyCFAPIToken,
		model.SettingKeyCFZoneID,
		model.SettingKeyCFZoneName,
		model.SettingKeyCFDomain,
	}

	vals := make(map[string]string)
	for _, k := range keys {
		enc, err := r.Get(k)
		if err != nil {
			return nil, err
		}
		if len(enc) == 0 {
			vals[k] = ""
			continue
		}
		dec, err := crypto.DecryptString(enc)
		if err != nil {
			// Decryption failed (e.g. key changed or mismatch)
			// Return empty string gracefully so user can re-configure without 500 error
			vals[k] = ""
			continue
		}
		vals[k] = dec
	}

	return &model.CloudflareConfig{
		APIToken: vals[model.SettingKeyCFAPIToken],
		ZoneID:   vals[model.SettingKeyCFZoneID],
		ZoneName: vals[model.SettingKeyCFZoneName],
		Domain:   vals[model.SettingKeyCFDomain],
	}, nil
}

// SetString encrypts and stores a plain string setting.
func (r *SettingsRepository) SetString(crypto *config.CryptoService, key, val string) error {
	encrypted, err := crypto.EncryptString(val)
	if err != nil {
		return fmt.Errorf("加密配置项 %s 失败: %w", key, err)
	}
	return r.Set(key, encrypted)
}

// GetStringStrict retrieves and decrypts a string setting, propagating decryption errors.
// A missing key yields an empty string rather than an error.
func (r *SettingsRepository) GetStringStrict(crypto *config.CryptoService, key string) (string, error) {
	enc, err := r.Get(key)
	if err != nil {
		return "", err
	}
	if len(enc) == 0 {
		return "", nil
	}
	dec, err := crypto.DecryptString(enc)
	if err != nil {
		return "", fmt.Errorf("解密配置项 %s 失败: %w", key, err)
	}
	return dec, nil
}

// GetString retrieves and decrypts a string setting.
// A missing key yields an empty string rather than an error.
func (r *SettingsRepository) GetString(crypto *config.CryptoService, key string) (string, error) {
	enc, err := r.Get(key)
	if err != nil {
		return "", err
	}
	if len(enc) == 0 {
		return "", nil
	}
	dec, err := crypto.DecryptString(enc)
	if err != nil {
		return "", nil
	}
	return dec, nil
}

// SetBool stores a boolean setting.
func (r *SettingsRepository) SetBool(crypto *config.CryptoService, key string, val bool) error {
	return r.SetString(crypto, key, fmt.Sprintf("%t", val))
}

// GetBool retrieves a boolean setting, defaulting to false when absent.
func (r *SettingsRepository) GetBool(crypto *config.CryptoService, key string) (bool, error) {
	raw, err := r.GetString(crypto, key)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(raw), "true"), nil
}

// SetInt stores an integer setting.
func (r *SettingsRepository) SetInt(crypto *config.CryptoService, key string, val int) error {
	return r.SetString(crypto, key, fmt.Sprintf("%d", val))
}

// GetInt retrieves an integer setting, returning 0 when absent or unparsable.
func (r *SettingsRepository) GetInt(crypto *config.CryptoService, key string) (int, error) {
	raw, err := r.GetString(crypto, key)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, nil
	}
	return n, nil
}

func saveEncryptedJSON[T any](r *SettingsRepository, crypto *config.CryptoService, key string, val *T, errLabel string) error {
	data, err := json.Marshal(val)
	if err != nil {
		if errLabel != "" {
			return fmt.Errorf("序列化%s失败: %w", errLabel, err)
		}
		return err
	}
	return r.SetString(crypto, key, string(data))
}

func getEncryptedJSON[T any](r *SettingsRepository, crypto *config.CryptoService, key string, defaultFn func() *T) (*T, error) {
	raw, err := r.GetString(crypto, key)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return defaultFn(), nil
	}
	var cfg T
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return defaultFn(), nil
	}
	return &cfg, nil
}

// SaveNotificationConfig encrypts and stores the notification settings as JSON.
func (r *SettingsRepository) SaveNotificationConfig(cfg *model.NotificationConfig, crypto *config.CryptoService) error {
	return saveEncryptedJSON(r, crypto, model.SettingKeyNotificationConfig, cfg, "通知配置")
}

// GetNotificationConfig retrieves and decrypts the notification settings.
// Returns default config if absent or unparsable.
func (r *SettingsRepository) GetNotificationConfig(crypto *config.CryptoService) (*model.NotificationConfig, error) {
	return getEncryptedJSON(r, crypto, model.SettingKeyNotificationConfig, model.DefaultNotificationConfig)
}

func (r *SettingsRepository) SavePublicStatusConfig(cfg *model.PublicStatusConfig, crypto *config.CryptoService) error {
	return saveEncryptedJSON(r, crypto, model.SettingKeyPublicStatusConfig, cfg, "")
}

func (r *SettingsRepository) GetPublicStatusConfig(crypto *config.CryptoService) (*model.PublicStatusConfig, error) {
	return getEncryptedJSON(r, crypto, model.SettingKeyPublicStatusConfig, model.DefaultPublicStatusConfig)
}

func (r *SettingsRepository) SaveTOTPConfig(cfg *model.TOTPConfig, crypto *config.CryptoService) error {
	return saveEncryptedJSON(r, crypto, model.SettingKeyTOTPConfig, cfg, "")
}

func (r *SettingsRepository) GetTOTPConfig(crypto *config.CryptoService) (*model.TOTPConfig, error) {
	raw, err := r.GetStringStrict(crypto, model.SettingKeyTOTPConfig)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return &model.TOTPConfig{}, nil
	}
	var cfg model.TOTPConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("解析 2FA 配置失败: %w", err)
	}
	return &cfg, nil
}

func (r *SettingsRepository) SaveOIDCConfig(cfg *model.OIDCConfig, crypto *config.CryptoService) error {
	return saveEncryptedJSON(r, crypto, model.SettingKeyOIDCConfig, cfg, "")
}

func (r *SettingsRepository) GetOIDCConfig(crypto *config.CryptoService) (*model.OIDCConfig, error) {
	return getEncryptedJSON(r, crypto, model.SettingKeyOIDCConfig, func() *model.OIDCConfig {
		return &model.OIDCConfig{}
	})
}

func (r *SettingsRepository) SaveThemeConfig(cfg *model.ThemeConfig, crypto *config.CryptoService) error {
	return saveEncryptedJSON(r, crypto, model.SettingKeyThemeConfig, cfg, "")
}

func (r *SettingsRepository) GetThemeConfig(crypto *config.CryptoService) (*model.ThemeConfig, error) {
	cfg, err := getEncryptedJSON(r, crypto, model.SettingKeyThemeConfig, func() *model.ThemeConfig {
		return &model.ThemeConfig{ActiveThemeID: "apple-glass", DefaultMode: "light"}
	})
	if err != nil {
		return nil, err
	}
	if cfg.ActiveThemeID == "" {
		cfg.ActiveThemeID = "apple-glass"
	}
	return cfg, nil
}

// RevokeTokenHash records a SHA-256 token hash in SQLite so revocations survive restarts.
func (r *SettingsRepository) RevokeTokenHash(hash string, expiresAt time.Time) error {
	if r == nil || r.db == nil || hash == "" {
		return nil
	}
	_, err := r.db.Exec(
		`INSERT OR REPLACE INTO revoked_tokens (token_hash, expires_at) VALUES (?, ?)`,
		hash, expiresAt.UTC(),
	)
	return err
}

// LoadRevokedTokenHashes returns all non-expired revoked token hashes and cleans up expired entries.
func (r *SettingsRepository) LoadRevokedTokenHashes() (map[string]time.Time, error) {
	out := make(map[string]time.Time)
	if r == nil || r.db == nil {
		return out, nil
	}
	_, _ = r.db.Exec(`DELETE FROM revoked_tokens WHERE expires_at <= CURRENT_TIMESTAMP`)
	rows, err := r.db.Query(`SELECT token_hash, expires_at FROM revoked_tokens WHERE expires_at > CURRENT_TIMESTAMP`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var h string
		var exp time.Time
		if err := rows.Scan(&h, &exp); err == nil && h != "" {
			out[h] = exp
		}
	}
	return out, rows.Err()
}

// PruneExpiredRevokedTokens removes expired revoked tokens from SQLite.
func (r *SettingsRepository) PruneExpiredRevokedTokens() error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.Exec(`DELETE FROM revoked_tokens WHERE expires_at <= CURRENT_TIMESTAMP`)
	return err
}
