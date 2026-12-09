import { useState, useCallback } from 'react';
import { Server, ServerWithStats } from '../types';
import { UpgradeInfo } from '../components/AgentUpgradeModal';
import { PurgeReportData } from '../components/PurgeReportModal';
import type { SystemSettingsTab } from '../components/SystemSettingsModal';

export type LogTab = 'xray' | 'agent' | 'system';

export function useDashboardModals() {
  // Server add/edit modal
  const [serverModalOpen, setServerModalOpen] = useState(false);
  const [editingServer, setEditingServer] = useState<ServerWithStats | null>(null);

  const openServerModal = useCallback((item?: ServerWithStats | null) => {
    setEditingServer(item || null);
    setServerModalOpen(true);
  }, []);

  const closeServerModal = useCallback(() => {
    setServerModalOpen(false);
  }, []);

  const updateServerItem = useCallback((updatedServer: Server) => {
    setDrawerItem((prev) => {
      if (!prev || prev.server.id !== updatedServer.id) return prev;
      return {
        ...prev,
        server: {
          ...prev.server,
          ...updatedServer,
        },
      };
    });
    setEditingServer((prev) => {
      if (!prev || prev.server.id !== updatedServer.id) return prev;
      return {
        ...prev,
        server: {
          ...prev.server,
          ...updatedServer,
        },
      };
    });
  }, []);

  // Deploy modal
  const [deployModalOpen, setDeployModalOpen] = useState(false);
  const [deployingItem, setDeployingItem] = useState<ServerWithStats | null>(null);

  const openDeployModal = useCallback((item: ServerWithStats) => {
    setDeployingItem(item);
    setDeployModalOpen(true);
  }, []);

  const closeDeployModal = useCallback(() => {
    setDeployModalOpen(false);
  }, []);

  // QR code modal
  const [qrModalOpen, setQrModalOpen] = useState(false);
  const [customQR, setCustomQR] = useState<{ link: string; title: string } | null>(null);

  const openCustomQR = useCallback((link: string, title: string) => {
    setCustomQR({ link, title });
    setQrModalOpen(true);
  }, []);

  const closeQrModal = useCallback(() => {
    setQrModalOpen(false);
    setCustomQR(null);
  }, []);

  // Xray config modal
  const [xrayConfigModalOpen, setXrayConfigModalOpen] = useState(false);
  const [xrayConfigItem, setXrayConfigItem] = useState<ServerWithStats | null>(null);

  const openXrayConfigModal = useCallback((item: ServerWithStats) => {
    setXrayConfigItem(item);
    setXrayConfigModalOpen(true);
  }, []);

  const closeXrayConfigModal = useCallback(() => {
    setXrayConfigModalOpen(false);
  }, []);

  // Web Terminal modal
  const [terminalModalOpen, setTerminalModalOpen] = useState(false);
  const [terminalItem, setTerminalItem] = useState<ServerWithStats | null>(null);

  const openTerminalModal = useCallback((item: ServerWithStats) => {
    setTerminalItem(item);
    setTerminalModalOpen(true);
  }, []);

  const closeTerminalModal = useCallback(() => {
    setTerminalModalOpen(false);
  }, []);

  // Terminal Share modal (for AI diagnosis)
  const [terminalShareModalOpen, setTerminalShareModalOpen] = useState(false);
  const [terminalShareItem, setTerminalShareItem] = useState<ServerWithStats | null>(null);

  const openTerminalShareModal = useCallback((item: ServerWithStats) => {
    setTerminalShareItem(item);
    setTerminalShareModalOpen(true);
  }, []);

  const closeTerminalShareModal = useCallback(() => {
    setTerminalShareModalOpen(false);
  }, []);

  // File Manager modal
  const [fileManagerModalOpen, setFileManagerModalOpen] = useState(false);
  const [fileManagerItem, setFileManagerItem] = useState<ServerWithStats | null>(null);

  const openFileManagerModal = useCallback((item: ServerWithStats) => {
    setFileManagerItem(item);
    setFileManagerModalOpen(true);
  }, []);

  const closeFileManagerModal = useCallback(() => {
    setFileManagerModalOpen(false);
  }, []);

  // Port Forward modal
  const [portForwardModalOpen, setPortForwardModalOpen] = useState(false);
  const [portForwardItem, setPortForwardItem] = useState<ServerWithStats | null>(null);

  const openPortForwardModal = useCallback((item: ServerWithStats) => {
    setPortForwardItem(item);
    setPortForwardModalOpen(true);
  }, []);

  const closePortForwardModal = useCallback(() => {
    setPortForwardModalOpen(false);
  }, []);

  // Agent upgrade modal
  const [upgradeModalOpen, setUpgradeModalOpen] = useState(false);
  const [upgradeInfo, setUpgradeInfo] = useState<UpgradeInfo | null>(null);

  const openUpgradeModal = useCallback((info: UpgradeInfo) => {
    setUpgradeInfo(info);
    setUpgradeModalOpen(true);
  }, []);

  const closeUpgradeModal = useCallback(() => {
    setUpgradeModalOpen(false);
  }, []);

  // IP quality modal
  const [ipQualityModalOpen, setIpQualityModalOpen] = useState(false);
  const [ipQualityItem, setIpQualityItem] = useState<ServerWithStats | null>(null);

  const openIpQualityModal = useCallback((item: ServerWithStats) => {
    setIpQualityItem(item);
    setIpQualityModalOpen(true);
  }, []);

  const closeIpQualityModal = useCallback(() => {
    setIpQualityModalOpen(false);
  }, []);

  // Route test modal (China return line detection: 9929, 4837, CN2 GIA, CMIN2, etc.)
  const [routeTestModalOpen, setRouteTestModalOpen] = useState(false);
  const [routeTestItem, setRouteTestItem] = useState<ServerWithStats | null>(null);

  const openRouteTestModal = useCallback((item: ServerWithStats) => {
    setRouteTestItem(item);
    setRouteTestModalOpen(true);
  }, []);

  const closeRouteTestModal = useCallback(() => {
    setRouteTestModalOpen(false);
  }, []);

  // NodeQuality (NQ) benchmark modal
  const [nqTestModalOpen, setNqTestModalOpen] = useState(false);
  const [nqTestItem, setNqTestItem] = useState<ServerWithStats | null>(null);

  const openNqTestModal = useCallback((item: ServerWithStats) => {
    setNqTestItem(item);
    setNqTestModalOpen(true);
  }, []);

  const closeNqTestModal = useCallback(() => {
    setNqTestModalOpen(false);
  }, []);

  // Port connectivity check modal
  const [portCheckModalOpen, setPortCheckModalOpen] = useState(false);
  const [portCheckItem, setPortCheckItem] = useState<ServerWithStats | null>(null);

  const openPortCheckModal = useCallback((item?: ServerWithStats | null) => {
    setPortCheckItem(item || null);
    setPortCheckModalOpen(true);
  }, []);

  const closePortCheckModal = useCallback(() => {
    setPortCheckModalOpen(false);
  }, []);

  // Xray live probe modal
  const [probeModalOpen, setProbeModalOpen] = useState(false);
  const [probeItem, setProbeItem] = useState<ServerWithStats | null>(null);

  const openProbeModal = useCallback((item: ServerWithStats) => {
    setProbeItem(item);
    setProbeModalOpen(true);
  }, []);

  const closeProbeModal = useCallback(() => {
    setProbeModalOpen(false);
    setProbeItem(null);
  }, []);

  // Server drawer
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerItem, setDrawerItem] = useState<ServerWithStats | null>(null);

  const openDrawer = useCallback((item: ServerWithStats) => {
    setDrawerItem(item);
    setDrawerOpen(true);
  }, []);

  const closeDrawer = useCallback(() => {
    setDrawerOpen(false);
  }, []);

  // Server logs modal
  const [logModalOpen, setLogModalOpen] = useState(false);
  const [logItem, setLogItem] = useState<ServerWithStats | null>(null);
  const [logInitialTab, setLogInitialTab] = useState<LogTab>('xray');

  const openLogModal = useCallback((item: ServerWithStats, tab: LogTab = 'xray') => {
    setLogItem(item);
    setLogInitialTab(tab);
    setLogModalOpen(true);
  }, []);

  const closeLogModal = useCallback(() => {
    setLogModalOpen(false);
    setLogItem(null);
  }, []);

  // Purge report modal
  const [purgeReport, setPurgeReport] = useState<PurgeReportData | null>(null);
  const closePurgeReport = useCallback(() => setPurgeReport(null), []);

  // Run Script modal (from ServerDrawer)
  const [scriptRunModalOpen, setScriptRunModalOpen] = useState(false);
  const [scriptRunItem, setScriptRunItem] = useState<ServerWithStats | null>(null);
  const openScriptRunModal = useCallback((item: ServerWithStats) => {
    setScriptRunItem(item);
    setScriptRunModalOpen(true);
  }, []);
  const closeScriptRunModal = useCallback(() => {
    setScriptRunModalOpen(false);
  }, []);

  // WARP Split-Routing modal (from ServerDrawer)
  const [warpModalOpen, setWarpModalOpen] = useState(false);
  const [warpItem, setWarpItem] = useState<ServerWithStats | null>(null);
  const openWarpModal = useCallback((item: ServerWithStats) => {
    setWarpItem(item);
    setWarpModalOpen(true);
  }, []);
  const closeWarpModal = useCallback(() => {
    setWarpModalOpen(false);
  }, []);

  // System settings modal (Cloudflare / Notifications / Ping / MCP / Public status / 2FA / OIDC / Themes)
  const [systemSettingsModalOpen, setSystemSettingsModalOpen] = useState(false);
  const [systemSettingsTab, setSystemSettingsTab] = useState<SystemSettingsTab>('cloudflare');
  const openSystemSettingsModal = useCallback((tab: SystemSettingsTab = 'cloudflare') => {
    setSystemSettingsTab(tab);
    setSystemSettingsModalOpen(true);
  }, []);
  const closeSystemSettingsModal = useCallback(() => setSystemSettingsModalOpen(false), []);

  return {
    // Server modal
    serverModalOpen,
    editingServer,
    openServerModal,
    closeServerModal,
    updateServerItem,

    // Deploy modal
    deployModalOpen,
    deployingItem,
    openDeployModal,
    closeDeployModal,

    // QR modal
    qrModalOpen,
    customQR,
    openCustomQR,
    closeQrModal,

    // Xray config modal
    xrayConfigModalOpen,
    xrayConfigItem,
    openXrayConfigModal,
    closeXrayConfigModal,

    // Terminal modal
    terminalModalOpen,
    terminalItem,
    openTerminalModal,
    closeTerminalModal,

    // Terminal share modal
    terminalShareModalOpen,
    terminalShareItem,
    openTerminalShareModal,
    closeTerminalShareModal,

    // File manager modal
    fileManagerModalOpen,
    fileManagerItem,
    openFileManagerModal,
    closeFileManagerModal,

    // Port forward modal
    portForwardModalOpen,
    portForwardItem,
    openPortForwardModal,
    closePortForwardModal,

    // Upgrade modal
    upgradeModalOpen,
    upgradeInfo,
    openUpgradeModal,
    closeUpgradeModal,

    // IP quality modal
    ipQualityModalOpen,
    ipQualityItem,
    openIpQualityModal,
    closeIpQualityModal,

    // Route test modal
    routeTestModalOpen,
    routeTestItem,
    openRouteTestModal,
    closeRouteTestModal,

    // NQ test modal
    nqTestModalOpen,
    nqTestItem,
    openNqTestModal,
    closeNqTestModal,

    // Port check modal
    portCheckModalOpen,
    portCheckItem,
    openPortCheckModal,
    closePortCheckModal,

    // Probe modal
    probeModalOpen,
    probeItem,
    openProbeModal,
    closeProbeModal,

    // Drawer
    drawerOpen,
    drawerItem,
    openDrawer,
    closeDrawer,

    // Log modal
    logModalOpen,
    logItem,
    logInitialTab,
    openLogModal,
    closeLogModal,

    // Purge report
    purgeReport,
    setPurgeReport,
    closePurgeReport,

    // Run Script modal
    scriptRunModalOpen,
    scriptRunItem,
    openScriptRunModal,
    closeScriptRunModal,

    // WARP modal
    warpModalOpen,
    warpItem,
    openWarpModal,
    closeWarpModal,

    // System settings modal
    systemSettingsModalOpen,
    systemSettingsTab,
    openSystemSettingsModal,
    closeSystemSettingsModal,
  };
}

export type DashboardModalsState = ReturnType<typeof useDashboardModals>;
