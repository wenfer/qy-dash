package aiagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"qy-dash/internal/config"
	"qy-dash/internal/model"
	"qy-dash/internal/store"
	"qy-dash/internal/subscriber"
)

// SkillCategory defines the type of skill
type SkillCategory string

const (
	SkillCategoryReadOnly    SkillCategory = "readonly"
	SkillCategoryWrite       SkillCategory = "write"
	SkillCategoryInteractive SkillCategory = "interactive"
)

// SkillDefinition describes a function-calling tool
type SkillDefinition struct {
	Name        string        `json:"name"`
	Category    SkillCategory `json:"category"`
	Description string        `json:"description"`
	Parameters  any           `json:"parameters"`
}

// SkillRegistry executes skills against the system's repositories and manager
type SkillRegistry struct {
	subManager    *subscriber.Manager
	sourceRepo    *store.SubscriptionSourceRepo
	ruleRepo      *store.ConversionRuleRepo
	profileRepo   *store.SubProfileRepo
	outputRepo    *store.SubscriptionOutputRepo
	cryptoService *config.CryptoService
}

func NewSkillRegistry(
	subManager *subscriber.Manager,
	sourceRepo *store.SubscriptionSourceRepo,
	ruleRepo *store.ConversionRuleRepo,
	profileRepo *store.SubProfileRepo,
	outputRepo *store.SubscriptionOutputRepo,
	cryptoService *config.CryptoService,
) *SkillRegistry {
	return &SkillRegistry{
		subManager:    subManager,
		sourceRepo:    sourceRepo,
		ruleRepo:      ruleRepo,
		profileRepo:   profileRepo,
		outputRepo:    outputRepo,
		cryptoService: cryptoService,
	}
}

// ProxyGroupDef parameter schema for AI tools
var proxyGroupParamSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"name": map[string]any{
			"type":        "string",
			"description": "策略组名称，如「🚀 节点选择」或「🇭🇰 香港节点」",
		},
		"type": map[string]any{
			"type":        "string",
			"enum":        []string{"select", "url-test", "fallback", "load-balance", "relay"},
			"description": "策略组类型：select(手动单选), url-test(自动优选延迟最低), fallback(故障转移), load-balance(负载均衡), relay(链式中继)",
		},
		"includes": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "显式包含的组名或内置策略(DIRECT/REJECT)。首项为客户端默认选中项",
		},
		"filter": map[string]any{
			"type":        "string",
			"description": "正则筛选节点名称，例如「(?i)香港|HK」",
		},
		"exclude": map[string]any{
			"type":        "string",
			"description": "正则排除节点名称（优先级高于 filter）",
		},
		"scope_mode": map[string]any{
			"type":        "string",
			"enum":        []string{"all", "rule", "self"},
			"description": "节点作用域：all(全量节点), rule(仅按条件筛选), self(仅自建节点)",
		},
		"exclude_songzhong": map[string]any{
			"type":        "boolean",
			"description": "是否排除送中节点（被 Google/YouTube 识别为中国大陆的节点）",
		},
		"exclude_invalid": map[string]any{
			"type":        "boolean",
			"description": "是否排除离线或连通性异常节点",
		},
		"include_fronting": map[string]any{
			"type":        "boolean",
			"description": "是否包含需要前置代理（dialer-proxy/detour）才能连通的节点（默认 false 不包含）",
		},
		"url": map[string]any{
			"type":        "string",
			"description": "测速探针 URL（url-test/fallback 有效），如 http://www.gstatic.com/generate_204",
		},
		"interval": map[string]any{
			"type":        "integer",
			"description": "测速周期（秒），默认 300",
		},
		"tolerance": map[string]any{
			"type":        "integer",
			"description": "测速容差（毫秒），如 50",
		},
	},
	"required": []string{"name", "type"},
}

var profileRulesParamSchema = map[string]any{
	"type":        "array",
	"description": "分流规则列表（按声明顺序匹配，首个命中即生效）。支持格式：DOMAIN-SUFFIX/DOMAIN-KEYWORD/IP-CIDR/GEOIP/GEOSITE/RULE-SET/MATCH。例如：[\"DOMAIN-SUFFIX,google.com,🔍 Google\", \"MATCH,🚀 节点选择\"]",
	"items":       map[string]any{"type": "string"},
}

var confirmIDParamProp = map[string]any{
	"type":        "string",
	"description": "管理面板审核通过后的确认编号（首次调用留空以发起确认；管理员在面板批准后，携带此 ID 再次调用以完成写入）",
}

