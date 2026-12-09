export type NetworkType = 'ipv4_only' | 'dual_stack' | 'ipv4_nat' | 'ipv6_only';

export type GFWStatus = 'normal' | 'blocked' | 'unknown';

export interface Server {
  id: string;
  name: string;
  host: string;
  ssh_port?: number;
  auth_type?: string;
  ssh_user?: string;
  network_type: NetworkType;
  nat_port_range: string;
  detected_ipv4?: string;
  detected_ipv6?: string;
  // 地理归属（服务端按detected_ipv4 查询 GeoIP 得到，挂在服务器而非节点：
  // 同一台机器的多个 Xray 节点共享同一个出口 IP）
  country_code?: string;
  country_name?: string;
  geo_resolved_at?: string;
  geo_resolved_ip?: string;
  // VPS 商家与账单续费
  provider?: string;            // 商家/服务商 (如 搬瓦工, RackNerd 等)
  provider_url?: string;        // 商家官网/控制台地址
  billing_price?: number;       // 续费价格
  billing_currency?: string;    // 货币代码 (USD, CNY, EUR 等，默认 USD)
  billing_cycle?: string;       // 账单周期 (monthly, quarterly, semi_annually, annually 等)
  billing_start_at?: string;    // 计费起算日期 (YYYY-MM-DD 或 ISO 字符串)
  expires_at?: string;          // 到期时间 (YYYY-MM-DD 或 ISO 字符串)
  // GFW 阻断检测状态（区分 IPv4 与 IPv6）
  gfw_status_v4?: GFWStatus;
  gfw_status_v6?: GFWStatus;
  gfw_checked_at?: string;
  // 月流量配额与公开状态页可见性
  traffic_limit_bytes?: number;
  traffic_reset_day?: number;
  traffic_calc_mode?: 'both' | 'out' | 'in' | 'max' | string;
  public_visible?: boolean;
  warp_enabled?: boolean;
  stealth_report?: boolean;
  stealth_interval_sec?: number;
  stealth_conn_threshold?: number;
  stealth_no_tunnel?: boolean;
  has_credential?: boolean;
  status: 'online' | 'offline' | 'unknown' | 'unreachable';
  ping_latency_ms: number;
  sort_order?: number;
  last_reported_at?: string;
  created_at: string;
  updated_at: string;
}

export interface AgentInstallInfo {
  server_url: string;
  secret: string;
  node_id?: string;
  server_name?: string;
  install_cmd: string;
  docker_cmd: string;
  windows_cmd?: string;
  version?: string;
}

export interface DiskPartitionInfo {
  mount_point: string;
  device?: string;
  fs_type?: string;
  total: number;
  used: number;
  percent: number;
}

export interface NetInterfaceInfo {
  name: string;
  mac?: string;
  up: boolean;
  loopback?: boolean;
  virtual?: boolean;
  ipv4?: string[];
  ipv6?: string[];
}

export interface TemperatureSensor {
  name: string;
  temperature: number;
}

export interface MetricSample {
  server_id?: string;
  ts: number;
  cpu_percent: number;
  mem_percent: number;
  disk_percent: number;
  load_1: number;
  net_upload_speed: number;
  net_download_speed: number;
  tcp_conn_count: number;
  ping_latency_ms: number;
  gpu_usage: number;
  gpu_mem_percent: number;
  cpu_temp: number;
}

export type PingTaskType = 'icmp' | 'tcp' | 'http';

