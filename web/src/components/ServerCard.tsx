import React from 'react';
import { ServerWithStats } from '../types';
import { formatBytes, formatSpeed, formatUptime, getLatencyBadge } from '../utils/format';
import {
  ArrowUp,
  ArrowDown,
  QrCode,
  Play,
  Pause,
  RotateCw,
  Settings,
  Edit2,
  Trash2,
  SquareTerminal,
  Plus,
  FileCode,
  Search,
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
}) => {
  const { server: s, stats, node } = item;
  const isOnline = stats?.ssh_reachable ?? false;
  const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1);

  // Progress bar colors (sky-500 standard, rose-500 when >80% critical)
  const cpuPercent = stats?.cpu_percent ?? 0;
  const cpuBarColor = cpuPercent > 80 ? 'bg-rose-500' : 'bg-sky-500';
  const memPercent = stats?.mem_percent ?? 0;
  const memBarColor = memPercent > 80 ? 'bg-rose-500' : 'bg-sky-500';
  const diskPercent = stats?.disk_percent ?? 0;
  const diskBarColor = diskPercent > 80 ? 'bg-rose-500' : 'bg-sky-500';

  // Network tag
  let netTypeBadge = (
    <span className="text-[10px] font-medium px-2 py-0.5 rounded bg-slate-800 text-slate-300 border border-slate-700/80">
      IPv4
    </span>
  );
  if (s.network_type === 'dual_stack') {
    netTypeBadge = (
      <span className="text-[10px] font-medium px-2 py-0.5 rounded bg-slate-800 text-slate-300 border border-slate-700/80">
        双栈 Dual
      </span>
    );
  } else if (s.network_type === 'ipv4_nat') {
    netTypeBadge = (
      <span
        className="text-[10px] font-medium px-2 py-0.5 rounded bg-slate-800 text-slate-300 border border-slate-700/80"
        title={`允许的 NAT 端口段: ${s.nat_port_range}`}
      >
        NAT ({s.nat_port_range || '未配置'})
      </span>
    );
  } else if (s.network_type === 'ipv6_only') {
    netTypeBadge = (
      <span className="text-[10px] font-medium px-2 py-0.5 rounded bg-slate-800 text-slate-300 border border-slate-700/80">
        仅 IPv6 (NAT64)
      </span>
    );
  }


  return (
    <div className="bg-slate-900 border border-slate-800 rounded-lg p-5 flex flex-col justify-between hover:border-slate-700 transition">
      <div>
        {/* Header: Name, Status, Badges */}
        <div className="flex items-center justify-between mb-2">
          <div className="flex items-center space-x-2.5">
            <span
              className={`w-2 h-2 rounded-full ${
                isOnline ? 'bg-emerald-400' : 'bg-rose-500'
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
        <div className="text-[11px] text-slate-400 mb-3.5 flex items-center justify-between border-b border-slate-800/60 pb-2">
          <span className="font-mono truncate max-w-[200px]" title={`${s.host}:${s.ssh_port}`}>
            {s.host}:{s.ssh_port}
          </span>
          <span>{stats?.os ? `${stats.os} (${stats.arch})` : 'Linux'}</span>
        </div>

        {/* System Specs & Uptime */}
        <div className="flex items-center justify-between text-[11px] text-slate-400 mb-3 px-1">
          <span className="truncate max-w-[180px]" title={stats?.cpu_model || 'CPU'}>
            {stats?.cpu_model ? `${stats.cpu_model} (${stats.cpu_cores}核)` : '待探针探测'}
          </span>
          <span>在线: {formatUptime(stats?.uptime_seconds ?? 0)}</span>
        </div>

        {/* Resource Gauges */}
        <div className="bg-slate-950/60 rounded-md p-3 border border-slate-800/60 space-y-2.5 mb-3.5">
          {/* CPU Gauge */}
          <div>
            <div className="flex justify-between text-[11px] text-slate-400 mb-1">
              <span>CPU 占用</span>
              <span className="font-mono text-slate-200">{cpuPercent.toFixed(1)}%</span>
            </div>
            <div className="w-full bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${cpuBarColor}`}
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
            <div className="w-full bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${memBarColor}`}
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
            <div className="w-full bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${diskBarColor}`}
                style={{ width: `${Math.min(100, stats?.disk_percent ?? 0)}%` }}
              />
            </div>
          </div>
        </div>

        {/* Real-time Network Rates */}
        <div className="grid grid-cols-2 gap-2 text-xs bg-slate-950/40 p-2.5 rounded-lg border border-slate-800/40 mb-4">
          <div>
            <div className="text-emerald-400 flex items-center text-[11px]">
              <ArrowUp size={12} className="mr-0.5" />
              <span className="font-mono">{formatSpeed(stats?.net_upload_speed ?? 0)}</span>
            </div>
            <div className="text-[10px] text-slate-500 mt-0.5">
              总出: <span className="font-mono">{formatBytes(stats?.net_total_sent ?? 0)}</span>
            </div>
          </div>
          <div>
            <div className="text-sky-400 flex items-center text-[11px]">
              <ArrowDown size={12} className="mr-0.5" />
              <span className="font-mono">{formatSpeed(stats?.net_download_speed ?? 0)}</span>
            </div>
            <div className="text-[10px] text-slate-500 mt-0.5">
              总入: <span className="font-mono">{formatBytes(stats?.net_total_recv ?? 0)}</span>
            </div>
          </div>
        </div>
      </div>

      {/* Core Host Actions */}
      <div className="pt-3 border-t border-slate-800/80 flex items-center justify-between">
        <button
          onClick={() => onOpenTTY(item)}
          className="px-2.5 py-1 text-xs rounded bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 transition flex items-center space-x-1"
          title="打开 Web TTY 交互终端"
        >
          <SquareTerminal size={13} className="text-emerald-400" />
          <span>终端连接</span>
        </button>

        <div className="flex items-center space-x-1">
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

      {/* Optional Extension: Xray Protocol Block */}
      <div className="mt-3.5 pt-2.5 border-t border-slate-800/80 -mx-5 -mb-5 px-5 py-3 rounded-b-lg bg-slate-950/40 flex items-center justify-between text-xs">
        <div className="flex items-center space-x-2">
          <span className="text-[11px] text-slate-400">扩展:</span>
          {node ? (
            <div className="flex items-center space-x-1.5">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  node.is_running ? 'bg-emerald-400' : 'bg-slate-500'
                }`}
              />
              <span className="font-medium text-slate-200">
                Xray {node.is_running ? '运行中' : '已停止'}
              </span>
              <span className="text-[10px] font-mono text-slate-400">(:{node.listen_port})</span>
            </div>
          ) : (
            <span className="text-slate-400 text-[11px]">Xray 未启用</span>
          )}
        </div>

        <div className="flex items-center space-x-1">
          {node ? (
            <>
              {/* Start/Stop Service Toggle */}
              <button
                onClick={() => onToggleXray(item, node.is_running ? 'stop' : 'start')}
                className="p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition"
                title={node.is_running ? '停止 Xray 扩展服务' : '启动 Xray 扩展服务'}
              >
                {node.is_running ? <Pause size={13} /> : <Play size={13} />}
              </button>

              {/* Restart Service */}
              <button
                onClick={() => onToggleXray(item, 'restart')}
                className="p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition"
                title="重启 Xray 扩展服务"
              >
                <RotateCw size={13} />
              </button>

              {/* Xray Config & Inbounds */}
              <button
                onClick={() => onManageXrayConfig(item)}
                className="p-1 rounded text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition"
                title="查看与修改 Xray 配置文件及连接通道"
              >
                <FileCode size={13} />
              </button>

              {/* Reconfigure / Deploy */}
              <button
                onClick={() => onDeploy(item)}
                className="p-1 rounded text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition"
                title="重新配置 / 重新部署 Xray"
              >
                <Settings size={13} />
              </button>

              {/* Share QR */}
              {node.share_link && (
                <button
                  onClick={() => onShowQR(item)}
                  className="p-1 rounded text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition"
                  title="查看节点二维码与客户端链接"
                >
                  <QrCode size={13} />
                </button>
              )}

              {/* Uninstall Extension */}
              <button
                onClick={() => onUninstallXray(item)}
                className="p-1 rounded text-slate-400 hover:text-rose-400 hover:bg-slate-800 transition"
                title="彻底卸载 Xray 扩展 (清理远端文件与DNS解析)"
              >
                <Trash2 size={13} />
              </button>
            </>
          ) : (
            <div className="flex items-center space-x-1.5">
              <button
                onClick={() => onManageXrayConfig(item)}
                className="px-2 py-1 text-[11px] rounded border border-slate-800 bg-slate-900 hover:bg-slate-800 text-slate-300 transition flex items-center space-x-1 cursor-pointer"
                title="读取服务器上已有的 Xray 配置文件与连接方式"
              >
                <Search size={11} />
                <span>读取配置</span>
              </button>
              <button
                onClick={() => onDeploy(item)}
                className="px-2 py-1 text-[11px] rounded bg-sky-500/15 hover:bg-sky-500 text-sky-400 hover:text-white border border-sky-500/30 transition flex items-center space-x-1 cursor-pointer"
                title="按需安装配置 Xray 节点服务"
              >
                <Plus size={11} />
                <span>安装扩展</span>
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
