import {
  Server,
  GFWStatus,
  GFWCheckResponse,
  ServerWithStats,
  XrayProbeResult,
  BrowserProbeResult,
  SubscriptionSource,
  SubSourcePreview,
  ConversionRule,
  SubProfile,
  SubscriptionOutput,
  SubOutputPreview,
  SubNodesResponse,
  SubNodesDetectResponse,
  SubNodesPatrolResponse,
  ServerRouteTestResult,
  TerminalShareSession,
  CreateTerminalShareResponse,
  TerminalShareInfoResponse,
  ExecShareCommandResponse,
} from '../types';

const TOKEN_KEY = 'qy_token';

export const getAuthToken = (): string | null => {
  return localStorage.getItem(TOKEN_KEY);
};

export const setAuthToken = (token: string): void => {
  localStorage.setItem(TOKEN_KEY, token);
};

export const removeAuthToken = (): void => {
  localStorage.removeItem(TOKEN_KEY);
};

export const apiFetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
  const token = getAuthToken();
  const headers = new Headers(init?.headers || {});

  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const response = await fetch(input, {
    ...init,
    headers,
  });

  const urlStr = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
  if (response.status === 401 && !urlStr.includes('/api/v1/auth/login')) {
    removeAuthToken();
    window.dispatchEvent(new CustomEvent('qy-auth-unauthorized'));
  }

  return response;
};

/**
 * Standard typed JSON request wrapper with unified error propagation.
 */
export async function requestJson<T>(
  input: RequestInfo | URL,
  init?: RequestInit,
  defaultErrMsg = '请求失败'
): Promise<T> {
  const res = await apiFetch(input, init);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || defaultErrMsg);
  }
  return res.json();
}

export async function requestPostJson<T>(
  url: string,
  body?: any,
  defaultErrMsg = '请求失败'
): Promise<T> {
  return requestJson<T>(
    url,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: body !== undefined ? (typeof body === 'string' ? body : JSON.stringify(body)) : undefined,
    },
    defaultErrMsg
  );
}

export async function requestPutJson<T>(
  url: string,
  body?: any,
  defaultErrMsg = '请求失败'
): Promise<T> {
  return requestJson<T>(
    url,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: body !== undefined ? (typeof body === 'string' ? body : JSON.stringify(body)) : undefined,
    },
    defaultErrMsg
  );
}

export async function requestDelete(
  url: string,
  defaultErrMsg = '删除失败'
): Promise<void> {
  const res = await apiFetch(url, { method: 'DELETE' });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || defaultErrMsg);
  }
}

export const getWsUrl = (path: string, params?: Record<string, string | number>): string => {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const url = new URL(`${protocol}//${window.location.host}${path}`);

  if (params) {
    Object.entries(params).forEach(([k, v]) => {
      url.searchParams.set(k, String(v));
    });
  }

  const token = getAuthToken();
  if (token) {
    url.searchParams.set('token', token);
  }

  return url.toString();
};

export const checkAuth = async (): Promise<{ authenticated: boolean; username?: string }> => {
  const token = getAuthToken();
  if (!token) {
    return { authenticated: false };
  }

  try {
    const res = await fetch('/api/v1/auth/status', {
      headers: {
        Authorization: `Bearer ${token}`,
      },
    });
    if (!res.ok) {
      removeAuthToken();
      return { authenticated: false };
    }
    const data = await res.json();
    if (!data.authenticated) {
      removeAuthToken();
    }
    return data;
  } catch (e) {
    console.error('检查登录状态失败:', e);
    return { authenticated: false };
  }
};

export const login = async (username: string, password: string): Promise<{ token: string; username: string }> => {
  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password }),
  });

  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || '登录失败');
  }

  setAuthToken(data.token);
  return data;
};

export const logout = async (): Promise<void> => {
  try {
    await apiFetch('/api/v1/auth/logout', { method: 'POST' });
  } catch {
    // ignore
  } finally {
    removeAuthToken();
    window.dispatchEvent(new CustomEvent('qy-auth-unauthorized'));
  }
};

/* ============================================================
 * IP 质量检测与防送中 API
 * ============================================================ */

