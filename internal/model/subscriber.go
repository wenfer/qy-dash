package model

import (
	"strings"
	"time"
)

// ============================================================
// 订阅转换（Subscription Conversion）领域模型
// 订阅转换领域模型
// ============================================================

// ---- 枚举常量 ----

// SubSourceType 订阅源类型
type SubSourceType string

const (
	SubSourceRemote      SubSourceType = "remote"       // 远端 HTTP(S) 订阅
	SubSourceBuiltinXray SubSourceType = "builtin_xray" // 内置自建节点（xray_nodes.share_link）
)

// SubSourceFormat 上游内容格式；auto 表示自动嗅探
type SubSourceFormat string

const (
	SubFormatAuto    SubSourceFormat = "auto"
	SubFormatV2ray   SubSourceFormat = "v2ray"
	SubFormatClash   SubSourceFormat = "clash"
	SubFormatSingbox SubSourceFormat = "singbox"
)

// SubSourceStatus 源最近一次拉取状态
type SubSourceStatus string

const (
	SubStatusNever SubSourceStatus = "never"
	SubStatusOK    SubSourceStatus = "ok"
	SubStatusError SubSourceStatus = "error"
)

// SubOutputFormat 输出订阅渲染格式
type SubOutputFormat string

const (
	OutputFormatV2ray     SubOutputFormat = "v2ray"
	OutputFormatClash     SubOutputFormat = "clash"
	OutputFormatClashMeta SubOutputFormat = "clash_meta"
	OutputFormatSingbox   SubOutputFormat = "singbox"
	OutputFormatShoes     SubOutputFormat = "shoes"
)

// SubDedupBy 去重策略
type SubDedupBy string

const (
	DedupByHostPort SubDedupBy = "host_port"
	DedupByFullLink SubDedupBy = "full_link"
	DedupByName     SubDedupBy = "name"
)

// SubSortBy 排序策略
type SubSortBy string

const (
	SortBySource SubSortBy = "source"
	SortByName   SubSortBy = "name"
	SortByRegion SubSortBy = "region"
)

// SubProxyMode 订阅源拉取网络代理模式
const (
	SubProxyModeDirect = "direct"
	SubProxyModeAuto   = "auto"
)

// SubProbeMode 订阅源节点测活网络模式
const (
	SubProbeModeDirect = "direct"
	SubProbeModeAuto   = "auto"
	SubProbeModeFollow = "follow"
)

// AvailableProxyNode 代表可用于代拉/代测订阅源的在线探针节点
type AvailableProxyNode struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	CountryCode string  `json:"country_code"`
	LatencyMs   float64 `json:"latency_ms"`
}

