package model

import "time"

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

// ---- 实体 ----

// SubscriptionSource 订阅源：一个可拉取的节点来源。
// URL 加密存储于 URLEncrypted，API 返回时脱敏为 URLMasked。
type SubscriptionSource struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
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

// ConversionRule 转换规则：过滤/去重/重命名/排序规则集，可被多个输出复用。
type ConversionRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`

	// 过滤
	IncludeKeywords string `json:"include_keywords"` // 逗号分隔，命中任一则保留
	ExcludeKeywords string `json:"exclude_keywords"` // 逗号分隔，命中任一则剔除，优先级高于 include
	Protocols       string `json:"protocols"`        // 协议白名单 vless,vmess,trojan,ss,hysteria2；空=不限
	FilterExpired   bool   `json:"filter_expired"`   // 剔除引流/过期特征节点

	// 去重
	DedupBy SubDedupBy `json:"dedup_by"`

	// 重命名
	RenameTemplate   string `json:"rename_template,omitempty"` // 占位符 {name}{protocol}{host}{port}{source}{index}{region}
	KeepOriginalName bool   `json:"keep_original_name"`        // true = 保留原始名称

	// 排序 / 截断
	SortBy    SubSortBy `json:"sort_by"`
	MaxNodes  int       `json:"max_nodes"` // 0 = 不限
	SortOrder int       `json:"sort_order"`

	// EmbedLocalNodes 该规则生效时把本系统自建节点并入节点集合。
	// 自建节点的纳入与否由规则统一控制（输出挂多条规则时，任一勾选即并入）。
	EmbedLocalNodes bool `json:"embed_local_nodes"`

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
	// StripPrefix 剔除名称前缀，用于消除机场广告
	StripPrefix string `json:"strip_prefix"`
	CacheTTLSec int    `json:"cache_ttl_sec"`
	Enabled     bool   `json:"enabled"`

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

// ---- 管道中间表示 ----

// ProxyNode 是订阅转换管道内的统一节点表示。
// 所有输入格式解析后归一为此结构，渲染阶段再按目标格式输出。
type ProxyNode struct {
	Protocol string            `json:"protocol"` // vless/vmess/trojan/ss/hysteria2/tuic
	Name     string            `json:"name"`
	Host     string            `json:"host"`
	Port     int               `json:"port"`
	Params   map[string]string `json:"params,omitempty"` // 协议相关参数（uuid/security/sni/pbk...）
	// RawLink 原始 URI。未知协议原样透传，不丢节点。
	RawLink string `json:"-"`

	// 溯源信息（不参与渲染）
	SourceID    string `json:"source_id,omitempty"`
	SourceName  string `json:"source_name,omitempty"`
	SourceOrder int    `json:"source_order,omitempty"`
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

// OutputPreview 输出订阅的真实数据预览结果（POST outputs/:id/preview 响应）。
type OutputPreview struct {
	OK                bool           `json:"ok"`
	Format            string         `json:"format"`
	NodeCount         int            `json:"node_count"`
	ElapsedMS         int64          `json:"elapsed_ms"`
	ProtocolBreakdown map[string]int `json:"protocol_breakdown"`
	Nodes             []ProxyNode    `json:"nodes"`
	// Skipped 因目标格式不支持而跳过的节点数（如非 Meta 的 Clash 遇 REALITY 节点）
	Skipped int    `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
}