export const getServerIPQuality = (serverId: string): Promise<any> => {
  return requestJson(`/api/v1/servers/${serverId}/quality-test`, undefined, '获取 IP 质量检测结果失败');
};

export const runServerIPQualityTest = (serverId: string): Promise<any> => {
  return requestPostJson(`/api/v1/servers/${serverId}/quality-test`, undefined, '执行 IP 质量与送中检测失败');
};

export interface LocationShieldStatus {
  server_id: string;
  enabled: boolean;
  supported: boolean;
  message: string;
}

export const getServerLocationShield = (serverId: string): Promise<LocationShieldStatus> => {
  return requestJson(`/api/v1/servers/${serverId}/location-shield`, undefined, '获取防送中熔断规则状态失败');
};

export const setServerLocationShield = (
  serverId: string,
  action: 'enable' | 'disable'
): Promise<LocationShieldStatus> => {
  return requestPostJson(`/api/v1/servers/${serverId}/location-shield`, { action }, '配置防送中熔断规则失败');
};

export interface IPStackState {
  /** 该协议族当前是否可以正常出网 */
  enabled: boolean;
  /** 主机环境是否支持对该协议族做此操作 */
  supported: boolean;
  /** 该协议族是否承载着面板与主机的管理通道，禁用它会切断连接 */
  control_channel: boolean;
  /** 补充说明（探测失败原因等） */
  detail?: string;
}

export interface ServerIPStackStatus {
  server_id: string;
  ipv4: IPStackState;
  ipv6: IPStackState;
  message: string;
}

export const getServerIPStack = (serverId: string): Promise<ServerIPStackStatus> => {
  return requestJson(`/api/v1/servers/${serverId}/ip-stack`, undefined, '获取协议栈出口状态失败');
};

export const setServerIPStack = (
  serverId: string,
  family: 'ipv4' | 'ipv6',
  action: 'enable' | 'disable'
): Promise<ServerIPStackStatus> => {
  return requestPostJson(
    `/api/v1/servers/${serverId}/ip-stack`,
    { family, action },
    '配置协议栈出口开关失败'
  );
};

export interface SongzhongInjectResult {
  success: boolean;
  server_id: string;
  target_country: string;
  search_code: string;
  ncr_code: string;
  current_g_loc?: string;
  current_yt_gl?: string;
  message: string;
}

export const runSongzhongInject = (
  serverId: string,
  targetCountry?: string
): Promise<SongzhongInjectResult> => {
  return requestPostJson(
    `/api/v1/servers/${serverId}/songzhong-inject`,
    { target_country: targetCountry },
    '执行送中洗白注入任务失败'
  );
};

/* ============================================================
 * 线路测试 API (China Return Route Detection)
 * ============================================================ */

export const getServerRouteTest = (serverId: string): Promise<ServerRouteTestResult | { tested: false }> => {
  return requestJson(`/api/v1/servers/${serverId}/route-test`, undefined, '获取线路测试结果失败');
};

export const runServerRouteTest = (serverId: string): Promise<ServerRouteTestResult> => {
  return requestPostJson(`/api/v1/servers/${serverId}/route-test`, undefined, '执行线路测试失败');
};

/* ============================================================
 * 连通性测试 API
 * ============================================================ */

export const checkServerConnectivity = (
  serverId: string,
  params: { ports?: string; timeout_ms?: number; check_local?: boolean; target_host?: string }
): Promise<any> => {
  return requestPostJson(`/api/v1/servers/${serverId}/connectivity-check`, params, '端口连通性检查失败');
};

export const checkNetworkConnectivity = (
  targetHost: string,
  ports: string,
  timeoutMs?: number
): Promise<any> => {
  return requestPostJson(
    '/api/v1/network/connectivity-check',
    { target_host: targetHost, ports, timeout_ms: timeoutMs },
    '端口连通性检查失败'
  );
};

export const probeXrayNode = (serverId: string): Promise<XrayProbeResult> => {
  return requestPostJson(`/api/v1/servers/${serverId}/xray/probe`, undefined, '节点连通性测试失败');
};

