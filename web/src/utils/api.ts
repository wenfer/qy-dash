import {
  Server,
  AgentInstallInfo,
  GFWStatus,
  GFWPortResult,
  BrowserExitInfo,
  GFWCheckTargetResult,
  GFWCheckResponse,
  ServerWithStats,
  XrayNode,
  XrayProbeResult,
  BrowserProbeResult,
  SubscriptionSource,
  AvailableProxyNode,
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
  AgentMCPToken,
  AgentConfirmation,
  ShellScript,
  ScriptSubscription,
  ScriptExecution,
  MetricSample,
  PingTask,
  PingTaskSummary,
  PublicStatusConfig,
  OIDCConfig,
  ThemeConfig,
  GlobalOverview,
  FleetJob,
  FleetJobItem,
  FleetRunRequest,
  OpsCronTask,
  HealRule,
  HealRun,
  AutomationSummary,
  ServerWARPConfig,
  FileListResponse,
  PortForwardSession,
  CreatePortForwardRequest,
} from '../types';

const TOKEN_KEY = 'qy_token';

const getAuthToken = (): string | null => {
  return localStorage.getItem(TOKEN_KEY);
};

export const setAuthToken = (token: string): void => {
  localStorage.setItem(TOKEN_KEY, token);
};

const removeAuthToken = (): void => {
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
 * Typed HTTP API error preserving status code for route fallback and auth error differentiation.
 */
export class ApiError extends Error {
  status: number;
  code?: string;
  constructor(status: number, message: string, code?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

/**
 * Standard typed JSON request wrapper with unified error propagation.
 */
async function requestJson<T>(
  input: RequestInfo | URL,
  init?: RequestInit,
  defaultErrMsg = '请求失败'
): Promise<T> {
  const res = await apiFetch(input, init);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new ApiError(res.status, err.error || defaultErrMsg, err.code);
  }
  return res.json();
}

async function requestPostJson<T>(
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

async function requestPutJson<T>(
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

async function requestDelete(
  url: string,
  defaultErrMsg = '删除失败'
): Promise<void> {
  const res = await apiFetch(url, { method: 'DELETE' });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new ApiError(res.status, err.error || defaultErrMsg);
  }
}

export const getAgentInstallInfo = async (serverId?: string): Promise<AgentInstallInfo> => {
  const query = serverId ? `?server_id=${encodeURIComponent(serverId)}` : '';
  return requestJson<AgentInstallInfo>(
    `/api/v1/agent/install-info${query}`,
    undefined,
    '获取接入命令失败'
  );
};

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
      if (res.status === 401 || res.status === 403) {
        removeAuthToken();
      }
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

export interface LoginResponse {
  token?: string;
  username?: string;
  requires_2fa?: boolean;
  temp_token?: string;
}

export const login = async (username: string, password: string, totpCode?: string): Promise<LoginResponse> => {
  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ username, password, totp_code: totpCode }),
  });

  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || '登录失败');
  }

  if (data.token) {
    setAuthToken(data.token);
  }
  return data;
};

export const verify2FALogin = async (tempToken: string, code: string): Promise<{ token: string; username: string }> => {
  const res = await fetch('/api/v1/auth/2fa/verify', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ temp_token: tempToken, code }),
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || '两步验证失败');
  }
  setAuthToken(data.token);
  return data;
};

export const getAuthProviders = async (): Promise<{
  password_enabled: boolean;
  oidc_enabled: boolean;
  oidc_provider_name: string;
}> => {
  const res = await fetch('/api/v1/auth/providers');
  if (!res.ok) {
    return { password_enabled: true, oidc_enabled: false, oidc_provider_name: 'SSO' };
  }
  return res.json();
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
 * 服务器列表手动排序 API
 * ============================================================ */

export const reorderServers = (serverIds: string[]): Promise<{ status: string }> => {
  return requestPostJson('/api/v1/servers/reorder', { server_ids: serverIds }, '保存节点排序失败');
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

const checkServerGFW = async (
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
    if (
      (err instanceof ApiError && (err.status === 404 || err.status === 405)) ||
      (err.message && (err.message.includes('404') || err.message.includes('Not Found') || err.message.includes('Method not allowed')))
    ) {
      return requestPostJson<GFWCheckResponse>(
        `/api/v1/servers/${serverId}/gfw-check`,
        { custom_probe_url: customProbeUrl },
        'GFW 阻断检测失败'
      );
    }
    throw err;
  }
};

const reportServerGFWStatus = async (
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
    if (
      (err instanceof ApiError && (err.status === 404 || err.status === 405)) ||
      (err.message && (err.message.includes('404') || err.message.includes('Not Found')))
    ) {
      return requestPostJson<{ success: boolean; server: Server }>(
        `/api/v1/servers/${serverId}/gfw-status`,
        data,
        '同步 GFW 状态失败'
      );
    }
    throw err;
  }
};

const isValidCountryCode = (code?: string): boolean => {
  if (!code) return false;
  const upper = code.trim().toUpperCase();
  return /^[A-Z]{2}$/.test(upper) && upper !== 'XX' && upper !== 'T1';
};

const firstNonNull = <T,>(promises: Promise<T | null>[]): Promise<T | null> => {
  if (promises.length === 0) return Promise.resolve(null);
  return new Promise((resolve) => {
    let remaining = promises.length;
    let settled = false;
    promises.forEach((p) => {
      p.then((val) => {
        if (!settled && val !== null) {
          settled = true;
          resolve(val);
          return;
        }
        remaining -= 1;
        if (!settled && remaining === 0) {
          resolve(null);
        }
      }).catch(() => {
        remaining -= 1;
        if (!settled && remaining === 0) {
          resolve(null);
        }
      });
    });
  });
};

const fetchGeoIPEndpoint = async (
  url: string,
  source: string,
  parser: (data: any) => { ip: string; country_code: string; country?: string } | null,
  timeoutMs: number
): Promise<BrowserExitInfo | null> => {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const res = await fetch(url, {
      method: 'GET',
      cache: 'no-store',
      signal: controller.signal,
    });
    if (!res.ok) return null;
    const data = await res.json();
    const parsed = parser(data);
    if (!parsed || !isValidCountryCode(parsed.country_code)) return null;
    const code = parsed.country_code.trim().toUpperCase();
    return {
      ip: (parsed.ip || '').trim(),
      country_code: code,
      country: parsed.country?.trim() || undefined,
      is_china: code === 'CN',
      source,
    };
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
};

/**
 * 探测当前浏览器访问海外目标时的真实出口网络位置。
 * 用于识别用户是否开启了代理（规则/全局模式）或身处海外网络，避免浏览器探测绕过 GFW 产生假阴性“通畅”误报。
 */
