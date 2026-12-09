package aiagent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
	"qy-dash/internal/store"
)

// MCPHandler handles Model Context Protocol requests over HTTP / Streamable HTTP
type MCPHandler struct {
	agentRepo *store.AgentRepository
	registry  *SkillRegistry
	bgWg      sync.WaitGroup
}

func NewMCPHandler(agentRepo *store.AgentRepository, registry *SkillRegistry) *MCPHandler {
	return &MCPHandler{
		agentRepo: agentRepo,
		registry:  registry,
	}
}

// WaitBackground waits for async background updates (e.g. token last-used timestamps) to finish.
func (h *MCPHandler) WaitBackground() {
	h.bgWg.Wait()
}

// JSON-RPC 2.0 structures
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type JSONRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      any           `json:"id"`
	Result  any           `json:"result,omitempty"`
	Error   *JSONRPCError `json:"error,omitempty"`
}

type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// HandleMCPRequest handles an incoming MCP request for /mcp/{token}
func (h *MCPHandler) HandleMCPRequest(w http.ResponseWriter, r *http.Request, tokenPlain string) {
	// Enable CORS for web/local clients
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	// 1. Authenticate token
	tokenRecord, err := h.authenticateToken(tokenPlain)
	if err != nil {
		h.writeRPCError(w, nil, -32001, err.Error())
		return
	}

	// Handle SSE handshake if GET request
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		// Send initial endpoint event as per MCP SSE specification and keep stream open
		endpointURL := r.URL.Path
		fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", endpointURL)
		flusher.Flush()

		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	}

	if r.Method != http.MethodPost {
		h.writeRPCError(w, nil, -32600, "MCP 请求仅支持 POST 或 GET (SSE)")
		return
	}

	// 2. Decode JSON-RPC 2.0 request
	var req JSONRPCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.writeRPCError(w, nil, -32700, "Parse error: "+err.Error())
		return
	}

	// 3. Dispatch method
	ctx := r.Context()
	result, rpcErr := h.dispatchMethod(ctx, tokenRecord, req.Method, req.Params)
	if rpcErr != nil {
		h.writeRPCError(w, req.ID, rpcErr.Code, rpcErr.Message)
		return
	}

	h.writeRPCResult(w, req.ID, result)
}

func (h *MCPHandler) authenticateToken(tokenPlain string) (*model.AgentMCPToken, error) {
	trimmed := strings.TrimSpace(tokenPlain)
	if trimmed == "" {
		return nil, fmt.Errorf("缺少 MCP 临时访问令牌")
	}

	hash := sha256.Sum256([]byte(trimmed))
	tokenHash := hex.EncodeToString(hash[:])

	tokenRecord, err := h.agentRepo.GetMCPTokenByHash(tokenHash)
	if err != nil || tokenRecord == nil {
		return nil, fmt.Errorf("无效的 MCP 临时地址凭据")
	}

	if tokenRecord.RevokedAt != nil {
		return nil, fmt.Errorf("该 MCP 临时地址已被撤销")
	}

	if time.Now().After(tokenRecord.ExpiresAt) {
		return nil, fmt.Errorf("该 MCP 临时地址已过期，请在管理面板重新生成")
	}

	// Async update last used
	h.bgWg.Add(1)
	go func() {
		defer h.bgWg.Done()
		_ = h.agentRepo.UpdateMCPTokenLastUsed(tokenRecord.ID)
	}()

	return tokenRecord, nil
}