export const probeBrowserToNode = async (
  host: string,
  port: number,
  timeoutMs = 3500
): Promise<BrowserProbeResult> => {
  const testedAt = new Date().toISOString();
  if (!host || !port) {
    return {
      status: 'error',
      latency_ms: 0,
      target_host: host || '',
      target_port: port || 0,
      diagnosis: '探测目标地址或端口为空',
      tested_at: testedAt,
    };
  }
  const start = performance.now();
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);

  const formattedHost = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
  const targetUrl = `https://${formattedHost}:${port}/__probe_${Date.now()}`;

  try {
    await fetch(targetUrl, {
      mode: 'no-cors',
      signal: controller.signal,
      cache: 'no-store',
    });
    clearTimeout(timer);
    const duration = Math.round(performance.now() - start);
    return {
      status: 'reachable',
      latency_ms: duration,
      target_host: host,
      target_port: port,
      diagnosis: '本地网络可直连节点端口，TLS 握手响应正常',
      tested_at: testedAt,
    };
  } catch (err: any) {
    clearTimeout(timer);
    const duration = Math.round(performance.now() - start);
    if (err.name === 'AbortError' || duration >= timeoutMs - 50) {
      return {
        status: 'timeout',
        latency_ms: duration,
        target_host: host,
        target_port: port,
        diagnosis: `本地直连超时 (>${timeoutMs}ms)，可能存在网络丢包、防火墙拦截或该端口被阻断`,
        tested_at: testedAt,
      };
    }
    return {
      status: 'reachable',
      latency_ms: duration,
      target_host: host,
      target_port: port,
      diagnosis: '本地网络与节点端口握手通信正常 (端口双向可达)',
      tested_at: testedAt,
    };
  }
};

/* ============================================================
 * GFW 阻断检测 API (脱敏安全路由与双向容错机制)
 * ============================================================ */

export const checkServerGFW = async (
  serverId: string,
  customProbeUrl?: string
): Promise<GFWCheckResponse> => {
  try {
    return await requestPostJson<GFWCheckResponse>(
      `/api/v1/servers/${serverId}/block-check`,
      { custom_probe_url: customProbeUrl },
      '阻断检测失败'
    );
  } catch (err: any) {
    // 兼容旧版服务端路由
    if (err.message && (err.message.includes('404') || err.message.includes('Not Found') || err.message.includes('Method not allowed'))) {
      return requestPostJson<GFWCheckResponse>(
        `/api/v1/servers/${serverId}/gfw-check`,
        { custom_probe_url: customProbeUrl },
        'GFW 阻断检测失败'
      );
    }
    throw err;
  }
};

export const reportServerGFWStatus = async (
  serverId: string,
  data: { ipv4_status?: GFWStatus; ipv6_status?: GFWStatus; reason?: string }
): Promise<{ success: boolean; server: Server }> => {
  try {
    return await requestPostJson<{ success: boolean; server: Server }>(
      `/api/v1/servers/${serverId}/block-status`,
      data,
      '同步阻断状态失败'
    );
  } catch (err: any) {
    if (err.message && (err.message.includes('404') || err.message.includes('Not Found'))) {
      return requestPostJson<{ success: boolean; server: Server }>(
        `/api/v1/servers/${serverId}/gfw-status`,
        data,
        '同步 GFW 状态失败'
      );
    }
    throw err;
  }
};

