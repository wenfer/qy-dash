import { getProxyNodes, nodeProtocolLabel, nodeTransport } from '../utils/proxyNodes';
import { maskHost, maskDomain, maskIPv4, maskIPv6, MASKED_PORT } from '../utils/privacy';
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
  HardDrive,
  FileText,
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
  Terminal,
  Copy,
  Check,
  Zap,
  Cpu,
  ChevronDown,
  ChevronUp,
} from 'lucide-react';
import { resolvePluginIcon } from '../utils/pluginIcons';
import { formatBytes, formatUptime, isServerOnline, getLastReportInfo, formatNodeName, formatOS, formatArch, getServerIPs } from '../utils/format';
import { copyToClipboard } from '../utils/clipboard';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import { cleanServerDisk, controlServerPower, getServerRouteTest, runFullGFWDetection, getServerIPStack, setServerIPStack, getAgentInstallInfo, ServerIPStackStatus, requestJson, requestPostJson, requestDelete } from '../utils/api';
import { confirmAction } from '../utils/feedback';
import { buildAgentInstallCommands } from '../utils/agentInstall';
import { formatPrice, getRenewalInfo } from '../utils/billing';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { usePluginDrawerActions } from '../plugins/registry';
import { PluginDrawerActionDefinition, DrawerActionContext } from '../plugins/types';
import { PluginErrorBoundary } from '../plugins/PluginErrorBoundary';
import { ServerChartsSection } from './MetricsChart';

interface ServerDrawerProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  onRefresh?: () => void;
  onCheckIPQuality?: (item: ServerWithStats) => void;
  onRunNQTest?: (item: ServerWithStats) => void;
  onTestRoute?: (item: ServerWithStats) => void;
  onCheckPortConnectivity?: (item: ServerWithStats) => void;
  onProbeXray?: (item: ServerWithStats) => void;
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'agent' | 'system') => void;
  onOpenTerminal?: (item: ServerWithStats) => void;
  onOpenTerminalShare?: (item: ServerWithStats) => void;
  onOpenWARP?: (item: ServerWithStats) => void;
  onDeploy: (item: ServerWithStats) => void;
  onManageXrayConfig: (item: ServerWithStats) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUninstallXray: (item: ServerWithStats) => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onEdit: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
  isDeleting?: boolean;
  privacyMode?: boolean;
}

