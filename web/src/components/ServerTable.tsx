import React, { useState } from 'react';
import { ServerWithStats } from '../types';
import { APP_VERSION, isAgentUpgradable } from '../utils/version';
import {
  formatBytes,
  formatSpeed,
  getLatencyBadge,
  formatNetworkType,
  getServerIPs,
} from '../utils/format';
import {
  QrCode,
  Play,
  Pause,
  RotateCw,
  Edit2,
  Trash2,
  SquareTerminal,
  Plus,
  FileCode,
  Copy,
  Check,
  ArrowUpCircle,
  SlidersHorizontal,
  FileText,
  Zap,
} from 'lucide-react';

interface ServerTableProps {
  items: ServerWithStats[];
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
    <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
      <div className="overflow-x-auto">
        <table className="w-full text-left text-xs">
          <thead className="bg-slate-950/80 border-b border-slate-800/80 text-slate-400 font-medium">
            <tr>
              <th className="py-2 px-3">节点别名</th>
              <th className="py-2 px-3">主机地址</th>
              <th className="py-2 px-3">网络栈</th>
              <th className="py-2 px-3">系统/架构</th>
              <th className="py-2 px-3">网络延迟</th>
              <th className="py-2 px-3">CPU</th>
              <th className="py-2 px-3">内存占用</th>
              <th className="py-2 px-3">实时出/入带宽</th>
              <th className="py-2 px-3">Xray 服务</th>
              <th className="py-2 px-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/50">
            {items.map((item) => {
              const { server: s, stats, node } = item;
              const isOnline = (stats?.ssh_reachable ?? false) || s.status === 'online';
              const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1, isOnline);
              const netLabel = formatNetworkType(s.network_type, s.nat_port_range);
              const ips = getServerIPs(s);
              const canUpgrade = isAgentUpgradable(APP_VERSION, stats?.agent_version);

              return (
                <tr key={s.id} className="hover:bg-slate-800/35 transition-colors">
                  <td className="py-2 px-3 font-bold text-white flex items-center space-x-2">
                    <span
                      className={`w-2 h-2 rounded-full shrink-0 ${
                        isOnline ? 'bg-emerald-400' : 'bg-rose-500'
                      }`}
                    />
                    <div className="flex flex-col min-w-0">
                      <span className="truncate max-w-[140px]" title={s.name}>
                        {s.name}
                      </span>
                      <span className="text-[10px] text-slate-400 font-mono font-normal flex items-center space-x-1">
                        <span>v{stats?.agent_version || '--'}</span>
                        {canUpgrade && (
                          <button
                            type="button"
                            onClick={() => onUpgradeAgent(item)}
                            className="text-amber-400 hover:text-amber-300 transition cursor-pointer"
                            title={`发现新版本 Agent (可更新至 v${APP_VERSION})`}
                          >
                            <ArrowUpCircle size={11} />
                          </button>
                        )}
                      </span>
                    </div>
                  </td>

                  <td className="py-2 px-3 font-mono text-slate-300">
                    <div className="space-y-1">
                      {ips.ipv4 && (
                        <div className="flex items-center space-x-1.5">
                          <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-slate-800 text-slate-300 border border-slate-700/80 shrink-0">
                            v4
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-v4`, ips.ipv4)}
                            className="inline-flex items-center space-x-1 hover:text-sky-400 transition cursor-pointer"
                            title="点击复制 IPv4"
                          >
                            <span>{ips.ipv4}</span>
                            {copiedId === `${s.id}-v4` ? (
                              <Check size={11} className="text-emerald-400" />
                            ) : (
                              <Copy size={11} className="text-slate-600 hover:text-slate-400" />
                            )}
                          </button>
                        </div>
                      )}

                      {ips.ipv6 && (
                        <div className="flex items-center space-x-1.5">
                          <span className="text-[9px] font-mono px-1 py-0.2 rounded font-semibold bg-slate-800 text-slate-300 border border-slate-700/80 shrink-0">
                            v6
                          </span>
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-v6`, ips.ipv6)}
                            className="inline-flex items-center space-x-1 hover:text-sky-400 transition cursor-pointer truncate max-w-[150px]"
                            title={`点击复制 IPv6: ${ips.ipv6}`}
                          >
                            <span className="truncate">{ips.ipv6}</span>
                            {copiedId === `${s.id}-v6` ? (
                              <Check size={11} className="text-emerald-400 shrink-0" />
                            ) : (
                              <Copy size={11} className="text-slate-600 hover:text-slate-400 shrink-0" />
                            )}
                          </button>
                        </div>
                      )}

                      {ips.domain && (
                        <div className="flex items-center space-x-1.5">
                          <button
                            type="button"
                            onClick={() => handleCopy(`${s.id}-domain`, ips.domain)}
                            className="inline-flex items-center space-x-1 hover:text-sky-400 transition cursor-pointer"
                            title="点击复制域名"
                          >
                            <span>{ips.domain}</span>
                            {copiedId === `${s.id}-domain` ? (
                              <Check size={11} className="text-emerald-400" />
                            ) : (
                              <Copy size={11} className="text-slate-600 hover:text-slate-400" />
                            )}
                          </button>
                        </div>
                      )}
                    </div>
                  </td>

                  <td className="py-2 px-3">
                    <span className="px-2 py-0.5 rounded text-[10px] font-medium bg-slate-800/80 text-slate-300 border border-slate-700/60">
                      {netLabel}
                    </span>
                  </td>

                  <td className="py-2 px-3 text-slate-400">
                    {stats?.os || 'Linux'} ({stats?.arch || '-'})
                  </td>

                  <td className="py-2 px-3">
                    <span
                      className={`px-2 py-0.5 rounded text-[10px] font-mono border ${latencyBadge.className}`}
                    >
                      {latencyBadge.text}
                    </span>
                  </td>

                  <td className="py-2 px-3">
                    <span className="text-slate-200 font-mono tabular-nums">
                      {(stats?.cpu_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>

                  <td className="py-2 px-3">
                    <span className="text-slate-200 font-mono tabular-nums">
                      {(stats?.mem_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>

                  <td className="py-2 px-3 font-mono tabular-nums text-slate-300">
                    <span className="text-emerald-400">
                      ↑{formatSpeed(stats?.net_upload_speed ?? 0)}
                    </span>
                    <span className="mx-1 text-slate-600">/</span>
                    <span className="text-sky-400">
                      ↓{formatSpeed(stats?.net_download_speed ?? 0)}
                    </span>
                  </td>

                  <td className="py-2 px-3">
                    {node ? (
                      <div className="flex items-center space-x-1.5">
                        <span
                          className={`w-1.5 h-1.5 rounded-full ${
                            isOnline && node.is_running ? 'bg-emerald-400' : 'bg-slate-500'
                          }`}
                        />
                        <span
                          className={`text-xs ${
                            isOnline && node.is_running ? 'text-emerald-400' : 'text-slate-400'
                          }`}
                        >
                          {!isOnline ? '主机离线' : node.is_running ? '运行中' : '已停止'}
                        </span>
                        <span className="text-[10px] font-mono text-slate-400">
                          (:{node.listen_port})
                        </span>
                      </div>
                    ) : (
                      <span className="text-slate-500 text-xs">未启用</span>
                    )}
                  </td>

                  <td className="py-2 px-3 text-right">
                    <div className="flex items-center justify-end space-x-1.5">
                      {/* Web TTY Terminal */}
                      <button
                        onClick={() => onOpenTTY(item)}
                        className="p-1.5 text-slate-300 hover:text-emerald-400 rounded-lg hover:bg-slate-800 transition cursor-pointer"
                        title="打开终端"
                      >
                        <SquareTerminal size={14} />
                      </button>

                      {/* Log Viewer Trigger */}
                      {onOpenLogs && (
                        <button
                          onClick={() => onOpenLogs(item, node ? 'xray' : 'deploy')}
                          className="p-1.5 text-slate-300 hover:text-sky-400 rounded-lg hover:bg-slate-800 transition cursor-pointer"
                          title="查看节点服务与部署日志"
                        >
                          <FileText size={14} />
                        </button>
                      )}

                      {/* Xray Quick Actions */}
                      {node ? (
                        <>
                          <button
                            onClick={() =>
                              onToggleXray(item, node.is_running ? 'stop' : 'start')
                            }
                            className={`p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer ${
                              node.is_running
                                ? 'text-amber-400 hover:text-amber-300'
                                : 'text-emerald-400 hover:text-emerald-300'
                            }`}
                            title={node.is_running ? '停止服务' : '启动服务'}
                          >
                            {node.is_running ? <Pause size={13} /> : <Play size={13} />}
                          </button>

                          {node.share_link ? (
                            <button
                              onClick={() => onShowQR(item)}
                              className="p-1.5 text-slate-300 hover:text-sky-400 rounded-lg hover:bg-slate-800 transition cursor-pointer"
                              title="分享扫码"
                            >
                              <QrCode size={14} />
                            </button>
                          ) : (
                            <button
                              onClick={() => onManageXrayConfig(item)}
                              className="p-1.5 text-slate-300 hover:text-sky-400 rounded-lg hover:bg-slate-800 transition cursor-pointer"
                              title="查看配置"
                            >
                              <FileCode size={14} />
                            </button>
                          )}
                          {onProbeXray && (
                            <button
                              onClick={() => onProbeXray(item)}
                              className="p-1.5 text-slate-300 hover:text-sky-400 rounded-lg hover:bg-slate-800 transition cursor-pointer"
                              title="节点双维连通性测活"
                            >
                              <Zap size={14} className="text-sky-400" />
                            </button>
                          )}
                        </>
                      ) : (
                        <button
                          onClick={() => onDeploy(item)}
                          className="px-2 py-1 rounded-lg bg-slate-800 hover:bg-slate-700 text-sky-400 border border-slate-700/80 text-[11px] font-medium transition flex items-center space-x-1 cursor-pointer"
                          title="部署扩展服务"
                        >
                          <Plus size={12} />
                          <span>部署</span>
                        </button>
                      )}

                      {/* Drawer Management Panel */}
                      <button
                        onClick={() => onOpenDrawer(item)}
                        className="px-2.5 py-1 text-xs rounded-lg bg-sky-950/60 hover:bg-sky-900/80 text-sky-300 hover:text-sky-200 border border-sky-800/60 transition flex items-center space-x-1.5 cursor-pointer font-medium ml-1"
                        title="打开节点扩展与管理抽屉"
                      >
                        <SlidersHorizontal size={12} />
                        <span>管理</span>
                      </button>

                      {/* Edit Host */}
                      <button
                        onClick={() => onEdit(item)}
                        className="p-1.5 text-slate-400 hover:text-sky-400 rounded-lg hover:bg-slate-800 transition cursor-pointer"
                        title="编辑主机"
                      >
                        <Edit2 size={13} />
                      </button>

                      {/* Dual-Sided Purge: uninstall Xray + Agent, clean DNS, drop records */}
                      <button
                        onClick={() => onDelete(item)}
                        disabled={purgingId === s.id}
                        className="p-1.5 text-slate-400 hover:text-rose-400 rounded-lg hover:bg-rose-500/10 transition cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
                        title="卸载并删除主机（清理 Xray、Agent 探针与 DNS 解析）"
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