export const runFullGFWDetection = async (
  item: ServerWithStats,
  customProbeUrl?: string
): Promise<GFWCheckResponse> => {
  // 1. 发起服务端海外与双向测活（若因明文 HTTP 审查、广告拦截插件或网络问题导致服务端调用受阻，自动降级为本地客户端纯直连探测）
  let serverRes: GFWCheckResponse;
  let serverCheckFailed = false;
  try {
    serverRes = await checkServerGFW(item.server.id, customProbeUrl);
  } catch (err: any) {
    serverCheckFailed = true;
    serverRes = {
      server_id: item.server.id,
      checked_at: new Date().toISOString() as any,
      ports_checked: item.node?.listen_port ? [item.node.listen_port] : [443],
      summary: '服务端握手测试受阻，已降级为本地直连探测模式',
    };
  }

  // 2. Perform client browser probe for domestic reachability
  const primaryPort = serverRes.ports_checked?.[0] || item.node?.listen_port || 443;
  let v4 = item.server.detected_ipv4?.trim() || (!item.server.host.includes(':') ? item.server.host.trim() : '');
  let v6 = item.server.detected_ipv6?.trim() || (item.server.host.includes(':') ? item.server.host.trim() : '');

  // 若未获取到 detected_ipv4/v6，但 host 存在，回退到 host 作为直接探测目标
  if (!v4 && !v6 && item.server.host?.trim()) {
    const rawHost = item.server.host.trim();
    if (rawHost.includes(':')) {
      v6 = rawHost;
    } else {
      v4 = rawHost;
    }
  }

  const netType = item.server.network_type;
  const hasV4 = netType !== 'ipv6_only' && !!v4;
  const hasV6 = netType !== 'ipv4_only' && netType !== 'ipv4_nat' && !!v6;

  let v4Status: GFWStatus = serverRes.v4_result?.status || 'unknown';
  let v6Status: GFWStatus = serverRes.v6_result?.status || 'unknown';

  if (hasV4 && v4) {
    try {
      const probeRes = await probeBrowserToNode(v4, primaryPort, 3500);
      if (probeRes.status === 'reachable') {
        v4Status = 'normal';
        serverRes.v4_result = {
          ip: v4,
          ip_version: 'v4',
          overseas_open: serverRes.v4_result?.overseas_open ?? true,
          status: 'normal',
          diagnosis: '本地网络直连通畅 (未被 GFW 阻断)',
        };
      } else if (probeRes.status === 'timeout' || probeRes.status === 'blocked') {
        if (serverRes.v4_result?.overseas_open || serverCheckFailed) {
          v4Status = 'blocked';
          serverRes.v4_result = {
            ip: v4,
            ip_version: 'v4',
            overseas_open: serverRes.v4_result?.overseas_open ?? true,
            status: 'blocked',
            diagnosis: '本地直连握手超时，疑似已被 GFW 阻断',
          };
        } else {
          v4Status = 'unknown';
          serverRes.v4_result = {
            ip: v4,
            ip_version: 'v4',
            overseas_open: false,
            status: 'unknown',
            diagnosis: '海外与本地均无法连通端口，服务可能未运行或安全组拦截',
          };
        }
      }
    } catch {
      // Keep server response
    }
  } else {
    v4Status = 'unknown';
    serverRes.v4_result = undefined;
  }

  if (hasV6 && v6) {
    try {
      const probeRes = await probeBrowserToNode(v6, primaryPort, 3500);
      if (probeRes.status === 'reachable') {
        v6Status = 'normal';
        serverRes.v6_result = {
          ip: v6,
          ip_version: 'v6',
          overseas_open: serverRes.v6_result?.overseas_open ?? false,
          status: 'normal',
          diagnosis: '本地网络 IPv6 直连通畅 (未被 GFW 阻断)',
        };
      } else if (probeRes.status === 'timeout' || probeRes.status === 'blocked') {
        if (serverRes.v6_result?.overseas_open || serverCheckFailed) {
          v6Status = 'blocked';
          serverRes.v6_result = {
            ip: v6,
            ip_version: 'v6',
            overseas_open: serverRes.v6_result?.overseas_open ?? false,
            status: 'blocked',
            diagnosis: '本地直连 IPv6 握手超时，疑似已被 GFW 阻断',
          };
        } else {
          v6Status = 'unknown';
          serverRes.v6_result = {
            ip: v6,
            ip_version: 'v6',
            overseas_open: false,
            status: 'unknown',
            diagnosis: '海外与本地均未连通 IPv6 端口 (可能未监听 IPv6 或无 IPv6 路由)',
          };
        }
      }
    } catch {
      // Keep server response
    }
  } else {
    v6Status = 'unknown';
    serverRes.v6_result = undefined;
  }

  // 3. Sync authoritative reachability findings back to server
  try {
    await reportServerGFWStatus(item.server.id, {
      ipv4_status: hasV4 ? v4Status : 'unknown',
      ipv6_status: hasV6 ? v6Status : 'unknown',
      reason: '客户端完成双向 GFW 阻断探测',
    });
  } catch {
    // ignore sync error
  }

  // 4. Build clear, natural summary
  const summaries: string[] = [];
  if (hasV4 && serverRes.v4_result) {
    summaries.push(`IPv4: ${serverRes.v4_result.status === 'blocked' ? '被墙阻断' : serverRes.v4_result.status === 'normal' ? '通畅' : '未连通'}`);
  }
  if (hasV6 && serverRes.v6_result) {
    summaries.push(`IPv6: ${serverRes.v6_result.status === 'blocked' ? '被墙阻断' : serverRes.v6_result.status === 'normal' ? '通畅' : '未连通'}`);
  }
  if (summaries.length === 0 && (serverRes.v4_result || serverRes.v6_result)) {
    const res = serverRes.v4_result || serverRes.v6_result;
    if (res) summaries.push(`目标主机: ${res.status === 'blocked' ? '被墙阻断' : res.status === 'normal' ? '通畅' : '未连通'}`);
  }
  serverRes.summary = summaries.join('；') || '未检测到可用公网 IP 目标';

  return serverRes;
};

