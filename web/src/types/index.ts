export type NetworkType = 'ipv4_only' | 'dual_stack' | 'ipv4_nat' | 'ipv6_only';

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
  has_credential?: boolean;
  status: 'online' | 'offline' | 'unknown' | 'unreachable';
  ping_latency_ms: number;
  created_at: string;
  updated_at: string;
}

export interface AgentInstallInfo {
  server_url: string;
  secret: string;
  install_cmd: string;
  docker_cmd: string;
  version?: string;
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
  load_1: number;
  load_5: number;
  load_15: number;

  net_upload_speed: number;
  net_download_speed: number;
  net_total_sent: number;
  net_total_recv: number;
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
  listen_port: number;
  uuid: string;
  flow: string;
  server_name: string;
  public_key: string;
  short_id: string;
  domain?: string;
  cf_record_id_v4?: string;
  cf_record_id_v6?: string;
  share_link: string;
  is_running: boolean;
  installed_version?: string;
  last_deployed_at?: string;
}

export interface ServerWithStats {
  server: Server;
  stats?: ProbeStats;
  node?: XrayNode;
}

export interface GlobalOverview {
  total_servers: number;
  online_servers: number;
  total_xray_nodes: number;
  active_xray_nodes: number;
  total_upload_speed: number;
  total_download_speed: number;
  total_sent: number;
  total_recv: number;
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
  status: 'open' | 'closed' | 'timeout' | 'error';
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

