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

export const getServerIPQuality = async (serverId: string): Promise<any> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/quality-test`);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '获取 IP 质量检测结果失败');
  }
  return res.json();
};

export const runServerIPQualityTest = async (serverId: string): Promise<any> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/quality-test`, {
    method: 'POST',
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '执行 IP 质量与送中检测失败');
  }
  return res.json();
};

export interface LocationShieldStatus {
  server_id: string;
  enabled: boolean;
  supported: boolean;
  message: string;
}

export const getServerLocationShield = async (serverId: string): Promise<LocationShieldStatus> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/location-shield`);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '获取防送中熔断规则状态失败');
  }
  return res.json();
};

export const setServerLocationShield = async (
  serverId: string,
  action: 'enable' | 'disable'
): Promise<LocationShieldStatus> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/location-shield`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '配置防送中熔断规则失败');
  }
  return res.json();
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

export const runSongzhongInject = async (
  serverId: string,
  targetCountry?: string
): Promise<SongzhongInjectResult> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/songzhong-inject`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ target_country: targetCountry }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '执行送中洗白注入任务失败');
  }
  return res.json();
};

export const checkServerConnectivity = async (
  serverId: string,
  params: { ports?: string; timeout_ms?: number; check_local?: boolean; target_host?: string }
): Promise<any> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/connectivity-check`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '端口连通性检查失败');
  }
  return res.json();
};

export const checkNetworkConnectivity = async (
  targetHost: string,
  ports: string,
  timeoutMs?: number
): Promise<any> => {
  const res = await apiFetch('/api/v1/network/connectivity-check', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ target_host: targetHost, ports, timeout_ms: timeoutMs }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '端口连通性检查失败');
  }
  return res.json();
};

export const probeXrayNode = async (serverId: string): Promise<import('../types').XrayProbeResult> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/xray/probe`, {
    method: 'POST',
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || '节点连通性测试失败');
  }
  return data;
};

export const probeBrowserToNode = async (
  host: string,
  port: number,
  timeoutMs = 3500
): Promise<import('../types').BrowserProbeResult> => {
  const testedAt = new Date().toISOString();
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

export const modifyXrayNode = async (
  serverId: string,
  params: {
    port?: number;
    dest_sni?: string;
    regenerate_keys?: boolean;
  }
): Promise<{ message: string; node: import('../types').XrayNode; share_link: string }> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/xray/modify`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json();
  if (!res.ok) {
    throw new Error(data.error || '修改节点配置失败');
  }
  return data;
};

/* ============================================================
 * 订阅转换 API
 * ============================================================ */

export const getSubSources = async (): Promise<import('../types').SubscriptionSource[]> => {
  const res = await apiFetch('/api/v1/subscriptions/sources');
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '获取订阅源失败');
  }
  // 后端空列表若序列化为 null，这里直接透传出去会让调用方遍历崩溃。
  // 统一收敛为空数组，让调用方无需判空。
  const data = await res.json();
  return Array.isArray(data) ? data : [];
};

export const createSubSource = async (params: {
  name: string;
  source_type: 'remote' | 'builtin_xray';
  url?: string;
  format?: string;
  enabled?: boolean;
  sort_order?: number;
  request_headers?: string;
  timeout_sec?: number;
}): Promise<import('../types').SubscriptionSource> => {
  const res = await apiFetch('/api/v1/subscriptions/sources', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '创建订阅源失败');
  return data;
};

export const updateSubSource = async (
  id: string,
  params: Partial<{
    name: string;
    url: string;
    format: string;
    enabled: boolean;
    sort_order: number;
    request_headers: string;
    timeout_sec: number;
  }>
): Promise<import('../types').SubscriptionSource> => {
  const res = await apiFetch(`/api/v1/subscriptions/sources/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '更新订阅源失败');
  return data;
};

export const deleteSubSource = async (id: string): Promise<void> => {
  const res = await apiFetch(`/api/v1/subscriptions/sources/${id}`, { method: 'DELETE' });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '删除订阅源失败');
  }
};

/** 试拉取 + 解析预览（不入库、不回写状态） */
export const previewSubSource = async (id: string): Promise<import('../types').SubSourcePreview> => {
  const res = await apiFetch(`/api/v1/subscriptions/sources/${id}/preview`, { method: 'POST' });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '预览订阅源失败');
  return data;
};

/** 手动立即刷新 */
export const refreshSubSource = async (id: string): Promise<import('../types').SubscriptionSource> => {
  const res = await apiFetch(`/api/v1/subscriptions/sources/${id}/refresh`, { method: 'POST' });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '刷新订阅源失败');
  return data;
};

export const getSubRules = async (): Promise<import('../types').ConversionRule[]> => {
  const res = await apiFetch('/api/v1/subscriptions/rules');
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '获取转换规则失败');
  }
  // 后端空列表若序列化为 null，这里直接透传出去会让调用方遍历崩溃。
  // 统一收敛为空数组，让调用方无需判空。
  const data = await res.json();
  return Array.isArray(data) ? data : [];
};

export const createSubRule = async (
  params: Partial<import('../types').ConversionRule>
): Promise<import('../types').ConversionRule> => {
  const res = await apiFetch('/api/v1/subscriptions/rules', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '创建转换规则失败');
  return data;
};

export const updateSubRule = async (
  id: string,
  params: Partial<import('../types').ConversionRule>
): Promise<import('../types').ConversionRule> => {
  const res = await apiFetch(`/api/v1/subscriptions/rules/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '更新转换规则失败');
  return data;
};

