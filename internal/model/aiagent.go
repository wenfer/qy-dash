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
