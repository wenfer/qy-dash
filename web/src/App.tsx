import React, { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import { Server, ServerWithStats, GlobalOverview, CloudflareConfig, PurgeResult } from './types';
import { Header, NavPage } from './components/Header';
import type { SubTab } from './components/SubscriptionPage';
import { OverviewStats } from './components/OverviewStats';
import { ServerCard } from './components/ServerCard';
import { ServerTable } from './components/ServerTable';
import { DashboardModals } from './components/DashboardModals';
import { useDashboardModals } from './hooks/useDashboardModals';
import { LoginModal } from './components/LoginModal';

const SubscriptionPage = React.lazy(() =>
  import('./components/SubscriptionPage').then((m) => ({ default: m.SubscriptionPage }))
);
const ScriptLibraryPage = React.lazy(() =>
  import('./components/ScriptLibraryPage').then((m) => ({ default: m.ScriptLibraryPage }))
);
const AutomationPage = React.lazy(() =>
  import('./components/AutomationPage').then((m) => ({ default: m.AutomationPage }))
);
const SharedTerminalPage = React.lazy(() =>
  import('./components/SharedTerminalPage').then((m) => ({ default: m.SharedTerminalPage }))
);
const PublicStatusPage = React.lazy(() =>
  import('./components/PublicStatusPage').then((m) => ({ default: m.PublicStatusPage }))
);
import { isServerOnline } from './utils/format';
import { apiFetch, getWsUrl, checkAuth, logout, reorderServers, setAuthToken, getPublicStatus, getThemes, getAutomationSummary } from './utils/api';
import { confirmAction, showToast } from './utils/feedback';
import { Theme, getStoredTheme, applyThemeToDocument, BUILTIN_THEME_PACKS } from './utils/theme';
import { ThemePack } from './types';
import {
  Plus,
  Search,
  X,
  Server as ServerIcon,
  ShieldCheck,
  RotateCw,
  AlertTriangle,
  Globe,
  ArrowUpDown,
  Zap,
} from 'lucide-react';
import { getRenewalInfo } from './utils/billing';
import { flagOf } from './utils/geo';

export type ServerSortOption =
  | 'manual'
  | 'created_asc'
  | 'created_desc'
  | 'name_asc'
  | 'latency_asc'
  | 'traffic_desc';

interface CountryOption {
  code: string;
  name: string;
  flag: string;
  count: number;
}

const parseTimestamp = (iso?: string): number => {
  if (!iso) return 0;
  const t = new Date(iso).getTime();
  return Number.isNaN(t) ? 0 : t;
};

const DashboardMain: React.FC = () => {
  // Auth state: null means verifying on startup, false means logged out, true means authenticated
  const [isAuthenticated, setIsAuthenticated] = useState<boolean | null>(null);
  const [username, setUsername] = useState<string>('admin');

  const [servers, setServers] = useState<ServerWithStats[]>([]);
  const [overview, setOverview] = useState<GlobalOverview | null>(null);
  const [cfConfig, setCfConfig] = useState<CloudflareConfig | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const wsConnectedRef = useRef(false);
  wsConnectedRef.current = wsConnected;
  const wsReconnectRef = useRef<(() => void) | null>(null);
  const fetchSeqRef = useRef(0);
  const [viewMode, setViewMode] = useState<'grid' | 'table'>(() => {
    // Honour the operator's last choice; table view matters most on phones,
    // where three-column cards force a lot of vertical scrolling.
    const saved = localStorage.getItem('qy-dash:view-mode') || localStorage.getItem('qy-xray:view-mode');
    return saved === 'table' || saved === 'grid' ? saved : window.innerWidth < 640 ? 'table' : 'grid';
  });
  const [loading, setLoading] = useState(true);

  // Persist the view choice so it survives reloads.
  useEffect(() => {
    localStorage.setItem('qy-dash:view-mode', viewMode);
  }, [viewMode]);

  // Search, Filter and Sort States
  const [searchQuery, setSearchQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState<'all' | 'online' | 'offline' | 'xray' | 'expiring'>('all');
  const [countryFilter, setCountryFilter] = useState<string>('all');
  const [sortBy, setSortBy] = useState<ServerSortOption>(() => {
    try {
      const saved = localStorage.getItem('qy-dash:server-sort-by') as ServerSortOption;
      if (
        saved &&
        ['manual', 'created_asc', 'created_desc', 'name_asc', 'latency_asc', 'traffic_desc'].includes(saved)
      ) {
        return saved;
      }
    } catch (_) {}
    return 'manual';
  });

  const handleSortChange = (newSort: ServerSortOption) => {
    setSortBy(newSort);
    try {
      localStorage.setItem('qy-dash:server-sort-by', newSort);
    } catch (_) {}
  };

  // Modal & Drawer State Management Hook
  const modals = useDashboardModals();

  // Top-level Navigation Page State with URL hash sync
  const [currentPage, setCurrentPage] = useState<NavPage>(() => {
    const hash = window.location.hash;
    const hashLower = hash.toLowerCase();
    if (hashLower.startsWith('#/automation')) return 'automation';
    if (hashLower.startsWith('#/scripts')) return 'scripts';
    if (hashLower.includes('sub') || hashLower.includes('node')) return 'subscriptions';
    return 'servers';
  });

  const [initialSubTab, setInitialSubTab] = useState<SubTab>(() => {
    const hash = window.location.hash.toLowerCase();
    if (hash.includes('source')) return 'sources';
    if (hash.includes('rule') || hash.includes('profile')) return 'profiles';
    if (hash.includes('node')) return 'nodes';
    if (hash.includes('output')) return 'outputs';
    return 'outputs';
  });

  useEffect(() => {
    const handleHashChange = () => {
      const hash = window.location.hash;
      const hashLower = hash.toLowerCase();
      if (hashLower.startsWith('#/automation')) {
        setCurrentPage('automation');
      } else if (hashLower.startsWith('#/scripts')) {
        setCurrentPage('scripts');
      } else if (hashLower.includes('sub') || hashLower.includes('node')) {
        setCurrentPage('subscriptions');
        if (hashLower.includes('source')) setInitialSubTab('sources');
        else if (hashLower.includes('rule') || hashLower.includes('profile')) setInitialSubTab('profiles');
        else if (hashLower.includes('node')) setInitialSubTab('nodes');
        else if (hashLower.includes('output')) setInitialSubTab('outputs');
        else setInitialSubTab('outputs');
      } else {
        setCurrentPage('servers');
      }
    };
    window.addEventListener('hashchange', handleHashChange);
    return () => window.removeEventListener('hashchange', handleHashChange);
  }, []);

  const handleNavigatePage = (page: NavPage) => {
    setCurrentPage(page);
    if (page === 'subscriptions') {
      window.location.hash = '#/subscriptions';
    } else if (page === 'automation') {
      window.location.hash = '#/automation';
    } else if (page === 'scripts') {
      window.location.hash = '#/scripts';
    } else {
      window.location.hash = '#/servers';
    }
  };

  // Dual-sided purge progress feedback (host ID currently being purged)
  const [purgingId, setPurgingId] = useState<string | null>(null);
  const [pendingHealCount, setPendingHealCount] = useState<number>(0);

  const [theme, setTheme] = useState<Theme>(getStoredTheme);
  const [activeThemePack, setActiveThemePack] = useState<ThemePack | null>(null);
  const [publicEnabled, setPublicEnabled] = useState(false);
  const [showVisitorLogin, setShowVisitorLogin] = useState(false);
  const [oidcError, setOidcError] = useState<string | null>(null);
  const [isPublicHash, setIsPublicHash] = useState(() => window.location.hash.toLowerCase().startsWith('#/status'));
  const [privacyMode, setPrivacyMode] = useState<boolean>(() => {
    try {
      return localStorage.getItem('qy-dash:privacy-mode') === '1';
    } catch {
      return false;
    }
  });

  const handleTogglePrivacy = () => {
    setPrivacyMode((prev) => {
      const next = !prev;
      try {
        localStorage.setItem('qy-dash:privacy-mode', next ? '1' : '0');
      } catch {}
      return next;
    });
  };

  const handleToggleTheme = () => {
    const nextTheme: Theme = theme === 'light' ? 'dark' : 'light';
    setTheme(nextTheme);
    applyThemeToDocument(nextTheme, activeThemePack);
  };

  useEffect(() => {
    applyThemeToDocument(theme, activeThemePack);
  }, [theme, activeThemePack]);

  // Check auth status, OIDC callback, public status & theme pack on mount
  useEffect(() => {
    let mounted = true;

    const handleHashStatus = () => {
      setIsPublicHash(window.location.hash.toLowerCase().startsWith('#/status'));
    };
    window.addEventListener('hashchange', handleHashStatus);

    // Handle OIDC redirect fragment (#oidc_token=...&username=... or #oidc_error=...)
    const rawHash = window.location.hash;
    if (rawHash.startsWith('#oidc_token=')) {
      const params = new URLSearchParams(rawHash.slice(1));
      const tok = params.get('oidc_token');
      const usr = params.get('username');
      if (tok) {
        setAuthToken(tok);
        if (usr) setUsername(usr);
        window.history.replaceState(null, '', '#/servers');
      }
    } else if (rawHash.startsWith('#oidc_error=')) {
      const params = new URLSearchParams(rawHash.slice(1));
      setOidcError(params.get('oidc_error') || 'OIDC 登录失败');
      window.history.replaceState(null, '', '#/');
    }

    // Load active theme pack from server
    getThemes()
      .then((cfg) => {
        if (!mounted) return;
        const packs = [...BUILTIN_THEME_PACKS, ...(cfg.custom_packs || [])];
        const found = packs.find((p) => p.id === cfg.active_theme_id) || BUILTIN_THEME_PACKS[0];
        setActiveThemePack(found);
      })
      .catch(() => {});

    const verify = async () => {
      const [res, pub] = await Promise.all([
        checkAuth(),
        getPublicStatus().catch(() => ({ enabled: false })),
      ]);
      if (!mounted) return;
      setPublicEnabled(Boolean(pub.enabled));
      if (res.authenticated) {
        setIsAuthenticated(true);
        if (res.username) setUsername(res.username);
      } else {
        setIsAuthenticated(false);
      }
    };

    verify();

    const handleUnauthorized = () => {
      setIsAuthenticated(false);
    };
    window.addEventListener('qy-auth-unauthorized', handleUnauthorized);

    return () => {
      mounted = false;
      window.removeEventListener('hashchange', handleHashStatus);
      window.removeEventListener('qy-auth-unauthorized', handleUnauthorized);
    };
  }, []);

  const fetchAllData = useCallback(async () => {
    if (isAuthenticated !== true) return;
    const seq = ++fetchSeqRef.current;
    try {
      const [serversRes, overviewRes] = await Promise.all([
        apiFetch('/api/v1/servers').catch(() => null),
        apiFetch('/api/v1/overview').catch(() => null),
      ]);

      if (seq !== fetchSeqRef.current) return;

      if (serversRes && serversRes.ok) {
        const serversData = await serversRes.json();
        if (seq === fetchSeqRef.current) {
          setServers(serversData);
        }
      }
      if (overviewRes && overviewRes.ok) {
        const overviewData = await overviewRes.json();
        if (seq === fetchSeqRef.current) {
          setOverview(overviewData);
        }
      }
      getAutomationSummary()
        .then((sum) => {
          if (seq === fetchSeqRef.current) {
            setPendingHealCount(sum.pending_approvals || 0);
          }
        })
        .catch(() => {});
    } catch (err) {
      console.error('Failed to fetch dashboard data:', err);
    } finally {
      setLoading(false);
    }
  }, [isAuthenticated]);

  // Initial data fetch (including static Cloudflare config once) once authenticated
  useEffect(() => {
    if (isAuthenticated !== true) return;
    void fetchAllData();
    apiFetch('/api/v1/settings/cloudflare')
      .then((res) => (res && res.ok ? res.json() : null))
      .then((cfData) => {
        if (cfData) setCfConfig(cfData);
      })
      .catch(() => {});
  }, [isAuthenticated, fetchAllData]);

  // Establish WebSocket connection for real-time host probe metrics
  useEffect(() => {
    if (isAuthenticated !== true) return;

    let ws: WebSocket | null = null;
    let reconnectTimeout: ReturnType<typeof setTimeout> | null = null;
    let livenessCheckTimer: ReturnType<typeof setTimeout> | null = null;
    let reconnectAttempt = 0;
    let hasOpenedOnce = false;
    let lastActivityAt = Date.now();
    let lastResumeAt = 0;
    let isUnmounted = false;

    // 针对大集群微批次缓冲：合并 150ms 内到达的高频单节点心跳帧，
    // 避免 50+ 节点每秒触发十几次全量组件树重渲染，降低主线程开销与卡顿
    const pendingUpdates = new Map<string, ServerWithStats>();
    let batchTimer: ReturnType<typeof setTimeout> | null = null;

    const flushBatch = () => {
      batchTimer = null;
      if (pendingUpdates.size === 0 || isUnmounted) return;

      const updates = new Map(pendingUpdates);
      pendingUpdates.clear();

      setServers((prev) => {
        let hasChanges = false;
        const updated = prev.map((item) => {
          const sws = updates.get(item.server.id);
          if (!sws) return item;
          hasChanges = true;
          updates.delete(item.server.id);

          const updatedServer = {
            ...item.server,
            ...sws.server,
            gfw_status_v4:
              sws.server.gfw_status_v4 && sws.server.gfw_status_v4 !== 'unknown'
                ? sws.server.gfw_status_v4
                : item.server.gfw_status_v4 || sws.server.gfw_status_v4,
            gfw_status_v6:
              sws.server.gfw_status_v6 && sws.server.gfw_status_v6 !== 'unknown'
                ? sws.server.gfw_status_v6
                : item.server.gfw_status_v6 || sws.server.gfw_status_v6,
            gfw_checked_at: sws.server.gfw_checked_at || item.server.gfw_checked_at,
          };
          return {
            ...item,
            ...sws,
            server: updatedServer,
            stats: sws.stats ? { ...sws.stats } : item.stats,
          };
        });

        // 首次上报的新节点追加到末尾
        if (updates.size > 0) {
          hasChanges = true;
          for (const newSws of updates.values()) {
            updated.push(newSws);
          }
        }

        return hasChanges ? updated : prev;
      });
    };

    const scheduleBatchFlush = () => {
      if (batchTimer) return;
      batchTimer = setTimeout(flushBatch, 150);
    };

    const connect = () => {
      if (isUnmounted) return;
      if (reconnectTimeout) {
        clearTimeout(reconnectTimeout);
        reconnectTimeout = null;
      }
      const wsUrl = getWsUrl('/ws/metrics');
      const socket = new WebSocket(wsUrl);
      ws = socket;

      socket.onopen = () => {
        if (isUnmounted || socket !== ws) {
          socket.close();
          return;
        }
        reconnectAttempt = 0;
        lastActivityAt = Date.now();
        setWsConnected(true);
        if (hasOpenedOnce) {
          void fetchAllData();
        }
        hasOpenedOnce = true;
      };

      socket.onmessage = (event) => {
        if (isUnmounted || socket !== ws) return;
        lastActivityAt = Date.now();
        try {
          const data: (ServerWithStats & { type?: string }) | null = JSON.parse(event.data);
          if (!data || data.type === 'pong' || !data.server?.id) return;
          pendingUpdates.set(data.server.id, data);
          scheduleBatchFlush();
        } catch (e) {
          console.error('Failed to parse WS metrics frame:', e);
        }
      };

      socket.onclose = () => {
        if (isUnmounted || socket !== ws) return;
        ws = null;
        setWsConnected(false);
        void fetchAllData(); // WebSocket 中断时立即以 HTTP 兜底补齐一次全量状态
        const delay = Math.min(30000, 1500 * Math.pow(2, reconnectAttempt));
        reconnectAttempt += 1;
        reconnectTimeout = setTimeout(connect, delay);
      };

      socket.onerror = () => {
        if (isUnmounted || socket !== ws) return;
        socket.close();
      };
    };

    const forceReconnect = (withFetch = true) => {
      if (isUnmounted) return;
      if (reconnectTimeout) {
        clearTimeout(reconnectTimeout);
        reconnectTimeout = null;
      }
      if (livenessCheckTimer) {
        clearTimeout(livenessCheckTimer);
        livenessCheckTimer = null;
      }
      const oldWs = ws;
      ws = null;
      if (oldWs) {
        try {
          oldWs.close();
        } catch {}
      }
      setWsConnected(false);
      reconnectAttempt = 0;
      if (withFetch) {
        void fetchAllData();
      }
      connect();
    };

    wsReconnectRef.current = () => forceReconnect(false);
    connect();

    // Degraded fallback polling every 10s ONLY when visible AND WS is disconnected
    const pollInterval = setInterval(() => {
      if (document.visibilityState === 'visible' && !wsConnectedRef.current) {
        void fetchAllData();
      }
    }, 10000);

    // Client-side heartbeat & zombie-WS watchdog (detects silent half-open TCP after OS sleep / NAT drop)
    const heartbeatInterval = setInterval(() => {
      if (isUnmounted || document.visibilityState !== 'visible') return;
      if (ws && ws.readyState === WebSocket.OPEN) {
        const idleMs = Date.now() - lastActivityAt;
        if (idleMs > 35000) {
          forceReconnect(true);
        } else if (idleMs > 15000) {
          try {
            ws.send('ping');
          } catch {
            forceReconnect(true);
          }
        }
      } else if (!ws || ws.readyState === WebSocket.CLOSED) {
        if (!reconnectTimeout) {
          connect();
        }
      }
    }, 15000);

    // Low-frequency summary sync (overview + pending heal badge) when WS is active
    const summaryInterval = setInterval(() => {
      if (document.visibilityState === 'visible' && wsConnectedRef.current) {
        apiFetch('/api/v1/overview')
          .then((res) => (res && res.ok ? res.json() : null))
          .then((data) => {
            if (data) setOverview(data);
          })
          .catch(() => {});
        getAutomationSummary()
          .then((sum) => setPendingHealCount(sum.pending_approvals || 0))
          .catch(() => {});
      }
    }, 60000);

    // 页面可见性与系统休眠唤醒感知：立即拉取全量状态并探测/重连僵尸 WebSocket
    const triggerResumeSync = (forceImmediate = false) => {
      if (isUnmounted || document.visibilityState !== 'visible') return;
      const now = Date.now();
      if (!forceImmediate && now - lastResumeAt < 1500) return;
      lastResumeAt = now;

      void fetchAllData();

      if (!ws || ws.readyState === WebSocket.CLOSED || ws.readyState === WebSocket.CLOSING) {
        reconnectAttempt = 0;
        connect();
      } else if (ws.readyState === WebSocket.OPEN && now - lastActivityAt > 20000) {
        const socket = ws;
        const probeBaseline = lastActivityAt;
        try {
          socket.send('ping');
          if (livenessCheckTimer) clearTimeout(livenessCheckTimer);
          livenessCheckTimer = setTimeout(() => {
            livenessCheckTimer = null;
            if (!isUnmounted && ws === socket && lastActivityAt === probeBaseline) {
              forceReconnect(true);
            }
          }, 4000);
        } catch {
          forceReconnect(false);
        }
      }
    };

    const onVisibleResume = () => triggerResumeSync(false);
    const onWindowResume = () => triggerResumeSync(false);
    const onOnlineResume = () => triggerResumeSync(true);

    document.addEventListener('visibilitychange', onVisibleResume);
    window.addEventListener('focus', onWindowResume);
    window.addEventListener('pageshow', onWindowResume);
    window.addEventListener('online', onOnlineResume);

    return () => {
      isUnmounted = true;
      wsReconnectRef.current = null;
      const activeWs = ws;
      ws = null;
      if (activeWs) activeWs.close();
      if (reconnectTimeout) clearTimeout(reconnectTimeout);
      if (livenessCheckTimer) clearTimeout(livenessCheckTimer);
      if (batchTimer) clearTimeout(batchTimer);
      clearInterval(pollInterval);
      clearInterval(heartbeatInterval);
      clearInterval(summaryInterval);
      document.removeEventListener('visibilitychange', onVisibleResume);
      window.removeEventListener('focus', onWindowResume);
      window.removeEventListener('pageshow', onWindowResume);
      window.removeEventListener('online', onOnlineResume);
    };
  }, [isAuthenticated, fetchAllData]);

  // 计算即将在 7 天内到期或已过期的机器列表（提前7天续费提醒）
  const expiringServers = useMemo(() => {
    return servers
      .map((item) => ({
        item,
        renewal: getRenewalInfo(item.server.expires_at),
      }))
      .filter((x) => x.renewal.hasExpiry && x.renewal.isWarning);
  }, [servers]);

  // 提取唯一国家/地区列表（带节点数统计）
  const availableCountries = useMemo<CountryOption[]>(() => {
    const map = new Map<string, CountryOption>();
    for (const s of servers) {
      const rawCode = (s.server.country_code || '').trim().toUpperCase();
      const code = rawCode || 'UNKNOWN';
      const existing = map.get(code);
      if (existing) {
        existing.count += 1;
        if (s.server.country_name && (!existing.name || existing.name === rawCode)) {
          existing.name = s.server.country_name;
        }
      } else {
        const flag = rawCode ? flagOf(rawCode) : '';
        const name = code === 'UNKNOWN' ? '未识别地区' : (s.server.country_name || rawCode);
        map.set(code, {
          code,
          name,
          flag,
          count: 1,
        });
      }
    }

    return Array.from(map.values()).sort((a, b) => {
      if (a.code === 'UNKNOWN') return 1;
      if (b.code === 'UNKNOWN') return -1;
      return b.count - a.count || a.name.localeCompare(b.name, 'zh-Hans-CN');
    });
  }, [servers]);

  // Filter and sort servers (默认严格按添加顺序排序)
  const { filteredServers, onlineCount, offlineCount, xrayCount } = useMemo(() => {
    let online = 0;
    let offline = 0;
    let xray = 0;

    servers.forEach((s) => {
      const isOnline = isServerOnline(s.server, s.stats);
      if (isOnline) online++;
      else offline++;
      if (s.node) xray++;
    });

    const query = searchQuery.trim().toLowerCase();
    const filtered = servers.filter((s) => {
      const isOnline = isServerOnline(s.server, s.stats);
      if (statusFilter === 'online' && !isOnline) return false;
      if (statusFilter === 'offline' && isOnline) return false;
      if (statusFilter === 'xray' && !s.node) return false;
      if (statusFilter === 'expiring') {
        const renewal = getRenewalInfo(s.server.expires_at);
        if (!renewal.hasExpiry || !renewal.isWarning) return false;
      }

      // 按国家地区筛选
      if (countryFilter !== 'all') {
        const cc = (s.server.country_code || '').trim().toUpperCase();
        if (countryFilter === 'UNKNOWN') {
          if (cc !== '') return false;
        } else {
          if (cc !== countryFilter) return false;
        }
      }

      if (query) {
        const nameMatch = s.server.name.toLowerCase().includes(query);
        const hostMatch = s.server.host.toLowerCase().includes(query);
        const providerMatch = (s.server.provider || '').toLowerCase().includes(query);
        const osMatch = (s.stats?.os || '').toLowerCase().includes(query);
        const nodeDomainMatch = (s.node?.domain || '').toLowerCase().includes(query);
        const countryNameMatch = (s.server.country_name || '').toLowerCase().includes(query);
        const countryCodeMatch = (s.server.country_code || '').toLowerCase().includes(query);
        return nameMatch || hostMatch || providerMatch || osMatch || nodeDomainMatch || countryNameMatch || countryCodeMatch;
      }
      return true;
    });

    // 排序逻辑：默认 'manual'（按自定义排序序数，保持用户拖拽的排布）
    const sorted = [...filtered].sort((a, b) => {
      if (sortBy === 'manual') {
        const ordA = a.server.sort_order ?? 0;
        const ordB = b.server.sort_order ?? 0;
        if (ordA !== ordB) return ordA - ordB;
        const tA = parseTimestamp(a.server.created_at);
        const tB = parseTimestamp(b.server.created_at);
        if (tA !== tB) return tA - tB;
        return a.server.id.localeCompare(b.server.id);
      }
      if (sortBy === 'created_desc') {
        const tA = parseTimestamp(a.server.created_at);
        const tB = parseTimestamp(b.server.created_at);
        if (tB !== tA) return tB - tA;
        return b.server.id.localeCompare(a.server.id);
      }
      if (sortBy === 'name_asc') {
        return a.server.name.localeCompare(b.server.name, 'zh-Hans-CN', { numeric: true });
      }
      if (sortBy === 'latency_asc') {
        const onlineA = isServerOnline(a.server, a.stats);
        const onlineB = isServerOnline(b.server, b.stats);
        if (onlineA !== onlineB) return onlineA ? -1 : 1;
        const latA = a.server.ping_latency_ms > 0 ? a.server.ping_latency_ms : 999999;
        const latB = b.server.ping_latency_ms > 0 ? b.server.ping_latency_ms : 999999;
        return latA - latB;
      }
      if (sortBy === 'traffic_desc') {
        const trafA = (a.stats?.month_total_sent ?? a.stats?.net_total_sent ?? 0) + (a.stats?.month_total_recv ?? a.stats?.net_total_recv ?? 0);
        const trafB = (b.stats?.month_total_sent ?? b.stats?.net_total_sent ?? 0) + (b.stats?.month_total_recv ?? b.stats?.net_total_recv ?? 0);
        return trafB - trafA;
      }
      // 'created_asc' (添加顺序，最早在先)
      const tA = parseTimestamp(a.server.created_at);
      const tB = parseTimestamp(b.server.created_at);
      if (tA !== tB) return tA - tB;
      return a.server.id.localeCompare(b.server.id);
    });

    return {
      filteredServers: sorted,
      onlineCount: online,
      offlineCount: offline,
      xrayCount: xray,
    };
  }, [servers, statusFilter, countryFilter, searchQuery, sortBy]);

  // 判断是否处于非默认筛选/排序状态
  const isFiltered =
    statusFilter !== 'all' ||
    searchQuery.trim() !== '' ||
    countryFilter !== 'all' ||
    sortBy !== 'manual';

  // 一键重置所有搜索、筛选与排序
  const handleResetFilters = () => {
    setStatusFilter('all');
    setSearchQuery('');
    setCountryFilter('all');
    handleSortChange('manual');
  };

  const handleSelectCountry = useCallback((cc: string) => {
    setCountryFilter((prev) => (prev === cc ? 'all' : cc));
  }, []);

  // 即时同步主机编辑后的基础信息至全局状态
  const handleServerUpdated = useCallback((updatedServer: Server) => {
    setServers((prev) =>
      prev.map((item) =>
        item.server.id === updatedServer.id
          ? {
              ...item,
              server: {
                ...item.server,
                ...updatedServer,
              },
            }
          : item
      )
    );
  }, []);

  // 手动拖拽排序状态与逻辑
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverId, setDragOverId] = useState<string | null>(null);

  const handleDragStart = useCallback((id: string, e: React.DragEvent) => {
    e.dataTransfer.setData('text/plain', id);
    e.dataTransfer.effectAllowed = 'move';
    setDraggingId(id);
  }, []);

  const handleDragOver = useCallback((id: string, e: React.DragEvent) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    setDragOverId((prev) => (prev !== id ? id : prev));
  }, []);

  const handleDragLeave = useCallback((id: string) => {
    setDragOverId((prev) => (prev === id ? null : prev));
  }, []);

  const handleDragEnd = useCallback(() => {
    setDraggingId(null);
    setDragOverId(null);
  }, []);

  const handleDrop = useCallback(
    (targetId: string, e: React.DragEvent) => {
      e.preventDefault();
      const sourceId = e.dataTransfer.getData('text/plain') || draggingId;
      setDraggingId(null);
      setDragOverId(null);

      if (!sourceId || !targetId || sourceId === targetId) return;

      setServers((prev) => {
        const sourceIdx = prev.findIndex((item) => item.server.id === sourceId);
        const targetIdx = prev.findIndex((item) => item.server.id === targetId);
        if (sourceIdx === -1 || targetIdx === -1 || sourceIdx === targetIdx) return prev;

        const next = [...prev];
        const [moved] = next.splice(sourceIdx, 1);
        next.splice(targetIdx, 0, moved);

        const reordered = next.map((item, index) => ({
          ...item,
          server: {
            ...item.server,
            sort_order: index + 1,
          },
        }));

        reorderServers(reordered.map((item) => item.server.id)).catch((err) => {
          console.error('保存节点手动排序失败:', err);
        });

        return reordered;
      });

      if (sortBy !== 'manual') {
        handleSortChange('manual');
      }
    },
    [draggingId, sortBy]
  );

  // Host and Service Lifecycle Actions
  const handleDelete = async (item: ServerWithStats) => {
    const hasNode = !!item.node;
    const confirmed = await confirmAction({
      title: '删除主机',
      message:
        `将卸载“${item.server.name}”上的探针${hasNode ? '及代理核心' : ''}，并清除 Cloudflare DNS 与本机记录，删除后无法恢复。`,
      confirmLabel: '删除',
      destructive: true,
    });
    if (!confirmed) return;

    setPurgingId(item.server.id);
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}`, {
        method: 'DELETE',
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) {
        throw new Error(data?.error || '删除主机失败');
      }
      // 分步结果比单一成败更有价值：远端失联时本地仍已清理，需要如实告知。
      modals.setPurgeReport({ name: item.server.name, result: data as PurgeResult });
      fetchAllData();
    } catch (err: any) {
      showToast('删除主机失败: ' + err.message, 'error');
    } finally {
      setPurgingId(null);
    }
  };

  const handleToggleXray = async (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => {
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/xray/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action }),
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '执行操作失败');
      }
      fetchAllData();
    } catch (err: any) {
      showToast(`代理服务操作 (${action}) 失败: ${err.message}`, 'error');
    }
  };

  const handleUninstallXray = async (item: ServerWithStats) => {
    const confirmed = await confirmAction({
      title: '卸载代理',
      message: `将停止“${item.server.name}”上的代理服务并清理对应 DNS 记录。`,
      confirmLabel: '卸载',
      destructive: true,
    });
    if (!confirmed) {
      return;
    }
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/xray`, {
        method: 'DELETE',
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '卸载失败');
      }
      fetchAllData();
    } catch (err: any) {
      showToast(`卸载代理失败: ${err.message}`, 'error');
    }
  };

  const handleUpgradeAgent = async (item: ServerWithStats) => {
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/upgrade-agent`, {
        method: 'POST',
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '发送更新指令失败');
      }
      modals.openUpgradeModal({
        serverName: item.server.name,
        mode: data.mode,
        message: data.message,
        command: data.command,
      });
      // Refresh stats in background
      setTimeout(fetchAllData, 3000);
    } catch (err: any) {
      showToast(`发送更新指令失败: ${err.message}`, 'error');
    }
  };

  const handleManualRefresh = useCallback(async () => {
    setIsRefreshing(true);
    try {
      wsReconnectRef.current?.();
      await fetchAllData();
    } finally {
      setIsRefreshing(false);
    }
  }, [fetchAllData]);

  const handleLogout = async () => {
    await logout();
    setIsAuthenticated(false);
    setServers([]);
    setOverview(null);
  };

  if (isAuthenticated === null) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-white/50 dark:bg-white/[0.05] text-slate-500 dark:text-slate-400 text-xs">
        <div className="flex items-center space-x-2">
          <RotateCw size={15} className="animate-spin text-accent" />
          <span>正在验证登录状态...</span>
        </div>
      </div>
    );
  }

  // Public Read-Only Status Page mode (when explicitly at #/status OR unauthenticated & public status enabled)
  if (isPublicHash || (isAuthenticated === false && publicEnabled)) {
    return (
      <>
        <React.Suspense fallback={null}>
          <PublicStatusPage
            theme={theme}
            onToggleTheme={handleToggleTheme}
            onRequestLogin={() => setShowVisitorLogin(true)}
          />
        </React.Suspense>
        <LoginModal
          isOpen={showVisitorLogin}
          onLoginSuccess={(user) => {
            setUsername(user);
            setIsAuthenticated(true);
            setShowVisitorLogin(false);
            if (isPublicHash) {
              window.location.hash = '#/servers';
              setIsPublicHash(false);
            }
          }}
          onCancel={() => setShowVisitorLogin(false)}
          initialError={oidcError}
        />
      </>
    );
  }

  return (
    <div className="min-h-screen flex flex-col bg-transparent text-slate-900 dark:text-slate-100 transition-colors duration-150 selection:bg-accent/20 selection:text-accent dark:selection:text-accent">
      <Header
        currentPage={currentPage}
        onNavigatePage={handleNavigatePage}
        onAddServer={() => modals.openServerModal(null)}
        onOpenPortCheck={() => modals.openPortCheckModal(null)}
        onOpenSystemSettings={() => modals.openSystemSettingsModal()}
        viewMode={viewMode}
        onToggleViewMode={setViewMode}
        wsConnected={wsConnected}
        username={username}
        onLogout={handleLogout}
        theme={theme}
        onToggleTheme={handleToggleTheme}
        privacyMode={privacyMode}
        onTogglePrivacy={handleTogglePrivacy}
        pendingHealCount={pendingHealCount}
        onRefresh={handleManualRefresh}
        isRefreshing={isRefreshing}
      />

      <main className="max-w-[1600px] 2xl:max-w-[1840px] 4xl:max-w-[2200px] 5xl:max-w-[2560px] 6xl:max-w-[2880px] 7xl:max-w-[3360px] mx-auto px-4 sm:px-6 lg:px-8 4xl:px-10 py-5 w-full flex-1">
        {(() => {
          if (currentPage === 'subscriptions') {
            return (
              <React.Suspense fallback={null}>
                <SubscriptionPage
                  servers={servers}
                  initialTab={initialSubTab}
                  onTabChange={(tab) => {
                    setInitialSubTab(tab);
                    window.location.hash = `#/subscriptions/${tab}`;
                  }}
                />
              </React.Suspense>
            );
          }

          if (currentPage === 'scripts') {
            return (
              <React.Suspense fallback={null}>
                <ScriptLibraryPage servers={servers} />
              </React.Suspense>
            );
          }

          if (currentPage === 'automation') {
            return (
              <React.Suspense fallback={null}>
                <AutomationPage servers={servers} onPendingCountChange={setPendingHealCount} />
              </React.Suspense>
            );
          }

          return (
            <>
              {/* Top High-Density Overview Bar */}
              <OverviewStats overview={overview} servers={servers} />

        {/* VPS 续费到期预警横幅（紧凑型） */}
        {expiringServers.length > 0 && statusFilter !== 'expiring' && (
          <div className="mb-2.5 px-3 py-1.5 bg-warn/10 border border-warn/25 rounded-md flex items-center justify-between gap-2 text-2xs text-warn">
            <div className="flex items-center space-x-2">
              <AlertTriangle size={13} className="text-warn shrink-0" />
              <span>
                <span className="font-semibold">续费预警：</span>
                共 <strong className="font-bold underline">{expiringServers.length}</strong> 台 VPS 即将在 7 天内到期或已过期。
              </span>
            </div>
            <button
              onClick={() => setStatusFilter('expiring')}
              className="text-warn hover:underline font-medium shrink-0 cursor-pointer"
            >
              查看待续费 →
            </button>
          </div>
        )}

        {/* Section Header & Interactive Filter Bar */}
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-2.5 mb-3">
          {/* Status Filter Tabs */}
          <div className="flex items-center space-x-1 overflow-x-auto pb-1 lg:pb-0 scrollbar-none bg-white/55 dark:bg-white/[0.06] p-0.5 rounded-lg border border-slate-200 dark:border-slate-800">
            <button
              onClick={() => setStatusFilter('all')}
              className={`px-3 py-1.5 rounded-md text-xs transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                statusFilter === 'all'
                  ? 'bg-white/70 dark:bg-white/10 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
              }`}
            >
              <span>全部主机</span>
              <span className="text-xs font-medium tabular-nums text-slate-400 dark:text-slate-500">{servers.length}</span>
            </button>

            <button
              onClick={() => setStatusFilter('online')}
              className={`px-3 py-1.5 rounded-md text-xs transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                statusFilter === 'online'
                  ? 'bg-white/70 dark:bg-white/10 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
              }`}
            >
              <span className="w-1.5 h-1.5 rounded-full bg-ok" />
              <span>在线</span>
              <span className="text-xs font-medium tabular-nums text-slate-400 dark:text-slate-500">{onlineCount}</span>
            </button>

            {offlineCount > 0 && (
              <button
                onClick={() => setStatusFilter('offline')}
                className={`px-3 py-1.5 rounded-md text-xs transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                  statusFilter === 'offline'
                    ? 'bg-white/70 dark:bg-white/10 text-bad shadow-xs font-semibold border border-slate-200/60 dark:border-bad/10'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                }`}
              >
                <span className="w-1.5 h-1.5 rounded-full bg-bad" />
                <span>离线</span>
                <span className="text-xs font-medium tabular-nums text-slate-400 dark:text-slate-500">{offlineCount}</span>
              </button>
            )}

            <button
              onClick={() => setStatusFilter('xray')}
              className={`px-3 py-1.5 rounded-md text-xs transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                statusFilter === 'xray'
                  ? 'bg-white/70 dark:bg-white/10 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
              }`}
            >
              <ShieldCheck size={12} className="text-accent" />
              <span>代理节点</span>
              <span className="text-xs font-medium tabular-nums text-slate-400 dark:text-slate-500">{xrayCount}</span>
            </button>

            {expiringServers.length > 0 && (
              <button
                onClick={() => setStatusFilter('expiring')}
                className={`px-3 py-1.5 rounded-md text-xs transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                  statusFilter === 'expiring'
                    ? 'bg-white/70 dark:bg-white/10 text-warn shadow-xs font-semibold border border-slate-200/60 dark:border-warn/10'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                }`}
              >
                <AlertTriangle size={12} className="text-warn" />
                <span>待续费</span>
                <span className="text-xs font-medium tabular-nums text-slate-400 dark:text-slate-500">{expiringServers.length}</span>
              </button>
            )}
          </div>

          {/* Right Controls: Country Filter + Sort Selector + Search Box + Reset */}
          <div className="flex flex-wrap sm:flex-nowrap items-center gap-2">
            {/* Country Filter */}
            {availableCountries.length > 0 && (
              <div className="relative flex-1 sm:flex-initial">
                <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-400 dark:text-slate-500">
                  <Globe size={13} />
                </div>
                <select
                  aria-label="按国家或地区筛选"
                  value={countryFilter}
                  onChange={(e) => setCountryFilter(e.target.value)}
                  className={`w-full sm:w-auto pl-8 pr-7 py-1.5 bg-white/70 dark:bg-white/10 border rounded-md text-xs transition cursor-pointer focus:outline-none focus:border-accent dark:focus:border-accent/25 ${
                    countryFilter !== 'all'
                      ? 'border-accent/25 text-slate-900 dark:text-white font-medium'
                      : 'border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300'
                  }`}
                >
                  <option value="all">全部地区 ({servers.length})</option>
                  {availableCountries.map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.flag ? `${c.flag} ` : ''}{c.name} ({c.count})
                    </option>
                  ))}
                </select>
              </div>
            )}

            {/* Sort Selector */}
            <div className="relative flex-1 sm:flex-initial">
              <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-400 dark:text-slate-500">
                <ArrowUpDown size={13} />
              </div>
              <select
                aria-label="主机排序规则"
                value={sortBy}
                onChange={(e) => handleSortChange(e.target.value as ServerSortOption)}
                className={`w-full sm:w-auto pl-8 pr-7 py-1.5 bg-white/70 dark:bg-white/10 border rounded-md text-xs transition cursor-pointer focus:outline-none focus:border-accent dark:focus:border-accent/25 ${
                  sortBy !== 'manual' && sortBy !== 'created_asc'
                    ? 'border-accent/25 text-slate-900 dark:text-white font-medium'
                    : 'border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300'
                }`}
              >
                <option value="manual">自定义排序 (手动拖拽)</option>
                <option value="created_asc">最早添加优先</option>
                <option value="created_desc">最新添加优先</option>
                <option value="name_asc">按名称 (A-Z)</option>
                <option value="latency_asc">按检测延迟 (低到高)</option>
                <option value="traffic_desc">按月流量 (高到低)</option>
              </select>
            </div>

            {/* Search Box */}
            <div className="relative w-full sm:w-56 2xl:w-64 4xl:w-72">
              <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-500 dark:text-slate-400">
                <Search size={13} />
              </div>
              <input
                type="text"
                aria-label="搜索主机"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索别名、IP 或地区..."
                className="w-full pl-8 pr-7 py-1.5 glass-input rounded-md text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent dark:focus:border-accent/40 focus:ring-1 focus:ring-accent/20 transition"
              />
              {searchQuery && (
                <button
                  type="button"
                  aria-label="清空主机搜索"
                  onClick={() => setSearchQuery('')}
                  className="absolute inset-y-0 right-0 pr-2.5 flex items-center text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300"
                >
                  <X size={12} />
                </button>
              )}
            </div>

            <button
              type="button"
              onClick={() => handleNavigatePage('automation')}
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs text-slate-700 dark:text-slate-200 hover:text-accent flex items-center space-x-1 cursor-pointer whitespace-nowrap"
              title="前往运维自动化批量编排多台主机"
            >
              <Zap size={12} className="text-accent" />
              <span>批量运维</span>
            </button>

            {/* Clear Filters Button */}
            {isFiltered && (
              <button
                type="button"
                onClick={handleResetFilters}
                className="px-2.5 py-1.5 text-xs rounded-lg bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700 transition cursor-pointer flex items-center gap-1 shrink-0"
                title="重置所有筛选与排序"
              >
                <X size={12} />
                <span>重置</span>
              </button>
            )}
          </div>
        </div>

        {/* Loading / Empty States */}
        {loading && servers.length === 0 ? (
          <div className="py-24 text-center text-slate-500 text-xs flex flex-col items-center justify-center space-y-2">
            <RotateCw size={18} className="animate-spin text-accent" />
            <span>正在连接并加载主机数据...</span>
          </div>
        ) : servers.length === 0 ? (
          /* Empty State: No servers registered yet */
          <div className="glass-modal rounded-lg p-8 sm:p-10 text-center max-w-xl mx-auto my-8 shadow-xs dark:shadow-none">
            <ServerIcon size={32} className="text-slate-400 mx-auto mb-4" />
            <h3 className="text-base font-bold text-slate-900 dark:text-white mb-2">暂无已接入的主机节点</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 max-w-md mx-auto mb-6 leading-relaxed">
              在目标 VPS 执行安装命令即可接入。
            </p>
            <div className="flex items-center justify-center">
              <button
                onClick={() => modals.openServerModal(null)}
                className="px-4 py-2 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold transition inline-flex items-center space-x-2 shadow-xs cursor-pointer"
              >
                <Plus size={14} />
                <span>添加主机</span>
              </button>
            </div>
          </div>
        ) : filteredServers.length === 0 ? (
          /* Empty State: Search or filter has no results */
          <div className="bg-white/70 dark:bg-white/[0.06] border border-slate-200 dark:border-slate-800/70 rounded-lg p-10 text-center my-6 shadow-xs dark:shadow-none">
            <div className="text-sm font-semibold text-slate-800 dark:text-slate-300 mb-3">未找到匹配的主机节点</div>
            <button
              onClick={handleResetFilters}
              className="px-3 py-1.5 rounded-lg bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 transition cursor-pointer"
            >
              清空搜索与筛选
            </button>
          </div>
        ) : viewMode === 'grid' ? (
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 3xl:grid-cols-5 5xl:grid-cols-6 7xl:grid-cols-[repeat(7,minmax(0,1fr))] gap-3">
            {filteredServers.map((item) => (
              <ServerCard
                key={item.server.id}
                item={item}
                isDragging={draggingId === item.server.id}
                isDragOver={dragOverId === item.server.id && draggingId !== item.server.id}
                onDragStart={handleDragStart}
                onDragOver={handleDragOver}
                onDragLeave={handleDragLeave}
                onDrop={handleDrop}
                onDragEnd={handleDragEnd}
                onOpenTTY={modals.openTerminalModal}
                onOpenScriptRun={modals.openScriptRunModal}
                onOpenTerminalShare={modals.openTerminalShareModal}
                onOpenDrawer={modals.openDrawer}
                onEdit={modals.openServerModal}
                onSelectCountry={handleSelectCountry}
                privacyMode={privacyMode}
              />
            ))}
          </div>
        ) : (
          <ServerTable
            items={filteredServers}
            draggingId={draggingId}
            dragOverId={dragOverId}
            onDragStart={handleDragStart}
            onDragOver={handleDragOver}
            onDragLeave={handleDragLeave}
            onDrop={handleDrop}
            onDragEnd={handleDragEnd}
            onOpenTTY={modals.openTerminalModal}
            onOpenScriptRun={modals.openScriptRunModal}
            onOpenTerminalShare={modals.openTerminalShareModal}
            onOpenDrawer={modals.openDrawer}
            onEdit={modals.openServerModal}
            onSelectCountry={handleSelectCountry}
            privacyMode={privacyMode}
          />
        )}
            </>
          );
        })()}
      </main>

      {/* Unified Dashboard Modals, Dialogs & Drawers */}
      <DashboardModals
        modals={modals}
        servers={servers}
        cfConfig={cfConfig}
        setCfConfig={setCfConfig}
        fetchAllData={fetchAllData}
        onServerUpdated={handleServerUpdated}
        isAuthenticated={isAuthenticated}
        onLoginSuccess={(user) => {
          setUsername(user);
          setIsAuthenticated(true);
        }}
        onToggleXray={handleToggleXray}
        onUninstallXray={handleUninstallXray}
        onUpgradeAgent={handleUpgradeAgent}
        onDeleteServer={handleDelete}
        purgingId={purgingId}
        privacyMode={privacyMode}
        theme={theme}
        onThemeChange={(t) => {
          setTheme(t);
          applyThemeToDocument(t, activeThemePack);
        }}
        onThemePackApplied={(p) => setActiveThemePack(p)}
        loginError={oidcError}
      />
    </div>
  );
};

export const App: React.FC = () => {
  const pathname = window.location.pathname;
  if (pathname.startsWith('/terminal/share/')) {
    const match = pathname.match(/^\/terminal\/share\/([^/?#]+)/);
    const token = match ? match[1] : '';
    return (
      <React.Suspense fallback={null}>
        <SharedTerminalPage token={token} />
      </React.Suspense>
    );
  }

  return <DashboardMain />;
};

