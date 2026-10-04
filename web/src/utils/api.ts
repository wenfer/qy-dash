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
