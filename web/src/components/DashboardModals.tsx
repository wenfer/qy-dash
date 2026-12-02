import { SingBoxConfigModal } from './SingBoxConfigModal';
import React from 'react';
import { Server, ServerWithStats, CloudflareConfig } from '../types';
import { DashboardModalsState } from '../hooks/useDashboardModals';
import { ServerModal } from './ServerModal';
import { DeployModal } from './DeployModal';
import { QRCodeModal } from './QRCodeModal';
import { CloudflareModal } from './CloudflareModal';
import { NotificationModal } from './NotificationModal';
import { LoginModal } from './LoginModal';
import { XrayConfigModal } from './XrayConfigModal';
import { IPQualityModal } from './IPQualityModal';
import { RouteTestModal } from './RouteTestModal';
import { PortCheckModal } from './PortCheckModal';
import { XrayProbeModal } from './XrayProbeModal';
import { ServerDrawer } from './ServerDrawer';
import { ServerLogModal } from './ServerLogModal';
import { AgentUpgradeModal } from './AgentUpgradeModal';
import { PurgeReportModal } from './PurgeReportModal';
import { PluginMarketModal } from './PluginMarketModal';
import { TerminalShareModal } from './TerminalShareModal';
import { RunScriptModal } from './RunScriptModal';
import { PingTasksModal } from './PingTasksModal';
import { SystemSettingsModal } from './SystemSettingsModal';
import { Theme } from '../utils/theme';
import { ThemePack } from '../types';

const TerminalModal = React.lazy(() =>
  import('./TerminalModal').then((m) => ({ default: m.TerminalModal }))
);

interface DashboardModalsProps {
  modals: DashboardModalsState;
  servers: ServerWithStats[];
  cfConfig: CloudflareConfig | null;
  setCfConfig: (cfg: CloudflareConfig) => void;
  fetchAllData: () => void;
  onServerUpdated?: (updatedServer: Server) => void;
  isAuthenticated: boolean | null;
  onLoginSuccess: (user: string) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUninstallXray: (item: ServerWithStats) => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onDeleteServer: (item: ServerWithStats) => void;
  purgingId: string | null;
  privacyMode?: boolean;
  theme?: Theme;
  onThemeChange?: (t: Theme) => void;
  onThemePackApplied?: (pack: ThemePack | null) => void;
  loginModalOpen?: boolean;
  onCloseLoginModal?: () => void;
  loginError?: string | null;
}

