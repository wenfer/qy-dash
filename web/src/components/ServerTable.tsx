import React from 'react';
import { ServerWithStats } from '../types';
import { formatBytes, formatSpeed, getLatencyBadge } from '../utils/format';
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
  Search,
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
}) => {
  return (
    <div className="bg-slate-900/80 border border-slate-800 rounded-lg overflow-hidden">
      <div className="overflow-x-auto">
        <table className="w-full text-left text-xs">
          <thead className="bg-slate-950/70 border-b border-slate-800 text-slate-400 font-medium">
            <tr>
              <th className="py-3 px-4">节点别名</th>
              <th className="py-3 px-4">地址与端口</th>
              <th className="py-3 px-4">网络类型</th>
              <th className="py-3 px-4">系统/架构</th>
              <th className="py-3 px-4">延迟</th>
              <th className="py-3 px-4">CPU</th>
              <th className="py-3 px-4">内存</th>
              <th className="py-3 px-4">网络带宽 (出/入)</th>
              <th className="py-3 px-4">扩展: Xray 服务</th>
              <th className="py-3 px-4 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/60">
            {items.map((item) => {
              const { server: s, stats, node } = item;
              const isOnline = stats?.ssh_reachable ?? false;
              const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1);

              return (
                <tr key={s.id} className="hover:bg-slate-800/40 transition">
                  <td className="py-3 px-4 font-bold text-white flex items-center space-x-2">
                    <span
                      className={`w-2 h-2 rounded-full ${
                        isOnline ? 'bg-emerald-400' : 'bg-rose-500'
                      }`}
                    />
                    <span>{s.name}</span>
                  </td>
                  <td className="py-3 px-4 text-slate-300 font-mono">
                    {s.host}:{s.ssh_port}
                  </td>
                  <td className="py-3 px-4">
                    <span className="px-2 py-0.5 rounded text-[10px] bg-slate-800 text-slate-300 border border-slate-700">
                      {s.network_type}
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
                    <span className="text-slate-200 font-mono">
                      {(stats?.cpu_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>
                  <td className="py-3 px-4">
                    <span className="text-slate-200 font-mono">
                      {(stats?.mem_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>
                  <td className="py-3 px-4 text-slate-300 font-mono">
                    <span className="text-emerald-400">
                      ↑{formatSpeed(stats?.net_upload_speed ?? 0)}
                    </span>
                    <span className="mx-1 text-slate-600 font-sans">/</span>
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
                      <span className="text-slate-400 text-xs">未启用</span>
                    )}
                  </td>
                  <td className="py-3 px-4 text-right">
                    <div className="flex items-center justify-end space-x-1">
                      {/* Web TTY */}
                      <button
                        onClick={() => onOpenTTY(item)}
                        className="p-1.5 text-slate-400 hover:text-emerald-400 rounded hover:bg-slate-800 transition"
                        title="打开 Web TTY 交互终端"
                      >
                        <SquareTerminal size={14} />
                      </button>

                      {/* Edit */}
                      <button
                        onClick={() => onEdit(item)}
                        className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
                        title="编辑服务器配置"
                      >
                        <Edit2 size={13} />
                      </button>

                      {/* Delete Server */}
                      <button
                        onClick={() => onDelete(item)}
                        className="p-1.5 text-rose-400 hover:text-rose-300 rounded hover:bg-rose-500/10 transition"
                        title="删除服务器"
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
                            title={node.is_running ? '停止 Xray 扩展服务' : '启动 Xray 扩展服务'}
                          >
                            {node.is_running ? <Pause size={13} /> : <Play size={13} />}
                          </button>
                          <button
                            onClick={() => onToggleXray(item, 'restart')}
                            className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
                            title="重启 Xray 扩展服务"
                          >
                            <RotateCw size={13} />
                          </button>
                          <button
                            onClick={() => onManageXrayConfig(item)}
                            className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition"
                            title="查看与修改 Xray 配置及连接通道"
                          >
                            <FileCode size={13} />
                          </button>
                          {node.share_link && (
                            <button
                              onClick={() => onShowQR(item)}
                              className="p-1.5 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition"
                              title="查看二维码与客户端链接"
                            >
                              <QrCode size={13} />
                            </button>
                          )}
                          <button
                            onClick={() => onUninstallXray(item)}
                            className="p-1.5 text-slate-400 hover:text-rose-400 rounded hover:bg-slate-800 transition"
                            title="彻底卸载 Xray 扩展服务"
                          >
                            <Trash2 size={13} />
                          </button>
                        </>
                      ) : (
                        <div className="flex items-center space-x-1">
                          <button
                            onClick={() => onManageXrayConfig(item)}
                            className="px-2 py-0.5 rounded border border-slate-800 bg-slate-900 hover:bg-slate-800 text-slate-300 text-[11px] transition flex items-center space-x-0.5 cursor-pointer"
                            title="读取服务器上已有的 Xray 配置与连接方式"
                          >
                            <Search size={11} />
                            <span>读取</span>
                          </button>
                          <button
                            onClick={() => onDeploy(item)}
                            className="px-2 py-0.5 rounded bg-sky-500/15 hover:bg-sky-500 text-sky-400 hover:text-white text-[11px] transition flex items-center space-x-0.5 cursor-pointer"
                            title="安装 Xray 协议扩展"
                          >
                            <Plus size={11} />
                            <span>安装</span>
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
