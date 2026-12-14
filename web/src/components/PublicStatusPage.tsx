import React, { useState, useEffect, useMemo, useRef, useCallback } from 'react';
import { ServerWithStats, GlobalOverview } from '../types';
import { getPublicStatus, PublicStatusResponse } from '../utils/api';
import { formatBytes, formatSpeed, formatUptime, formatOS, formatArch, isServerOnline, getLatencyBadge } from '../utils/format';
import { flagWithFallback } from '../utils/geo';
import { ServerChartsSection } from './MetricsChart';
import { useI18n } from '../i18n';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { Theme, applyThemeToDocument, BUILTIN_THEME_PACKS } from '../utils/theme';
import {
  Activity,
  ArrowUp,
  ArrowDown,
  Search,
  Sun,
  Moon,
  LogIn,
  Cpu,
  HardDrive,
  Layers,
  X,
  Thermometer,
  LayoutGrid,
  List,
  Lock,
  RotateCw,
} from 'lucide-react';

interface PublicStatusPageProps {
  theme: Theme;
  onToggleTheme: () => void;
  onRequestLogin: () => void;
}

export const PublicStatusPage: React.FC<PublicStatusPageProps> = ({
  theme,
  onToggleTheme,
  onRequestLogin,
}) => {
  const { t } = useI18n();
  const [statusData, setStatusData] = useState<PublicStatusResponse | null>(null);
  const [servers, setServers] = useState<ServerWithStats[]>([]);
  const [overview, setOverview] = useState<GlobalOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [wsConnected, setWsConnected] = useState(false);
  const wsReconnectRef = useRef<(() => void) | null>(null);
  const [search, setSearch] = useState('');
  const [viewMode, setViewMode] = useState<'grid' | 'table'>('grid');
  const [selectedServer, setSelectedServer] = useState<ServerWithStats | null>(null);
  const themeRef = useRef(theme);
  themeRef.current = theme;

  const fetchStatus = useCallback(async () => {
    try {
      const data = await getPublicStatus();
      setStatusData(data);
      if (data.enabled) {
        setServers(data.servers || []);
        setOverview(data.overview || null);
      }
      if (data.theme) {
        const allPacks = [...BUILTIN_THEME_PACKS, ...(data.theme.custom_packs || [])];
        const pack = allPacks.find((p) => p.id === data.theme?.active_theme_id);
        if (pack) {
          applyThemeToDocument(themeRef.current, pack);
        }
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void fetchStatus();
  }, [fetchStatus]);

  useEffect(() => {
    if (!statusData?.enabled) return;
    let disposed = false;
    let ws: WebSocket | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let livenessCheckTimer: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;
    let hasOpenedOnce = false;
    let lastActivityAt = Date.now();
    let lastResumeAt = 0;

    const connectWS = () => {
      if (disposed) return;
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      const socket = new WebSocket(`${protocol}//${window.location.host}/ws/public/metrics`);
      ws = socket;
      socket.onopen = () => {
        if (disposed || socket !== ws) {
          socket.close();
          return;
        }
        attempt = 0;
        lastActivityAt = Date.now();
        setWsConnected(true);
        if (hasOpenedOnce) {
          void fetchStatus();
        }
        hasOpenedOnce = true;
      };
      socket.onclose = () => {
        if (disposed || socket !== ws) return;
        ws = null;
        setWsConnected(false);
        void fetchStatus();
        const delay = Math.min(30000, 1500 * Math.pow(2, attempt));
        attempt += 1;
        reconnectTimer = setTimeout(connectWS, delay);
      };
      socket.onerror = () => {
        if (disposed || socket !== ws) return;
        socket.close();
      };
      socket.onmessage = (ev) => {
        if (disposed || socket !== ws) return;
        lastActivityAt = Date.now();
        try {
          const data: (ServerWithStats & { type?: string }) | null = JSON.parse(ev.data);
          if (!data || data.type === 'pong' || !data.server?.id) return;
          setServers((prev) => {
            const idx = prev.findIndex((x) => x.server.id === data.server.id);
            if (idx >= 0) {
              const next = [...prev];
              next[idx] = data;
              return next;
            }
            return [...prev, data];
          });
        } catch {}
      };
    };

    const forceReconnect = (withFetch = true) => {
      if (disposed) return;
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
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
      attempt = 0;
      if (withFetch) {
        void fetchStatus();
      }
      connectWS();
    };

    wsReconnectRef.current = () => forceReconnect(false);
    connectWS();
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') {
        void fetchStatus();
      }
    }, 15000);

    const heartbeatInterval = setInterval(() => {
      if (disposed || document.visibilityState !== 'visible') return;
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
        if (!reconnectTimer) {
          connectWS();
        }
      }
    }, 15000);

    const triggerResumeSync = (forceImmediate = false) => {
      if (disposed || document.visibilityState !== 'visible') return;
      const now = Date.now();
      if (!forceImmediate && now - lastResumeAt < 1500) return;
      lastResumeAt = now;

      void fetchStatus();
      if (!ws || ws.readyState === WebSocket.CLOSED || ws.readyState === WebSocket.CLOSING) {
        attempt = 0;
        connectWS();
      } else if (ws.readyState === WebSocket.OPEN && now - lastActivityAt > 20000) {
        const socket = ws;
        const probeBaseline = lastActivityAt;
        try {
          socket.send('ping');
          if (livenessCheckTimer) clearTimeout(livenessCheckTimer);
          livenessCheckTimer = setTimeout(() => {
            livenessCheckTimer = null;
            if (!disposed && ws === socket && lastActivityAt === probeBaseline) {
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
      disposed = true;
      wsReconnectRef.current = null;
      clearInterval(timer);
      clearInterval(heartbeatInterval);
      if (reconnectTimer) clearTimeout(reconnectTimer);
      if (livenessCheckTimer) clearTimeout(livenessCheckTimer);
      document.removeEventListener('visibilitychange', onVisibleResume);
      window.removeEventListener('focus', onWindowResume);
      window.removeEventListener('pageshow', onWindowResume);
      window.removeEventListener('online', onOnlineResume);
      const activeWs = ws;
      ws = null;
      activeWs?.close();
    };
  }, [statusData?.enabled, fetchStatus]);

  const handleManualRefresh = useCallback(async () => {
    setIsRefreshing(true);
    try {
      wsReconnectRef.current?.();
      await fetchStatus();
    } finally {
      setIsRefreshing(false);
    }
  }, [fetchStatus]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return servers;
    return servers.filter(
      (x) =>
        x.server.name.toLowerCase().includes(q) ||
        (x.server.country_name || '').toLowerCase().includes(q) ||
        (x.server.country_code || '').toLowerCase().includes(q)
    );
  }, [servers, search]);

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <div className="glass-panel px-6 py-4 text-xs text-slate-500">Loading status...</div>
      </div>
    );
  }

  if (!statusData?.enabled) {
    return (
      <div className="min-h-screen flex items-center justify-center p-4">
        <div className="glass-modal rounded-xl p-8 max-w-md w-full text-center space-y-4">
          <Lock size={32} className="mx-auto text-accent" />
          <h2 className="text-xl font-semibold text-slate-900 dark:text-white tracking-tight">
            QY-DASH
          </h2>
          <p className="text-xs text-slate-500 dark:text-slate-400">{t('status.publicDisabled')}</p>
          <button
            type="button"
            onClick={onRequestLogin}
            className="w-full py-2.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center justify-center gap-1.5 cursor-pointer"
          >
            <LogIn size={14} />
            <span>{t('header.login')}</span>
          </button>
        </div>
      </div>
    );
  }

  const onlineCount = servers.filter((x) => isServerOnline(x.server, x.stats)).length;
  const totalCount = servers.length || (overview?.total_servers ?? 0);
  const onlineRate = totalCount > 0 ? Math.round((onlineCount / totalCount) * 100) : 0;
  const liveUploadSpeed = servers.reduce((acc, x) => acc + (isServerOnline(x.server, x.stats) ? (x.stats?.net_upload_speed ?? 0) : 0), 0);
  const liveDownloadSpeed = servers.reduce((acc, x) => acc + (isServerOnline(x.server, x.stats) ? (x.stats?.net_download_speed ?? 0) : 0), 0);
  const liveTotalSent = servers.reduce((acc, x) => acc + (x.stats?.month_total_sent ?? 0), 0) || (overview?.total_sent ?? 0);
  const liveTotalRecv = servers.reduce((acc, x) => acc + (x.stats?.month_total_recv ?? 0), 0) || (overview?.total_recv ?? 0);
  const freshSelected = selectedServer
    ? servers.find((x) => x.server.id === selectedServer.server.id) || selectedServer
    : null;

  return (
    <div className="min-h-screen flex flex-col">
      <header className="sticky top-3 z-40 px-3 sm:px-4">
        <div className="max-w-[1600px] mx-auto glass-navbar px-4 sm:px-5 py-2.5 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <Activity size={20} className="text-accent shrink-0" />
            <div>
              <h1 className="text-lg font-semibold text-slate-900 dark:text-white tracking-tight">
                {statusData.site_title || 'QY-DASH Status'}
              </h1>
              <div className="text-2xs text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
                <span className={`w-1.5 h-1.5 rounded-full ${wsConnected ? 'bg-ok' : 'bg-warn'}`} />
                <span>{statusData.site_subtitle || t('status.visitorBanner')}</span>
              </div>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={handleManualRefresh}
              disabled={isRefreshing}
              aria-label="刷新状态"
              title="刷新状态"
              className="glass-btn p-1.5 rounded-md text-slate-600 dark:text-slate-300 cursor-pointer disabled:opacity-60"
            >
              <RotateCw size={14} className={isRefreshing ? 'motion-safe:animate-spin text-accent' : ''} />
            </button>

            <button
              type="button"
              onClick={onToggleTheme}
              aria-label="Toggle theme"
              title="Toggle theme"
              className="glass-btn p-1.5 rounded-md text-slate-600 dark:text-slate-300 cursor-pointer"
            >
              {theme === 'light' ? <Moon size={14} /> : <Sun size={14} />}
            </button>

            <div className="flex items-center glass-chip p-0.5">
              <button
                type="button"
                onClick={() => setViewMode('grid')}
                aria-label="Grid view"
                title="Grid view"
                className={`p-1 rounded cursor-pointer ${viewMode === 'grid' ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white' : 'text-slate-400'}`}
              >
                <LayoutGrid size={14} />
              </button>
              <button
                type="button"
                onClick={() => setViewMode('table')}
                aria-label="Table view"
                title="Table view"
                className={`p-1 rounded cursor-pointer ${viewMode === 'table' ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white' : 'text-slate-400'}`}
              >
                <List size={14} />
              </button>
            </div>

            <button
              type="button"
              onClick={onRequestLogin}
              className="px-3 py-1.5 rounded-md bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer"
            >
              <LogIn size={13} />
              <span>{t('header.login')}</span>
            </button>
          </div>
        </div>
      </header>

      <main className="flex-1 w-full max-w-[1600px] mx-auto px-4 pt-6 pb-8 space-y-4">
        {/* Overview */}
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <div className="glass-card px-4 py-3 flex items-center justify-between">
            <div>
              <div className="text-2xs text-slate-500">{t('overview.cluster')}</div>
              <div className="text-lg font-bold text-slate-900 dark:text-white tabular-nums">
                {onlineCount} / {totalCount}
              </div>
            </div>
            <span className="text-xs font-semibold tabular-nums text-ok">{t('overview.onlineRate', { rate: onlineRate })}</span>
          </div>
          <div className="glass-card px-4 py-3 flex items-center justify-between">
            <div>
              <div className="text-2xs text-slate-500">{t('overview.bandwidth')}</div>
              <div className="mt-0.5 flex items-center gap-3 text-xs tabular-nums">
                <span className="text-accent font-semibold inline-flex items-center gap-0.5">
                  <ArrowUp size={12} /> {formatSpeed(liveUploadSpeed)}
                </span>
                <span className="text-ok font-semibold inline-flex items-center gap-0.5">
                  <ArrowDown size={12} /> {formatSpeed(liveDownloadSpeed)}
                </span>
              </div>
            </div>
          </div>
          <div className="glass-card px-4 py-3 flex items-center justify-between">
            <div>
              <div className="text-2xs text-slate-500">{t('overview.traffic')}</div>
              <div className="mt-0.5 flex items-center gap-3 text-xs tabular-nums">
                <span>↑ {formatBytes(liveTotalSent)}</span>
                <span>↓ {formatBytes(liveTotalRecv)}</span>
              </div>
            </div>
          </div>
        </div>

        {/* Search */}
        <div className="relative max-w-xs">
          <Search size={14} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search nodes..."
            className="w-full glass-input rounded-lg pl-8 pr-3 py-1.5 text-xs"
          />
        </div>

        {/* Grid / Table */}
        {viewMode === 'grid' ? (
          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4 gap-3.5">
            {filtered.map((item) => {
              const { server: s, stats } = item;
              const online = isServerOnline(s, stats);
              const badge = getLatencyBadge(stats?.ping_latency_ms ?? -1, online);
              const limit = s.traffic_limit_bytes || 0;
              const used = stats?.traffic_used_bytes || ((stats?.month_total_sent || 0) + (stats?.month_total_recv || 0));
              const quotaPct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;

              return (
                <div
                  key={s.id}
                  onClick={() => setSelectedServer(item)}
                  className="glass-card p-4 space-y-2.5 cursor-pointer hover:border-accent/40 transition"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span className={`w-2 h-2 rounded-full shrink-0 ${online ? 'bg-ok' : 'bg-bad'}`} />
                      <span className="font-semibold text-sm text-slate-900 dark:text-white truncate">{s.name}</span>
                      <span className="text-xs shrink-0">{flagWithFallback(s.country_code)}</span>
                    </div>
                    <span className={`text-2xs font-medium tabular-nums px-1.5 py-0.5 rounded border ${badge.className}`}>
                      {online ? badge.text : t('status.offline')}
                    </span>
                  </div>

                  <div className="text-2xs text-slate-500 flex items-center justify-between">
                    <span>{formatOS(stats?.os)} {stats?.arch ? `(${formatArch(stats.arch)})` : ''}</span>
                    <span>{online ? formatUptime(stats?.uptime_seconds ?? 0) : '--'}</span>
                  </div>

                  <div className="grid grid-cols-3 gap-2 text-2xs">
                    <div>
                      <div className="flex justify-between mb-0.5">
                        <span className="inline-flex items-center gap-0.5"><Cpu size={10} /> CPU</span>
                        <span className="font-semibold tabular-nums">{(stats?.cpu_percent ?? 0).toFixed(0)}%</span>
                      </div>
                      <div className="h-1 rounded-full bg-white/55 dark:bg-white/[0.08] overflow-hidden">
                        <div className="h-1 bg-accent rounded-full" style={{ width: `${Math.min(100, stats?.cpu_percent ?? 0)}%` }} />
                      </div>
                    </div>
                    <div>
                      <div className="flex justify-between mb-0.5">
                        <span className="inline-flex items-center gap-0.5"><Layers size={10} /> RAM</span>
                        <span className="font-semibold tabular-nums">{(stats?.mem_percent ?? 0).toFixed(0)}%</span>
                      </div>
                      <div className="h-1 rounded-full bg-white/55 dark:bg-white/[0.08] overflow-hidden">
                        <div className="h-1 bg-accent rounded-full" style={{ width: `${Math.min(100, stats?.mem_percent ?? 0)}%` }} />
                      </div>
                    </div>
                    <div>
                      <div className="flex justify-between mb-0.5">
                        <span className="inline-flex items-center gap-0.5"><HardDrive size={10} /> Disk</span>
                        <span className="font-semibold tabular-nums">{(stats?.disk_percent ?? 0).toFixed(0)}%</span>
                      </div>
                      <div className="h-1 rounded-full bg-white/55 dark:bg-white/[0.08] overflow-hidden">
                        <div className="h-1 bg-accent rounded-full" style={{ width: `${Math.min(100, stats?.disk_percent ?? 0)}%` }} />
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center justify-between text-xs tabular-nums font-medium pt-1 border-t border-slate-200/60 dark:border-slate-800">
                    <span className="text-accent">↑ {formatSpeed(online ? (stats?.net_upload_speed ?? 0) : 0)}</span>
                    <span className="text-ok">↓ {formatSpeed(online ? (stats?.net_download_speed ?? 0) : 0)}</span>
                  </div>

                  {limit > 0 && (
                    <div className="text-2xs space-y-0.5">
                      <div className="flex justify-between text-slate-500 font-mono">
                        <span>{t('quota.monthlyTraffic')}</span>
                        <span>{formatBytes(used)} / {formatBytes(limit)} ({quotaPct.toFixed(0)}%)</span>
                      </div>
                      <div className="h-1 rounded-full bg-white/55 dark:bg-white/[0.08] overflow-hidden">
                        <div
                          className={`h-1 rounded-full ${quotaPct >= 100 ? 'bg-bad' : quotaPct >= 80 ? 'bg-warn' : 'bg-ok'}`}
                          style={{ width: `${quotaPct}%` }}
                        />
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        ) : (
          <div className="glass-panel overflow-x-auto">
            <table className="w-full text-xs text-left">
              <thead className="border-b border-slate-200 dark:border-slate-800 text-slate-500">
                <tr>
                  <th className="py-2.5 px-3">Node</th>
                  <th className="py-2.5 px-3">OS</th>
                  <th className="py-2.5 px-3">CPU</th>
                  <th className="py-2.5 px-3">RAM</th>
                  <th className="py-2.5 px-3">Disk</th>
                  <th className="py-2.5 px-3">Speed</th>
                  <th className="py-2.5 px-3">Traffic</th>
                  <th className="py-2.5 px-3">Uptime</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200/60 dark:divide-slate-800">
                {filtered.map((item) => {
                  const { server: s, stats } = item;
                  const online = isServerOnline(s, stats);
                  return (
                    <tr key={s.id} onClick={() => setSelectedServer(item)} className="hover:bg-white/40 dark:hover:bg-white/5 cursor-pointer">
                      <td className="py-2.5 px-3 font-medium flex items-center gap-1.5">
                        <span className={`w-1.5 h-1.5 rounded-full ${online ? 'bg-ok' : 'bg-bad'}`} />
                        <span>{flagWithFallback(s.country_code)}</span>
                        <span>{s.name}</span>
                      </td>
                      <td className="py-2.5 px-3 text-slate-500">{formatOS(stats?.os)}</td>
                      <td className="py-2.5 px-3 font-mono">{(stats?.cpu_percent ?? 0).toFixed(1)}%</td>
                      <td className="py-2.5 px-3 font-mono">{(stats?.mem_percent ?? 0).toFixed(1)}%</td>
                      <td className="py-2.5 px-3 font-mono">{(stats?.disk_percent ?? 0).toFixed(1)}%</td>
                      <td className="py-2.5 px-3 font-mono">
                        ↑{formatSpeed(online ? stats?.net_upload_speed ?? 0 : 0)} ↓{formatSpeed(online ? stats?.net_download_speed ?? 0 : 0)}
                      </td>
                      <td className="py-2.5 px-3 font-mono">
                        {formatBytes(stats?.month_total_sent ?? 0)} / {formatBytes(stats?.month_total_recv ?? 0)}
                      </td>
                      <td className="py-2.5 px-3 text-slate-500">{online ? formatUptime(stats?.uptime_seconds ?? 0) : '--'}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </main>

      {/* Read-only Detail Drawer */}
      <PublicServerDrawer
        server={freshSelected}
        showPingCharts={statusData.show_ping_charts !== false}
        onClose={() => setSelectedServer(null)}
      />
    </div>
  );
};

interface PublicServerDrawerProps {
  server: ServerWithStats | null;
  showPingCharts: boolean;
  onClose: () => void;
}

const PublicServerDrawer: React.FC<PublicServerDrawerProps> = ({ server, showPingCharts, onClose }) => {
  const backdropProps = useModalBackdrop(onClose, Boolean(server));
  if (!server) return null;
  return (
    <div className="fixed inset-0 z-50 overflow-hidden">
      <div className="fixed inset-0 glass-backdrop" {...backdropProps} />
      <div
        className="fixed inset-y-0 right-0 w-full max-w-lg glass-modal border-l border-slate-200/70 dark:border-white/10 flex flex-col"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
      >
        <div className="p-5 border-b glass-chrome flex items-center justify-between">
          <div className="flex items-center gap-2 min-w-0">
            <span className="text-base">{flagWithFallback(server.server.country_code)}</span>
            <h2 className="text-base font-semibold text-slate-900 dark:text-white truncate">{server.server.name}</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close details"
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>
        <div className="flex-1 overflow-y-auto p-5 space-y-5 text-xs">
          <div className="grid grid-cols-2 gap-2.5 p-3 rounded-lg glass-section">
            <div><span className="text-slate-400">OS:</span> {formatOS(server.stats?.os)}</div>
            <div><span className="text-slate-400">Arch:</span> {formatArch(server.stats?.arch)}</div>
            <div className="col-span-2 truncate"><span className="text-slate-400">CPU:</span> {server.stats?.cpu_model || '--'} ({server.stats?.cpu_cores || 0} Cores)</div>
            <div><span className="text-slate-400">Load:</span> {server.stats?.load_1?.toFixed(2) ?? '--'} / {server.stats?.load_5?.toFixed(2) ?? '--'}</div>
            <div><span className="text-slate-400">Processes:</span> {server.stats?.process_count ?? '--'}</div>
          </div>

          {server.stats?.temperatures && server.stats.temperatures.length > 0 && (
            <div className="p-3 rounded-lg glass-section space-y-1.5">
              <div className="font-semibold flex items-center gap-1.5"><Thermometer size={13} className="text-warn" /> Temperatures</div>
              <div className="flex flex-wrap gap-2">
                {server.stats.temperatures.map((temp) => (
                  <span key={temp.name} className="px-2 py-0.5 rounded glass-chip font-mono text-2xs">
                    {temp.name}: {temp.temperature.toFixed(1)}°C
                  </span>
                ))}
              </div>
            </div>
          )}

          <ServerChartsSection
            serverId={server.server.id}
            isPublic={true}
            showPingCharts={showPingCharts}
          />
        </div>
      </div>
    </div>
  );
};
