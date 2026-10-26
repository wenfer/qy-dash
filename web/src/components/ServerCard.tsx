import React, { useState } from 'react';
import { ServerWithStats } from '../types';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import {
  formatBytes,
  formatSpeed,
  formatUptime,
  getLatencyBadge,
  formatNetworkType,
  getServerIPs,
  isServerOnline,
  getLastReportInfo,
  formatNodeName,
  formatOS,
  formatArch,
} from '../utils/format';
import { flagWithFallback } from '../utils/geo';
import {
  Edit2,
  Trash2,
  RotateCw,
  SquareTerminal,
  Plus,
  Copy,
  Check,
  Cpu,
  HardDrive,
  Layers,
  ArrowUpCircle,
  SlidersHorizontal,
  FileText,
  Zap,
  WifiOff,
  Clock,
} from 'lucide-react';

interface ServerCardProps {
  item: ServerWithStats;
  onDeploy: (item: ServerWithStats) => void;
  onShowQR: (item: ServerWithStats) => void;
  onEdit: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
  onOpenTTY: (item: ServerWithStats) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUninstallXray: (item: ServerWithStats) => void;
  onManageXrayConfig: (item: ServerWithStats) => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onCheckIPQuality?: (item: ServerWithStats) => void;
  onCheckPortConnectivity?: (item: ServerWithStats) => void;
  onProbeXray?: (item: ServerWithStats) => void;
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'deploy' | 'agent' | 'system') => void;
  onOpenDrawer: (item: ServerWithStats) => void;
  /** serverID currently being torn down; its delete button shows a spinner. */
  purgingId?: string | null;
}

