package aiagent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"qy-dash/internal/model"
)

// AllowLoopbackForTesting allows tests to connect to httptest servers
var AllowLoopbackForTesting = false

// ValidateBaseURL performs SSRF validation on the LLM API base URL
func ValidateBaseURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("无效的 base_url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("base_url 必须使用 http 或 https 协议")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("base_url 缺少主机名")
	}

	if AllowLoopbackForTesting {
		return nil
	}

	// Resolve host and check for private / loopback IP addresses
	ips, err := net.LookupIP(host)
	if err != nil {
		return fmt.Errorf("解析主机 %s 失败: %w", host, err)
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("禁止使用内网或回环地址作为 AI 接口地址 (%s -> %s)", host, ip.String())
		}
	}
	return nil
}

// OpenAIRequest represents a chat completion request to an OpenAI-compatible endpoint
type OpenAIRequest struct {
	Model       string            `json:"model"`
	Messages    []OpenAIMessage   `json:"messages"`
	Tools       []map[string]any  `json:"tools,omitempty"`
	Temperature float64           `json:"temperature"`
	MaxTokens   int               `json:"max_tokens,omitempty"`
}

// OpenAIMessage represents a message in the chat completions payload
type OpenAIMessage struct {
	Role       string            `json:"role"`
	Content    string            `json:"content"`
	Name       string            `json:"name,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
	ToolCalls  []model.ToolCall  `json:"tool_calls,omitempty"`
}

// OpenAIResponse represents the response from an OpenAI-compatible completions endpoint
type OpenAIResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
		Message struct {
			Role      string           `json:"role"`
			Content   string           `json:"content"`
			ToolCalls []model.ToolCall `json:"tool_calls,omitempty"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error,omitempty"`
}

