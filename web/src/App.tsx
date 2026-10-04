import React, { useState, useEffect, useCallback } from 'react';
import { ServerWithStats, GlobalOverview, CloudflareConfig } from './types';
import { Header } from './components/Header';
import { OverviewStats } from './components/OverviewStats';
import { ServerCard } from './components/ServerCard';
import { ServerTable } from './components/ServerTable';
import { ServerModal } from './components/ServerModal';
import { DeployModal } from './components/DeployModal';
import { QRCodeModal } from './components/QRCodeModal';
import { CloudflareModal } from './components/CloudflareModal';
import { TerminalModal } from './components/TerminalModal';
import { LoginModal } from './components/LoginModal';
import { XrayConfigModal } from './components/XrayConfigModal';
import { apiFetch, getWsUrl, checkAuth, logout } from './utils/api';
import { Plus } from 'lucide-react';

export const App: React.FC = () => {
  // Auth state: null means verifying on startup, false means logged out, true means authenticated
  const [isAuthenticated, setIsAuthenticated] = useState<boolean | null>(null);
  const [username, setUsername] = useState<string>('admin');

  const [servers, setServers] = useState<ServerWithStats[]>([]);
  const [overview, setOverview] = useState<GlobalOverview | null>(null);
  const [cfConfig, setCfConfig] = useState<CloudflareConfig | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [viewMode, setViewMode] = useState<'grid' | 'table'>('grid');
  const [loading, setLoading] = useState(true);

  // Modal States
  const [serverModalOpen, setServerModalOpen] = useState(false);
  const [editingServer, setEditingServer] = useState<ServerWithStats | null>(null);

  const [deployModalOpen, setDeployModalOpen] = useState(false);
  const [deployingItem, setDeployingItem] = useState<ServerWithStats | null>(null);

  const [qrModalOpen, setQrModalOpen] = useState(false);
  const [qrItem, setQrItem] = useState<ServerWithStats | null>(null);
  const [customQR, setCustomQR] = useState<{ link: string; title: string } | null>(null);

  const [xrayConfigModalOpen, setXrayConfigModalOpen] = useState(false);
  const [xrayConfigItem, setXrayConfigItem] = useState<ServerWithStats | null>(null);

  const [cfModalOpen, setCfModalOpen] = useState(false);

  const [terminalModalOpen, setTerminalModalOpen] = useState(false);
  const [terminalItem, setTerminalItem] = useState<ServerWithStats | null>(null);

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

    // Fallback overview polling every 8s
    const interval = setInterval(fetchAllData, 8000);

    return () => {
      if (ws) ws.close();
      clearTimeout(reconnectTimeout);
      clearInterval(interval);
    };
  }, [isAuthenticated, fetchAllData]);

  // Actions
  const handleDeploy = (item: ServerWithStats) => {
    setDeployingItem(item);
    setDeployModalOpen(true);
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
    if (!confirm(`确定要彻底删除服务器 [${item.server.name}] 吗？`)) return;
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}?clean_dns=true`, {
        method: 'DELETE',
      });
      if (res.ok) {
        fetchAllData();
      } else {
        alert('删除服务器失败');
      }
    } catch (err: any) {
      alert('网络错误: ' + err.message);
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

  const handleLogout = async () => {
    await logout();
    setIsAuthenticated(false);
    setServers([]);
    setOverview(null);
  };

  if (isAuthenticated === null) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-slate-950 text-slate-500 text-xs">
        正在检查系统凭据...
      </div>
    );
  }

  return (
    <div className="min-h-screen flex flex-col bg-slate-950 text-slate-100 selection:bg-sky-500/20 selection:text-sky-300">
      <Header
        onAddServer={() => {
          setEditingServer(null);
          setServerModalOpen(true);
        }}
        onOpenCloudflare={() => setCfModalOpen(true)}
        onRefresh={fetchAllData}
        viewMode={viewMode}
        onToggleViewMode={setViewMode}
        wsConnected={wsConnected}
        username={username}
        onLogout={handleLogout}
      />

      <main className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-6 w-full flex-1">
        {/* Top Komari Overview Bar */}
        <OverviewStats overview={overview} />

        {/* Section Header */}
        <div className="flex items-center justify-between mb-4">
          <div className="flex items-center space-x-2">
            <h2 className="text-sm font-bold text-white tracking-wide">节点状态列表</h2>
            <span className="text-xs text-slate-400">({servers.length} 台主机)</span>
          </div>
          <div className="text-[11px] text-slate-400">
            {overview?.timestamp ? (
              <>
                同步时间: <span className="font-mono">{new Date(overview.timestamp * 1000).toLocaleTimeString()}</span>
              </>
            ) : (
              '同步中...'
            )}
          </div>
        </div>

        {/* Loading / Empty States */}
        {loading && servers.length === 0 ? (
          <div className="py-24 text-center text-slate-500 text-xs">正在连接并加载监控数据...</div>
        ) : servers.length === 0 ? (
          <div className="bg-slate-900/50 border border-slate-800 rounded-lg p-12 text-center">
            <div className="text-base font-medium text-slate-300 mb-1">暂无纳管的 VPS 节点</div>
            <p className="text-xs text-slate-500 max-w-sm mx-auto mb-4">
              点击下方按钮添加您的第一台 VPS 主机，支持配置 IPv4、双栈、IPv4 NAT 及 IPv6。
            </p>
            <button
              onClick={() => {
                setEditingServer(null);
                setServerModalOpen(true);
              }}
              className="px-4 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 text-white text-xs font-medium transition inline-flex items-center space-x-1.5 cursor-pointer"
            >
              <Plus size={14} />
              <span>添加 VPS 主机</span>
            </button>
          </div>
        ) : viewMode === 'grid' ? (
          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
            {servers.map((item) => (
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
              />
            ))}
          </div>
        ) : (
          <ServerTable
            items={servers}
            onDeploy={handleDeploy}
            onShowQR={handleShowQR}
            onEdit={handleEdit}
            onDelete={handleDelete}
            onOpenTTY={handleOpenTTY}
            onToggleXray={handleToggleXray}
            onUninstallXray={handleUninstallXray}
            onManageXrayConfig={handleManageXrayConfig}
          />
        )}
      </main>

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
        item={xrayConfigItem}
      />

      <CloudflareModal
        isOpen={cfModalOpen}
        onClose={() => setCfModalOpen(false)}
        onSuccess={(cfg) => setCfConfig(cfg)}
        initialConfig={cfConfig}
      />

      <TerminalModal
        isOpen={terminalModalOpen}
        onClose={() => setTerminalModalOpen(false)}
        item={terminalItem}
      />
    </div>
  );
};