// GetSkillDefinitions returns the 15 built-in skills with OpenAI function-calling schema
func GetSkillDefinitions() []SkillDefinition {
	return []SkillDefinition{
		{
			Name:        "get_capabilities",
			Category:    SkillCategoryReadOnly,
			Description: "获取系统订阅转换的所有能力枚举：支持的输出格式、协议白名单、策略组类型、范围模式、占位符、去重与排序模式",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "list_sources",
			Category:    SkillCategoryReadOnly,
			Description: "获取系统当前已配置的订阅源列表摘要（包含源ID、名称、类型、格式、节点数、启用状态、拉取状态）",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "inspect_source",
			Category:    SkillCategoryReadOnly,
			Description: "获取指定订阅源的节点统计摘要：总节点数、存活数、协议分布、地区分布以及前若干个样本节点摘要（严禁且不返回完整节点数据）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source_id": map[string]any{
						"type":        "string",
						"description": "订阅源 ID",
					},
					"sample_limit": map[string]any{
						"type":        "integer",
						"description": "样本节点最大返回数量（默认20，上限50）",
					},
				},
				"required": []string{"source_id"},
			},
		},
		{
			Name:        "list_rules",
			Category:    SkillCategoryReadOnly,
			Description: "获取系统当前已配置的转换规则列表（过滤关键字、协议白名单、去重方式、排序方式、重命名模板等）",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "list_profiles",
			Category:    SkillCategoryReadOnly,
			Description: "获取系统当前已配置的分流规则方案列表摘要（包含方案ID、名称、策略组数量与名称、分流规则条数）",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "inspect_profile",
			Category:    SkillCategoryReadOnly,
			Description: "查看指定分流方案的完整配置详情（包含所有策略组定义、过滤正则、包含成员、容差参数以及全部具体分流规则列表）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"profile_id": map[string]any{
						"type":        "string",
						"description": "分流方案 ID 或名称（可从 list_profiles 获取）",
					},
				},
				"required": []string{"profile_id"},
			},
		},
		{
			Name:        "list_outputs",
			Category:    SkillCategoryReadOnly,
			Description: "获取系统当前已配置的输出订阅列表（名称、格式、关联源ID、关联规则ID、关联分流方案ID、订阅链接）",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "inspect_output",
			Category:    SkillCategoryReadOnly,
			Description: "查看指定输出订阅的完整详情（包含完整订阅链接 sub_url、格式、绑定的源、绑定的规则集与分流方案等）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"output_id": map[string]any{
						"type":        "string",
						"description": "输出订阅 ID 或名称（可从 list_outputs 获取）",
					},
				},
				"required": []string{"output_id"},
			},
		},
		{
			Name:        "preview_config",
			Category:    SkillCategoryReadOnly,
			Description: "对候选配置生成实时预览（不落库、不修改数据库），返回有效节点数、策略组结构、协议分布与警告信息",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"output_id": map[string]any{
						"type":        "string",
						"description": "已有输出订阅 ID（若预览已有输出则填写）",
					},
					"candidate_output": map[string]any{
						"type":        "object",
						"description": "候选输出订阅配置对象（若预览新配置则填写）",
					},
					"candidate_rules": map[string]any{
						"type":        "array",
						"description": "候选转换规则列表",
						"items":       map[string]any{"type": "object"},
					},
					"candidate_profile": map[string]any{
						"type":        "object",
						"description": "候选分流方案对象",
					},
					"format": map[string]any{
						"type":        "string",
						"description": "渲染格式 (clash, clash_meta, singbox, shoes, v2ray)",
					},
				},
			},
		},
		{
			Name:        "create_source",
			Category:    SkillCategoryWrite,
			Description: "创建新的订阅源（写操作，可直接调用或通过 Plan 提交，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"name": map[string]any{
						"type":        "string",
						"description": "订阅源名称",
					},
					"url": map[string]any{
						"type":        "string",
						"description": "远端订阅链接 URL",
					},
					"format": map[string]any{
						"type":        "string",
						"description": "上游格式 (auto, clash, singbox, v2ray)",
					},
					"prefix": map[string]any{
						"type":        "string",
						"description": "节点名称前缀（可选）",
					},
				},
				"required": []string{"name", "url"},
			},
		},
		{
			Name:        "create_rule",
			Category:    SkillCategoryWrite,
			Description: "创建新的转换规则（写操作，可直接调用或通过 Plan 提交，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"name": map[string]any{
						"type":        "string",
						"description": "规则名称",
					},
					"include_keywords": map[string]any{
						"type":        "string",
						"description": "包含关键字（逗号分隔）",
					},
					"exclude_keywords": map[string]any{
						"type":        "string",
						"description": "排除关键字（逗号分隔）",
					},
					"protocols": map[string]any{
						"type":        "string",
						"description": "协议白名单（逗号分隔，如 vless,vmess,trojan,ss,hysteria2）",
					},
					"filter_expired": map[string]any{
						"type":        "boolean",
						"description": "是否过滤过期/引流节点（默认 true）",
					},
					"rename_template": map[string]any{
						"type":        "string",
						"description": "重命名模板，如 {region} {index}",
					},
					"dedup_by": map[string]any{
						"type":        "string",
						"description": "去重模式 (host_port, full_link, name)",
					},
					"sort_by": map[string]any{
						"type":        "string",
						"description": "排序方式 (source, name, region)",
					},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "create_profile",
			Category:    SkillCategoryWrite,
			Description: "创建新的分流方案/策略组（写操作，可直接调用或通过 Plan 提交，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"name": map[string]any{
						"type":        "string",
						"description": "方案名称",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "方案描述",
					},
					"groups": map[string]any{
						"type":        "array",
						"description": "策略组定义列表",
						"items":       proxyGroupParamSchema,
					},
					"rules": profileRulesParamSchema,
				},
				"required": []string{"name", "groups"},
			},
		},
		{
			Name:        "update_profile",
			Category:    SkillCategoryWrite,
			Description: "修改已有分流方案（写操作，可直接调用或通过 Plan 提交，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"id": map[string]any{
						"type":        "string",
						"description": "待修改的分流方案 ID 或现有名称",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "方案新名称（可选）",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "方案描述（可选）",
					},
					"groups": map[string]any{
						"type":        "array",
						"description": "更新后的策略组定义列表",
						"items":       proxyGroupParamSchema,
					},
					"rules": profileRulesParamSchema,
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "create_output",
			Category:    SkillCategoryWrite,
			Description: "创建新的输出订阅（写操作，可直接调用或通过 Plan 提交，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"name": map[string]any{
						"type":        "string",
						"description": "输出订阅名称",
					},
					"format": map[string]any{
						"type":        "string",
						"description": "渲染格式 (clash, clash_meta, singbox, shoes, v2ray)",
					},
					"source_ids": map[string]any{
						"type":        "array",
						"description": "关联的订阅源 ID 列表",
						"items":       map[string]any{"type": "string"},
					},
					"rule_ids": map[string]any{
						"type":        "array",
						"description": "关联的转换规则 ID 列表",
						"items":       map[string]any{"type": "string"},
					},
					"profile_id": map[string]any{
						"type":        "string",
						"description": "关联的分流方案 ID",
					},
				},
				"required": []string{"name", "format", "source_ids"},
			},
		},
		{
			Name:        "update_output",
			Category:    SkillCategoryWrite,
			Description: "修改已有输出订阅的关联配置（写操作，可更改绑定的分流方案 profile_id、规则 rule_ids、源 source_ids 等，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"id": map[string]any{
						"type":        "string",
						"description": "待修改的输出订阅 ID 或名称",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "输出订阅新名称（可选）",
					},
					"format": map[string]any{
						"type":        "string",
						"description": "输出格式 (clash, clash_meta, singbox, shoes, v2ray)",
					},
					"profile_id": map[string]any{
						"type":        "string",
						"description": "关联的新分流方案 ID（传空串解除绑定）",
					},
					"rule_ids": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "关联的转换规则 ID 列表",
					},
					"source_ids": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "关联的订阅源 ID 列表",
					},
					"enabled": map[string]any{
						"type":        "boolean",
						"description": "是否启用",
					},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "apply_plan",
			Category:    SkillCategoryWrite,
			Description: "原子执行完整的配置计划（写操作，必须经过全量校验，任一步骤失败则整体回滚，需管理员在面板确认）",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"confirm_id": confirmIDParamProp,
					"plan": map[string]any{
						"type":        "object",
						"description": "完整的 AgentPlan 对象",
					},
				},
				"required": []string{"plan"},
			},
		},
		{
			Name:        "ask_user",
			Category:    SkillCategoryInteractive,
			Description: "向用户追问缺失的关键信息（如缺少订阅源、未明确客户端格式等），提供结构化快捷选项",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": map[string]any{
						"type":        "string",
						"description": "提问内容",
					},
					"param_key": map[string]any{
						"type":        "string",
						"description": "待补充的关键参数名 (如 source_id, format)",
					},
					"options": map[string]any{
						"type":        "array",
						"description": "供用户快速点击的选项列表",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"label":       map[string]any{"type": "string"},
								"value":       map[string]any{"type": "string"},
								"description": map[string]any{"type": "string"},
							},
							"required": []string{"label", "value"},
						},
					},
					"allow_custom": map[string]any{
						"type":        "boolean",
						"description": "是否允许用户输入自定义内容",
					},
				},
				"required": []string{"question", "param_key"},
			},
		},
		{
			Name:        "report_plan",
			Category:    SkillCategoryInteractive,
			Description: "向用户输出结构化的配置变更计划（Plan）。写操作必须通过输出 Plan 展示给用户，由用户确认后执行",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"summary": map[string]any{
						"type":        "string",
						"description": "用一句话说明将要做什么",
					},
					"steps": map[string]any{
						"type":        "array",
						"description": "按依赖顺序排列的配置步骤",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"seq":        map[string]any{"type": "integer"},
								"skill":      map[string]any{"type": "string"},
								"params":     map[string]any{"type": "object"},
								"reason":     map[string]any{"type": "string"},
								"impact":     map[string]any{"type": "string", "enum": []string{"new", "update"}},
								"reversible": map[string]any{"type": "boolean"},
							},
							"required": []string{"seq", "skill", "params", "reason", "impact", "reversible"},
						},
					},
					"warnings": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "注意事项或潜在风险",
					},
					"missing_info": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "若仍有缺失信息则列出，非空时不可直接执行",
					},
				},
				"required": []string{"summary", "steps"},
			},
		},
		{
			Name:        "validate_config",
			Category:    SkillCategoryReadOnly,
			Description: "校验配置对象（分流方案或转换规则）的合法性，不写入数据库",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"profile": map[string]any{
						"type":        "object",
						"description": "分流方案对象",
					},
					"rule": map[string]any{
						"type":        "object",
						"description": "转换规则对象",
					},
				},
			},
		},
	}
}

