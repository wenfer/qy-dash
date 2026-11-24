import { getProxyNodes, nodeProtocolLabel, nodeTransport } from '../utils/proxyNodes';
import React, { useEffect, useMemo } from 'react';
import { ServerWithStats, AgentInstallInfo } from '../types';
import {
  X,
  Globe,
  Activity,
  ShieldCheck,
  ShieldAlert,
  Play,
  Pause,
  RotateCw,
  FileCode,
  Settings,
  Trash2,
  ArrowUpCircle,
  Edit2,
  HardDrive,
  FileText,
  WifiOff,
  Loader2,
  Power,
  AlertTriangle,
  GitFork,
  Store,
  Calendar,
  ExternalLink,
  Network,
  Boxes,
  Share2,
  Bot,
  Terminal,
  Copy,
  Check,
  Zap,
} from 'lucide-react';
import * as LucideIcons from 'lucide-react';
import { formatBytes, formatUptime, isServerOnline, getLastReportInfo, formatNodeName, formatOS, formatArch, getServerIPs } from '../utils/format';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import { cleanServerDisk, controlServerPower, getServerRouteTest, runFullGFWDetection, getServerIPStack, setServerIPStack, getAgentInstallInfo, ServerIPStackStatus, requestJson, requestPostJson, requestDelete } from '../utils/api';
import { buildAgentInstallCommands } from '../utils/agentInstall';
import { formatPrice, getRenewalInfo } from '../utils/billing';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { usePluginDrawerActions } from '../plugins/registry';
import { PluginDrawerActionDefinition, DrawerActionContext } from '../plugins/types';
import { PluginErrorBoundary } from '../plugins/PluginErrorBoundary';

interface ServerDrawerProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  onRefresh?: () => void;
  onCheckIPQuality?: (item: ServerWithStats) => void;
  onTestRoute?: (item: ServerWithStats) => void;
  onCheckPortConnectivity?: (item: ServerWithStats) => void;
  onProbeXray?: (item: ServerWithStats) => void;
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'agent' | 'system') => void;
  onOpenTerminalShare?: (item: ServerWithStats) => void;
  onDeploy: (item: ServerWithStats) => void;
  onManageXrayConfig: (item: ServerWithStats) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUninstallXray: (item: ServerWithStats) => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onEdit: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
  isDeleting?: boolean;
}

const PluginDrawerActionButton: React.FC<{
  action: PluginDrawerActionDefinition;
  context: DrawerActionContext;
}> = ({ action, context }) => {
  const renderActionIcon = (icon?: string | React.ComponentType<{ className?: string; size?: number }>) => {
    if (!icon) return null;
    if (typeof icon === 'function') {
      const IconComp = icon;
      return <IconComp size={12} className="shrink-0" />;
    }
    const LucideIcon = (LucideIcons as any)[icon];
    if (LucideIcon) {
      return <LucideIcon size={12} className="shrink-0" />;
    }
    return null;
  };

  if (action.component) {
    const Component = action.component;
    return (
      <PluginErrorBoundary pluginId={action.pluginId} componentName={action.title || action.id}>
        <Component server={context.item} onClose={context.onCloseDrawer} context={context} />
      </PluginErrorBoundary>
    );
  }

  return (
    <button
      type="button"
      onClick={() => {
        try {
          action.onClick?.(context);
        } catch (e) {
          console.error(`[PluginDrawerAction] Error executing ${action.id}:`, e);
        }
      }}
      className="px-2.5 py-1.5 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
      title={action.title}
    >
      {renderActionIcon(action.icon)}
      <span>{action.title}</span>
    </button>
  );
};