export const detectBrowserExitNetwork = async (
  timeoutMs = 2500
): Promise<BrowserExitInfo | null> => {
  const primary = await firstNonNull([
    fetchGeoIPEndpoint(
      'https://api.ip.sb/geoip',
      'ip.sb',
      (d) =>
        d && d.country_code
          ? { ip: String(d.ip || ''), country_code: String(d.country_code), country: d.country }
          : null,
      timeoutMs
    ),
    fetchGeoIPEndpoint(
      'https://ipinfo.io/json',
      'ipinfo.io',
      (d) =>
        d && d.country
          ? { ip: String(d.ip || ''), country_code: String(d.country), country: d.city || d.region }
          : null,
      timeoutMs
    ),
  ]);
  if (primary) return primary;

  return fetchGeoIPEndpoint(
    'https://ipwho.is/',
    'ipwho.is',
    (d) =>
      d && d.success !== false && d.country_code
        ? { ip: String(d.ip || ''), country_code: String(d.country_code), country: d.country }
        : null,
    timeoutMs
  );
};

const isUDPOnlyNode = (node?: Pick<XrayNode, 'protocol' | 'transport'> | null): boolean => {
  if (!node) return false;
  const proto = (node.protocol || '').trim().toLowerCase();
  if (proto.includes('hysteria') || proto.includes('tuic')) return true;
  const transport = (node.transport || '').trim().toLowerCase();
  return transport.startsWith('udp') || transport === 'quic';
};

const extractClientTCPPorts = (item: ServerWithStats): { tcpPorts: number[]; udpPorts: number[] } => {
  const allNodes: XrayNode[] = [];
  if (Array.isArray(item.nodes) && item.nodes.length > 0) {
    allNodes.push(...item.nodes);
  } else if (item.node) {
    allNodes.push(item.node);
  }
  const tcpPorts: number[] = [];
  const udpPorts: number[] = [];
  const seenTCP = new Set<number>();
  const seenUDP = new Set<number>();

  for (const n of allNodes) {
    if (!n || !n.listen_port || n.listen_port <= 0) continue;
    if (isUDPOnlyNode(n)) {
      if (!seenUDP.has(n.listen_port)) {
        seenUDP.add(n.listen_port);
        udpPorts.push(n.listen_port);
      }
      continue;
    }
    if (!seenTCP.has(n.listen_port)) {
      seenTCP.add(n.listen_port);
      tcpPorts.push(n.listen_port);
    }
  }
  if (tcpPorts.length === 0) {
    const sshPort = item.server.ssh_port;
    tcpPorts.push(sshPort && sshPort > 0 ? sshPort : 22);
  }
  return { tcpPorts, udpPorts };
};

