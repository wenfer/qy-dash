import React from 'react';
import { ServerWithStats } from '../types';
import { formatBytes, formatSpeed, getLatencyBadge } from '../utils/format';
import { QrCode, Play, Edit2, Trash2, SquareTerminal } from 'lucide-react';

interface ServerTableProps {
  items: ServerWithStats[];
  onDeploy: (item: ServerWithStats) => void;
  onShowQR: (item: ServerWithStats) => void;
  onEdit: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
  onOpenTTY: (item: ServerWithStats) => void;
}

export const ServerTable: React.FC<ServerTableProps> = ({
  items,
  onDeploy,
  onShowQR,
  onEdit,
  onDelete,
  onOpenTTY,
}) => {
  return (
    <div className="bg-slate-900/80 border border-slate-800 rounded-xl overflow-hidden">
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
              <th className="py-3 px-4">Xray 状态</th>
              <th className="py-3 px-4 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/60 font-mono">
            {items.map((item) => {
              const { server: s, stats, node } = item;
              const isOnline = stats?.ssh_reachable ?? false;
              const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1);

              return (
                <tr key={s.id} className="hover:bg-slate-800/40 transition">
                  <td className="py-3 px-4 font-sans font-bold text-white flex items-center space-x-2">
                    <span
                      className={`w-2 h-2 rounded-full ${
                        isOnline ? 'bg-emerald-400 shadow-sm shadow-emerald-400' : 'bg-rose-500'
                      }`}
                    />
                    <span>{s.name}</span>
                  </td>
                  <td className="py-3 px-4 text-slate-300">
                    {s.host}:{s.ssh_port}
                  </td>
                  <td className="py-3 px-4 font-sans">
                    <span className="px-2 py-0.5 rounded text-[10px] bg-slate-800 text-slate-300 border border-slate-700">
                      {s.network_type}
                    </span>
                  </td>
                  <td className="py-3 px-4 text-slate-400">
                    {stats?.os || 'Linux'} ({stats?.arch || '-'})
                  </td>
                  <td className="py-3 px-4">
                    <span
                      className={`px-2 py-0.5 rounded text-[10px] border ${latencyBadge.className}`}
                    >
                      {latencyBadge.text}
                    </span>
                  </td>
                  <td className="py-3 px-4">
                    <span className="text-slate-200">
                      {(stats?.cpu_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>
                  <td className="py-3 px-4">
                    <span className="text-slate-200">
                      {(stats?.mem_percent ?? 0).toFixed(1)}%
                    </span>
                  </td>
                  <td className="py-3 px-4 text-slate-300">
                    <span className="text-emerald-400">
                      ↑{formatSpeed(stats?.net_upload_speed ?? 0)}
                    </span>
                    <span className="mx-1 text-slate-600">/</span>
                    <span className="text-sky-400">
                      ↓{formatSpeed(stats?.net_download_speed ?? 0)}
                    </span>
                  </td>
                  <td className="py-3 px-4 font-sans">
                    {node ? (
                      node.is_running ? (
                        <span className="text-emerald-400 text-xs">● 运行中 ({node.listen_port})</span>
                      ) : (
                        <span className="text-rose-400 text-xs">○ 停止</span>
                      )
                    ) : (
                      <span className="text-slate-500 text-xs">未安装</span>
                    )}
                  </td>
                  <td className="py-3 px-4 text-right font-sans">
                    <div className="flex items-center justify-end space-x-1.5">
                      <button
                        onClick={() => onOpenTTY(item)}
                        className="p-1.5 text-slate-400 hover:text-emerald-400 rounded hover:bg-slate-800 transition"
                        title="打开 Web TTY 交互终端"
                      >
                        <SquareTerminal size={14} />
                      </button>
                      {node?.share_link && (
                        <button
                          onClick={() => onShowQR(item)}
                          className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800"
                          title="查看二维码"
                        >
                          <QrCode size={14} />
                        </button>
                      )}
                      <button
                        onClick={() => onDeploy(item)}
                        className="px-2 py-1 rounded bg-sky-500/15 hover:bg-sky-500 text-sky-400 hover:text-white text-xs transition"
                      >
                        {node ? '重装' : '部署'}
                      </button>
                      <button
                        onClick={() => onEdit(item)}
                        className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800"
                        title="编辑"
                      >
                        <Edit2 size={13} />
                      </button>
                      <button
                        onClick={() => onDelete(item)}
                        className="p-1.5 text-rose-400 hover:text-rose-300 rounded hover:bg-rose-500/10"
                        title="删除"
                      >
                        <Trash2 size={13} />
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
