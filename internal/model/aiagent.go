package model

import (
	"encoding/json"
	"time"
)

// AgentPlanStep represents a single operation in a plan
type AgentPlanStep struct {
	Seq        int             `json:"seq"`
	Skill      string          `json:"skill"`
	Params     json.RawMessage `json:"params"`
	Reason     string          `json:"reason"`
	Impact     string          `json:"impact"` // "new" | "update"
	Reversible bool            `json:"reversible"`
	Cancelled  bool            `json:"cancelled,omitempty"` // User can toggle this in UI
}

// AgentPlan represents the structured plan output (FR-06)
type AgentPlan struct {
	PlanID      string          `json:"plan_id"`
	Summary     string          `json:"summary"`
	Steps       []AgentPlanStep `json:"steps"`
	Warnings    []string        `json:"warnings"`
	MissingInfo []string        `json:"missing_info"`
}

// AgentAskOption represents a structured option presented to the user
type AgentAskOption struct {
	Label       string `json:"label"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

// AgentAsk represents an interactive clarification request (S-13)
type AgentAsk struct {
	Question    string           `json:"question"`
	ParamKey    string           `json:"param_key"`
	Options     []AgentAskOption `json:"options,omitempty"`
	AllowCustom bool             `json:"allow_custom"`
}

// ToolCall represents an OpenAI function/tool call
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // "function"
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// AgentMessage represents a chat message
type AgentMessage struct {
	Role       string     `json:"role"` // "system" | "user" | "assistant" | "tool"
	Content    string     `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"` // For tool role
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// AgentChatRequest payload from frontend
type AgentChatRequest struct {
	SessionID string         `json:"session_id"`
	Message   string         `json:"message"`
	History   []AgentMessage `json:"history,omitempty"`
}

// AgentToolProgress represents progress update of tool invocation
type AgentToolProgress struct {
	Skill      string `json:"skill"`
	Status     string `json:"status"` // "running" | "success" | "error"
	Summary    string `json:"summary"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// AgentChatResponse response to frontend
type AgentChatResponse struct {
	SessionID    string              `json:"session_id"`
	TraceID      string              `json:"trace_id"`
	Role         string              `json:"role"`
	Content      string              `json:"content"`
	ToolProgress []AgentToolProgress `json:"tool_progress,omitempty"`
	Plan         *AgentPlan          `json:"plan,omitempty"`
	Ask          *AgentAsk           `json:"ask,omitempty"`
	Preview      *OutputPreview      `json:"preview,omitempty"`
	SubURL       string              `json:"sub_url,omitempty"`
	TokensUsed   int                 `json:"tokens_used,omitempty"`
	Error        string              `json:"error,omitempty"`
}

// AgentApplyPlanRequest request to apply confirmed plan
type AgentApplyPlanRequest struct {
	SessionID string    `json:"session_id"`
	TraceID   string    `json:"trace_id"`
	Plan      AgentPlan `json:"plan"`
}

// AgentFeedback represents user feedback for RL/prompt iteration (FR-08)
type AgentFeedback struct {
	ID              string    `json:"id"`
	TraceID         string    `json:"trace_id"`
	SessionID       string    `json:"session_id"`
	PlanID          string    `json:"plan_id"`
	StepSeq         int       `json:"step_seq"`
	Verdict         string    `json:"verdict"` // "adopt" | "modify" | "reject"
	Reason          string    `json:"reason"`
	Model           string    `json:"model"`
	PromptVersion   string    `json:"prompt_version"`
	SkillSetVersion string    `json:"skill_set_version"`
	CreatedAt       time.Time `json:"created_at"`
}

// AgentTrace logs agent usage and latency
type AgentTrace struct {
	TraceID        string    `json:"trace_id"`
	SessionID      string    `json:"session_id"`
	RequestTokens  int       `json:"request_tokens"`
	ResponseTokens int       `json:"response_tokens"`
	Skills         string    `json:"skills"` // JSON array of skills called
	DurationMS     int64     `json:"duration_ms"`
	Error          string    `json:"error,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// AgentMCPToken represents an ephemeral MCP access token (FR-09)
type AgentMCPToken struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"`
	TokenPrefix string     `json:"token_prefix"`
	TokenHash   string     `json:"-"` // SHA-256
	PlainToken  string     `json:"plain_token,omitempty"` // Only returned once on creation
	Scope       string     `json:"scope"`                 // "readonly" | "readwrite"
	TTLSec      int        `json:"ttl_sec"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Note        string     `json:"note"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// AgentConfirmation represents a write confirmation request for MCP (FR-09)
type AgentConfirmation struct {
	ConfirmID  string    `json:"confirm_id"`
	TokenID    string    `json:"token_id"`
	ToolName   string    `json:"tool_name"`
	PlanDigest string    `json:"plan_digest"`
	PlanData   string    `json:"plan_data"` // Serialized JSON of the plan/steps
	Status     string    `json:"status"`    // "pending" | "approved" | "consumed" | "rejected" | "expired"
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
}