// TestConnection tests connectivity to the OpenAI-compatible endpoint with minimal latency
func TestConnection(ctx context.Context, cfg *model.AIAgentConfig, rawAPIKey string) (string, int64, error) {
	if cfg == nil {
		return "", 0, fmt.Errorf("AI 配置不能为空")
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return "", 0, fmt.Errorf("base_url 不能为空")
	}
	if strings.TrimSpace(rawAPIKey) == "" {
		return "", 0, fmt.Errorf("api_key 不能为空")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return "", 0, fmt.Errorf("model 不能为空")
	}

	if err := ValidateBaseURL(cfg.BaseURL); err != nil {
		return "", 0, err
	}

	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"

	reqBody := OpenAIRequest{
		Model: cfg.Model,
		Messages: []OpenAIMessage{
			{Role: "user", Content: "hi"},
		},
		MaxTokens:   16,
		Temperature: 0.1,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", 0, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+rawAPIKey)

	// Apply custom headers if defined
	if strings.TrimSpace(cfg.Headers) != "" {
		var customHeaders map[string]string
		if err := json.Unmarshal([]byte(cfg.Headers), &customHeaders); err == nil {
			for k, v := range customHeaders {
				httpReq.Header.Set(k, v)
			}
		}
	}

	client := &http.Client{Timeout: 15 * time.Second}
	start := time.Now()
	resp, err := client.Do(httpReq)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return "", latency, fmt.Errorf("连接失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", latency, fmt.Errorf("读取响应失败: %w", err)
	}

	var aiResp OpenAIResponse
	if err := json.Unmarshal(respBytes, &aiResp); err != nil {
		return "", latency, fmt.Errorf("HTTP %d, 解析响应异常: %s", resp.StatusCode, string(respBytes))
	}

	if resp.StatusCode >= 400 || aiResp.Error != nil {
		errMsg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if aiResp.Error != nil && aiResp.Error.Message != "" {
			errMsg += ": " + aiResp.Error.Message
		} else {
			errMsg += ": " + string(respBytes)
		}
		// Mask any leaked API key in error message
		errMsg = strings.ReplaceAll(errMsg, rawAPIKey, "***")
		return "", latency, fmt.Errorf("%s", errMsg)
	}

	modelUsed := aiResp.Model
	if modelUsed == "" {
		modelUsed = cfg.Model
	}

	return modelUsed, latency, nil
}

// RunChatLoop runs the conversational tool-calling agent loop
func RunChatLoop(
	ctx context.Context,
	cfg *model.AIAgentConfig,
	rawAPIKey string,
	registry *SkillRegistry,
	req *model.AgentChatRequest,
) (*model.AgentChatResponse, error) {
	if cfg == nil || strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(rawAPIKey) == "" {
		return nil, fmt.Errorf("未配置 AI 接口或缺少 API Key")
	}
	if err := ValidateBaseURL(cfg.BaseURL); err != nil {
		return nil, err
	}

	// 1. Generate session and trace IDs
	sessionID := req.SessionID
	if sessionID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		sessionID = "sess_" + hex.EncodeToString(b)
	}
	tb := make([]byte, 8)
	_, _ = rand.Read(tb)
	traceID := "tr_" + hex.EncodeToString(tb)

	// 2. Build layered system prompt
	systemPrompt := BuildSystemPrompt(req.Message)
	fixedTokens := EstimateTokens(systemPrompt)

	// 3. Token budget calculation
	budget, err := CalculateBudget(cfg.ContextWindow, cfg.MaxOutputTokens, fixedTokens)
	if err != nil {
		return nil, err
	}

	// 4. Validate user input length
	if err := ValidateUserInput(req.Message, fixedTokens, cfg.ContextWindow); err != nil {
		return nil, err
	}

	// 5. Compress dialogue history if exceeding budget H
	compressedHistory := CompressHistory(req.History, budget.HistoryBudget)

	// 6. Prepare messages list for LLM
	var messages []OpenAIMessage
	messages = append(messages, OpenAIMessage{
		Role:    "system",
		Content: systemPrompt,
	})
	for _, h := range compressedHistory {
		messages = append(messages, OpenAIMessage{
			Role:       h.Role,
			Content:    h.Content,
			Name:       h.Name,
			ToolCallID: h.ToolCallID,
			ToolCalls:  h.ToolCalls,
		})
	}
	// Append current user message
	messages = append(messages, OpenAIMessage{
		Role:    "user",
		Content: req.Message,
	})

	tools := ConvertToOpenAITools(GetSkillDefinitions())
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"

	var toolProgress []model.AgentToolProgress
	totalTokensUsed := 0

	// 7. Multi-turn tool execution loop (max 6 iterations)
	httpClient := &http.Client{Timeout: 60 * time.Second}

	for iter := 0; iter < 6; iter++ {
		reqPayload := OpenAIRequest{
			Model:       cfg.Model,
			Messages:    messages,
			Tools:       tools,
			Temperature: cfg.Temperature,
			MaxTokens:   cfg.MaxOutputTokens,
		}

		bodyBytes, err := json.Marshal(reqPayload)
		if err != nil {
			return nil, fmt.Errorf("构造请求失败: %w", err)
		}

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Authorization", "Bearer "+rawAPIKey)
		if strings.TrimSpace(cfg.Headers) != "" {
			var customHeaders map[string]string
			if err := json.Unmarshal([]byte(cfg.Headers), &customHeaders); err == nil {
				for k, v := range customHeaders {
					httpReq.Header.Set(k, v)
				}
			}
		}

		resp, err := httpClient.Do(httpReq)
		if err != nil {
			return nil, fmt.Errorf("请求 AI 接口失败: %w", err)
		}

		respBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("读取 AI 响应失败: %w", err)
		}

		var aiResp OpenAIResponse
		if err := json.Unmarshal(respBytes, &aiResp); err != nil {
			return nil, fmt.Errorf("解析 AI 响应失败: %w", err)
		}

		if resp.StatusCode >= 400 || aiResp.Error != nil {
			errMsg := fmt.Sprintf("AI 接口返回错误 (HTTP %d)", resp.StatusCode)
			if aiResp.Error != nil && aiResp.Error.Message != "" {
				errMsg += ": " + aiResp.Error.Message
			}
			errMsg = strings.ReplaceAll(errMsg, rawAPIKey, "***")
			return nil, fmt.Errorf("%s", errMsg)
		}

		totalTokensUsed += aiResp.Usage.TotalTokens

		if len(aiResp.Choices) == 0 {
			return &model.AgentChatResponse{
				SessionID:    sessionID,
				TraceID:      traceID,
				Role:         "assistant",
				Content:      "AI 未返回有效内容",
				ToolProgress: toolProgress,
				TokensUsed:   totalTokensUsed,
			}, nil
		}

		choice := aiResp.Choices[0]
		assistantMsg := choice.Message

		// If no tool calls, return text response
		if len(assistantMsg.ToolCalls) == 0 {
			return &model.AgentChatResponse{
				SessionID:    sessionID,
				TraceID:      traceID,
				Role:         "assistant",
				Content:      assistantMsg.Content,
				ToolProgress: toolProgress,
				TokensUsed:   totalTokensUsed,
			}, nil
		}

		// Tool calls present
		messages = append(messages, OpenAIMessage{
			Role:      "assistant",
			Content:   assistantMsg.Content,
			ToolCalls: assistantMsg.ToolCalls,
		})

		var planOutput *model.AgentPlan
		var askOutput *model.AgentAsk

		for _, tc := range assistantMsg.ToolCalls {
			toolName := tc.Function.Name
			toolArgs := tc.Function.Arguments

			// Check interactive tools
			if toolName == "report_plan" {
				var plan model.AgentPlan
				if err := json.Unmarshal([]byte(toolArgs), &plan); err == nil {
					if plan.PlanID == "" {
						b := make([]byte, 8)
						_, _ = rand.Read(b)
						plan.PlanID = "plan_" + hex.EncodeToString(b)
					}
					planOutput = &plan
					toolProgress = append(toolProgress, model.AgentToolProgress{
						Skill:   toolName,
						Status:  "success",
						Summary: "生成配置计划",
					})
				}
				continue
			}

			if toolName == "ask_user" {
				var ask model.AgentAsk
				if err := json.Unmarshal([]byte(toolArgs), &ask); err == nil {
					askOutput = &ask
					toolProgress = append(toolProgress, model.AgentToolProgress{
						Skill:   toolName,
						Status:  "success",
						Summary: "向用户追问信息",
					})
				}
				continue
			}

			// Read-only tools execution
			tstart := time.Now()
			toolResult, err := registry.ExecuteSkill(ctx, toolName, toolArgs)
			tdur := time.Since(tstart).Milliseconds()

			var resultStr string
			if err != nil {
				resultStr = fmt.Sprintf(`{"error": %q}`, err.Error())
				toolProgress = append(toolProgress, model.AgentToolProgress{
					Skill:      toolName,
					Status:     "error",
					Summary:    err.Error(),
					DurationMS: tdur,
				})
			} else {
				rb, _ := json.Marshal(toolResult)
				resultStr = string(rb)
				toolProgress = append(toolProgress, model.AgentToolProgress{
					Skill:      toolName,
					Status:     "success",
					Summary:    fmt.Sprintf("调用成功 (%dms)", tdur),
					DurationMS: tdur,
				})
			}

			// Apply tool budget truncation (FR-05)
			resultStr = TruncateToolResult(resultStr, budget.ToolBudget)

			messages = append(messages, OpenAIMessage{
				Role:       "tool",
				Name:       toolName,
				ToolCallID: tc.ID,
				Content:    resultStr,
			})
		}

		// If a plan was reported, halt and present to user for confirmation
		if planOutput != nil {
			return &model.AgentChatResponse{
				SessionID:    sessionID,
				TraceID:      traceID,
				Role:         "assistant",
				Content:      assistantMsg.Content,
				Plan:         planOutput,
				ToolProgress: toolProgress,
				TokensUsed:   totalTokensUsed,
			}, nil
		}

		// If user was asked for clarification, halt and present question card
		if askOutput != nil {
			return &model.AgentChatResponse{
				SessionID:    sessionID,
				TraceID:      traceID,
				Role:         "assistant",
				Content:      assistantMsg.Content,
				Ask:          askOutput,
				ToolProgress: toolProgress,
				TokensUsed:   totalTokensUsed,
			}, nil
		}
	}

	return &model.AgentChatResponse{
		SessionID:    sessionID,
		TraceID:      traceID,
		Role:         "assistant",
		Content:      "配置分析已完成，但多轮工具调用达到了上限，请查看以上进展。",
		ToolProgress: toolProgress,
		TokensUsed:   totalTokensUsed,
	}, nil
}
