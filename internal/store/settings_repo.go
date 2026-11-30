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

// SaveNotificationConfig encrypts and stores the notification settings as JSON.
func (r *SettingsRepository) SaveNotificationConfig(cfg *model.NotificationConfig, crypto *config.CryptoService) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("序列化通知配置失败: %w", err)
	}
	return r.SetString(crypto, model.SettingKeyNotificationConfig, string(data))
}

// GetNotificationConfig retrieves and decrypts the notification settings.
// Returns default config if absent or unparsable.
func (r *SettingsRepository) GetNotificationConfig(crypto *config.CryptoService) (*model.NotificationConfig, error) {
	raw, err := r.GetString(crypto, model.SettingKeyNotificationConfig)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return model.DefaultNotificationConfig(), nil
	}
	var cfg model.NotificationConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return model.DefaultNotificationConfig(), nil
	}
	return &cfg, nil
}

func (r *SettingsRepository) SavePublicStatusConfig(cfg *model.PublicStatusConfig, crypto *config.CryptoService) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return r.SetString(crypto, model.SettingKeyPublicStatusConfig, string(data))
}

func (r *SettingsRepository) GetPublicStatusConfig(crypto *config.CryptoService) (*model.PublicStatusConfig, error) {
	raw, err := r.GetString(crypto, model.SettingKeyPublicStatusConfig)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return model.DefaultPublicStatusConfig(), nil
	}
	var cfg model.PublicStatusConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return model.DefaultPublicStatusConfig(), nil
	}
	return &cfg, nil
}

func (r *SettingsRepository) SaveTOTPConfig(cfg *model.TOTPConfig, crypto *config.CryptoService) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return r.SetString(crypto, model.SettingKeyTOTPConfig, string(data))
}

func (r *SettingsRepository) GetTOTPConfig(crypto *config.CryptoService) (*model.TOTPConfig, error) {
	raw, err := r.GetString(crypto, model.SettingKeyTOTPConfig)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return &model.TOTPConfig{}, nil
	}
	var cfg model.TOTPConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return &model.TOTPConfig{}, nil
	}
	return &cfg, nil
}

func (r *SettingsRepository) SaveOIDCConfig(cfg *model.OIDCConfig, crypto *config.CryptoService) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return r.SetString(crypto, model.SettingKeyOIDCConfig, string(data))
}

func (r *SettingsRepository) GetOIDCConfig(crypto *config.CryptoService) (*model.OIDCConfig, error) {
	raw, err := r.GetString(crypto, model.SettingKeyOIDCConfig)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return &model.OIDCConfig{}, nil
	}
	var cfg model.OIDCConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return &model.OIDCConfig{}, nil
	}
	return &cfg, nil
}

func (r *SettingsRepository) SaveThemeConfig(cfg *model.ThemeConfig, crypto *config.CryptoService) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return r.SetString(crypto, model.SettingKeyThemeConfig, string(data))
}

func (r *SettingsRepository) GetThemeConfig(crypto *config.CryptoService) (*model.ThemeConfig, error) {
	raw, err := r.GetString(crypto, model.SettingKeyThemeConfig)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return &model.ThemeConfig{ActiveThemeID: "apple-glass", DefaultMode: "light"}, nil
	}
	var cfg model.ThemeConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return &model.ThemeConfig{ActiveThemeID: "apple-glass", DefaultMode: "light"}, nil
	}
	if cfg.ActiveThemeID == "" {
		cfg.ActiveThemeID = "apple-glass"
	}
	return &cfg, nil
}
