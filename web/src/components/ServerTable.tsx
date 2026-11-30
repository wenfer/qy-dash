import { getProxyNodes, nodePortLabel } from '../utils/proxyNodes';
import { maskIPv4, maskIPv6, maskDomain, maskNodePortLabel } from '../utils/privacy';
import React, { useState } from 'react';
import { ServerWithStats } from '../types';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import {
  formatBytes,
  formatSpeed,
  getLatencyBadge,
  formatNetworkType,
  formatOS,
  formatArch,
  shortNetworkType,
  getServerIPs,
  isServerOnline,
  getLastReportInfo,
  formatNodeName,
} from '../utils/format';
import { flagWithFallback } from '../utils/geo';
import {
  SquareTerminal,
  SlidersHorizontal,
  Copy,
  Check,
  WifiOff,
  AlertTriangle,
  ExternalLink,
  Edit2,
  GripVertical,
  FileCode2,
  Share2,
} from 'lucide-react';
import { formatPrice, getRenewalInfo } from '../utils/billing';

interface ServerTableProps {
  items: ServerWithStats[];
  onOpenTTY: (item: ServerWithStats) => void;
  onOpenScriptRun?: (item: ServerWithStats) => void;
  onOpenTerminalShare?: (item: ServerWithStats) => void;
  onOpenDrawer: (item: ServerWithStats) => void;
  onEdit?: (item: ServerWithStats) => void;
  onSelectCountry?: (countryCode: string) => void;
  draggingId?: string | null;
  dragOverId?: string | null;
  onDragStart?: (id: string, e: React.DragEvent) => void;
  onDragOver?: (id: string, e: React.DragEvent) => void;
  onDragLeave?: (id: string) => void;
  onDrop?: (id: string, e: React.DragEvent) => void;
  onDragEnd?: () => void;
  privacyMode?: boolean;
}