export interface PingTask {
  id: string;
  name: string;
  type: PingTaskType;
  target: string;
  interval_sec: number;
  timeout_ms: number;
  server_ids: string[];
  enabled: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface PingRecord {
  task_id: string;
  server_id: string;
  ts: number;
  latency_ms: number;
  success: boolean;
}

export interface PingTaskSummary {
  task_id: string;
  task_name: string;
  type: PingTaskType;
  target: string;
  avg_latency_ms: number;
  min_latency_ms: number;
  max_latency_ms: number;
  loss_rate: number;
  total_count: number;
  fail_count: number;
  latest_ms: number;
  records: PingRecord[];
}

export interface PublicStatusConfig {
  enabled: boolean;
  site_title: string;
  site_subtitle: string;
  show_offline_servers: boolean;
  show_ping_charts: boolean;
}

export interface OIDCConfig {
  enabled: boolean;
  provider_name: string;
  issuer_url: string;
  auth_url?: string;
  token_url?: string;
  userinfo_url?: string;
  client_id: string;
  client_secret?: string;
  redirect_url?: string;
  scopes?: string;
  allowed_users?: string[];
  allow_all_users: boolean;
}

export interface ThemePack {
  id: string;
  name: string;
  author?: string;
  version?: string;
  description?: string;
  light?: Record<string, string>;
  dark?: Record<string, string>;
  custom_css?: string;
}

export interface ThemeConfig {
  active_theme_id: string;
  default_mode?: 'light' | 'dark' | 'system';
  custom_packs?: ThemePack[];
}

export interface GPUInfo {
  index: number;
  name: string;
  vendor?: string;
  usage: number;
  mem_total: number;
  mem_used: number;
  mem_percent: number;
  temperature?: number;
  power_draw?: number;
}

export interface ProbeStats {
  server_id: string;
  timestamp: string;
  hostname: string;
  os: string;
  kernel: string;
  arch: string;
  cpu_model: string;
  cpu_cores: number;
  uptime_seconds: number;

  cpu_percent: number;
  mem_total: number;
  mem_used: number;
  mem_percent: number;
  swap_total: number;
  swap_used: number;
  disk_total: number;
  disk_used: number;
  disk_percent: number;
  disk_partitions?: DiskPartitionInfo[];
  net_interfaces?: NetInterfaceInfo[];
  load_1: number;
  load_5: number;
  load_15: number;
  process_count?: number;
  temperatures?: TemperatureSensor[];
  gpus?: GPUInfo[];

  net_upload_speed: number;
  net_download_speed: number;
  net_total_sent: number;
  net_total_recv: number;
  month_total_sent?: number;
  month_total_recv?: number;
  traffic_used_bytes?: number;
  tcp_conn_count: number;