func (h *MCPHandler) dispatchMethod(ctx context.Context, token *model.AgentMCPToken, method string, params json.RawMessage) (any, *JSONRPCError) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": "2024-11-05",
			"serverInfo": map[string]any{
				"name":    "qy-dash-subscription-agent",
				"version": "v0.2",
			},
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
		}, nil

	case "notifications/initialized":
		return map[string]any{}, nil

	case "ping":
		return map[string]any{}, nil

	// ---- Tools ----
	case "tools/list":
		return h.handleToolsList(token)

	case "tools/call":
		return h.handleToolsCall(ctx, token, params)

	// ---- Prompts ----
	case "prompts/list":
		return h.handlePromptsList()

	case "prompts/get":
		return h.handlePromptsGet(params)

	// ---- Resources ----
	case "resources/list":
		return h.handleResourcesList()

	case "resources/read":
		return h.handleResourcesRead(params)

	// ---- Confirmations (Double Confirmation) ----
	case "confirmations/get":
		var p struct {
			ConfirmID string `json:"confirm_id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &JSONRPCError{Code: -32602, Message: "参数错误: " + err.Error()}
		}
		conf, err := h.agentRepo.GetConfirmation(p.ConfirmID)
		if err != nil || conf == nil || conf.TokenID != token.ID {
			return nil, &JSONRPCError{Code: -32004, Message: "未找到确认记录"}
		}
		return conf, nil

	default:
		return nil, &JSONRPCError{Code: -32601, Message: fmt.Sprintf("方法未找到: %s", method)}
	}
}

// handleToolsList filters tools based on token scope (FR-09.4)
func (h *MCPHandler) handleToolsList(token *model.AgentMCPToken) (any, *JSONRPCError) {
	allSkills := GetSkillDefinitions()
	var exposedTools []map[string]any

	for _, s := range allSkills {
		// Readonly scope only exposes readonly skills
		if token.Scope == "readonly" && s.Category != SkillCategoryReadOnly {
			continue
		}
		exposedTools = append(exposedTools, map[string]any{
			"name":        s.Name,
			"description": s.Description,
			"inputSchema": s.Parameters,
		})
	}

	return map[string]any{"tools": exposedTools}, nil
}

// handleToolsCall executes tool or triggers double confirmation for write operations (FR-09.5)
func (h *MCPHandler) handleToolsCall(ctx context.Context, token *model.AgentMCPToken, params json.RawMessage) (any, *JSONRPCError) {
	var callReq struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		ConfirmID string          `json:"confirm_id,omitempty"` // For write double-confirmation
	}
	if err := json.Unmarshal(params, &callReq); err != nil {
		return nil, &JSONRPCError{Code: -32602, Message: "参数错误: " + err.Error()}
	}

	// If confirm_id was not provided at top-level params, check inside arguments
	if callReq.ConfirmID == "" && len(callReq.Arguments) > 0 {
		var argCheck struct {
			ConfirmID string `json:"confirm_id"`
		}
		if err := json.Unmarshal(callReq.Arguments, &argCheck); err == nil && argCheck.ConfirmID != "" {
			callReq.ConfirmID = strings.TrimSpace(argCheck.ConfirmID)
		}
	}

	// Verify skill category
	var targetSkill *SkillDefinition
	for _, s := range GetSkillDefinitions() {
		if s.Name == callReq.Name {
			targetSkill = &s
			break
		}
	}
	if targetSkill == nil {
		return nil, &JSONRPCError{Code: -32601, Message: "未知的工具名: " + callReq.Name}
	}

	// 1. Check readonly permission
	if token.Scope == "readonly" && targetSkill.Category != SkillCategoryReadOnly {
		return nil, &JSONRPCError{
			Code:    -32003,
			Message: "当前 MCP 临时地址为只读权限 (readonly)，无法调用写入工具。请在面板签发读写权限 (readwrite) 地址。",
		}
	}

	// 2. Double Confirmation for write skills (FR-09.5)
	if targetSkill.Category == SkillCategoryWrite {
		if callReq.ConfirmID == "" {
			// Step A: Generate pending confirmation, DO NOT touch DB!
			confirmIDBytes := make([]byte, 8)
			_, _ = rand.Read(confirmIDBytes)
			confirmID := "conf_" + hex.EncodeToString(confirmIDBytes)

			frozenArgs := stripConfirmIDFromJSON(callReq.Arguments)
			digest := fmt.Sprintf("调用写工具 %s，参数: %s", callReq.Name, frozenArgs)
			conf := &model.AgentConfirmation{
				ConfirmID:  confirmID,
				TokenID:    token.ID,
				ToolName:   callReq.Name,
				PlanDigest: digest,
				PlanData:   frozenArgs,
				Status:     "pending",
				ExpiresAt:  time.Now().UTC().Add(5 * time.Minute), // 5 minutes TTL
			}

			if err := h.agentRepo.CreateConfirmation(conf); err != nil {
				return nil, &JSONRPCError{Code: -32005, Message: "创建待确认记录失败: " + err.Error()}
			}

			return map[string]any{
				"content": []map[string]any{
					{
						"type": "text",
						"text": fmt.Sprintf("【需要用户确认】为防止未授权写入，该写操作需要管理员在管理面板确认。\n确认编号: %s\n摘要: %s\n有效期: 5分钟\n管理员在面板点击批准后，请携带 confirm_id: %q 再次调用本工具（在参数中加入 confirm_id: %q）以执行写入。",
							confirmID, digest, confirmID, confirmID),
					},
				},
				"isError":              false,
				"status":               "pending_confirmation",
				"confirm_id":           confirmID,
				"confirmation_expires": conf.ExpiresAt.Format(time.RFC3339),
			}, nil
		}

		// Step B: User provided confirm_id, verify approval state, tool identity, and immutable arguments
		conf, err := h.agentRepo.GetConfirmation(callReq.ConfirmID)
		if err != nil || conf == nil {
			return nil, &JSONRPCError{Code: -32004, Message: "未找到有效的确认记录或已过期"}
		}
		if conf.TokenID != token.ID {
			return nil, &JSONRPCError{Code: -32004, Message: "确认记录与当前 MCP 令牌不匹配"}
		}
		if conf.ToolName != "" && conf.ToolName != callReq.Name {
			return nil, &JSONRPCError{Code: -32004, Message: "确认记录与当前工具不匹配，已拒绝执行"}
		}
		if !jsonEqualIgnoringConfirmID(conf.PlanData, callReq.Arguments) {
			return nil, &JSONRPCError{Code: -32004, Message: "调用参数与已批准的确认内容不一致，已拒绝执行"}
		}
		if conf.Status != "approved" {
			return nil, &JSONRPCError{
				Code:    -32004,
				Message: fmt.Sprintf("操作尚未在面板确认 (当前状态: %s)。请通知用户登录面板点选「确认」后再提交。", conf.Status),
			}
		}

		// Step C: Atomically consume confirmation to prevent replay attacks
		if err := h.agentRepo.ConsumeConfirmation(callReq.ConfirmID); err != nil {
			return nil, &JSONRPCError{Code: -32004, Message: "消费确认令牌失败（可能已被重放消费或过期）: " + err.Error()}
		}

		// Step D: Execute using the frozen approved arguments from DB (never trust mutable second-step payload)
		approvedArgs := json.RawMessage(conf.PlanData)
		if callReq.Name == "apply_plan" {
			var planReq struct {
				Plan model.AgentPlan `json:"plan"`
			}
			if err := json.Unmarshal(approvedArgs, &planReq); err != nil || len(planReq.Plan.Steps) == 0 {
				var directPlan model.AgentPlan
				if err2 := json.Unmarshal(approvedArgs, &directPlan); err2 == nil && len(directPlan.Steps) > 0 {
					planReq.Plan = directPlan
				} else if err != nil {
					return nil, &JSONRPCError{Code: -32602, Message: "Plan 参数解析失败: " + err.Error()}
				}
			}
			preview, subURL, err := h.registry.ApplyPlan(ctx, &planReq.Plan)
			if err != nil {
				return nil, &JSONRPCError{Code: -32000, Message: "执行 Plan 失败: " + err.Error()}
			}
			respText := "Plan 执行成功！"
			if subURL != "" {
				respText += fmt.Sprintf(" 订阅链接: %s", subURL)
			}
			resMap := map[string]any{
				"content": []map[string]any{
					{
						"type": "text",
						"text": respText,
					},
				},
				"status": "success",
			}
			if preview != nil {
				resMap["preview"] = preview
			}
			if subURL != "" {
				resMap["sub_url"] = subURL
			}
			return resMap, nil
		} else {
			// Standalone write tool confirmed by user: execute as an atomic 1-step plan
			step := model.AgentPlanStep{
				Seq:    1,
				Skill:  callReq.Name,
				Params: approvedArgs,
			}
			plan := model.AgentPlan{
				PlanID:  callReq.ConfirmID,
				Summary: conf.PlanDigest,
				Steps:   []model.AgentPlanStep{step},
			}
			preview, subURL, err := h.registry.ApplyPlan(ctx, &plan)
			if err != nil {
				return nil, &JSONRPCError{Code: -32000, Message: fmt.Sprintf("执行 %s 失败: %s", callReq.Name, err.Error())}
			}
			respText := fmt.Sprintf("写操作「%s」执行成功！", callReq.Name)
			if subURL != "" {
				respText += fmt.Sprintf(" 订阅链接: %s", subURL)
			}
			resMap := map[string]any{
				"content": []map[string]any{
					{
						"type": "text",
						"text": respText,
					},
				},
				"status": "success",
			}
			if preview != nil {
				resMap["preview"] = preview
			}
			if subURL != "" {
				resMap["sub_url"] = subURL
			}
			return resMap, nil
		}
	}

	// 3. Readonly skills execution
	res, err := h.registry.ExecuteSkill(ctx, callReq.Name, string(callReq.Arguments))
	if err != nil {
		return nil, &JSONRPCError{Code: -32000, Message: err.Error()}
	}

	resBytes, _ := json.Marshal(res)
	return map[string]any{
		"content": []map[string]any{
			{
				"type": "text",
				"text": string(resBytes),
			},
		},
	}, nil
}

// handlePromptsList maps L5 scenario templates to MCP prompts (FR-09.6)
func (h *MCPHandler) handlePromptsList() (any, *JSONRPCError) {
	var prompts []map[string]any
	for _, tmpl := range ScenarioTemplates {
		prompts = append(prompts, map[string]any{
			"name":        tmpl.ID,
			"description": tmpl.Title + ": " + tmpl.Description,
			"arguments": []map[string]any{
				{
					"name":        "details",
					"description": "用户的具体定制需求或描述",
					"required":    false,
				},
			},
		})
	}
	return map[string]any{"prompts": prompts}, nil
}

// handlePromptsGet returns prompt template with L1~L4 fixed prefix (FR-09.6)
func (h *MCPHandler) handlePromptsGet(params json.RawMessage) (any, *JSONRPCError) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments,omitempty"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &JSONRPCError{Code: -32602, Message: "参数错误: " + err.Error()}
	}

	var target *ScenarioTemplate
	for _, tmpl := range ScenarioTemplates {
		if tmpl.ID == p.Name || tmpl.Title == p.Name {
			target = &tmpl
			break
		}
	}
	if target == nil {
		return nil, &JSONRPCError{Code: -32601, Message: "未找到指定的 Prompt 模板: " + p.Name}
	}

	fullPrompt := SystemPromptL1 + "\n\n" + SystemPromptL2 + "\n\n" + SystemPromptL3 + "\n\n" +
		SystemPromptL4 + "\n\n【参考场景模板: " + target.Title + "】\n" + target.Example

	if details, ok := p.Arguments["details"]; ok && details != "" {
		fullPrompt += "\n\n【用户补充说明】\n" + details
	}

	return map[string]any{
		"description": target.Title,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": map[string]any{
					"type": "text",
					"text": fullPrompt,
				},
			},
		},
	}, nil
}

// handleResourcesList maps capabilities, schemas, profile to MCP resources (FR-09.6)
func (h *MCPHandler) handleResourcesList() (any, *JSONRPCError) {
	return map[string]any{
		"resources": []map[string]any{
			{
				"uri":         "qydash://capabilities",
				"name":        "订阅转换系统能力枚举",
				"description": "包含支持的格式、协议白名单、策略组类型、占位符等枚举常量",
				"mimeType":    "application/json",
			},
			{
				"uri":         "qydash://schema/profile",
				"name":        "分流方案 (SubProfile) 完整结构契约",
				"description": "分流方案、策略组定义（含正则、送中排除、测速容差等）与分流规则的完整 JSON 结构契约及编写规范",
				"mimeType":    "application/json",
			},
			{
				"uri":         "qydash://schema/rule",
				"name":        "转换规则 (ConversionRule) 字段契约",
				"description": "包含协议过滤白名单、去重模式、排序、重命名模板等规则定义结构",
				"mimeType":    "application/json",
			},
			{
				"uri":         "qydash://schema/output",
				"name":        "输出订阅 (SubscriptionOutput) 字段契约",
				"description": "输出订阅结构契约，包含格式、绑定的源、转换规则与分流方案",
				"mimeType":    "application/json",
			},
			{
				"uri":         "qydash://profile/current",
				"name":        "当前系统配置现状快照",
				"description": "订阅源、转换规则、分流方案和输出订阅的当前快照摘要（受预算控制）",
				"mimeType":    "application/json",
			},
		},
	}, nil
}

// handleResourcesRead reads resource content by URI (FR-09.6)
func (h *MCPHandler) handleResourcesRead(params json.RawMessage) (any, *JSONRPCError) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &JSONRPCError{Code: -32602, Message: "参数错误: " + err.Error()}
	}

	switch p.URI {
	case "qydash://capabilities":
		caps, _ := h.registry.getCapabilities()
		b, _ := json.MarshalIndent(caps, "", "  ")
		return map[string]any{
			"contents": []map[string]any{
				{"uri": p.URI, "mimeType": "application/json", "text": string(b)},
			},
		}, nil

	case "qydash://schema/profile":
		schemaDef := map[string]any{
			"type":        "object",
			"description": "分流方案 (SubProfile) 完整结构契约，包含声明式节点管道 (node_pipeline)、策略组定义 (ProxyGroupDef)、分流规则与外部规则集",
			"properties": map[string]any{
				"name":        "string (方案名称，必填，如「标准精简分流」)",
				"description": "string (方案描述，可选)",
				"node_pipeline": map[string]any{
					"description":        "节点级清洗、筛选、去重、重命名、排序与自建节点并入管道（可选，存在时优先于 legacy rule_ids）",
					"include_keywords":   "string (包含关键字，逗号分隔)",
					"exclude_keywords":   "string (排除关键字，逗号分隔)",
					"protocols":          "string (协议白名单，逗号分隔)",
					"filter_expired":     "boolean (剔除过期/引流占位节点)",
					"filter_invalid":     "boolean (剔除不可用节点)",
					"filter_emoji":       "boolean (过滤 Emoji)",
					"dedup_by":           "string (host_port | full_link | name)",
					"rename_template":    "string (重命名模板，如「{region} {name}」)",
					"keep_original_name": "boolean (保留原始名称)",
					"sort_by":            "string (source | name | region)",
					"max_nodes":          "integer (最大节点数，0 为不限)",
					"embed_local_nodes":  "boolean (是否自动并入本系统自建节点)",
					"dialer_proxy":       "string (前置跳板代理)",
				},
				"groups": []map[string]any{
					{
						"name":              "string (策略组名称，如「🚀 节点选择」或「🇭🇰 香港节点」，必填)",
						"type":              "string (select | url-test | fallback | load-balance | relay，必填)",
						"includes":          "[]string (显式引用的组名或内置策略 DIRECT/REJECT，首项为客户端默认选中项)",
						"filter":            "string (正则表达式筛选节点名称，例如「(?i)香港|HK」)",
						"exclude":           "string (正则表达式排除节点名称，优先级高于 filter)",
						"scope_mode":        "string (all: 所有节点, rule: 仅筛选节点, self: 仅自建节点)",
						"exclude_songzhong": "boolean (是否排除送中节点，即被 Google/YouTube 识别为中国大陆的节点)",
						"exclude_invalid":   "boolean (是否排除离线或连通性异常节点)",
						"include_fronting":  "boolean (是否包含需要前置代理 dialer-proxy/detour 的节点，默认 false)",
						"url":               "string (测速探针 URL，如 http://www.gstatic.com/generate_204)",
						"interval":          "integer (测速周期秒数，默认 300)",
						"tolerance":         "integer (测速容差毫秒数，如 50)",
					},
				},
				"rules": []string{
					"分流规则数组（按声明顺序首个命中即生效），格式：RULE-TYPE,VALUE,TARGET-GROUP",
					"常见规则类型：DOMAIN-SUFFIX, DOMAIN-KEYWORD, DOMAIN, IP-CIDR, GEOIP, GEOSITE, RULE-SET, MATCH",
					"示例：DOMAIN-SUFFIX,google.com,🔍 Google",
					"示例：GEOIP,CN,DIRECT",
					"示例：MATCH,🚀 节点选择",
				},
				"rule_providers": map[string]any{
					"description": "Clash / Mihomo 外部规则集定义字典（可选）",
					"example": map[string]any{
						"apple": map[string]any{
							"type":     "http",
							"behavior": "domain",
							"url":      "https://raw.githubusercontent.com/.../apple.yaml",
							"path":     "./ruleset/apple.yaml",
							"interval": 86400,
						},
					},
				},
			},
			"recommendations": []string{
				"1. 策略组最顶层通常包含一个手动选择组（如「🚀 节点选择」），作为总出口与用户首选",
				"2. 分流规则最后一条必须为兜底规则 MATCH（例如 MATCH,🚀 节点选择）",
				"3. 本地私有IP必须直连，置于规则前列（例如 IP-CIDR,192.168.0.0/16,DIRECT,no-resolve 等）",
				"4. 国内域名和 IP 直连（例如 GEOSITE,cn,DIRECT 及 GEOIP,CN,DIRECT）",
				"5. AI 服务建议设立独立策略组（如「🤖 AI服务」），并开启送中排除（exclude_songzhong: true）",
			},
			"tips": []string{
				"使用 inspect_profile(profile_id) 可获取系统已有方案的全部策略组配置与完整规则列表",
				"使用 update_profile(id, ...) 可对已有方案就地修改，无需新建多余配置",
				"使用 preview_config(output_id) 可实时检查最终渲染出的客户端完整配置",
			},
		}
		b, _ := json.MarshalIndent(schemaDef, "", "  ")
		return map[string]any{
			"contents": []map[string]any{
				{"uri": p.URI, "mimeType": "application/json", "text": string(b)},
			},
		}, nil

	case "qydash://schema/rule":
		schemaDef := map[string]any{
			"type":        "object",
			"description": "转换规则 (ConversionRule) 兼容字段契约（新方案已统一收敛至 SubProfile.node_pipeline）",
			"properties": map[string]any{
				"name":             "string (规则名称，必填)",
				"include_keywords": "string (包含关键字，逗号分隔)",
				"exclude_keywords": "string (排除关键字，逗号分隔，如「剩余流量,官网,到期,过期」)",
				"protocols":        "string (协议白名单，逗号分隔，如「vless,vmess,trojan,ss,hysteria2」)",
				"filter_expired":   "boolean (是否过滤过期/引流节点，默认 true)",
				"filter_invalid":   "boolean (是否过滤不可用节点)",
				"rename_template":  "string (重命名模板，如「{region} {name}」或「{protocol} {index}」)",
				"dedup_by":         "string (去重模式：host_port | full_link | name)",
				"sort_by":          "string (排序模式：source | name | region)",
			},
		}
		b, _ := json.MarshalIndent(schemaDef, "", "  ")
		return map[string]any{
			"contents": []map[string]any{
				{"uri": p.URI, "mimeType": "application/json", "text": string(b)},
			},
		}, nil

	case "qydash://schema/output":
		schemaDef := map[string]any{
			"type":        "object",
			"description": "输出订阅 (SubscriptionOutput) 字段结构定义",
			"properties": map[string]any{
				"id":         "string (输出订阅唯一ID，更新时必填)",
				"name":       "string (输出订阅名称，必填)",
				"format":     "string (渲染格式：clash | clash_meta | singbox | shoes | v2ray)",
				"source_ids": "[]string (关联的订阅源 ID 列表)",
				"rule_ids":   "[]string (关联的转换规则 ID 列表)",
				"profile_id": "string (关联的分流方案 ID)",
				"enabled":    "boolean (是否启用)",
				"sub_url":    "string (客户端订阅路径，如 /sub/{token})",
			},
			"tips": []string{
				"使用 inspect_output(output_id) 可查看完整详情及当前订阅链接 sub_url",
				"使用 update_output(id, ...) 可修改已有输出订阅的关联绑定",
			},
		}
		b, _ := json.MarshalIndent(schemaDef, "", "  ")
		return map[string]any{
			"contents": []map[string]any{
				{"uri": p.URI, "mimeType": "application/json", "text": string(b)},
			},
		}, nil

	case "qydash://profile/current":
		sources, _ := h.registry.listSources()
		rules, _ := h.registry.listRules()
		profiles, _ := h.registry.listProfiles()
		outputs, _ := h.registry.listOutputs()

		snapshot := map[string]any{
			"sources":  sources,
			"rules":    rules,
			"profiles": profiles,
			"outputs":  outputs,
			"hint":     "本资源为当前配置的结构摘要。若需获取某个分流方案的全部具体策略组定义与完整分流规则，请调用 inspect_profile(profile_id)；若需获取输出订阅的完整详情与订阅链接，请调用 inspect_output(output_id)。",
		}
		b, _ := json.MarshalIndent(snapshot, "", "  ")
		return map[string]any{
			"contents": []map[string]any{
				{"uri": p.URI, "mimeType": "application/json", "text": string(b)},
			},
		}, nil

	default:
		return nil, &JSONRPCError{Code: -32002, Message: "未找到资源 URI: " + p.URI}
	}
}

func (h *MCPHandler) writeRPCResult(w http.ResponseWriter, id any, result any) {
	w.Header().Set("Content-Type", "application/json")
	resp := JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *MCPHandler) writeRPCError(w http.ResponseWriter, id any, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	resp := JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &JSONRPCError{
			Code:    code,
			Message: msg,
		},
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func stripConfirmIDFromJSON(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "{}"
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return trimmed
	}
	delete(obj, "confirm_id")
	b, err := json.Marshal(obj)
	if err != nil {
		return trimmed
	}
	return string(b)
}

func jsonEqualIgnoringConfirmID(saved string, incoming json.RawMessage) bool {
	normA, errA := normalizeJSONWithoutConfirmID([]byte(saved))
	normB, errB := normalizeJSONWithoutConfirmID(incoming)
	if errA != nil || errB != nil {
		return strings.TrimSpace(saved) == strings.TrimSpace(string(incoming))
	}
	return reflect.DeepEqual(normA, normB)
}

func normalizeJSONWithoutConfirmID(raw []byte) (any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return nil, err
	}
	if m, ok := v.(map[string]any); ok {
		delete(m, "confirm_id")
		return m, nil
	}
	return v, nil
}