export const ServerCard: React.FC<ServerCardProps> = ({
  item,
  onDeploy,
  onShowQR,
  onEdit,
  onDelete,
  onOpenTTY,
  onToggleXray,
  onUninstallXray,
  onManageXrayConfig,
  onUpgradeAgent,
  onCheckIPQuality,
  onCheckPortConnectivity,
  onProbeXray,
  onOpenLogs,
  onOpenDrawer,
  purgingId,
}) => {
  const { server: s, stats, node } = item;
  const isOnline = isServerOnline(s, stats);
  const lastReport = getLastReportInfo(s, stats);
  const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1, isOnline);
  const ips = getServerIPs(s);
  const canUpgrade = isAgentUpgradable(APP_VERSION, stats?.agent_version);
  const [copiedField, setCopiedField] = useState<'ipv4' | 'ipv6' | 'domain' | null>(null);

  const handleCopy = (e: React.MouseEvent, field: 'ipv4' | 'ipv6' | 'domain', text: string) => {
    e.stopPropagation();
    if (!text) return;
    navigator.clipboard.writeText(text);
    setCopiedField(field);
    setTimeout(() => setCopiedField(null), 1800);
  };

  // Progress bar colors
  const cpuPercent = stats?.cpu_percent ?? 0;
  const cpuBarColor =
    cpuPercent > 85 ? 'bg-rose-500' : cpuPercent > 70 ? 'bg-amber-400' : 'bg-sky-400';

  const memPercent = stats?.mem_percent ?? 0;
  const memBarColor =
    memPercent > 85 ? 'bg-rose-500' : memPercent > 70 ? 'bg-amber-400' : 'bg-emerald-400';

  const diskPercent = stats?.disk_percent ?? 0;
  const diskBarColor =
    diskPercent > 85 ? 'bg-rose-500' : diskPercent > 70 ? 'bg-amber-400' : 'bg-sky-400';

  const netTypeLabel = formatNetworkType(s.network_type, s.nat_port_range);

  return (
    <div
      className={`rounded-lg p-3 flex flex-col justify-between transition-colors duration-150 group relative shadow-sm ${
        isOnline
          ? 'bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700/90'
          : 'bg-rose-50/40 dark:bg-slate-900/90 border border-rose-200 dark:border-rose-900/60 hover:border-rose-300 dark:hover:border-rose-800/80'
      }`}
    >
      <div>
        {/* Top Header: Name, Status Indicator, Badges & Host Actions */}
        <div className="flex items-center justify-between mb-2">
          <div className="flex items-center space-x-1.5 min-w-0 pr-1">
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                isOnline ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-rose-500'
              }`}
            />
            <h3
              className={`font-bold text-sm tracking-tight truncate ${
                isOnline ? 'text-slate-900 dark:text-white' : 'text-slate-700 dark:text-slate-200'
              }`}
              title={s.name}
            >
              {s.name}
            </h3>
            <span
              aria-hidden="true"
              className="text-xs leading-none shrink-0"
              title={s.country_name ? `归属地：${s.country_name}` : '尚未解析归属地'}
            >
              {flagWithFallback(s.country_code)}
            </span>
            {!isOnline && (
              <span
                className="inline-flex items-center space-x-1 text-[10px] font-semibold px-1.5 py-0.5 rounded bg-rose-50 dark:bg-slate-850 text-rose-600 dark:text-rose-400 border border-rose-200 dark:border-rose-800/80 shrink-0"
                title={`主机已离线，最后上报时间: ${lastReport.full}`}
              >
                <WifiOff size={10} />
                <span>离线</span>
              </span>
            )}
          </div>

          <div className="flex items-center space-x-1 shrink-0">
            {isOnline && (
              <span
                className={`text-[10px] font-mono font-medium px-1.5 py-0.5 rounded border ${latencyBadge.className}`}
              >
                {latencyBadge.text}
              </span>
            )}
            <span
              className="text-[10px] font-medium px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-850 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-750"
              title={`网络类型: ${s.network_type}`}
            >
              {netTypeLabel}
            </span>
            <div className="flex items-center space-x-0.5 ml-0.5 pl-1 border-l border-slate-200 dark:border-slate-800">
              {canUpgrade && (
                <button
                  onClick={() => onUpgradeAgent(item)}
                  className="p-1 text-amber-500 dark:text-amber-400 hover:text-amber-600 dark:hover:text-amber-300 rounded hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                  title={`发现新版本 Agent (当前: v${stats?.agent_version} ➔ 最新: v${APP_VERSION})`}
                >
                  <ArrowUpCircle size={11} />
                </button>
              )}
              <button
                onClick={() => onEdit(item)}
                className="p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 rounded hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                title="编辑主机"
              >
                <Edit2 size={11} />
              </button>
              <button
                onClick={() => onDelete(item)}
                disabled={purgingId === s.id}
                className="p-1 text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 rounded hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                title="卸载并删除主机（清理 Xray、Agent 探针与 DNS 解析）"
              >
                {purgingId === s.id ? (
                  <RotateCw size={11} className="animate-spin" />
                ) : (
                  <Trash2 size={11} />
                )}
              </button>
            </div>
          </div>
        </div>

        {/* 离线状态提示与最后上报时间横幅 */}
        {!isOnline && (
          <div className="bg-rose-50/80 dark:bg-slate-950/70 border border-rose-200 dark:border-slate-800 rounded-md px-2 py-1 flex items-center justify-between text-xs mb-2">
            <div className="flex items-center space-x-1 min-w-0">
              <WifiOff size={11} className="text-rose-500 dark:text-rose-400 shrink-0" />
              <span className="font-semibold text-rose-600 dark:text-rose-400 text-[11px]">主机已失联</span>
            </div>
            <div
              className="text-[10px] text-slate-500 dark:text-slate-400 font-mono flex items-center space-x-1 shrink-0 ml-1"
              title={`离线前最后上报时间: ${lastReport.full}`}
            >
              <Clock size={10} className="text-slate-400 dark:text-slate-500 shrink-0" />
              <span>{lastReport.relative}</span>
            </div>
          </div>
        )}

        {/* Network Addresses Block (IPv4 & IPv6 with individual copy buttons) */}
        <div className="bg-slate-50/70 dark:bg-slate-950/40 rounded-md p-2 border border-slate-200/80 dark:border-slate-800/70 mb-2 space-y-1">
          {/* IPv4 Display & Copy */}
          {ips.ipv4 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-1.5 min-w-0">
                <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-sky-50 dark:bg-slate-800 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-slate-750 shrink-0">
                  IPv4
                </span>
                <span className="font-mono text-slate-800 dark:text-slate-200 truncate select-all text-[11px]" title={ips.ipv4}>
                  {ips.ipv4}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv4', ips.ipv4)}
                className="ml-1 p-0.5 rounded text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-200/60 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制 IPv4 地址"
              >
                {copiedField === 'ipv4' ? (
                  <Check size={10} className="text-emerald-500 dark:text-emerald-400" />
                ) : (
                  <Copy size={10} />
                )}
              </button>
            </div>
          )}

          {/* IPv6 Display & Copy */}
          {ips.ipv6 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-1.5 min-w-0">
                <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-emerald-50 dark:bg-slate-800 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-slate-750 shrink-0">
                  IPv6
                </span>
                <span className="font-mono text-slate-800 dark:text-slate-200 truncate select-all text-[10px]" title={ips.ipv6}>
                  {ips.ipv6}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv6', ips.ipv6)}
                className="ml-1 p-0.5 rounded text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-200/60 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制 IPv6 地址"
              >
                {copiedField === 'ipv6' ? (
                  <Check size={10} className="text-emerald-500 dark:text-emerald-400" />
                ) : (
                  <Copy size={10} />
                )}
              </button>
            </div>
          )}

          {/* Fallback Domain Display */}
          {ips.domain && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-1.5 min-w-0">
                <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-750 shrink-0">
                  域名
                </span>
                <span className="font-mono text-slate-800 dark:text-slate-200 truncate select-all text-[11px]" title={ips.domain}>
                  {ips.domain}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'domain', ips.domain)}
                className="ml-1 p-0.5 rounded text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-200/60 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制域名"
              >
                {copiedField === 'domain' ? (
                  <Check size={10} className="text-emerald-500 dark:text-emerald-400" />
                ) : (
                  <Copy size={10} />
                )}
              </button>
            </div>
          )}

          {/* Hardware Specs & Uptime Row */}
          <div className="flex items-center justify-between text-[10px] text-slate-500 dark:text-slate-400 pt-1 mt-0.5 border-t border-slate-200/80 dark:border-slate-800/60">
            <span
              className="truncate min-w-0 flex-1 mr-1"
              title={`${stats?.os || 'Linux'}${stats?.arch ? ` (${stats.arch})` : ''}${stats?.cpu_model ? ` | ${stats.cpu_model}` : ''}${stats?.cpu_cores ? ` (${stats.cpu_cores}C)` : ''}`}
            >
              {[
                stats?.arch ? `${formatOS(stats?.os)} ${formatArch(stats?.arch)}` : formatOS(stats?.os),
                stats?.cpu_cores ? `${stats.cpu_cores}核` : '',
              ]
                .filter(Boolean)
                .join(' • ')}
            </span>
            <div className="flex items-center space-x-1.5 shrink-0 text-slate-500 dark:text-slate-400">
              <span
                className={`text-[9px] font-mono px-1 py-0.2 rounded ${
                  canUpgrade
                    ? 'bg-amber-50 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-amber-200 dark:border-slate-700'
                    : 'bg-slate-100 dark:bg-slate-800/90 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-750'
                }`}
                title={`当前探针 Agent 运行版本: v${stats?.agent_version || '未知'}${canUpgrade ? ` (可升级至 v${APP_VERSION})` : ''}`}
              >
                v{stats?.agent_version || '--'}
              </span>
              {isOnline ? (
                <span title={`最近一次正常状态上报: ${lastReport.full}`}>
                  {formatUptime(stats?.uptime_seconds ?? 0)}
                </span>
              ) : (
                <span className="text-rose-500 dark:text-rose-400 text-[9px]" title={`离线前最后上报: ${lastReport.full}`}>
                  {lastReport.relative}
                </span>
              )}
            </div>
          </div>
        </div>

        {/* High-Density 3-Column Resource Telemetry (CPU / 内存 / 磁盘) */}
        <div className={`bg-slate-50/70 dark:bg-slate-950/35 rounded-md p-2 border border-slate-200/80 dark:border-slate-800/60 mb-2 ${isOnline ? '' : 'opacity-65'}`}>
          <div className="grid grid-cols-3 gap-2">
            {/* CPU */}
            <div className="text-left">
              <div className="flex items-center justify-between text-[10px] text-slate-600 dark:text-slate-300 mb-0.5">
                <span className="flex items-center space-x-1 font-medium">
                  <Cpu size={10} className={isOnline ? "text-sky-500 dark:text-sky-400" : "text-slate-400 dark:text-slate-500"} />
                  <span>CPU</span>
                </span>
                <span className="font-mono tabular-nums text-slate-800 dark:text-slate-200 text-[10px]">
                  {cpuPercent.toFixed(0)}%
                </span>
              </div>
              <div className="w-full bg-slate-200 dark:bg-slate-800/90 rounded-sm h-1 overflow-hidden">
                <div
                  className={`h-1 rounded-sm transition-[width] duration-150 ease-out ${isOnline ? cpuBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                  style={{ width: `${Math.min(100, Math.max(0, cpuPercent))}%` }}
                />
              </div>
            </div>

            {/* Memory */}
            <div className="text-left" title={`内存: ${formatBytes(stats?.mem_used ?? 0)} / ${formatBytes(stats?.mem_total ?? 0)}`}>
              <div className="flex items-center justify-between text-[10px] text-slate-600 dark:text-slate-300 mb-0.5">
                <span className="flex items-center space-x-1 font-medium">
                  <Layers size={10} className={isOnline ? "text-emerald-500 dark:text-emerald-400" : "text-slate-400 dark:text-slate-500"} />
                  <span>内存</span>
                </span>
                <span className="font-mono tabular-nums text-slate-800 dark:text-slate-200 text-[10px]">
                  {(stats?.mem_percent ?? 0).toFixed(0)}%
                </span>
              </div>
              <div className="w-full bg-slate-200 dark:bg-slate-800/90 rounded-sm h-1 overflow-hidden">
                <div
                  className={`h-1 rounded-sm transition-[width] duration-150 ease-out ${isOnline ? memBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                  style={{ width: `${Math.min(100, Math.max(0, stats?.mem_percent ?? 0))}%` }}
                />
              </div>
              <div className="text-[9px] text-slate-500 dark:text-slate-400 font-mono truncate mt-0.5">
                {formatBytes(stats?.mem_used ?? 0)}
              </div>
            </div>

            {/* Disk */}
            <div className="text-left" title={`磁盘: ${formatBytes(stats?.disk_used ?? 0)} / ${formatBytes(stats?.disk_total ?? 0)}`}>
              <div className="flex items-center justify-between text-[10px] text-slate-600 dark:text-slate-300 mb-0.5">
                <span className="flex items-center space-x-1 font-medium">
                  <HardDrive size={10} className="text-slate-400 dark:text-slate-500" />
                  <span>磁盘</span>
                </span>
                <span className="font-mono tabular-nums text-slate-800 dark:text-slate-200 text-[10px]">
                  {(stats?.disk_percent ?? 0).toFixed(0)}%
                </span>
              </div>
              <div className="w-full bg-slate-200 dark:bg-slate-800/90 rounded-sm h-1 overflow-hidden">
                <div
                  className={`h-1 rounded-sm transition-[width] duration-150 ease-out ${isOnline ? diskBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                  style={{ width: `${Math.min(100, Math.max(0, stats?.disk_percent ?? 0))}%` }}
                />
              </div>
              <div className="text-[9px] text-slate-500 dark:text-slate-400 font-mono truncate mt-0.5 flex items-center justify-between">
                <span>{formatBytes(stats?.disk_used ?? 0)}</span>
                {s.network_type === 'ipv4_nat' && (
                  <span className="text-[8px] text-slate-400 dark:text-slate-500 font-sans" title="NAT 小盘自动守护">
                    瘦身
                  </span>
                )}
              </div>
            </div>
          </div>
        </div>

        {/* Real-time Network Rates */}
        <div className={`grid grid-cols-2 gap-1.5 text-xs bg-slate-50/70 dark:bg-slate-950/40 p-2 rounded-md border border-slate-200/80 dark:border-slate-800/60 mb-2 ${isOnline ? '' : 'opacity-65'}`}>
          <div>
            <div className={`${isOnline ? 'text-emerald-600 dark:text-emerald-400' : 'text-slate-400 dark:text-slate-500'} flex items-center text-[11px] font-semibold`}>
              <span className="mr-0.5">↑</span>
              <span className="font-mono tabular-nums">{formatSpeed(isOnline ? (stats?.net_upload_speed ?? 0) : 0)}</span>
            </div>
            <div className="text-[9px] text-slate-500 dark:text-slate-400 font-mono mt-0.5 truncate">
              出: <span className="tabular-nums text-slate-700 dark:text-slate-300">{formatBytes(stats?.net_total_sent ?? 0)}</span>
            </div>
          </div>
          <div>
            <div className={`${isOnline ? 'text-sky-600 dark:text-sky-400' : 'text-slate-400 dark:text-slate-500'} flex items-center text-[11px] font-semibold`}>
              <span className="mr-0.5">↓</span>
              <span className="font-mono tabular-nums">{formatSpeed(isOnline ? (stats?.net_download_speed ?? 0) : 0)}</span>
            </div>
            <div className="text-[9px] text-slate-500 dark:text-slate-400 font-mono mt-0.5 truncate">
              入: <span className="tabular-nums text-slate-700 dark:text-slate-300">{formatBytes(stats?.net_total_recv ?? 0)}</span>
            </div>
          </div>
        </div>
      </div>

      {/* Unified Action Deck: Web TTY & Extensions Drawer */}
      <div className="pt-2 border-t border-slate-200/80 dark:border-slate-800/80 flex items-center justify-between text-xs">
        <div className="flex items-center space-x-1.5 min-w-0">
          {/* TTY Terminal Trigger */}
          <button
            onClick={() => onOpenTTY(item)}
            disabled={!isOnline}
            className="px-2 py-1 text-xs rounded-md bg-slate-100 dark:bg-slate-850 hover:bg-slate-200/80 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-750 hover:border-slate-300 dark:hover:border-slate-700 transition flex items-center space-x-1 cursor-pointer hover:text-slate-900 dark:hover:text-white disabled:opacity-40 disabled:cursor-not-allowed shadow-sm shrink-0"
            title={isOnline ? "打开 Web TTY 交互终端" : "主机已离线，无法建立交互终端"}
          >
            <SquareTerminal size={12} className={isOnline ? "text-emerald-600 dark:text-emerald-400" : "text-slate-400 dark:text-slate-500"} />
            <span>终端</span>
          </button>

          {/* Logs Trigger */}
          {onOpenLogs && (
            <button
              onClick={() => onOpenLogs(item, node ? 'xray' : 'deploy')}
              className="px-1.5 py-1 text-xs rounded-md bg-slate-100 dark:bg-slate-850 hover:bg-slate-200/80 dark:hover:bg-slate-800 text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-slate-750 hover:border-slate-300 dark:hover:border-slate-700 transition flex items-center space-x-1 cursor-pointer shadow-sm shrink-0"
              title="查看节点服务与部署日志"
            >
              <FileText size={12} className="text-sky-600 dark:text-sky-400" />
              <span>日志</span>
            </button>
          )}

          {/* Quick Xray status indicator */}
          {node && (
            <button
              onClick={() => (onProbeXray ? onProbeXray(item) : onOpenDrawer(item))}
              className={`inline-flex items-center space-x-1 px-1.5 py-1 rounded-md text-[10px] font-mono border transition cursor-pointer shadow-sm truncate shrink-0 ${
                isOnline && node.is_running
                  ? 'bg-emerald-50 dark:bg-emerald-950/40 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/50 hover:bg-emerald-100 dark:hover:bg-emerald-900/60'
                  : 'bg-slate-100 dark:bg-slate-850 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-750 hover:bg-slate-200 dark:hover:bg-slate-800'
              }`}
              title={
                !isOnline
                  ? '服务器离线 (Xray 服务不可达)'
                  : node.is_running
                  ? `Xray [${formatNodeName(s.country_code, s.name)}] 运行中 (端口 :${node.listen_port}) - 点击连通性测试`
                  : `Xray [${formatNodeName(s.country_code, s.name)}] 已停止 - 点击管理`
              }
            >
              <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${isOnline && node.is_running ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-slate-400 dark:bg-slate-500'}`} />
              <span>:{node.listen_port}</span>
              <Zap size={10} className="text-sky-600 dark:text-sky-400 shrink-0" />
            </button>
          )}
        </div>

        {/* Extensions Drawer Trigger */}
        <div className="flex items-center space-x-1.5 shrink-0 ml-1">
          {!node && (
            <button
              onClick={() => onDeploy(item)}
              className="px-2 py-1 text-xs rounded-md bg-sky-500 hover:bg-sky-600 text-white shadow-sm transition flex items-center space-x-1 cursor-pointer font-medium shrink-0"
              title="部署 Xray 协议扩展"
            >
              <Plus size={12} />
              <span>部署</span>
            </button>
          )}

          <button
            onClick={() => onOpenDrawer(item)}
            className="px-2.5 py-1 text-xs rounded-md bg-sky-50 dark:bg-sky-500/10 hover:bg-sky-100 dark:hover:bg-sky-500/20 text-sky-700 dark:text-sky-300 hover:text-sky-900 dark:hover:text-white border border-sky-200 dark:border-sky-500/30 transition flex items-center space-x-1 cursor-pointer font-medium shadow-sm shrink-0"
            title="打开节点扩展与管理抽屉"
          >
            <SlidersHorizontal size={12} className="text-sky-600 dark:text-sky-400" />
            <span>管理</span>
          </button>
        </div>
      </div>
    </div>
  );
};
