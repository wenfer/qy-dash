import { useState, useCallback } from 'react';
import { ServerWithStats } from '../types';
import { UpgradeInfo } from '../components/AgentUpgradeModal';
import { PurgeReportData } from '../components/PurgeReportModal';

export type LogTab = 'xray' | 'deploy' | 'agent' | 'system';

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

  // Xray node modify modal
  const [modifyModalOpen, setModifyModalOpen] = useState(false);
  const [modifyItem, setModifyItem] = useState<ServerWithStats | null>(null);

  const openModifyModal = useCallback((item: ServerWithStats) => {
    setModifyItem(item);
    setModifyModalOpen(true);
  }, []);

  const closeModifyModal = useCallback(() => {
    setModifyModalOpen(false);
    setModifyItem(null);
  }, []);

  // QR code modal
  const [qrModalOpen, setQrModalOpen] = useState(false);
  const [qrItem, setQrItem] = useState<ServerWithStats | null>(null);
  const [customQR, setCustomQR] = useState<{ link: string; title: string } | null>(null);

  const openQrModal = useCallback((item: ServerWithStats) => {
    setQrItem(item);
    setCustomQR(null);
    setQrModalOpen(true);
  }, []);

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

  // Cloudflare settings modal
  const [cfModalOpen, setCfModalOpen] = useState(false);
  const openCfModal = useCallback(() => setCfModalOpen(true), []);
  const closeCfModal = useCallback(() => setCfModalOpen(false), []);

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

  // Subscription modal
  const [subscriptionModalOpen, setSubscriptionModalOpen] = useState(false);
  const [subscriptionInitialTab, setSubscriptionInitialTab] = useState<'nodes' | 'sources' | 'rules' | 'profiles' | 'outputs'>('nodes');
  const openSubscriptionModal = useCallback((tab?: 'nodes' | 'sources' | 'rules' | 'profiles' | 'outputs') => {
    if (tab) {
      setSubscriptionInitialTab(tab);
    }
    setSubscriptionModalOpen(true);
  }, []);
  const closeSubscriptionModal = useCallback(() => setSubscriptionModalOpen(false), []);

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

  return {
    // Server modal
    serverModalOpen,
    editingServer,
    openServerModal,
    closeServerModal,

    // Deploy modal
    deployModalOpen,
    deployingItem,
    openDeployModal,
    closeDeployModal,

    // Modify modal
    modifyModalOpen,
    modifyItem,
    openModifyModal,
    closeModifyModal,

    // QR modal
    qrModalOpen,
    qrItem,
    customQR,
    openQrModal,
    openCustomQR,
    closeQrModal,

    // Xray config modal
    xrayConfigModalOpen,
    xrayConfigItem,
    openXrayConfigModal,
    closeXrayConfigModal,

    // Cloudflare modal
    cfModalOpen,
    openCfModal,
    closeCfModal,

    // Terminal modal
    terminalModalOpen,
    terminalItem,
    openTerminalModal,
    closeTerminalModal,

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

    // Port check modal
    portCheckModalOpen,
    portCheckItem,
    openPortCheckModal,
    closePortCheckModal,

    // Subscription modal
    subscriptionModalOpen,
    subscriptionInitialTab,
    openSubscriptionModal,
    closeSubscriptionModal,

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
  };
}

export type DashboardModalsState = ReturnType<typeof useDashboardModals>;