// RemoteNodeProbeTarget 描述需要通过远端 Agent 代测的单条节点目标
type RemoteNodeProbeTarget struct {
	Key      string `json:"key"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// RemoteNodeProbeResult 描述远端 Agent 返回的单节点存活与延迟结果
type RemoteNodeProbeResult struct {
	Key       string  `json:"key"`
	IsAlive   bool    `json:"is_alive"`
	LatencyMs float64 `json:"latency_ms"`
	Error     string  `json:"error,omitempty"`
}

// ---- 实体 ----

// SubscriptionSource 订阅源：一个可拉取的节点来源。
// URL 加密存储于 URLEncrypted，API 返回时脱敏为 URLMasked。
type SubscriptionSource struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Prefix       string        `json:"prefix"` // 节点前缀：拼接在该源下全部节点名称前面
	SourceType   SubSourceType `json:"source_type"`
	URLEncrypted []byte        `json:"-"` // AES-256-GCM，仅 source_type=remote
	// URLPlain 瞬态字段：创建/更新时携带明文 URL，读取时为解密结果；不落库、不序列化
	URLPlain  string          `json:"-"`
	URLMasked string          `json:"url_masked,omitempty"` // 脱敏后的展示用 URL
	Format    SubSourceFormat `json:"format"`
	Enabled   bool            `json:"enabled"`
	SortOrder int             `json:"sort_order"`
	// RequestHeaders 自定义请求头，JSON 对象字符串：{"User-Agent":"clash-verge/v1"}
	RequestHeaders string `json:"request_headers,omitempty"`
	TimeoutSec     int    `json:"timeout_sec"`
	// ProxyMode 请求网络代理模式：direct (直连) | auto (自动节点池) | node:<id> (指定节点)
	ProxyMode string `json:"proxy_mode"`
	// ProbeMode 节点测活网络模式：direct (直连) | follow (跟随 ProxyMode) | auto (自动海外节点池) | node:<id> (指定节点)
	ProbeMode string `json:"probe_mode"`

	// 运行时状态（由 Manager 回写）
	LastFetchAt   *time.Time      `json:"last_fetch_at,omitempty"`
	LastSuccessAt *time.Time      `json:"last_success_at,omitempty"`
	LastStatus    SubSourceStatus `json:"last_status"`
	LastError     string          `json:"last_error,omitempty"`
	LastETag      string          `json:"-"`
	LastUserInfo  string          `json:"last_userinfo,omitempty"` // 上游 subscription-userinfo 透传
	NodeCount     int             `json:"node_count"`
	ContentHash   string          `json:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EffectivePrefix 返回订阅源生效的节点名称前缀：未填写前缀时默认返回空字符串（不强制拼接任何前缀）。
// 显式填写前缀时返回用户配置的前缀值（保留用户自定义格式与间距）。
func (s *SubscriptionSource) EffectivePrefix() string {
	if s == nil || strings.TrimSpace(s.Prefix) == "" {
		return ""
	}
	return s.Prefix
}

// ConversionRule 转换规则：过滤/去重/重命名/排序规则集，可被多个输出复用。
type ConversionRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`

	// 过滤
	IncludeKeywords string `json:"include_keywords"` // 逗号分隔，命中任一则保留
	ExcludeKeywords string `json:"exclude_keywords"` // 逗号分隔，命中任一则剔除，优先级高于 include
	Protocols       string `json:"protocols"`        // 协议白名单 vless,vmess,trojan,ss,shadowsocks,socks5,http,hysteria2,tuic,anytls；空=不限
	FilterExpired   bool   `json:"filter_expired"`   // 剔除引流/过期特征节点
	FilterInvalid   bool   `json:"filter_invalid"`   // 剔除无法连通或无效的节点
	FilterEmoji     bool   `json:"filter_emoji"`     // 过滤节点名称中的 Emoji 表情符号

	// 去重
	DedupBy SubDedupBy `json:"dedup_by"`

	// 重命名
	RenameTemplate   string `json:"rename_template,omitempty"` // 占位符 {name}{protocol}{host}{port}{source}{index}{region}
	KeepOriginalName bool   `json:"keep_original_name"`        // true = 保留原始名称

	// 排序 / 截断
	SortBy    SubSortBy `json:"sort_by"`
	MaxNodes  int       `json:"max_nodes"` // 0 = 不限
	SortOrder int       `json:"sort_order"`

	// Script 字段已废弃并停止执行（保留以兼容历史数据库与导入备份反序列化）。
	Script string `json:"script,omitempty"`

	// EmbedLocalNodes 该规则生效时把本系统自建节点并入节点集合。
	// 自建节点的纳入与否由规则统一控制（输出挂多条规则时，任一勾选即并入）。
	EmbedLocalNodes bool `json:"embed_local_nodes"`

	// DialerProxy 为匹配该规则的节点附加前置代理（Clash 的 dialer-proxy / sing-box 的 detour），留空表示直连
	DialerProxy string `json:"dialer_proxy,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SubscriptionOutput 输出订阅：源集合 + 规则集 + 目标格式 → 唯一公开 URL。
type SubscriptionOutput struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Token string `json:"-"` // 公开访问凭据，不直接序列化（前端用 SubURL）
	// SubURL 服务端拼装的完整订阅链接，仅 API 响应填充
	SubURL string          `json:"sub_url,omitempty"`
	Format SubOutputFormat `json:"format"`
	// SourceIDs 引用 sub_sources.id 的 JSON 数组
	SourceIDs []string `json:"source_ids"`
	// RuleIDs 引用 conversion_rules.id 的 JSON 数组（多对多）。
	// 多条规则按各自 sort_order 升序串行执行（过滤 → 去重 → 重命名 → 排序 → 截断）。
	RuleIDs []string `json:"rule_ids"`
	// ProfileID 引用 sub_profiles.id，决定策略组与分流规则怎么生成。
	//
	// 空串表示使用内置默认方案（一个 select 主组 + 一个 url-test 自动组 +
	// 一条 MATCH），与引入本字段之前的行为完全一致——存量输出无需迁移。
	ProfileID string `json:"profile_id"`
	// StripPrefix 剔除名称前缀，用于消除机场广告
	StripPrefix string `json:"strip_prefix"`
	// StripEmoji 剔除名称中的 Emoji 表情
	StripEmoji bool `json:"strip_emoji"`
	CacheTTLSec int  `json:"cache_ttl_sec"`
	Enabled     bool `json:"enabled"`

	// 流量控制与配额
	TrafficLimitBytes  int64      `json:"traffic_limit_bytes"`            // 流量上限字节数，0 表示不限
	TrafficUsedBytes   int64      `json:"traffic_used_bytes"`             // 已用流量字节数
	TrafficExpireAt    *time.Time `json:"traffic_expire_at,omitempty"`    // 到期时间，nil 表示长期有效
	OverQuotaAction    string     `json:"over_quota_action,omitempty"`    // 超额/过期动作: "block" (严格阻断) | "notice" (下发提示节点)
	TrafficResetDay    int        `json:"traffic_reset_day,omitempty"`    // 每月自动重置日 (1~28，0 表示不重置)
	TrafficLastResetAt *time.Time `json:"traffic_last_reset_at,omitempty"`// 上次重置时间

	// 运行时统计
	HitCount     int        `json:"hit_count"`
	LastAccessAt *time.Time `json:"last_access_at,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SubCache 转换结果缓存：payload 为渲染好的响应体。
type SubCache struct {
	CacheKey    string    `json:"cache_key"`
	Payload     []byte    `json:"-"`
	ContentType string    `json:"content_type"`
	ETag        string    `json:"etag"`
	NodeCount   int       `json:"node_count"`
	ExpiresAt   time.Time `json:"expires_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ---- 输出整形方案 ----

// SubProxyGroupType 策略组类型
type SubProxyGroupType string

const (
	GroupTypeSelect      SubProxyGroupType = "select"
	GroupTypeURLTest     SubProxyGroupType = "url-test"
	GroupTypeFallback    SubProxyGroupType = "fallback"
	GroupTypeLoadBalance SubProxyGroupType = "load-balance"
	GroupTypeRelay       SubProxyGroupType = "relay"
)

// ProxyGroupDef 一个策略组的定义。
//
// 成员由「选择器」声明式地筛出，而不是让用户逐个勾选节点：节点集合每次
// 拉取都可能变（机场扩容、改名、下线），手工勾选的名单会迅速腐烂。
// 选择器一律用 Go 原生 regexp（RE2），没有回溯爆炸的风险。
type ProxyGroupDef struct {
	Name string            `json:"name"`
	Type SubProxyGroupType `json:"type"`

	// Filter 正则，匹配节点名；空=不按名称筛
	Filter string `json:"filter,omitempty"`
	// ScopeMode 范围模式：all (全部节点) | self (仅自建) | rule (条件筛选)
	ScopeMode string `json:"scope_mode,omitempty"`
	// Exclude 正则，命中即排除，优先级高于 Filter
	Exclude string `json:"exclude,omitempty"`
	// Protocols 协议白名单（vless/vmess/trojan/ss/hysteria2…），空=不限
	Protocols []string `json:"protocols,omitempty"`
	// Regions 地区码白名单（HK/TW/JP…），空=不限
	Regions []string `json:"regions,omitempty"`

	// ExcludeSongzhong 是否排除送中节点（被 Google / YouTube 识别为中国大陆的节点）
	ExcludeSongzhong bool `json:"exclude_songzhong,omitempty"`
	// ExcludeInvalid 是否排除无法连通或无效的节点
	ExcludeInvalid bool `json:"exclude_invalid,omitempty"`
	// IncludeFronting 是否包含需要前置代理（dialer-proxy / detour）才能连通的节点（默认 false 不包含）
	IncludeFronting bool `json:"include_fronting,omitempty"`
	// OnlySelfBuilt 是否仅包含本系统自建节点
	OnlySelfBuilt bool `json:"only_self_built,omitempty"`

	// Includes 显式纳入的成员：别的组名，或内置策略 DIRECT / REJECT。
	// 排在选择器筛出的节点之前——Clash 默认选中策略组首项，顺序即默认出口。
	Includes []string `json:"includes,omitempty"`

	// Icon 客户端侧展示用图标 URL（Clash Verge / mihomo 支持）
	Icon string `json:"icon,omitempty"`

	// 延迟测试参数，仅 url-test / fallback / load-balance 有意义
	URL       string `json:"url,omitempty"`
	Interval  int    `json:"interval,omitempty"`
	Tolerance int    `json:"tolerance,omitempty"`

	// DialerProxy 前置跳板代理（Clash 的 dialer-proxy / sing-box 的 detour），指定后该组的所有节点均经由指定前置代理转发
	DialerProxy string `json:"dialer_proxy,omitempty"`
}

// RuleProviderDef 远端规则集（rule-provider）定义。
//
// 注意这个 URL 是**客户端去拉**的，不经过本系统，因此不涉及 SSRF 面；
// 但也意味着一个不可达的 URL 会直接影响用户客户端的启动，见 Lazy 的说明。
type RuleProviderDef struct {
	Name string `json:"name"`
	// Type http | file | inline
	Type string `json:"type"`
	// Behavior domain | ipcidr | classical —— 必须与规则集内容的形态一致，
	// 填错时客户端解析规则集会失败
	Behavior string `json:"behavior"`
	// Format yaml | text | mrs
	Format string `json:"format,omitempty"`
	URL    string `json:"url,omitempty"`
	// Path 客户端本地缓存路径，留空时由服务端按名字自动生成
	Path     string `json:"path,omitempty"`
	Interval int    `json:"interval,omitempty"`
	// Lazy 指针类型以区分「显式设为 false」与「没填」。
	//
	// 默认必须是 true：非 lazy 的规则集在客户端启动时就会同步拉取，URL 不可达
	// 且本地无缓存时**整个客户端起不来**。把这个默认值设错，用户的症状是
	// 「导入订阅后客户端直接启动失败」，而原因在一个他可能根本没注意到的开关上。
	Lazy *bool `json:"lazy,omitempty"`
}

// NodePipelineConfig 收敛原 ConversionRule 的节点清洗、过滤、去重、重命名、排序与自建节点并入策略，
// 直接内嵌于 SubProfile，成为订阅编译器的唯一节点管道真实源。
type NodePipelineConfig struct {
	IncludeKeywords  string     `json:"include_keywords,omitempty"`
	ExcludeKeywords  string     `json:"exclude_keywords,omitempty"`
	Protocols        string     `json:"protocols,omitempty"`
	FilterExpired    bool       `json:"filter_expired"`
	FilterInvalid    bool       `json:"filter_invalid"`
	FilterEmoji      bool       `json:"filter_emoji"`
	DedupBy          SubDedupBy `json:"dedup_by,omitempty"`
	RenameTemplate   string     `json:"rename_template,omitempty"`
	KeepOriginalName bool       `json:"keep_original_name,omitempty"`
	SortBy           SubSortBy  `json:"sort_by,omitempty"`
	MaxNodes         int        `json:"max_nodes,omitempty"`
	EmbedLocalNodes  bool       `json:"embed_local_nodes"`
	DialerProxy      string     `json:"dialer_proxy,omitempty"`
}

// ToConversionRule 将声明式 NodePipelineConfig 投影为转换管道可执行结构。
func (c *NodePipelineConfig) ToConversionRule() *ConversionRule {
	if c == nil {
		return nil
	}
	return &ConversionRule{
		IncludeKeywords:  c.IncludeKeywords,
		ExcludeKeywords:  c.ExcludeKeywords,
		Protocols:        c.Protocols,
		FilterExpired:    c.FilterExpired,
		FilterInvalid:    c.FilterInvalid,
		FilterEmoji:      c.FilterEmoji,
		DedupBy:          c.DedupBy,
		RenameTemplate:   c.RenameTemplate,
		KeepOriginalName: c.KeepOriginalName,
		SortBy:           c.SortBy,
		MaxNodes:         c.MaxNodes,
		EmbedLocalNodes:  c.EmbedLocalNodes,
		DialerProxy:      c.DialerProxy,
	}
}

// NodePipelineFromRule 将存量 ConversionRule 转换为声明式 NodePipelineConfig。
func NodePipelineFromRule(r *ConversionRule) *NodePipelineConfig {
	if r == nil {
		return nil
	}
	return &NodePipelineConfig{
		IncludeKeywords:  r.IncludeKeywords,
		ExcludeKeywords:  r.ExcludeKeywords,
		Protocols:        r.Protocols,
		FilterExpired:    r.FilterExpired,
		FilterInvalid:    r.FilterInvalid,
		FilterEmoji:      r.FilterEmoji,
		DedupBy:          r.DedupBy,
		RenameTemplate:   r.RenameTemplate,
		KeepOriginalName: r.KeepOriginalName,
		SortBy:           r.SortBy,
		MaxNodes:         r.MaxNodes,
		EmbedLocalNodes:  r.EmbedLocalNodes,
		DialerProxy:      r.DialerProxy,
	}
}

// SubProfile 输出整形方案：节点清洗管道 + 策略组 + 分流规则，可被多个输出复用。
type SubProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`

	// NodePipeline 节点筛选、去重、重命名、排序与自建节点并入策略（唯一真实源）。
	// 为 nil 时向后兼容回退到输出挂载的 legacy RuleIDs。
	NodePipeline *NodePipelineConfig `json:"node_pipeline,omitempty"`

	// Groups 策略组定义，按声明顺序输出
	Groups []ProxyGroupDef `json:"groups"`
	// Rules 分流规则，形如 DOMAIN-SUFFIX,google.com,🚀 节点选择。
	// 按声明顺序输出，Clash 自上而下首次命中即生效，顺序即优先级。
	Rules []string `json:"rules"`
	// RuleProviders 远端规则集，供 RULE-SET 规则引用
	RuleProviders []RuleProviderDef `json:"rule_providers"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ---- 管道中间表示 ----

// ProxyNode 是订阅转换管道内的统一节点表示。
// 所有输入格式解析后归一为此结构，渲染阶段再按目标格式输出。
type ProxyNode struct {
	Protocol string            `json:"protocol"` // vless/vmess/trojan/ss/shadowsocks/socks5/http/hysteria2/tuic/anytls/wireguard
	Name     string            `json:"name"`
	Host     string            `json:"host"`
	Port     int               `json:"port"`
	Params   map[string]string `json:"params,omitempty"` // 协议相关参数（uuid/security/sni/pbk...）
	// RawLink 原始 URI。未知协议原样透传，不丢节点。
	RawLink string `json:"-"`

	// DialerProxy 前置中转代理（Clash 的 dialer-proxy / sing-box 的 detour）
	DialerProxy string `json:"dialer_proxy,omitempty"`
	// RequiresFronting 标记该节点在订阅源/规则中需要前置代理才能连通（跳过直接巡检）
	RequiresFronting bool `json:"requires_fronting,omitempty"`
	// IsResidential 标记该节点为住宅宽带/家宽节点
	IsResidential bool `json:"is_residential,omitempty"`

	// 溯源信息（不参与渲染）
	SourceID    string `json:"source_id,omitempty"`
	SourceName  string `json:"source_name,omitempty"`
	SourceOrder int    `json:"source_order,omitempty"`
	IsBuiltin   bool   `json:"is_builtin,omitempty"`

	// 存活与送中判定状态（由后台任务异步检测打标）
	IsAlive         bool       `json:"is_alive"`
	LatencyMs       float64    `json:"latency_ms,omitempty"`
	CheckError      string     `json:"check_error,omitempty"`
	IsSongzhong     bool       `json:"is_songzhong,omitempty"`
	SongzhongReason string     `json:"songzhong_reason,omitempty"`
	Weight          float64    `json:"weight,omitempty"` // 综合质量权重 (0 ~ 100)
	CheckedAt       *time.Time `json:"checked_at,omitempty"`

	// IsTrafficInfo 标记该节点为流量提示信息节点（非实际路由节点）
	IsTrafficInfo bool `json:"is_traffic_info,omitempty"`
}

// NodePatrolReport 记录节点巡检任务的执行状态与汇总统计
type NodePatrolReport struct {
	LastPatrolAt    time.Time `json:"last_patrol_at"`
	IsPatrolling    bool      `json:"is_patrolling"`
	TotalNodes      int       `json:"total_nodes"`
	AliveNodes      int       `json:"alive_nodes"`
	DeadNodes       int       `json:"dead_nodes"`
	SongzhongNodes  int       `json:"songzhong_nodes"`
	AvgLatencyMs    float64   `json:"avg_latency_ms"`
	DurationMs      int64     `json:"duration_ms"`
	PatrolIntervalS int       `json:"patrol_interval_s"`
}

// SubSongzhongStatus 记录单节点的检测结果缓存（包含存活与送中判定及综合权重）
type SubSongzhongStatus struct {
	NodeKey     string    `json:"node_key"`     // 节点唯一键 (host:port 或 host)
	IsSongzhong bool      `json:"is_songzhong"` // 是否送中
	Reason      string    `json:"reason"`       // 送中或正常原因
	IsAlive     bool      `json:"is_alive"`     // 是否存活
	LatencyMs   float64   `json:"latency_ms"`   // 检测延迟(毫秒)
	CheckError  string    `json:"check_error"`  // 异常原因
	Weight      float64   `json:"weight"`       // 综合质量权重 (0 ~ 100)
	CheckedAt   time.Time `json:"checked_at"`   // 上次检测时间
}

// NodeNameOverride 记录单节点按 IP 归属规范命名后的名称覆盖。
// NodeKey 与 sub_songzhong_status 一致（小写 host:port 或 host），
// 与上游订阅缓存解耦，刷新订阅源后仍可保留重命名结果。
type NodeNameOverride struct {
	NodeKey      string    `json:"node_key"`
	OriginalName string    `json:"original_name"`
	CustomName   string    `json:"custom_name"`
	CountryCode  string    `json:"country_code"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ---- 预览结果 ----

// SourcePreview 订阅源试拉取 + 解析预览结果（POST sources/:id/preview 响应）。
type SourcePreview struct {
	OK                bool           `json:"ok"`
	FormatDetected    string         `json:"format_detected"`
	NodeCount         int            `json:"node_count"`
	ElapsedMS         int64          `json:"elapsed_ms"`
	ProtocolBreakdown map[string]int `json:"protocol_breakdown"`
	Samples           []ProxyNode    `json:"samples"`
	UserInfo          string         `json:"userinfo,omitempty"`
	Error             string         `json:"error,omitempty"`
	// Truncated 表示节点数超过预览样本上限（完整计数仍以 NodeCount 为准）
	Truncated bool `json:"truncated,omitempty"`
}

// OutputSourceStatus 记录输出订阅构建或预览时，各引用源的拉取与并入状态。
type OutputSourceStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`       // "remote" | "builtin_xray"
	NodeCount int    `json:"node_count"` // 最终贡献给该输出的节点数
	Status    string `json:"status"`     // "ok" | "cached_fallback" | "error" | "disabled" | "not_found"
	Error     string `json:"error,omitempty"`
}

// OutputPreview 输出订阅的真实数据预览结果（POST outputs/:id/preview 响应）。
type OutputPreview struct {
	OK                bool                 `json:"ok"`
	Format            string               `json:"format"`
	NodeCount         int                  `json:"node_count"`
	ElapsedMS         int64                `json:"elapsed_ms"`
	ProtocolBreakdown map[string]int       `json:"protocol_breakdown"`
	Nodes             []ProxyNode          `json:"nodes"`
	// SourceBreakdown 输出订阅中每个引用源的抓取/解析状态与贡献节点数
	SourceBreakdown   []OutputSourceStatus `json:"source_breakdown,omitempty"`
	// Skipped 因目标格式不支持而跳过的节点数（如非 Meta 的 Clash 遇 REALITY 节点）
	Skipped int `json:"skipped,omitempty"`
	// Warnings 转换期的告警：渲染期调和（空组兜底、规则降级）与
	// 自定义脚本阶段（超时/抛错/返回非法/console 输出）。
	// 预览是用户调试脚本的主要界面，没有它就只能靠猜。
	Warnings []string `json:"warnings,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// SubClientCredential 定义单个输出订阅在特定节点上的专属凭证与统计标签
type SubClientCredential struct {
	OutputID string `json:"output_id"`
	NodeID   string `json:"node_id"`
	UserTag  string `json:"user_tag"` // "sub_" + output_id
	UUID     string `json:"uuid"`     // 派生的专有 UUID (VLESS/VMess)
	Password string `json:"password"` // 派生的专有密码 (Hysteria2/Trojan)
}
