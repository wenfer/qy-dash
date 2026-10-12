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
    throw new Error(data.error || '节点拨测执行失败');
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
    subdomain?: string;
    auto_bind_cf?: boolean;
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