/* ============================================================
 * 订阅转换 API
 * ============================================================ */

export const getSubSources = async (): Promise<SubscriptionSource[]> => {
  const data = await requestJson<SubscriptionSource[]>('/api/v1/subscriptions/sources', undefined, '获取订阅源失败');
  return Array.isArray(data) ? data : [];
};

export const createSubSource = (params: {
  name: string;
  prefix?: string;
  source_type: 'remote' | 'builtin_xray';
  url?: string;
  format?: string;
  enabled?: boolean;
  sort_order?: number;
  request_headers?: string;
  timeout_sec?: number;
}): Promise<SubscriptionSource> => {
  return requestPostJson('/api/v1/subscriptions/sources', params, '创建订阅源失败');
};

export const updateSubSource = (
  id: string,
  params: Partial<{
    name: string;
    prefix: string;
    url: string;
    format: string;
    enabled: boolean;
    sort_order: number;
    request_headers: string;
    timeout_sec: number;
  }>
): Promise<SubscriptionSource> => {
  return requestPutJson(`/api/v1/subscriptions/sources/${id}`, params, '更新订阅源失败');
};

export const deleteSubSource = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/subscriptions/sources/${id}`, '删除订阅源失败');
};

/** 获取订阅源未脱敏的完整 URL（用于一键复制或查看） */
export const getSubSourceURL = (id: string): Promise<{ id: string; url: string }> => {
  return requestJson<{ id: string; url: string }>(`/api/v1/subscriptions/sources/${id}/url`, undefined, '获取订阅链接失败');
};

/** 试拉取 + 解析预览（不入库、不回写状态） */
export const previewSubSource = (id: string): Promise<SubSourcePreview> => {
  return requestPostJson(`/api/v1/subscriptions/sources/${id}/preview`, undefined, '预览订阅源失败');
};

/** 手动立即刷新 */
export const refreshSubSource = (id: string): Promise<SubscriptionSource> => {
  return requestPostJson(`/api/v1/subscriptions/sources/${id}/refresh`, undefined, '刷新订阅源失败');
};

export const getSubRules = async (): Promise<ConversionRule[]> => {
  const data = await requestJson<ConversionRule[]>('/api/v1/subscriptions/rules', undefined, '获取转换规则失败');
  return Array.isArray(data) ? data : [];
};

export const createSubRule = (
  params: Partial<ConversionRule>
): Promise<ConversionRule> => {
  return requestPostJson('/api/v1/subscriptions/rules', params, '创建转换规则失败');
};

export const updateSubRule = (
  id: string,
  params: Partial<ConversionRule>
): Promise<ConversionRule> => {
  return requestPutJson(`/api/v1/subscriptions/rules/${id}`, params, '更新转换规则失败');
};

export const deleteSubRule = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/subscriptions/rules/${id}`, '删除转换规则失败');
};

// ---- 分流规则（策略组 + 路由分流） ----

