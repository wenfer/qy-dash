package aiagent

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"qy-dash/internal/model"
)

// BudgetPlan holds the allocated token quotas calculated according to FR-05
type BudgetPlan struct {
	TotalBudget     int // B: context_window
	MaxOutputTokens int // R: max_output_tokens
	FixedCost       int // S: measured L1+L2+L3+L4 cost
	HistoryBudget   int // H: floor((B - R - S) * 0.40)
	ToolBudget      int // T: floor((B - R - S) * 0.30)
	MarginBudget    int // M: (B - R - S) - H - T
}

// EstimateTokens calculates approximate token count for text.
// Mixed Chinese and English averages around 1 token per 2.5 ~ 3.5 characters / runes.
func EstimateTokens(text string) int {
	if text == "" {
		return 0
	}
	runeCount := utf8.RuneCountInString(text)
	// Conservatively estimate 1 token per 2.5 characters to prevent exceeding context window
	tokens := int(math.Ceil(float64(runeCount) / 2.5))
	if tokens < 1 {
		return 1
	}
	return tokens
}

// EstimateMessagesTokens calculates token count for a list of messages
func EstimateMessagesTokens(messages []model.AgentMessage) int {
	total := 0
	for _, m := range messages {
		total += 4 // overhead per message
		total += EstimateTokens(m.Content)
		total += EstimateTokens(m.Role)
		total += EstimateTokens(m.Name)
		for _, tc := range m.ToolCalls {
			total += EstimateTokens(tc.Function.Name)
			total += EstimateTokens(tc.Function.Arguments)
		}
	}
	return total
}

// CalculateBudget computes token allocation according to PRD FR-05
func CalculateBudget(contextWindow, maxOutputTokens, fixedSystemTokens int) (*BudgetPlan, error) {
	if contextWindow <= 0 {
		contextWindow = 128000
	}
	if maxOutputTokens <= 0 {
		maxOutputTokens = 4096
	}

	rem := contextWindow - maxOutputTokens - fixedSystemTokens
	if rem <= 0 {
		return nil, fmt.Errorf("上下文窗口过小 (%d)，不足以容纳固定提示词与最大输出", contextWindow)
	}

	h := int(math.Floor(float64(rem) * 0.40))
	t := int(math.Floor(float64(rem) * 0.30))
	m := rem - h - t

	return &BudgetPlan{
		TotalBudget:     contextWindow,
		MaxOutputTokens: maxOutputTokens,
		FixedCost:       fixedSystemTokens,
		HistoryBudget:   h,
		ToolBudget:      t,
		MarginBudget:    m,
	}, nil
}

// ValidateUserInput checks if user message exceeds context limits
func ValidateUserInput(userMessage string, fixedCost, contextWindow int) error {
	msgTokens := EstimateTokens(userMessage)
	if msgTokens+fixedCost >= contextWindow {
		return fmt.Errorf("输入过长，请精简或调大上下文窗口（当前输入预估 %d tokens，窗口上限 %d tokens）", msgTokens, contextWindow)
	}
	return nil
}

// CompressHistory compresses dialogue history if it exceeds HistoryBudget H.
// Preserves the last 3 turns (approx 6 messages) raw, and compresses earlier turns into a summary message.
func CompressHistory(history []model.AgentMessage, budgetH int) []model.AgentMessage {
	if len(history) == 0 {
		return history
	}

	currentTokens := EstimateMessagesTokens(history)
	if currentTokens <= budgetH || len(history) <= 6 {
		return history
	}

	// Keep the latest 3 turns (each turn typically 2 messages: user + assistant/tools)
	keepCount := 6
	if keepCount > len(history) {
		keepCount = len(history)
	}

	earlyHistory := history[:len(history)-keepCount]
	recentHistory := history[len(history)-keepCount:]

	// Extract summary from early history
	var userTopics []string
	var confirmedActions []string

	for _, msg := range earlyHistory {
		if msg.Role == "user" {
			summary := truncateRunes(strings.TrimSpace(msg.Content), 60)
			userTopics = append(userTopics, summary)
		} else if msg.Role == "tool" || len(msg.ToolCalls) > 0 {
			for _, tc := range msg.ToolCalls {
				confirmedActions = append(confirmedActions, tc.Function.Name)
			}
		}
	}

	summaryText := fmt.Sprintf("[早期会话摘要: 用户曾提出配置需求: %s; 执行了工具调用: %s]",
		strings.Join(userTopics, " | "),
		strings.Join(confirmedActions, ", "),
	)

	compressedSummaryMessage := model.AgentMessage{
		Role:    "system",
		Content: summaryText,
	}

	return append([]model.AgentMessage{compressedSummaryMessage}, recentHistory...)
}

// TruncateToolResult trims tool output string if its token count exceeds ToolBudget T
func TruncateToolResult(resultJSON string, budgetT int) string {
	tokens := EstimateTokens(resultJSON)
	if tokens <= budgetT {
		return resultJSON
	}

	// Try parsing JSON to see if it's an array or object
	var obj map[string]any
	if err := json.Unmarshal([]byte(resultJSON), &obj); err == nil {
		obj["truncated"] = true
		obj["hint"] = "结果已裁剪，如需具体项请按 ID 查询"
		// If there is a samples array, truncate it
		if samples, ok := obj["samples"].([]any); ok && len(samples) > 5 {
			obj["samples"] = samples[:5]
		}
		truncatedBytes, err := json.Marshal(obj)
		if err == nil && EstimateTokens(string(truncatedBytes)) <= budgetT {
			return string(truncatedBytes)
		}
	}

	// Fallback to rune-safe character truncation to avoid splitting multi-byte UTF-8 text
	maxChars := int(float64(budgetT) * 2.0)
	if maxChars < 1 {
		maxChars = 1
	}
	if utf8.RuneCountInString(resultJSON) <= maxChars {
		return resultJSON
	}
	return truncateRunes(resultJSON, maxChars) + " [内容超出工具预算已裁剪]"
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
