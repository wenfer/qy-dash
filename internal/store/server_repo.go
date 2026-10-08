package store

import (
	"database/sql"
	"fmt"
	"time"

	"qy-xray/internal/model"

	"github.com/google/uuid"
)

// ServerRepository handles persistence operations for servers
type ServerRepository struct {
	db *sql.DB
}

func NewServerRepository(db *sql.DB) *ServerRepository {
	return &ServerRepository{db: db}
}

func (r *ServerRepository) Create(s *model.Server) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	s.CreatedAt = now
	s.UpdatedAt = now
	if s.Status == "" {
		s.Status = model.ServerStatusUnknown
	}
	if s.SSHCredentialEncrypted == nil {
		s.SSHCredentialEncrypted = []byte{}
	}

	query := `
	INSERT INTO servers (
		id, name, host, ssh_port, auth_type, ssh_user,
		ssh_credential_encrypted, network_type, nat_port_range,
		detected_ipv4, detected_ipv6, status, ping_latency_ms, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.db.Exec(query,
		s.ID, s.Name, s.Host, s.SSHPort, string(s.AuthType), s.SSHUser,
		s.SSHCredentialEncrypted, string(s.NetworkType), s.NATPortRange,
		s.DetectedIPv4, s.DetectedIPv6, string(s.Status), s.PingLatencyMs,
		s.CreatedAt, s.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("插入服务器记录失败: %w", err)
	}
	return nil
}

func (r *ServerRepository) GetByID(id string) (*model.Server, error) {
	query := `
	SELECT id, name, host, ssh_port, auth_type, ssh_user,
	       ssh_credential_encrypted, network_type, nat_port_range,
	       detected_ipv4, detected_ipv6, status, ping_latency_ms, created_at, updated_at
	FROM servers WHERE id = ?
	`
	var s model.Server
	var authType, netType, status string
	var natPortRange, detIPv4, detIPv6 sql.NullString

	err := r.db.QueryRow(query, id).Scan(
		&s.ID, &s.Name, &s.Host, &s.SSHPort, &authType, &s.SSHUser,
		&s.SSHCredentialEncrypted, &netType, &natPortRange,
		&detIPv4, &detIPv6, &status, &s.PingLatencyMs, &s.CreatedAt, &s.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询服务器记录失败: %w", err)
	}

	s.AuthType = model.AuthType(authType)
	s.NetworkType = model.NetworkType(netType)
	s.Status = model.ServerStatus(status)
	if natPortRange.Valid {
		s.NATPortRange = natPortRange.String
	}
	if detIPv4.Valid {
		s.DetectedIPv4 = detIPv4.String
	}
	if detIPv6.Valid {
		s.DetectedIPv6 = detIPv6.String
	}
	s.HasCredential = len(s.SSHCredentialEncrypted) > 0

	return &s, nil
}

func (r *ServerRepository) List() ([]*model.Server, error) {
	query := `
	SELECT id, name, host, ssh_port, auth_type, ssh_user,
	       ssh_credential_encrypted, network_type, nat_port_range,
	       detected_ipv4, detected_ipv6, status, ping_latency_ms, created_at, updated_at
	FROM servers ORDER BY created_at ASC
	`
	rows, err := r.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询服务器列表失败: %w", err)
	}
	defer rows.Close()

	var list []*model.Server
	for rows.Next() {
		var s model.Server
		var authType, netType, status string
		var natPortRange, detIPv4, detIPv6 sql.NullString

		if err := rows.Scan(
			&s.ID, &s.Name, &s.Host, &s.SSHPort, &authType, &s.SSHUser,
			&s.SSHCredentialEncrypted, &netType, &natPortRange,
			&detIPv4, &detIPv6, &status, &s.PingLatencyMs, &s.CreatedAt, &s.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("解析服务器记录失败: %w", err)
		}

		s.AuthType = model.AuthType(authType)
		s.NetworkType = model.NetworkType(netType)
		s.Status = model.ServerStatus(status)
		if natPortRange.Valid {
			s.NATPortRange = natPortRange.String
		}
		if detIPv4.Valid {
			s.DetectedIPv4 = detIPv4.String
		}
		if detIPv6.Valid {
			s.DetectedIPv6 = detIPv6.String
		}
		s.HasCredential = len(s.SSHCredentialEncrypted) > 0
		list = append(list, &s)
	}

	return list, nil
}

func (r *ServerRepository) Update(s *model.Server) error {
	s.UpdatedAt = time.Now().UTC()
	if s.SSHCredentialEncrypted == nil {
		s.SSHCredentialEncrypted = []byte{}
	}
	query := `
	UPDATE servers SET
		name = ?, host = ?, ssh_port = ?, auth_type = ?, ssh_user = ?,
		ssh_credential_encrypted = ?, network_type = ?, nat_port_range = ?,
		detected_ipv4 = ?, detected_ipv6 = ?, status = ?, ping_latency_ms = ?, updated_at = ?
	WHERE id = ?
	`
	_, err := r.db.Exec(query,
		s.Name, s.Host, s.SSHPort, string(s.AuthType), s.SSHUser,
		s.SSHCredentialEncrypted, string(s.NetworkType), s.NATPortRange,
		s.DetectedIPv4, s.DetectedIPv6, string(s.Status), s.PingLatencyMs, s.UpdatedAt,
		s.ID,
	)
	if err != nil {
		return fmt.Errorf("更新服务器记录失败: %w", err)
	}
	return nil
}

func (r *ServerRepository) UpdateStatus(id string, status model.ServerStatus, latencyMs int64) error {
	query := `UPDATE servers SET status = ?, ping_latency_ms = ?, updated_at = ? WHERE id = ?`
	_, err := r.db.Exec(query, string(status), latencyMs, time.Now().UTC(), id)
	return err
}

func (r *ServerRepository) Delete(id string) error {
	_, err := r.db.Exec("DELETE FROM servers WHERE id = ?", id)
	return err
}
