import React, { useState } from 'react';
import { ServerWithStats } from '../types';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import {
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
  Play,
  Pause,
  RotateCw,
  SquareTerminal,
  Plus,
  ArrowUpCircle,
  SlidersHorizontal,
  Trash2,
  Copy,
  Check,
  WifiOff,
} from 'lucide-react';

interface ServerTableProps {
  items: ServerWithStats[];
  onDeploy: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
  onOpenTTY: (item: ServerWithStats) => void;
  onToggleXray: (item: ServerWithStats, action: 'start' | 'stop' | 'restart') => void;
  onUpgradeAgent: (item: ServerWithStats) => void;
  onOpenDrawer: (item: ServerWithStats) => void;
  /** serverID currently being torn down; its delete button shows a spinner. */
  purgingId?: string | null;

  // 以下操作已收敛进「扩展管理抽屉」(ServerDrawer)，表格行不再重复入口。
  // prop 保留是为了不改动 App.tsx 的传参；实现迁移完成前不要删除。
  /** @deprecated 见 ServerDrawer 的「分享扫码」 */
  onShowQR: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「编辑主机」 */
  onEdit: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「卸载 Xray」 */
  onUninstallXray: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「查看配置」 */
  onManageXrayConfig: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「IP 质量检测」 */
  onCheckIPQuality?: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「端口连通性检测」 */
  onCheckPortConnectivity?: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「节点测活」 */
  onProbeXray?: (item: ServerWithStats) => void;
  /** @deprecated 见 ServerDrawer 的「日志」 */
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'deploy' | 'agent' | 'system') => void;
}