export const runFullGFWDetection = async (
  item: ServerWithStats,
  customProbeUrl?: string,
  allowProxyFallback = false
): Promise<GFWCheckResponse> => {
  // 1. 并行发起服务端海外测活与浏览器出口环境检测（未指定外部国内探针时）
  const shouldCheckBrowserExit = !customProbeUrl?.trim();
  const browserExitPromise = shouldCheckBrowserExit
    ? detectBrowserExitNetwork(2500)
    : Promise.resolve(null);

  let serverRes: GFWCheckResponse;
  let serverCheckFailed = false;
  try {
    serverRes = await checkServerGFW(item.server.id, customProbeUrl);
  } catch {
    serverCheckFailed = true;
    const { tcpPorts, udpPorts } = extractClientTCPPorts(item);
    serverRes = {
      server_id: item.server.id,
      checked_at: new Date().toISOString() as any,
      ports_checked: tcpPorts,
      udp_ports_skipped: udpPorts.length > 0 ? udpPorts : undefined,
      summary: '服务端握手测试受阻，已降级为本地直连探测模式',
    };
  }

  // 若配置了服务端国内探针且服务端已完成双向测试，直接返回权威结果
  if (
    customProbeUrl?.trim() &&
    !serverCheckFailed &&
    (serverRes.v4_result?.china_open !== undefined || serverRes.v6_result?.china_open !== undefined)
  ) {
    return serverRes;
  }

  // 2. 校验浏览器出口环境：优先使用浏览器直连海外 GeoIP 的结果（可精准识别 Clash 规则模式分流）
  const detectedBrowserExit = await browserExitPromise;
  let exitInfo: BrowserExitInfo | null = detectedBrowserExit;
  if (!exitInfo && isValidCountryCode(serverRes.client_country)) {
    const code = serverRes.client_country!.trim().toUpperCase();
    exitInfo = {
      ip: serverRes.client_ip || '',
      country_code: code,
      is_china: code === 'CN',
      source: 'panel-header',
    };
  }
  if (exitInfo) {
    serverRes.browser_exit = exitInfo;
  }

  // 解析目标 IP 栈
  let v4 = item.server.detected_ipv4?.trim() || (!item.server.host.includes(':') ? item.server.host.trim() : '');
  let v6 = item.server.detected_ipv6?.trim() || (item.server.host.includes(':') ? item.server.host.trim() : '');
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

  // 3. 代理/海外出口防护：如果浏览器海外出口不在中国大陆，绝不能把代理绕过 GFW 的结果误报成“通畅”
  if (exitInfo && !exitInfo.is_china) {
    const locLabel = exitInfo.country
      ? `${exitInfo.country} (${exitInfo.country_code})`
      : exitInfo.country_code;
    const ipPart = exitInfo.ip ? ` · ${exitInfo.ip}` : '';

    serverRes.proxy_warning = `检测到浏览器海外出口位于 ${locLabel}${ipPart}（代理或海外网络），请确保节点 IP 已加入客户端直连规则，以防测活绕过 GFW。`;

    if (!allowProxyFallback) {
      serverRes.browser_probe_skipped = true;
      const summaryParts: string[] = [];
      if (hasV4 && serverRes.v4_result) {
        summaryParts.push(
          serverRes.v4_result.overseas_open
            ? `IPv4: 海外端口通畅，国内待直连校验`
            : `IPv4: 海外端口不可达`
        );
      }
      if (hasV6 && serverRes.v6_result) {
        summaryParts.push(
          serverRes.v6_result.overseas_open
            ? `IPv6: 海外端口通畅，国内待直连校验`
            : `IPv6: 海外端口不可达`
        );
      }
      if (serverRes.udp_ports_skipped && serverRes.udp_ports_skipped.length > 0) {
        summaryParts.push(`已跳过纯 UDP 端口: ${serverRes.udp_ports_skipped.join(', ')}`);
      }
      serverRes.summary = summaryParts.join('；') || '已跳过代理环境下的本地探测';
      return serverRes;
    }
    serverRes.browser_probe_skipped = false;
  }

  // 4. 国内直连（或无法确定出口归属地时）对全部 TCP 端口执行浏览器直连校验
  const fallbackPorts = extractClientTCPPorts(item).tcpPorts;
  const allTCPPorts =
    serverRes.ports_checked && serverRes.ports_checked.length > 0
      ? serverRes.ports_checked
      : fallbackPorts;

  const probeTargetAllPorts = async (
    ip: string,
    ipVersion: 'v4' | 'v6',
    existing?: GFWCheckTargetResult
  ): Promise<{ status: GFWStatus; result: GFWCheckTargetResult }> => {
    const existingPortResults = existing?.port_results || [];
    const overseasOpenMap = new Map<number, GFWPortResult>();
    for (const pr of existingPortResults) {
      overseasOpenMap.set(pr.port, pr);
    }

    // 仅对海外可达的 TCP 端口发起本地直连测试（若服务端检查失败则测试全部 TCP 端口）
    const candidatePorts = serverCheckFailed
      ? allTCPPorts
      : existingPortResults.length > 0
      ? existingPortResults.filter((pr) => pr.overseas_open).map((pr) => pr.port)
      : existing?.overseas_open
      ? allTCPPorts
      : [];

    if (!serverCheckFailed && candidatePorts.length === 0) {
      const result: GFWCheckTargetResult = {
        ip,
        ip_version: ipVersion,
        overseas_open: false,
        status: 'unknown',
        diagnosis:
          ipVersion === 'v6'
            ? '海外与本地均未连通 IPv6 端口 (可能未监听 IPv6 或无 IPv6 路由)'
            : `海外直连 TCP 端口 ${allTCPPorts.join(', ')} 均不可达，服务可能未运行或安全组拦截`,
        port_results: existingPortResults.length > 0 ? existingPortResults : undefined,
      };
      return { status: 'unknown', result };
    }

    const probeOutcomes = await Promise.all(
      candidatePorts.map(async (port) => {
        const probeRes = await probeBrowserToNode(ip, port, 3500);
        return { port, probeRes };
      })
    );

    const blockedPorts: number[] = [];
    const reachablePorts: number[] = [];
    const mergedPortResults: GFWPortResult[] = allTCPPorts.map((port) => {
      const base = overseasOpenMap.get(port);
      const outcome = probeOutcomes.find((o) => o.port === port);
      if (!outcome) {
        return (
          base || {
            port,
            overseas_open: false,
            status: 'unknown',
          }
        );
      }
      const overseasOpen = base ? base.overseas_open : true;
      if (outcome.probeRes.status === 'timeout' || outcome.probeRes.status === 'blocked') {
        blockedPorts.push(port);
        return {
          port,
          overseas_open: overseasOpen,
          china_open: false,
          status: 'blocked',
          latency_ms: outcome.probeRes.latency_ms,
        };
      }
      if (outcome.probeRes.status === 'reachable') {
        reachablePorts.push(port);
        return {
          port,
          overseas_open: overseasOpen,
          china_open: true,
          status: 'normal',
          latency_ms: outcome.probeRes.latency_ms,
        };
      }
      return {
        port,
        overseas_open: overseasOpen,
        status: 'unknown',
        latency_ms: outcome.probeRes.latency_ms,
      };
    });

    if (blockedPorts.length > 0) {
      const result: GFWCheckTargetResult = {
        ip,
        ip_version: ipVersion,
        overseas_open: existing?.overseas_open ?? true,
        china_open: false,
        status: 'blocked',
        diagnosis: `TCP 端口 ${blockedPorts.join(', ')} 本地直连握手超时，疑似已被 GFW 阻断`,
        port_results: mergedPortResults,
      };
      return { status: 'blocked', result };
    }

    if (reachablePorts.length > 0) {
      const result: GFWCheckTargetResult = {
        ip,
        ip_version: ipVersion,
        overseas_open: existing?.overseas_open ?? true,
        china_open: true,
        status: 'normal',
        diagnosis: `本地网络直连 TCP 端口 ${reachablePorts.join(', ')} 通畅 (未被 GFW 阻断)`,
        port_results: mergedPortResults,
      };
      return { status: 'normal', result };
    }

    const result: GFWCheckTargetResult = {
      ip,
      ip_version: ipVersion,
      overseas_open: existing?.overseas_open ?? false,
      status: 'unknown',
      diagnosis: existing?.diagnosis || '未能完成国内直连校验',
      port_results: mergedPortResults,
    };
    return { status: 'unknown', result };
  };

  let v4Status: GFWStatus = 'unknown';
  let v6Status: GFWStatus = 'unknown';

  if (hasV4 && v4) {
    try {
      const out = await probeTargetAllPorts(v4, 'v4', serverRes.v4_result);
      v4Status = out.status;
      serverRes.v4_result = out.result;
    } catch {
      v4Status = 'unknown';
    }
  } else {
    v4Status = 'unknown';
    serverRes.v4_result = undefined;
  }

  if (hasV6 && v6) {
    try {
      const out = await probeTargetAllPorts(v6, 'v6', serverRes.v6_result);
      v6Status = out.status;
      serverRes.v6_result = out.result;
    } catch {
      v6Status = 'unknown';
    }
  } else {
    v6Status = 'unknown';
    serverRes.v6_result = undefined;
  }

  // 5. Sync authoritative reachability findings back to server
  try {
    await reportServerGFWStatus(item.server.id, {
      ipv4_status: hasV4 ? v4Status : 'unknown',
      ipv6_status: hasV6 ? v6Status : 'unknown',
      reason: '客户端完成国内直连双向 GFW 阻断探测',
    });
  } catch {
    // ignore sync error
  }

  // 6. Build clear, natural summary
  const summaries: string[] = [];
  if (hasV4 && serverRes.v4_result) {
    summaries.push(
      `IPv4: ${
        serverRes.v4_result.status === 'blocked'
          ? '被墙阻断'
          : serverRes.v4_result.status === 'normal'
          ? '通畅'
          : '未连通'
      }`
    );
  }
  if (hasV6 && serverRes.v6_result) {
    summaries.push(
      `IPv6: ${
        serverRes.v6_result.status === 'blocked'
          ? '被墙阻断'
          : serverRes.v6_result.status === 'normal'
          ? '通畅'
          : '未连通'
      }`
    );
  }
  if (summaries.length === 0 && (serverRes.v4_result || serverRes.v6_result)) {
    const res = serverRes.v4_result || serverRes.v6_result;
    if (res) {
      summaries.push(
        `目标主机: ${
          res.status === 'blocked' ? '被墙阻断' : res.status === 'normal' ? '通畅' : '未连通'
        }`
      );
    }
  }
  if (serverRes.udp_ports_skipped && serverRes.udp_ports_skipped.length > 0) {
    summaries.push(`已跳过纯 UDP 端口 ${serverRes.udp_ports_skipped.join(', ')}`);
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
  proxy_mode?: string;
  probe_mode?: string;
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
    proxy_mode: string;
    probe_mode: string;
  }>
): Promise<SubscriptionSource> => {
  return requestPutJson(`/api/v1/subscriptions/sources/${id}`, params, '更新订阅源失败');
};

