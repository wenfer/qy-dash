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
      className={`rounded-xl p-3.5 flex flex-col justify-between transition-colors duration-150 group relative ${
        isOnline
          ? 'bg-slate-900 border border-slate-800 hover:border-slate-700/90'
          : 'bg-slate-900/90 border border-rose-900/60 hover:border-rose-800/80'
      }`}
    >
      <div>
        {/* Top Header: Name, Status Indicator, Badges & Host Actions */}
        <div className="flex items-start justify-between mb-2">
          <div className="flex items-center space-x-2 min-w-0">
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                isOnline ? 'bg-emerald-400' : 'bg-rose-500'
              }`}
            />
            <h3
              className={`font-bold text-base tracking-tight truncate ${
                isOnline ? 'text-white' : 'text-slate-200'
              }`}
              title={s.name}
            >
              {s.name}
            </h3>
            {/* 国旗：纯装饰，故对读屏隐藏，把等价文本放进 title。
                刻意不加边框/圆角/阴影——emoji 自带视觉分隔。 */}
            <span
              aria-hidden="true"
              className="text-sm leading-none shrink-0"
              title={s.country_name ? `归属地：${s.country_name}` : '尚未解析归属地'}
            >
              {flagWithFallback(s.country_code)}
            </span>
            {!isOnline && (
              <span
                className="inline-flex items-center space-x-1 text-[10px] font-semibold px-1.5 py-0.2 rounded bg-slate-850 text-rose-400 border border-rose-800/80 shrink-0"
                title={`主机已离线，最后上报时间: ${lastReport.full}`}
              >
                <WifiOff size={10} />
                <span>离线</span>
              </span>
            )}
          </div>

          <div className="flex items-center space-x-1.5 shrink-0">
            <span
              className={`text-[10px] font-mono font-medium px-2 py-0.5 rounded-md border ${latencyBadge.className}`}
            >
              {latencyBadge.text}
            </span>
            <span
              className="text-[10px] font-medium px-2 py-0.5 rounded-md bg-slate-850 text-slate-300 border border-slate-750"
              title={`网络类型: ${s.network_type}`}
            >
              {netTypeLabel}
            </span>
            <div className="flex items-center space-x-0.5 ml-1 pl-1 border-l border-slate-800">
              {canUpgrade && (
                <button
                  onClick={() => onUpgradeAgent(item)}
                  className="p-1 text-amber-400 hover:text-amber-300 rounded hover:bg-slate-800 transition cursor-pointer"
                  title={`发现新版本 Agent (当前: v${stats?.agent_version} ➔ 最新: v${APP_VERSION})`}
                >
                  <ArrowUpCircle size={12} />
                </button>
              )}
              <button
                onClick={() => onEdit(item)}
                className="p-1 text-slate-400 hover:text-slate-200 rounded hover:bg-slate-800 transition cursor-pointer"
                title="编辑主机"
              >
                <Edit2 size={12} />
              </button>
              <button
                onClick={() => onDelete(item)}
                disabled={purgingId === s.id}
                className="p-1 text-slate-400 hover:text-rose-400 rounded hover:bg-slate-800 transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                title="卸载并删除主机（清理 Xray、Agent 探针与 DNS 解析）"
              >
                {purgingId === s.id ? (
                  <RotateCw size={12} className="animate-spin" />
                ) : (
                  <Trash2 size={12} />
                )}
              </button>
            </div>
          </div>
        </div>

        {/* 离线状态明显提示与最后上报时间横幅 */}
        {!isOnline && (
          <div className="bg-rose-950/35 border border-rose-900/50 rounded-lg px-2.5 py-1.5 flex items-center justify-between text-xs text-rose-300 mb-2.5">
            <div className="flex items-center space-x-1.5 min-w-0">
              <WifiOff size={13} className="text-rose-400 shrink-0" />
              <span className="font-semibold text-rose-300">主机已失联</span>
            </div>
            <div
              className="text-[11px] text-rose-300/80 font-mono flex items-center space-x-1 shrink-0 ml-2"
              title={`离线前最后上报时间: ${lastReport.full}`}
            >
              <Clock size={11} className="text-rose-400/80 shrink-0" />
              <span>最后上报: {lastReport.relative}</span>
            </div>
          </div>
        )}

        {/* Network Addresses Block (IPv4 & IPv6 with individual copy buttons) */}
        <div className="bg-slate-950/40 rounded-lg p-2.5 border border-slate-800/70 mb-2.5 space-y-1.5">
          {/* IPv4 Display & Copy */}
          {ips.ipv4 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-[10px] font-mono px-1.5 py-0.2 rounded font-semibold bg-slate-800 text-sky-300 border border-slate-700/80 shrink-0">
                  IPv4
                </span>
                <span className="font-mono text-slate-200 truncate select-all" title={ips.ipv4}>
                  {ips.ipv4}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv4', ips.ipv4)}
                className="ml-1.5 p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制 IPv4 地址"
              >
                {copiedField === 'ipv4' ? (
                  <Check size={11} className="text-emerald-400" />
                ) : (
                  <Copy size={11} />
                )}
              </button>
            </div>
          )}

          {/* IPv6 Display & Copy */}
          {ips.ipv6 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-[10px] font-mono px-1.5 py-0.2 rounded font-semibold bg-slate-800 text-emerald-300 border border-slate-700/80 shrink-0">
                  IPv6
                </span>
                <span className="font-mono text-slate-200 truncate select-all text-[11px]" title={ips.ipv6}>
                  {ips.ipv6}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv6', ips.ipv6)}
                className="ml-1.5 p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制 IPv6 地址"
              >
                {copiedField === 'ipv6' ? (
                  <Check size={11} className="text-emerald-400" />
                ) : (
                  <Copy size={11} />
                )}
              </button>
            </div>
          )}

          {/* Fallback Domain Display */}
          {ips.domain && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-[10px] font-mono px-1.5 py-0.2 rounded font-semibold bg-slate-800 text-slate-300 border border-slate-700 shrink-0">
                  域名
                </span>
                <span className="font-mono text-slate-200 truncate select-all" title={ips.domain}>
                  {ips.domain}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'domain', ips.domain)}
                className="ml-1.5 p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制域名"
              >
                {copiedField === 'domain' ? (
                  <Check size={11} className="text-emerald-400" />
                ) : (
                  <Copy size={11} />
                )}
              </button>
            </div>
          )}

          {/* Hardware Specs & Uptime Row */}
          <div className="flex items-center justify-between text-[11px] text-slate-400 pt-1.5 mt-0.5 border-t border-slate-800/60">
            <span
              className="truncate min-w-0 flex-1 mr-2"
              title={`${stats?.os || 'Linux'}${stats?.arch ? ` (${stats.arch})` : ''}${stats?.cpu_model ? ` | ${stats.cpu_model}` : ''}${stats?.cpu_cores ? ` (${stats.cpu_cores}C)` : ''}`}
            >
              {[
                stats?.arch ? `${formatOS(stats?.os)} ${formatArch(stats?.arch)}` : formatOS(stats?.os),
                stats?.cpu_cores ? `${stats.cpu_cores}核` : '',
              ]
                .filter(Boolean)
                .join(' • ')}
            </span>
            <div className="flex items-center space-x-2 shrink-0">
              <span
                className={`text-[10px] px-1.5 py-0.2 rounded font-mono ${
                  canUpgrade
                    ? 'bg-slate-800 text-amber-400 border border-slate-700'
                    : 'bg-slate-800/90 text-slate-300 border border-slate-750'
                }`}
                title={`当前被控端 Agent 运行版本: v${stats?.agent_version || '未知'}${canUpgrade ? ` (可升级至 v${APP_VERSION})` : ''}`}
              >
                v{stats?.agent_version || '--'}
              </span>
              {isOnline ? (
                <span className="text-slate-400" title={`最近一次正常心跳上报: ${lastReport.full}`}>
                  运行: {formatUptime(stats?.uptime_seconds ?? 0)}
                </span>
              ) : (
                <span className="text-rose-400 font-mono text-[10px]" title={`离线前最后上报: ${lastReport.full}`}>
                  离线: {lastReport.relative}
                </span>
              )}
            </div>
          </div>
        </div>

        {/* Resource Telemetry Gauges */}
        <div className={`bg-slate-950/35 rounded-lg p-2.5 border border-slate-800/60 space-y-2 mb-2.5 ${isOnline ? '' : 'opacity-65'}`}>
          {/* CPU Gauge */}
          <div>
            <div className="flex justify-between text-[11px] mb-1">
              <span className="text-slate-300 flex items-center space-x-1">
                <Cpu size={11} className={isOnline ? "text-sky-400" : "text-slate-500"} />
                <span>CPU 使用率</span>
                {!isOnline && <span className="text-[10px] text-rose-400/80 font-mono">(已暂停采集)</span>}
              </span>
              <span className="font-mono text-slate-200 tabular-nums">
                {cpuPercent.toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800/90 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${isOnline ? cpuBarColor : 'bg-slate-600'}`}
                style={{ width: `${Math.min(100, Math.max(0, cpuPercent))}%` }}
              />
            </div>
          </div>

          {/* Memory Gauge */}
          <div>
            <div className="flex justify-between text-[11px] mb-1">
              <span className="text-slate-300 flex items-center space-x-1">
                <Layers size={11} className={isOnline ? "text-emerald-400" : "text-slate-500"} />
                <span>
                  内存 ({formatBytes(stats?.mem_used ?? 0)} / {formatBytes(stats?.mem_total ?? 0)})
                </span>
              </span>
              <span className="font-mono text-slate-200 tabular-nums">
                {(stats?.mem_percent ?? 0).toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800/90 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${isOnline ? memBarColor : 'bg-slate-600'}`}
                style={{ width: `${Math.min(100, Math.max(0, stats?.mem_percent ?? 0))}%` }}
              />
            </div>
          </div>

          {/* Disk Gauge */}
          <div>
            <div className="flex justify-between text-[11px] mb-1">
              <span className="text-slate-300 flex items-center space-x-1">
                <HardDrive size={11} className="text-slate-400" />
                <span>
                  磁盘 ({formatBytes(stats?.disk_used ?? 0)} / {formatBytes(stats?.disk_total ?? 0)})
                </span>
                {s.network_type === 'ipv4_nat' && (
                  <span className="text-[9px] px-1 py-0.2 rounded bg-slate-800 text-slate-400 border border-slate-700 font-mono" title="NAT 小盘机已启用自动空间清理守护">
                    自动瘦身
                  </span>
                )}
              </span>
              <span className="font-mono text-slate-200 tabular-nums">
                {(stats?.disk_percent ?? 0).toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800/90 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${isOnline ? diskBarColor : 'bg-slate-600'}`}
                style={{ width: `${Math.min(100, Math.max(0, stats?.disk_percent ?? 0))}%` }}
              />
            </div>
          </div>
        </div>

        {/* Real-time Network Rates */}
        <div className={`grid grid-cols-2 gap-2 text-xs bg-slate-950/40 p-2.5 rounded-lg border border-slate-800/60 mb-2.5 ${isOnline ? '' : 'opacity-65'}`}>
          <div>
            <div className={`${isOnline ? 'text-emerald-400' : 'text-slate-500'} flex items-center text-[11px] font-semibold`}>
              <span className="mr-1">↑</span>
              <span className="font-mono tabular-nums">{formatSpeed(isOnline ? (stats?.net_upload_speed ?? 0) : 0)}</span>
            </div>
            <div className="text-[10px] text-slate-400 mt-0.5">
              总出: <span className="font-mono tabular-nums text-slate-300">{formatBytes(stats?.net_total_sent ?? 0)}</span>
            </div>
          </div>
          <div>
            <div className={`${isOnline ? 'text-sky-400' : 'text-slate-500'} flex items-center text-[11px] font-semibold`}>
              <span className="mr-1">↓</span>
              <span className="font-mono tabular-nums">{formatSpeed(isOnline ? (stats?.net_download_speed ?? 0) : 0)}</span>
            </div>
            <div className="text-[10px] text-slate-400 mt-0.5">
              总入: <span className="font-mono tabular-nums text-slate-300">{formatBytes(stats?.net_total_recv ?? 0)}</span>
            </div>
          </div>
        </div>
      </div>

      {/* Unified Action Deck: Web TTY & Extensions Drawer */}
      <div className="pt-2.5 border-t border-slate-800/80 flex items-center justify-between text-xs">
        <div className="flex items-center space-x-2">
          {/* TTY Terminal Trigger */}
          <button
            onClick={() => onOpenTTY(item)}
            disabled={!isOnline}
            className="px-2.5 py-1.5 text-xs rounded-lg bg-slate-850 hover:bg-slate-800 text-slate-200 border border-slate-750 hover:border-slate-700 transition flex items-center space-x-1.5 cursor-pointer hover:text-white disabled:opacity-40 disabled:cursor-not-allowed disabled:hover:bg-slate-850 disabled:hover:text-slate-200 shadow-sm"
            title={isOnline ? "打开 Web TTY 交互终端" : "主机已离线，无法建立交互终端"}
          >
            <SquareTerminal size={13} className={isOnline ? "text-emerald-400" : "text-slate-500"} />
            <span>终端</span>
          </button>

          {/* Logs Trigger */}
          {onOpenLogs && (
            <button
              onClick={() => onOpenLogs(item, node ? 'xray' : 'deploy')}
              className="px-2 py-1.5 text-xs rounded-lg bg-slate-850 hover:bg-slate-800 text-slate-300 hover:text-white border border-slate-750 hover:border-slate-700 transition flex items-center space-x-1 cursor-pointer shadow-sm"
              title="查看节点服务与部署日志"
            >
              <FileText size={12} className="text-sky-400" />
              <span>日志</span>
            </button>
          )}

          {/* Quick Xray status indicator */}
          {node && (
            <button
              onClick={() => (onProbeXray ? onProbeXray(item) : onOpenDrawer(item))}
              className={`inline-flex items-center space-x-1.5 px-2 py-1 rounded-md text-[11px] font-mono border transition cursor-pointer shadow-sm ${
                isOnline && node.is_running
                  ? 'bg-emerald-950/40 text-emerald-300 border-emerald-800/50 hover:bg-emerald-900/60'
                  : 'bg-slate-850 text-slate-400 border-slate-750 hover:bg-slate-800'
              }`}
              title={
                !isOnline
                  ? '宿主机离线 (Xray 服务不可达)'
                  : node.is_running
                  ? `Xray [${formatNodeName(s.country_code, s.name)}] 运行中 (端口 :${node.listen_port}) - 点击快速测活`
                  : `Xray [${formatNodeName(s.country_code, s.name)}] 已停止 - 点击管理`
              }
            >
              <span className={`w-1.5 h-1.5 rounded-full ${isOnline && node.is_running ? 'bg-emerald-400' : 'bg-slate-500'}`} />
              <span>Xray :{node.listen_port}</span>
              <Zap size={11} className="text-sky-400 ml-0.5" />
            </button>
          )}
        </div>

        {/* Extensions Drawer Trigger */}
        <div className="flex items-center space-x-2">
          {!node && (
            <button
              onClick={() => onDeploy(item)}
              className="px-2.5 py-1.5 text-xs rounded-lg bg-sky-500 hover:bg-sky-400 text-white shadow-sm shadow-sky-500/20 transition flex items-center space-x-1 cursor-pointer font-medium"
              title="部署 Xray 协议扩展"
            >
              <Plus size={12} />
              <span>部署扩展</span>
            </button>
          )}

          <button
            onClick={() => onOpenDrawer(item)}
            className="px-3 py-1.5 text-xs rounded-lg bg-sky-500/10 hover:bg-sky-500/20 text-sky-300 hover:text-white border border-sky-500/30 transition flex items-center space-x-1.5 cursor-pointer font-medium shadow-sm"
            title="打开节点扩展与管理抽屉"
          >
            <SlidersHorizontal size={13} className="text-sky-400" />
            <span>管理</span>
          </button>
        </div>
      </div>
    </div>
  );
};