export const DashboardModals: React.FC<DashboardModalsProps> = ({
  modals,
  servers,
  cfConfig,
  setCfConfig,
  fetchAllData,
  onServerUpdated,
  isAuthenticated,
  onLoginSuccess,
  onToggleXray,
  onUninstallXray,
  onUpgradeAgent,
  onDeleteServer,
  purgingId,
  privacyMode = false,
  theme = 'light',
  onThemeChange,
  onThemePackApplied,
  loginModalOpen,
  onCloseLoginModal,
  loginError,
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
        isOpen={loginModalOpen !== undefined ? loginModalOpen : isAuthenticated === false}
        onLoginSuccess={onLoginSuccess}
        onCancel={onCloseLoginModal}
        initialError={loginError}
      />

      {/* Server Create & Edit */}
      <ServerModal
        isOpen={modals.serverModalOpen}
        onClose={modals.closeServerModal}
        onSuccess={(updatedServer) => {
          if (updatedServer) {
            onServerUpdated?.(updatedServer);
            modals.updateServerItem(updatedServer);
          }
          fetchAllData();
        }}
        initialServer={modals.editingServer?.server ?? null}
      />

      {/* Xray Quick Deploy */}
      <DeployModal
        isOpen={modals.deployModalOpen}
        onClose={modals.closeDeployModal}
        onSuccess={fetchAllData}
        item={modals.deployingItem}
        cfConfig={cfConfig}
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
      {modals.xrayConfigItem?.node?.core === 'sing-box' ? <SingBoxConfigModal isOpen={modals.xrayConfigModalOpen} onClose={modals.closeXrayConfigModal} item={modals.xrayConfigItem} /> : <XrayConfigModal
        isOpen={modals.xrayConfigModalOpen}
        onClose={modals.closeXrayConfigModal}
        onSuccess={fetchAllData}
        onShowQR={modals.openCustomQR}
        item={modals.xrayConfigItem}
      />}

      {/* Cloudflare DDNS & Global Settings */}
      <CloudflareModal
        isOpen={modals.cfModalOpen}
        onClose={modals.closeCfModal}
        onSuccess={setCfConfig}
        initialConfig={cfConfig}
      />

      {/* Alert Notifications Settings */}
      <NotificationModal
        isOpen={modals.notificationModalOpen}
        onClose={modals.closeNotificationModal}
      />

      {/* Web SSH Terminal */}
      {modals.terminalModalOpen && (
        <React.Suspense fallback={null}>
          <TerminalModal
            isOpen={modals.terminalModalOpen}
            onClose={modals.closeTerminalModal}
            item={modals.terminalItem}
            servers={servers}
          />
        </React.Suspense>
      )}

      {/* Terminal Share Modal (for AI diagnosis) */}
      {modals.terminalShareModalOpen && (
        <TerminalShareModal
          isOpen={modals.terminalShareModalOpen}
          onClose={modals.closeTerminalShareModal}
          item={modals.terminalShareItem}
        />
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

      {/* Realtime Xray Inbound Probe */}
      <XrayProbeModal
        isOpen={modals.probeModalOpen}
        onClose={modals.closeProbeModal}
        serverItem={getFreshServer(modals.probeItem)}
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
        onCheckIPQuality={modals.openIpQualityModal}
        onTestRoute={modals.openRouteTestModal}
        onCheckPortConnectivity={modals.openPortCheckModal}
        onProbeXray={modals.openProbeModal}
        onDeploy={modals.openDeployModal}
        onManageXrayConfig={modals.openXrayConfigModal}
        onToggleXray={onToggleXray}
        onUninstallXray={onUninstallXray}
        onUpgradeAgent={onUpgradeAgent}
        onOpenLogs={modals.openLogModal}
        onOpenTerminalShare={modals.openTerminalShareModal}
        onOpenScriptRun={modals.openScriptRunModal}
        onEdit={modals.openServerModal}
        onDelete={onDeleteServer}
        isDeleting={purgingId === modals.drawerItem?.server.id}
        privacyMode={privacyMode}
      />

      {/* Node Runtime Logs Modal */}
      <ServerLogModal
        isOpen={modals.logModalOpen}
        onClose={modals.closeLogModal}
        item={getFreshServer(modals.logItem)}
        initialTab={modals.logInitialTab}
      />

      {/* Plugin Center & Extension Market Modal */}
      <PluginMarketModal
        isOpen={modals.pluginMarketModalOpen}
        onClose={modals.closePluginMarketModal}
        onPluginsChanged={fetchAllData}
      />

      {/* Run Script from Library on Server */}
      <RunScriptModal
        isOpen={modals.scriptRunModalOpen}
        onClose={modals.closeScriptRunModal}
        servers={servers}
        initialServer={getFreshServer(modals.scriptRunItem)}
      />

      {/* Scheduled Ping Probe Tasks */}
      <PingTasksModal
        isOpen={modals.pingTasksModalOpen}
        onClose={modals.closePingTasksModal}
        servers={servers}
      />

      {/* System Settings: Public Status / 2FA / OIDC / Themes & i18n */}
      <SystemSettingsModal
        isOpen={modals.systemSettingsModalOpen}
        onClose={modals.closeSystemSettingsModal}
        theme={theme}
        onThemeChange={onThemeChange || (() => {})}
        onThemePackApplied={onThemePackApplied}
        onOpenPingTasks={() => {
          modals.closeSystemSettingsModal();
          modals.openPingTasksModal();
        }}
      />
    </>
  );
};