export const deleteSubSource = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/subscriptions/sources/${id}`, '删除订阅源失败');
};

/** 获取可用代拉在线探针节点列表 */
export const getSubProxyNodes = async (): Promise<AvailableProxyNode[]> => {
  const data = await requestJson<AvailableProxyNode[]>('/api/v1/subscriptions/proxy-nodes', undefined, '获取代拉节点失败');
  return Array.isArray(data) ? data : [];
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

export interface GeoRenameSample {
  node_key: string;
  original_name: string;
  new_name: string;
  country_code: string;
}

export interface GeoRenameResult {
  scanned: number;
  renamed: number;
  skipped: number;
  unresolved: number;
  unlisted: number;
  timed_out: number;
  override_total: number;
  samples?: GeoRenameSample[];
}

export interface GeoRenameTaskState {
  running: boolean;
  result?: GeoRenameResult;
  error?: string;
}

export interface SubNodesRenameByGeoResponse {
  ok: boolean;
  task?: GeoRenameTaskState;
  result?: GeoRenameResult;
  error?: string;
  message?: string;
}

/** 后台启动按 IP 归属批量规范命名地区不明的节点（写入独立名称覆盖表，刷新订阅源不丢失） */
export const renameSubNodesByGeo = (): Promise<SubNodesRenameByGeoResponse> => {
  return requestPostJson('/api/v1/subscriptions/nodes/rename-by-geo', undefined, '按 IP 归属规范命名失败');
};

/** 查询异步规范命名任务的状态与结果 */
export const getSubNodesRenameStatus = (): Promise<SubNodesRenameByGeoResponse> => {
  return requestJson('/api/v1/subscriptions/nodes/rename-by-geo', undefined, '查询规范命名任务状态失败');
};

/** 清空全部节点名称覆盖，恢复上游原始名称 */
export const resetSubNodeNames = (): Promise<{ ok: boolean; message?: string }> => {
  return requestJson('/api/v1/subscriptions/nodes/rename-by-geo', { method: 'DELETE' }, '恢复节点原始名称失败');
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

/* ============================================================
 * MCP 接口管理 API (Model Context Protocol)
 * ============================================================ */

/** 获取当前用户的 MCP 临时访问地址列表 */
export const listMCPTokens = async (): Promise<AgentMCPToken[]> => {
  const res = await requestJson<AgentMCPToken[]>('/api/v1/ai/mcp/tokens', undefined, '获取 MCP 地址列表失败');
  return Array.isArray(res) ? res : [];
};

/** 签发新的 MCP 临时访问地址 */
export const issueMCPToken = (data: {
  scope: 'readonly' | 'readwrite';
  ttl_sec: number;
  note?: string;
}): Promise<{ token: AgentMCPToken; plain_token: string; mcp_url: string }> => {
  return requestPostJson('/api/v1/ai/mcp/tokens', data, '签发 MCP 地址失败');
};

/** 撤销指定的 MCP 临时访问地址 */
export const revokeMCPToken = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/ai/mcp/tokens/${encodeURIComponent(id)}`, '撤销 MCP 地址失败');
};

/** 获取所有待审批的写操作双确认列表 */
export const listMCPConfirmations = async (): Promise<AgentConfirmation[]> => {
  const res = await requestJson<AgentConfirmation[]>('/api/v1/ai/mcp/confirmations', undefined, '获取待确认列表失败');
  return Array.isArray(res) ? res : [];
};

/** 批准写操作双确认 */
export const approveMCPConfirmation = (confirmId: string): Promise<{ ok: boolean; message: string }> => {
  return requestPostJson(`/api/v1/ai/mcp/confirmations/${encodeURIComponent(confirmId)}/approve`, {}, '批准操作失败');
};

/** 拒绝写操作双确认 */
export const rejectMCPConfirmation = (confirmId: string): Promise<{ ok: boolean; message: string }> => {
  return requestPostJson(`/api/v1/ai/mcp/confirmations/${encodeURIComponent(confirmId)}/reject`, {}, '拒绝操作失败');
};

/* ============================================================
 * 脚本库 API (Shell Script Library & Subscriptions)
 * ============================================================ */

export const listScripts = async (subscriptionId?: string): Promise<ShellScript[]> => {
  const query = subscriptionId ? `?subscription_id=${encodeURIComponent(subscriptionId)}` : '';
  const res = await requestJson<ShellScript[]>(`/api/v1/scripts${query}`, undefined, '获取脚本列表失败');
  return Array.isArray(res) ? res : [];
};

export const createScript = (data: {
  name: string;
  description?: string;
  content: string;
  tags?: string;
}): Promise<ShellScript> => {
  return requestPostJson<ShellScript>('/api/v1/scripts', data, '创建脚本失败');
};

export const updateScript = (
  id: string,
  data: {
    name?: string;
    description?: string;
    content?: string;
    tags?: string;
  }
): Promise<ShellScript> => {
  return requestPutJson<ShellScript>(`/api/v1/scripts/${encodeURIComponent(id)}`, data, '更新脚本失败');
};

export const renameScript = (id: string, name: string): Promise<ShellScript> => {
  return requestJson<ShellScript>(
    `/api/v1/scripts/${encodeURIComponent(id)}/rename`,
    {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name }),
    },
    '重命名脚本失败'
  );
};

export const deleteScript = (id: string): Promise<void> => {
  return requestDelete(`/api/v1/scripts/${encodeURIComponent(id)}`, '删除脚本失败');
};

export const importScripts = (data: {
  mode: 'url' | 'file' | 'bundle';
  url?: string;
  name?: string;
  description?: string;
  tags?: string;
  content?: string;
  scripts?: Array<{ name: string; description?: string; tags?: string; content: string; source_url?: string }>;
}): Promise<{ imported: number; scripts: ShellScript[] }> => {
  return requestPostJson('/api/v1/scripts/import', data, '导入脚本失败');
};