export const ServerTable: React.FC<ServerTableProps> = ({
  items,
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
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const handleCopy = (id: string, text: string) => {
    navigator.clipboard.writeText(text);
    setCopiedId(id);
    setTimeout(() => setCopiedId(null), 1800);
  };

  return (
    <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden shadow-sm">
      <div className="overflow-x-auto">
        <table className="w-full text-left text-xs">
          <thead className="bg-slate-50 dark:bg-slate-950/80 border-b border-slate-200 dark:border-slate-800/80 text-slate-600 dark:text-slate-400 font-medium">
            <tr>
              <th className="py-2 px-3">节点</th>
              <th className="py-2 px-3">主机地址</th>
              <th className="py-2 px-3">系统</th>
              <th className="py-2 px-3">状态 / 延迟</th>
              <th className="py-2 px-3">CPU</th>
              <th className="py-2 px-3">内存</th>
              <th className="py-2 px-3">带宽 ↑/↓</th>
              <th className="py-2 px-3">xray</th>
              <th className="py-2 px-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800/50">
            {items.map((item) => {
              const { server: s, stats, node } = item;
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

              return (
                <tr
                  key={s.id}
                  className={`transition-colors ${
                    isOnline
                      ? 'hover:bg-slate-50/80 dark:hover:bg-slate-800/35'
                      : 'bg-rose-50/40 dark:bg-rose-950/15 hover:bg-rose-50/70 dark:hover:bg-rose-950/25 text-slate-500 dark:text-slate-400'
                  }`}
                >
                  <td className={`py-2 px-3 font-bold ${isOnline ? 'text-slate-900 dark:text-white' : 'text-slate-700 dark:text-slate-200'}`}>
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span
                        className={`w-2 h-2 rounded-full shrink-0 ${
                          isOnline ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-rose-500'
                        }`}
                      />
                      <span className="truncate max-w-[110px]" title={s.name}>
                        {s.name}
                      </span>
                      {/* 表格密集场景下国旗是纯装饰：aria-hidden 避免读屏
                          念出无意义的 emoji，等价信息放在 title 里。 */}
                      <span
                        aria-hidden="true"
                        className="text-xs leading-none shrink-0"
                        title={s.country_name ? `归属地：${s.country_name}` : '尚未解析归属地'}
                      >
                        {flagWithFallback(s.country_code)}
                      </span>
                      {!isOnline && (
                        <span
                          className="shrink-0 px-1 py-0.2 rounded text-[9px] font-semibold bg-rose-50 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border border-rose-200 dark:border-rose-800/80 inline-flex items-center gap-0.5"
                          title={`主机已离线，最后上报: ${lastReport.full}`}
                        >
                          <WifiOff size={9} />
                          <span>离线</span>
                        </span>
                      )}
                      <span
                        className="shrink-0 px-1 py-0.5 rounded text-[9px] font-medium bg-slate-100 dark:bg-slate-800/80 text-slate-600 dark:text-slate-400 border border-slate-200 dark:border-slate-700/60"
                        title={`网络栈：${netLabel}`}
                      >
                        {netShort}
                      </span>
                      <span className="text-[9px] text-slate-400 dark:text-slate-500 font-mono font-normal shrink-0 flex items-center">
                        v{stats?.agent_version || '--'}
                        {canUpgrade && (
                          <button
                            type="button"
                            onClick={() => onUpgradeAgent(item)}
                            className="text-amber-500 dark:text-amber-400 hover:text-amber-600 dark:hover:text-amber-300 transition cursor-pointer ml-0.5"
                            title={`发现新版本 Agent (可更新至 v${APP_VERSION})`}
                          >
                            <ArrowUpCircle size={10} />
                          </button>
                        )}
                      </span>
                    </div>
                  </td>

                  <td className="py-2 px-3 font-mono text-slate-600 dark:text-slate-300">
                    <div className="space-y-1">
                      {ips.ipv4 && (
                        <div className="flex items-center space-x-1.5">
                          <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-sky-50 dark:bg-slate-800 text-sky-700 dark:text-slate-300 border border-sky-200 dark:border-slate-700/80 shrink-0">
                            v4
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-v4`, ips.ipv4)}
                            className="inline-flex items-center space-x-1 hover:text-sky-600 dark:hover:text-sky-400 transition cursor-pointer"
                            title="点击复制 IPv4"
                          >
                            <span>{ips.ipv4}</span>
                            {copiedId === `${s.id}-v4` ? (
                              <Check size={11} className="text-emerald-500 dark:text-emerald-400" />
                            ) : (
                              <Copy size={11} className="text-slate-400 hover:text-slate-600 dark:text-slate-600 dark:hover:text-slate-400" />
                            )}
                          </button>
                        </div>
                      )}

                      {ips.ipv6 && (
                        <div className="flex items-center space-x-1.5">
                          <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-emerald-50 dark:bg-slate-800 text-emerald-700 dark:text-slate-300 border border-emerald-200 dark:border-slate-700/80 shrink-0">
                            v6
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-v6`, ips.ipv6)}
                            className="inline-flex items-center space-x-1 hover:text-sky-600 dark:hover:text-sky-400 transition cursor-pointer truncate max-w-[150px]"
                            title={`点击复制 IPv6: ${ips.ipv6}`}
                          >
                            <span className="truncate">{ips.ipv6}</span>
                            {copiedId === `${s.id}-v6` ? (
                              <Check size={11} className="text-emerald-500 dark:text-emerald-400 shrink-0" />
                            ) : (
                              <Copy size={11} className="text-slate-400 hover:text-slate-600 dark:text-slate-600 dark:hover:text-slate-400 shrink-0" />
                            )}
                          </button>
                        </div>
                      )}

                      {ips.domain && (
                        <div className="flex items-center space-x-1.5">
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-domain`, ips.domain)}
                            className="inline-flex items-center space-x-1 hover:text-sky-600 dark:hover:text-sky-400 transition cursor-pointer"
                            title="点击复制域名"
                          >
                            <span>{ips.domain}</span>
                            {copiedId === `${s.id}-domain` ? (
                              <Check size={11} className="text-emerald-500 dark:text-emerald-400" />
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

                  <td className="py-2 px-3">
                    {isOnline ? (
                      <span
                        className={`px-2 py-0.5 rounded text-[10px] font-mono border ${latencyBadge.className}`}
                        title={`心跳正常 (上报: ${lastReport.relative})`}
                      >
                        {latencyBadge.text}
                      </span>
                    ) : (
                      <div className="space-y-0.5">
                        <span className="px-1.5 py-0.5 rounded text-[10px] font-mono border bg-rose-50 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border-rose-200 dark:border-rose-800/80 inline-flex items-center gap-1 font-semibold">
                          <WifiOff size={10} />
                          <span>离线</span>
                        </span>
                        <div
                          className="text-[10px] text-rose-500/90 dark:text-rose-400/90 font-mono whitespace-nowrap"
                          title={`离线前最后上报时间: ${lastReport.full}`}
                        >
                          {lastReport.relative}
                        </div>
                      </div>
                    )}
                  </td>

                  <td className="py-2 px-3">
                    <span className={`font-mono tabular-nums ${isOnline ? 'text-slate-800 dark:text-slate-200' : 'text-slate-400 dark:text-slate-500'}`}>
                      {(stats?.cpu_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>

                  <td className="py-2 px-3">
                    <span className={`font-mono tabular-nums ${isOnline ? 'text-slate-800 dark:text-slate-200' : 'text-slate-400 dark:text-slate-500'}`}>
                      {(stats?.mem_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>

                  <td className="py-2 px-3 font-mono tabular-nums text-slate-600 dark:text-slate-300">
                    <span className={isOnline ? "text-emerald-600 dark:text-emerald-400" : "text-slate-400 dark:text-slate-500"}>
                      ↑{formatSpeed(isOnline ? (stats?.net_upload_speed ?? 0) : 0)}
                    </span>
                    <span className="mx-1 text-slate-300 dark:text-slate-600">/</span>
                    <span className={isOnline ? "text-sky-600 dark:text-sky-400" : "text-slate-400 dark:text-slate-500"}>
                      ↓{formatSpeed(isOnline ? (stats?.net_download_speed ?? 0) : 0)}
                    </span>
                  </td>

                  <td className="py-2 px-3">
                    {node ? (
                      <div
                        className="flex items-center gap-1.5 whitespace-nowrap"
                        title={`Xray 节点: ${formatNodeName(s.country_code, s.name)} (端口 :${node.listen_port})`}
                      >
                        <span
                          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                            isOnline && node.is_running ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-slate-400 dark:bg-slate-500'
                          }`}
                        />
                        <span
                          className={`text-xs ${
                            isOnline && node.is_running ? 'text-emerald-600 dark:text-emerald-400' : 'text-slate-400'
                          }`}
                        >
                          {!isOnline ? 'offline' : node.is_running ? 'running' : 'stopped'}
                        </span>
                        <span className="text-[10px] font-mono text-slate-400 dark:text-slate-500">
                          :{node.listen_port}
                        </span>
                      </div>
                    ) : (
                      <span className="text-slate-400 dark:text-slate-500 text-xs">—</span>
                    )}
                  </td>

                  <td className="py-2 px-3 text-right">
                    <div className="flex items-center justify-end gap-0.5">
                      {/* 终端 */}
                      <button
                        onClick={() => onOpenTTY(item)}
                        disabled={!isOnline}
                        className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-emerald-600 dark:hover:text-emerald-400 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer disabled:opacity-30 disabled:cursor-not-allowed disabled:hover:text-slate-400 disabled:hover:bg-transparent"
                        title={isOnline ? "打开终端" : "主机已离线，无法建立终端连接"}
                      >
                        <SquareTerminal size={14} className={isOnline ? "" : "text-slate-400 dark:text-slate-600"} />
                      </button>

                      {/* xray 启停：无节点时为部署 */}
                      {node ? (
                        <button
                          onClick={() =>
                            onToggleXray(item, node.is_running ? 'stop' : 'start')
                          }
                          className={`p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer ${
                            node.is_running
                              ? 'text-amber-500 dark:text-amber-400 hover:text-amber-600 dark:hover:text-amber-300'
                              : 'text-emerald-600 dark:text-emerald-400 hover:text-emerald-700 dark:hover:text-emerald-300'
                          }`}
                          title={node.is_running ? '停止服务' : '启动服务'}
                        >
                          {node.is_running ? <Pause size={13} /> : <Play size={13} />}
                        </button>
                      ) : (
                        <button
                          onClick={() => onDeploy(item)}
                          className="px-2 py-1 rounded-lg bg-sky-50 dark:bg-slate-800 hover:bg-sky-100 dark:hover:bg-slate-700 text-sky-600 dark:text-sky-400 border border-sky-200 dark:border-slate-700/80 text-[11px] font-medium transition flex items-center gap-1 cursor-pointer"
                          title="部署扩展服务"
                        >
                          <Plus size={12} />
                          <span>部署</span>
                        </button>
                      )}

                      {/* 扩展管理抽屉：日志 / 配置 / 分享 / 测活 / IP 质量 / 端口检测 */}
                      <button
                        onClick={() => onOpenDrawer(item)}
                        className="p-1.5 text-slate-500 dark:text-slate-300 hover:text-sky-600 dark:hover:text-sky-400 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                        title="更多操作（日志、配置、测活、IP 质量、升级 Agent）"
                      >
                        <SlidersHorizontal size={14} />
                      </button>

                      {/* 删除 */}
                      <button
                        onClick={() => onDelete(item)}
                        disabled={purgingId === s.id}
                        className="p-1.5 text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 rounded-lg hover:bg-rose-50 dark:hover:bg-rose-500/10 transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                        title="卸载并删除主机"
                      >
                        {purgingId === s.id ? (
                          <RotateCw size={13} className="animate-spin" />
                        ) : (
                          <Trash2 size={13} />
                        )}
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