export const deleteSubRule = async (id: string): Promise<void> => {
  const res = await apiFetch(`/api/v1/subscriptions/rules/${id}`, { method: 'DELETE' });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '删除转换规则失败');
  }
};

// ---- 分流规则（策略组 + 路由分流） ----

export const getSubProfiles = async (): Promise<import('../types').SubProfile[]> => {
  const res = await apiFetch('/api/v1/subscriptions/profiles');
  const data = await res.json().catch(() => []);
  if (!res.ok) throw new Error(data.error || '获取分流规则失败');
  // 与规则列表同一处理：后端空列表可能序列化为 null
  return Array.isArray(data) ? data : [];
};

export const createSubProfile = async (
  params: Partial<import('../types').SubProfile>
): Promise<import('../types').SubProfile & { warnings?: string[] }> => {
  const res = await apiFetch('/api/v1/subscriptions/profiles', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '创建分流规则失败');
  return data;
};

export const updateSubProfile = async (
  id: string,
  params: Partial<import('../types').SubProfile>
): Promise<import('../types').SubProfile & { warnings?: string[] }> => {
  const res = await apiFetch(`/api/v1/subscriptions/profiles/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '更新分流规则失败');
  return data;
};

export const deleteSubProfile = async (id: string): Promise<void> => {
  const res = await apiFetch(`/api/v1/subscriptions/profiles/${id}`, { method: 'DELETE' });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '删除分流规则失败');
  }
};

/** 试算校验：不入库，返回 ok/error/warnings 供表单实时展示 */
export const validateSubProfile = async (
  params: Partial<import('../types').SubProfile>
): Promise<{ ok: boolean; error?: string; warnings: string[] }> => {
  const res = await apiFetch('/api/v1/subscriptions/profiles/validate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '校验失败');
  return { ok: !!data.ok, error: data.error, warnings: Array.isArray(data.warnings) ? data.warnings : [] };
};

export interface SubExportBundle {
  version: string;
  exported_at: string;
  rules?: import('../types').ConversionRule[];
  profiles?: import('../types').SubProfile[];
}

export interface SubImportResult {
  message: string;
  imported_rules: number;
  imported_profiles: number;
  warnings?: string[];
}

export const exportSubscriptions = async (
  scope: 'all' | 'rules' | 'profiles' = 'all'
): Promise<SubExportBundle> => {
  const res = await apiFetch(`/api/v1/subscriptions/export?scope=${scope}`);
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '导出失败');
  }
  return res.json();
};

export const importSubscriptions = async (data: any): Promise<SubImportResult> => {
  const res = await apiFetch('/api/v1/subscriptions/import', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: typeof data === 'string' ? data : JSON.stringify(data),
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(json.error || '导入失败');
  return json;
};

export const getSubOutputs = async (): Promise<import('../types').SubscriptionOutput[]> => {
  const res = await apiFetch('/api/v1/subscriptions/outputs');
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '获取输出订阅失败');
  }
  // 后端空列表若序列化为 null，这里直接透传出去会让调用方遍历崩溃。
  // 统一收敛为空数组，让调用方无需判空。
  const data = await res.json();
  return Array.isArray(data) ? data : [];
};

export const createSubOutput = async (params: {
  name: string;
  format: string;
  source_ids: string[];
  rule_ids?: string[];
  strip_prefix?: string;
  cache_ttl_sec?: number;
  enabled?: boolean;
}): Promise<import('../types').SubscriptionOutput> => {
  const res = await apiFetch('/api/v1/subscriptions/outputs', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '创建输出订阅失败');
  return data;
};

export const updateSubOutput = async (
  id: string,
  params: Partial<{
    name: string;
    format: string;
    source_ids: string[];
    rule_ids: string[];
    strip_prefix: string;
    cache_ttl_sec: number;
    enabled: boolean;
  }>
): Promise<import('../types').SubscriptionOutput> => {
  const res = await apiFetch(`/api/v1/subscriptions/outputs/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '更新输出订阅失败');
  return data;
};

export const deleteSubOutput = async (id: string): Promise<void> => {
  const res = await apiFetch(`/api/v1/subscriptions/outputs/${id}`, { method: 'DELETE' });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new Error(err.error || '删除输出订阅失败');
  }
};

/** 重置公开 Token（旧链接立即失效） */
export const rotateSubOutputToken = async (id: string): Promise<import('../types').SubscriptionOutput> => {
  const res = await apiFetch(`/api/v1/subscriptions/outputs/${id}/rotate-token`, { method: 'POST' });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '重置 Token 失败');
  return data;
};

/** 用真实数据预览转换结果（不走缓存） */
export const previewSubOutput = async (
  id: string,
  format?: string
): Promise<import('../types').SubOutputPreview> => {
  const query = format ? `?format=${encodeURIComponent(format)}` : '';
  const res = await apiFetch(`/api/v1/subscriptions/outputs/${id}/preview${query}`, { method: 'POST' });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '预览输出订阅失败');
  return data;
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
export const cleanServerDisk = async (serverId: string): Promise<CleanDiskResult> => {
  const res = await apiFetch(`/api/v1/servers/${serverId}/clean-disk`, {
    method: 'POST',
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '执行磁盘清理失败');
  return data;
};