export const downloadScriptFile = async (script: ShellScript): Promise<void> => {
  const res = await apiFetch(`/api/v1/scripts/${encodeURIComponent(script.id)}/download`);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '下载脚本失败');
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  const baseName = (script.name || 'script').replace(/[\\/:*?"<>|]+/g, '_').trim() || 'script';
  a.href = url;
  a.download = baseName.toLowerCase().endsWith('.sh') ? baseName : `${baseName}.sh`;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
};

export const exportScriptsBundle = async (ids?: string[]): Promise<void> => {
  const query = ids && ids.length > 0 ? `?ids=${encodeURIComponent(ids.join(','))}` : '';
  const res = await apiFetch(`/api/v1/scripts/export${query}`);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '导出脚本库失败');
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `qy-scripts-bundle-${new Date().toISOString().slice(0, 10)}.json`;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
};

export interface ScriptStreamCallbacks {
  onLog?: (message: string) => void;
  onOutput?: (chunk: string) => void;
  onDone?: (exec: ScriptExecution) => void;
}

/**
 * Shared SSE stream consumer parsing `event:` / `data:` blocks into typed event callbacks.
 */
async function consumeSSEStream(
  res: Response,
  onEvent: (eventName: string, parsed: any) => void
): Promise<void> {
  if (!res.body) return;
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';

  const processBlock = (block: string) => {
    const lines = block.split(/\r?\n/);
    let eventName = 'message';
    const dataLines: string[] = [];
    for (const line of lines) {
      if (line.startsWith('event:')) {
        eventName = line.slice(6).trim();
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trimStart());
      }
    }
    if (dataLines.length === 0) return;
    const rawData = dataLines.join('\n');
    let parsed: any = null;
    try {
      parsed = JSON.parse(rawData);
    } catch {
      parsed = rawData;
    }
    onEvent(eventName, parsed);
  };

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const parts = buffer.split(/\r?\n\r?\n/);
      buffer = parts.pop() || '';
      for (const part of parts) {
        if (part.trim()) processBlock(part);
      }
    }
    buffer += decoder.decode();
    if (buffer.trim()) {
      processBlock(buffer);
    }
  } finally {
    reader.releaseLock();
  }
}

export const runScriptOnServerStream = async (
  scriptId: string,
  serverId: string,
  options?: { args?: string; timeout_sec?: number; signal?: AbortSignal },
  callbacks?: ScriptStreamCallbacks
): Promise<ScriptExecution> => {
  const res = await apiFetch(`/api/v1/scripts/${encodeURIComponent(scriptId)}/run?stream=1`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    },
    body: JSON.stringify({
      server_id: serverId,
      args: options?.args || '',
      timeout_sec: options?.timeout_sec || 120,
    }),
    signal: options?.signal,
  });

  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new ApiError(res.status, err.error || '执行脚本失败');
  }

  const contentType = res.headers.get('Content-Type') || '';
  if (contentType.includes('application/json') || !res.body) {
    const exec: ScriptExecution = await res.json();
    if (exec.output) callbacks?.onOutput?.(exec.output);
    callbacks?.onDone?.(exec);
    return exec;
  }

  let finalExec: ScriptExecution | null = null;
  await consumeSSEStream(res, (eventName, parsed) => {
    if (eventName === 'log') {
      if (parsed?.message) callbacks?.onLog?.(String(parsed.message));
    } else if (eventName === 'output') {
      if (parsed?.chunk) callbacks?.onOutput?.(String(parsed.chunk));
    } else if (eventName === 'error') {
      throw new Error(parsed?.error || '执行脚本失败');
    } else if (eventName === 'done') {
      finalExec = parsed as ScriptExecution;
      callbacks?.onDone?.(finalExec);
    }
  });

  if (!finalExec) {
    throw new Error('脚本输出流意外中断，未收到执行结果');
  }
  return finalExec;
};

export const listScriptExecutions = async (params?: {
  server_id?: string;
  script_id?: string;
  limit?: number;
}): Promise<ScriptExecution[]> => {
  const search = new URLSearchParams();
  if (params?.server_id) search.set('server_id', params.server_id);
  if (params?.script_id) search.set('script_id', params.script_id);
  if (params?.limit) search.set('limit', String(params.limit));
  const qs = search.toString();
  const res = await requestJson<ScriptExecution[]>(
    `/api/v1/scripts/executions${qs ? `?${qs}` : ''}`,
    undefined,
    '获取执行记录失败'
  );
  return Array.isArray(res) ? res : [];
};

export const listScriptSubscriptions = async (): Promise<ScriptSubscription[]> => {
  const res = await requestJson<ScriptSubscription[]>('/api/v1/scripts/subscriptions', undefined, '获取脚本订阅失败');
  return Array.isArray(res) ? res : [];
};

export const createScriptSubscription = (data: {
  name: string;
  url: string;
  enabled?: boolean;
  auto_update?: boolean;
  update_interval_min?: number;
  sync_now?: boolean;
}): Promise<{ subscription: ScriptSubscription; sync_error?: string }> => {
  return requestPostJson('/api/v1/scripts/subscriptions', data, '添加脚本订阅失败');
};

export const updateScriptSubscription = (
  id: string,
  data: {
    name?: string;
    url?: string;
    enabled?: boolean;
    auto_update?: boolean;
    update_interval_min?: number;
  }
): Promise<ScriptSubscription> => {
  return requestPutJson<ScriptSubscription>(
    `/api/v1/scripts/subscriptions/${encodeURIComponent(id)}`,
    data,
    '更新脚本订阅失败'
  );
};

export const deleteScriptSubscription = (id: string, deleteScripts = false): Promise<void> => {
  return requestDelete(
    `/api/v1/scripts/subscriptions/${encodeURIComponent(id)}?delete_scripts=${deleteScripts ? 'true' : 'false'}`,
    '删除脚本订阅失败'
  );
};

export const syncScriptSubscription = (
  id: string
): Promise<{ subscription: ScriptSubscription; script_count: number }> => {
  return requestPostJson(`/api/v1/scripts/subscriptions/${encodeURIComponent(id)}/sync`, {}, '同步脚本订阅失败');
};

export const syncAllScriptSubscriptions = (): Promise<{ synced: number; failed: number }> => {
  return requestPostJson('/api/v1/scripts/subscriptions/sync-all', {}, '全部同步失败');
};

/* ============================================================
 * 历史时序指标、定时 Ping、公开状态页、2FA / OIDC 与主题配置 API
 * ============================================================ */

export type HistoryRange = '1h' | '24h' | '7d' | '30d';

export const getServerMetricsHistory = (
  serverId: string,
  range: HistoryRange = '1h',
  isPublic = false
): Promise<{ server_id: string; range: string; samples: MetricSample[] }> => {
  const base = isPublic ? '/api/v1/public/servers' : '/api/v1/servers';
  return requestJson(`${base}/${encodeURIComponent(serverId)}/metrics?range=${range}`, undefined, '获取历史监控指标失败');
};