export const getSubProfiles = async (): Promise<SubProfile[]> => {
  const data = await requestJson<SubProfile[]>('/api/v1/subscriptions/profiles', undefined, '获取分流规则失败');
  return Array.isArray(data) ? data : [];
};

export const createSubProfile = (
  params: Partial<SubProfile>
): Promise<SubProfile & { warnings?: string[] }> => {
  return requestPostJson('/api/v1/subscriptions/profiles', params, '创建分流规则失败');
};

export const updateSubProfile = (
  id: string,
  params: Partial<SubProfile>
): Promise<SubProfile & { warnings?: string[] }> => {
  return requestPutJson(`/api/v1/subscriptions/profiles/${id}`, params, '更新分流规则失败');
};

export const deleteSubProfile = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/subscriptions/profiles/${id}`, '删除分流规则失败');
};

/** 试算校验：不入库，返回 ok/error/warnings 供表单实时展示 */
export const validateSubProfile = async (
  params: Partial<SubProfile>
): Promise<{ ok: boolean; error?: string; warnings: string[] }> => {
  const data = await requestPostJson<any>('/api/v1/subscriptions/profiles/validate', params, '校验失败');
  return { ok: !!data.ok, error: data.error, warnings: Array.isArray(data.warnings) ? data.warnings : [] };
};

export interface SubExportBundle {
  version: string;
  exported_at: string;
  rules?: ConversionRule[];
  profiles?: SubProfile[];
}

export interface SubImportResult {
  message: string;
  imported_rules: number;
  imported_profiles: number;
  warnings?: string[];
}

export const exportSubscriptions = (
  scope: 'all' | 'rules' | 'profiles' = 'all'
): Promise<SubExportBundle> => {
  return requestJson(`/api/v1/subscriptions/export?scope=${scope}`, undefined, '导出失败');
};

export const importSubscriptions = (data: any): Promise<SubImportResult> => {
  return requestPostJson('/api/v1/subscriptions/import', data, '导入失败');
};

export const getSubOutputs = async (): Promise<SubscriptionOutput[]> => {
  const data = await requestJson<SubscriptionOutput[]>('/api/v1/subscriptions/outputs', undefined, '获取输出订阅失败');
  return Array.isArray(data) ? data : [];
};

export const createSubOutput = (params: {
  name: string;
  format: string;
  source_ids: string[];
  rule_ids?: string[];
  profile_id?: string;
  strip_prefix?: string;
  strip_emoji?: boolean;
  cache_ttl_sec?: number;
  enabled?: boolean;
  traffic_limit_bytes?: number;
  traffic_used_bytes?: number;
  traffic_expire_at?: string | null;
  over_quota_action?: 'block' | 'notice';
  traffic_reset_day?: number;
}): Promise<SubscriptionOutput> => {
  return requestPostJson('/api/v1/subscriptions/outputs', params, '创建输出订阅失败');
};

export const updateSubOutput = (
  id: string,
  params: Partial<{
    name: string;
    format: string;
    source_ids: string[];
    rule_ids: string[];
    profile_id: string;
    strip_prefix: string;
    strip_emoji: boolean;
    cache_ttl_sec: number;
    enabled: boolean;
    traffic_limit_bytes: number;
    traffic_used_bytes: number;
    traffic_expire_at: string | null;
    over_quota_action: 'block' | 'notice';
    traffic_reset_day: number;
  }>
): Promise<SubscriptionOutput> => {
  return requestPutJson(`/api/v1/subscriptions/outputs/${id}`, params, '更新输出订阅失败');
};

export const deleteSubOutput = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/subscriptions/outputs/${id}`, '删除输出订阅失败');
};

/** 重置公开 Token（旧链接立即失效） */
export const rotateSubOutputToken = (id: string): Promise<SubscriptionOutput> => {
  return requestPostJson(`/api/v1/subscriptions/outputs/${id}/rotate-token`, undefined, '重置 Token 失败');
};

/** 重置输出订阅已用流量 */
export const resetSubOutputTraffic = (id: string): Promise<SubscriptionOutput> => {
  return requestPostJson(`/api/v1/subscriptions/outputs/${id}/reset-traffic`, undefined, '重置流量失败');
};