export const ServerDrawer: React.FC<ServerDrawerProps> = ({
  isOpen,
  onClose,
  item,
  onRefresh,
  onCheckIPQuality,
  onTestRoute,
  onCheckPortConnectivity,
  onProbeXray,
  onOpenLogs,
  onOpenTerminalShare,
  onDeploy,
  onManageXrayConfig,
  onToggleXray,
  onUninstallXray,
  onUpgradeAgent,
  onEdit,
  onDelete,
  isDeleting = false,
}) => {
  const drawerActions = usePluginDrawerActions();

  const drawerContext: DrawerActionContext = useMemo(() => {
    return {
      server: item?.server,
      stats: item?.stats,
      node: item?.node,
      item: item,
      onCloseDrawer: onClose,
      refreshHostData: onRefresh,
      api: {
        get: <T = any>(url: string) => requestJson<T>(url),
        post: <T = any>(url: string, body?: any) => requestPostJson<T>(url, body),
        delete: <T = any>(url: string) => requestDelete(url) as Promise<T>,
      },
    };
  }, [item, onClose, onRefresh]);
  const [cleaningDisk, setCleaningDisk] = React.useState(false);
  const [cleanFeedback, setCleanFeedback] = React.useState<{ text: string; isError?: boolean } | null>(null);
  const [powerLoading, setPowerLoading] = React.useState<'reboot' | 'shutdown' | null>(null);
  const [powerFeedback, setPowerFeedback] = React.useState<{ text: string; isError?: boolean } | null>(null);
  const [powerConfirmAction, setPowerConfirmAction] = React.useState<'reboot' | 'shutdown' | null>(null);
  const [routeSummary, setRouteSummary] = React.useState<string | null>(null);
  const [checkingGFW, setCheckingGFW] = React.useState(false);
  const [gfwFeedback, setGfwFeedback] = React.useState<string | null>(null);
  const [gfwProxyWarning, setGfwProxyWarning] = React.useState<string | null>(null);
  const [copiedDirectRules, setCopiedDirectRules] = React.useState(false);
  const [ipStack, setIPStack] = React.useState<ServerIPStackStatus | null>(null);
  const [ipStackLoading, setIPStackLoading] = React.useState(false);
  const [ipStackBusy, setIPStackBusy] = React.useState<'ipv4' | 'ipv6' | null>(null);
  const [ipStackFeedback, setIPStackFeedback] = React.useState<string | null>(null);
  const [showReinstallCmd, setShowReinstallCmd] = React.useState(false);
  const [reinstallTool, setReinstallTool] = React.useState<'curl' | 'wget' | 'docker'>('curl');
  const [reinstallSudo, setReinstallSudo] = React.useState(false);
  const [reinstallInfo, setReinstallInfo] = React.useState<AgentInstallInfo | null>(null);
  const [reinstallLoading, setReinstallLoading] = React.useState(false);
  const [reinstallError, setReinstallError] = React.useState<string | null>(null);
  const [reinstallCopied, setReinstallCopied] = React.useState(false);
  const closeButtonRef = React.useRef<HTMLButtonElement | null>(null);

  const handleToggleReinstallCmd = async () => {
    if (!item) return;
    if (showReinstallCmd) {
      setShowReinstallCmd(false);
      return;
    }
    setShowReinstallCmd(true);
    setReinstallError(null);
    if (reinstallInfo?.node_id === item.server.id) return;
    setReinstallLoading(true);
    try {
      const info = await getAgentInstallInfo(item.server.id);
      setReinstallInfo(info);
    } catch (err: any) {
      setReinstallError(err.message || '获取节点接入命令失败');
    } finally {
      setReinstallLoading(false);
    }
  };

  const handleToggleIPStack = async (family: 'ipv4' | 'ipv6') => {
    if (!item || ipStackBusy) return;
    const state = family === 'ipv4' ? ipStack?.ipv4 : ipStack?.ipv6;
    if (!state || !state.supported) return;
    const action = state.enabled ? 'disable' : 'enable';
    const label = family === 'ipv4' ? 'IPv4' : 'IPv6';

    if (action === 'disable') {
      const warning = state.control_channel
        ? `${label} 承载面板管理通道，系统已配置豁免，面板通信不受影响。\n` +
          `禁用后，主机经 ${label} 出站访问互联网将被阻断（用于规避 IPv6 送中、GFW 污染）。\n`
        : `禁用后，主机经 ${label} 出站将被阻断（用于规避 IPv6 送中、GFW 污染），入站与管理通道不受影响。\n`;
      if (!window.confirm(`确认禁用 ${label} 出网？\n\n${warning}`)) {
        return;
      }
    }

    setIPStackBusy(family);
    setIPStackFeedback(null);
    try {
      const res = await setServerIPStack(item.server.id, family, action);
      setIPStack(res);
      setIPStackFeedback(res.message);
      onRefresh?.();
    } catch (err: any) {
      setIPStackFeedback(err.message || '配置出口协议栈失败');
    } finally {
      setIPStackBusy(null);
    }
  };

  const handleCheckGFW = async (forceDirect = false) => {
    if (!item) return;
    const ips = getServerIPs(item.server);
    const hasV4 = !!ips.ipv4;
    const hasV6 = !!ips.ipv6;
    const hasDomain = !hasV4 && !hasV6 && Boolean(ips.domain || item.server.host);

    if (!hasV4 && !hasV6 && !hasDomain) {
      setGfwFeedback('未检测到主机的有效公网 IP 或域名，无法执行 GFW 阻断探测');
      return;
    }

    setCheckingGFW(true);
    if (!forceDirect) {
      setGfwProxyWarning(null);
    }
    setGfwFeedback(forceDirect ? '正在直接探测本地直连握手 (跳过代理提示)...' : '正在进行双向探测 (出口环境校验 + 海外连通性 + 本地直连握手)...');
    try {
      const res = await runFullGFWDetection(item, undefined, forceDirect);

      if (res.proxy_warning && !forceDirect && res.browser_probe_skipped) {
        setGfwProxyWarning(res.proxy_warning);
        setGfwFeedback(res.summary || '海外端口测活完成，已跳过代理环境下的国内直连校验');
        return;
      }
      if (res.proxy_warning && forceDirect) {
        setGfwProxyWarning(res.proxy_warning);
      }

      const parts: string[] = [];
      if (hasV4 && res.v4_result) {
        const v4Label = res.v4_result.status === 'blocked'
          ? 'IPv4 被墙阻断'
          : res.v4_result.status === 'normal'
          ? 'IPv4 通畅'
          : 'IPv4 未连通';
        parts.push(v4Label);
      }
      if (hasV6 && res.v6_result) {
        const v6Label = res.v6_result.status === 'blocked'
          ? 'IPv6 被墙阻断'
          : res.v6_result.status === 'normal'
          ? 'IPv6 通畅'
          : 'IPv6 未连通';
        parts.push(v6Label);
      }
      if (hasDomain && (res.v4_result || res.v6_result)) {
        const targetRes = res.v4_result || res.v6_result;
        if (targetRes) {
          const label = targetRes.status === 'blocked'
            ? '目标主机已被墙阻断'
            : targetRes.status === 'normal'
            ? '目标主机直连通畅'
            : '目标主机未连通';
          parts.push(label);
        }
      }
      if (res.ports_checked && res.ports_checked.length > 0) {
        parts.push(`已测 TCP 端口: ${res.ports_checked.join(', ')}`);
      }
      if (res.udp_ports_skipped && res.udp_ports_skipped.length > 0) {
        parts.push(`已跳过纯 UDP 端口: ${res.udp_ports_skipped.join(', ')}`);
      }
      setGfwFeedback(parts.join('；') || res.summary || '检测完成');
      onRefresh?.();
    } catch (err: any) {
      const errMsg = err?.message || '未知错误';
      if (errMsg.includes('Failed to fetch') || errMsg.includes('NetworkError')) {
        setGfwFeedback('检测失败: 网络连接被中断 (Failed to fetch)。若控制台未配置 HTTPS，明文 HTTP 易受网络策略干扰，请尝试通过 HTTPS 访问或检查本地网络代理/插件。');
      } else {
        setGfwFeedback('检测失败: ' + errMsg);
      }
    } finally {
      setCheckingGFW(false);
    }
  };

  useEffect(() => {
    if (isOpen && item?.server.id) {
      setShowReinstallCmd(false);
      setReinstallInfo(null);
      setReinstallError(null);
      setReinstallCopied(false);
      getServerRouteTest(item.server.id)
        .then((res: any) => {
          if (res && res.overall_summary) {
            setRouteSummary(res.overall_summary);
          } else {
            setRouteSummary(null);
          }
        })
        .catch(() => setRouteSummary(null));

      setIPStackLoading(true);
      getServerIPStack(item.server.id)
        .then(setIPStack)
        .catch(() => setIPStack(null))
        .finally(() => setIPStackLoading(false));
    } else {
      setPowerFeedback(null);
      setPowerConfirmAction(null);
      setRouteSummary(null);
      setGfwFeedback(null);
      setGfwProxyWarning(null);
      setIPStack(null);
      setIPStackFeedback(null);
      setIPStackBusy(null);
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

  useEffect(() => {
    if (!isOpen || !item) return;
    const previouslyFocused = document.activeElement as HTMLElement | null;
    const focusTimer = window.setTimeout(() => closeButtonRef.current?.focus(), 0);
    return () => {
      window.clearTimeout(focusTimer);
      previouslyFocused?.focus();
    };
  }, [isOpen, item?.server.id]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !item) return null;

  const { server: s, node, stats } = item;
  const proxyNodes = getProxyNodes(item);
  const isOnline = isServerOnline(s, stats);
  const lastReport = getLastReportInfo(s, stats);
  const canUpgrade = isAgentUpgradable(APP_VERSION, stats?.agent_version);
  const useProtocolProbe = Boolean(node && node.core !== 'sing-box' && onProbeXray);
  const canCheckConnectivity = useProtocolProbe || Boolean(onCheckPortConnectivity);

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
    <div className="fixed inset-0 z-[45] overflow-hidden">
      {/* Backdrop */}
      <div
        className="fixed inset-0 bg-slate-950/60 dark:bg-slate-950/75 transition-opacity"
        {...backdropProps}
      />

      <div className="fixed inset-y-0 right-0 w-full sm:w-auto max-w-full flex sm:pl-10">
        <div
          className="w-full sm:w-screen max-w-md bg-white dark:bg-slate-900 border-l border-slate-200 dark:border-slate-800 flex flex-col justify-between shadow-2xl animate-in slide-in-from-right duration-200"
          role="dialog"
          aria-modal="true"
          aria-labelledby="server-drawer-title"
        >
          {/* Drawer Header */}
          <div className="p-5 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60 flex items-start justify-between">
            <div className="min-w-0 pr-3">
              <div className="flex items-center space-x-2.5">
                <span
                  className={`w-2.5 h-2.5 rounded-full shrink-0 ${
                    isOnline ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-rose-500'
                  }`}
                />
                <h2 id="server-drawer-title" className="text-xl font-semibold text-slate-900 dark:text-white tracking-tight truncate" title={s.name}>
                  {s.name}
                </h2>
                <span
                  className={`text-2xs font-semibold px-2 py-0.5 rounded-sm border inline-flex items-center gap-1 ${
                    isOnline
                      ? 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700'
                      : 'bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                  }`}
                >
                  {!isOnline && <WifiOff size={10} />}
                  <span>{isOnline ? '在线' : '离线'}</span>
                </span>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 font-mono truncate flex items-center gap-1.5">
                <span>{s.host || '待分配/未探测到公网 IP'}</span>
                <span>&bull;</span>
                <span title={stats?.os || 'Linux'}>{formatOS(stats?.os)}{stats?.arch ? ` (${formatArch(stats.arch)})` : ''}</span>
                <span>&bull;</span>
                <span title={`完整时间: ${lastReport.full}`}>最后上报: {lastReport.relative}</span>
              </p>
            </div>
            <button
              ref={closeButtonRef}
              type="button"
              onClick={onClose}
              aria-label="关闭主机管理抽屉"
              className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer shrink-0"
              title="关闭抽屉 (Esc)"
            >
              <X size={18} />
            </button>
          </div>

          {/* Drawer Content Body */}
          <div className="flex-1 overflow-y-auto p-5 space-y-5">
            {/* VPS 商家与账单续费 */}
            <div className="space-y-2.5">
              <div className="flex items-center justify-between">
                <div className="flex items-center space-x-2">
                  <Store size={15} className="text-sky-500 dark:text-sky-400 shrink-0" />
                  <span className="text-sm font-semibold text-slate-800 dark:text-white">
                    VPS 商家与续费账单
                  </span>
                </div>
              </div>

              {/* 商家与资费网格 */}
              <div className="grid grid-cols-1 sm:grid-cols-3 text-xs border-y border-slate-200 dark:border-slate-800 divide-y sm:divide-y-0 sm:divide-x divide-slate-200 dark:divide-slate-800">
                <div className="py-2 sm:pr-3">
                  <div className="text-2xs text-slate-500 dark:text-slate-400">服务商 / 商家</div>
                  <div className="font-medium text-slate-900 dark:text-slate-100 mt-0.5 truncate" title={s.provider}>
                    {s.provider_url ? (
                      <a
                        href={s.provider_url.startsWith('http') ? s.provider_url : `https://${s.provider_url}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="text-sky-600 dark:text-sky-400 hover:underline inline-flex items-center gap-1"
                        title={`访问官网: ${s.provider_url}`}
                      >
                        <span className="truncate">{s.provider || '访问官网'}</span>
                        <ExternalLink size={11} className="shrink-0" />
                      </a>
                    ) : (
                      s.provider || '未注明'
                    )}
                  </div>
                </div>

                <div className="py-2 sm:px-3">
                  <div className="text-2xs text-slate-500 dark:text-slate-400">续费周期及资费</div>
                  <div className="font-mono font-medium text-slate-900 dark:text-slate-100 mt-0.5 truncate">
                    {formatPrice(s.billing_price, s.billing_currency, s.billing_cycle) || '未设置'}
                  </div>
                </div>

                <div className="py-2 sm:pl-3">
                  <div className="text-2xs text-slate-500 dark:text-slate-400">到期时间</div>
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
                  <div className="text-xs flex items-center justify-between">
                    <div className="flex items-center space-x-1.5">
                      {renewal.isWarning ? (
                        <AlertTriangle size={13} className="shrink-0 text-amber-500" />
                      ) : (
                        <Calendar size={13} className="shrink-0 text-slate-400 dark:text-slate-500" />
                      )}
                      <span className={
                        renewal.status === 'expired'
                          ? 'text-rose-600 dark:text-rose-400 font-semibold'
                          : renewal.isWarning
                          ? 'text-amber-700 dark:text-amber-400 font-semibold'
                          : 'text-slate-700 dark:text-slate-300'
                      }>
                        {renewal.statusLabel && <strong>{renewal.statusLabel}</strong>}
                        {renewal.badgeText} ({renewal.dateFormatted})
                      </span>
                    </div>
                    {renewal.isWarning && (
                      <span className="text-2xs font-semibold text-amber-700 dark:text-amber-400">
                        待续费
                      </span>
                    )}
                  </div>
                );
              })()}
            </div>

            {/* 1. Network & System Diagnostic Tools */}
            <div>
              <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-2">
                网络与运维诊断
              </div>
              <div className="border-y border-slate-200 dark:border-slate-800 divide-y divide-slate-200 dark:divide-slate-800">
                {/* IP Quality & Songzhong Probe */}
                {onCheckIPQuality && (
                  <div className="py-3 flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <Globe size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">IP 质量检测</div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          检查 IPv4/IPv6、流媒体可用性及线路风险
                        </div>
                      </div>
                    </div>
                    <button
                      onClick={() => onCheckIPQuality(item)}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-xs"
                    >
                      开始检测
                    </button>
                  </div>
                )}

                {/* Use the protocol-aware probe for Xray nodes and TCP port checks elsewhere. */}
                {canCheckConnectivity && (
                  <div className="py-3 flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <Activity size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">节点连通性检查</div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          {useProtocolProbe
                            ? '验证 Reality 代理出网与当前网络直连'
                            : '检查 TCP 与 QUIC/UDP 端口及 VPS 本地监听'}
                        </div>
                      </div>
                    </div>
                    <button
                      type="button"
                      onClick={() => {
                        if (useProtocolProbe && item.node?.is_running !== false) onProbeXray?.(item);
                        else onCheckPortConnectivity?.(item);
                      }}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-xs"
                    >
                      开始检测
                    </button>
                  </div>
                )}

                {/* GFW Blocking Detection (Distinguishing IPv4 & IPv6) */}
                <div className="py-3 flex flex-col space-y-2">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <ShieldAlert size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="flex items-center space-x-2">
                          <span className="text-xs font-medium text-slate-800 dark:text-white">GFW 阻断检测</span>
                          {(() => {
                            const ips = getServerIPs(item.server);
                            const hasV4 = !!ips.ipv4;
                            const hasV6 = !!ips.ipv6;
                            const domain = !hasV4 && !hasV6 ? (ips.domain || item.server.host || '') : '';
                            const statusV4 = item.server.gfw_status_v4;
                            const statusV6 = item.server.gfw_status_v6;
                            const domainStatus = statusV4 && statusV4 !== 'unknown' ? statusV4 : statusV6;

                            return (
                              <>
                                {hasV4 && (
                                  <span
                                    className={`text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-slate-100 dark:bg-slate-800/80 shrink-0 ${
                                      checkingGFW
                                        ? 'text-sky-600 dark:text-sky-400 font-medium'
                                        : statusV4 === 'blocked'
                                        ? 'text-rose-600 dark:text-rose-400 font-medium'
                                        : statusV4 === 'normal'
                                        ? 'text-emerald-700 dark:text-emerald-400 font-normal'
                                        : 'text-slate-500 dark:text-slate-400'
                                    }`}
                                  >
                                    v4: {checkingGFW ? '检测中...' : statusV4 === 'blocked' ? '被阻断' : statusV4 === 'normal' ? '通畅' : '未检测'}
                                  </span>
                                )}
                                {hasV6 && (
                                  <span
                                    className={`text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-slate-100 dark:bg-slate-800/80 shrink-0 ${
                                      checkingGFW
                                        ? 'text-sky-600 dark:text-sky-400 font-medium'
                                        : statusV6 === 'blocked'
                                        ? 'text-rose-600 dark:text-rose-400 font-medium'
                                        : statusV6 === 'normal'
                                        ? 'text-emerald-700 dark:text-emerald-400 font-normal'
                                        : 'text-slate-500 dark:text-slate-400'
                                    }`}
                                  >
                                    v6: {checkingGFW ? '检测中...' : statusV6 === 'blocked' ? '被阻断' : statusV6 === 'normal' ? '通畅' : '未检测'}
                                  </span>
                                )}
                                {!hasV4 && !hasV6 && domain && (
                                  <span
                                    className={`text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-slate-100 dark:bg-slate-800/80 shrink-0 ${
                                      checkingGFW
                                        ? 'text-sky-600 dark:text-sky-400 font-medium'
                                        : domainStatus === 'blocked'
                                        ? 'text-rose-600 dark:text-rose-400 font-medium'
                                        : domainStatus === 'normal'
                                        ? 'text-emerald-700 dark:text-emerald-400 font-normal'
                                        : 'text-slate-500 dark:text-slate-400'
                                    }`}
                                  >
                                    目标: {checkingGFW ? '检测中...' : domainStatus === 'blocked' ? '被阻断' : domainStatus === 'normal' ? '通畅' : '未检测'}
                                  </span>
                                )}
                                {!hasV4 && !hasV6 && !domain && (
                                  <span className="text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-slate-100 dark:bg-slate-800/80 text-slate-400 shrink-0">
                                    未配置目标 IP
                                  </span>
                                )}
                              </>
                            );
                          })()}
                        </div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          双向探测海外与国内直连，独立区分 IPv4 与 IPv6 墙状态
                        </div>
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={checkingGFW}
                      onClick={() => handleCheckGFW()}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 disabled:opacity-50 flex items-center gap-1.5 shadow-xs"
                    >
                      {checkingGFW ? (
                        <>
                          <Loader2 size={13} className="animate-spin text-sky-500 dark:text-sky-400" />
                          <span>检测中...</span>
                        </>
                      ) : (
                        <span>开始检测</span>
                      )}
                    </button>
                  </div>
                  {gfwProxyWarning && (
                    <div className="text-xs px-2.5 py-2 rounded-sm border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 text-slate-700 dark:text-slate-300 leading-relaxed space-y-1.5">
                      <div>
                        <span className="font-semibold text-amber-700 dark:text-amber-400 mr-1.5">代理环境提醒</span>
                        {gfwProxyWarning}
                      </div>
                      <div className="pt-1 flex flex-wrap items-center gap-2 text-2xs">
                        <button
                          type="button"
                          onClick={() => {
                            const ips = getServerIPs(item.server);
                            const lines = [
                              '# QY-DASH 测活直连白名单',
                              'DOMAIN,api.ip.sb,DIRECT',
                              'DOMAIN-SUFFIX,ip.sb,DIRECT',
                              'DOMAIN,ipinfo.io,DIRECT',
                              'DOMAIN,ipwho.is,DIRECT',
                            ];
                            if (ips.ipv4) lines.push(`IP-CIDR,${ips.ipv4}/32,DIRECT,no-resolve`);
                            if (ips.ipv6) lines.push(`IP-CIDR6,${ips.ipv6}/128,DIRECT`);
                            if (ips.domain) lines.push(`DOMAIN,${ips.domain},DIRECT`);
                            navigator.clipboard.writeText(lines.join('\n'));
                            setCopiedDirectRules(true);
                            setTimeout(() => setCopiedDirectRules(false), 2000);
                          }}
                          className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 transition cursor-pointer"
                        >
                          {copiedDirectRules ? (
                            <>
                              <Check size={12} className="shrink-0 text-emerald-600 dark:text-emerald-400" />
                              <span>已复制分流规则</span>
                            </>
                          ) : (
                            <>
                              <Copy size={12} className="shrink-0 text-slate-500" />
                              <span>复制节点直连规则</span>
                            </>
                          )}
                        </button>
                        <button
                          type="button"
                          disabled={checkingGFW}
                          onClick={() => handleCheckGFW(true)}
                          className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/60 hover:bg-sky-100 dark:hover:bg-sky-900 border border-sky-300 dark:border-sky-800 text-sky-700 dark:text-sky-300 font-medium transition cursor-pointer disabled:opacity-50"
                        >
                          <Zap size={12} className="shrink-0" />
                          <span>已配置直连，强制继续检测</span>
                        </button>
                      </div>
                    </div>
                  )}
                  {gfwFeedback && (
                    <div className="text-xs px-2.5 py-1.5 rounded-sm border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 text-slate-700 dark:text-slate-300 font-medium">
                      {gfwFeedback}
                    </div>
                  )}
                </div>

                {/* 网卡出网控制：按协议栈阻断出站流量，避开送中或墙 */}
                <div className="py-3 flex flex-col space-y-2 border-t border-slate-200 dark:border-slate-800">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <Network size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <span className="text-xs font-medium text-slate-800 dark:text-white block">网卡出网控制</span>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          按协议栈阻断出网（防送中/防墙），不影响入站与面板管理
                        </div>
                      </div>
                    </div>
                    {ipStackLoading && (
                      <Loader2 size={13} className="animate-spin text-sky-500 shrink-0" />
                    )}
                  </div>

                  {!ipStackLoading && !ipStack && (
                    <div className="text-2xs text-slate-400 dark:text-slate-500 py-1">
                      未获取到网卡出网状态（主机离线或无可用通道）
                    </div>
                  )}

                  {!ipStackLoading && ipStack && (
                    <div className="flex flex-col gap-2 pt-1">
                      {([
                        { key: 'ipv4' as const, label: 'IPv4 出网', state: ipStack.ipv4 },
                        { key: 'ipv6' as const, label: 'IPv6 出网', state: ipStack.ipv6 },
                      ]).map(({ key, label, state }) => (
                        <div
                          key={key}
                          className="flex items-center justify-between gap-2 px-3 py-2 rounded-md bg-slate-50/80 dark:bg-slate-800/50 border border-slate-200/80 dark:border-slate-700/60"
                        >
                          <div className="flex items-center gap-2 min-w-0 flex-wrap">
                            <span
                              className={`inline-block w-1.5 h-1.5 rounded-full shrink-0 ${
                                !state.supported
                                  ? 'bg-slate-300 dark:bg-slate-600'
                                  : state.enabled
                                    ? 'bg-emerald-500 dark:bg-emerald-400'
                                    : 'bg-rose-500'
                              }`}
                            />
                            <span className="font-mono text-xs font-medium text-slate-800 dark:text-slate-200">
                              {label}
                            </span>
                            <span
                              className={`text-2xs shrink-0 ${
                                !state.supported
                                  ? 'text-slate-400'
                                  : state.enabled
                                    ? 'text-emerald-600 dark:text-emerald-400 font-medium'
                                    : 'text-rose-600 dark:text-rose-400 font-medium'
                              }`}
                            >
                              {!state.supported ? '不支持' : state.enabled ? '正常出网' : '已禁用出网'}
                            </span>
                            {state.control_channel && (
                              <span className="text-2xs px-1.5 py-0.5 rounded-xs bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 font-medium shrink-0">
                                管理通道
                              </span>
                            )}
                          </div>
                          <button
                            type="button"
                            onClick={() => handleToggleIPStack(key)}
                            disabled={ipStackBusy !== null || !state.supported}
                            className={`shrink-0 px-2.5 py-1 rounded-sm text-2xs font-medium border transition cursor-pointer disabled:opacity-50 min-w-[68px] text-center ${
                              state.enabled
                                ? 'bg-white dark:bg-slate-800 hover:bg-rose-50 dark:hover:bg-rose-950/30 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                                : 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border-slate-200 dark:border-slate-700'
                            }`}
                          >
                            {ipStackBusy === key ? '处理中...' : state.enabled ? '禁用出网' : '恢复出网'}
                          </button>
                        </div>
                      ))}
                    </div>
                  )}

                  {ipStackFeedback && (
                    <div className="text-2xs text-slate-600 dark:text-slate-300 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 leading-relaxed">
                      {ipStackFeedback}
                    </div>
                  )}
                </div>

                {/* Disk Space Reclamation & Hygiene */}
                <div className="py-3 flex flex-col space-y-2">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <HardDrive size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">磁盘空间清理</div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          已用 {formatBytes(stats?.disk_used ?? 0)} / {formatBytes(stats?.disk_total ?? 0)} ({(stats?.disk_percent ?? 0).toFixed(1)}%)
                        </div>
                      </div>
                    </div>
                    <button
                      disabled={cleaningDisk || !isOnline}
                      onClick={handleCleanDisk}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 disabled:opacity-50 flex items-center gap-1.5 shadow-xs"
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
                    <div className={`text-xs px-2.5 py-1.5 rounded-sm border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 ${
                      cleanFeedback.isError
                        ? 'text-rose-600 dark:text-rose-400 font-medium'
                        : 'text-emerald-700 dark:text-emerald-400 font-medium'
                    }`}>
                      {cleanFeedback.text}
                    </div>
                  )}
                </div>

                {/* China Route Test (9929, 4837, CN2 GIA, CMIN2) */}
                <div className="py-3 flex flex-col space-y-2">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <GitFork size={16} className="text-sky-500 dark:text-sky-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white flex flex-wrap items-center gap-1.5">
                          <span>三网回程线路测试</span>
                          {routeSummary && (
                            <span className={`max-w-full truncate text-2xs px-1.5 py-0.5 rounded-sm border font-medium ${
                              routeSummary.includes('9929') || routeSummary.includes('CN2') || routeSummary.includes('CMIN2')
                                ? 'bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                                : 'bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-300 border-slate-200 dark:border-slate-700'
                            }`}>
                              {routeSummary}
                            </span>
                          )}
                        </div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          检查电信、联通、移动回程线路及骨干网类型
                        </div>
                      </div>
                    </div>
                    <button
                      onClick={() => onTestRoute?.(item)}
                      className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 shadow-xs flex items-center gap-1.5"
                    >
                      <span>{routeSummary ? '查看线路' : '测试线路'}</span>
                    </button>
                  </div>
                </div>
              </div>
            </div>

            {/* 2. Xray Service Section */}
            <div>
              <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-2 flex items-center justify-between">
                <span>代理节点服务</span>
                {node && (
                  <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700">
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
                <div className="space-y-3">
                  {/* Service Meta Details */}
                  <div className="space-y-2 text-xs">
                    <div>
                      <div className="text-2xs text-slate-500 dark:text-slate-400">节点名称</div>
                      <div className="text-slate-900 dark:text-slate-100 font-semibold mt-0.5 truncate" title={formatNodeName(s.country_code, s.name)}>
                        {formatNodeName(s.country_code, s.name)}
                      </div>
                    </div>
                    <div className="grid grid-cols-1 sm:grid-cols-2 border-y border-slate-200 dark:border-slate-800 divide-y sm:divide-y-0 sm:divide-x divide-slate-200 dark:divide-slate-800">
                      {proxyNodes.map((proxyNode) => (
                        <div key={proxyNode.id || `${proxyNode.protocol}-${proxyNode.listen_port}`} className="py-2 sm:px-3 first:pl-0 last:pr-0">
                          <div className="text-2xs text-slate-500 dark:text-slate-400">{nodeProtocolLabel(proxyNode)} · {nodeTransport(proxyNode).toUpperCase()}</div>
                          <div className="font-mono text-slate-800 dark:text-slate-200 font-semibold mt-0.5">:{proxyNode.listen_port}</div>
                        </div>
                      ))}
                    </div>
                    <div className="text-2xs text-slate-500 dark:text-slate-400">核心：{node.core === 'sing-box' ? 'sing-box' : 'Xray-core'}</div>
                  </div>

                  {node.server_name && (
                    <div className="text-xs">
                      <div className="text-2xs text-slate-500 dark:text-slate-400">伪装域名 (Reality SNI)</div>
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
                      className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 shadow-xs ${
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
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-amber-600 dark:hover:text-amber-400 border border-slate-200 dark:border-slate-700 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                      title="重载或重启代理核心服务"
                    >
                      <RotateCw size={12} />
                      <span>重启服务</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => onManageXrayConfig(item)}
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    >
                      <FileCode size={12} />
                      <span>查看配置</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => onDeploy(item)}
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-sky-700 dark:text-sky-300 hover:text-sky-800 dark:hover:text-sky-200 border border-slate-200 dark:border-slate-700 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                      title="重新填写参数，并可切换 Xray 或 sing-box TCP+UDP 部署方案"
                    >
                      <Settings size={12} className="text-sky-500 dark:text-sky-400" />
                      <span>重新安装</span>
                    </button>

                    {onOpenLogs && (
                      <button
                        type="button"
                        onClick={() => onOpenLogs(item, 'xray')}
                        className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                        title="查看代理核心运行日志"
                      >
                        <FileText size={12} className="text-sky-500 dark:text-sky-400" />
                        <span>运行日志</span>
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => onUninstallXray(item)}
                      className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-rose-600 dark:text-rose-400 hover:text-rose-700 dark:hover:text-rose-300 border border-slate-300 dark:border-slate-700 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    >
                      <Trash2 size={12} />
                      <span>卸载扩展</span>
                    </button>
                  </div>
                </div>
              ) : (
                <div className="bg-slate-50/70 dark:bg-slate-950/60 border border-dashed border-slate-300 dark:border-slate-800 rounded-lg p-4 text-center space-y-2.5">
                  <ShieldCheck size={26} className="text-slate-400 dark:text-slate-600 mx-auto" />
                  <div className="text-xs text-slate-600 dark:text-slate-300 font-medium">尚未部署代理节点</div>
                  <div className="flex items-center justify-center space-x-2 pt-1">
                    <button
                      type="button"
                      onClick={() => onDeploy(item)}
                      className="px-3.5 py-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 text-white text-xs font-medium transition cursor-pointer shadow-xs"
                    >
                      部署代理核心
                    </button>
                  </div>
                </div>
              )}
            </div>

            {/* 3. QY-Agent Telemetry Status */}
            <div className="py-2.5 px-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex items-center justify-between text-xs gap-2">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="font-medium text-slate-800 dark:text-slate-200 shrink-0">探针 Agent</span>
                <span
                  className={`text-2xs font-mono px-1.5 py-0.5 rounded-sm shrink-0 ${
                    canUpgrade
                      ? 'bg-slate-100 dark:bg-slate-800 text-amber-600 dark:text-amber-400 border border-slate-300 dark:border-slate-700 font-semibold'
                      : 'bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-200 dark:border-transparent'
                  }`}
                  title={`当前探针 Agent 运行版本: v${stats?.agent_version || '未知'}${canUpgrade ? ` (可升级至 v${APP_VERSION})` : ''}`}
                >
                  v{stats?.agent_version || '--'}
                </span>
                {canUpgrade && (
                  <span className="text-2xs font-semibold text-amber-600 dark:text-amber-400 shrink-0">
                    可升级
                  </span>
                )}
              </div>
              <div className="text-2xs text-slate-500 dark:text-slate-400 font-mono truncate text-right">
                运行 {formatUptime(stats?.uptime_seconds ?? 0)} &bull; 上报 {lastReport.relative}
              </div>
            </div>

            {/* 4. 插件功能与扩展 (Plugin Drawer Actions) */}
            {drawerActions.length > 0 && (
              <div className="space-y-2">
                <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 flex items-center justify-between">
                  <div className="flex items-center space-x-1.5">
                    <Boxes size={14} className="text-sky-500" />
                    <span>插件功能与扩展</span>
                  </div>
                  <span className="text-2xs text-slate-400 dark:text-slate-500 font-mono">
                    {drawerActions.length} 个扩展
                  </span>
                </div>
                <div className="p-3 rounded-lg bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 flex flex-wrap gap-2">
                  {drawerActions.map((action) => (
                    <PluginDrawerActionButton
                      key={action.id}
                      action={action}
                      context={drawerContext}
                    />
                  ))}
                </div>
              </div>
            )}
          </div>

          {/* Drawer Footer: 探针维护、系统管理与操作 */}
          <div className="border-t border-slate-200 dark:border-slate-800 bg-slate-50/90 dark:bg-slate-950/90 p-4 space-y-3 shrink-0 shadow-xs">
            {/* Inline Power Confirmation Dialog */}
            {powerConfirmAction && (
              <div className="p-3 rounded-lg bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs space-y-2 shadow-sm">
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
                        <span className="block text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
                          重启过程中网络通信、SSH 以及代理节点服务将短暂中断。
                        </span>
                      </>
                    ) : (
                      <>
                        确定要<span className="font-semibold text-rose-700 dark:text-rose-400">关闭</span>主机「{s.name}」吗？
                        <span className="block text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
                          关机后主机停止运行，需到服务商控制台手动开机。
                        </span>
                      </>
                    )}
                  </div>
                </div>
                <div className="flex justify-end space-x-2 pt-0.5">
                  <button
                    type="button"
                    onClick={() => setPowerConfirmAction(null)}
                    className="px-2.5 py-1 rounded-md bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 text-xs font-medium transition cursor-pointer"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={powerLoading !== null}
                    onClick={() => handleExecutePower(powerConfirmAction)}
                    className={`px-3 py-1 rounded-md text-xs font-medium text-white transition cursor-pointer flex items-center space-x-1 shadow-xs ${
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

            {/* Power Command Feedback Notification */}
            {powerFeedback && (
              <div
                className={`text-xs px-2.5 py-1.5 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 ${
                  powerFeedback.isError
                    ? 'text-rose-600 dark:text-rose-400 font-medium'
                    : 'text-emerald-700 dark:text-emerald-400 font-medium'
                }`}
              >
                {powerFeedback.text}
              </div>
            )}

            {/* Re-onboard / Reinstall Command Panel (Bound to current server.id) */}
            {showReinstallCmd && (
              <div className="p-3 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-2 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center space-x-2 min-w-0">
                    <span className="font-semibold text-slate-900 dark:text-white shrink-0">重新接入当前节点</span>
                    <code className="font-mono text-2xs text-slate-500 dark:text-slate-400 truncate select-all">{s.id}</code>
                  </div>
                  <button
                    type="button"
                    onClick={() => setShowReinstallCmd(false)}
                    className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-pointer shrink-0"
                    aria-label="收起接入命令"
                  >
                    <X size={13} />
                  </button>
                </div>
                {reinstallLoading ? (
                  <div className="py-2 text-2xs text-slate-500 flex items-center space-x-1.5">
                    <Loader2 size={12} className="animate-spin text-sky-500" />
                    <span>正在生成节点绑定命令...</span>
                  </div>
                ) : reinstallError ? (
                  <div className="text-2xs text-rose-600 dark:text-rose-400">{reinstallError}</div>
                ) : reinstallInfo ? (() => {
                  const cmds = buildAgentInstallCommands({
                    serverUrl: reinstallInfo.server_url || window.location.origin,
                    secret: reinstallInfo.secret,
                    nodeId: s.id,
                    useSudo: reinstallSudo,
                  });
                  const cmdText =
                    reinstallTool === 'curl'
                      ? cmds.curlCommand
                      : reinstallTool === 'wget'
                      ? cmds.wgetCommand
                      : cmds.dockerCommand;
                  return (
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center space-x-2">
                          <div className="flex items-center bg-slate-100 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-sm p-0.5 text-2xs">
                            {(['curl', 'wget', 'docker'] as const).map((tool) => (
                              <button
                                key={tool}
                                type="button"
                                onClick={() => setReinstallTool(tool)}
                                className={`px-2 py-0.5 rounded-sm transition-colors cursor-pointer ${
                                  reinstallTool === tool
                                    ? 'bg-white dark:bg-slate-800 text-sky-600 dark:text-sky-400 font-semibold'
                                    : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                                }`}
                              >
                                {tool === 'curl' ? 'curl' : tool === 'wget' ? 'wget' : 'Docker'}
                              </button>
                            ))}
                          </div>
                          <label
                            className="inline-flex items-center space-x-1.5 text-2xs text-slate-600 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer select-none"
                            title="勾选自动生成带 sudo 的提权命令"
                          >
                            <input
                              type="checkbox"
                              checked={reinstallSudo}
                              onChange={(e) => setReinstallSudo(e.target.checked)}
                              className="rounded border-slate-300 dark:border-slate-700 text-sky-600 focus:ring-sky-500 cursor-pointer h-3.5 w-3.5"
                            />
                            <span>使用 sudo</span>
                          </label>
                        </div>
                        <button
                          type="button"
                          onClick={() => {
                            navigator.clipboard.writeText(cmdText);
                            setReinstallCopied(true);
                            setTimeout(() => setReinstallCopied(false), 2000);
                          }}
                          className="text-sky-600 dark:text-sky-400 hover:text-sky-700 dark:hover:text-sky-300 flex items-center space-x-1 text-2xs font-medium cursor-pointer"
                        >
                          {reinstallCopied ? (
                            <>
                              <Check size={12} className="text-emerald-500 dark:text-emerald-400" />
                              <span className="text-emerald-600 dark:text-emerald-400">已复制</span>
                            </>
                          ) : (
                            <>
                              <Copy size={12} />
                              <span>复制命令</span>
                            </>
                          )}
                        </button>
                      </div>
                      <div className="bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-sm p-2 font-mono text-2xs text-slate-700 dark:text-slate-300 break-all select-all leading-relaxed">
                        {cmdText}
                      </div>
                    </div>
                  );
                })() : null}
              </div>
            )}

            {/* Row 1: 探针维护与系统电源操作 */}
            <div className="flex items-center justify-between gap-1.5 flex-wrap">
              <div className="flex items-center space-x-1.5 flex-wrap gap-y-1.5">
                <button
                  type="button"
                  onClick={handleToggleReinstallCmd}
                  className={`px-2.5 py-1.5 rounded-md text-xs font-medium border transition flex items-center space-x-1 cursor-pointer shadow-xs ${
                    showReinstallCmd
                      ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border-sky-200 dark:border-sky-800'
                      : 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border-slate-200 dark:border-slate-700/80'
                  }`}
                  title="查看并复制绑定当前节点编码的重新接入命令"
                >
                  <Terminal size={12} className="text-sky-500 dark:text-sky-400" />
                  <span>接入命令</span>
                </button>
                {onOpenLogs && (
                  <button
                    type="button"
                    onClick={() => onOpenLogs(item, 'agent')}
                    className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-slate-700/80 transition flex items-center space-x-1 cursor-pointer shadow-xs"
                    title="查看 Agent 探针运行日志"
                  >
                    <FileText size={12} className="text-sky-500 dark:text-sky-400" />
                    <span>探针日志</span>
                  </button>
                )}
                {onOpenTerminalShare && (
                  <button
                    type="button"
                    onClick={() => onOpenTerminalShare(item)}
                    className="px-2.5 py-1.5 rounded-md bg-sky-50 dark:bg-sky-950/40 hover:bg-sky-100 dark:hover:bg-sky-900/60 text-xs font-medium text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800/60 transition flex items-center space-x-1 cursor-pointer shadow-xs"
                    title="生成临时终端分享链接 (可用于 AI 排查问题)"
                  >
                    <Share2 size={12} className="text-sky-500 dark:text-sky-400" />
                    <span>分享终端 (AI)</span>
                  </button>
                )}
                {canUpgrade && (
                  <button
                    type="button"
                    onClick={() => onUpgradeAgent(item)}
                    className="px-2.5 py-1.5 rounded-md bg-amber-50 dark:bg-amber-950/40 hover:bg-amber-100 dark:hover:bg-amber-900/60 text-xs font-medium text-amber-700 dark:text-amber-300 border border-amber-200 dark:border-amber-800/60 transition flex items-center space-x-1 cursor-pointer shrink-0 shadow-xs"
                    title={`更新探针至最新 v${APP_VERSION}`}
                  >
                    <ArrowUpCircle size={12} className="text-amber-500 dark:text-amber-400" />
                    <span>更新探针</span>
                  </button>
                )}
                <button
                  type="button"
                  disabled={powerLoading !== null || !isOnline}
                  onClick={() => setPowerConfirmAction('reboot')}
                  className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-amber-600 dark:hover:text-amber-400 border border-slate-200 dark:border-slate-700/80 transition flex items-center space-x-1 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed shadow-xs"
                  title={!isOnline ? '主机已离线，无法下发电源指令' : '向系统下发重启指令 (reboot)'}
                >
                  <RotateCw size={12} className={powerLoading === 'reboot' ? 'animate-spin' : ''} />
                  <span>重启主机</span>
                </button>
                <button
                  type="button"
                  disabled={powerLoading !== null || !isOnline}
                  onClick={() => setPowerConfirmAction('shutdown')}
                  className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-rose-600 dark:hover:text-rose-400 border border-slate-200 dark:border-slate-700/80 transition flex items-center space-x-1 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed shadow-xs"
                  title={!isOnline ? '主机已离线，无法下发电源指令' : '向系统下发关机指令 (poweroff)'}
                >
                  <Power size={12} className={powerLoading === 'shutdown' ? 'animate-spin' : ''} />
                  <span>安全关机</span>
                </button>
              </div>
            </div>

            {/* Row 2: 主机配置操作与关闭 */}
            <div className="pt-2 border-t border-slate-200/70 dark:border-slate-800/80 flex items-center justify-between gap-2 whitespace-nowrap">
              <div className="flex items-center space-x-2">
                <button
                  type="button"
                  onClick={() => onEdit(item)}
                  className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white text-xs font-medium border border-slate-200 dark:border-slate-700/80 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                >
                  <Edit2 size={12} />
                  <span>编辑主机</span>
                </button>
                <button
                  type="button"
                  onClick={() => onDelete(item)}
                  disabled={isDeleting}
                  className="px-3 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-rose-600 dark:text-rose-400 hover:text-rose-700 dark:hover:text-rose-300 border border-slate-200 dark:border-slate-700/80 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-xs disabled:opacity-50 disabled:cursor-not-allowed"
                >
                  {isDeleting ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}
                  <span>{isDeleting ? '删除中...' : '删除主机'}</span>
                </button>
              </div>
              <button
                type="button"
                onClick={onClose}
                className="px-3.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-slate-700/80 text-xs font-medium transition cursor-pointer shadow-xs"
              >
                关闭
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