const PluginDrawerActionButton: React.FC<{
  action: PluginDrawerActionDefinition;
  context: DrawerActionContext;
}> = ({ action, context }) => {
  const renderActionIcon = (icon?: string | React.ComponentType<{ className?: string; size?: number }>) => {
    return resolvePluginIcon(icon, 12, 'shrink-0');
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
      className="px-2.5 py-1.5 rounded-md border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
  onRunNQTest,
  onTestRoute,
  onCheckPortConnectivity,
  onProbeXray,
  onOpenLogs,
  onOpenTerminal,
  onOpenTerminalShare,
  onOpenWARP,
  onDeploy,
  onManageXrayConfig,
  onToggleXray,
  onUninstallXray,
  onUpgradeAgent,
  onEdit,
  onDelete,
  isDeleting = false,
  privacyMode = false,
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
  const [drawerTab, setDrawerTab] = React.useState<'overview' | 'proxy' | 'maint'>('overview');
  const [showEmptyVirtualIfaces, setShowEmptyVirtualIfaces] = React.useState(false);
  const [copiedIfaceIP, setCopiedIfaceIP] = React.useState<string | null>(null);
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
      const confirmed = await confirmAction({
        title: `禁用 ${label} 出网`,
        message: warning.trim(),
        confirmLabel: '禁用',
        destructive: true,
      });
      if (!confirmed) {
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
    let cancelled = false;
    if (isOpen && item?.server.id) {
      setDrawerTab('overview');
      setShowEmptyVirtualIfaces(false);
      setCopiedIfaceIP(null);
      setShowReinstallCmd(false);
      setReinstallInfo(null);
      setReinstallError(null);
      setReinstallCopied(false);
      getServerRouteTest(item.server.id)
        .then((res: any) => {
          if (cancelled) return;
          if (res && res.overall_summary) {
            setRouteSummary(res.overall_summary);
          } else {
            setRouteSummary(null);
          }
        })
        .catch(() => {
          if (!cancelled) setRouteSummary(null);
        });

      setIPStackLoading(true);
      getServerIPStack(item.server.id)
        .then((res) => {
          if (!cancelled) setIPStack(res);
        })
        .catch(() => {
          if (!cancelled) setIPStack(null);
        })
        .finally(() => {
          if (!cancelled) setIPStackLoading(false);
        });
    } else {
      setPowerFeedback(null);
      setRouteSummary(null);
      setGfwFeedback(null);
      setGfwProxyWarning(null);
      setIPStack(null);
      setIPStackFeedback(null);
      setIPStackBusy(null);
    }
    return () => {
      cancelled = true;
    };
  }, [isOpen, item?.server.id]);

  useEffect(() => {
    if (!isOpen || !item) return;
    const previouslyFocused = document.activeElement as HTMLElement | null;
    const focusTimer = window.setTimeout(() => closeButtonRef.current?.focus(), 0);
    return () => {
      window.clearTimeout(focusTimer);
      previouslyFocused?.focus();
    };
  }, [isOpen, item?.server.id]);

  const backdropProps = useModalBackdrop(onClose, isOpen);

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
        text: `清理完成，释放 ${res.freed_human} 空间，当前磁盘占用 ${res.disk_percent.toFixed(1)}%`,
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

  const handleRequestPower = async (action: 'reboot' | 'shutdown') => {
    if (!item || powerLoading) return;
    const isReboot = action === 'reboot';
    const confirmed = await confirmAction({
      title: isReboot ? '重启主机' : '关闭主机',
      message: isReboot
        ? `“${item.server.name}”将立即重启，重启期间网络、SSH 及代理服务会短暂中断。`
        : `“${item.server.name}”将关机停止运行，之后需在服务商控制台手动开机。`,
      confirmLabel: isReboot ? '重启' : '关机',
      destructive: true,
    });
    if (confirmed) {
      await handleExecutePower(action);
    }
  };

  return (
    <div className="fixed inset-0 z-[45] overflow-hidden">
      {/* Backdrop */}
      <div
        className="fixed inset-0 glass-backdrop transition-opacity"
        {...backdropProps}
      />

      <div className="fixed inset-y-0 right-0 w-full sm:w-auto max-w-full flex sm:pl-10">
        <div
          className="w-full sm:w-screen max-w-md glass-modal rounded-l-[22px] border-l border-slate-200/70 dark:border-white/10 flex flex-col overflow-hidden animate-in slide-in-from-right duration-200"
          role="dialog"
          aria-modal="true"
          aria-labelledby="server-drawer-title"
        >
          {/* Drawer Header */}
          <div className="px-5 py-4 border-b glass-chrome flex items-start justify-between gap-2 shrink-0">
            <div className="min-w-0 pr-2">
              <div className="flex items-center space-x-2">
                <span
                  className={`w-2.5 h-2.5 rounded-full shrink-0 ${
                    isOnline ? 'bg-ok' : 'bg-bad'
                  }`}
                />
                <h2 id="server-drawer-title" className="text-lg font-semibold text-slate-900 dark:text-white tracking-tight truncate" title={s.name}>
                  {s.name}
                </h2>
                {node && (
                  <span className="text-2xs font-mono px-2 py-0.5 rounded-full glass-seg text-slate-700 dark:text-slate-300 shrink-0">
                    {node.core === 'sing-box' ? 'sing-box' : 'xray'}
                  </span>
                )}
                {s.stealth_report && (
                  <span
                    className="text-2xs font-medium px-2 py-0.5 rounded-full glass-seg text-slate-600 dark:text-slate-300 shrink-0"
                    title={`低频上报已启用${s.stealth_no_tunnel ? '（无常驻连接）' : ''}：间隔 ~${s.stealth_interval_sec || 60}s，活跃连接数 >= ${s.stealth_conn_threshold || 300} 时暂停上报`}
                  >
                    {s.stealth_no_tunnel ? '低频 · 无长连' : '低频上报'}
                  </span>
                )}
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 font-mono truncate flex items-center gap-1.5">
                <span>{s.host ? (privacyMode ? maskHost(s.host) : s.host) : '待分配/未获取公网 IP'}</span>
                <span>&bull;</span>
                <span title={stats?.os || 'Linux'}>{formatOS(stats?.os)}{stats?.arch ? ` (${formatArch(stats.arch)})` : ''}</span>
              </p>
            </div>
            <div className="flex items-center gap-1 shrink-0">
              {onOpenTerminal && (
                <button
                  type="button"
                  onClick={() => onOpenTerminal(item)}
                  className="px-2.5 py-1 rounded-full bg-accent hover:bg-accent/90 text-white text-xs font-medium transition cursor-pointer"
                  title="打开终端"
                >
                  终端
                </button>
              )}
              <button
                type="button"
                onClick={() => onEdit(item)}
                className="px-2.5 py-1 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer"
                title="编辑主机"
              >
                编辑
              </button>
              <button
                ref={closeButtonRef}
                type="button"
                onClick={onClose}
                aria-label="关闭主机详情"
                className="p-1.5 rounded-full text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer shrink-0"
                title="关闭 (Esc)"
              >
                <X size={17} />
              </button>
            </div>
          </div>

          {/* Segmented Tab Switcher */}
          <div className="px-5 py-2.5 border-b glass-chrome shrink-0">
            <div className="grid grid-cols-3 gap-0.5 p-0.5 rounded-full glass-seg text-xs" role="tablist" aria-label="主机详情视图">
              {([
                { id: 'overview', label: '概览' },
                { id: 'proxy', label: '代理' },
                { id: 'maint', label: '维护' },
              ] as const).map((tab) => {
                const active = drawerTab === tab.id;
                return (
                  <button
                    key={tab.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => setDrawerTab(tab.id)}
                    className={`py-1.5 rounded-full text-xs transition cursor-pointer ${
                      active
                        ? 'glass-seg-active font-semibold'
                        : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white font-medium'
                    }`}
                  >
                    {tab.label}
                  </button>
                );
              })}
            </div>
          </div>

          {/* Drawer Content Body */}
          <div className="flex-1 overflow-y-auto p-5 space-y-5">
            {drawerTab === 'overview' && (
              <>
            {/* VPS 商家与账单续费 */}
            <div className="space-y-2.5">
              <div className="flex items-center justify-between">
                <div className="flex items-center space-x-2">
                  <Store size={15} className="text-accent shrink-0" />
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
                        className="text-accent hover:underline inline-flex items-center gap-1"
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

              {/* 续费状态提醒 */}
              {(() => {
                const renewal = getRenewalInfo(s.expires_at);
                if (!renewal.hasExpiry) return null;
                return (
                  <div className="text-xs flex items-center space-x-1.5">
                    {renewal.isWarning ? (
                      <AlertTriangle size={13} className="shrink-0 text-warn" />
                    ) : (
                      <Calendar size={13} className="shrink-0 text-slate-400 dark:text-slate-500" />
                    )}
                    <span className={
                      renewal.status === 'expired'
                        ? 'text-bad font-semibold'
                        : renewal.isWarning
                        ? 'text-warn font-semibold'
                        : 'text-slate-600 dark:text-slate-400'
                    }>
                      {renewal.statusLabel}{renewal.badgeText}
                    </span>
                  </div>
                );
              })()}
            </div>

            {/* GPU Telemetry Section */}
            {stats?.gpus && stats.gpus.length > 0 && (
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <div className="flex items-center space-x-2">
                    <Activity size={15} className="text-accent shrink-0" />
                    <span className="text-sm font-semibold text-slate-800 dark:text-white">
                      GPU 监控 ({stats.gpus.length})
                    </span>
                  </div>
                </div>
                <div className="space-y-2">
                  {stats.gpus.map((gpu) => {
                    const usagePct = Math.min(100, Math.max(0, gpu.usage || 0));
                    const vramPct = Math.min(100, Math.max(0, gpu.mem_percent || 0));
                    const usageColor = usagePct > 90 ? 'bg-bad' : usagePct > 80 ? 'bg-warn' : 'bg-accent';
                    const vramColor = vramPct > 90 ? 'bg-bad' : vramPct > 80 ? 'bg-warn' : 'bg-accent';
                    return (
                      <div key={gpu.index} className="p-3 rounded-lg glass-section space-y-2 text-xs">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-semibold text-slate-900 dark:text-white truncate">
                            #{gpu.index} {gpu.name}
                          </span>
                          <div className="flex items-center gap-2 shrink-0 font-mono text-2xs text-slate-500 dark:text-slate-400">
                            {gpu.temperature ? (
                              <span className={gpu.temperature >= 85 ? 'text-bad font-semibold' : gpu.temperature >= 75 ? 'text-warn' : ''}>
                                {gpu.temperature.toFixed(0)}°C
                              </span>
                            ) : null}
                            {gpu.power_draw ? <span>{gpu.power_draw.toFixed(0)}W</span> : null}
                          </div>
                        </div>
                        <div className="grid grid-cols-2 gap-3">
                          <div>
                            <div className="flex items-center justify-between text-2xs text-slate-600 dark:text-slate-400 mb-1">
                              <span>核心负载</span>
                              <span className="font-mono font-semibold text-slate-900 dark:text-white tabular-nums">
                                {usagePct.toFixed(1)}%
                              </span>
                            </div>
                            <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1.5 overflow-hidden">
                              <div className={`h-1.5 rounded-full ${usageColor}`} style={{ width: `${usagePct}%` }} />
                            </div>
                          </div>
                          <div>
                            <div className="flex items-center justify-between text-2xs text-slate-600 dark:text-slate-400 mb-1">
                              <span>显存</span>
                              <span className="font-mono text-slate-900 dark:text-white tabular-nums">
                                {gpu.mem_total > 0 ? `${formatBytes(gpu.mem_used)}/${formatBytes(gpu.mem_total)}` : '--'}
                              </span>
                            </div>
                            <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1.5 overflow-hidden">
                              <div className={`h-1.5 rounded-full ${vramColor}`} style={{ width: `${vramPct}%` }} />
                            </div>
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {/* 历史负载、网络趋势与定时 Ping */}
            <ServerChartsSection serverId={s.id} />

            {/* 硬件明细：进程数、温度传感器与多磁盘分区 */}
            {(Boolean(stats?.process_count) ||
              (stats?.temperatures && stats.temperatures.length > 0) ||
              (stats?.disk_partitions && stats.disk_partitions.length > 0)) && (
              <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                  <div className="flex items-center space-x-2">
                    <HardDrive size={15} className="text-accent shrink-0" />
                    <span className="text-sm font-semibold text-slate-800 dark:text-white">
                      硬件传感器与磁盘分区
                    </span>
                  </div>
                  {stats?.process_count ? (
                    <span className="text-2xs font-mono text-slate-500 dark:text-slate-400">
                      进程数: <strong className="text-slate-800 dark:text-white">{stats.process_count}</strong>
                    </span>
                  ) : null}
                </div>

                {stats?.temperatures && stats.temperatures.length > 0 && (
                  <div className="p-2.5 rounded-lg glass-section flex flex-wrap gap-1.5">
                    {stats.temperatures.map((temp) => (
                      <span
                        key={temp.name}
                        className={`px-2 py-0.5 rounded glass-chip font-mono text-2xs ${
                          temp.temperature >= 85
                            ? 'text-bad font-semibold'
                            : temp.temperature >= 70
                            ? 'text-warn'
                            : 'text-slate-700 dark:text-slate-300'
                        }`}
                      >
                        {temp.name}: {temp.temperature.toFixed(1)}°C
                      </span>
                    ))}
                  </div>
                )}

                {stats?.disk_partitions && stats.disk_partitions.length > 0 && (
                  <div className="p-3 rounded-lg glass-section space-y-2">
                    {stats.disk_partitions.map((part) => (
                      <div key={part.mount_point} className="space-y-1 text-2xs">
                        <div className="flex items-center justify-between font-mono">
                          <span className="text-slate-700 dark:text-slate-200 truncate" title={`${part.device || ''} (${part.fs_type || ''})`}>
                            {part.mount_point} <span className="text-slate-400">({part.fs_type})</span>
                          </span>
                          <span className="text-slate-600 dark:text-slate-300 shrink-0">
                            {formatBytes(part.used)} / {formatBytes(part.total)} ({part.percent.toFixed(0)}%)
                          </span>
                        </div>
                        <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1 overflow-hidden">
                          <div
                            className={`h-1 rounded-full ${part.percent > 90 ? 'bg-bad' : part.percent > 80 ? 'bg-warn' : 'bg-teal-500'}`}
                            style={{ width: `${Math.min(100, Math.max(0, part.percent))}%` }}
                          />
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

                {/* 全部网卡与 IP 信息 */}
                {stats?.net_interfaces && stats.net_interfaces.length > 0 && (() => {
                  const allIfaces = stats.net_interfaces;
                  const primaryIfaces = allIfaces.filter(
                    (iface) => (iface.ipv4?.length || 0) + (iface.ipv6?.length || 0) > 0 || !iface.virtual
                  );
                  const emptyVirtualIfaces = allIfaces.filter(
                    (iface) => (iface.ipv4?.length || 0) + (iface.ipv6?.length || 0) === 0 && iface.virtual
                  );
                  const visibleIfaces = showEmptyVirtualIfaces
                    ? [...primaryIfaces, ...emptyVirtualIfaces]
                    : primaryIfaces;

                  return (
                    <div className="space-y-2.5">
                      <div className="flex items-center justify-between">
                        <div className="flex items-center space-x-2">
                          <Network size={15} className="text-accent shrink-0" />
                          <span className="text-sm font-semibold text-slate-800 dark:text-white">
                            网卡与 IP
                          </span>
                        </div>
                        <span className="text-2xs font-mono text-slate-500 dark:text-slate-400">
                          共 {allIfaces.length} 个
                        </span>
                      </div>

                      <div className="p-3 rounded-lg glass-section divide-y divide-slate-200/70 dark:divide-white/10">
                        {visibleIfaces.map((iface) => {
                          const v4List = iface.ipv4 || [];
                          const v6List = iface.ipv6 || [];
                          const hasAddrs = v4List.length > 0 || v6List.length > 0;
                          const maskedMAC = iface.mac ? (privacyMode ? '**:**:**:**:**:**' : iface.mac) : '';

                          return (
                            <div key={iface.name} className="py-2 first:pt-0 last:pb-0 space-y-1.5">
                              <div className="flex items-center justify-between gap-2">
                                <div className="flex items-center space-x-2 min-w-0">
                                  <span
                                    className={`w-2 h-2 rounded-full shrink-0 ${
                                      iface.up ? 'bg-ok' : 'bg-slate-400 dark:bg-slate-500'
                                    }`}
                                  />
                                  <span className="font-mono font-medium text-xs text-slate-800 dark:text-slate-100 truncate">
                                    {iface.name}
                                  </span>
                                </div>
                                {maskedMAC && (
                                  <span className="font-mono text-2xs text-slate-400 dark:text-slate-500 shrink-0">
                                    {maskedMAC}
                                  </span>
                                )}
                              </div>

                              {hasAddrs ? (
                                <div className="flex flex-wrap gap-1.5 pl-4">
                                  {v4List.map((cidr) => {
                                    const bareIP = cidr.split('/')[0];
                                    const copyKey = `${iface.name}:${cidr}`;
                                    const isCopied = copiedIfaceIP === copyKey;
                                    return (
                                      <button
                                        key={copyKey}
                                        type="button"
                                        onClick={() => {
                                          void copyToClipboard(bareIP).then((ok) => {
                                            if (!ok) return;
                                            setCopiedIfaceIP(copyKey);
                                            window.setTimeout(() => {
                                              setCopiedIfaceIP((cur) => (cur === copyKey ? null : cur));
                                            }, 1800);
                                          });
                                        }}
                                        title={privacyMode ? '点击复制 IP' : `点击复制 ${bareIP}`}
                                        className="inline-flex items-center space-x-1 px-2 py-0.5 rounded glass-chip font-mono text-2xs text-slate-700 dark:text-slate-200 hover:border-accent/60 hover:text-accent transition cursor-pointer max-w-full"
                                      >
                                        <span className="truncate">{privacyMode ? maskIPv4(cidr) : cidr}</span>
                                        {isCopied ? (
                                          <Check size={10} className="text-ok shrink-0" />
                                        ) : (
                                          <Copy size={10} className="opacity-55 shrink-0" />
                                        )}
                                      </button>
                                    );
                                  })}
                                  {v6List.map((cidr) => {
                                    const bareIP = cidr.split('/')[0];
                                    const copyKey = `${iface.name}:${cidr}`;
                                    const isCopied = copiedIfaceIP === copyKey;
                                    return (
                                      <button
                                        key={copyKey}
                                        type="button"
                                        onClick={() => {
                                          void copyToClipboard(bareIP).then((ok) => {
                                            if (!ok) return;
                                            setCopiedIfaceIP(copyKey);
                                            window.setTimeout(() => {
                                              setCopiedIfaceIP((cur) => (cur === copyKey ? null : cur));
                                            }, 1800);
                                          });
                                        }}
                                        title={privacyMode ? '点击复制 IP' : `点击复制 ${bareIP}`}
                                        className="inline-flex items-center space-x-1 px-2 py-0.5 rounded glass-chip font-mono text-2xs text-slate-700 dark:text-slate-200 hover:border-accent/60 hover:text-accent transition cursor-pointer max-w-full"
                                      >
                                        <span className="truncate">{privacyMode ? maskIPv6(cidr) : cidr}</span>
                                        {isCopied ? (
                                          <Check size={10} className="text-ok shrink-0" />
                                        ) : (
                                          <Copy size={10} className="opacity-55 shrink-0" />
                                        )}
                                      </button>
                                    );
                                  })}
                                </div>
                              ) : (
                                <div className="pl-4 text-2xs text-slate-400 dark:text-slate-500">
                                  无 IP
                                </div>
                              )}
                            </div>
                          );
                        })}

                        {emptyVirtualIfaces.length > 0 && (
                          <div className="pt-2">
                            <button
                              type="button"
                              onClick={() => setShowEmptyVirtualIfaces((v) => !v)}
                              className="w-full py-1 px-2 rounded-md glass-btn text-2xs text-slate-600 dark:text-slate-300 inline-flex items-center justify-center space-x-1 cursor-pointer"
                            >
                              <span>
                                {showEmptyVirtualIfaces
                                  ? '收起无 IP 网卡'
                                  : `展开其余 ${emptyVirtualIfaces.length} 个无 IP 网卡`}
                              </span>
                              {showEmptyVirtualIfaces ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
                            </button>
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })()}

                {/* QY-Agent Telemetry Status */}
                <div className="py-2.5 px-3 rounded-[14px] glass-section flex items-center justify-between text-xs gap-2">
                  <div className="flex items-center space-x-2 min-w-0">
                    <span className="font-medium text-slate-800 dark:text-slate-200 shrink-0">探针 Agent</span>
                    <span
                      className={`text-xs font-mono px-1.5 py-0.5 rounded-sm shrink-0 ${
                        canUpgrade
                          ? 'bg-white/55 dark:bg-white/[0.08] text-warn border border-slate-300 dark:border-slate-700 font-semibold'
                          : 'bg-white/55 dark:bg-white/[0.08] text-accent border border-slate-200 dark:border-transparent'
                      }`}
                      title={`当前探针 Agent 运行版本: v${stats?.agent_version || '未知'}${canUpgrade ? ` (可更新至 v${APP_VERSION})` : ''}`}
                    >
                      v{stats?.agent_version || '--'}
                    </span>
                  </div>
                  <div className="text-2xs text-slate-500 dark:text-slate-400 font-mono truncate text-right" title={`完整时间: ${lastReport.full}`}>
                    运行 {formatUptime(stats?.uptime_seconds ?? 0)} &bull; 上报 {lastReport.relative}
                  </div>
                </div>
              </>
            )}

            {drawerTab === 'proxy' && (
              <>
                {/* 代理核心服务与节点 */}
                <div>
                  <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-2 flex items-center justify-between">
                    <span>代理服务</span>
                    {node && (
                      <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-full text-2xs font-medium glass-seg text-slate-700 dark:text-slate-300">
                        <span
                          className={`w-1.5 h-1.5 rounded-full ${
                            node.is_running ? 'bg-ok' : 'bg-slate-400 dark:bg-slate-500'
                          }`}
                        />
                        <span>{node.is_running ? '运行中' : '已停止'}</span>
                      </span>
                    )}
                  </div>

                  {node ? (
                    <div className="space-y-3">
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
                              <div className="font-mono text-slate-800 dark:text-slate-200 font-semibold mt-0.5">
                                :{privacyMode ? MASKED_PORT : proxyNode.listen_port}
                                {proxyNode.port_hopping && !privacyMode && (
                                  <span className="ml-1.5 text-2xs font-normal text-accent">
                                    (跳跃 {proxyNode.port_hopping})
                                  </span>
                                )}
                              </div>
                            </div>
                          ))}
                        </div>
                        <div className="text-2xs text-slate-500 dark:text-slate-400">核心：{node.core === 'sing-box' ? 'sing-box' : 'Xray-core'}</div>
                      </div>

                      {node.server_name && (
                        <div className="text-xs">
                          <div className="text-2xs text-slate-500 dark:text-slate-400">伪装域名 (Reality SNI)</div>
                          <div className="font-mono text-accent truncate mt-0.5">
                            {privacyMode ? maskDomain(node.server_name) : node.server_name}
                          </div>
                        </div>
                      )}

                      <div className="pt-2 border-t border-slate-200/80 dark:border-slate-800/60 flex flex-wrap gap-2">
                        <button
                          type="button"
                          onClick={() => onToggleXray(item, node.is_running ? 'stop' : 'start')}
                          className={`px-3 py-1.5 rounded-full text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer glass-btn ${
                            node.is_running ? 'hover:text-bad' : 'hover:text-ok'
                          }`}
                        >
                          {node.is_running ? (
                            <>
                              <Pause size={12} />
                              <span>停止</span>
                            </>
                          ) : (
                            <>
                              <Play size={12} />
                              <span>启动</span>
                            </>
                          )}
                        </button>

                        <button
                          type="button"
                          onClick={() => onToggleXray(item, 'restart')}
                          className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-warn transition flex items-center space-x-1.5 cursor-pointer"
                          title="重载或重启代理核心"
                        >
                          <RotateCw size={12} />
                          <span>重启</span>
                        </button>

                        <button
                          type="button"
                          onClick={() => onManageXrayConfig(item)}
                          className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition flex items-center space-x-1.5 cursor-pointer"
                        >
                          <FileCode size={12} />
                          <span>配置</span>
                        </button>

                        <button
                          type="button"
                          onClick={() => onDeploy(item)}
                          className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-accent transition flex items-center space-x-1.5 cursor-pointer"
                          title="重新配置或切换核心"
                        >
                          <Settings size={12} className="text-accent" />
                          <span>重装核心</span>
                        </button>

                        {onOpenWARP && (
                          <button
                            type="button"
                            onClick={() => onOpenWARP(item)}
                            className={`px-3 py-1.5 rounded-full text-xs font-medium border transition flex items-center space-x-1.5 cursor-pointer ${
                              s.warp_enabled
                                ? 'bg-accent/15 border-accent/40 text-accent'
                                : 'glass-btn text-slate-700 dark:text-slate-200'
                            }`}
                            title="配置出站 WARP 分流"
                          >
                            <ShieldCheck size={12} className={s.warp_enabled ? 'text-accent' : ''} />
                            <span>{s.warp_enabled ? 'WARP 已开启' : 'WARP'}</span>
                          </button>
                        )}
                      </div>
                    </div>
                  ) : (
                    <div className="glass-section border-dashed rounded-[14px] p-4 text-center space-y-2.5">
                      <ShieldCheck size={24} className="text-slate-400 dark:text-slate-600 mx-auto" />
                      <div className="text-xs text-slate-600 dark:text-slate-300 font-medium">尚未部署代理节点</div>
                      <div className="flex items-center justify-center space-x-2 pt-1">
                        <button
                          type="button"
                          onClick={() => onDeploy(item)}
                          className="px-3.5 py-1.5 rounded-full bg-accent hover:bg-accent/90 text-white text-xs font-medium transition cursor-pointer"
                        >
                          部署代理核心
                        </button>
                        {onOpenWARP && (
                          <button
                            type="button"
                            onClick={() => onOpenWARP(item)}
                            className="px-3 py-1.5 rounded-full glass-btn text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
                          >
                            {s.warp_enabled ? 'WARP 已开启' : '预配置 WARP'}
                          </button>
                        )}
                      </div>
                    </div>
                  )}
                </div>

                {/* Network Diagnostic Tools */}
                <div>
                  <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-2">
                    网络测试与出网控制
                  </div>
                  <div className="border-y border-slate-200 dark:border-slate-800 divide-y divide-slate-200 dark:divide-slate-800">
                {/* IP Quality & Songzhong Probe */}
                {onCheckIPQuality && (
                  <div className="py-3 flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <Globe size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">IP 质量检测</div>
                        <div className="text-2xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          流媒体解锁与风控评估
                        </div>
                      </div>
                    </div>
                    <button
                      onClick={() => onCheckIPQuality(item)}
                      className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer shrink-0"
                    >
                      开始检测
                    </button>
                  </div>
                )}

                {/* NodeQuality (NQ) Benchmark */}
                {onRunNQTest && (
                  <div className="py-3 flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <Cpu size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">NodeQuality 网络与性能测试</div>
                        <div className="text-2xs text-slate-600 dark:text-slate-400 truncate mt-0.5">
                          硬件、IP 质量、网络测速与三网回程测试
                        </div>
                      </div>
                    </div>
                    <button
                      type="button"
                      onClick={() => onRunNQTest(item)}
                      className="min-h-8 px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer shrink-0"
                    >
                      开始测试
                    </button>
                  </div>
                )}

                {/* Use the protocol-aware probe for Xray nodes and TCP port checks elsewhere. */}
                {canCheckConnectivity && (
                  <div className="py-3 flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <Activity size={16} className="text-slate-500 dark:text-slate-400 shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white">节点连通性测试</div>
                        <div className="text-2xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          {useProtocolProbe ? '代理出网与直连握手' : 'TCP / UDP 端口监听'}
                        </div>
                      </div>
                    </div>
                    <button
                      type="button"
                      onClick={() => {
                        if (useProtocolProbe && item.node?.is_running !== false) onProbeXray?.(item);
                        else onCheckPortConnectivity?.(item);
                      }}
                      className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer shrink-0"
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
                                    className={`text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-white/55 dark:bg-white/[0.08] shrink-0 ${
                                      checkingGFW
                                        ? 'text-accent font-medium'
                                        : statusV4 === 'blocked'
                                        ? 'text-bad font-medium'
                                        : statusV4 === 'normal'
                                        ? 'text-ok font-normal'
                                        : 'text-slate-500 dark:text-slate-400'
                                    }`}
                                  >
                                    v4: {checkingGFW ? '检测中...' : statusV4 === 'blocked' ? '被阻断' : statusV4 === 'normal' ? '通畅' : '未检测'}
                                  </span>
                                )}
                                {hasV6 && (
                                  <span
                                    className={`text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-white/55 dark:bg-white/[0.08] shrink-0 ${
                                      checkingGFW
                                        ? 'text-accent font-medium'
                                        : statusV6 === 'blocked'
                                        ? 'text-bad font-medium'
                                        : statusV6 === 'normal'
                                        ? 'text-ok font-normal'
                                        : 'text-slate-500 dark:text-slate-400'
                                    }`}
                                  >
                                    v6: {checkingGFW ? '检测中...' : statusV6 === 'blocked' ? '被阻断' : statusV6 === 'normal' ? '通畅' : '未检测'}
                                  </span>
                                )}
                                {!hasV4 && !hasV6 && domain && (
                                  <span
                                    className={`text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-white/55 dark:bg-white/[0.08] shrink-0 ${
                                      checkingGFW
                                        ? 'text-accent font-medium'
                                        : domainStatus === 'blocked'
                                        ? 'text-bad font-medium'
                                        : domainStatus === 'normal'
                                        ? 'text-ok font-normal'
                                        : 'text-slate-500 dark:text-slate-400'
                                    }`}
                                  >
                                    目标: {checkingGFW ? '检测中...' : domainStatus === 'blocked' ? '被阻断' : domainStatus === 'normal' ? '通畅' : '未检测'}
                                  </span>
                                )}
                                {!hasV4 && !hasV6 && !domain && (
                                  <span className="text-2xs px-1.5 py-0.5 rounded-xs border border-slate-200 dark:border-slate-700/60 bg-white/55 dark:bg-white/[0.08] text-slate-400 shrink-0">
                                    未配置目标 IP
                                  </span>
                                )}
                              </>
                            );
                          })()}
                        </div>
                        <div className="text-2xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          独立探测 IPv4 / IPv6 阻断状态
                        </div>
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={checkingGFW}
                      onClick={() => handleCheckGFW()}
                      className="px-2.5 py-1.5 rounded-md bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shrink-0 disabled:opacity-50 flex items-center gap-1.5 shadow-xs"
                    >
                      {checkingGFW ? (
                        <>
                          <Loader2 size={13} className="animate-spin text-accent" />
                          <span>检测中...</span>
                        </>
                      ) : (
                        <span>开始检测</span>
                      )}
                    </button>
                  </div>
                  {gfwProxyWarning && (
                    <div className="text-xs px-2.5 py-2 rounded-sm border border-slate-200 dark:border-slate-800 bg-white/50 dark:bg-white/[0.05] text-slate-700 dark:text-slate-300 leading-relaxed space-y-1.5">
                      <div>
                        <span className="font-semibold text-warn mr-1.5">代理环境提醒</span>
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
                            void copyToClipboard(lines.join('\n'));
                            setCopiedDirectRules(true);
                            setTimeout(() => setCopiedDirectRules(false), 2000);
                          }}
                          className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-sm bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 transition cursor-pointer"
                        >
                          {copiedDirectRules ? (
                            <>
                              <Check size={12} className="shrink-0 text-ok" />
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
                          className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-sm bg-accent/10 hover:bg-accent/15 dark:hover:bg-accent/15 border border-accent/25 text-accent font-medium transition cursor-pointer disabled:opacity-50"
                        >
                          <Zap size={12} className="shrink-0" />
                          <span>已配置直连，强制继续检测</span>
                        </button>
                      </div>
                    </div>
                  )}
                  {gfwFeedback && (
                    <div className="text-xs px-2.5 py-1.5 rounded-sm border border-slate-200 dark:border-slate-800 bg-white/50 dark:bg-white/[0.05] text-slate-700 dark:text-slate-300 font-medium">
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
                        <div className="text-2xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          按协议栈阻断出站，不影响入站与面板通信
                        </div>
                      </div>
                    </div>
                    {ipStackLoading && (
                      <Loader2 size={13} className="animate-spin text-accent shrink-0" />
                    )}
                  </div>

                  {!ipStackLoading && !ipStack && (
                    <div className="text-2xs text-slate-400 dark:text-slate-500 py-1">
                      暂未获取到网卡出网状态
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
                          className="flex items-center justify-between gap-2 px-3 py-2 rounded-md glass-section"
                        >
                          <div className="flex items-center gap-2 min-w-0 flex-wrap">
                            <span
                              className={`inline-block w-1.5 h-1.5 rounded-full shrink-0 ${
                                !state.supported
                                  ? 'bg-slate-300 dark:bg-slate-600'
                                  : state.enabled
                                    ? 'bg-ok'
                                    : 'bg-bad'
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
                                    ? 'text-ok font-medium'
                                    : 'text-bad font-medium'
                              }`}
                            >
                              {!state.supported ? '不支持' : state.enabled ? '正常出网' : '已禁用出网'}
                            </span>
                            {state.control_channel && (
                              <span className="text-2xs px-1.5 py-0.5 rounded-xs bg-white/55 dark:bg-white/[0.08] text-warn border border-slate-200 dark:border-slate-700 font-medium shrink-0">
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
                                ? 'bg-white/70 dark:bg-white/10 hover:bg-bad/10 text-bad border-slate-200 dark:border-slate-700'
                                : 'bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border-slate-200 dark:border-slate-700'
                            }`}
                          >
                            {ipStackBusy === key ? '处理中...' : state.enabled ? '禁用出网' : '恢复出网'}
                          </button>
                        </div>
                      ))}
                    </div>
                  )}

                  {ipStackFeedback && (
                    <div className="text-2xs text-slate-600 dark:text-slate-300 bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 leading-relaxed">
                      {ipStackFeedback}
                    </div>
                  )}
                </div>

                {/* China Route Test (9929, 4837, CN2 GIA, CMIN2) */}
                <div className="py-3 flex flex-col space-y-2">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <GitFork size={16} className="text-accent shrink-0" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-slate-800 dark:text-white flex flex-wrap items-center gap-1.5">
                          <span>三网回程线路测试</span>
                          {routeSummary && (
                            <span className={`max-w-full truncate text-2xs px-1.5 py-0.5 rounded-sm border font-medium ${
                              routeSummary.includes('9929') || routeSummary.includes('CN2') || routeSummary.includes('CMIN2')
                                ? 'bg-white/55 dark:bg-white/[0.08] text-ok border-slate-200 dark:border-slate-700'
                                : 'bg-white/55 dark:bg-white/[0.08] text-accent border-slate-200 dark:border-slate-700'
                            }`}>
                              {routeSummary}
                            </span>
                          )}
                        </div>
                        <div className="text-2xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          三网去回程路由与骨干网检测
                        </div>
                      </div>
                    </div>
                    <button
                      onClick={() => onTestRoute?.(item)}
                      className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer shrink-0 flex items-center gap-1.5"
                    >
                      <span>{routeSummary ? '查看线路' : '测试线路'}</span>
                    </button>
                  </div>
                </div>
              </div>
            </div>

                {/* 插件功能与扩展 */}
                {drawerActions.length > 0 && (
                  <div className="space-y-2">
                    <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 flex items-center justify-between">
                      <div className="flex items-center space-x-1.5">
                        <Boxes size={14} className="text-accent" />
                        <span>插件扩展</span>
                      </div>
                      <span className="text-2xs text-slate-400 dark:text-slate-500 font-mono">
                        {drawerActions.length} 个扩展
                      </span>
                    </div>
                    <div className="p-3 rounded-[14px] glass-section flex flex-wrap gap-2">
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
              </>
            )}

            {drawerTab === 'maint' && (
              <>
                {/* 日常维护 */}
                <div className="p-4 rounded-[14px] glass-section space-y-3">
                  <div className="text-sm font-semibold text-slate-800 dark:text-white">日常维护</div>

                  <div className="py-2 border-b border-slate-200/70 dark:border-white/10 flex flex-col space-y-2">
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
                        className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer shrink-0 disabled:opacity-50 flex items-center gap-1.5"
                      >
                        {cleaningDisk ? (
                          <>
                            <Loader2 size={13} className="animate-spin text-accent" />
                            <span>清理中...</span>
                          </>
                        ) : (
                          <span>清理磁盘</span>
                        )}
                      </button>
                    </div>
                    {cleanFeedback && (
                      <div className={`text-xs px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-white/50 dark:bg-white/[0.05] ${
                        cleanFeedback.isError
                          ? 'text-bad font-medium'
                          : 'text-ok font-medium'
                      }`}>
                        {cleanFeedback.text}
                      </div>
                    )}
                  </div>

                  <div className="flex flex-wrap gap-2">
                    <button
                      type="button"
                      onClick={handleToggleReinstallCmd}
                      className={`px-3 py-1.5 rounded-full text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                        showReinstallCmd
                          ? 'bg-accent/15 text-accent border border-accent/30'
                          : 'glass-btn text-slate-700 dark:text-slate-200'
                      }`}
                      title="查看重新接入命令"
                    >
                      <Terminal size={12} className="text-accent" />
                      <span>接入命令</span>
                    </button>
                    {onOpenLogs && (
                      <button
                        type="button"
                        onClick={() => onOpenLogs(item, node ? 'xray' : 'agent')}
                        className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 transition flex items-center space-x-1.5 cursor-pointer"
                        title="查看代理核心与探针日志"
                      >
                        <FileText size={12} className="text-accent" />
                        <span>查看日志</span>
                      </button>
                    )}
                    {onOpenTerminalShare && (
                      <button
                        type="button"
                        onClick={() => onOpenTerminalShare(item)}
                        className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-accent transition flex items-center space-x-1.5 cursor-pointer"
                        title="生成临时终端分享链接"
                      >
                        <Share2 size={12} className="text-accent" />
                        <span>分享终端</span>
                      </button>
                    )}
                    {canUpgrade && (
                      <button
                        type="button"
                        onClick={() => onUpgradeAgent(item)}
                        className="px-3 py-1.5 rounded-full bg-warn/10 hover:bg-warn/15 text-xs font-medium text-warn border border-warn/25 transition flex items-center space-x-1.5 cursor-pointer shrink-0"
                        title={`更新探针至 v${APP_VERSION}`}
                      >
                        <ArrowUpCircle size={12} className="text-warn" />
                        <span>更新探针</span>
                      </button>
                    )}
                  </div>

                  {/* Re-onboard / Reinstall Command Panel (Bound to current server.id) */}
                  {showReinstallCmd && (
                    <div className="p-3 rounded-[12px] bg-white/70 dark:bg-white/10 border border-slate-200 dark:border-slate-800 space-y-2 text-xs">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center space-x-2 min-w-0">
                          <span className="font-semibold text-slate-900 dark:text-white shrink-0">重新接入当前节点</span>
                          <code className="font-mono text-xs text-slate-500 dark:text-slate-400 truncate select-all">{s.id}</code>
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
                          <Loader2 size={12} className="animate-spin text-accent" />
                          <span>正在生成节点绑定命令...</span>
                        </div>
                      ) : reinstallError ? (
                        <div className="text-2xs text-bad">{reinstallError}</div>
                      ) : reinstallInfo ? (() => {
                        const cmds = buildAgentInstallCommands({
                          serverUrl: reinstallInfo.server_url || window.location.origin,
                          secret: reinstallInfo.secret,
                          nodeId: s.id,
                          useSudo: reinstallSudo,
                          stealthReport: Boolean(s.stealth_report),
                          stealthNoTunnel: Boolean(s.stealth_no_tunnel),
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
                                <div className="flex items-center bg-white/55 dark:bg-white/[0.06] border border-slate-200 dark:border-slate-800 rounded-sm p-0.5 text-2xs">
                                  {(['curl', 'wget', 'docker'] as const).map((tool) => (
                                    <button
                                      key={tool}
                                      type="button"
                                      onClick={() => setReinstallTool(tool)}
                                      className={`px-2 py-0.5 rounded-sm transition-colors cursor-pointer ${
                                        reinstallTool === tool
                                          ? 'bg-white/70 dark:bg-white/10 text-accent font-semibold'
                                          : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                                      }`}
                                    >
                                      {tool === 'curl' ? 'curl' : tool === 'wget' ? 'wget' : 'Docker'}
                                    </button>
                                  ))}
                                </div>
                                <label
                                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-600 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer select-none"
                                  title="勾选后使用 sudo 安装，远程终端将自动复用当前登录用户权限"
                                >
                                  <input
                                    type="checkbox"
                                    checked={reinstallSudo}
                                    onChange={(e) => setReinstallSudo(e.target.checked)}
                                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                                  />
                                  <span>使用 sudo</span>
                                </label>
                              </div>
                              <button
                                type="button"
                                onClick={() => {
                                  void copyToClipboard(cmdText);
                                  setReinstallCopied(true);
                                  setTimeout(() => setReinstallCopied(false), 2000);
                                }}
                                className="text-accent hover:text-accent flex items-center space-x-1 text-2xs font-medium cursor-pointer"
                              >
                                {reinstallCopied ? (
                                  <>
                                    <Check size={12} className="text-ok" />
                                    <span className="text-ok">已复制</span>
                                  </>
                                ) : (
                                  <>
                                    <Copy size={12} />
                                    <span>复制命令</span>
                                  </>
                                )}
                              </button>
                            </div>
                            <div className="bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-sm p-2 font-mono text-xs text-slate-700 dark:text-slate-300 break-all select-all leading-relaxed">
                              {cmdText}
                            </div>
                          </div>
                        );
                      })() : null}
                    </div>
                  )}
                </div>

                {/* 危险操作隔离区 */}
                <div className="p-4 rounded-[14px] glass-section border-bad/45 space-y-3">
                  <div className="text-sm font-semibold text-bad">危险操作</div>

                  {powerFeedback && (
                    <div
                      className={`text-xs px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 ${
                        powerFeedback.isError ? 'text-bad font-medium' : 'text-ok font-medium'
                      }`}
                    >
                      {powerFeedback.text}
                    </div>
                  )}

                  <div className="flex flex-wrap items-center gap-2">
                    {node && (
                      <button
                        type="button"
                        onClick={() => onUninstallXray(item)}
                        className="px-3 py-1.5 rounded-full glass-btn text-bad border-bad/35 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer"
                      >
                        <Trash2 size={12} />
                        <span>卸载代理</span>
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={powerLoading !== null || !isOnline}
                      onClick={() => handleRequestPower('reboot')}
                      className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-warn transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                      title={!isOnline ? '主机已离线，无法下发电源指令' : '重启主机'}
                    >
                      <RotateCw size={12} className={powerLoading === 'reboot' ? 'animate-spin' : ''} />
                      <span>重启主机</span>
                    </button>
                    <button
                      type="button"
                      disabled={powerLoading !== null || !isOnline}
                      onClick={() => handleRequestPower('shutdown')}
                      className="px-3 py-1.5 rounded-full glass-btn text-xs font-medium text-bad transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                      title={!isOnline ? '主机已离线，无法下发电源指令' : '关闭主机'}
                    >
                      <Power size={12} className={powerLoading === 'shutdown' ? 'animate-spin' : ''} />
                      <span>安全关机</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => onDelete(item)}
                      disabled={isDeleting}
                      className="px-3.5 py-1.5 rounded-full bg-bad hover:bg-bad/90 text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed ml-auto"
                    >
                      {isDeleting ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}
                      <span>{isDeleting ? '删除中...' : '删除主机'}</span>
                    </button>
                  </div>
                </div>
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