  ping_latency_ms: number;
  xray_active: boolean;
  ssh_reachable: boolean;
  agent_version?: string;
}

export interface XrayNode {
  id: string;
  server_id: string;
  protocol: string;
  core?: 'xray' | 'sing-box';
  transport?: 'tcp' | 'udp-quic' | string;
  listen_port: number;
  uuid: string;
  flow: string;
  server_name: string;
  public_key: string;
  short_id: string;
  port_hopping?: string;
  tls_mode?: 'reality' | 'self_signed' | 'acme' | string;
  domain?: string;
  cf_record_id_v4?: string;
  cf_record_id_v6?: string;
  ddns_enabled?: boolean;
  share_link: string;
  is_running: boolean;
  installed_version?: string;
  last_deployed_at?: string;
}

export interface ServerWithStats {
  server: Server;
  stats?: ProbeStats;
  node?: XrayNode;
  nodes?: XrayNode[];
}

export interface GlobalOverview {
  total_servers: number;
  online_servers: number;
  total_xray_nodes: number;
  active_xray_nodes: number;
  total_upload_speed: number;
  total_download_speed: number;
  total_sent: number;           // 当月实际累计出站流量（以自然日为单位统计）
  total_recv: number;           // 当月实际累计入站流量（以自然日为单位统计）
  expiring_servers?: number;    // 7天内即将到期服务器数量
  expired_servers?: number;     // 已过期服务器数量
  timestamp: number;
}

export interface CloudflareConfig {
  api_token: string;
  zone_id: string;
  zone_name: string;
  domain: string;
}

export interface CloudflareZoneInfo {
  id: string;
  name: string;
  status: string;
}

export interface CloudflareTokenVerifyResult {
  valid: boolean;
  id?: string;
  status?: string;
  not_before?: string;
  expires_on?: string;
  zones?: CloudflareZoneInfo[];
  domain?: string;
  zone_id?: string;
  domain_matched?: boolean;
  domain_error?: string;
  message: string;
}

/** IP 自动维护 (DDNS) 状态 */
export interface DDNSStatus {
  enabled: boolean;
  /** 巡检间隔，单位秒 */
  interval: number;
  last_sync_at: string;
  last_result: string;
  /** 已绑定域名、纳入自动维护的节点数 */
  managed_nodes: number;
  min_interval: number;
  max_interval: number;
  default_interval: number;
}

/** 单个节点的解析同步结果 */
export interface DDNSSyncOutcome {
  node_id: string;
  node_name: string;
  domain: string;
  changed: boolean;
  reason: string;
  error?: string;
  synced_at: string;
}

export interface DDNSSyncResult {
  message?: string;
  checked?: number;
  changed?: number;
  failed?: number;
  outcomes?: DDNSSyncOutcome[];
}

export interface XrayInboundDetail {
  tag: string;
  protocol: string;
  port: number;
  network: string;
  security: string;
  sni?: string;
  uuid?: string;
  flow?: string;
  public_key?: string;
  short_id?: string;
  share_link?: string;
}

export interface XrayServerInfo {
  installed: boolean;
  is_running: boolean;
  version: string;
  binary_path: string;
  config_path: string;
  raw_config: string;
  inbounds: XrayInboundDetail[];
  primary_link: string;
  active_alerts?: string[];
  last_error?: string;
}

export interface IPQualityResult {
  server_id: string;
  server_name: string;
  tested_at: string;
  public_ip: string;
  default_stack?: 'ipv4' | 'ipv6';
  network_interfaces?: string;
  has_ipv4?: boolean;
  ipv4?: string;
  ipv4_is_songzhong?: boolean;
  ipv4_songzhong_reason?: string;
  ipv4_google_region?: string;
  ipv4_youtube_region?: string;
  ipv4_youtube_premium?: boolean;
  has_ipv6?: boolean;
  ipv6?: string;
  ipv6_is_songzhong?: boolean;
  ipv6_songzhong_reason?: string;
  ipv6_google_region?: string;
  ipv6_youtube_region?: string;
  ipv6_youtube_premium?: boolean;
  is_songzhong: boolean;
  songzhong_reason: string;
  google_region: string;
  youtube_premium: boolean;
  youtube_region: string;
  country: string;
  country_code: string;
  region_name: string;
  city: string;
  isp: string;
  asn: string;
  ip_type: string;
  cf_colo: string;
  cf_warp: string;
  openai_status: string;
  netflix_status: string;
  disney_status: string;
  duration_ms: number;
}

export interface PortCheckResult {
  port: number;
  protocol: string;
  status: 'open' | 'closed' | 'timeout' | 'unconfirmed' | 'error';
  latency_ms: number;
  local_listen?: boolean | null;
  diagnosis: string;
  error?: string;
}

export interface ConnectivityCheckResponse {
  target_host: string;
  tested_at: string;
  results: PortCheckResult[];
  summary: string;
  duration_ms: number;
}

export interface XrayProbeResult {
  success: boolean;
  latency_ms: number;
  handshake_ms: number;
  http_status?: number;
  target_host: string;
  target_port: number;
  protocol: string;
  diagnosis: string;
  error?: string;
}

export interface BrowserProbeResult {
  status: 'reachable' | 'blocked' | 'timeout' | 'error';
  latency_ms: number;
  target_host: string;
  target_port: number;
  diagnosis: string;
  tested_at: string;
}

export interface GFWPortResult {
  port: number;
  overseas_open: boolean;
  china_open?: boolean;
  status: GFWStatus;
  latency_ms?: number;
}

export interface BrowserExitInfo {
  ip: string;
  country_code: string;
  country?: string;
  is_china: boolean;
  source: string;
}

export interface GFWCheckTargetResult {
  ip: string;
  ip_version: 'v4' | 'v6';
  overseas_open: boolean;
  china_open?: boolean;
  status: GFWStatus;
  latency_ms?: number;
  diagnosis: string;
  port_results?: GFWPortResult[];
}

export interface GFWCheckResponse {
  server_id: string;
  checked_at: string;
  ports_checked: number[];
  udp_ports_skipped?: number[];
  client_ip?: string;
  client_country?: string;
  browser_exit?: BrowserExitInfo;
  proxy_warning?: string;
  browser_probe_skipped?: boolean;
  v4_result?: GFWCheckTargetResult;
  v6_result?: GFWCheckTargetResult;
  summary: string;
}


/** One teardown stage reported by the dual-sided host purge. */
export interface PurgeStep {
  stage: string;
  status: 'done' | 'skipped' | 'failed';
  detail?: string;
}

/** Full report returned by DELETE /api/v1/servers/:id. */
export interface PurgeResult {
  message: string;
  steps: PurgeStep[];
  warnings?: string[];
}

/* ============================================================
 * 订阅转换（Subscription Conversion）
 * 对应后端：internal/subscriber、internal/model/subscriber.go
 * ============================================================ */

export interface SubscriptionSource {
  id: string;
  name: string;
  /** 节点前缀：拼接在该源下全部节点名称前面 */
  prefix?: string;
  source_type: 'remote' | 'builtin_xray';
  /** 脱敏后的上游 URL，仅作展示；编辑时需重新输入 */
  url_masked?: string;
  format: 'auto' | 'v2ray' | 'clash' | 'singbox';
  enabled: boolean;
  sort_order: number;
  request_headers?: string;
  timeout_sec: number;
  /** 请求网络代理模式：direct(直连) | auto(自动优选节点) | node:<id>(指定节点) */
  proxy_mode?: string;
  /** 节点测活网络模式：direct(直连) | follow(跟随请求网络) | auto(自动海外节点池) | node:<id>(指定节点) */
  probe_mode?: string;
  last_status: 'never' | 'ok' | 'error';
  last_error?: string;
  last_userinfo?: string;
  node_count: number;
  last_fetch_at?: string;
  last_success_at?: string;
  created_at: string;
  updated_at: string;
}

export interface AvailableProxyNode {
  id: string;
  name: string;
  country_code: string;
  latency_ms: number;
}

export interface ConversionRule {
  id: string;
  name: string;
  description?: string;
  include_keywords: string;
  exclude_keywords: string;
  protocols: string;
  filter_expired: boolean;
  filter_invalid?: boolean;
  filter_emoji?: boolean;
  dedup_by: 'host_port' | 'full_link' | 'name';
  rename_template?: string;
  keep_original_name: boolean;
  sort_by: 'source' | 'name' | 'region';
  max_nodes: number;
  sort_order: number;
  /** @deprecated 早期 JavaScript 转换脚本字段（已废弃，保留仅供兼容历史反序列化） */
  script?: string;
  /** 该规则生效时把本系统自建节点并入节点集合（多规则时任一勾选即并入） */
  embed_local_nodes: boolean;
  /** 附加前置代理 (dialer-proxy)，指定后该规则匹配的节点均走此前置代理转发 */
  dialer_proxy?: string;
  created_at: string;
  updated_at: string;
}

/** 分流规则：决定一份订阅的策略组与路由规则怎么生成 */
export interface SubProfile {
  id: string;
  name: string;
  description?: string;
  /** 策略组定义，按声明顺序输出 */
  groups: ProxyGroupDef[];
  /** 分流规则，形如 DOMAIN-SUFFIX,google.com,节点选择；顺序即优先级 */
  rules: string[];
  /** 远端规则集，供 RULE-SET 规则引用 */
  rule_providers: RuleProviderDef[];
  created_at: string;
  updated_at: string;
}

export type SubProxyGroupType = 'select' | 'url-test' | 'fallback' | 'load-balance' | 'relay';

export interface ProxyGroupDef {
  name: string;
  type: SubProxyGroupType;
  /** 显式成员：其它组名或内置策略（DIRECT / REJECT），排在筛选出的节点之前 */
  includes: string[];
  /** 范围模式：全部节点 (all) | 仅自建 (self) | 条件筛选 (rule) */
  scope_mode?: 'all' | 'self' | 'rule';
  /** 仅匹配系统内全部自建节点（完全隔离机场节点） */
  only_self_built?: boolean;
  /** 名称筛选正则（对重命名后的节点名求值） */
  filter?: string;
  /** 名称排除正则，优先级高于 filter */
  exclude?: string;
  /** 协议白名单，如 ['vless','trojan'] */
  protocols?: string[];
  /** 地区码白名单，如 ['HK','JP'] */
  regions?: string[];
  /** 排除送中节点（被 Google / YouTube 识别为中国大陆的受限节点） */
  exclude_songzhong?: boolean;
  /** 排除未存活或无法连通的节点 */
  exclude_invalid?: boolean;
  /** 包含需要前置代理（dialer-proxy / detour）才能连通的节点 */
  include_fronting?: boolean;
  /** 测速地址（url-test / fallback / load-balance 必填） */
  url?: string;
  interval?: number;
  tolerance?: number;
  /** 前置代理 / 链式跳板（dialer-proxy），指定后该策略组的所有落地节点均经由此前置代理转发 */
  dialer_proxy?: string;
}

export interface RuleProviderDef {
  name: string;
  type?: 'http' | 'file' | 'inline';
  behavior?: 'domain' | 'ipcidr' | 'classical';
  format?: 'yaml' | 'text' | 'mrs';
  url?: string;
  path?: string;
  interval?: number;
  /** 默认 true：关闭后客户端启动时会同步拉取，URL 不可达将导致客户端起不来 */
  lazy?: boolean;
}

export interface SubscriptionOutput {
  id: string;
  name: string;
  format: 'v2ray' | 'clash' | 'clash_meta' | 'singbox' | 'shoes';
  source_ids: string[];
  /** 引用 conversion_rules.id 的数组（多对多），按各规则 sort_order 串行执行 */
  rule_ids: string[];
  /** 引用 sub_profiles.id；空串表示用内置默认方案（主组 + 自动组 + MATCH） */
  profile_id?: string;
  strip_prefix: string;
  strip_emoji?: boolean;
  cache_ttl_sec: number;
  enabled: boolean;
  hit_count: number;
  last_access_at?: string;
  traffic_limit_bytes?: number;
  traffic_used_bytes?: number;
  traffic_expire_at?: string | null;
  over_quota_action?: 'block' | 'notice';
  traffic_reset_day?: number;
  traffic_last_reset_at?: string | null;
  /** 服务端拼装的完整订阅链接 */
  sub_url?: string;
  created_at: string;
  updated_at: string;
}

/** 预览返回的单个节点（后端 ProxyNode 的 JSON 投影） */
export interface SubPreviewNode {
  protocol: string;
  name: string;
  host: string;
  port: number;
  source_id?: string;
  source_name?: string;
  source_order?: number;
  is_alive?: boolean;
  latency_ms?: number;
  check_error?: string;
  is_songzhong?: boolean;
  songzhong_reason?: string;
  weight?: number;
  is_builtin?: boolean;
  /** 前置代理 (dialer-proxy / detour) */
  dialer_proxy?: string;
  /** 标记该节点需要前置代理才能连通（跳过直接巡检） */
  requires_fronting?: boolean;
  /** 标记该节点为住宅宽带/家宽节点 */
  is_residential?: boolean;
  checked_at?: string;
  is_traffic_info?: boolean;
}

/** 节点巡检任务执行状态与汇总统计 */
export interface NodePatrolReport {
  last_patrol_at?: string;
  is_patrolling?: boolean;
  total_nodes?: number;
  alive_nodes?: number;
  dead_nodes?: number;
  songzhong_nodes?: number;
  avg_latency_ms?: number;
  duration_ms?: number;
  patrol_interval_s?: number;
}

/** GET /api/v1/subscriptions/nodes 响应 */
export interface SubNodesResponse {
  ok: boolean;
  total: number;
  alive_count: number;
  dead_count: number;
  songzhong_count: number;
  avg_latency: number;
  nodes: SubPreviewNode[];
  patrol?: NodePatrolReport;
}

/** POST /api/v1/subscriptions/nodes/detect 响应 */
export interface SubNodesDetectResponse {
  ok: boolean;
  node_count: number;
  message: string;
}

/** POST /api/v1/subscriptions/nodes/patrol 响应 */
export interface SubNodesPatrolResponse {
  ok: boolean;
  message: string;
  patrol?: NodePatrolReport;
}

/** POST /api/v1/subscriptions/sources/:id/preview 响应 */
export interface SubSourcePreview {
  ok: boolean;
  format_detected: string;
  node_count: number;
  elapsed_ms: number;
  protocol_breakdown: Record<string, number>;
  samples: SubPreviewNode[];
  userinfo?: string;
  error?: string;
  truncated?: boolean;
}

export interface SubOutputSourceStatus {
  id: string;
  name: string;
  type?: string;
  node_count?: number;
  status: 'ok' | 'cached_fallback' | 'error' | 'disabled' | 'not_found';
  error?: string;
}

/** POST /api/v1/subscriptions/outputs/:id/preview 响应 */
export interface SubOutputPreview {
  ok: boolean;
  format: string;
  node_count: number;
  elapsed_ms: number;
  protocol_breakdown: Record<string, number>;
  nodes: SubPreviewNode[];
  /** 输出订阅所引用的每个订阅源的抓取状态与并入节点数 */
  source_breakdown?: SubOutputSourceStatus[];
  skipped?: number;
  /** 转换期告警：渲染期调和与自定义脚本阶段（超时/抛错/返回非法/console 输出） */
  warnings?: string[];
  error?: string;
}

/* ============================================================
 * 线路测试 (China Return Route Detection)
 * ============================================================ */

export type RouteCarrier = 'telecom' | 'unicom' | 'mobile';

export interface RouteHop {
  hop: number;
  ip: string;
  hostname?: string;
  asn?: string;
  isp?: string;
  latency_ms: number;
}

export interface RouteTargetResult {
  carrier: RouteCarrier;
  carrier_name: string;
  city: string;
  target_ip: string;
  line_code: string;
  line_name: string;
  is_premium: boolean;
  latency_ms: number;
  hop_count: number;
  hops?: RouteHop[];
  status: 'success' | 'timeout' | 'error';
  error?: string;
}

export interface CarrierRouteSummary {
  carrier: RouteCarrier;
  carrier_name: string;
  line_code: string;
  line_name: string;
  is_premium: boolean;
  avg_latency: number;
}

export interface ServerRouteTestResult {
  server_id: string;
  server_name?: string;
  tested_at: string;
  overall_summary: string;
  carrier_summaries: CarrierRouteSummary[];
  results: RouteTargetResult[];
}

/* ============================================================
 * NodeQuality (NQ) 一键无痕综合测评
 * ============================================================ */

export interface NQTestOptions {
  hardware_mode: 'y' | 'f' | 'v' | 'n';
  ip_quality_mode: 'y' | 'n';
  net_quality_mode: 'y' | 'l' | 'n';
  backroute_mode: 'y' | 'n';
  ip_version: '' | '4' | '6';
  language: 'cn' | 'en';
}

export interface NQTestResult {
  id: string;
  server_id: string;
  server_name: string;
  status: 'running' | 'completed' | 'failed' | 'cancelled';
  stage: string;
  options: NQTestOptions;
  report_url?: string;
  raw_output?: string;
  error?: string;
  started_at: string;
  finished_at?: string;
  duration_ms: number;
}

export interface NQTestStatusResponse {
  running: boolean;
  current?: NQTestResult | null;
  latest?: NQTestResult | null;
  history: NQTestResult[];
}

/* ============================================================
 * 告警与通知 (Alerts & Notifications)
 * ============================================================ */

export interface NotificationConfig {
  telegram_enabled: boolean;
  telegram_bot_token: string;
  telegram_chat_id: string;
  telegram_api_host?: string;

