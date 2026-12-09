import React from 'react';
import { CloudflareConfig, Server, ServerWithStats, ThemePack } from '../types';
import { DashboardModalsState } from '../hooks/useDashboardModals';
import { LoginModal } from './LoginModal';
import { Theme } from '../utils/theme';

const ServerModal = React.lazy(() => import('./ServerModal').then((m) => ({ default: m.ServerModal })));
const DeployModal = React.lazy(() => import('./DeployModal').then((m) => ({ default: m.DeployModal })));
const QRCodeModal = React.lazy(() => import('./QRCodeModal').then((m) => ({ default: m.QRCodeModal })));
const XrayConfigModal = React.lazy(() => import('./XrayConfigModal').then((m) => ({ default: m.XrayConfigModal })));
const SingBoxConfigModal = React.lazy(() =>
  import('./SingBoxConfigModal').then((m) => ({ default: m.SingBoxConfigModal }))
);
const IPQualityModal = React.lazy(() => import('./IPQualityModal').then((m) => ({ default: m.IPQualityModal })));
const RouteTestModal = React.lazy(() => import('./RouteTestModal').then((m) => ({ default: m.RouteTestModal })));
const NQTestModal = React.lazy(() => import('./NQTestModal').then((m) => ({ default: m.NQTestModal })));
const PortCheckModal = React.lazy(() => import('./PortCheckModal').then((m) => ({ default: m.PortCheckModal })));
const XrayProbeModal = React.lazy(() => import('./XrayProbeModal').then((m) => ({ default: m.XrayProbeModal })));
const ServerDrawer = React.lazy(() => import('./ServerDrawer').then((m) => ({ default: m.ServerDrawer })));
const ServerLogModal = React.lazy(() => import('./ServerLogModal').then((m) => ({ default: m.ServerLogModal })));
const AgentUpgradeModal = React.lazy(() =>
  import('./AgentUpgradeModal').then((m) => ({ default: m.AgentUpgradeModal }))
);
const PurgeReportModal = React.lazy(() => import('./PurgeReportModal').then((m) => ({ default: m.PurgeReportModal })));
const TerminalShareModal = React.lazy(() =>
  import('./TerminalShareModal').then((m) => ({ default: m.TerminalShareModal }))
);
const RunScriptModal = React.lazy(() => import('./RunScriptModal').then((m) => ({ default: m.RunScriptModal })));
const WARPConfigModal = React.lazy(() => import('./WARPConfigModal').then((m) => ({ default: m.WARPConfigModal })));
const SystemSettingsModal = React.lazy(() =>
  import('./SystemSettingsModal').then((m) => ({ default: m.SystemSettingsModal }))
);
const TerminalModal = React.lazy(() => import('./TerminalModal').then((m) => ({ default: m.TerminalModal })));
const FileManagerModal = React.lazy(() =>
  import('./FileManagerModal').then((m) => ({ default: m.FileManagerModal }))
);
const PortForwardModal = React.lazy(() =>
  import('./PortForwardModal').then((m) => ({ default: m.PortForwardModal }))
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
        isOpen={isAuthenticated === false}
        onLoginSuccess={onLoginSuccess}
        initialError={loginError}
      />

      <React.Suspense fallback={null}>
        {/* Server Create & Edit */}
        {modals.serverModalOpen && (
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
        )}

        {/* Xray Quick Deploy */}
        {modals.deployModalOpen && (
          <DeployModal
            isOpen={modals.deployModalOpen}
            onClose={modals.closeDeployModal}
            onSuccess={fetchAllData}
            item={modals.deployingItem}
            cfConfig={cfConfig}
          />
        )}

        {/* Xray Server Config JSON Editor */}
        {modals.xrayConfigModalOpen &&
          (modals.xrayConfigItem?.node?.core === 'sing-box' ? (
            <SingBoxConfigModal
              isOpen={modals.xrayConfigModalOpen}
              onClose={modals.closeXrayConfigModal}
              onShowQR={modals.openCustomQR}
              item={modals.xrayConfigItem}
            />
          ) : (
            <XrayConfigModal
              isOpen={modals.xrayConfigModalOpen}
              onClose={modals.closeXrayConfigModal}
              onSuccess={fetchAllData}
              onShowQR={modals.openCustomQR}
              item={modals.xrayConfigItem}
            />
          ))}

        {/* Inbound & Link QR Code (mounted after config modals so it always layers above them) */}
        {modals.qrModalOpen && (
          <QRCodeModal
            isOpen={modals.qrModalOpen}
            onClose={modals.closeQrModal}
            item={null}
            customLink={modals.customQR?.link}
            customTitle={modals.customQR?.title}
          />
        )}

        {/* Web SSH Terminal */}
        {modals.terminalModalOpen && (
          <TerminalModal
            isOpen={modals.terminalModalOpen}
            onClose={modals.closeTerminalModal}
            item={modals.terminalItem}
            servers={servers}
          />
        )}

        {/* Terminal Share Modal (for AI diagnosis) */}
        {modals.terminalShareModalOpen && (
          <TerminalShareModal
            isOpen={modals.terminalShareModalOpen}
            onClose={modals.closeTerminalShareModal}
            item={modals.terminalShareItem}
          />
        )}

        {/* Remote File Manager */}
        {modals.fileManagerModalOpen && (
          <FileManagerModal
            isOpen={modals.fileManagerModalOpen}
            onClose={modals.closeFileManagerModal}
            item={getFreshServer(modals.fileManagerItem)}
            onUpgradeAgent={onUpgradeAgent}
          />
        )}

        {/* Ephemeral Port Forward */}
        {modals.portForwardModalOpen && (
          <PortForwardModal
            isOpen={modals.portForwardModalOpen}
            onClose={modals.closePortForwardModal}
            item={getFreshServer(modals.portForwardItem)}
            onUpgradeAgent={onUpgradeAgent}
            privacyMode={privacyMode}
          />
        )}

        {/* IP Quality Radar */}
        {modals.ipQualityModalOpen && (
          <IPQualityModal
            isOpen={modals.ipQualityModalOpen}
            onClose={modals.closeIpQualityModal}
            serverItem={modals.ipQualityItem}
          />
        )}

        {/* China Return Route Detection */}
        {modals.routeTestModalOpen && (
          <RouteTestModal
            isOpen={modals.routeTestModalOpen}
            onClose={modals.closeRouteTestModal}
            serverItem={modals.routeTestItem}
          />
        )}

        {/* NodeQuality (NQ) Comprehensive Benchmark */}
        {modals.nqTestModalOpen && (
          <NQTestModal
            isOpen={modals.nqTestModalOpen}
            onClose={modals.closeNqTestModal}
            serverItem={modals.nqTestItem}
          />
        )}

        {/* TCP Port Connectivity Check */}
        {modals.portCheckModalOpen && (
          <PortCheckModal
            isOpen={modals.portCheckModalOpen}
            onClose={modals.closePortCheckModal}
            serverItem={modals.portCheckItem}
          />
        )}

        {/* Realtime Xray Inbound Probe */}
        {modals.probeModalOpen && (
          <XrayProbeModal
            isOpen={modals.probeModalOpen}
            onClose={modals.closeProbeModal}
            serverItem={getFreshServer(modals.probeItem)}
          />
        )}

        {/* Agent Upgrade / Overwrite Modal */}
        {modals.upgradeModalOpen && (
          <AgentUpgradeModal
            isOpen={modals.upgradeModalOpen}
            onClose={modals.closeUpgradeModal}
            upgradeInfo={modals.upgradeInfo}
          />
        )}

        {/* Dual-Sided Host Purge Report */}
        {Boolean(modals.purgeReport) && (
          <PurgeReportModal
            report={modals.purgeReport}
            onClose={modals.closePurgeReport}
          />
        )}

        {/* Node Extensions & Operations Drawer */}
        {modals.drawerOpen && (
          <ServerDrawer
            isOpen={modals.drawerOpen}
            onClose={modals.closeDrawer}
            item={getFreshServer(modals.drawerItem)}
            onRefresh={fetchAllData}
            onCheckIPQuality={modals.openIpQualityModal}
            onRunNQTest={modals.openNqTestModal}
            onTestRoute={modals.openRouteTestModal}
            onCheckPortConnectivity={modals.openPortCheckModal}
            onProbeXray={modals.openProbeModal}
            onDeploy={modals.openDeployModal}
            onManageXrayConfig={modals.openXrayConfigModal}
            onToggleXray={onToggleXray}
            onUninstallXray={onUninstallXray}
            onUpgradeAgent={onUpgradeAgent}
            onOpenLogs={modals.openLogModal}
            onOpenTerminal={modals.openTerminalModal}
            onOpenTerminalShare={modals.openTerminalShareModal}
            onOpenFileManager={modals.openFileManagerModal}
            onOpenPortForward={modals.openPortForwardModal}
            onOpenWARP={modals.openWarpModal}
            onEdit={modals.openServerModal}
            onDelete={onDeleteServer}
            isDeleting={purgingId === modals.drawerItem?.server.id}
            privacyMode={privacyMode}
          />
        )}

        {/* Node Runtime Logs Modal */}
        {modals.logModalOpen && (
          <ServerLogModal
            isOpen={modals.logModalOpen}
            onClose={modals.closeLogModal}
            item={getFreshServer(modals.logItem)}
            initialTab={modals.logInitialTab}
          />
        )}

        {/* Run Script from Library on Server */}
        {modals.scriptRunModalOpen && (
          <RunScriptModal
            isOpen={modals.scriptRunModalOpen}
            onClose={modals.closeScriptRunModal}
            servers={servers}
            initialServer={getFreshServer(modals.scriptRunItem)}
          />
        )}

        {/* Node-level WARP Split-Routing Config */}
        {modals.warpModalOpen && (
          <WARPConfigModal
            isOpen={modals.warpModalOpen}
            onClose={modals.closeWarpModal}
            onSuccess={fetchAllData}
            item={getFreshServer(modals.warpItem)}
          />
        )}

        {/* System Settings (Cloudflare / Notifications / Ping / MCP / Public Status / 2FA / OIDC / Themes) */}
        {modals.systemSettingsModalOpen && (
          <SystemSettingsModal
            isOpen={modals.systemSettingsModalOpen}
            onClose={modals.closeSystemSettingsModal}
            initialTab={modals.systemSettingsTab}
            theme={theme}
            onThemeChange={onThemeChange || (() => {})}
            onThemePackApplied={onThemePackApplied}
            cfConfig={cfConfig}
            onCfConfigSuccess={setCfConfig}
            servers={servers}
          />
        )}
      </React.Suspense>
    </>
  );
};
