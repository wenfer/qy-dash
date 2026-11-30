package model

import "time"

// PingTaskType represents the protocol used for scheduled ping probing.
type PingTaskType string

const (
	PingTaskICMP PingTaskType = "icmp"
	PingTaskTCP  PingTaskType = "tcp"
	PingTaskHTTP PingTaskType = "http"
)

// PingTask defines a scheduled probe task dispatched to agents.
type PingTask struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Type        PingTaskType `json:"type"`
	Target      string       `json:"target"`
	IntervalSec int          `json:"interval_sec"`
	TimeoutMs   int          `json:"timeout_ms"`
	ServerIDs   []string     `json:"server_ids"` // empty means all online servers
	Enabled     bool         `json:"enabled"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// PingTaskDispatchItem is sent to an agent inside FramePingTask.
type PingTaskDispatchItem struct {
	TaskID    string       `json:"task_id"`
	Type      PingTaskType `json:"type"`
	Target    string       `json:"target"`
	TimeoutMs int          `json:"timeout_ms"`
}

// PingTaskDispatchBatch is the payload of FramePingTask.
type PingTaskDispatchBatch struct {
	Tasks []PingTaskDispatchItem `json:"tasks"`
}

// PingTaskResultItem is reported by an agent inside FramePingResult.
type PingTaskResultItem struct {
	TaskID    string  `json:"task_id"`
	LatencyMs float64 `json:"latency_ms"` // -1 on failure/timeout
	Success   bool    `json:"success"`
	Timestamp int64   `json:"ts"`
}

// PingTaskResultBatch is the payload of FramePingResult.
type PingTaskResultBatch struct {
	Results []PingTaskResultItem `json:"results"`
}

// PingRecord represents a persisted ping measurement for a task and server.
type PingRecord struct {
	TaskID    string  `json:"task_id"`
	ServerID  string  `json:"server_id"`
	Timestamp int64   `json:"ts"`
	LatencyMs float64 `json:"latency_ms"`
	Success   bool    `json:"success"`
}

// PingTaskSummary summarizes latency and packet loss for a task on a server.
type PingTaskSummary struct {
	TaskID       string       `json:"task_id"`
	TaskName     string       `json:"task_name"`
	Type         PingTaskType `json:"type"`
	Target       string       `json:"target"`
	AvgLatencyMs float64      `json:"avg_latency_ms"`
	MinLatencyMs float64      `json:"min_latency_ms"`
	MaxLatencyMs float64      `json:"max_latency_ms"`
	LossRate     float64      `json:"loss_rate"` // 0 - 100%
	TotalCount   int          `json:"total_count"`
	FailCount    int          `json:"fail_count"`
	LatestMs     float64      `json:"latest_ms"`
	Records      []PingRecord `json:"records"`
}