export const getServerPingRecords = (
  serverId: string,
  range: HistoryRange = '1h',
  isPublic = false
): Promise<{ server_id: string; range: string; summaries: PingTaskSummary[] }> => {
  const base = isPublic ? '/api/v1/public/servers' : '/api/v1/servers';
  return requestJson(`${base}/${encodeURIComponent(serverId)}/ping-records?range=${range}`, undefined, '获取 Ping 记录失败');
};

export const listPingTasks = (): Promise<PingTask[]> =>
  requestJson('/api/v1/ping-tasks', undefined, '获取 Ping 任务列表失败');

export const createPingTask = (task: Partial<PingTask>): Promise<PingTask> =>
  requestPostJson('/api/v1/ping-tasks', task, '创建 Ping 任务失败');

export const updatePingTask = (id: string, task: Partial<PingTask>): Promise<PingTask> =>
  requestPutJson(`/api/v1/ping-tasks/${encodeURIComponent(id)}`, task, '更新 Ping 任务失败');

export const deletePingTask = (id: string): Promise<void> =>
  requestDelete(`/api/v1/ping-tasks/${encodeURIComponent(id)}`, '删除 Ping 任务失败');

export const runPingTaskNow = (id: string): Promise<{ status: string }> =>
  requestPostJson(`/api/v1/ping-tasks/${encodeURIComponent(id)}/run`, {}, '触发 Ping 任务失败');

export const getPingTaskRecords = (id: string, range: HistoryRange = '1h', serverId = ''): Promise<PingTaskSummary> => {
  const q = new URLSearchParams({ range });
  if (serverId) q.set('server_id', serverId);
  return requestJson(`/api/v1/ping-tasks/${encodeURIComponent(id)}/records?${q.toString()}`, undefined, '获取 Ping 记录失败');
};

export interface PublicStatusResponse {
  enabled: boolean;
  site_title?: string;
  site_subtitle?: string;
  show_ping_charts?: boolean;
  overview?: GlobalOverview;
  servers?: ServerWithStats[];
  theme?: ThemeConfig;
}

export const getPublicStatus = async (): Promise<PublicStatusResponse> => {
  const res = await fetch('/api/v1/public/status');
  if (!res.ok) return { enabled: false };
  return res.json();
};

export const getPublicStatusSettings = (): Promise<PublicStatusConfig> =>
  requestJson('/api/v1/settings/public-status', undefined, '获取公开状态页配置失败');

export const savePublicStatusSettings = (cfg: PublicStatusConfig): Promise<PublicStatusConfig> =>
  requestPostJson('/api/v1/settings/public-status', cfg, '保存公开状态页配置失败');

export const get2FAStatus = (): Promise<{ enabled: boolean; recovery_codes_count: number }> =>
  requestJson('/api/v1/auth/2fa/status', undefined, '获取 2FA 状态失败');

export const setup2FA = (): Promise<{ secret: string; otpauth_url: string }> =>
  requestPostJson('/api/v1/auth/2fa/setup', {}, '生成 2FA 密钥失败');

export const enable2FA = (code: string): Promise<{ enabled: boolean; recovery_codes: string[] }> =>
  requestPostJson('/api/v1/auth/2fa/enable', { code }, '启用 2FA 失败');

export const disable2FA = (password: string, code: string): Promise<{ enabled: boolean }> =>
  requestPostJson('/api/v1/auth/2fa/disable', { password, code }, '关闭 2FA 失败');

export const getOIDCSettings = (): Promise<OIDCConfig> =>
  requestJson('/api/v1/settings/oidc', undefined, '获取 OIDC 配置失败');

export const saveOIDCSettings = (cfg: OIDCConfig): Promise<{ message: string }> =>
  requestPostJson('/api/v1/settings/oidc', cfg, '保存 OIDC 配置失败');

export const getThemes = async (): Promise<ThemeConfig> => {
  const res = await fetch('/api/v1/themes');
  if (!res.ok) return { active_theme_id: 'apple-glass', default_mode: 'light', custom_packs: [] };
  return res.json();
};

export const saveThemeSettings = (cfg: ThemeConfig): Promise<ThemeConfig> =>
  requestPostJson('/api/v1/settings/themes', cfg, '保存主题配置失败');

/* ============================================================
 * 运维自动化与批量编排 (Fleet Ops, Cron & Self-Healing)
 * ============================================================ */

export const getAutomationSummary = (): Promise<AutomationSummary> =>
  requestJson('/api/v1/automation/summary', undefined, '获取自动化汇总失败');

export interface FleetStreamEvent {
  type: 'job_start' | 'item_start' | 'item_output' | 'item_done' | 'job_done' | string;
  job?: FleetJob;
  item?: FleetJobItem;
  server_id?: string;
  server_name?: string;
  chunk?: string;
}

export interface FleetStreamCallbacks {
  onJobStart?: (job: FleetJob) => void;
  onItemStart?: (item: FleetJobItem) => void;
  onItemOutput?: (serverId: string, chunk: string) => void;
  onItemDone?: (item: FleetJobItem) => void;
  onJobDone?: (job: FleetJob) => void;
}

export const runFleetJobStream = async (
  req: FleetRunRequest,
  callbacks?: FleetStreamCallbacks,
  signal?: AbortSignal
): Promise<FleetJob> => {
  const res = await apiFetch('/api/v1/automation/fleet/run?stream=1', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    },
    body: JSON.stringify(req),
    signal,
  });

  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '执行批量编排任务失败');
  }

  const contentType = res.headers.get('Content-Type') || '';
  if (contentType.includes('application/json') || !res.body) {
    const job: FleetJob = await res.json();
    callbacks?.onJobDone?.(job);
    return job;
  }

  let finalJob: FleetJob | null = null;
  await consumeSSEStream(res, (eventName, parsed) => {
    if (eventName === 'error') {
      throw new Error(parsed?.error || '批量任务执行出错');
    } else if (eventName === 'job_start' && parsed?.job) {
      callbacks?.onJobStart?.(parsed.job as FleetJob);
    } else if (eventName === 'item_start' && parsed?.item) {
      callbacks?.onItemStart?.(parsed.item as FleetJobItem);
    } else if (eventName === 'item_output' && parsed?.server_id && parsed?.chunk) {
      callbacks?.onItemOutput?.(String(parsed.server_id), String(parsed.chunk));
    } else if (eventName === 'item_done' && parsed?.item) {
      callbacks?.onItemDone?.(parsed.item as FleetJobItem);
    } else if (eventName === 'job_done' && parsed?.job) {
      finalJob = parsed.job as FleetJob;
      callbacks?.onJobDone?.(finalJob);
    }
  });
  if (!finalJob) {
    throw new Error('批量任务输出流意外中断，未收到汇总结果');
  }
  return finalJob;
};

