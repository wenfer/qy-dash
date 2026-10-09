import React, { useState } from 'react';
import { ServerWithStats } from '../types';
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
  Settings,
  Plus,
  FileCode,
  Search,
  Copy,
  Check,
  ArrowUpCircle,
  Globe,
  Activity,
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
              <th className="py-3 px-4">节点别名</th>
              <th className="py-3 px-4">主机地址</th>
              <th className="py-3 px-4">网络栈</th>
              <th className="py-3 px-4">系统/架构</th>
              <th className="py-3 px-4">网络延迟</th>
              <th className="py-3 px-4">CPU</th>
              <th className="py-3 px-4">内存占用</th>
              <th className="py-3 px-4">实时出/入带宽</th>
              <th className="py-3 px-4">Xray 服务</th>
              <th className="py-3 px-4 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/50">
            {items.map((item) => {
              const { server: s, stats, node } = item;
              const isOnline = (stats?.ssh_reachable ?? false) || s.status === 'online';
              const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1, isOnline);
              const netLabel = formatNetworkType(s.network_type, s.nat_port_range);
              const ips = getServerIPs(s);

              return (
                <tr key={s.id} className="hover:bg-slate-800/35 transition-colors">
                  <td className="py-3 px-4 font-bold text-white flex items-center space-x-2">
                    <span
                      className={`w-2 h-2 rounded-full shrink-0 ${
                        isOnline ? 'bg-emerald-400' : 'bg-rose-500'
                      }`}
                    />
                    <div className="flex flex-col min-w-0">
                      <span className="truncate max-w-[140px]" title={s.name}>
                        {s.name}
                      </span>
                      <span className="text-[10px] text-slate-400 font-mono font-normal">
                        v{stats?.agent_version || '2.0.1'}
                      </span>
                    </div>
                  </td>

                  <td className="py-3 px-4 font-mono text-slate-300">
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

                  <td className="py-3 px-4">
                    <span className="px-2 py-0.5 rounded text-[10px] font-medium bg-slate-800/80 text-slate-300 border border-slate-700/60">
                      {netLabel}
                    </span>
                  </td>

                  <td className="py-3 px-4 text-slate-400">
                    {stats?.os || 'Linux'} ({stats?.arch || '-'})
                  </td>

                  <td className="py-3 px-4">
                    <span
                      className={`px-2 py-0.5 rounded text-[10px] font-mono border ${latencyBadge.className}`}
                    >
                      {latencyBadge.text}
                    </span>
                  </td>

                  <td className="py-3 px-4">
                    <span className="text-slate-200 font-mono tabular-nums">
                      {(stats?.cpu_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>

                  <td className="py-3 px-4">
                    <span className="text-slate-200 font-mono tabular-nums">
                      {(stats?.mem_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>

                  <td className="py-3 px-4 font-mono tabular-nums text-slate-300">
                    <span className="text-emerald-400">
                      ↑{formatSpeed(stats?.net_upload_speed ?? 0)}
                    </span>
                    <span className="mx-1 text-slate-600">/</span>
                    <span className="text-sky-400">
                      ↓{formatSpeed(stats?.net_download_speed ?? 0)}
                    </span>
                  </td>

                  <td className="py-3 px-4">
                    {node ? (
                      <div className="flex items-center space-x-1.5">
                        <span
                          className={`w-1.5 h-1.5 rounded-full ${
                            node.is_running ? 'bg-emerald-400' : 'bg-slate-500'
                          }`}
                        />
                        <span
                          className={`text-xs ${
                            node.is_running ? 'text-emerald-400' : 'text-slate-400'
                          }`}
                        >
                          {node.is_running ? '运行中' : '已停止'}
                        </span>
                        <span className="text-[10px] font-mono text-slate-400">
                          (:{node.listen_port})
                        </span>
                      </div>
                    ) : (
                      <span className="text-slate-500 text-xs">未启用</span>
                    )}
                  </td>

                  <td className="py-3 px-4 text-right">
                    <div className="flex items-center justify-end space-x-1">
                      {/* Web TTY */}
                      <button
                        onClick={() => onOpenTTY(item)}
                        className="p-1.5 text-slate-400 hover:text-emerald-400 rounded hover:bg-slate-800 transition"
                        title="打开终端"
                      >
                        <SquareTerminal size={14} />
                      </button>

                      {/* Upgrade Agent */}
                      <button
                        onClick={() => onUpgradeAgent(item)}
                        className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition cursor-pointer"
                        title="自动更新 / 重新安装 Agent 客户端"
                      >
                        <ArrowUpCircle size={14} />
                      </button>

                      {/* IP Quality & Songzhong Test */}
                      {onCheckIPQuality && (
                        <button
                          onClick={() => onCheckIPQuality(item)}
                          className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition cursor-pointer"
                          title="IP 质量与送中检测"
                        >
                          <Globe size={14} />
                        </button>
                      )}

                      {/* IP Port Connectivity Test */}
                      {onCheckPortConnectivity && (
                        <button
                          onClick={() => onCheckPortConnectivity(item)}
                          className="p-1.5 text-slate-400 hover:text-emerald-400 rounded hover:bg-slate-800 transition cursor-pointer"
                          title="IP 端口连通性检查"
                        >
                          <Activity size={14} />
                        </button>
                      )}

                      {/* Edit */}
                      <button
                        onClick={() => onEdit(item)}
                        className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
                        title="编辑节点属性"
                      >
                        <Edit2 size={13} />
                      </button>

                      {/* Delete */}
                      <button
                        onClick={() => onDelete(item)}
                        className="p-1.5 text-slate-400 hover:text-rose-400 rounded hover:bg-rose-500/10 transition"
                        title="删除节点"
                      >
                        <Trash2 size={13} />
                      </button>

                      <span className="text-slate-700 mx-1">|</span>

                      {/* Xray Extension Operations */}
                      {node ? (
                        <>
                          <button
                            onClick={() =>
                              onToggleXray(item, node.is_running ? 'stop' : 'start')
                            }
                            className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
                            title={node.is_running ? '停止服务' : '启动服务'}
                          >
                            {node.is_running ? <Pause size={13} /> : <Play size={13} />}
                          </button>
                          <button
                            onClick={() => onToggleXray(item, 'restart')}
                            className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
                            title="重启服务"
                          >
                            <RotateCw size={13} />
                          </button>
                          <button
                            onClick={() => onManageXrayConfig(item)}
                            className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition"
                            title="配置与连接"
                          >
                            <FileCode size={13} />
                          </button>
                          <button
                            onClick={() => onDeploy(item)}
                            className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition"
                            title="重新配置/部署"
                          >
                            <Settings size={13} />
                          </button>
                          {node.share_link && (
                            <button
                              onClick={() => onShowQR(item)}
                              className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition"
                              title="分享二维码"
                            >
                              <QrCode size={13} />
                            </button>
                          )}
                          <button
                            onClick={() => onUninstallXray(item)}
                            className="p-1.5 text-slate-400 hover:text-rose-400 rounded hover:bg-slate-800 transition"
                            title="卸载扩展"
                          >
                            <Trash2 size={13} />
                          </button>
                        </>
                      ) : (
                        <div className="flex items-center space-x-1">
                          <button
                            onClick={() => onManageXrayConfig(item)}
                            className="px-2 py-0.5 rounded border border-slate-800 bg-slate-950/60 hover:bg-slate-800 text-slate-400 hover:text-slate-200 text-[11px] transition flex items-center space-x-0.5 cursor-pointer"
                            title="探测现有配置"
                          >
                            <Search size={11} />
                            <span>探测</span>
                          </button>
                          <button
                            onClick={() => onDeploy(item)}
                            className="px-2 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-sky-400 border border-slate-700 text-[11px] transition flex items-center space-x-0.5 cursor-pointer"
                            title="部署扩展服务"
                          >
                            <Plus size={11} />
                            <span>部署</span>
                          </button>
                        </div>
                      )}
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
