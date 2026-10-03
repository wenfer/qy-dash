import React from 'react';
import { ServerWithStats } from '../types';
import { formatBytes, formatSpeed, formatUptime, getLatencyBadge } from '../utils/format';
import { ArrowUp, ArrowDown, QrCode, Play, Edit2, Trash2, SquareTerminal } from 'lucide-react';

interface ServerCardProps {
  item: ServerWithStats;
  onDeploy: (item: ServerWithStats) => void;
  onShowQR: (item: ServerWithStats) => void;
  onEdit: (item: ServerWithStats) => void;
  onDelete: (item: ServerWithStats) => void;
  onOpenTTY: (item: ServerWithStats) => void;
}

export const ServerCard: React.FC<ServerCardProps> = ({
  item,
  onDeploy,
  onShowQR,
  onEdit,
  onDelete,
  onOpenTTY,
}) => {
  const { server: s, stats, node } = item;
  const isOnline = stats?.ssh_reachable ?? false;
  const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1);

  // CPU progress color
  const cpuPercent = stats?.cpu_percent ?? 0;
  let cpuBarColor = 'bg-sky-500';
  if (cpuPercent > 80) cpuBarColor = 'bg-rose-500';
  else if (cpuPercent > 50) cpuBarColor = 'bg-amber-500';

  // Network tag
  let netTypeBadge = (
    <span className="text-[10px] font-medium px-2 py-0.5 rounded bg-blue-500/10 text-blue-400 border border-blue-500/20">
      IPv4
    </span>
  );
  if (s.network_type === 'dual_stack') {
    netTypeBadge = (
      <span className="text-[10px] font-medium px-2 py-0.5 rounded bg-purple-500/10 text-purple-400 border border-purple-500/20">
        双栈 Dual
      </span>
    );
  } else if (s.network_type === 'ipv4_nat') {
    netTypeBadge = (
      <span
        className="text-[10px] font-medium px-2 py-0.5 rounded bg-amber-500/10 text-amber-400 border border-amber-500/20"
        title={`允许的 NAT 端口段: ${s.nat_port_range}`}
      >
        NAT ({s.nat_port_range || '未配置'})
      </span>
    );
  } else if (s.network_type === 'ipv6_only') {
    netTypeBadge = (
      <span className="text-[10px] font-medium px-2 py-0.5 rounded bg-cyan-500/10 text-cyan-400 border border-cyan-500/20">
        仅 IPv6 (NAT64)
      </span>
    );
  }

  // Xray service badge
  let xrayBadge = <span className="text-xs text-slate-500">未安装 Xray</span>;
  if (node) {
    if (node.is_running) {
      xrayBadge = (
        <span className="inline-flex items-center text-xs font-medium px-2 py-0.5 rounded bg-emerald-500/10 text-emerald-400 border border-emerald-500/30">
          <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 mr-1.5 animate-pulse" />
          Xray 运行中 ({node.listen_port})
        </span>
      );
    } else {
      xrayBadge = (
        <span className="inline-flex items-center text-xs font-medium px-2 py-0.5 rounded bg-rose-500/10 text-rose-400 border border-rose-500/30">
          <span className="w-1.5 h-1.5 rounded-full bg-rose-400 mr-1.5" />
          Xray 停止 ({node.listen_port})
        </span>
      );
    }
  }

  return (
    <div className="bg-slate-900/80 border border-slate-800 rounded-xl p-5 flex flex-col justify-between hover:border-slate-700 transition">
      <div>
        {/* Header: Name, Status, Badges */}
        <div className="flex items-center justify-between mb-2">
          <div className="flex items-center space-x-2.5">
            <span
              className={`w-2.5 h-2.5 rounded-full ${
                isOnline ? 'bg-emerald-400 shadow-sm shadow-emerald-400' : 'bg-rose-500'
              }`}
            />
            <h3 className="font-bold text-white text-base tracking-wide truncate max-w-[160px]">
              {s.name}
            </h3>
          </div>
          <div className="flex items-center space-x-2">
            <span
              className={`text-[10px] font-mono px-2 py-0.5 rounded border ${latencyBadge.className}`}
            >
              {latencyBadge.text}
            </span>
            {netTypeBadge}
          </div>
        </div>

        {/* Subtitle: Host, Specs, Uptime */}
        <div className="text-[11px] text-slate-400 font-mono mb-3.5 flex items-center justify-between border-b border-slate-800/60 pb-2">
          <span className="truncate max-w-[200px]" title={`${s.host}:${s.ssh_port}`}>
            {s.host}:{s.ssh_port}
          </span>
          <span>{stats?.os ? `${stats.os} (${stats.arch})` : 'Linux'}</span>
        </div>

        {/* System Specs & Uptime */}
        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-3 px-1">
          <span className="truncate max-w-[180px]" title={stats?.cpu_model || 'CPU'}>
            {stats?.cpu_model ? `${stats.cpu_model} (${stats.cpu_cores}核)` : '待探针探测'}
          </span>
          <span className="font-mono">在线: {formatUptime(stats?.uptime_seconds ?? 0)}</span>
        </div>

        {/* Resource Gauges */}
        <div className="bg-slate-950/60 rounded-lg p-3 border border-slate-800/60 space-y-2.5 mb-3.5">
          {/* CPU Gauge */}
          <div>
            <div className="flex justify-between text-[11px] text-slate-400 mb-1">
              <span>CPU 占用</span>
              <span className="font-mono text-slate-200">{cpuPercent.toFixed(1)}%</span>
            </div>
            <div className="w-full bg-slate-800 rounded-full h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-full transition-all duration-500 ${cpuBarColor}`}
                style={{ width: `${Math.min(100, cpuPercent)}%` }}
              />
            </div>
          </div>

          {/* Memory Gauge */}
          <div>
            <div className="flex justify-between text-[11px] text-slate-400 mb-1">
              <span>
                内存 ({formatBytes(stats?.mem_used ?? 0)} / {formatBytes(stats?.mem_total ?? 0)})
              </span>
              <span className="font-mono text-slate-200">
                {(stats?.mem_percent ?? 0).toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800 rounded-full h-1.5 overflow-hidden">
              <div
                className="bg-purple-500 h-1.5 rounded-full transition-all duration-500"
                style={{ width: `${Math.min(100, stats?.mem_percent ?? 0)}%` }}
              />
            </div>
          </div>

          {/* Disk Gauge */}
          <div>
            <div className="flex justify-between text-[11px] text-slate-400 mb-1">
              <span>
                磁盘 ({formatBytes(stats?.disk_used ?? 0)} / {formatBytes(stats?.disk_total ?? 0)})
              </span>
              <span className="font-mono text-slate-200">
                {(stats?.disk_percent ?? 0).toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800 rounded-full h-1.5 overflow-hidden">
              <div
                className="bg-emerald-500 h-1.5 rounded-full transition-all duration-500"
                style={{ width: `${Math.min(100, stats?.disk_percent ?? 0)}%` }}
              />
            </div>
          </div>
        </div>

        {/* Real-time Network Rates */}
        <div className="grid grid-cols-2 gap-2 text-xs font-mono bg-slate-950/40 p-2.5 rounded-lg border border-slate-800/40 mb-4">
          <div>
            <div className="text-emerald-400 flex items-center text-[11px]">
              <ArrowUp size={12} className="mr-0.5" />
              <span>{formatSpeed(stats?.net_upload_speed ?? 0)}</span>
            </div>
            <div className="text-[10px] text-slate-500 mt-0.5">
              总出: {formatBytes(stats?.net_total_sent ?? 0)}
            </div>
          </div>
          <div>
            <div className="text-sky-400 flex items-center text-[11px]">
              <ArrowDown size={12} className="mr-0.5" />
              <span>{formatSpeed(stats?.net_download_speed ?? 0)}</span>
            </div>
            <div className="text-[10px] text-slate-500 mt-0.5">
              总入: {formatBytes(stats?.net_total_recv ?? 0)}
            </div>
          </div>
        </div>
      </div>

      {/* Footer Actions */}
      <div className="pt-3 border-t border-slate-800/80 flex items-center justify-between">
        <div>{xrayBadge}</div>
        <div className="flex items-center space-x-1.5">
          <button
            onClick={() => onOpenTTY(item)}
            className="px-2.5 py-1 text-xs rounded bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 transition flex items-center space-x-1"
            title="打开 Web TTY 交互终端"
          >
            <SquareTerminal size={13} className="text-emerald-400" />
            <span>终端</span>
          </button>

          {node?.share_link && (
            <button
              onClick={() => onShowQR(item)}
              className="px-2.5 py-1 text-xs rounded bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 transition flex items-center space-x-1"
              title="查看节点二维码与分享链接"
            >
              <QrCode size={13} />
              <span>链接</span>
            </button>
          )}

          <button
            onClick={() => onDeploy(item)}
            className="px-2.5 py-1 text-xs rounded bg-sky-500/15 hover:bg-sky-500 text-sky-400 hover:text-white border border-sky-500/30 transition flex items-center space-x-1"
          >
            <Play size={12} />
            <span>{node ? '重装' : '部署'}</span>
          </button>

          <button
            onClick={() => onEdit(item)}
            className="p-1.5 text-slate-400 hover:text-slate-200 rounded hover:bg-slate-800 transition"
            title="编辑服务器配置"
          >
            <Edit2 size={13} />
          </button>

          <button
            onClick={() => onDelete(item)}
            className="p-1.5 text-rose-400 hover:text-rose-300 rounded hover:bg-rose-500/10 transition"
            title="删除服务器"
          >
            <Trash2 size={13} />
          </button>
        </div>
      </div>
    </div>
  );
};