  webhook_enabled: boolean;
  webhook_url: string;
  webhook_secret?: string;

  notify_on_server_offline: boolean;
  notify_on_server_online: boolean;
  notify_on_server_expiry: boolean;

  notify_on_resource_alert?: boolean;
  cpu_alert_threshold?: number;
  mem_alert_threshold?: number;
  disk_alert_threshold?: number;
  load_alert_threshold?: number;
  resource_alert_duration_sec?: number;
  resource_alert_cooldown_min?: number;

  notify_on_traffic_quota?: boolean;
  traffic_quota_threshold_pct?: number;
}

export interface NotificationChannelResult {
  success: boolean;
  error?: string;
}

export interface NotificationTestResult {
  success: boolean;
  telegram?: NotificationChannelResult;
  webhook?: NotificationChannelResult;
}

/* ============================================================
 * 终端分享 (Terminal Share for AI Diagnosis)
 * ============================================================ */

export interface TerminalShareSession {
  token: string;
  server_id: string;
  server_name: string;
  expires_at: string;
  created_at: string;
  created_by: string;
  duration_minutes: number;
}

export interface CreateTerminalShareResponse {
  token: string;
  server_id: string;
  server_name: string;
  expires_at: string;
  created_at: string;
  duration_minutes: number;
  share_url: string;
  api_exec_url: string;
}

export interface TerminalShareInfoResponse {
  valid: boolean;
  token: string;
  server_id: string;
  server_name: string;
  created_at: string;
  expires_at: string;
  remaining_seconds: number;
  agent_online: boolean;
  error?: string;
}

export interface ExecShareCommandResponse {
  output: string;
  exit_code: number;
  duration_ms: number;
  error?: string;
}

/* ============================================================
 * 订阅转换 AI 助手 (Subscription AI Agent & MCP)
 * ============================================================ */

export interface AIAgentConfig {
  base_url: string;
  api_key?: string;
  model: string;
  context_window: number;
  max_output_tokens: number;
  temperature: number;
  headers?: string;
  prompt_version?: string;
}

export interface AgentPlanStep {
  seq: number;
  skill: string;
  params: any;
  reason: string;
  impact: 'new' | 'update';
  reversible: boolean;
  cancelled?: boolean;
}

export interface AgentPlan {
  plan_id: string;
  summary: string;
  steps: AgentPlanStep[];
  warnings?: string[];
  missing_info?: string[];
}

export interface AgentAskOption {
  label: string;
  value: string;
  description?: string;
}

export interface AgentAsk {
  question: string;
  param_key: string;
  options?: AgentAskOption[];
  allow_custom: boolean;
}

export interface AgentToolProgress {
  skill: string;
  status: 'running' | 'success' | 'error';
  summary: string;
  duration_ms?: number;
}

export interface AgentMessage {
  role: 'system' | 'user' | 'assistant' | 'tool';
  content?: string;
  name?: string;
  tool_call_id?: string;
}

export interface AgentChatResponse {
  session_id: string;
  trace_id: string;
  role: string;
  content: string;
  tool_progress?: AgentToolProgress[];
  plan?: AgentPlan;
  ask?: AgentAsk;
  preview?: SubOutputPreview;
  sub_url?: string;
  tokens_used?: number;
  error?: string;
}

export interface AgentMCPToken {
  id: string;
  user_id: string;
  token_prefix: string;
  plain_token?: string;
  scope: 'readonly' | 'readwrite';
  ttl_sec: number;
  expires_at: string;
  note: string;
  last_used_at?: string;
  revoked_at?: string;
  created_at: string;
}

export interface AgentConfirmation {
  confirm_id: string;
  token_id: string;
  plan_digest: string;
  plan_data: string;
  status: 'pending' | 'approved' | 'consumed' | 'rejected' | 'expired';
  expires_at: string;
  created_at: string;
}

/* ============================================================
 * 脚本库 (Shell Script Library & Subscriptions)
 * ============================================================ */

export type ScriptSourceType = 'manual' | 'import' | 'subscription';

export interface ShellScript {
  id: string;
  name: string;
  description: string;
  content: string;
  tags: string;
  source_type: ScriptSourceType;
  subscription_id?: string;
  source_url?: string;
  remote_key?: string;
  content_hash: string;
  created_at: string;
  updated_at: string;
}

export type ScriptSubStatus = 'never' | 'ok' | 'unchanged' | 'error';

export interface ScriptSubscription {
  id: string;
  name: string;
  url: string;
  enabled: boolean;
  auto_update: boolean;
  update_interval_min: number;
  last_sync_at?: string;
  last_success_at?: string;
  last_status: ScriptSubStatus;
  last_error?: string;
  last_etag?: string;
  script_count: number;
  created_at: string;
  updated_at: string;
}

export interface ScriptExecution {
  id: string;
  script_id: string;
  script_name: string;
  server_id: string;
  server_name: string;
  channel: 'agent' | 'ssh' | string;
  args?: string;
  exit_code: number;
  output: string;
  status: 'success' | 'failed';
  error?: string;
  duration_ms: number;
  created_at: string;
}

/* ============================================================
 * 运维自动化与批量编排 (Fleet Ops, Cron & Self-Healing)
 * ============================================================ */

export type FleetActionType =
  | 'run_script'
  | 'clean_disk'
  | 'upgrade_agent'
  | 'restart_proxy'
  | 'gfw_check';

export type FleetJobStatus = 'running' | 'success' | 'partial' | 'failed';
export type FleetItemStatus = 'pending' | 'running' | 'success' | 'failed' | 'skipped';

export interface FleetRunRequest {
  action: FleetActionType;
  script_id?: string;
  args?: string;
  server_ids?: string[];
  country_codes?: string[];
  online_only?: boolean;
  concurrency?: number;
  timeout_sec?: number;
}

export interface FleetJobItem {
  id: string;
  job_id: string;
  server_id: string;
  server_name: string;
  server_host: string;
  channel: string;
  status: FleetItemStatus;
  exit_code: number;
  output: string;
  error?: string;
  duration_ms: number;
  started_at?: string;
  finished_at?: string;
}

export interface FleetJob {
  id: string;
  trigger_source: 'manual' | 'cron' | string;
  cron_task_id?: string;
  action: FleetActionType | string;
  script_id?: string;
  script_name?: string;
  args?: string;
  total_count: number;
  success_count: number;
  failed_count: number;
  skipped_count: number;
  concurrency: number;
  timeout_sec: number;
  status: FleetJobStatus;
  started_at: string;
  finished_at?: string;
  items?: FleetJobItem[];
}

export interface OpsCronTask {
  id: string;
  name: string;
  description: string;
  cron_expr: string;
  action: FleetActionType;
  script_id?: string;
  args?: string;
  server_ids: string[];
  country_codes: string[];
  online_only: boolean;
  timeout_sec: number;
  concurrency: number;
  enabled: boolean;
  notify_on_failure: boolean;
  notify_on_success: boolean;
  last_run_at?: string;
  next_run_at?: string;
  last_status: string;
  last_summary?: string;
  last_job_id?: string;
  created_at: string;
  updated_at: string;
}

export type HealTriggerType =
  | 'disk_high'
  | 'cpu_high'
  | 'mem_high'
  | 'load_high'
  | 'proxy_down'
  | 'server_offline'
  | 'server_online'
  | 'gfw_blocked'
  | 'ping_loss_high';

export type HealActionType =
  | 'clean_disk'
  | 'restart_proxy'
  | 'run_script'
  | 'collect_diag_notify'
  | 'disable_sub_node'
  | 'stop_proxy';

export type HealRiskLevel = 'safe' | 'mutating';
export type HealExecMode = 'auto' | 'confirm' | 'dry_run';
export type HealRunStatus =
  | 'pending_approval'
  | 'running'
  | 'success'
  | 'failed'
  | 'dry_run'
  | 'rejected'
  | 'skipped';

export interface HealRule {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  trigger_type: HealTriggerType;
  threshold: number;
  duration_sec: number;
  server_ids: string[];
  country_codes: string[];
  action: HealActionType;
  script_id?: string;
  args?: string;
  risk_level: HealRiskLevel;
  exec_mode: HealExecMode;
  cooldown_min: number;
  max_daily_runs: number;
  notify: boolean;
  last_fired_at?: string;
  created_at: string;
  updated_at: string;
}

export interface HealRun {
  id: string;
  rule_id: string;
  rule_name: string;
  server_id: string;
  server_name: string;
  trigger_type: HealTriggerType | string;
  trigger_reason: string;
  action: HealActionType | string;
  risk_level: HealRiskLevel;
  exec_mode: HealExecMode;
  status: HealRunStatus;
  output: string;
  error?: string;
  duration_ms: number;
  approved_by?: string;
  approved_at?: string;
  created_at: string;
  finished_at?: string;
}

export interface AutomationSummary {
  pending_approvals: number;
  enabled_rules: number;
  total_rules: number;
  enabled_cron_tasks: number;
  total_cron_tasks: number;
  today_heal_runs: number;
  today_heal_success: number;
  today_heal_failed: number;
}

/* ============================================================
 * 节点级 WARP 出站分流 (Per-Server Cloudflare WARP)
 * ============================================================ */

export interface ServerWARPConfig {
  enabled: boolean;
  mode: 'wireguard' | 'socks5';
  route_mode: 'domains' | 'global';
  presets: string[];
  custom_domains: string[];
  socks_addr?: string;
  socks_user?: string;
  socks_pass?: string;
  has_socks_pass?: boolean;
  wg_endpoint?: string;
  wg_private_key?: string;
  has_wg_private_key?: boolean;
  wg_public_key?: string;
  wg_address_v4?: string;
  wg_address_v6?: string;
  wg_reserved?: number[];
  wg_mtu?: number;
}