export const listFleetJobs = (limit = 30): Promise<FleetJob[]> =>
  requestJson(`/api/v1/automation/fleet/jobs?limit=${limit}`, undefined, '获取批量任务历史失败');

export const getFleetJob = (id: string): Promise<FleetJob> =>
  requestJson(`/api/v1/automation/fleet/jobs/${encodeURIComponent(id)}`, undefined, '获取批量任务详情失败');

export const listCronTasks = (): Promise<OpsCronTask[]> =>
  requestJson('/api/v1/automation/cron', undefined, '获取定时任务列表失败');

export const createCronTask = (task: Partial<OpsCronTask>): Promise<OpsCronTask> =>
  requestPostJson('/api/v1/automation/cron', task, '创建定时任务失败');

export const updateCronTask = (id: string, task: Partial<OpsCronTask>): Promise<OpsCronTask> =>
  requestPutJson(`/api/v1/automation/cron/${encodeURIComponent(id)}`, task, '更新定时任务失败');

export const deleteCronTask = (id: string): Promise<void> =>
  requestDelete(`/api/v1/automation/cron/${encodeURIComponent(id)}`, '删除定时任务失败');

export const runCronTaskNow = (id: string): Promise<{ status: string; job?: FleetJob }> =>
  requestPostJson(`/api/v1/automation/cron/${encodeURIComponent(id)}/run`, {}, '立即执行定时任务失败');

export const listHealRules = (): Promise<HealRule[]> =>
  requestJson('/api/v1/automation/heal/rules', undefined, '获取自愈规则失败');

export const createHealRule = (rule: Partial<HealRule>): Promise<HealRule> =>
  requestPostJson('/api/v1/automation/heal/rules', rule, '创建自愈规则失败');

export const updateHealRule = (id: string, rule: Partial<HealRule>): Promise<HealRule> =>
  requestPutJson(`/api/v1/automation/heal/rules/${encodeURIComponent(id)}`, rule, '更新自愈规则失败');

export const deleteHealRule = (id: string): Promise<void> =>
  requestDelete(`/api/v1/automation/heal/rules/${encodeURIComponent(id)}`, '删除自愈规则失败');

export const testHealRule = (id: string, serverId: string, dryRun = true): Promise<HealRun> =>
  requestPostJson(
    `/api/v1/automation/heal/rules/${encodeURIComponent(id)}/test`,
    { server_id: serverId, dry_run: dryRun },
    '演练测试自愈规则失败'
  );

export const listHealRuns = (params?: {
  status?: string;
  rule_id?: string;
  server_id?: string;
  limit?: number;
}): Promise<HealRun[]> => {
  const q = new URLSearchParams();
  if (params?.status) q.set('status', params.status);
  if (params?.rule_id) q.set('rule_id', params.rule_id);
  if (params?.server_id) q.set('server_id', params.server_id);
  if (params?.limit) q.set('limit', String(params.limit));
  const qs = q.toString();
  return requestJson(`/api/v1/automation/heal/runs${qs ? '?' + qs : ''}`, undefined, '获取自愈审计记录失败');
};

export const approveHealRun = (id: string): Promise<HealRun> =>
  requestPostJson(`/api/v1/automation/heal/runs/${encodeURIComponent(id)}/approve`, {}, '批准执行自愈动作失败');

export const rejectHealRun = (id: string): Promise<HealRun> =>
  requestPostJson(`/api/v1/automation/heal/runs/${encodeURIComponent(id)}/reject`, {}, '拒绝自愈动作失败');

export const getServerWARP = (
  serverId: string
): Promise<{ config: ServerWARPConfig; presets: string[] }> =>
  requestJson(`/api/v1/servers/${encodeURIComponent(serverId)}/warp`, undefined, '读取 WARP 分流配置失败');

export const saveServerWARP = (
  serverId: string,
  config: ServerWARPConfig
): Promise<{ success: boolean; applied_to_core: boolean; message: string; config: ServerWARPConfig }> =>
  requestPutJson(`/api/v1/servers/${encodeURIComponent(serverId)}/warp`, config, '保存并应用 WARP 分流配置失败');

export const registerFreeWARP = (): Promise<ServerWARPConfig> =>
  requestPostJson('/api/v1/warp/register', {}, '向 Cloudflare WARP 注册免费密钥失败');

/* ============================================================
 * NodeQuality (NQ) 一键综合测评 API
 * ============================================================ */

export interface NQStreamCallbacks {
  onMeta?: (result: import('../types').NQTestResult) => void;
  onStage?: (stage: string) => void;
  onReportUrl?: (url: string) => void;
  onOutput?: (chunk: string) => void;
  onDone?: (result: import('../types').NQTestResult) => void;
}

export const getServerNQTestStatus = (
  serverId: string
): Promise<import('../types').NQTestStatusResponse> =>
  requestJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/nq-test`,
    undefined,
    '获取 NodeQuality 测评状态失败'
  );

export const cancelServerNQTest = (serverId: string): Promise<void> =>
  requestDelete(`/api/v1/servers/${encodeURIComponent(serverId)}/nq-test`, '取消 NodeQuality 测评失败');

async function consumeNQSSEStream(
  res: Response,
  callbacks?: NQStreamCallbacks
): Promise<import('../types').NQTestResult> {
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || 'NodeQuality 测评请求失败');
  }

  const contentType = res.headers.get('Content-Type') || '';
  if (contentType.includes('application/json') || !res.body) {
    const rec: import('../types').NQTestResult = await res.json();
    callbacks?.onMeta?.(rec);
    if (rec.raw_output) callbacks?.onOutput?.(rec.raw_output);
    callbacks?.onDone?.(rec);
    return rec;
  }

  let finalResult: import('../types').NQTestResult | null = null;
  await consumeSSEStream(res, (eventName, parsed) => {
    if (eventName === 'meta' && parsed) {
      callbacks?.onMeta?.(parsed);
    } else if (eventName === 'stage' && parsed?.stage) {
      callbacks?.onStage?.(String(parsed.stage));
    } else if (eventName === 'report_url' && parsed?.report_url) {
      callbacks?.onReportUrl?.(String(parsed.report_url));
    } else if (eventName === 'output' && parsed?.chunk) {
      callbacks?.onOutput?.(String(parsed.chunk));
    } else if (eventName === 'error') {
      throw new Error(parsed?.error || 'NodeQuality 测评发生错误');
    } else if (eventName === 'done' && parsed) {
      finalResult = parsed;
      callbacks?.onDone?.(parsed);
    }
  });
  if (!finalResult) {
    throw new Error('NodeQuality 实时输出流中断');
  }
  return finalResult;
}

export const startServerNQTestStream = async (
  serverId: string,
  options: import('../types').NQTestOptions,
  callbacks?: NQStreamCallbacks,
  signal?: AbortSignal
): Promise<import('../types').NQTestResult> => {
  const res = await apiFetch(`/api/v1/servers/${encodeURIComponent(serverId)}/nq-test?stream=1`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    },
    body: JSON.stringify(options),
    signal,
  });
  return consumeNQSSEStream(res, callbacks);
};

export const attachServerNQTestStream = async (
  serverId: string,
  callbacks?: NQStreamCallbacks,
  signal?: AbortSignal
): Promise<import('../types').NQTestResult> => {
  const res = await apiFetch(`/api/v1/servers/${encodeURIComponent(serverId)}/nq-test?stream=1`, {
    method: 'GET',
    headers: {
      Accept: 'text/event-stream',
    },
    signal,
  });
  return consumeNQSSEStream(res, callbacks);
};

// ============================================================
// 文件管理 (File Manager)
// ============================================================

export const listServerFiles = (
  serverId: string,
  path: string,
  showHidden = false
): Promise<FileListResponse> => {
  const params = new URLSearchParams();
  if (path) params.set('path', path);
  if (showHidden) params.set('show_hidden', '1');
  const qs = params.toString();
  return requestJson<FileListResponse>(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files${qs ? `?${qs}` : ''}`,
    undefined,
    '获取目录列表失败'
  );
};

