import React, { useEffect } from 'react';
import { ServerWithStats } from '../types';
import {
  X,
  SquareTerminal,
  Globe,
  Activity,
  ShieldCheck,
  ShieldAlert,
  Play,
  Pause,
  RotateCw,
  FileCode,
  QrCode,
  Settings,
  Trash2,
  ArrowUpCircle,
  Edit2,
  HardDrive,
  FileText,
  Zap,
  SlidersHorizontal,
  WifiOff,
  Loader2,
  Power,
  AlertTriangle,
  GitFork,
  Store,
  Calendar,
} from 'lucide-react';
import { formatBytes, formatUptime, isServerOnline, getLastReportInfo, formatNodeName, formatOS, formatArch } from '../utils/format';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import { cleanServerDisk, getServerLocationShield, setServerLocationShield, LocationShieldStatus, controlServerPower, getServerRouteTest } from '../utils/api';
import { formatPrice, getRenewalInfo, BILLING_CYCLES } from '../utils/billing';

interface ServerDrawerProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  onRefresh?: () => void;
  onOpenTTY: (item: ServerWithStats) => void;
  onCheckIPQuality?: (item: ServerWithStats) => void;
  onTestRoute?: (item: ServerWithStats) => void;
  onCheckPortConnectivity?: (item: ServerWithStats) => void;
  onProbeXray?: (item: ServerWithStats) => void;
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'deploy' | 'agent' | 'system') => void;
  onDeploy: (item: ServerWithStats) => void;
  onModifyXray?: (item: ServerWithStats) => void;
  onShowQR: (item: ServerWithStats) => void;
  onManageXrayConfig: (item: ServerWithStats) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUninstallXray: (item: ServerWithStats) => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onEdit: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
}