export const ServerTable: React.FC<ServerTableProps> = ({
  items,
  onOpenTTY,
  onOpenScriptRun,
  onOpenTerminalShare,
  onOpenDrawer,
  onEdit,
  onSelectCountry,
  draggingId,
  dragOverId,
  onDragStart,
  onDragOver,
  onDragLeave,
  onDrop,
  onDragEnd,
  privacyMode = false,
}) => {
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [activeDraggableId, setActiveDraggableId] = useState<string | null>(null);

  const handleCopy = (id: string, text: string) => {
    navigator.clipboard.writeText(text);
    setCopiedId(id);
    setTimeout(() => setCopiedId(null), 1800);
  };

  return (
    <div className="glass-modal rounded-lg overflow-hidden shadow-xs">
      <div className="overflow-x-auto max-h-[calc(100vh-210px)] overflow-y-auto">
        <table className="w-full text-left text-xs min-w-[1150px]">
          <thead className="sticky top-0 z-10 bg-white/55 dark:bg-slate-950/55 backdrop-blur-md border-b border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-300 font-medium shadow-xs">
            <tr>
              <th className="py-2.5 px-2 w-7 text-center text-slate-400 font-normal select-none">
                <GripVertical size={13} className="mx-auto opacity-40" />
              </th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[200px] w-[220px]">节点</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[140px] w-[150px]">商家 / 续费到期</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[210px] w-[230px]">主机地址</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[110px] w-[120px]">系统</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[110px] w-[120px]">状态 / 延迟</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[70px] w-[75px]">CPU</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[110px] w-[120px]">内存</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[110px] w-[120px]">磁盘</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[150px] w-[160px]">带宽 ↑/↓</th>
              <th className="py-2.5 px-3 whitespace-nowrap min-w-[160px] w-[170px]">代理核心</th>
              <th className="py-2.5 px-3 text-right whitespace-nowrap min-w-[80px] w-[80px]">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-200/80 dark:divide-slate-800">
            {items.map((item) => {
              const { server: s, stats, node } = item;
              const proxyNodes = getProxyNodes(item);
              const isOnline = isServerOnline(s, stats);
              const lastReport = getLastReportInfo(s, stats);
              const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1, isOnline);
              const netLabel = formatNetworkType(s.network_type, s.nat_port_range);
              const netShort = shortNetworkType(s.network_type);
              const arch = formatArch(stats?.arch);
              const osLabel = arch ? `${formatOS(stats?.os)} ${arch}` : formatOS(stats?.os);
              const osFull = `${stats?.os || 'Linux'} (${stats?.arch || '-'})`;
              const ips = getServerIPs(s);
              const canUpgrade = isAgentUpgradable(APP_VERSION, stats?.agent_version);
              const renewal = getRenewalInfo(s.expires_at);
              const priceLabel = formatPrice(s.billing_price, s.billing_currency, s.billing_cycle);

              return (
                <tr
                  key={s.id}
                  draggable={activeDraggableId === s.id}
                  onDragStart={(e) => onDragStart?.(s.id, e)}
                  onDragEnd={() => {
                    setActiveDraggableId(null);
                    onDragEnd?.();
                  }}
                  onDragOver={(e) => {
                    e.preventDefault();
                    onDragOver?.(s.id, e);
                  }}
                  onDragLeave={() => onDragLeave?.(s.id)}
                  onDrop={(e) => {
                    e.preventDefault();
                    setActiveDraggableId(null);
                    onDrop?.(s.id, e);
                  }}
                  className={`transition-colors ${
                    draggingId === s.id
                      ? 'opacity-40 bg-white/55 dark:bg-white/[0.08]'
                      : dragOverId === s.id
                      ? 'bg-accent/10 ring-1 ring-inset ring-accent'
                      : isOnline
                      ? 'hover:bg-slate-50 dark:hover:bg-slate-800/60'
                      : 'bg-bad/5 hover:bg-bad/10 text-slate-600 dark:text-slate-400'
                  }`}
                >
                  <td className="py-2 px-1 text-center select-none w-7">
                    <div
                      data-drag-handle
                      title="按住拖拽以调整节点排序"
                      onMouseDown={() => setActiveDraggableId(s.id)}
                      onMouseUp={() => setActiveDraggableId(null)}
                      onTouchStart={() => setActiveDraggableId(s.id)}
                      onTouchEnd={() => setActiveDraggableId(null)}
                      className="inline-flex items-center justify-center p-1 text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300 cursor-grab active:cursor-grabbing rounded transition-colors touch-none"
                    >
                      <GripVertical size={13} />
                    </div>
                  </td>
                  <td className={`py-2 px-3 font-semibold whitespace-nowrap ${isOnline ? 'text-slate-900 dark:text-white' : 'text-slate-700 dark:text-slate-200'}`}>
                    <div className="flex items-center gap-1.5 min-w-0 whitespace-nowrap">
                      <span
                        className={`w-2 h-2 rounded-full shrink-0 ${
                          isOnline ? 'bg-ok' : 'bg-bad'
                        }`}
                      />
                      <span className="truncate max-w-[120px] 2xl:max-w-[200px] 4xl:max-w-[300px] 5xl:max-w-[400px]" title={s.name}>
                        {s.name}
                      </span>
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
                          className="shrink-0 px-1 py-0.5 rounded-sm text-2xs font-semibold bg-bad/10 dark:bg-slate-800 text-bad border border-bad/25 inline-flex items-center gap-0.5 whitespace-nowrap"
                          title={`主机已离线，最后上报: ${lastReport.full}`}
                        >
                          <WifiOff size={9} />
                          <span>离线</span>
                        </span>
                      )}
                      <span
                        className="shrink-0 px-1 py-0.5 rounded-sm text-2xs font-medium bg-white/55 dark:bg-white/[0.08] text-slate-600 dark:text-slate-400 border border-slate-200 dark:border-slate-700/60 whitespace-nowrap"
                        title={`网络栈：${netLabel}`}
                      >
                        {netShort}
                      </span>
                      <span
                        className={`text-xs font-mono font-normal shrink-0 whitespace-nowrap ${
                          canUpgrade ? 'text-warn font-semibold' : 'text-slate-400 dark:text-slate-500'
                        }`}
                        title={canUpgrade ? `Agent 可更新至 v${APP_VERSION}` : `Agent v${stats?.agent_version || '未知'}`}
                      >
                        v{stats?.agent_version || '--'}
                      </span>
                    </div>
                  </td>

                  {/* 商家与续费到期 */}
                  <td className="py-2 px-3 whitespace-nowrap">
                    {s.provider || priceLabel || renewal.hasExpiry ? (
                      <div className="flex flex-col space-y-0.5 whitespace-nowrap">
                        <div className="flex items-center space-x-1.5 whitespace-nowrap">
                          {s.provider_url ? (
                            <a
                              href={s.provider_url.startsWith('http') ? s.provider_url : `https://${s.provider_url}`}
                              target="_blank"
                              rel="noopener noreferrer"
                              onClick={(e) => e.stopPropagation()}
                              className="font-medium text-slate-800 dark:text-slate-200 hover:text-accent truncate max-w-[110px] 2xl:max-w-[160px] 4xl:max-w-[240px] inline-flex items-center gap-1 group/tbl"
                              title={`访问官网: ${s.provider_url}`}
                            >
                              <span className="truncate">{s.provider || '官网'}</span>
                              <ExternalLink size={10} className="shrink-0 opacity-60 group-hover/tbl:opacity-100" />
                            </a>
                          ) : (
                            <span
                              className="font-medium text-slate-800 dark:text-slate-200 truncate max-w-[110px] 2xl:max-w-[160px] 4xl:max-w-[240px]"
                              title={s.provider || '未注明'}
                            >
                              {s.provider || 'VPS'}
                            </span>
                          )}
                          {priceLabel && (
                            <span className="text-2xs text-slate-500 font-mono font-medium shrink-0 whitespace-nowrap">
                              {priceLabel}
                            </span>
                          )}
                        </div>
                        {renewal.hasExpiry && (
                          <div className="flex items-center space-x-1 whitespace-nowrap">
                            {renewal.isWarning && (
                              <AlertTriangle size={10} className="text-warn shrink-0" />
                            )}
                            <span
                              className={`text-2xs font-medium whitespace-nowrap ${
                                renewal.status === 'expired'
                                  ? 'text-bad font-semibold'
                                  : renewal.isWarning
                                  ? 'text-warn font-semibold'
                                  : 'text-slate-500 dark:text-slate-400'
                              }`}
                              title={`到期时间: ${renewal.dateFormatted}`}
                            >
                              {renewal.badgeText}
                            </span>
                          </div>
                        )}
                      </div>
                    ) : (
                      <span className="text-slate-400 dark:text-slate-600 text-xs">—</span>
                    )}
                  </td>

                  <td className="py-2 px-3 font-mono text-slate-700 dark:text-slate-300 whitespace-nowrap">
                    <div className="space-y-1">
                      {ips.ipv4 && (
                        <div className="flex items-center space-x-1.5 whitespace-nowrap">
                          <span className="text-xs font-mono px-1 py-0.5 rounded-sm font-semibold bg-accent/10 text-accent border border-accent/25 shrink-0">
                            v4
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-v4`, ips.ipv4)}
                            className="inline-flex items-center space-x-1 hover:text-accent transition cursor-pointer whitespace-nowrap"
                            title={privacyMode ? '已隐藏 IPv4（点击仍可复制）' : '点击复制 IPv4'}
                          >
                            <span>{privacyMode ? maskIPv4(ips.ipv4) : ips.ipv4}</span>
                            {copiedId === `${s.id}-v4` ? (
                              <Check size={11} className="text-ok" />
                            ) : (
                              <Copy size={11} className="text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300" />
                            )}
                          </button>
                          {s.gfw_status_v4 === 'blocked' && (
                            <span className="text-2xs font-medium px-1 py-0.5 rounded-xs bg-bad/10 text-bad border border-bad/25 shrink-0 whitespace-nowrap" title="IPv4 疑似被 GFW 阻断">
                              被阻断
                            </span>
                          )}
                          {s.gfw_status_v4 === 'normal' && (
                            <span className="text-2xs font-medium px-1 py-0.5 rounded-xs bg-ok/10 text-ok border border-ok/25 shrink-0 whitespace-nowrap" title="IPv4 国内通畅">
                              通畅
                            </span>
                          )}
                        </div>
                      )}

                      {ips.ipv6 && (
                        <div className="flex items-center space-x-1.5 whitespace-nowrap">
                          <span className="text-xs font-mono px-1 py-0.5 rounded-sm font-semibold bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shrink-0">
                            v6
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-v6`, ips.ipv6)}
                            className="inline-flex items-center space-x-1 hover:text-accent transition cursor-pointer truncate max-w-[150px] 2xl:max-w-[240px] 4xl:max-w-[360px] 5xl:max-w-none whitespace-nowrap"
                            title={privacyMode ? '已隐藏 IPv6（点击仍可复制）' : `点击复制 IPv6: ${ips.ipv6}`}
                          >
                            <span className="truncate">{privacyMode ? maskIPv6(ips.ipv6) : ips.ipv6}</span>
                            {copiedId === `${s.id}-v6` ? (
                              <Check size={11} className="text-ok shrink-0" />
                            ) : (
                              <Copy size={11} className="text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300 shrink-0" />
                            )}
                          </button>
                          {s.gfw_status_v6 === 'blocked' && (
                            <span className="text-2xs font-medium px-1 py-0.5 rounded-xs bg-bad/10 text-bad border border-bad/25 shrink-0 whitespace-nowrap" title="IPv6 疑似被 GFW 阻断">
                              被阻断
                            </span>
                          )}
                          {s.gfw_status_v6 === 'normal' && (
                            <span className="text-2xs font-normal px-1 py-0.5 rounded-xs bg-white/55 dark:bg-white/[0.08] text-slate-600 dark:text-slate-400 border border-slate-200 dark:border-slate-700/60 shrink-0 whitespace-nowrap" title="IPv6 国内通畅">
                              通畅
                            </span>
                          )}
                        </div>
                      )}

                      {ips.domain && (
                        <div className="flex items-center space-x-1.5 whitespace-nowrap">
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-domain`, ips.domain)}
                            className="inline-flex items-center space-x-1 hover:text-accent transition cursor-pointer whitespace-nowrap"
                            title={privacyMode ? '已隐藏域名（点击仍可复制）' : '点击复制域名'}
                          >
                            <span>{privacyMode ? maskDomain(ips.domain) : ips.domain}</span>
                            {copiedId === `${s.id}-domain` ? (
                              <Check size={11} className="text-ok" />
                            ) : (
                              <Copy size={11} className="text-slate-400 hover:text-slate-600 dark:text-slate-600 dark:hover:text-slate-400" />
                            )}
                          </button>
                        </div>
                      )}
                    </div>
                  </td>

                  <td className="py-2 px-3 text-slate-600 dark:text-slate-300 whitespace-nowrap">
                    <span title={osFull}>{osLabel}</span>
                  </td>

                  <td className="py-2 px-3 whitespace-nowrap">
                    {isOnline ? (
                      <span
                        className={`px-2 py-0.5 rounded-sm text-xs font-mono border whitespace-nowrap ${latencyBadge.className}`}
                        title={`在线正常 (上报: ${lastReport.relative})`}
                      >
                        {latencyBadge.text}
                      </span>
                    ) : (
                      <div className="space-y-0.5 whitespace-nowrap">
                        <span className="px-1.5 py-0.5 rounded-sm text-xs font-mono border bg-bad/10 dark:bg-slate-800 text-bad border-bad/25 inline-flex items-center gap-1 font-semibold whitespace-nowrap">
                          <WifiOff size={10} />
                          <span>离线</span>
                        </span>
                        <div
                          className="text-2xs text-bad font-mono whitespace-nowrap"
                          title={`离线前最后上报时间: ${lastReport.full}`}
                        >
                          {lastReport.relative}
                        </div>
                      </div>
                    )}
                  </td>

                  <td className="py-2 px-3 whitespace-nowrap">
                    <div className="flex flex-col space-y-0.5 whitespace-nowrap">
                      <span className={`font-mono tabular-nums whitespace-nowrap ${isOnline ? 'text-slate-900 dark:text-slate-200 font-medium' : 'text-slate-500 dark:text-slate-500'}`}>
                        {(stats?.cpu_percent ?? 0).toFixed(1)}%
                      </span>
                      {stats?.gpus && stats.gpus.length > 0 && (() => {
                        const avgGpu = stats.gpus.reduce((acc, g) => acc + (g.usage || 0), 0) / stats.gpus.length;
                        const tip = stats.gpus.map((g) => `#${g.index} ${g.name}: ${g.usage.toFixed(0)}%${g.temperature ? ` (${g.temperature.toFixed(0)}°C)` : ''}`).join(' | ');
                        return (
                          <span className="text-2xs font-mono tabular-nums text-emerald-600 dark:text-emerald-400 whitespace-nowrap" title={tip}>
                            GPU {avgGpu.toFixed(0)}%
                          </span>
                        );
                      })()}
                    </div>
                  </td>

                  <td className="py-2 px-3 whitespace-nowrap">
                    <div className="flex flex-col space-y-0.5 whitespace-nowrap">
                      <span className={`font-mono tabular-nums whitespace-nowrap ${isOnline ? 'text-slate-900 dark:text-slate-200 font-medium' : 'text-slate-500 dark:text-slate-500'}`}>
                        {(stats?.mem_percent ?? 0).toFixed(1)}%
                      </span>
                      <span className="text-2xs font-mono tabular-nums text-slate-500 dark:text-slate-400 whitespace-nowrap">
                        {formatBytes(stats?.mem_used ?? 0)} / {stats?.mem_total ? formatBytes(stats.mem_total) : '--'}
                      </span>
                    </div>
                  </td>

                  <td className="py-2 px-3 whitespace-nowrap">
                    <div className="flex flex-col space-y-0.5 whitespace-nowrap">
                      <span className={`font-mono tabular-nums whitespace-nowrap ${isOnline ? 'text-slate-900 dark:text-slate-200 font-medium' : 'text-slate-500 dark:text-slate-500'}`}>
                        {(stats?.disk_percent ?? 0).toFixed(1)}%
                      </span>
                      <span className="text-2xs font-mono tabular-nums text-slate-500 dark:text-slate-400 whitespace-nowrap">
                        {formatBytes(stats?.disk_used ?? 0)} / {stats?.disk_total ? formatBytes(stats.disk_total) : '--'}
                      </span>
                    </div>
                  </td>

                  <td className="py-2 px-3 font-mono tabular-nums text-slate-700 dark:text-slate-300 whitespace-nowrap">
                    <span className={isOnline ? "text-accent font-semibold whitespace-nowrap" : "text-slate-500 dark:text-slate-500 whitespace-nowrap"}>
                      ↑{formatSpeed(isOnline ? (stats?.net_upload_speed ?? 0) : 0)}
                    </span>
                    <span className="mx-1 text-slate-400 dark:text-slate-600">/</span>
                    <span className={isOnline ? "text-ok font-semibold whitespace-nowrap" : "text-slate-500 dark:text-slate-500 whitespace-nowrap"}>
                      ↓{formatSpeed(isOnline ? (stats?.net_download_speed ?? 0) : 0)}
                    </span>
                  </td>

                  <td className="py-2 px-3 whitespace-nowrap">
                    {node ? (
                      <div
                        className="flex flex-col space-y-0.5 whitespace-nowrap"
                        title={`${node.core === 'sing-box' ? 'sing-box' : 'Xray-core'}: ${formatNodeName(s.country_code, s.name)}`}
                      >
                        <div className="flex items-center gap-1.5 whitespace-nowrap">
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              isOnline && node.is_running ? 'bg-ok' : 'bg-slate-400 dark:bg-slate-500'
                            }`}
                          />
                          <span
                            className={`text-xs font-medium whitespace-nowrap ${
                              isOnline && node.is_running ? 'text-ok' : 'text-slate-400'
                            }`}
                          >
                            {!isOnline ? 'offline' : node.is_running ? 'running' : 'stopped'}
                          </span>
                        </div>
                        <div className="space-y-0.5 text-2xs text-slate-500 dark:text-slate-400">
                          {proxyNodes.map((n) => (
                            <div key={n.id || nodePortLabel(n)} className="whitespace-nowrap">
                              {privacyMode ? maskNodePortLabel(n) : nodePortLabel(n)}
                            </div>
                          ))}
                        </div>
                      </div>
                    ) : (
                      <span className="text-slate-400 dark:text-slate-500 text-xs">—</span>
                    )}
                  </td>

                  <td className="py-2 px-3 text-right whitespace-nowrap">
                    <div className="flex items-center justify-end gap-0.5 whitespace-nowrap">
                      {/* 终端 */}
                      <button
                        type="button"
                        onClick={() => onOpenTTY(item)}
                        disabled={!isOnline}
                        className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-accent rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer disabled:opacity-30 disabled:cursor-not-allowed disabled:hover:text-slate-400 disabled:hover:bg-transparent"
                        title={isOnline ? "打开终端" : "主机已离线，无法建立终端连接"}
                      >
                        <SquareTerminal size={14} className={isOnline ? "" : "text-slate-400 dark:text-slate-600"} />
                      </button>

                      {/* 运行脚本 */}
                      {onOpenScriptRun && (
                        <button
                          type="button"
                          onClick={() => onOpenScriptRun(item)}
                          className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-accent rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="从脚本库选择脚本并运行"
                        >
                          <FileCode2 size={14} />
                        </button>
                      )}

                      {/* 分享终端链接 */}
                      {onOpenTerminalShare && (
                        <button
                          type="button"
                          onClick={() => onOpenTerminalShare(item)}
                          className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-accent rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="生成临时终端分享链接 (可用于 AI 排查问题)"
                        >
                          <Share2 size={14} />
                        </button>
                      )}

                      {/* 编辑主机 */}
                      {onEdit && (
                        <button
                          type="button"
                          onClick={() => onEdit(item)}
                          className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-accent rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="编辑主机信息"
                        >
                          <Edit2 size={14} />
                        </button>
                      )}

                      {/* 扩展管理抽屉：日志 / 配置 / 节点连通性 / IP 质量 */}
                      <button
                        type="button"
                        onClick={() => onOpenDrawer(item)}
                        className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-accent rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                        title="更多操作（日志、配置、节点连通性、IP 质量、升级 Agent）"
                      >
                        <SlidersHorizontal size={14} />
                      </button>

                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
};