/** 用真实数据预览转换结果（不走缓存） */
export const previewSubOutput = (
  id: string,
  format?: string
): Promise<SubOutputPreview> => {
  const query = format ? `?format=${encodeURIComponent(format)}` : '';
  return requestPostJson(`/api/v1/subscriptions/outputs/${id}/preview${query}`, undefined, '预览输出订阅失败');
};

/** 获取全部底层节点概况与检测状态（微秒/毫秒级返回只读缓存） */
export const getSubNodes = (): Promise<SubNodesResponse> => {
  return requestJson<SubNodesResponse>('/api/v1/subscriptions/nodes', undefined, '获取节点列表失败');
};

/** 触发全量底层节点存活与延迟异步检测 */
export const detectSubNodes = (): Promise<SubNodesDetectResponse> => {
  return requestPostJson('/api/v1/subscriptions/nodes/detect', undefined, '触发节点存活与延迟检测失败');
};

/** 触发全量底层节点可用性定时巡检任务 */
export const patrolSubNodes = (): Promise<SubNodesPatrolResponse> => {
  return requestPostJson('/api/v1/subscriptions/nodes/patrol', undefined, '触发节点可用性巡检失败');
};

export interface CleanDiskResult {
  success: boolean;
  server_id: string;
  before_used_bytes: number;
  before_total_bytes: number;
  after_used_bytes: number;
  after_total_bytes: number;
  freed_bytes: number;
  freed_human: string;
  disk_percent: number;
  message: string;
}

/** 执行远端 VPS 磁盘安全清理与自动瘦身 */
export const cleanServerDisk = (serverId: string): Promise<CleanDiskResult> => {
  return requestPostJson(`/api/v1/servers/${serverId}/clean-disk`, undefined, '执行磁盘清理失败');
};

export interface ServerPowerResult {
  success: boolean;
  action: 'reboot' | 'shutdown';
  server_id: string;
  message: string;
}

/** 控制远端 VPS 主机电源状态（重启 / 关机） */
export const controlServerPower = (
  serverId: string,
  action: 'reboot' | 'shutdown'
): Promise<ServerPowerResult> => {
  return requestPostJson(
    `/api/v1/servers/${serverId}/power`,
    { action },
    action === 'reboot' ? '发送重启指令失败' : '发送关机指令失败'
  );
};

/* ============================================================
 * 终端分享 (Terminal Share for AI Diagnosis)
 * ============================================================ */

/** 创建临时终端分享链接 */
export const createTerminalShare = (
  serverId: string,
  durationMinutes: number
): Promise<CreateTerminalShareResponse> => {
  return requestPostJson(
    `/api/v1/servers/${serverId}/terminal-share`,
    { duration_minutes: durationMinutes },
    '创建终端分享失败'
  );
};

/** 获取指定 VPS 当前活跃的终端分享链接列表 */
export const listTerminalShares = (serverId: string): Promise<TerminalShareSession[]> => {
  return requestJson(`/api/v1/servers/${serverId}/terminal-share`, undefined, '获取终端分享列表失败');
};

/** 吊销指定 VPS 的终端分享链接 */
export const revokeTerminalShare = (serverId: string, token: string): Promise<void> => {
  return requestDelete(`/api/v1/servers/${serverId}/terminal-share/${token}`, '吊销终端分享失败');
};

/** 获取共享终端的公开元数据（无需管理员认证） */
export const getSharedTerminalInfo = async (token: string): Promise<TerminalShareInfoResponse> => {
  const res = await fetch(`/api/v1/terminal/share/${encodeURIComponent(token)}/info`);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '获取终端分享信息失败或链接已失效');
  }
  return res.json();
};

/** 执行共享终端的单次诊断命令（无需管理员认证，供 AI/cURL 使用） */
export const execSharedTerminalCommand = async (
  token: string,
  command: string,
  timeoutSeconds = 30
): Promise<ExecShareCommandResponse> => {
  const res = await fetch(`/api/v1/terminal/share/${encodeURIComponent(token)}/exec`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({
      command,
      timeout_seconds: timeoutSeconds,
    }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '执行诊断命令失败');
  }
  return res.json();
};

