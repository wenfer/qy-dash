package model

import "time"

// ScriptSourceType 表示脚本的来源类型。
type ScriptSourceType string

const (
	ScriptSourceManual       ScriptSourceType = "manual"
	ScriptSourceImport       ScriptSourceType = "import"
	ScriptSourceSubscription ScriptSourceType = "subscription"
)

// ShellScript 表示脚本库中的一条 Shell 脚本记录。
type ShellScript struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Description    string           `json:"description"`
	Content        string           `json:"content"`
	Tags           string           `json:"tags"`
	SourceType     ScriptSourceType `json:"source_type"`
	SubscriptionID string           `json:"subscription_id,omitempty"`
	SourceURL      string           `json:"source_url,omitempty"`
	RemoteKey      string           `json:"remote_key,omitempty"`
	ContentHash    string           `json:"content_hash"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

// ScriptSubStatus 表示脚本订阅的最近同步状态。
type ScriptSubStatus string

const (
	ScriptSubStatusNever     ScriptSubStatus = "never"
	ScriptSubStatusOK        ScriptSubStatus = "ok"
	ScriptSubStatusUnchanged ScriptSubStatus = "unchanged"
	ScriptSubStatusError     ScriptSubStatus = "error"
)

// ScriptSubscription 表示一个可定时自动更新的脚本订阅链接。
type ScriptSubscription struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	URL               string          `json:"url"`
	Enabled           bool            `json:"enabled"`
	AutoUpdate        bool            `json:"auto_update"`
	UpdateIntervalMin int             `json:"update_interval_min"`
	LastSyncAt        *time.Time      `json:"last_sync_at,omitempty"`
	LastSuccessAt     *time.Time      `json:"last_success_at,omitempty"`
	LastStatus        ScriptSubStatus `json:"last_status"`
	LastError         string          `json:"last_error,omitempty"`
	LastETag          string          `json:"last_etag,omitempty"`
	ScriptCount       int             `json:"script_count"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// ScriptExecution 表示一次在指定 VPS 节点上运行脚本的执行记录。
type ScriptExecution struct {
	ID         string    `json:"id"`
	ScriptID   string    `json:"script_id"`
	ScriptName string    `json:"script_name"`
	ServerID   string    `json:"server_id"`
	ServerName string    `json:"server_name"`
	Channel    string    `json:"channel"`
	Args       string    `json:"args,omitempty"`
	ExitCode   int       `json:"exit_code"`
	Output     string    `json:"output"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
	DurationMs int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
}
