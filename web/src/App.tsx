import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { ServerWithStats, GlobalOverview, CloudflareConfig, PurgeResult } from './types';
import { Header } from './components/Header';
import { OverviewStats } from './components/OverviewStats';
import { ServerCard } from './components/ServerCard';
import { ServerTable } from './components/ServerTable';
import { ServerModal } from './components/ServerModal';
import { DeployModal } from './components/DeployModal';
import { XrayModifyModal } from './components/XrayModifyModal';
import { QRCodeModal } from './components/QRCodeModal';
import { CloudflareModal } from './components/CloudflareModal';
const TerminalModal = React.lazy(() => import('./components/TerminalModal').then(m => ({ default: m.TerminalModal })));
import { LoginModal } from './components/LoginModal';
import { XrayConfigModal } from './components/XrayConfigModal';
import { IPQualityModal } from './components/IPQualityModal';
import { PortCheckModal } from './components/PortCheckModal';
import { SubscriptionModal } from './components/SubscriptionModal';
import { XrayProbeModal } from './components/XrayProbeModal';
import { ServerDrawer } from './components/ServerDrawer';
import { ServerLogModal } from './components/ServerLogModal';
import { APP_VERSION } from './utils/version';
import { isServerOnline } from './utils/format';
import { apiFetch, getWsUrl, checkAuth, logout } from './utils/api';
import { Theme, getStoredTheme, applyThemeToDocument } from './utils/theme';
import {
  Plus,
  Search,
  X,
  Server,
  Zap,
  ShieldCheck,
  Radio,
  RotateCw,
  ArrowUpCircle,
  Copy,
  Check,
  AlertTriangle,
  Minus,
} from 'lucide-react';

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
  const [statusFilter, setStatusFilter] = useState<'all' | 'online' | 'offline' | 'xray'>('all');

  // Modal States
  const [serverModalOpen, setServerModalOpen] = useState(false);
  const [editingServer, setEditingServer] = useState<ServerWithStats | null>(null);

  const [deployModalOpen, setDeployModalOpen] = useState(false);
  const [deployingItem, setDeployingItem] = useState<ServerWithStats | null>(null);

  const [modifyModalOpen, setModifyModalOpen] = useState(false);
  const [modifyItem, setModifyItem] = useState<ServerWithStats | null>(null);

  const [qrModalOpen, setQrModalOpen] = useState(false);
  const [qrItem, setQrItem] = useState<ServerWithStats | null>(null);
  const [customQR, setCustomQR] = useState<{ link: string; title: string } | null>(null);

  const [xrayConfigModalOpen, setXrayConfigModalOpen] = useState(false);
  const [xrayConfigItem, setXrayConfigItem] = useState<ServerWithStats | null>(null);

  const [cfModalOpen, setCfModalOpen] = useState(false);

  const [terminalModalOpen, setTerminalModalOpen] = useState(false);
  const [terminalItem, setTerminalItem] = useState<ServerWithStats | null>(null);

  const [upgradeModalOpen, setUpgradeModalOpen] = useState(false);
  const [upgradeInfo, setUpgradeInfo] = useState<{
    serverName: string;
    mode: string;
    message: string;
    command?: string;
  } | null>(null);
  const [copiedUpgradeCmd, setCopiedUpgradeCmd] = useState(false);

  const [ipQualityModalOpen, setIpQualityModalOpen] = useState(false);
  const [ipQualityItem, setIpQualityItem] = useState<ServerWithStats | null>(null);

  const [portCheckModalOpen, setPortCheckModalOpen] = useState(false);
  const [portCheckItem, setPortCheckItem] = useState<ServerWithStats | null>(null);

  const [subscriptionModalOpen, setSubscriptionModalOpen] = useState(false);

  const [probeModalOpen, setProbeModalOpen] = useState(false);
  const [probeItem, setProbeItem] = useState<ServerWithStats | null>(null);

  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerItem, setDrawerItem] = useState<ServerWithStats | null>(null);

  const [logModalOpen, setLogModalOpen] = useState(false);
  const [logItem, setLogItem] = useState<ServerWithStats | null>(null);
  const [logInitialTab, setLogInitialTab] = useState<'xray' | 'deploy' | 'agent' | 'system'>('xray');

  // Dual-sided purge feedback
  const [purgingId, setPurgingId] = useState<string | null>(null);
  const [purgeReport, setPurgeReport] = useState<{ name: string; result: PurgeResult } | null>(
    null
  );

  const [theme, setTheme] = useState<Theme>(getStoredTheme);

  const handleToggleTheme = () => {
    const nextTheme: Theme = theme === 'light' ? 'dark' : 'light';
    setTheme(nextTheme);
    applyThemeToDocument(nextTheme);
  };

  useEffect(() => {
    applyThemeToDocument(theme);
  }, [theme]);

  const handleOpenLogs = (item: ServerWithStats, tab: 'xray' | 'deploy' | 'agent' | 'system' = 'xray') => {
    setLogItem(item);
    setLogInitialTab(tab);
    setLogModalOpen(true);
  };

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

  // Data Fetching
  const fetchAllData = useCallback(async () => {
    if (!isAuthenticated) return;
    try {
      const [overviewRes, serversRes, cfRes] = await Promise.all([
        apiFetch('/api/v1/overview'),
        apiFetch('/api/v1/servers'),
        apiFetch('/api/v1/settings/cloudflare'),
      ]);

      if (overviewRes.ok) {
        const ovData = await overviewRes.json();
        setOverview(ovData);
      }
      if (serversRes.ok) {
        const srvData = await serversRes.json();
        setServers(srvData || []);
      }
      if (cfRes.ok) {
        const cfData = await cfRes.json();
        setCfConfig(cfData);
      }
    } catch (err) {
      console.error('加载服务端数据失败:', err);
    } finally {
      setLoading(false);
    }
  }, [isAuthenticated]);

  // WebSocket Metrics Stream
  useEffect(() => {
    if (!isAuthenticated) return;

    fetchAllData();

    let ws: WebSocket | null = null;
    let reconnectTimeout: any = null;

    const connectWebSocket = () => {
      const wsUrl = getWsUrl('/ws/metrics');
      ws = new WebSocket(wsUrl);

      ws.onopen = () => {
        setWsConnected(true);
      };

      ws.onmessage = (event) => {
        try {
          const sws: ServerWithStats = JSON.parse(event.data);
          setServers((prev) => {
            const idx = prev.findIndex((x) => x.server.id === sws.server.id);
            if (idx !== -1) {
              const updated = [...prev];
              updated[idx] = sws;
              return updated;
            } else {
              return [...prev, sws];
            }
          });
        } catch (e) {
          console.error('解析 WebSocket 指标数据失败:', e);
        }
      };

      ws.onclose = () => {
        setWsConnected(false);
        reconnectTimeout = setTimeout(connectWebSocket, 3000);
      };

      ws.onerror = () => {
        setWsConnected(false);
      };
    };

    connectWebSocket();

    // Fallback polling every 8s
    const interval = setInterval(fetchAllData, 8000);

    return () => {
      if (ws) ws.close();
      clearTimeout(reconnectTimeout);
      clearInterval(interval);
    };
  }, [isAuthenticated, fetchAllData]);

  // Filtered servers computation
  const { filteredServers, onlineCount, offlineCount, xrayCount } = useMemo(() => {
    let online = 0;
    let xray = 0;

    servers.forEach((item) => {
      const isOnline = isServerOnline(item.server, item.stats);
      if (isOnline) online++;
      if (item.node) xray++;
    });

    const offline = servers.length - online;

    const filtered = servers.filter((item) => {
      const isOnline = isServerOnline(item.server, item.stats);
      if (statusFilter === 'online' && !isOnline) return false;
      if (statusFilter === 'offline' && isOnline) return false;
      if (statusFilter === 'xray' && !item.node) return false;

      if (searchQuery.trim()) {
        const q = searchQuery.toLowerCase().trim();
        const matchName = item.server.name.toLowerCase().includes(q);
        const matchHost = item.server.host.toLowerCase().includes(q);
        const matchOS = item.stats?.os?.toLowerCase().includes(q) ?? false;
        const matchArch = item.stats?.arch?.toLowerCase().includes(q) ?? false;
        return matchName || matchHost || matchOS || matchArch;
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

  // Actions
  const handleDeploy = (item: ServerWithStats) => {
    setDeployingItem(item);
    setDeployModalOpen(true);
  };

  const handleModifyXray = (item: ServerWithStats) => {
    setModifyItem(item);
    setModifyModalOpen(true);
  };

  const handleShowQR = (item: ServerWithStats) => {
    setQrItem(item);
    setCustomQR(null);
    setQrModalOpen(true);
  };

  const handleManageXrayConfig = (item: ServerWithStats) => {
    setXrayConfigItem(item);
    setXrayConfigModalOpen(true);
  };

  const handleOpenTTY = (item: ServerWithStats) => {
    setTerminalItem(item);
    setTerminalModalOpen(true);
  };

  const handleEdit = (item: ServerWithStats) => {
    setEditingServer(item);
    setServerModalOpen(true);
  };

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
      setPurgeReport({ name: item.server.name, result: data as PurgeResult });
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
      setUpgradeInfo({
        serverName: item.server.name,
        mode: data.mode,
        message: data.message,
        command: data.command,
      });
      setCopiedUpgradeCmd(false);
      setUpgradeModalOpen(true);
      // Refresh stats in background
      setTimeout(fetchAllData, 3000);
    } catch (err: any) {
      alert(`发送升级指令失败: ${err.message}`);
    }
  };

  const handleCheckIPQuality = (item: ServerWithStats) => {
    setIpQualityItem(item);
    setIpQualityModalOpen(true);
  };

  const handleCheckPortConnectivity = (item: ServerWithStats | null) => {
    setPortCheckItem(item);
    setPortCheckModalOpen(true);
  };

  const handleProbeXray = (item: ServerWithStats) => {
    setProbeItem(item);
    setProbeModalOpen(true);
  };

  const handleOpenDrawer = (item: ServerWithStats) => {
    setDrawerItem(item);
    setDrawerOpen(true);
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
    <div className="min-h-screen flex flex-col bg-slate-50 dark:bg-slate-950 text-slate-900 dark:text-slate-100 transition-colors duration-150 selection:bg-sky-500/20 selection:text-sky-700 dark:selection:text-sky-300">
      <Header
        onAddServer={() => {
          setEditingServer(null);
          setServerModalOpen(true);
        }}
        onOpenCloudflare={() => setCfModalOpen(true)}
        onOpenPortCheck={() => handleCheckPortConnectivity(null)}
        onOpenSubscription={() => setSubscriptionModalOpen(true)}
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

        {/* Section Header & Interactive Filter Bar */}
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-4">
          {/* Status Filter Tabs */}
          <div className="flex items-center space-x-1.5 overflow-x-auto pb-1 sm:pb-0">
            <button
              onClick={() => setStatusFilter('all')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 ${
                statusFilter === 'all'
                  ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white border border-slate-300 dark:border-slate-700 shadow-sm font-semibold'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-900'
              }`}
            >
              <span>全部主机</span>
              <span className="text-[10px] px-1.5 py-0.5 rounded-md tabular-nums bg-slate-200/70 dark:bg-slate-950/80 text-slate-700 dark:text-slate-400 font-medium">
                {servers.length}
              </span>
            </button>

            <button
              onClick={() => setStatusFilter('online')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 ${
                statusFilter === 'online'
                  ? 'bg-white dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-300 dark:border-slate-700 shadow-sm font-semibold'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-900'
              }`}
            >
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-500" />
              <span>在线</span>
              <span className="text-[10px] px-1.5 py-0.5 rounded-md tabular-nums bg-slate-200/70 dark:bg-slate-950/80 text-emerald-700 dark:text-emerald-400 font-medium">
                {onlineCount}
              </span>
            </button>

            {offlineCount > 0 && (
              <button
                onClick={() => setStatusFilter('offline')}
                className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 ${
                  statusFilter === 'offline'
                    ? 'bg-white dark:bg-slate-800 text-rose-700 dark:text-rose-400 border border-slate-300 dark:border-slate-700 shadow-sm font-semibold'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-900'
                }`}
              >
                <span className="w-1.5 h-1.5 rounded-full bg-rose-500" />
                <span>离线</span>
                <span className="text-[10px] px-1.5 py-0.5 rounded-md tabular-nums bg-slate-200/70 dark:bg-slate-950/80 text-rose-700 dark:text-rose-400 font-medium">
                  {offlineCount}
                </span>
              </button>
            )}

            <button
              onClick={() => setStatusFilter('xray')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition cursor-pointer flex items-center space-x-1.5 ${
                statusFilter === 'xray'
                  ? 'bg-white dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-300 dark:border-slate-700 shadow-sm font-semibold'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-900'
              }`}
            >
              <ShieldCheck size={12} className="text-sky-600 dark:text-sky-400" />
              <span>Xray 节点</span>
              <span className="text-[10px] px-1.5 py-0.5 rounded-md tabular-nums bg-slate-200/70 dark:bg-slate-950/80 text-sky-700 dark:text-slate-400 font-medium">
                {xrayCount}
              </span>
            </button>
          </div>

          {/* Search Box & Sync Indicator */}
          <div className="flex items-center space-x-3">
            <div className="relative w-full sm:w-64">
              <div className="absolute inset-y-0 left-0 pl-2.5 flex items-center pointer-events-none text-slate-400 dark:text-slate-500">
                <Search size={13} />
              </div>
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索别名、IP 或系统..."
                className="w-full pl-8 pr-7 py-1.5 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/90 rounded-lg text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 shadow-sm transition"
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

            <div className="hidden lg:block text-[11px] text-slate-500 dark:text-slate-400 tabular-nums shrink-0">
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
                onClick={() => {
                  setEditingServer(null);
                  setServerModalOpen(true);
                }}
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
                onDeploy={handleDeploy}
                onShowQR={handleShowQR}
                onEdit={handleEdit}
                onDelete={handleDelete}
                onOpenTTY={handleOpenTTY}
                onToggleXray={handleToggleXray}
                onUninstallXray={handleUninstallXray}
                onManageXrayConfig={handleManageXrayConfig}
                onUpgradeAgent={handleUpgradeAgent}
                onCheckIPQuality={handleCheckIPQuality}
                onCheckPortConnectivity={handleCheckPortConnectivity}
                onProbeXray={handleProbeXray}
                onOpenLogs={handleOpenLogs}
                onOpenDrawer={handleOpenDrawer}
                purgingId={purgingId}
              />
            ))}
          </div>
        ) : (
          <ServerTable
            items={filteredServers}
            onDeploy={handleDeploy}
            onShowQR={handleShowQR}
            onEdit={handleEdit}
            onDelete={handleDelete}
            onOpenTTY={handleOpenTTY}
            onToggleXray={handleToggleXray}
            onUninstallXray={handleUninstallXray}
            onManageXrayConfig={handleManageXrayConfig}
            onUpgradeAgent={handleUpgradeAgent}
            onCheckIPQuality={handleCheckIPQuality}
            onCheckPortConnectivity={handleCheckPortConnectivity}
            onProbeXray={handleProbeXray}
            onOpenLogs={handleOpenLogs}
            onOpenDrawer={handleOpenDrawer}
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

      {/* Modals */}
      <LoginModal
        isOpen={isAuthenticated === false}
        onLoginSuccess={(user) => {
          setUsername(user);
          setIsAuthenticated(true);
        }}
      />

      <ServerModal
        isOpen={serverModalOpen}
        onClose={() => setServerModalOpen(false)}
        onSuccess={fetchAllData}
        initialServer={editingServer ? editingServer.server : null}
      />

      <DeployModal
        isOpen={deployModalOpen}
        onClose={() => setDeployModalOpen(false)}
        onSuccess={fetchAllData}
        item={deployingItem}
        cfConfig={cfConfig}
        onOpenLogs={handleOpenLogs}
      />

      <XrayModifyModal
        isOpen={modifyModalOpen}
        onClose={() => {
          setModifyModalOpen(false);
          setModifyItem(null);
        }}
        onSuccess={fetchAllData}
        item={modifyItem ? servers.find((s) => s.server.id === modifyItem.server.id) || modifyItem : null}
        onShowQR={(link, title) => {
          setCustomQR({ link, title });
          setQrModalOpen(true);
        }}
      />

      <QRCodeModal
        isOpen={qrModalOpen}
        onClose={() => {
          setQrModalOpen(false);
          setCustomQR(null);
        }}
        item={qrItem}
        customLink={customQR?.link}
        customTitle={customQR?.title}
      />

      <XrayConfigModal
        isOpen={xrayConfigModalOpen}
        onClose={() => setXrayConfigModalOpen(false)}
        onSuccess={fetchAllData}
        onShowQR={(link, title) => {
          setCustomQR({ link, title });
          setQrModalOpen(true);
        }}
        onProbeXray={handleProbeXray}
        onModifyXray={handleModifyXray}
        item={xrayConfigItem}
      />

      <CloudflareModal
        isOpen={cfModalOpen}
        onClose={() => setCfModalOpen(false)}
        onSuccess={(cfg) => setCfConfig(cfg)}
        initialConfig={cfConfig}
      />

      {terminalModalOpen && (
        <React.Suspense fallback={null}>
          <TerminalModal
            isOpen={terminalModalOpen}
            onClose={() => setTerminalModalOpen(false)}
            item={terminalItem}
          />
        </React.Suspense>
      )}

      <IPQualityModal
        isOpen={ipQualityModalOpen}
        onClose={() => setIpQualityModalOpen(false)}
        serverItem={ipQualityItem}
      />

      <PortCheckModal
        isOpen={portCheckModalOpen}
        onClose={() => setPortCheckModalOpen(false)}
        serverItem={portCheckItem}
      />

      <SubscriptionModal
        isOpen={subscriptionModalOpen}
        onClose={() => setSubscriptionModalOpen(false)}
        servers={servers}
      />

      <XrayProbeModal
        isOpen={probeModalOpen}
        onClose={() => {
          setProbeModalOpen(false);
          setProbeItem(null);
        }}
        serverItem={probeItem ? servers.find((s) => s.server.id === probeItem.server.id) || probeItem : null}
        onOpenLogs={handleOpenLogs}
        onManageXrayConfig={handleManageXrayConfig}
        onCheckPortConnectivity={handleCheckPortConnectivity}
      />

      {/* Agent Upgrade / Overwrite Install Modal */}
      {upgradeModalOpen && upgradeInfo && (
        <div className="fixed inset-0 z-50 bg-slate-950/85 flex items-center justify-center p-4">
          <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-lg w-full p-6 shadow-xl relative animate-in fade-in zoom-in-95 duration-150">
            <div className="flex items-center space-x-2.5 mb-4">
              <div className="w-8 h-8 rounded-lg bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 flex items-center justify-center text-sky-600 dark:text-sky-400">
                <ArrowUpCircle size={18} />
              </div>
              <div>
                <h3 className="text-base font-bold text-slate-900 dark:text-white">
                  探针 Agent 升级与维护 - [{upgradeInfo.serverName}]
                </h3>
              </div>
            </div>

            <div
              className={`p-3 rounded-lg mb-4 text-xs leading-relaxed border ${
                upgradeInfo.mode === 'online'
                  ? 'bg-emerald-50 dark:bg-slate-800/80 border-emerald-200 dark:border-slate-700 text-emerald-800 dark:text-emerald-400 font-medium'
                  : 'bg-slate-50 dark:bg-slate-800/80 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300'
              }`}
            >
              {upgradeInfo.message}
            </div>

            {upgradeInfo.command && (
              <div className="space-y-2 mb-5">
                <label className="text-xs text-slate-700 dark:text-slate-400 font-semibold block">
                  一键安装与升级命令:
                </label>
                <div className="bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 font-mono text-[11px] text-slate-900 dark:text-slate-200 break-all select-all relative group shadow-inner">
                  {upgradeInfo.command}
                </div>
                <p className="text-[11px] text-slate-500 leading-relaxed">
                  提示：若在线更新未生效，可登录主机执行上方命令平滑覆盖并重新加载守护进程。
                </p>
              </div>
            )}

            <div className="flex items-center justify-end space-x-2 pt-3 border-t border-slate-200 dark:border-slate-800/80">
              {upgradeInfo.command && (
                <button
                  onClick={() => {
                    if (upgradeInfo.command) {
                      navigator.clipboard.writeText(upgradeInfo.command);
                      setCopiedUpgradeCmd(true);
                      setTimeout(() => setCopiedUpgradeCmd(false), 2000);
                    }
                  }}
                  className="px-3.5 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-xs font-semibold text-white transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                >
                  {copiedUpgradeCmd ? (
                    <>
                      <Check size={13} className="text-white" />
                      <span>已复制命令</span>
                    </>
                  ) : (
                    <>
                      <Copy size={13} />
                      <span>复制命令</span>
                    </>
                  )}
                </button>
              )}
              <button
                onClick={() => setUpgradeModalOpen(false)}
                className="px-3.5 py-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-sm"
              >
                关闭
              </button>
            </div>
          </div>
        </div>
      )}
      {/* Dual-Sided Purge Report */}
      {purgeReport && (
        <div className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4">
          <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-md w-full p-5 shadow-xl animate-in fade-in zoom-in-95 duration-150">
            <div className="flex items-center space-x-2.5 mb-4">
              <div
                className={`w-8 h-8 rounded-lg bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 flex items-center justify-center ${
                  purgeReport.result.warnings?.length
                    ? 'text-amber-600 dark:text-amber-400'
                    : 'text-emerald-600 dark:text-emerald-400'
                }`}
              >
                {purgeReport.result.warnings?.length ? <AlertTriangle size={18} /> : <Check size={18} />}
              </div>
              <div>
                <h3 className="text-sm font-bold text-slate-900 dark:text-white">卸载报告 - [{purgeReport.name}]</h3>
              </div>
            </div>

            <div className="space-y-1.5 mb-4">
              {purgeReport.result.steps?.map((step, i) => {
                const tone =
                  step.status === 'done'
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : step.status === 'failed'
                    ? 'text-rose-600 dark:text-rose-400'
                    : 'text-slate-400 dark:text-slate-500';
                const stageLabel: Record<string, string> = {
                  xray: 'Xray 服务',
                  agent: 'Agent 探针',
                  dns: 'DNS 解析',
                  database: '本地记录',
                };
                return (
                  <div key={i} className="flex items-start gap-2 text-[11px]">
                    <span className={`shrink-0 mt-0.5 ${tone}`}>
                      {step.status === 'done' ? (
                        <Check size={12} />
                      ) : step.status === 'failed' ? (
                        <X size={12} />
                      ) : (
                        <Minus size={12} />
                      )}
                    </span>
                    <div className="min-w-0">
                      <span className="text-slate-800 dark:text-slate-300 font-medium">
                        {stageLabel[step.stage] || step.stage}
                      </span>
                      {step.detail && <span className="text-slate-500"> · {step.detail}</span>}
                    </div>
                  </div>
                );
              })}
            </div>

            {purgeReport.result.warnings?.length ? (
              <div className="p-2.5 rounded-lg bg-amber-50 dark:bg-slate-950 border border-amber-200 dark:border-slate-800 mb-4 space-y-1">
                {purgeReport.result.warnings.map((w, i) => (
                  <p key={i} className="text-[11px] text-amber-800 dark:text-amber-300/90 leading-relaxed font-medium">
                    • {w}
                  </p>
                ))}
              </div>
            ) : null}

            <div className="flex justify-end pt-2 border-t border-slate-200 dark:border-slate-800">
              <button
                onClick={() => setPurgeReport(null)}
                className="px-3.5 py-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-sm"
              >
                知道了
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Node Extensions & Operations Drawer */}
      <ServerDrawer
        isOpen={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        item={drawerItem ? servers.find((s) => s.server.id === drawerItem.server.id) || drawerItem : null}
        onRefresh={fetchAllData}
        onOpenTTY={handleOpenTTY}
        onCheckIPQuality={handleCheckIPQuality}
        onCheckPortConnectivity={handleCheckPortConnectivity}
        onProbeXray={handleProbeXray}
        onDeploy={handleDeploy}
        onModifyXray={handleModifyXray}
        onShowQR={handleShowQR}
        onManageXrayConfig={handleManageXrayConfig}
        onToggleXray={handleToggleXray}
        onUninstallXray={handleUninstallXray}
        onUpgradeAgent={handleUpgradeAgent}
        onOpenLogs={handleOpenLogs}
        onEdit={handleEdit}
        onDelete={handleDelete}
      />

      {/* Node Service & Deployment Logs Modal */}
      <ServerLogModal
        isOpen={logModalOpen}
        onClose={() => {
          setLogModalOpen(false);
          setLogItem(null);
        }}
        item={logItem ? servers.find((s) => s.server.id === logItem.server.id) || logItem : null}
        initialTab={logInitialTab}
      />
    </div>
  );
};