export const createFileDownloadTicket = (
  serverId: string,
  path: string
): Promise<{ ticket: string; expires_in: number }> => {
  return requestPostJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files/download-ticket`,
    { path },
    '创建下载票据失败'
  );
};

export const buildFileDownloadURL = (serverId: string, ticket: string): string => {
  return `/api/v1/servers/${encodeURIComponent(serverId)}/files/download?ticket=${encodeURIComponent(ticket)}`;
};

export interface FileContentResponse {
  path: string;
  name: string;
  size: number;
  mtime: number;
  content: string;
}

export const readServerFileContent = (
  serverId: string,
  path: string
): Promise<FileContentResponse> => {
  const params = new URLSearchParams({ path });
  return requestJson<FileContentResponse>(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files/content?${params.toString()}`,
    undefined,
    '读取文件内容失败'
  );
};

export const saveServerFileContent = (
  serverId: string,
  path: string,
  content: string
): Promise<{ status: string; path: string; bytes: number }> => {
  return requestJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files/content`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path, content }),
    },
    '保存文件内容失败'
  );
};

export const createServerFile = (
  serverId: string,
  dir: string,
  name: string
): Promise<{ status: string; name: string; path: string; bytes: number }> => {
  const emptyFile = new File([], name, { type: 'text/plain' });
  return uploadServerFile(serverId, dir, emptyFile, false).promise;
};

export const createServerDirectory = (
  serverId: string,
  dir: string,
  name: string
): Promise<{ status: string; path: string }> => {
  return requestPostJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files/mkdir`,
    { dir, name },
    '创建文件夹失败'
  );
};

export const renameServerFile = (
  serverId: string,
  path: string,
  newName: string
): Promise<{ status: string; path: string }> => {
  return requestPostJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files/rename`,
    { path, new_name: newName },
    '重命名失败'
  );
};

export const deleteServerFile = (
  serverId: string,
  path: string,
  recursive = false
): Promise<{ status: string; path: string }> => {
  const params = new URLSearchParams({ path });
  if (recursive) params.set('recursive', '1');
  return requestJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/files?${params.toString()}`,
    { method: 'DELETE' },
    '删除失败'
  );
};

export interface UploadTaskHandle {
  promise: Promise<{ status: string; name: string; path: string; bytes: number }>;
  cancel: () => void;
}

export const uploadServerFile = (
  serverId: string,
  dir: string,
  file: File,
  overwrite: boolean,
  onProgress?: (loaded: number, total: number) => void
): UploadTaskHandle => {
  const xhr = new XMLHttpRequest();
  const params = new URLSearchParams({
    dir,
    name: file.name,
    overwrite: overwrite ? '1' : '0',
  });
  const url = `/api/v1/servers/${encodeURIComponent(serverId)}/files/upload?${params.toString()}`;

  const promise = new Promise<{ status: string; name: string; path: string; bytes: number }>((resolve, reject) => {
    xhr.open('PUT', url, true);
    const token = getAuthToken();
    if (token) {
      xhr.setRequestHeader('Authorization', `Bearer ${token}`);
    }

    xhr.upload.onprogress = (ev) => {
      if (onProgress) {
        const total = ev.lengthComputable && ev.total > 0 ? ev.total : file.size;
        onProgress(ev.loaded, total);
      }
    };

    xhr.onload = () => {
      let parsed: any = {};
      try {
        parsed = JSON.parse(xhr.responseText || '{}');
      } catch {
        parsed = {};
      }
      if (xhr.status === 401) {
        removeAuthToken();
        window.dispatchEvent(new CustomEvent('qy-auth-unauthorized'));
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(parsed);
        return;
      }
      reject(new ApiError(xhr.status, parsed.error || '上传失败', parsed.code));
    };

    xhr.onerror = () => {
      reject(new ApiError(0, '网络中断，上传失败'));
    };

    xhr.onabort = () => {
      reject(new ApiError(0, '已取消上传', 'canceled'));
    };

    xhr.send(file);
  });

  return {
    promise,
    cancel: () => xhr.abort(),
  };
};

// ============================================================
// 临时端口映射 (Ephemeral Port Forwarding)
// ============================================================

export const listPortForwards = async (serverId: string): Promise<PortForwardSession[]> => {
  const data = await requestJson<PortForwardSession[]>(
    `/api/v1/servers/${encodeURIComponent(serverId)}/port-forwards`,
    undefined,
    '获取端口映射列表失败'
  );
  return Array.isArray(data) ? data : [];
};

export const createPortForward = (
  serverId: string,
  req: CreatePortForwardRequest
): Promise<PortForwardSession> => {
  return requestPostJson(
    `/api/v1/servers/${encodeURIComponent(serverId)}/port-forwards`,
    req,
    '创建端口映射失败'
  );
};

export const revokePortForward = (serverId: string, token: string): Promise<void> => {
  return requestDelete(
    `/api/v1/servers/${encodeURIComponent(serverId)}/port-forwards/${encodeURIComponent(token)}`,
    '停止端口映射失败'
  );
};






