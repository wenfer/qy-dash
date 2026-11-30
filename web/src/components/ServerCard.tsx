import { getProxyNodes, nodePortLabel } from '../utils/proxyNodes';
import { maskIPv4, maskIPv6, maskDomain, maskNodePortLabel } from '../utils/privacy';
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
  formatOS,
  formatArch,
} from '../utils/format';
import { flagWithFallback } from '../utils/geo';
import {
  SquareTerminal,
  Copy,
  Check,
  Cpu,
  HardDrive,
  Layers,
  SlidersHorizontal,
  WifiOff,
  Clock,
  Store,
  AlertTriangle,
  ExternalLink,
  Edit2,
  GripVertical,
  FileCode2,
  Share2,
} from 'lucide-react';
import { formatPrice, getRenewalInfo } from '../utils/billing';

interface ServerCardProps {
  item: ServerWithStats;
  onOpenTTY: (item: ServerWithStats) => void;
  onOpenScriptRun?: (item: ServerWithStats) => void;
  onOpenTerminalShare?: (item: ServerWithStats) => void;
  onOpenDrawer: (item: ServerWithStats) => void;
  onEdit?: (item: ServerWithStats) => void;
  onSelectCountry?: (countryCode: string) => void;
  isDragging?: boolean;
  isDragOver?: boolean;
  onDragStart?: (id: string, e: React.DragEvent) => void;
  onDragOver?: (id: string, e: React.DragEvent) => void;
  onDragLeave?: (id: string) => void;
  onDrop?: (id: string, e: React.DragEvent) => void;
  onDragEnd?: () => void;
  privacyMode?: boolean;
}

