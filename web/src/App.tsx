import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { ServerWithStats, GlobalOverview, CloudflareConfig, PurgeResult } from './types';
import { Header } from './components/Header';
import { OverviewStats } from './components/OverviewStats';
import { ServerCard } from './components/ServerCard';
import { ServerTable } from './components/ServerTable';
import { DashboardModals } from './components/DashboardModals';
import { useDashboardModals } from './hooks/useDashboardModals';
import { APP_VERSION } from './utils/version';
import { isServerOnline } from './utils/format';
import { apiFetch, getWsUrl, checkAuth, logout } from './utils/api';
import { Theme, getStoredTheme, applyThemeToDocument } from './utils/theme';
import {
  Plus,
  Search,
  X,
  Server,
  ShieldCheck,
  RotateCw,
  AlertTriangle,
} from 'lucide-react';
import { getRenewalInfo } from './utils/billing';

export const App: React.FC = () => {
  // Auth state: null means verifying on startup, false means logged out, true means authenticated
  const [isAuthenticated, setIsAuthenticated] = useState<boolean | null>(null);
  const [username, setUsername] = useState<string>('admin');

  const [servers, setServers] = useState<ServerWithStats[]>([]);
  const [overview, setOverview] = useState<GlobalOverview | null>(null);
  const [cfConfig, setCfConfig] = useState<CloudflareConfig | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [viewMode, setViewMode] = useState<'grid' | 'table'>(() => {
    // Honour the operator's last choice; table view matters most on phones,
    // where three-column cards force a lot of vertical scrolling.
    const saved = localStorage.getItem('qy-xray:view-mode');
    return saved === 'table' || saved === 'grid' ? saved : window.innerWidth < 640 ? 'table' : 'grid';
  });
  const [loading, setLoading] = useState(true);

  // Persist the view choice so it survives reloads.
  useEffect(() => {
    localStorage.setItem('qy-xray:view-mode', viewMode);
  }, [viewMode]);

  // Search and Filter States
  const [searchQuery, setSearchQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState<'all' | 'online' | 'offline' | 'xray' | 'expiring'>('all');

  // Modal & Drawer State Management Hook
  const modals = useDashboardModals();

  // Dual-sided purge progress feedback (host ID currently being purged)
  const [purgingId, setPurgingId] = useState<string | null>(null);

  const [theme, setTheme] = useState<Theme>(getStoredTheme);

  const handleToggleTheme = () => {
    const nextTheme: Theme = theme === 'light' ? 'dark' : 'light';
    setTheme(nextTheme);
    applyThemeToDocument(nextTheme);
  };

  useEffect(() => {
    applyThemeToDocument(theme);
  }, [theme]);

  // Check auth status on mount
  useEffect(() => {
    let mounted = true;

    const verify = async () => {
      const res = await checkAuth();
      if (!mounted) return;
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
      window.removeEventListener('qy-auth-unauthorized', handleUnauthorized);
    };
  }, []);

  const fetchAllData = useCallback(async () => {
    if (isAuthenticated !== true) return;
    try {
      const [serversRes, overviewRes, cfRes] = await Promise.all([
        apiFetch('/api/v1/servers'),
        apiFetch('/api/v1/overview'),
        apiFetch('/api/v1/settings/cloudflare').catch(() => null),
      ]);

      if (serversRes.ok) {
        const serversData = await serversRes.json();
        setServers(serversData);
      }
      if (overviewRes.ok) {
        const overviewData = await overviewRes.json();
        setOverview(overviewData);
      }
      if (cfRes && cfRes.ok) {
        const cfData = await cfRes.json();
        setCfConfig(cfData);
      }
    } catch (err) {
      console.error('Failed to fetch dashboard data:', err);
    } finally {
      setLoading(false);
    }
  }, [isAuthenticated]);

  // Initial data fetch once authenticated
  useEffect(() => {
    if (isAuthenticated === true) {
      fetchAllData();
    }
  }, [isAuthenticated, fetchAllData]);

  // Establish WebSocket connection for real-time host probe metrics
  useEffect(() => {
    if (isAuthenticated !== true) return;

    let ws: WebSocket | null = null;
    let reconnectTimeout: any = null;
    let isUnmounted = false;

    const connect = () => {
      if (isUnmounted) return;
      const wsUrl = getWsUrl('/ws/metrics');
      ws = new WebSocket(wsUrl);

      ws.onopen = () => {
        if (isUnmounted) {
          ws?.close();
          return;
        }
        setWsConnected(true);
      };

      ws.onmessage = (event) => {
        if (isUnmounted) return;
        try {
          const sws: ServerWithStats = JSON.parse(event.data);
          setServers((prev) => {
            const index = prev.findIndex((s) => s.server.id === sws.server.id);
            if (index !== -1) {
              const updated = [...prev];
              updated[index] = {
                ...updated[index],
                ...sws,
                stats: sws.stats ? { ...sws.stats } : updated[index].stats,
              };
              return updated;
            }
            return [...prev, sws];
          });
        } catch (e) {
          console.error('Failed to parse WS metrics frame:', e);
        }
      };

      ws.onclose = () => {
        if (isUnmounted) return;
        setWsConnected(false);
        reconnectTimeout = setTimeout(connect, 3000);
      };

      ws.onerror = () => {
        if (isUnmounted) return;
        ws?.close();
      };
    };

    connect();

    // Fallback polling every 10s
    const pollInterval = setInterval(() => {
      fetchAllData();
    }, 10000);

    return () => {
      isUnmounted = true;
      if (ws) ws.close();
      if (reconnectTimeout) clearTimeout(reconnectTimeout);
      clearInterval(pollInterval);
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

  // Filter and sort servers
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

      if (query) {
        const nameMatch = s.server.name.toLowerCase().includes(query);
        const hostMatch = s.server.host.toLowerCase().includes(query);
        const providerMatch = (s.server.provider || '').toLowerCase().includes(query);
        const osMatch = (s.stats?.os || '').toLowerCase().includes(query);
        const nodeDomainMatch = (s.node?.domain || '').toLowerCase().includes(query);
        return nameMatch || hostMatch || providerMatch || osMatch || nodeDomainMatch;
      }
      return true;
    });

    return {
      filteredServers: filtered,
      onlineCount: online,
      offlineCount: offline,
      xrayCount: xray,
    };
  }, [servers, statusFilter, searchQuery]);

  // Host and Service Lifecycle Actions
  const handleDelete = async (item: ServerWithStats) => {
    const hasNode = !!item.node;
    const confirmed = window.confirm(
      `确定要删除主机 [${item.server.name}] 吗？\n\n` +
        `此操作将执行「双端卸载」：\n` +
        `  1. 远程停止并清除 Xray 服务${hasNode ? '' : '（该主机未部署 Xray，将跳过）'}\n` +
        `  2. 远程停止并清除 qy-agent 探针\n` +
        `  3. 删除 Cloudflare 上关联的 DNS 解析记录\n` +
        `  4. 清除控制台内的主机与节点记录\n\n` +
        `卸载探针后该主机将彻底脱离纳管，需重新执行安装命令才能再次接入。\n` +
        `若主机当前失联，远端文件可能无法清除，但解析记录与本地记录仍会被清理。`
    );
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
      alert('删除主机失败: ' + err.message);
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
      alert(`Xray 服务操作 [${action}] 失败: ${err.message}`);
    }
  };

  const handleUninstallXray = async (item: ServerWithStats) => {
    if (
      !confirm(
        `确定要彻底卸载主机 [${item.server.name}] 上的 Xray 扩展服务吗？\n\n此操作将远程停止并清除 Xray 服务、删除配置文件，并同步清理关联的 Cloudflare DNS 解析。主机将恢复为纯探针监控状态。`
      )
    ) {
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
      alert(`卸载 Xray 扩展失败: ${err.message}`);
    }
  };

  const handleUpgradeAgent = async (item: ServerWithStats) => {
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/upgrade-agent`, {
        method: 'POST',
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '发送升级指令失败');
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
      alert(`发送升级指令失败: ${err.message}`);
    }
  };

  const handleLogout = async () => {
    await logout();
    setIsAuthenticated(false);
    setServers([]);
    setOverview(null);
  };

  if (isAuthenticated === null) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-slate-50 dark:bg-slate-950 text-slate-500 dark:text-slate-400 text-xs">
        <div className="flex items-center space-x-2">
          <RotateCw size={15} className="animate-spin text-sky-500 dark:text-sky-400" />
          <span>正在检验安全凭据...</span>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen flex flex-col bg-slate-100 dark:bg-slate-950 text-slate-900 dark:text-slate-100 transition-colors duration-150 selection:bg-sky-500/20 selection:text-sky-700 dark:selection:text-sky-300">
      <Header
        onAddServer={() => modals.openServerModal(null)}
        onOpenCloudflare={modals.openCfModal}
        onOpenPortCheck={() => modals.openPortCheckModal(null)}
        onOpenSubscription={() => modals.openSubscriptionModal('sources')}
        onRefresh={fetchAllData}
        viewMode={viewMode}
        onToggleViewMode={setViewMode}
        wsConnected={wsConnected}
        username={username}
        onLogout={handleLogout}
        theme={theme}
        onToggleTheme={handleToggleTheme}
      />

      <main className="max-w-[1600px] mx-auto px-4 sm:px-6 lg:px-8 py-5 w-full flex-1">
        {/* Top High-Density Overview Bar */}
        <OverviewStats overview={overview} />

        {/* VPS 续费到期预警横幅（提前 7 天） */}
        {expiringServers.length > 0 && (
          <div className="mb-4 p-3 bg-amber-500/10 dark:bg-amber-500/15 border border-amber-500/30 rounded-xl flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs">
            <div className="flex items-center space-x-2.5 text-amber-900 dark:text-amber-200">
              <AlertTriangle size={16} className="text-amber-600 dark:text-amber-400 shrink-0 animate-pulse" />
              <div>
                <span className="font-semibold">VPS 续费提醒：</span>
                <span>检测到 <strong className="font-bold underline decoration-amber-500 underline-offset-2">{expiringServers.length}</strong> 台 VPS 账单即将在 7 天内到期或已过期，请及时处理续费以避免服务中断。</span>
              </div>
            </div>
            <button
              onClick={() => setStatusFilter(statusFilter === 'expiring' ? 'all' : 'expiring')}
              className="px-3 py-1 bg-amber-600 hover:bg-amber-700 text-white rounded-lg font-medium text-xs transition shrink-0 cursor-pointer shadow-xs self-start sm:self-auto"
            >
              {statusFilter === 'expiring' ? '返回全部主机' : '查看待续费主机'}
            </button>
          </div>
        )}

        {/* Section Header & Interactive Filter Bar */}
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-4">
          {/* Status Filter Tabs */}
          <div className="flex items-center space-x-1.5 overflow-x-auto pb-1 sm:pb-0">
            <button
              onClick={() => setStatusFilter('all')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                statusFilter === 'all'
                  ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white border border-slate-300 dark:border-slate-700 shadow-xs font-bold'
                  : 'text-slate-700 dark:text-slate-400 hover:text-slate-950 dark:hover:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-900 font-medium'
              }`}
            >
              <span>全部主机</span>
              <span className={`text-[10px] px-1.5 py-0.5 rounded-md tabular-nums font-semibold ${
                statusFilter === 'all'
                  ? 'bg-slate-100 dark:bg-slate-950 text-slate-800 dark:text-slate-300 border border-slate-200 dark:border-slate-800'
                  : 'bg-slate-200/80 dark:bg-slate-950/80 text-slate-700 dark:text-slate-400'
              }`}>
                {servers.length}
              </span>
            </button>

            <button
              onClick={() => setStatusFilter('online')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                statusFilter === 'online'
                  ? 'bg-white dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-300 dark:border-slate-700 shadow-xs font-bold'
                  : 'text-slate-700 dark:text-slate-400 hover:text-slate-950 dark:hover:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-900 font-medium'
              }`}
            >
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-500" />
              <span>在线</span>
              <span className={`text-[10px] px-1.5 py-0.5 rounded-md tabular-nums font-semibold ${
                statusFilter === 'online'
                  ? 'bg-slate-100 dark:bg-slate-950 text-emerald-700 dark:text-emerald-400 border border-slate-200 dark:border-slate-800'
                  : 'bg-slate-200/80 dark:bg-slate-950/80 text-emerald-700 dark:text-emerald-400'
              }`}>
                {onlineCount}
              </span>
            </button>

            {offlineCount > 0 && (
              <button
                onClick={() => setStatusFilter('offline')}
                className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                  statusFilter === 'offline'
                    ? 'bg-white dark:bg-slate-800 text-rose-700 dark:text-rose-400 border border-slate-300 dark:border-slate-700 shadow-xs font-bold'
                    : 'text-slate-700 dark:text-slate-400 hover:text-slate-950 dark:hover:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-900 font-medium'
                }`}
              >
                <span className="w-1.5 h-1.5 rounded-full bg-rose-500" />
                <span>离线</span>
                <span className={`text-[10px] px-1.5 py-0.5 rounded-md tabular-nums font-semibold ${
                  statusFilter === 'offline'
                    ? 'bg-slate-100 dark:bg-slate-950 text-rose-700 dark:text-rose-400 border border-slate-200 dark:border-slate-800'
                    : 'bg-slate-200/80 dark:bg-slate-950/80 text-rose-700 dark:text-rose-400'
                }`}>
                  {offlineCount}
                </span>
              </button>
            )}

            <button
              onClick={() => setStatusFilter('xray')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                statusFilter === 'xray'
                  ? 'bg-white dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-300 dark:border-slate-700 shadow-xs font-bold'
                  : 'text-slate-700 dark:text-slate-400 hover:text-slate-950 dark:hover:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-900 font-medium'
              }`}
            >
              <ShieldCheck size={12} className="text-sky-600 dark:text-sky-400" />
              <span>Xray 节点</span>
              <span className={`text-[10px] px-1.5 py-0.5 rounded-md tabular-nums font-semibold ${
                statusFilter === 'xray'
                  ? 'bg-slate-100 dark:bg-slate-950 text-sky-700 dark:text-slate-300 border border-slate-200 dark:border-slate-800'
                  : 'bg-slate-200/80 dark:bg-slate-950/80 text-sky-700 dark:text-slate-400'
              }`}>
                {xrayCount}
              </span>
            </button>

            {expiringServers.length > 0 && (
              <button
                onClick={() => setStatusFilter('expiring')}
                className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 whitespace-nowrap shrink-0 ${
                  statusFilter === 'expiring'
                    ? 'bg-white dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-amber-300 dark:border-amber-700/60 shadow-xs font-bold'
                    : 'text-amber-800 dark:text-amber-400 hover:text-amber-950 dark:hover:text-amber-200 hover:bg-amber-100/60 dark:hover:bg-amber-950/40 font-medium'
                }`}
              >
                <AlertTriangle size={12} className="text-amber-600 dark:text-amber-400 animate-pulse" />
                <span>待续费提醒</span>
                <span className={`text-[10px] px-1.5 py-0.5 rounded-md tabular-nums font-semibold ${
                  statusFilter === 'expiring'
                    ? 'bg-amber-100 dark:bg-amber-950 text-amber-800 dark:text-amber-300 border border-amber-200 dark:border-amber-800'
                    : 'bg-amber-200/80 dark:bg-amber-950/70 text-amber-900 dark:text-amber-300'
                }`}>
                  {expiringServers.length}
                </span>
              </button>
            )}
          </div>

          {/* Search Box & Sync Indicator */}
          <div className="flex items-center space-x-3">
            <div className="relative w-full sm:w-64">
              <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-500 dark:text-slate-400">
                <Search size={13} />
              </div>
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索别名、IP 或系统..."
                className="w-full pl-8 pr-7 py-1.5 bg-white dark:bg-slate-900 border border-slate-300 dark:border-slate-800/90 rounded-lg text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 focus:ring-1 focus:ring-sky-500 shadow-xs transition"
              />
              {searchQuery && (
                <button
                  onClick={() => setSearchQuery('')}
                  className="absolute inset-y-0 right-0 pr-2.5 flex items-center text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300"
                >
                  <X size={12} />
                </button>
              )}
            </div>

            <div className="hidden lg:block text-[11px] text-slate-600 dark:text-slate-400 font-medium tabular-nums shrink-0">
              {overview?.timestamp ? (
                <>同步: {new Date(overview.timestamp * 1000).toLocaleTimeString()}</>
              ) : (
                '同步中...'
              )}
            </div>
          </div>
        </div>

        {/* Loading / Empty States */}
        {loading && servers.length === 0 ? (
          <div className="py-24 text-center text-slate-500 text-xs flex flex-col items-center justify-center space-y-2">
            <RotateCw size={18} className="animate-spin text-sky-400" />
            <span>正在建立连接并加载主机探针数据...</span>
          </div>
        ) : servers.length === 0 ? (
          /* Empty State: No servers registered yet */
          <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-8 sm:p-10 text-center max-w-xl mx-auto my-8 shadow-sm dark:shadow-none">
            <Server size={32} className="text-slate-400 mx-auto mb-4" />
            <h3 className="text-base font-semibold text-slate-900 dark:text-white mb-2">暂无已接入的主机节点</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 max-w-md mx-auto mb-6 leading-relaxed">
              在目标 VPS 执行安装命令即可接入。
            </p>
            <div className="flex items-center justify-center">
              <button
                onClick={() => modals.openServerModal(null)}
                className="px-4 py-2 rounded-lg bg-sky-600 hover:bg-sky-500 text-white text-xs font-semibold transition inline-flex items-center space-x-2 shadow-sm cursor-pointer"
              >
                <Plus size={14} />
                <span>添加主机</span>
              </button>
            </div>
          </div>
        ) : filteredServers.length === 0 ? (
          /* Empty State: Search or filter has no results */
          <div className="bg-white dark:bg-slate-900/40 border border-slate-200 dark:border-slate-800/70 rounded-lg p-10 text-center my-6 shadow-sm dark:shadow-none">
            <div className="text-sm font-semibold text-slate-800 dark:text-slate-300 mb-1">未找到匹配的主机节点</div>
            <p className="text-xs text-slate-500 mb-4">
              未找到与当前搜索关键字或状态筛选相符的主机，您可以尝试重置筛选条件。
            </p>
            <button
              onClick={() => {
                setSearchQuery('');
                setStatusFilter('all');
              }}
              className="px-3 py-1.5 rounded-lg bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 transition cursor-pointer"
            >
              清空搜索与筛选
            </button>
          </div>
        ) : viewMode === 'grid' ? (
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-3">
            {filteredServers.map((item) => (
              <ServerCard
                key={item.server.id}
                item={item}
                onDeploy={modals.openDeployModal}
                onEdit={modals.openServerModal}
                onDelete={handleDelete}
                onOpenTTY={modals.openTerminalModal}
                onUpgradeAgent={handleUpgradeAgent}
                onProbeXray={modals.openProbeModal}
                onOpenLogs={modals.openLogModal}
                onOpenDrawer={modals.openDrawer}
                purgingId={purgingId}
              />
            ))}
          </div>
        ) : (
          <ServerTable
            items={filteredServers}
            onDeploy={modals.openDeployModal}
            onDelete={handleDelete}
            onOpenTTY={modals.openTerminalModal}
            onToggleXray={handleToggleXray}
            onUpgradeAgent={handleUpgradeAgent}
            onOpenDrawer={modals.openDrawer}
            purgingId={purgingId}
          />
        )}
      </main>

      {/* Page Footer */}
      <footer className="border-t border-slate-200 dark:border-slate-800/80 mt-16 py-6 text-center text-xs text-slate-500">
        <div className="max-w-7xl mx-auto px-4 flex items-center justify-between">
          <div className="flex items-center space-x-2">
            <span className="font-semibold text-slate-700 dark:text-slate-300">QY-XRAY</span>
            <span className="font-mono text-[10px] px-1.5 py-0.5 rounded-md bg-slate-100 dark:bg-slate-800 text-sky-600 dark:text-sky-400 border border-slate-200 dark:border-slate-700">
              v{APP_VERSION}
            </span>
          </div>
        </div>
      </footer>

      {/* Unified Dashboard Modals, Dialogs & Drawers */}
      <DashboardModals
        modals={modals}
        servers={servers}
        cfConfig={cfConfig}
        setCfConfig={setCfConfig}
        fetchAllData={fetchAllData}
        isAuthenticated={isAuthenticated}
        onLoginSuccess={(user) => {
          setUsername(user);
          setIsAuthenticated(true);
        }}
        onToggleXray={handleToggleXray}
        onUninstallXray={handleUninstallXray}
        onUpgradeAgent={handleUpgradeAgent}
        onDeleteServer={handleDelete}
      />
    </div>
  );
};
