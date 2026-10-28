import React from 'react';
import { ServerWithStats, CloudflareConfig } from '../types';
import { DashboardModalsState } from '../hooks/useDashboardModals';
import { ServerModal } from './ServerModal';
import { DeployModal } from './DeployModal';
import { XrayModifyModal } from './XrayModifyModal';
import { QRCodeModal } from './QRCodeModal';
import { CloudflareModal } from './CloudflareModal';
import { LoginModal } from './LoginModal';
import { XrayConfigModal } from './XrayConfigModal';
import { IPQualityModal } from './IPQualityModal';
import { RouteTestModal } from './RouteTestModal';
import { PortCheckModal } from './PortCheckModal';
import { SubscriptionModal } from './SubscriptionModal';
import { XrayProbeModal } from './XrayProbeModal';
import { ServerDrawer } from './ServerDrawer';
import { ServerLogModal } from './ServerLogModal';
import { AgentUpgradeModal } from './AgentUpgradeModal';
import { PurgeReportModal } from './PurgeReportModal';

const TerminalModal = React.lazy(() =>
  import('./TerminalModal').then((m) => ({ default: m.TerminalModal }))
);

interface DashboardModalsProps {
  modals: DashboardModalsState;
  servers: ServerWithStats[];
  cfConfig: CloudflareConfig | null;
  setCfConfig: (cfg: CloudflareConfig) => void;
  fetchAllData: () => void;
  isAuthenticated: boolean | null;
  onLoginSuccess: (user: string) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUninstallXray: (item: ServerWithStats) => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onDeleteServer: (item: ServerWithStats) => void;
}

export const DashboardModals: React.FC<DashboardModalsProps> = ({
  modals,
  servers,
  cfConfig,
  setCfConfig,
  fetchAllData,
  isAuthenticated,
  onLoginSuccess,
  onToggleXray,
  onUninstallXray,
  onUpgradeAgent,
  onDeleteServer,
}) => {
  // Find fresh server reference for modals that need live status
  const getFreshServer = (item: ServerWithStats | null) => {
    if (!item) return null;
    return servers.find((s) => s.server.id === item.server.id) || item;
  };

  return (
    <>
      {/* Login Authentication */}
      <LoginModal
        isOpen={isAuthenticated === false}
        onLoginSuccess={onLoginSuccess}
      />

      {/* Server Create & Edit */}
      <ServerModal
        isOpen={modals.serverModalOpen}
        onClose={modals.closeServerModal}
        onSuccess={fetchAllData}
        initialServer={modals.editingServer ? modals.editingServer.server : null}
      />

      {/* Xray Quick Deploy */}
      <DeployModal
        isOpen={modals.deployModalOpen}
        onClose={modals.closeDeployModal}
        onSuccess={fetchAllData}
        item={modals.deployingItem}
        cfConfig={cfConfig}
        onOpenLogs={modals.openLogModal}
      />

      {/* Node Inbound Modify */}
      <XrayModifyModal
        isOpen={modals.modifyModalOpen}
        onClose={modals.closeModifyModal}
        onSuccess={fetchAllData}
        item={getFreshServer(modals.modifyItem)}
        onShowQR={modals.openCustomQR}
      />

      {/* Inbound & Link QR Code */}
      <QRCodeModal
        isOpen={modals.qrModalOpen}
        onClose={modals.closeQrModal}
        item={modals.qrItem}
        customLink={modals.customQR?.link}
        customTitle={modals.customQR?.title}
      />

      {/* Xray Server Config JSON Editor */}
      <XrayConfigModal
        isOpen={modals.xrayConfigModalOpen}
        onClose={modals.closeXrayConfigModal}
        onSuccess={fetchAllData}
        onShowQR={modals.openCustomQR}
        onProbeXray={modals.openProbeModal}
        onModifyXray={modals.openModifyModal}
        item={modals.xrayConfigItem}
      />

      {/* Cloudflare DDNS & Global Settings */}
      <CloudflareModal
        isOpen={modals.cfModalOpen}
        onClose={modals.closeCfModal}
        onSuccess={setCfConfig}
        initialConfig={cfConfig}
      />

      {/* Web SSH Terminal */}
      {modals.terminalModalOpen && (
        <React.Suspense fallback={null}>
          <TerminalModal
            isOpen={modals.terminalModalOpen}
            onClose={modals.closeTerminalModal}
            item={modals.terminalItem}
          />
        </React.Suspense>
      )}

      {/* IP Quality Radar */}
      <IPQualityModal
        isOpen={modals.ipQualityModalOpen}
        onClose={modals.closeIpQualityModal}
        serverItem={modals.ipQualityItem}
      />

      {/* China Return Route Detection */}
      <RouteTestModal
        isOpen={modals.routeTestModalOpen}
        onClose={modals.closeRouteTestModal}
        serverItem={modals.routeTestItem}
      />

      {/* TCP Port Connectivity Check */}
      <PortCheckModal
        isOpen={modals.portCheckModalOpen}
        onClose={modals.closePortCheckModal}
        serverItem={modals.portCheckItem}
      />

      {/* Unified Subscription Management */}
      <SubscriptionModal
        isOpen={modals.subscriptionModalOpen}
        initialTab={modals.subscriptionInitialTab}
        onClose={modals.closeSubscriptionModal}
        servers={servers}
      />

      {/* Realtime Xray Inbound Probe */}
      <XrayProbeModal
        isOpen={modals.probeModalOpen}
        onClose={modals.closeProbeModal}
        serverItem={getFreshServer(modals.probeItem)}
        onOpenLogs={modals.openLogModal}
        onManageXrayConfig={modals.openXrayConfigModal}
        onCheckPortConnectivity={modals.openPortCheckModal}
      />

      {/* Agent Upgrade / Overwrite Modal */}
      <AgentUpgradeModal
        isOpen={modals.upgradeModalOpen}
        onClose={modals.closeUpgradeModal}
        upgradeInfo={modals.upgradeInfo}
      />

      {/* Dual-Sided Host Purge Report */}
      <PurgeReportModal
        report={modals.purgeReport}
        onClose={modals.closePurgeReport}
      />

      {/* Node Extensions & Operations Drawer */}
      <ServerDrawer
        isOpen={modals.drawerOpen}
        onClose={modals.closeDrawer}
        item={getFreshServer(modals.drawerItem)}
        onRefresh={fetchAllData}
        onOpenTTY={modals.openTerminalModal}
        onCheckIPQuality={modals.openIpQualityModal}
        onTestRoute={modals.openRouteTestModal}
        onCheckPortConnectivity={modals.openPortCheckModal}
        onProbeXray={modals.openProbeModal}
        onDeploy={modals.openDeployModal}
        onModifyXray={modals.openModifyModal}
        onShowQR={modals.openQrModal}
        onManageXrayConfig={modals.openXrayConfigModal}
        onToggleXray={onToggleXray}
        onUninstallXray={onUninstallXray}
        onUpgradeAgent={onUpgradeAgent}
        onOpenLogs={modals.openLogModal}
        onEdit={modals.openServerModal}
        onDelete={onDeleteServer}
      />

      {/* Node Service & Deployment Logs Modal */}
      <ServerLogModal
        isOpen={modals.logModalOpen}
        onClose={modals.closeLogModal}
        item={getFreshServer(modals.logItem)}
        initialTab={modals.logInitialTab}
      />
    </>
  );
};