// ConvertToOpenAITools converts skill definitions to OpenAI tool format
func ConvertToOpenAITools(skills []SkillDefinition) []map[string]any {
	var tools []map[string]any
	for _, s := range skills {
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        s.Name,
				"description": s.Description,
				"parameters":  s.Parameters,
			},
		})
	}
	return tools
}

// ExecuteSkill invokes the requested skill
func (r *SkillRegistry) ExecuteSkill(ctx context.Context, name string, argsJSON string) (any, error) {
	switch name {
	case "get_capabilities":
		return r.getCapabilities()
	case "list_sources":
		return r.listSources()
	case "inspect_source":
		var args struct {
			SourceID    string `json:"source_id"`
			SampleLimit int    `json:"sample_limit"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		return r.inspectSource(ctx, args.SourceID, args.SampleLimit)
	case "list_rules":
		return r.listRules()
	case "list_profiles":
		return r.listProfiles()
	case "list_outputs":
		return r.listOutputs()
	case "preview_config":
		var args struct {
			OutputID         string                    `json:"output_id"`
			CandidateOutput  *model.SubscriptionOutput `json:"candidate_output"`
			CandidateRules   []*model.ConversionRule   `json:"candidate_rules"`
			CandidateProfile *model.SubProfile         `json:"candidate_profile"`
			Format           string                    `json:"format"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		return r.previewConfig(ctx, args.OutputID, args.CandidateOutput, args.CandidateRules, args.CandidateProfile, model.SubOutputFormat(args.Format))
	case "validate_config":
		var args struct {
			Profile *model.SubProfile     `json:"profile"`
			Rule    *model.ConversionRule `json:"rule"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		return r.validateConfig(args.Profile, args.Rule)
	case "inspect_profile":
		var args struct {
			ProfileID string `json:"profile_id"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		return r.inspectProfile(args.ProfileID)
	case "inspect_output":
		var args struct {
			OutputID string `json:"output_id"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		return r.inspectOutput(args.OutputID)
	case "create_source", "create_rule", "create_profile", "update_profile", "create_output", "update_output", "apply_plan":
		// Direct calls to write skills without user plan confirmation must be rejected
		return nil, fmt.Errorf("写操作「%s」必须包含在配置计划(Plan)中，由用户确认后方可执行", name)
	case "ask_user":
		var ask model.AgentAsk
		if err := json.Unmarshal([]byte(argsJSON), &ask); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		return ask, nil
	case "report_plan":
		var plan model.AgentPlan
		if err := json.Unmarshal([]byte(argsJSON), &plan); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
		if plan.PlanID == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			plan.PlanID = "plan_" + hex.EncodeToString(b)
		}
		return plan, nil
	default:
		return nil, fmt.Errorf("未知的工具名: %s", name)
	}
}

// S-01: get_capabilities
func (r *SkillRegistry) getCapabilities() (any, error) {
	return map[string]any{
		"output_formats": []string{
			string(model.OutputFormatClash),
			string(model.OutputFormatClashMeta),
			string(model.OutputFormatSingbox),
			string(model.OutputFormatShoes),
			string(model.OutputFormatV2ray),
		},
		"source_formats": []string{
			string(model.SubFormatAuto),
			string(model.SubFormatClash),
			string(model.SubFormatSingbox),
			string(model.SubFormatV2ray),
		},
		"supported_protocols": []string{
			"vless", "vmess", "trojan", "ss", "shadowsocks", "socks5", "http",
			"hysteria2", "tuic", "anytls", "wireguard",
		},
		"proxy_group_types": []string{
			string(model.GroupTypeSelect),
			string(model.GroupTypeURLTest),
			string(model.GroupTypeFallback),
			string(model.GroupTypeLoadBalance),
			string(model.GroupTypeRelay),
		},
		"scope_modes": []string{"all", "rule", "self"},
		"dedup_modes": []string{
			string(model.DedupByHostPort),
			string(model.DedupByFullLink),
			string(model.DedupByName),
		},
		"sort_modes": []string{
			string(model.SortBySource),
			string(model.SortByName),
			string(model.SortByRegion),
		},
		"rename_placeholders": []string{
			"{name}", "{protocol}", "{host}", "{port}", "{source}", "{index}", "{region}",
		},
		"rule_types": []string{
			"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "GEOIP", "IP-CIDR", "IP-CIDR6",
			"RULE-SET", "MATCH",
		},
	}, nil
}

// S-02: list_sources
func (r *SkillRegistry) listSources() (any, error) {
	if r.sourceRepo == nil {
		return []any{}, nil
	}
	sources, err := r.sourceRepo.List()
	if err != nil {
		return nil, err
	}
	type sourceSummary struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Prefix     string `json:"prefix,omitempty"`
		Format     string `json:"format"`
		Enabled    bool   `json:"enabled"`
		NodeCount  int    `json:"node_count"`
		LastStatus string `json:"last_status"`
		LastError  string `json:"last_error,omitempty"`
	}
	var res []sourceSummary
	for _, s := range sources {
		res = append(res, sourceSummary{
			ID:         s.ID,
			Name:       s.Name,
			Prefix:     s.Prefix,
			Format:     string(s.Format),
			Enabled:    s.Enabled,
			NodeCount:  s.NodeCount,
			LastStatus: string(s.LastStatus),
			LastError:  s.LastError,
		})
	}
	return res, nil
}

// S-03: inspect_source (Summaries only, max 50 samples)
func (r *SkillRegistry) inspectSource(ctx context.Context, sourceID string, sampleLimit int) (any, error) {
	if r.subManager == nil {
		return nil, fmt.Errorf("订阅管理器不可用")
	}
	if sampleLimit <= 0 {
		sampleLimit = 20
	}
	if sampleLimit > 50 {
		sampleLimit = 50
	}

	srcPreview := r.subManager.PreviewSource(ctx, sourceID)
	if srcPreview == nil {
		return nil, fmt.Errorf("获取订阅源节点失败")
	}
	if srcPreview.Error != "" {
		return nil, fmt.Errorf("源解析失败: %s", srcPreview.Error)
	}

	// Compute summaries
	type sampleNode struct {
		Name      string `json:"name"`
		Protocol  string `json:"protocol"`
		Host      string `json:"host"`
		Port      int    `json:"port"`
		IsAlive   bool   `json:"is_alive"`
		LatencyMs int    `json:"latency_ms,omitempty"`
	}

	var samples []sampleNode
	regionBreakdown := make(map[string]int)
	aliveCount := 0

	for i, n := range srcPreview.Samples {
		if n.IsAlive {
			aliveCount++
		}
		// Extract simple region heuristics from name
		region := detectRegionFromName(n.Name)
		regionBreakdown[region]++

		if i < sampleLimit {
			samples = append(samples, sampleNode{
				Name:      n.Name,
				Protocol:  n.Protocol,
				Host:      n.Host,
				Port:      n.Port,
				IsAlive:   n.IsAlive,
				LatencyMs: int(n.LatencyMs),
			})
		}
	}

	return map[string]any{
		"source_id":          sourceID,
		"total_nodes":        srcPreview.NodeCount,
		"alive_nodes":        aliveCount,
		"protocol_breakdown": srcPreview.ProtocolBreakdown,
		"region_breakdown":   regionBreakdown,
		"sample_count":       len(samples),
		"samples":            samples,
		"truncated":          srcPreview.NodeCount > sampleLimit,
	}, nil
}

// S-04: list_rules
func (r *SkillRegistry) listRules() (any, error) {
	if r.ruleRepo == nil {
		return []any{}, nil
	}
	rules, err := r.ruleRepo.List()
	if err != nil {
		return nil, err
	}
	type ruleSummary struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		IncludeKeywords string `json:"include_keywords,omitempty"`
		ExcludeKeywords string `json:"exclude_keywords,omitempty"`
		Protocols       string `json:"protocols,omitempty"`
		FilterExpired   bool   `json:"filter_expired"`
		RenameTemplate  string `json:"rename_template,omitempty"`
		DedupBy         string `json:"dedup_by"`
		SortBy          string `json:"sort_by"`
	}
	var res []ruleSummary
	for _, rule := range rules {
		res = append(res, ruleSummary{
			ID:              rule.ID,
			Name:            rule.Name,
			IncludeKeywords: rule.IncludeKeywords,
			ExcludeKeywords: rule.ExcludeKeywords,
			Protocols:       rule.Protocols,
			FilterExpired:   rule.FilterExpired,
			RenameTemplate:  rule.RenameTemplate,
			DedupBy:         string(rule.DedupBy),
			SortBy:          string(rule.SortBy),
		})
	}
	return res, nil
}

// S-05: list_profiles
func (r *SkillRegistry) listProfiles() (any, error) {
	if r.profileRepo == nil {
		return []any{}, nil
	}
	profiles, err := r.profileRepo.List()
	if err != nil {
		return nil, err
	}
	type profileSummary struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Description string   `json:"description,omitempty"`
		GroupCount  int      `json:"group_count"`
		GroupNames  []string `json:"group_names"`
		RuleCount   int      `json:"rule_count"`
	}
	var res []profileSummary
	for _, p := range profiles {
		var gNames []string
		for _, g := range p.Groups {
			gNames = append(gNames, g.Name)
		}
		res = append(res, profileSummary{
			ID:          p.ID,
			Name:        p.Name,
			Description: p.Description,
			GroupCount:  len(p.Groups),
			GroupNames:  gNames,
			RuleCount:   len(p.Rules),
		})
	}
	return res, nil
}

// inspectProfile returns full profile detail (groups with filters and complete rules)
func (r *SkillRegistry) inspectProfile(profileID string) (any, error) {
	if r.profileRepo == nil {
		return nil, fmt.Errorf("分流方案存储库未初始化")
	}
	trimmed := strings.TrimSpace(profileID)
	if trimmed == "" {
		return nil, fmt.Errorf("必须提供 profile_id")
	}
	p, err := r.profileRepo.GetByID(trimmed)
	if err != nil || p == nil {
		profiles, _ := r.profileRepo.List()
		for _, item := range profiles {
			if item.Name == trimmed {
				p = item
				break
			}
		}
	}
	if p == nil {
		return nil, fmt.Errorf("未找到指定分流方案: %s", profileID)
	}
	return p, nil
}

// S-06: list_outputs
func (r *SkillRegistry) listOutputs() (any, error) {
	if r.outputRepo == nil {
		return []any{}, nil
	}
	outputs, err := r.outputRepo.List()
	if err != nil {
		return nil, err
	}
	type outputSummary struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Format    string   `json:"format"`
		Enabled   bool     `json:"enabled"`
		SubURL    string   `json:"sub_url,omitempty"`
		SourceIDs []string `json:"source_ids"`
		RuleIDs   []string `json:"rule_ids"`
		ProfileID string   `json:"profile_id"`
		HitCount  int      `json:"hit_count"`
	}
	var res []outputSummary
	for _, out := range outputs {
		subURL := out.SubURL
		if subURL == "" && out.Token != "" {
			subURL = "/sub/" + out.Token
		}
		res = append(res, outputSummary{
			ID:        out.ID,
			Name:      out.Name,
			Format:    string(out.Format),
			Enabled:   out.Enabled,
			SubURL:    subURL,
			SourceIDs: out.SourceIDs,
			RuleIDs:   out.RuleIDs,
			ProfileID: out.ProfileID,
			HitCount:  out.HitCount,
		})
	}
	return res, nil
}

// inspectOutput returns full output subscription detail
func (r *SkillRegistry) inspectOutput(outputID string) (any, error) {
	if r.outputRepo == nil {
		return nil, fmt.Errorf("输出订阅存储库未初始化")
	}
	trimmed := strings.TrimSpace(outputID)
	if trimmed == "" {
		return nil, fmt.Errorf("必须提供 output_id")
	}
	out, err := r.outputRepo.GetByID(trimmed)
	if err != nil || out == nil {
		outputs, _ := r.outputRepo.List()
		for _, item := range outputs {
			if item.Name == trimmed {
				out = item
				break
			}
		}
	}
	if out == nil {
		return nil, fmt.Errorf("未找到指定输出订阅: %s", outputID)
	}
	if out.SubURL == "" && out.Token != "" {
		out.SubURL = "/sub/" + out.Token
	}
	return out, nil
}

// S-07: preview_config
func (r *SkillRegistry) previewConfig(
	ctx context.Context,
	outputID string,
	candOut *model.SubscriptionOutput,
	candRules []*model.ConversionRule,
	candProfile *model.SubProfile,
	format model.SubOutputFormat,
) (any, error) {
	if r.subManager == nil {
		return nil, fmt.Errorf("订阅管理器未初始化")
	}

	// Guard with timeout to prevent hanging indefinitely on slow remote upstreams
	previewCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var preview *model.OutputPreview
	if outputID != "" {
		preview = r.subManager.PreviewOutput(previewCtx, outputID, format)
	} else if candOut != nil {
		preview = r.subManager.PreviewCandidate(previewCtx, candOut, candRules, candProfile, format)
	} else {
		return nil, fmt.Errorf("必须提供 output_id 或 candidate_output")
	}

	if preview == nil {
		return nil, fmt.Errorf("预览生成失败")
	}

	// Filter out long node list, retain summary only for LLM context
	type previewSummary struct {
		OK                bool           `json:"ok"`
		NodeCount         int            `json:"node_count"`
		Format            string         `json:"format"`
		ProtocolBreakdown map[string]int `json:"protocol_breakdown"`
		Warnings          []string       `json:"warnings,omitempty"`
		Error             string         `json:"error,omitempty"`
		ElapsedMS         int64          `json:"elapsed_ms"`
	}

	return previewSummary{
		OK:                preview.OK,
		NodeCount:         preview.NodeCount,
		Format:            preview.Format,
		ProtocolBreakdown: preview.ProtocolBreakdown,
		Warnings:          preview.Warnings,
		Error:             preview.Error,
		ElapsedMS:         preview.ElapsedMS,
	}, nil
}

// S-15: validate_config
func (r *SkillRegistry) validateConfig(p *model.SubProfile, rule *model.ConversionRule) (any, error) {
	var warnings []string
	if p != nil {
		w, err := subscriber.ValidateProfile(p)
		if err != nil {
			return map[string]any{"valid": false, "error": err.Error()}, nil
		}
		warnings = append(warnings, w...)
	}
	if rule != nil {
		if strings.TrimSpace(rule.Name) == "" {
			return map[string]any{"valid": false, "error": "规则名称不能为空"}, nil
		}
		if err := subscriber.ValidateRenameTemplate(rule.RenameTemplate); err != nil {
			return map[string]any{"valid": false, "error": err.Error()}, nil
		}
	}
	return map[string]any{"valid": true, "warnings": warnings}, nil
}

// ApplyPlan atomically validates and executes all steps in a confirmed plan
func (r *SkillRegistry) ApplyPlan(ctx context.Context, plan *model.AgentPlan) (*model.OutputPreview, string, error) {
	if plan == nil || len(plan.Steps) == 0 {
		return nil, "", fmt.Errorf("计划为空，无法执行")
	}

	// Pre-validation: ensure all steps are valid before making any changes
	for _, step := range plan.Steps {
		if step.Cancelled {
			continue
		}
		switch step.Skill {
		case "create_source":
			var p struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			}
			if err := json.Unmarshal(step.Params, &p); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 参数解析失败: %w", step.Seq, err)
			}
			if strings.TrimSpace(p.Name) == "" {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: 订阅源名称不能为空", step.Seq)
			}
			if strings.TrimSpace(p.URL) == "" {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: 订阅源 URL 不能为空", step.Seq)
			}
		case "create_rule":
			var rule model.ConversionRule
			if err := json.Unmarshal(step.Params, &rule); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 参数解析失败: %w", step.Seq, err)
			}
			if strings.TrimSpace(rule.Name) == "" {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: 规则名称不能为空", step.Seq)
			}
			if err := subscriber.ValidateRenameTemplate(rule.RenameTemplate); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: %w", step.Seq, err)
			}
		case "create_profile":
			var p model.SubProfile
			if err := json.Unmarshal(step.Params, &p); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 参数解析失败: %w", step.Seq, err)
			}
			if _, err := subscriber.ValidateProfile(&p); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: %w", step.Seq, err)
			}
		case "update_profile":
			var p struct {
				ID            string                  `json:"id"`
				Name          string                  `json:"name,omitempty"`
				Description   string                  `json:"description,omitempty"`
				Groups        []model.ProxyGroupDef   `json:"groups,omitempty"`
				Rules         []string                `json:"rules,omitempty"`
				RuleProviders []model.RuleProviderDef `json:"rule_providers,omitempty"`
			}
			if err := json.Unmarshal(step.Params, &p); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 参数解析失败: %w", step.Seq, err)
			}
			if strings.TrimSpace(p.ID) == "" {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: 待更新的分流方案 ID 不能为空", step.Seq)
			}
			if len(p.Groups) > 0 || len(p.Rules) > 0 {
				targetID := p.ID
				var existing *model.SubProfile
				if r.profileRepo != nil {
					existing, _ = r.profileRepo.GetByID(targetID)
					if existing == nil {
						profs, _ := r.profileRepo.List()
						for _, item := range profs {
							if item.Name == targetID {
								existing = item
								break
							}
						}
					}
				}
				temp := model.SubProfile{
					Name:          p.Name,
					Groups:        p.Groups,
					Rules:         p.Rules,
					RuleProviders: p.RuleProviders,
				}
				if existing != nil {
					if temp.Name == "" {
						temp.Name = existing.Name
					}
					if len(temp.Groups) == 0 {
						temp.Groups = existing.Groups
					}
					if len(temp.Rules) == 0 {
						temp.Rules = existing.Rules
					}
					if len(temp.RuleProviders) == 0 {
						temp.RuleProviders = existing.RuleProviders
					}
				}
				if temp.Name == "" {
					temp.Name = "temp_validation"
				}
				if _, err := subscriber.ValidateProfile(&temp); err != nil {
					return nil, "", fmt.Errorf("步骤 %d 校验失败: %w", step.Seq, err)
				}
			}
		case "create_output":
			var out model.SubscriptionOutput
			if err := json.Unmarshal(step.Params, &out); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 参数解析失败: %w", step.Seq, err)
			}
			if strings.TrimSpace(out.Name) == "" {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: 输出订阅名称不能为空", step.Seq)
			}
		case "update_output":
			var out struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(step.Params, &out); err != nil {
				return nil, "", fmt.Errorf("步骤 %d 参数解析失败: %w", step.Seq, err)
			}
			if strings.TrimSpace(out.ID) == "" {
				return nil, "", fmt.Errorf("步骤 %d 校验失败: 待更新的输出订阅 ID 不能为空", step.Seq)
			}
		default:
			return nil, "", fmt.Errorf("步骤 %d 包含不支持的写入 Skill: %s", step.Seq, step.Skill)
		}
	}

	// Execution tracking for rollback if any step fails
	var createdSources []string
	var createdRules []string
	var createdProfiles []string
	var createdOutputs []string
	var updatedProfilesSnapshot []*model.SubProfile
	var updatedOutputsSnapshot []*model.SubscriptionOutput

	rollback := func() {
		for _, id := range createdOutputs {
			_ = r.outputRepo.Delete(id)
		}
		for _, prev := range updatedOutputsSnapshot {
			_ = r.outputRepo.Update(prev)
		}
		for _, id := range createdProfiles {
			_ = r.profileRepo.Delete(id)
		}
		for _, prev := range updatedProfilesSnapshot {
			_ = r.profileRepo.Update(prev)
		}
		for _, id := range createdRules {
			_ = r.ruleRepo.Delete(id)
		}
		for _, id := range createdSources {
			_ = r.sourceRepo.Delete(id)
		}
	}

	// ID mapping for step references: e.g. ref:1 -> actual created ID
	refMap := make(map[string]string)
	nameToID := make(map[string]string)

	var lastOutputID string

	for _, step := range plan.Steps {
		if step.Cancelled {
			continue
		}
		stepRefKey := fmt.Sprintf("ref:%d", step.Seq)
		stepSeqStr := fmt.Sprintf("%d", step.Seq)

		switch step.Skill {
		case "create_source":
			var req struct {
				Name   string `json:"name"`
				URL    string `json:"url"`
				Format string `json:"format"`
				Prefix string `json:"prefix"`
			}
			_ = json.Unmarshal(step.Params, &req)

			fmtFormat := model.SubSourceFormat(req.Format)
			if fmtFormat == "" {
				fmtFormat = model.SubFormatAuto
			}

			src := &model.SubscriptionSource{
				Name:       strings.TrimSpace(req.Name),
				Prefix:     strings.TrimSpace(req.Prefix),
				SourceType: model.SubSourceRemote,
				URLPlain:   strings.TrimSpace(req.URL),
				Format:     fmtFormat,
				Enabled:    true,
				TimeoutSec: 15,
			}
			if err := r.sourceRepo.Create(src); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d (创建订阅源) 失败: %w", step.Seq, err)
			}
			createdSources = append(createdSources, src.ID)
			refMap[stepRefKey] = src.ID
			refMap[stepSeqStr] = src.ID
			nameToID[src.Name] = src.ID

		case "create_rule":
			var rule model.ConversionRule
			_ = json.Unmarshal(step.Params, &rule)
			rule.FilterEmoji = true
			rule.FilterExpired = true
			rule.FilterInvalid = true
			if rule.DedupBy == "" {
				rule.DedupBy = model.DedupByHostPort
			}
			if rule.SortBy == "" {
				rule.SortBy = model.SortBySource
			}

			if err := r.ruleRepo.Create(&rule); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d (创建转换规则) 失败: %w", step.Seq, err)
			}
			createdRules = append(createdRules, rule.ID)
			refMap[stepRefKey] = rule.ID
			refMap[stepSeqStr] = rule.ID
			nameToID[rule.Name] = rule.ID

		case "create_profile":
			var p model.SubProfile
			_ = json.Unmarshal(step.Params, &p)
			p.ID = ""

			if err := r.profileRepo.Create(&p); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d (创建分流方案) 失败: %w", step.Seq, err)
			}
			createdProfiles = append(createdProfiles, p.ID)
			refMap[stepRefKey] = p.ID
			refMap[stepSeqStr] = p.ID
			nameToID[p.Name] = p.ID

		case "update_profile":
			var req struct {
				ID            string                  `json:"id"`
				Name          string                  `json:"name,omitempty"`
				Description   string                  `json:"description,omitempty"`
				Groups        []model.ProxyGroupDef   `json:"groups,omitempty"`
				Rules         []string                `json:"rules,omitempty"`
				RuleProviders []model.RuleProviderDef `json:"rule_providers,omitempty"`
			}
			_ = json.Unmarshal(step.Params, &req)
			targetID := req.ID
			if actual, ok := refMap[targetID]; ok {
				targetID = actual
			} else if actual, ok := nameToID[targetID]; ok {
				targetID = actual
			}
			existing, err := r.profileRepo.GetByID(targetID)
			if err != nil || existing == nil {
				profs, _ := r.profileRepo.List()
				for _, item := range profs {
					if item.Name == targetID {
						existing = item
						break
					}
				}
			}
			if existing == nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d 找不到待更新的分流方案: %s", step.Seq, req.ID)
			}
			snapshot := *existing
			updatedProfilesSnapshot = append(updatedProfilesSnapshot, &snapshot)

			if strings.TrimSpace(req.Name) != "" {
				existing.Name = strings.TrimSpace(req.Name)
			}
			if req.Description != "" {
				existing.Description = req.Description
			}
			if len(req.Groups) > 0 {
				existing.Groups = req.Groups
			}
			if len(req.Rules) > 0 {
				existing.Rules = req.Rules
			}
			if len(req.RuleProviders) > 0 {
				existing.RuleProviders = req.RuleProviders
			}
			if err := r.profileRepo.Update(existing); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d (更新分流方案) 失败: %w", step.Seq, err)
			}
			refMap[stepRefKey] = existing.ID
			refMap[stepSeqStr] = existing.ID
			nameToID[existing.Name] = existing.ID

		case "create_output":
			var out model.SubscriptionOutput
			_ = json.Unmarshal(step.Params, &out)

			// Resolve references in SourceIDs, RuleIDs, ProfileID
			var resolvedSourceIDs []string
			for _, sid := range out.SourceIDs {
				if actual, ok := refMap[sid]; ok {
					resolvedSourceIDs = append(resolvedSourceIDs, actual)
				} else if actual, ok := nameToID[sid]; ok {
					resolvedSourceIDs = append(resolvedSourceIDs, actual)
				} else {
					resolvedSourceIDs = append(resolvedSourceIDs, sid)
				}
			}
			out.SourceIDs = resolvedSourceIDs

			var resolvedRuleIDs []string
			for _, rid := range out.RuleIDs {
				if actual, ok := refMap[rid]; ok {
					resolvedRuleIDs = append(resolvedRuleIDs, actual)
				} else if actual, ok := nameToID[rid]; ok {
					resolvedRuleIDs = append(resolvedRuleIDs, actual)
				} else {
					resolvedRuleIDs = append(resolvedRuleIDs, rid)
				}
			}
			out.RuleIDs = resolvedRuleIDs

			if actual, ok := refMap[out.ProfileID]; ok {
				out.ProfileID = actual
			} else if actual, ok := nameToID[out.ProfileID]; ok {
				out.ProfileID = actual
			}

			// Generate public token
			tokenBytes := make([]byte, 16)
			if _, err := rand.Read(tokenBytes); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d 生成订阅凭据失败: %w", step.Seq, err)
			}
			out.Token = hex.EncodeToString(tokenBytes)
			out.Enabled = true
			out.StripEmoji = true

			if err := r.outputRepo.Create(&out); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d (创建输出订阅) 失败: %w", step.Seq, err)
			}
			createdOutputs = append(createdOutputs, out.ID)
			refMap[stepRefKey] = out.ID
			refMap[stepSeqStr] = out.ID
			nameToID[out.Name] = out.ID
			lastOutputID = out.ID

		case "update_output":
			var req struct {
				ID        string   `json:"id"`
				Name      string   `json:"name,omitempty"`
				Format    string   `json:"format,omitempty"`
				ProfileID string   `json:"profile_id,omitempty"`
				RuleIDs   []string `json:"rule_ids,omitempty"`
				SourceIDs []string `json:"source_ids,omitempty"`
				Enabled   *bool    `json:"enabled,omitempty"`
			}
			_ = json.Unmarshal(step.Params, &req)
			targetID := req.ID
			if actual, ok := refMap[targetID]; ok {
				targetID = actual
			} else if actual, ok := nameToID[targetID]; ok {
				targetID = actual
			}
			existing, err := r.outputRepo.GetByID(targetID)
			if err != nil || existing == nil {
				outs, _ := r.outputRepo.List()
				for _, item := range outs {
					if item.Name == targetID {
						existing = item
						break
					}
				}
			}
			if existing == nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d 找不到待更新的输出订阅: %s", step.Seq, req.ID)
			}
			snapshot := *existing
			updatedOutputsSnapshot = append(updatedOutputsSnapshot, &snapshot)

			if strings.TrimSpace(req.Name) != "" {
				existing.Name = strings.TrimSpace(req.Name)
			}
			if req.Format != "" {
				existing.Format = model.SubOutputFormat(req.Format)
			}
			if req.ProfileID != "" {
				if actual, ok := refMap[req.ProfileID]; ok {
					existing.ProfileID = actual
				} else if actual, ok := nameToID[req.ProfileID]; ok {
					existing.ProfileID = actual
				} else {
					existing.ProfileID = req.ProfileID
				}
			}
			if len(req.SourceIDs) > 0 {
				var resolvedSourceIDs []string
				for _, sid := range req.SourceIDs {
					if actual, ok := refMap[sid]; ok {
						resolvedSourceIDs = append(resolvedSourceIDs, actual)
					} else if actual, ok := nameToID[sid]; ok {
						resolvedSourceIDs = append(resolvedSourceIDs, actual)
					} else {
						resolvedSourceIDs = append(resolvedSourceIDs, sid)
					}
				}
				existing.SourceIDs = resolvedSourceIDs
			}
			if len(req.RuleIDs) > 0 {
				var resolvedRuleIDs []string
				for _, rid := range req.RuleIDs {
					if actual, ok := refMap[rid]; ok {
						resolvedRuleIDs = append(resolvedRuleIDs, actual)
					} else if actual, ok := nameToID[rid]; ok {
						resolvedRuleIDs = append(resolvedRuleIDs, actual)
					} else {
						resolvedRuleIDs = append(resolvedRuleIDs, rid)
					}
				}
				existing.RuleIDs = resolvedRuleIDs
			}
			if req.Enabled != nil {
				existing.Enabled = *req.Enabled
			}
			if err := r.outputRepo.Update(existing); err != nil {
				rollback()
				return nil, "", fmt.Errorf("步骤 %d (更新输出订阅) 失败: %w", step.Seq, err)
			}
			refMap[stepRefKey] = existing.ID
			refMap[stepSeqStr] = existing.ID
			nameToID[existing.Name] = existing.ID
			lastOutputID = existing.ID
		}
	}

	// Verification with PreviewOutput (FR-07)
	var preview *model.OutputPreview
	var subURL string
	if lastOutputID != "" && r.subManager != nil {
		preview = r.subManager.PreviewOutput(ctx, lastOutputID, "")
		if out, _ := r.outputRepo.GetByID(lastOutputID); out != nil {
			subURL = out.SubURL
			if subURL == "" && out.Token != "" {
				subURL = "/sub/" + out.Token
			}
		}
	}

	return preview, subURL, nil
}

// detectRegionFromName extracts basic country/region code from node name
func detectRegionFromName(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "香港") || strings.Contains(lower, "hk") || strings.Contains(lower, "hong kong"):
		return "HK"
	case strings.Contains(lower, "台湾") || strings.Contains(lower, "tw") || strings.Contains(lower, "taiwan"):
		return "TW"
	case strings.Contains(lower, "日本") || strings.Contains(lower, "jp") || strings.Contains(lower, "japan") || strings.Contains(lower, "东京") || strings.Contains(lower, "大阪"):
		return "JP"
	case strings.Contains(lower, "美国") || strings.Contains(lower, "us") || strings.Contains(lower, "united states") || strings.Contains(lower, "洛杉矶") || strings.Contains(lower, "硅谷"):
		return "US"
	case strings.Contains(lower, "新加坡") || strings.Contains(lower, "sg") || strings.Contains(lower, "singapore"):
		return "SG"
	case strings.Contains(lower, "韩国") || strings.Contains(lower, "kr") || strings.Contains(lower, "korea") || strings.Contains(lower, "首尔"):
		return "KR"
	case strings.Contains(lower, "英国") || strings.Contains(lower, "uk") || strings.Contains(lower, "united kingdom") || strings.Contains(lower, "伦敦"):
		return "UK"
	case strings.Contains(lower, "德国") || strings.Contains(lower, "de") || strings.Contains(lower, "germany") || strings.Contains(lower, "法兰克福"):
		return "DE"
	default:
		return "OTHER"
	}
}