export const ServerCard: React.FC<ServerCardProps> = ({
  item,
  onOpenTTY,
  onOpenScriptRun,
  onOpenTerminalShare,
  onOpenDrawer,
  onEdit,
  onSelectCountry,
  isDragging = false,
  isDragOver = false,
  onDragStart,
  onDragOver,
  onDragLeave,
  onDrop,
  onDragEnd,
  privacyMode = false,
}) => {
  const { server: s, stats } = item;
  const proxyNodes = getProxyNodes(item);
  const isOnline = isServerOnline(s, stats);
  const lastReport = getLastReportInfo(s, stats);
  const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1, isOnline);
  const ips = getServerIPs(s);
  const canUpgrade = isAgentUpgradable(APP_VERSION, stats?.agent_version);
  const [copiedField, setCopiedField] = useState<'ipv4' | 'ipv6' | 'domain' | null>(null);
  const [isDraggable, setIsDraggable] = useState(false);

  const handleCopy = (e: React.MouseEvent, field: 'ipv4' | 'ipv6' | 'domain', text: string) => {
    e.stopPropagation();
    if (!text) return;
    navigator.clipboard.writeText(text);
    setCopiedField(field);
    setTimeout(() => setCopiedField(null), 1800);
  };

  // Progress bar colors: quiet neutral by default, alerting only on high load
  const cpuPercent = stats?.cpu_percent ?? 0;
  const cpuBarColor =
    cpuPercent > 90 ? 'bg-bad' : cpuPercent > 80 ? 'bg-warn' : 'bg-accent';

  const memPercent = stats?.mem_percent ?? 0;
  const memBarColor =
    memPercent > 90 ? 'bg-bad' : memPercent > 80 ? 'bg-warn' : 'bg-accent';

  const diskPercent = stats?.disk_percent ?? 0;
  const diskBarColor =
    diskPercent > 90 ? 'bg-bad' : diskPercent > 80 ? 'bg-warn' : 'bg-accent';

  const netTypeLabel = formatNetworkType(s.network_type, s.nat_port_range);
  const renewal = getRenewalInfo(s.expires_at);
  const priceLabel = formatPrice(s.billing_price, s.billing_currency, s.billing_cycle);

  return (
    <div
      draggable={isDraggable}
      onDragStart={(e) => onDragStart?.(s.id, e)}
      onDragEnd={() => {
        setIsDraggable(false);
        onDragEnd?.();
      }}
      onDragOver={(e) => {
        e.preventDefault();
        onDragOver?.(s.id, e);
      }}
      onDragLeave={() => onDragLeave?.(s.id)}
      onDrop={(e) => {
        e.preventDefault();
        setIsDraggable(false);
        onDrop?.(s.id, e);
      }}
      className={`min-w-0 rounded-lg p-4 flex flex-col justify-between transition-[border-color,box-shadow,opacity,transform] duration-150 group relative ${
        isDragging
          ? 'opacity-40 scale-[0.98] border-dashed border-accent/25 bg-accent/10 shadow-none'
          : isDragOver
          ? 'border-accent/25 ring-2 ring-accent bg-accent/10 shadow-md'
          : 'glass-card'
      }`}
    >
      <div>
        {/* Top Header: Name, Status Indicator, Badges & Host Actions */}
        <div className="flex items-center justify-between mb-2">
          <div className="flex items-center space-x-1.5 min-w-0 pr-1">
            <div
              data-drag-handle
              title="按住拖拽以调整节点排序"
              onMouseDown={() => setIsDraggable(true)}
              onMouseUp={() => setIsDraggable(false)}
              onTouchStart={() => setIsDraggable(true)}
              onTouchEnd={() => setIsDraggable(false)}
              className="text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300 cursor-grab active:cursor-grabbing p-0.5 -ml-1 rounded transition-colors touch-none select-none shrink-0"
            >
              <GripVertical size={13} />
            </div>
            <span
              className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                isOnline ? 'bg-ok' : 'bg-bad'
              }`}
            />
            <h3
              className={`font-semibold text-sm tracking-tight truncate ${
                isOnline ? 'text-slate-900 dark:text-white' : 'text-slate-600 dark:text-slate-300'
              }`}
              title={s.name}
            >
              {s.name}
            </h3>
            {s.country_code ? (
              <button
                type="button"
                className="text-xs leading-none shrink-0 cursor-pointer hover:opacity-75 transition-opacity"
                title={s.country_name ? `归属地：${s.country_name}（点击筛选该地区）` : '点击筛选该地区'}
                onClick={(e) => {
                  if (onSelectCountry) {
                    e.stopPropagation();
                    onSelectCountry(s.country_code!);
                  }
                }}
              >
                {flagWithFallback(s.country_code)}
              </button>
            ) : (
              <span
                aria-hidden="true"
                className="text-xs leading-none shrink-0"
                title="尚未解析归属地"
              >
                {flagWithFallback(s.country_code)}
              </span>
            )}
            {!isOnline && (
              <span
                className="inline-flex items-center space-x-1 text-2xs font-medium text-bad shrink-0"
                title={`主机已离线，最后上报时间: ${lastReport.full}`}
              >
                <WifiOff size={10} />
                <span>离线</span>
              </span>
            )}
          </div>

          <div className="flex items-center space-x-1.5 shrink-0">
            {isOnline && (
              <span
                className={`text-xs font-mono font-medium px-1.5 py-0.5 rounded-sm border whitespace-nowrap ${latencyBadge.className}`}
              >
                {latencyBadge.text}
              </span>
            )}
            <span
              className="text-xs font-mono text-slate-400 dark:text-slate-500 pl-1.5 border-l border-slate-200 dark:border-slate-800"
              title={`网络类型: ${s.network_type}`}
            >
              {netTypeLabel}
            </span>
          </div>
        </div>

        {/* 离线状态提示与最后上报时间横幅 */}
        {!isOnline && (
          <div className="bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 flex items-center justify-between text-xs mb-2">
            <div className="flex items-center space-x-1.5 min-w-0">
              <span className="w-1.5 h-1.5 rounded-full bg-bad shrink-0" />
              <span className="font-medium text-bad text-xs">节点离线</span>
            </div>
            <div
              className="text-2xs text-slate-500 dark:text-slate-400 dark:text-slate-500 font-mono flex items-center space-x-1 shrink-0 ml-1"
              title={`离线前最后上报时间: ${lastReport.full}`}
            >
              <Clock size={10} className="text-slate-400 dark:text-slate-500 shrink-0" />
              <span>{lastReport.relative}</span>
            </div>
          </div>
        )}

        {/* VPS 商家、资费与到期续费预警栏 */}
        {(s.provider || priceLabel || renewal.hasExpiry) && (
          <div className="py-1.5 flex items-center justify-between text-xs mb-1 border-b border-slate-200 dark:border-slate-800">
            <div className="flex items-center space-x-1.5 min-w-0 pr-1">
              {s.provider_url ? (
                <a
                  href={s.provider_url.startsWith('http') ? s.provider_url : `https://${s.provider_url}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  onClick={(e) => e.stopPropagation()}
                  className="font-medium text-slate-700 dark:text-slate-300 hover:text-accent truncate text-xs inline-flex items-center gap-1 group/prov"
                  title={`访问官网: ${s.provider_url}`}
                >
                  <span className="truncate">{s.provider || '官网'}</span>
                  <ExternalLink size={10} className="shrink-0 opacity-60 group-hover/prov:opacity-100" />
                </a>
              ) : (
                <span
                  className="font-medium text-slate-700 dark:text-slate-300 truncate text-xs"
                  title={`服务商: ${s.provider || '未注明'}`}
                >
                  {s.provider || 'VPS 节点'}
                </span>
              )}
              {priceLabel && (
                <span className="font-mono text-xs text-slate-400 dark:text-slate-500 font-medium shrink-0">
                  {priceLabel}
                </span>
              )}
            </div>

            {renewal.hasExpiry && (
              <div
                className={`flex items-center space-x-1 text-2xs font-medium shrink-0 ${
                  renewal.status === 'expired'
                    ? 'text-bad'
                    : renewal.isWarning
                    ? 'text-warn'
                    : 'text-slate-400 dark:text-slate-500'
                }`}
                title={`到期时间: ${renewal.dateFormatted}`}
              >
                {renewal.isWarning && (
                  <AlertTriangle size={10} className="shrink-0 text-warn" />
                )}
                <span>{renewal.badgeText}</span>
              </div>
            )}
          </div>
        )}

        {/* Network Addresses Block (IPv4 & IPv6 with individual copy buttons) */}
        <div className="py-2 border-b border-slate-200 dark:border-slate-800 mb-1 space-y-1">
          {/* IPv4 Display & Copy */}
          {ips.ipv4 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-1.5 min-w-0">
                <span className="text-2xs px-1.5 py-0.5 rounded-sm font-medium bg-accent/10 text-accent border border-accent/25 shrink-0">
                  IPv4
                </span>
                <span
                  className="font-mono text-slate-800 dark:text-slate-200 truncate select-all text-xs font-normal"
                  title={privacyMode ? '已隐藏 IP 地址' : ips.ipv4}
                >
                  {privacyMode ? maskIPv4(ips.ipv4) : ips.ipv4}
                </span>
                {s.gfw_status_v4 === 'blocked' && (
                  <span
                    className="text-2xs font-medium px-1.5 py-0.5 rounded-xs bg-bad/10 text-bad border border-bad/25 shrink-0 select-none"
                    title={`IPv4 节点端口疑似被 GFW 阻断${s.gfw_checked_at ? ` (检测于 ${new Date(s.gfw_checked_at).toLocaleTimeString()})` : ''}`}
                  >
                    被阻断
                  </span>
                )}
                {s.gfw_status_v4 === 'normal' && (
                  <span
                    className="text-2xs font-medium px-1.5 py-0.5 rounded-xs bg-ok/10 text-ok border border-ok/25 shrink-0 select-none"
                    title={`IPv4 国内通畅${s.gfw_checked_at ? ` (检测于 ${new Date(s.gfw_checked_at).toLocaleTimeString()})` : ''}`}
                  >
                    通畅
                  </span>
                )}
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv4', ips.ipv4)}
                className="ml-1 p-0.5 rounded-sm text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制 IPv4 地址"
              >
                {copiedField === 'ipv4' ? (
                  <Check size={10} className="text-ok" />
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
                <span className="text-2xs px-1.5 py-0.5 rounded-sm font-medium bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shrink-0">
                  IPv6
                </span>
                <span
                  className="font-mono text-slate-800 dark:text-slate-200 truncate select-all text-2xs font-normal"
                  title={privacyMode ? '已隐藏 IPv6 地址' : ips.ipv6}
                >
                  {privacyMode ? maskIPv6(ips.ipv6) : ips.ipv6}
                </span>
                {s.gfw_status_v6 === 'blocked' && (
                  <span
                    className="text-2xs font-medium px-1.5 py-0.5 rounded-xs bg-bad/10 text-bad border border-bad/25 shrink-0 select-none"
                    title={`IPv6 节点端口疑似被 GFW 阻断${s.gfw_checked_at ? ` (检测于 ${new Date(s.gfw_checked_at).toLocaleTimeString()})` : ''}`}
                  >
                    被阻断
                  </span>
                )}
                {s.gfw_status_v6 === 'normal' && (
                  <span
                    className="text-2xs font-medium px-1.5 py-0.5 rounded-xs bg-ok/10 text-ok border border-ok/25 shrink-0 select-none"
                    title={`IPv6 国内通畅${s.gfw_checked_at ? ` (检测于 ${new Date(s.gfw_checked_at).toLocaleTimeString()})` : ''}`}
                  >
                    通畅
                  </span>
                )}
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv6', ips.ipv6)}
                className="ml-1 p-0.5 rounded-sm text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制 IPv6 地址"
              >
                {copiedField === 'ipv6' ? (
                  <Check size={10} className="text-ok" />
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
                <span className="text-2xs px-1.5 py-0.5 rounded-sm font-medium bg-white/55 dark:bg-white/[0.08] text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80 shrink-0">
                  域名
                </span>
                {proxyNodes.some((n) => n.ddns_enabled) && (
                  <span
                    className="text-2xs px-1.5 py-0.5 rounded-sm font-medium bg-accent/10 text-accent border border-accent/20 shrink-0"
                    title="已开启 DDNS：公网 IP 变更时自动更新 Cloudflare 解析"
                  >
                    DDNS
                  </span>
                )}
                <span
                  className="font-mono text-slate-800 dark:text-slate-200 truncate select-all text-xs font-normal"
                  title={privacyMode ? '已隐藏域名' : ips.domain}
                >
                  {privacyMode ? maskDomain(ips.domain) : ips.domain}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'domain', ips.domain)}
                className="ml-1 p-0.5 rounded-sm text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                title="复制域名"
              >
                {copiedField === 'domain' ? (
                  <Check size={10} className="text-ok" />
                ) : (
                  <Copy size={10} />
                )}
              </button>
            </div>
          )}

          {/* Hardware Specs & Uptime Row */}
          <div className="flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400 pt-1 mt-0.5 border-t border-slate-100 dark:border-slate-800 font-normal">
            <span
              className="truncate min-w-0 flex-1 mr-1"
              title={`${stats?.os || 'Linux'}${stats?.arch ? ` (${stats.arch})` : ''}${stats?.cpu_model ? ` | ${stats.cpu_model}` : ''}${stats?.cpu_cores ? ` (${stats.cpu_cores}C)` : ''}${stats?.gpus && stats.gpus.length > 0 ? ` | GPU: ${stats.gpus.map((g) => g.name).join(', ')}` : ''}`}
            >
              {[
                stats?.arch ? `${formatOS(stats?.os)} ${formatArch(stats?.arch)}` : formatOS(stats?.os),
                stats?.cpu_cores ? `${stats.cpu_cores}核` : '',
              ]
                .filter(Boolean)
                .join(' • ')}
            </span>
            <div className="flex items-center space-x-1.5 shrink-0 text-slate-400 dark:text-slate-500">
              <span
                className={`text-xs font-mono ${
                  canUpgrade
                    ? 'text-warn font-medium'
                    : 'text-slate-500 dark:text-slate-400'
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
                <span className="text-bad text-2xs" title={`离线前最后上报: ${lastReport.full}`}>
                  {lastReport.relative}
                </span>
              )}
            </div>
          </div>
        </div>

        {/* High-Density 3-Column Resource Telemetry (CPU / 内存 / 磁盘) */}
        <div className={`py-2 border-b border-slate-200 dark:border-slate-800 mb-1 ${isOnline ? '' : 'opacity-65'}`}>
          <div className="grid grid-cols-3 gap-2">
            {/* CPU */}
            <div className="text-left">
              <div className="flex items-center justify-between text-2xs text-slate-700 dark:text-slate-300 font-semibold mb-0.5">
                <span className="flex items-center space-x-1">
                  <Cpu size={10} className="text-slate-500 dark:text-slate-400" />
                  <span>CPU</span>
                </span>
                <span className="tabular-nums text-slate-900 dark:text-white text-2xs">
                  {cpuPercent.toFixed(0)}%
                </span>
              </div>
              <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1 overflow-hidden">
                <div
                  className={`h-1 rounded-full transition-[width] duration-150 ease-out ${isOnline ? cpuBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                  style={{ width: `${Math.min(100, Math.max(0, cpuPercent))}%` }}
                />
              </div>
            </div>

            {/* Memory */}
            <div className="text-left" title={`内存: ${formatBytes(stats?.mem_used ?? 0)} / ${formatBytes(stats?.mem_total ?? 0)}`}>
              <div className="flex items-center justify-between text-2xs text-slate-700 dark:text-slate-300 font-semibold mb-0.5">
                <span className="flex items-center space-x-1">
                  <Layers size={10} className="text-slate-500 dark:text-slate-400" />
                  <span>内存</span>
                </span>
                <span className="tabular-nums text-slate-900 dark:text-white text-2xs">
                  {(stats?.mem_percent ?? 0).toFixed(0)}%
                </span>
              </div>
              <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1 overflow-hidden">
                <div
                  className={`h-1 rounded-full transition-[width] duration-150 ease-out ${isOnline ? memBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                  style={{ width: `${Math.min(100, Math.max(0, stats?.mem_percent ?? 0))}%` }}
                />
              </div>
              <div className="text-2xs text-slate-600 dark:text-slate-400 font-mono font-medium mt-0.5 flex flex-wrap items-baseline gap-x-0.5 leading-tight">
                <span>{formatBytes(stats?.mem_used ?? 0)}</span>
                <span className="text-slate-400 dark:text-slate-500">
                  / {stats?.mem_total ? formatBytes(stats.mem_total) : '--'}
                </span>
              </div>
            </div>

            {/* Disk */}
            <div className="text-left" title={`磁盘: ${formatBytes(stats?.disk_used ?? 0)} / ${formatBytes(stats?.disk_total ?? 0)}`}>
              <div className="flex items-center justify-between text-2xs text-slate-700 dark:text-slate-300 font-semibold mb-0.5">
                <span className="flex items-center space-x-1">
                  <HardDrive size={10} className="text-slate-500 dark:text-slate-400" />
                  <span>磁盘</span>
                </span>
                <span className="tabular-nums text-slate-900 dark:text-white text-2xs">
                  {(stats?.disk_percent ?? 0).toFixed(0)}%
                </span>
              </div>
              <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1 overflow-hidden">
                <div
                  className={`h-1 rounded-full transition-[width] duration-150 ease-out ${isOnline ? diskBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                  style={{ width: `${Math.min(100, Math.max(0, stats?.disk_percent ?? 0))}%` }}
                />
              </div>
              <div className="text-2xs text-slate-600 dark:text-slate-400 font-mono font-medium mt-0.5 flex items-baseline justify-between gap-1 leading-tight">
                <span className="flex flex-wrap items-baseline gap-x-0.5 min-w-0">
                  <span>{formatBytes(stats?.disk_used ?? 0)}</span>
                  <span className="text-slate-400 dark:text-slate-500">
                    / {stats?.disk_total ? formatBytes(stats.disk_total) : '--'}
                  </span>
                </span>
                {s.network_type === 'ipv4_nat' && (
                  <span className="text-2xs text-slate-500 dark:text-slate-400 font-sans font-medium shrink-0" title="NAT 小盘自动守护">
                    瘦身
                  </span>
                )}
              </div>
            </div>
          </div>

          {/* GPU Telemetry (shown only when GPU is detected) */}
          {stats?.gpus && stats.gpus.length > 0 && (() => {
            const gpus = stats.gpus;
            const avgUsage = gpus.reduce((acc, g) => acc + (g.usage || 0), 0) / gpus.length;
            const totalVram = gpus.reduce((acc, g) => acc + (g.mem_total || 0), 0);
            const usedVram = gpus.reduce((acc, g) => acc + (g.mem_used || 0), 0);
            const maxTemp = Math.max(...gpus.map((g) => g.temperature || 0));
            const gpuBarColor = avgUsage > 90 ? 'bg-bad' : avgUsage > 80 ? 'bg-warn' : 'bg-accent';
            const label = gpus.length === 1
              ? gpus[0].name.replace(/^NVIDIA\s+(GeForce\s+)?/i, '')
              : `${gpus.length}× ${gpus[0].name.replace(/^NVIDIA\s+(GeForce\s+)?/i, '')}`;
            const tooltip = gpus
              .map((g) => `#${g.index} ${g.name}: ${g.usage.toFixed(0)}% · 显存 ${formatBytes(g.mem_used)}/${formatBytes(g.mem_total)}${g.temperature ? ` · ${g.temperature.toFixed(0)}°C` : ''}${g.power_draw ? ` · ${g.power_draw.toFixed(0)}W` : ''}`)
              .join('\n');

            return (
              <div className="mt-2 pt-1.5 border-t border-slate-100 dark:border-slate-800/80" title={tooltip}>
                <div className="flex items-center justify-between text-2xs text-slate-700 dark:text-slate-300 mb-0.5 gap-2">
                  <span className="font-semibold truncate min-w-0">
                    GPU <span className="font-normal text-slate-500 dark:text-slate-400">· {label}</span>
                  </span>
                  <div className="flex items-center gap-1.5 shrink-0 font-mono tabular-nums text-slate-600 dark:text-slate-300">
                    {totalVram > 0 && (
                      <span className="text-slate-500 dark:text-slate-400">
                        {formatBytes(usedVram)}/{formatBytes(totalVram)}
                      </span>
                    )}
                    {maxTemp > 0 && (
                      <span className={maxTemp >= 85 ? 'text-bad font-semibold' : maxTemp >= 75 ? 'text-warn' : 'text-slate-500 dark:text-slate-400'}>
                        {maxTemp.toFixed(0)}°C
                      </span>
                    )}
                    <span className="font-semibold text-slate-900 dark:text-white">
                      {avgUsage.toFixed(0)}%
                    </span>
                  </div>
                </div>
                <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1 overflow-hidden">
                  <div
                    className={`h-1 rounded-full transition-[width] duration-150 ease-out ${isOnline ? gpuBarColor : 'bg-slate-300 dark:bg-slate-600'}`}
                    style={{ width: `${Math.min(100, Math.max(0, avgUsage))}%` }}
                  />
                </div>
              </div>
            );
          })()}
        </div>

        {/* Real-time Network Rates */}
        <div className={`grid grid-cols-2 gap-3 text-xs py-2 mb-1 ${isOnline ? '' : 'opacity-65'}`}>
          <div>
            <div className="flex items-center text-xs font-semibold text-slate-800 dark:text-slate-200">
              <span className="mr-1 text-accent font-medium">↑</span>
              <span className="font-mono tabular-nums">{formatSpeed(isOnline ? (stats?.net_upload_speed ?? 0) : 0)}</span>
            </div>
            <div
              className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5 truncate font-normal"
              title={`本月出站: ${formatBytes(stats?.month_total_sent ?? stats?.net_total_sent ?? 0)} (开机累计: ${formatBytes(stats?.net_total_sent ?? 0)})`}
            >
              本月出: <span className="font-mono font-medium tabular-nums text-slate-700 dark:text-slate-300">{formatBytes(stats?.month_total_sent ?? stats?.net_total_sent ?? 0)}</span>
            </div>
          </div>
          <div>
            <div className="flex items-center text-xs font-semibold text-slate-800 dark:text-slate-200">
              <span className="mr-1 text-ok font-medium">↓</span>
              <span className="font-mono tabular-nums">{formatSpeed(isOnline ? (stats?.net_download_speed ?? 0) : 0)}</span>
            </div>
            <div
              className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5 truncate font-normal"
              title={`本月入站: ${formatBytes(stats?.month_total_recv ?? stats?.net_total_recv ?? 0)} (开机累计: ${formatBytes(stats?.net_total_recv ?? 0)})`}
            >
              本月入: <span className="font-mono font-medium tabular-nums text-slate-700 dark:text-slate-300">{formatBytes(stats?.month_total_recv ?? stats?.net_total_recv ?? 0)}</span>
            </div>
          </div>
        </div>

        {(s.traffic_limit_bytes ?? 0) > 0 && (() => {
          const limit = s.traffic_limit_bytes!;
          const used = stats?.traffic_used_bytes ?? ((stats?.month_total_sent ?? 0) + (stats?.month_total_recv ?? 0));
          const pct = Math.min(100, Math.max(0, (used / limit) * 100));
          const barColor = pct >= 100 ? 'bg-bad' : pct >= 80 ? 'bg-warn' : 'bg-ok';
          const modeLabel = s.traffic_calc_mode === 'out' ? '仅出站' : s.traffic_calc_mode === 'in' ? '仅入站' : s.traffic_calc_mode === 'max' ? '取大值' : '双向';
          return (
            <div className="mb-1 pb-1.5 border-t border-slate-100 dark:border-slate-800/70 pt-1.5">
              <div className="flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400 mb-0.5">
                <span>流量配额 ({modeLabel}{s.traffic_reset_day ? ` · ${s.traffic_reset_day}日重置` : ''})</span>
                <span className="font-mono font-semibold text-slate-700 dark:text-slate-200 tabular-nums">
                  {formatBytes(used)} / {formatBytes(limit)} ({pct.toFixed(0)}%)
                </span>
              </div>
              <div className="w-full bg-white/55 dark:bg-white/[0.08] rounded-full h-1 overflow-hidden">
                <div className={`h-1 rounded-full ${barColor}`} style={{ width: `${pct}%` }} />
              </div>
            </div>
          );
        })()}
      </div>

      {proxyNodes.length > 0 && (
        <ul aria-label="代理协议与端口" className="mt-2 border-t border-slate-200 dark:border-slate-800 pt-2 space-y-1 text-2xs text-slate-500 dark:text-slate-400">
          {proxyNodes.map((proxyNode) => (
            <li key={proxyNode.id || nodePortLabel(proxyNode)} className="flex items-start gap-1.5 min-w-0">
              <span aria-label={isOnline && proxyNode.is_running ? '运行中' : '已停止或离线'} className={`mt-1 w-1.5 h-1.5 rounded-full shrink-0 ${isOnline && proxyNode.is_running ? 'bg-ok' : 'bg-slate-300 dark:bg-slate-700'}`} />
              <span className="min-w-0 break-words font-mono text-slate-700 dark:text-slate-300">
                {privacyMode ? maskNodePortLabel(proxyNode) : nodePortLabel(proxyNode)}
              </span>
            </li>
          ))}
        </ul>
      )}
      <div className="mt-2 pt-2 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between gap-2 text-xs">
        <div className="flex items-center gap-1.5 min-w-0">
          <button
            type="button"
            onClick={() => onOpenTTY(item)}
            disabled={!isOnline}
            className="px-2.5 py-1 rounded-md border border-slate-200 dark:border-slate-700 bg-white/70 dark:bg-white/10 flex items-center gap-1 disabled:opacity-40 cursor-pointer hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition font-medium shadow-xs shrink-0"
            title={isOnline ? '打开 Web 终端' : '主机已离线，无法建立终端连接'}
          >
            <SquareTerminal size={12} className="text-slate-400" /><span>终端</span>
          </button>
          {onOpenScriptRun && (
            <button
              type="button"
              onClick={() => onOpenScriptRun(item)}
              className="p-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white/70 dark:bg-white/10 flex items-center justify-center cursor-pointer hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 hover:text-accent transition shadow-xs shrink-0"
              title="运行脚本（从脚本库选择）"
              aria-label="运行脚本"
            >
              <FileCode2 size={13} className="text-accent" />
            </button>
          )}
          {onOpenTerminalShare && (
            <button
              type="button"
              onClick={() => onOpenTerminalShare(item)}
              className="p-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white/70 dark:bg-white/10 flex items-center justify-center cursor-pointer hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 hover:text-accent transition shadow-xs shrink-0"
              title="生成临时终端分享链接 (可用于 AI 排查问题)"
              aria-label="分享终端链接"
            >
              <Share2 size={13} className="text-accent" />
            </button>
          )}
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          {onEdit && (
            <button
              type="button"
              onClick={() => onEdit(item)}
              className="p-1.5 rounded-md bg-white/70 dark:bg-white/10 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-700 transition flex items-center justify-center cursor-pointer shadow-xs"
              title="编辑主机信息"
              aria-label="编辑主机信息"
            >
              <Edit2 size={13} className="text-slate-400" />
            </button>
          )}
          <button
            type="button"
            onClick={() => onOpenDrawer(item)}
            className="px-2.5 py-1 rounded-md bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-100 transition flex items-center gap-1 cursor-pointer font-medium shadow-xs"
          >
            <SlidersHorizontal size={12} className="text-slate-400" /><span>管理</span>
          </button>
        </div>
      </div>
    </div>
  );
};