export const ServerDrawer: React.FC<ServerDrawerProps> = ({
  isOpen,
  onClose,
  item,
  onRefresh,
  onOpenTTY,
  onCheckIPQuality,
  onTestRoute,
  onCheckPortConnectivity,
  onProbeXray,
  onOpenLogs,
  onDeploy,
  onModifyXray,
  onShowQR,
  onManageXrayConfig,
  onToggleXray,
  onUninstallXray,
  onUpgradeAgent,
  onEdit,
  onDelete,
}) => {
  const [cleaningDisk, setCleaningDisk] = React.useState(false);
  const [cleanFeedback, setCleanFeedback] = React.useState<{ text: string; isError?: boolean } | null>(null);
  const [shieldStatus, setShieldStatus] = React.useState<LocationShieldStatus | null>(null);
  const [shieldLoading, setShieldLoading] = React.useState(false);
  const [shieldFeedback, setShieldFeedback] = React.useState<{ text: string; isError?: boolean } | null>(null);
  const [powerLoading, setPowerLoading] = React.useState<'reboot' | 'shutdown' | null>(null);
  const [powerFeedback, setPowerFeedback] = React.useState<{ text: string; isError?: boolean } | null>(null);
  const [powerConfirmAction, setPowerConfirmAction] = React.useState<'reboot' | 'shutdown' | null>(null);
  const [routeSummary, setRouteSummary] = React.useState<string | null>(null);

  useEffect(() => {
    if (isOpen && item?.server.id) {
      getServerLocationShield(item.server.id)
        .then(setShieldStatus)
        .catch(() => setShieldStatus(null));

      getServerRouteTest(item.server.id)
        .then((res: any) => {
          if (res && res.overall_summary) {
            setRouteSummary(res.overall_summary);
          } else {
            setRouteSummary(null);
          }
        })
        .catch(() => setRouteSummary(null));
    } else {
      setShieldStatus(null);
      setShieldFeedback(null);
      setPowerFeedback(null);
      setPowerConfirmAction(null);
      setRouteSummary(null);
    }
  }, [isOpen, item?.server.id]);

  // Close drawer on Escape
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && isOpen) {
        onClose();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [isOpen, onClose]);

  if (!isOpen || !item) return null;

  const { server: s, node, stats } = item;
  const isOnline = isServerOnline(s, stats);
  const lastReport = getLastReportInfo(s, stats);
  const canUpgrade = isAgentUpgradable(APP_VERSION, stats?.agent_version);

  const handleCleanDisk = async () => {
    if (!item || cleaningDisk) return;
    setCleaningDisk(true);
    setCleanFeedback(null);
    try {
      const res = await cleanServerDisk(item.server.id);
      setCleanFeedback({
        text: `清理成功！释放 ${res.freed_human} 空间，当前磁盘占用 ${res.disk_percent.toFixed(1)}%`,
        isError: false,
      });
      onRefresh?.();
      setTimeout(() => setCleanFeedback(null), 6000);
    } catch (err: any) {
      setCleanFeedback({
        text: err.message || '清理失败',
        isError: true,
      });
      setTimeout(() => setCleanFeedback(null), 6000);
    } finally {
      setCleaningDisk(false);
    }
  };

  const handleToggleShield = async () => {
    if (!item?.server.id || shieldLoading) return;
    const targetAction = shieldStatus?.enabled ? 'disable' : 'enable';
    setShieldLoading(true);
    setShieldFeedback(null);
    try {
      const res = await setServerLocationShield(item.server.id, targetAction);
      setShieldStatus(res);
      setShieldFeedback({ text: res.message });
      setTimeout(() => setShieldFeedback(null), 5000);
    } catch (err: any) {
      setShieldFeedback({ text: err.message || '配置防送中定位熔断失败', isError: true });
      setTimeout(() => setShieldFeedback(null), 6000);
    } finally {
      setShieldLoading(false);
    }
  };

  const handleExecutePower = async (action: 'reboot' | 'shutdown') => {
    if (!item?.server.id || powerLoading) return;
    setPowerLoading(action);
    setPowerFeedback(null);
    setPowerConfirmAction(null);
    try {
      const res = await controlServerPower(item.server.id, action);
      setPowerFeedback({
        text: res.message || (action === 'reboot' ? '重启指令已发送，主机正在重启...' : '关机指令已发送，主机正在关闭...'),
        isError: false,
      });
      onRefresh?.();
      setTimeout(() => setPowerFeedback(null), 8000);
    } catch (err: any) {
      setPowerFeedback({
        text: err.message || (action === 'reboot' ? '重启指令发送失败' : '关机指令发送失败'),
        isError: true,
      });
      setTimeout(() => setPowerFeedback(null), 8000);
    } finally {
      setPowerLoading(null);
    }
  };

  return (
    <div className="fixed inset-0 z-50 overflow-hidden">
      {/* Backdrop */}
      <div
        className="fixed inset-0 bg-slate-950/60 dark:bg-slate-950/75 transition-opacity"
        onClick={onClose}
      />

      <div className="fixed inset-y-0 right-0 max-w-full flex pl-10">
        <div className="w-screen max-w-md bg-white dark:bg-slate-900 border-l border-slate-200 dark:border-slate-800 flex flex-col justify-between shadow-lg animate-in slide-in-from-right duration-200">
          {/* Drawer Header */}
          <div className="p-5 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex items-start justify-between">
            <div className="min-w-0 pr-3">
              <div className="flex items-center space-x-2.5">
                <span
                  className={`w-2.5 h-2.5 rounded-full shrink-0 ${
                    isOnline ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-rose-500'
                  }`}
                />
                <h2 className="text-xl font-semibold text-slate-900 dark:text-white tracking-tight truncate" title={s.name}>
                  {s.name}
                </h2>
                <span
                  className={`text-[10px] font-semibold px-2 py-0.5 rounded border inline-flex items-center gap-1 ${
                    isOnline
                      ? 'bg-emerald-50 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-emerald-200 dark:border-slate-700'
                      : 'bg-rose-50 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border-rose-200 dark:border-rose-800/80'
                  }`}
                >
                  {!isOnline && <WifiOff size={10} />}
                  <span>{isOnline ? '在线' : '离线'}</span>
                </span>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 font-mono truncate flex items-center gap-1.5">
                <span>{s.host}</span>
                <span>&bull;</span>
                <span title={stats?.os || 'Linux'}>{formatOS(stats?.os)}{stats?.arch ? ` (${formatArch(stats.arch)})` : ''}</span>
                <span>&bull;</span>
                <span title={`完整时间: ${lastReport.full}`}>最后上报: {lastReport.relative}</span>
              </p>
            </div>
            <button
              onClick={onClose}
              className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer shrink-0"
              title="关闭抽屉 (Esc)"
            >
              <X size={18} />
            </button>
          </div>

          {/* Drawer Content Body */}
          <div className="flex-1 overflow-y-auto p-5 space-y-5">
            {/* VPS 商家与账单续费 */}
            <div className="p-3.5 rounded-lg bg-slate-50/80 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 space-y-3">
              <div className="flex items-center justify-between pb-2 border-b border-slate-200/80 dark:border-slate-800/60">
                <div className="flex items-center space-x-2">
                  <Store size={15} className="text-sky-500 dark:text-sky-400 shrink-0" />
                  <span className="text-xs font-semibold text-slate-800 dark:text-white">
                    VPS 商家与续费账单
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onEdit(item);
                  }}
                  className="text-[11px] text-sky-600 dark:text-sky-400 hover:underline flex items-center gap-1 cursor-pointer font-medium"
                >
                  <Edit2 size={11} />
                  <span>编辑账单</span>
                </button>
              </div>

              {/* 商家与资费网格 */}
              <div className="grid grid-cols-2 gap-2 text-xs">
                <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800">
                  <div className="text-[10px] text-slate-500 dark:text-slate-400">服务商 / 商家</div>
                  <div className="font-medium text-slate-900 dark:text-slate-100 mt-0.5 truncate" title={s.provider}>
                    {s.provider || '未注明'}
                  </div>
                </div>

                <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800">
                  <div className="text-[10px] text-slate-500 dark:text-slate-400">续费资费与周期</div>
                  <div className="font-mono font-medium text-slate-900 dark:text-slate-100 mt-0.5 truncate">
                    {formatPrice(s.billing_price, s.billing_currency, s.billing_cycle) || '未设置'}
                  </div>
                </div>

                <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800">
                  <div className="text-[10px] text-slate-500 dark:text-slate-400">计费起算日期</div>
                  <div className="font-mono text-slate-700 dark:text-slate-300 mt-0.5 truncate">
                    {s.billing_start_at ? s.billing_start_at.slice(0, 10) : '未设置'}
                  </div>
                </div>

                <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800">
                  <div className="text-[10px] text-slate-500 dark:text-slate-400">下次到期时间</div>
                  <div className="font-mono text-slate-700 dark:text-slate-300 mt-0.5 truncate">
                    {s.expires_at ? s.expires_at.slice(0, 10) : '未设置'}
                  </div>
                </div>
              </div>

              {/* 续费状态与提醒通知 */}
              {(() => {
                const renewal = getRenewalInfo(s.expires_at);
                if (!renewal.hasExpiry) return null;
                return (
                  <div
                    className={`p-2 rounded-lg border text-xs flex items-center justify-between ${
                      renewal.status === 'expired'
                        ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-800 dark:text-rose-300 border-rose-200 dark:border-rose-900/60'
                        : renewal.isWarning
                        ? 'bg-amber-50 dark:bg-amber-950/40 text-amber-800 dark:text-amber-300 border-amber-200 dark:border-amber-900/60'
                        : 'bg-emerald-50/70 dark:bg-emerald-950/30 text-emerald-800 dark:text-emerald-300 border-emerald-200 dark:border-emerald-900/40'
                    }`}
                  >
                    <div className="flex items-center space-x-1.5">
                      {renewal.isWarning ? (
                        <AlertTriangle size={13} className="shrink-0 text-amber-600 dark:text-amber-400 animate-pulse" />
                      ) : (
                        <Calendar size={13} className="shrink-0 text-emerald-600 dark:text-emerald-400" />
                      )}
                      <span>
                        {renewal.status === 'expired' && <strong>主机已逾期：</strong>}
                        {renewal.status === 'today' && <strong>今日到期提醒：</strong>}
                        {renewal.status === 'warning' && <strong>7天续费提醒生效中：</strong>}
                        {renewal.status === 'normal' && <span>续费状态正常：</span>}
                        {renewal.badgeText} ({renewal.dateFormatted})
                      </span>
                    </div>
                    {renewal.isWarning && (
                      <span className="text-[10px] font-semibold uppercase px-1.5 py-0.5 rounded bg-amber-200/60 dark:bg-amber-800/50">
                        待续费
                      </span>
                    )}
                  </div>
                );
              })()}
            </div>

            {/* 1. Network & System Diagnostic Tools */}
            <div>
              <div className="text-xs font-semibold text-slate-700 dark:text-slate-300 mb-2">
                网络与运维诊断
              </div>
              <div className="grid grid-cols-1 gap-2.5">
                {/* Web TTY Terminal */}
                <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between hover:border-slate-300 dark:hover:border-slate-700 transition">
                  <div className="flex items-center space-x-2.5">
                    <SquareTerminal size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                    <div className="text-xs font-medium text-slate-800 dark:text-white">Web 交互终端</div>
                  </div>
                  <button
                    onClick={() => {
                      onClose();
                      onOpenTTY(item);
                    }}
                    className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-sm"
                  >
                    打开终端
                  </button>
                </div>

                {/* IP Quality & Songzhong Probe */}
                {onCheckIPQuality && (
                  <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between hover:border-slate-300 dark:hover:border-slate-700 transition">
                    <div className="flex items-center space-x-2.5">
                      <Globe size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="text-xs font-medium text-slate-800 dark:text-white">IP 质量与送中检测</div>
                    </div>
                    <button
                      onClick={() => {
                        onClose();
                        onCheckIPQuality(item);
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-sm"
                    >
                      开始检测
                    </button>
                  </div>
                )}

                {/* Port Connectivity TCPing */}
                {onCheckPortConnectivity && (
                  <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between hover:border-slate-300 dark:hover:border-slate-700 transition">
                    <div className="flex items-center space-x-2.5">
                      <Activity size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="text-xs font-medium text-slate-800 dark:text-white">端口连通性检查 (TCPing)</div>
                    </div>
                    <button
                      onClick={() => {
                        onClose();
                        onCheckPortConnectivity(item);
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-sm"
                    >
                      开始检测
                    </button>
                  </div>
                )}

                {/* Xray Dual-Dimension Connectivity Probe */}
                {onProbeXray && node && (
                  <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between hover:border-slate-300 dark:hover:border-slate-700 transition">
                    <div className="flex items-center space-x-2.5">
                      <Zap size={16} className="text-sky-500 dark:text-sky-400 shrink-0" />
                      <div className="text-xs font-medium text-slate-800 dark:text-white">Xray 节点连通性测试</div>
                    </div>
                    <button
                      onClick={() => {
                        onClose();
                        onProbeXray(item);
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-sm"
                    >
                      开始测试
                    </button>
                  </div>
                )}

                {/* Server Logs Center */}
                {onOpenLogs && (
                  <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between hover:border-slate-300 dark:hover:border-slate-700 transition">
                    <div className="flex items-center space-x-2.5">
                      <FileText size={16} className="text-sky-500 dark:text-sky-400 shrink-0" />
                      <div className="text-xs font-medium text-slate-800 dark:text-white">节点日志</div>
                    </div>
                    <button
                      onClick={() => {
                        onClose();
                        onOpenLogs(item, node ? 'xray' : 'deploy');
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-sm"
                    >
                      查看日志
                    </button>
                  </div>
                )}

                {/* Disk Space Reclamation & Hygiene */}
                <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex flex-col space-y-2 hover:border-slate-300 dark:hover:border-slate-700 transition">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <HardDrive size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">磁盘空间清理</div>
                        <div className="text-[11px] text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          已用 {formatBytes(stats?.disk_used ?? 0)} / {formatBytes(stats?.disk_total ?? 0)} ({(stats?.disk_percent ?? 0).toFixed(1)}%) &bull; 自动守护已就绪
                        </div>
                      </div>
                    </div>
                    <button
                      disabled={cleaningDisk || !isOnline}
                      onClick={handleCleanDisk}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 disabled:opacity-50 flex items-center gap-1.5 shadow-sm"
                    >
                      {cleaningDisk ? (
                        <>
                          <Loader2 size={13} className="animate-spin text-sky-500 dark:text-sky-400" />
                          <span>清理中...</span>
                        </>
                      ) : (
                        <span>一键清理</span>
                      )}
                    </button>
                  </div>
                  {cleanFeedback && (
                    <div className={`text-[11px] px-2.5 py-1.5 rounded border ${
                      cleanFeedback.isError
                        ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-800/60'
                        : 'bg-emerald-50 dark:bg-emerald-950/40 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60'
                    }`}>
                      {cleanFeedback.text}
                    </div>
                  )}
                </div>

                {/* Anti-Songzhong Location Shield (iptables SNI mitigation) */}
                <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex flex-col space-y-2 hover:border-slate-300 dark:hover:border-slate-700 transition">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <ShieldAlert size={16} className={shieldStatus?.enabled ? 'text-emerald-500 dark:text-emerald-400 shrink-0' : 'text-slate-400 shrink-0'} />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white flex items-center space-x-1.5">
                          <span>防送中定位熔断</span>
                          {shieldStatus && (
                            <span className={`text-[10px] px-1.5 py-0.5 rounded border ${
                              shieldStatus.enabled 
                                ? 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60' 
                                : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                            }`}>
                              {shieldStatus.enabled ? '保护中' : '未开启'}
                            </span>
                          )}
                        </div>
                        <div className="text-[11px] text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          阻断客户端向 Google 定位接口回传 Wi-Fi/基站，防止 IP 送中
                        </div>
                      </div>
                    </div>
                    <button
                      disabled={shieldLoading || !isOnline}
                      onClick={handleToggleShield}
                      className={`px-2.5 py-1.5 rounded-md text-xs font-medium transition cursor-pointer shrink-0 disabled:opacity-50 flex items-center gap-1.5 shadow-sm ${
                        shieldStatus?.enabled
                          ? 'bg-rose-50 dark:bg-slate-800 hover:bg-rose-100 dark:hover:bg-slate-700 text-rose-700 dark:text-rose-300 border border-rose-200 dark:border-slate-700'
                          : 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-slate-700'
                      }`}
                    >
                      {shieldLoading ? (
                        <>
                          <Loader2 size={13} className="animate-spin text-slate-700 dark:text-white" />
                          <span>处理中...</span>
                        </>
                      ) : (
                        <span>{shieldStatus?.enabled ? '关闭熔断' : '开启熔断'}</span>
                      )}
                    </button>
                  </div>
                  {shieldFeedback && (
                    <div className={`text-[11px] px-2.5 py-1.5 rounded border ${
                      shieldFeedback.isError
                        ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-800/60'
                        : 'bg-emerald-50 dark:bg-emerald-950/40 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60'
                    }`}>
                      {shieldFeedback.text}
                    </div>
                  )}
                </div>

                {/* China Route Test (9929, 4837, CN2 GIA, CMIN2) */}
                <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex flex-col space-y-2 hover:border-slate-300 dark:hover:border-slate-700 transition">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <GitFork size={16} className="text-sky-500 dark:text-sky-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white flex items-center space-x-1.5">
                          <span>三网回程线路测试</span>
                          {routeSummary && (
                            <span className={`text-[10px] px-1.5 py-0.5 rounded border font-medium ${
                              routeSummary.includes('9929') || routeSummary.includes('CN2') || routeSummary.includes('CMIN2')
                                ? 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60'
                                : 'bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 border-sky-200 dark:border-sky-800/60'
                            }`}>
                              {routeSummary}
                            </span>
                          )}
                        </div>
                        <div className="text-[11px] text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          自动嗅探机器到电信、联通、移动的骨干线路（9929 / 4837 / CN2 等）
                        </div>
                      </div>
                    </div>
                    <button
                      onClick={() => onTestRoute?.(item)}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-sm flex items-center gap-1.5"
                    >
                      <span>{routeSummary ? '查看线路' : '测试线路'}</span>
                    </button>
                  </div>
                </div>
              </div>
            </div>

            {/* 2. Xray Service Section */}
            <div>
              <div className="text-xs font-semibold text-slate-700 dark:text-slate-300 mb-2 flex items-center justify-between">
                <span>Xray 节点服务</span>
                {node && (
                  <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded text-[10px] font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700">
                    <span
                      className={`w-1.5 h-1.5 rounded-full ${
                        node.is_running ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-slate-400 dark:bg-slate-500'
                      }`}
                    />
                    <span>{node.is_running ? '服务运行中' : '服务已停止'}</span>
                  </span>
                )}
              </div>

              {node ? (
                <div className="bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-3">
                  {/* Service Meta Details */}
                  <div className="space-y-2 text-xs">
                    <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/70">
                      <div className="text-[10px] text-slate-500 dark:text-slate-400">节点名称</div>
                      <div className="font-mono text-emerald-600 dark:text-emerald-400 font-semibold mt-0.5 truncate" title={formatNodeName(s.country_code, s.name)}>
                        {formatNodeName(s.country_code, s.name)}
                      </div>
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                      <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/70">
                        <div className="text-[10px] text-slate-500 dark:text-slate-400">监听端口</div>
                        <div className="font-mono text-slate-800 dark:text-slate-200 font-semibold mt-0.5">
                          :{node.listen_port}
                        </div>
                      </div>
                      <div className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/70">
                        <div className="text-[10px] text-slate-500 dark:text-slate-400">协议与传输</div>
                        <div className="font-mono text-slate-800 dark:text-slate-200 font-semibold mt-0.5 truncate">
                          VLESS-Reality
                        </div>
                      </div>
                    </div>
                  </div>

                  {node.server_name && (
                    <div className="text-xs p-2 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/70">
                      <div className="text-[10px] text-slate-500 dark:text-slate-400">伪装域名 (Reality SNI)</div>
                      <div className="font-mono text-sky-600 dark:text-sky-400 truncate mt-0.5">
                        {node.server_name}
                      </div>
                    </div>
                  )}

                  {/* Actions Deck */}
                  <div className="pt-2 border-t border-slate-200/80 dark:border-slate-800/60 flex flex-wrap gap-2">
                    <button
                      type="button"
                      onClick={() => onToggleXray(item, node.is_running ? 'stop' : 'start')}
                      className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 shadow-sm ${
                        node.is_running
                          ? 'text-slate-700 dark:text-slate-200 hover:text-rose-600 dark:hover:text-rose-400'
                          : 'text-slate-700 dark:text-slate-200 hover:text-emerald-600 dark:hover:text-emerald-400'
                      }`}
                    >
                      {node.is_running ? (
                        <>
                          <Pause size={12} />
                          <span>停止服务</span>
                        </>
                      ) : (
                        <>
                          <Play size={12} />
                          <span>启动服务</span>
                        </>
                      )}
                    </button>

                    <button
                      type="button"
                      onClick={() => onToggleXray(item, 'restart')}
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                      title="重启 Xray 服务"
                    >
                      <RotateCw size={12} />
                      <span>重启服务</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onManageXrayConfig(item);
                      }}
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                    >
                      <FileCode size={12} />
                      <span>查看配置</span>
                    </button>

                    {onProbeXray && (
                      <button
                        type="button"
                        onClick={() => {
                          onClose();
                          onProbeXray(item);
                        }}
                        className="px-3 py-1.5 rounded-md bg-sky-50 dark:bg-sky-950/50 hover:bg-sky-100 dark:hover:bg-sky-900/60 border border-sky-200 dark:border-sky-800/50 text-xs font-medium text-sky-700 dark:text-sky-300 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                        title="测试 VLESS-Reality 节点代理出网与本地直连延迟"
                      >
                        <Zap size={12} className="text-sky-500 dark:text-sky-400" />
                        <span>连通性测试</span>
                      </button>
                    )}

                    {node.share_link && (
                      <button
                        type="button"
                        onClick={() => {
                          onClose();
                          onShowQR(item);
                        }}
                        className="px-3 py-1.5 rounded-md bg-sky-50 dark:bg-sky-950/50 hover:bg-sky-100 dark:hover:bg-sky-900/60 border border-sky-200 dark:border-sky-800/50 text-xs font-medium text-sky-700 dark:text-sky-300 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                      >
                        <QrCode size={12} />
                        <span>扫码连接</span>
                      </button>
                    )}

                    {onModifyXray && (
                      <button
                        type="button"
                        onClick={() => {
                          onClose();
                          onModifyXray(item);
                        }}
                        className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-sky-700 dark:text-sky-300 hover:text-sky-800 dark:hover:text-sky-200 border border-slate-200 dark:border-slate-700 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                        title="热修改端口、SNI 或域名，免重新下载安装包"
                      >
                        <SlidersHorizontal size={12} className="text-sky-500 dark:text-sky-400" />
                        <span>修改参数</span>
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onDeploy(item);
                      }}
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                      title="完全重新下载并覆盖安装 Xray 核心"
                    >
                      <Settings size={12} />
                      <span>重新安装</span>
                    </button>

                    {onOpenLogs && (
                      <button
                        type="button"
                        onClick={() => {
                          onClose();
                          onOpenLogs(item, 'xray');
                        }}
                        className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                        title="查看 Xray 服务运行日志"
                      >
                        <FileText size={12} className="text-sky-500 dark:text-sky-400" />
                        <span>运行日志</span>
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onUninstallXray(item);
                      }}
                      className="px-3 py-1.5 rounded-md bg-rose-50 dark:bg-rose-950/30 hover:bg-rose-100 dark:hover:bg-rose-900/40 text-rose-700 dark:text-rose-300 border border-rose-200 dark:border-rose-800/40 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer ml-auto shadow-sm"
                    >
                      <Trash2 size={12} />
                      <span>卸载扩展</span>
                    </button>
                  </div>
                </div>
              ) : (
                <div className="bg-slate-50/70 dark:bg-slate-950/60 border border-dashed border-slate-300 dark:border-slate-800 rounded-lg p-4 text-center space-y-2.5">
                  <ShieldCheck size={26} className="text-slate-400 dark:text-slate-600 mx-auto" />
                  <div className="text-xs text-slate-600 dark:text-slate-300 font-medium">尚未部署 Xray 协议扩展</div>
                  <div className="flex items-center justify-center space-x-2 pt-1">
                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onDeploy(item);
                      }}
                      className="px-3.5 py-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 text-white text-xs font-medium transition cursor-pointer shadow-sm"
                    >
                      一键部署 Xray
                    </button>
                    {onOpenLogs && (
                      <button
                        type="button"
                        onClick={() => {
                          onClose();
                          onOpenLogs(item, 'deploy');
                        }}
                        className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 text-xs font-medium transition cursor-pointer flex items-center space-x-1 shadow-sm"
                      >
                        <FileText size={12} />
                        <span>查看部署记录</span>
                      </button>
                    )}
                  </div>
                </div>
              )}
            </div>

            {/* 3. Agent Maintenance & Host Controls */}
            <div className="space-y-2.5">
              <div className="text-xs font-semibold text-slate-700 dark:text-slate-300">
                探针维护与系统管理
              </div>
              <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between">
                <div>
                  <div className="text-xs font-medium text-slate-900 dark:text-white flex items-center space-x-1.5">
                    <span>QY-Agent 客户端</span>
                    <span
                      className={`text-[10px] font-mono px-1.5 py-0.5 rounded ${
                        canUpgrade
                          ? 'bg-amber-50 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-amber-200 dark:border-slate-700'
                          : 'bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-200 dark:border-transparent'
                      }`}
                      title={`当前探针 Agent 运行版本: v${stats?.agent_version || '未知'}${canUpgrade ? ` (可升级至 v${APP_VERSION})` : ''}`}
                    >
                      v{stats?.agent_version || '--'}
                    </span>
                  </div>
                  <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-1 space-y-0.5">
                    <div>运行时间: {formatUptime(stats?.uptime_seconds ?? 0)}</div>
                    <div className="text-slate-500" title={`最后上报时间: ${lastReport.full}`}>
                      最后上报: <span className="text-slate-700 dark:text-slate-300 font-mono">{lastReport.full}</span> ({lastReport.relative})
                    </div>
                  </div>
                </div>
                <div className="flex items-center space-x-2 shrink-0">
                  {onOpenLogs && (
                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onOpenLogs(item, 'agent');
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition flex items-center space-x-1 cursor-pointer shadow-sm"
                      title="查看 Agent 探针运行日志"
                    >
                      <FileText size={12} className="text-sky-500 dark:text-sky-400" />
                      <span>探针日志</span>
                    </button>
                  )}
                  {canUpgrade && (
                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onUpgradeAgent(item);
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-amber-50 dark:bg-slate-800 hover:bg-amber-100 dark:hover:bg-slate-700 text-xs font-medium text-amber-700 dark:text-amber-400 hover:text-amber-800 dark:hover:text-white border border-amber-200 dark:border-slate-700 transition flex items-center space-x-1 cursor-pointer shrink-0 shadow-sm"
                      title={`更新探针至最新 v${APP_VERSION}`}
                    >
                      <ArrowUpCircle size={13} className="text-amber-500 dark:text-amber-400" />
                      <span>更新探针</span>
                    </button>
                  )}
                </div>
              </div>

              {/* Host Power Management (Reboot & Shutdown) */}
              <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex flex-col space-y-2.5">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-xs font-medium text-slate-900 dark:text-white flex items-center space-x-1.5">
                      <Power size={13} className="text-slate-500 dark:text-slate-400" />
                      <span>主机电源管理</span>
                    </div>
                    <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">
                      向操作系统下发内核级安全重启或关机指令
                    </div>
                  </div>
                  <div className="flex items-center space-x-2 shrink-0">
                    <button
                      type="button"
                      disabled={powerLoading !== null || !isOnline}
                      onClick={() => setPowerConfirmAction('reboot')}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-amber-50 dark:hover:bg-amber-950/30 text-xs font-medium text-amber-700 dark:text-amber-400 hover:text-amber-800 dark:hover:text-amber-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1 cursor-pointer disabled:opacity-50 shadow-sm"
                      title={!isOnline ? '主机已离线，无法下发电源指令' : '向系统下发重启指令 (reboot)'}
                    >
                      <RotateCw size={12} className={powerLoading === 'reboot' ? 'animate-spin' : ''} />
                      <span>重启主机</span>
                    </button>
                    <button
                      type="button"
                      disabled={powerLoading !== null || !isOnline}
                      onClick={() => setPowerConfirmAction('shutdown')}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-rose-50 dark:hover:bg-rose-950/30 text-xs font-medium text-rose-700 dark:text-rose-400 hover:text-rose-800 dark:hover:text-rose-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1 cursor-pointer disabled:opacity-50 shadow-sm"
                      title={!isOnline ? '主机已离线，无法下发电源指令' : '向系统下发关机指令 (poweroff)'}
                    >
                      <Power size={12} className={powerLoading === 'shutdown' ? 'animate-spin' : ''} />
                      <span>安全关机</span>
                    </button>
                  </div>
                </div>

                {/* Inline Confirmation Card */}
                {powerConfirmAction && (
                  <div className="p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs space-y-2">
                    <div className="flex items-start space-x-2">
                      <AlertTriangle
                        size={14}
                        className={
                          powerConfirmAction === 'reboot'
                            ? 'text-amber-600 dark:text-amber-400 mt-0.5 shrink-0'
                            : 'text-rose-600 dark:text-rose-400 mt-0.5 shrink-0'
                        }
                      />
                      <div className="flex-1 text-slate-700 dark:text-slate-300 leading-snug">
                        {powerConfirmAction === 'reboot' ? (
                          <>
                            确定要<span className="font-semibold text-amber-700 dark:text-amber-400">重启</span>主机「{s.name}」吗？
                            <span className="block text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">
                              重启过程中网络通信、SSH 以及 Xray 节点服务将短暂中断。
                            </span>
                          </>
                        ) : (
                          <>
                            确定要<span className="font-semibold text-rose-700 dark:text-rose-400">关闭</span>主机「{s.name}」吗？
                            <span className="block text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">
                              关机后系统将完全下电停止运行，可能需要前往云服务商控制台手动开机。
                            </span>
                          </>
                        )}
                      </div>
                    </div>
                    <div className="flex justify-end space-x-2 pt-1">
                      <button
                        type="button"
                        onClick={() => setPowerConfirmAction(null)}
                        className="px-2.5 py-1 rounded-md bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 text-[11px] font-medium transition cursor-pointer"
                      >
                        取消
                      </button>
                      <button
                        type="button"
                        disabled={powerLoading !== null}
                        onClick={() => handleExecutePower(powerConfirmAction)}
                        className={`px-3 py-1 rounded-md text-[11px] font-medium text-white transition cursor-pointer flex items-center space-x-1 shadow-sm ${
                          powerConfirmAction === 'reboot'
                            ? 'bg-amber-600 hover:bg-amber-500'
                            : 'bg-rose-600 hover:bg-rose-500'
                        }`}
                      >
                        {powerLoading ? (
                          <>
                            <Loader2 size={11} className="animate-spin" />
                            <span>下发中...</span>
                          </>
                        ) : (
                          <span>确认{powerConfirmAction === 'reboot' ? '重启' : '关机'}</span>
                        )}
                      </button>
                    </div>
                  </div>
                )}

                {/* Feedback Notification */}
                {powerFeedback && (
                  <div
                    className={`text-[11px] px-2.5 py-1.5 rounded border ${
                      powerFeedback.isError
                        ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-800/60'
                        : 'bg-emerald-50 dark:bg-emerald-950/40 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60'
                    }`}
                  >
                    {powerFeedback.text}
                  </div>
                )}
              </div>
            </div>
          </div>

          {/* Drawer Footer */}
          <div className="p-4 border-t border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60 flex items-center justify-between">
            <div className="flex items-center space-x-2">
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onEdit(item);
                }}
                className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white text-xs font-medium border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
              >
                <Edit2 size={12} />
                <span>编辑主机</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onDelete(item);
                }}
                className="px-3 py-1.5 rounded-lg bg-rose-50 dark:bg-rose-950/30 hover:bg-rose-100 dark:hover:bg-rose-900/40 text-rose-700 dark:text-rose-300 border border-rose-200 dark:border-rose-800/40 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
              >
                <Trash2 size={12} />
                <span>删除主机</span>
              </button>
            </div>
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent text-xs font-medium transition cursor-pointer shadow-sm"
            >
              关闭
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
