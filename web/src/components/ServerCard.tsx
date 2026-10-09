import React, { useState } from 'react';
import { ServerWithStats } from '../types';
import {
  formatBytes,
  formatSpeed,
  formatUptime,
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
  Cpu,
  HardDrive,
  Layers,
  ArrowUpCircle,
  Globe,
  Activity,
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
}) => {
  const { server: s, stats, node } = item;
  const isOnline = (stats?.ssh_reachable ?? false) || s.status === 'online';
  const latencyBadge = getLatencyBadge(stats?.ping_latency_ms ?? -1, isOnline);
  const ips = getServerIPs(s);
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
    <div className="bg-slate-900 border border-slate-800 hover:border-slate-700 rounded-xl p-5 flex flex-col justify-between transition-colors duration-150 group">
      <div>
        {/* Top Header: Name, Status Indicator, Badges & Host Actions */}
        <div className="flex items-start justify-between mb-3">
          <div className="flex items-center space-x-2.5 min-w-0">
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                isOnline ? 'bg-emerald-400' : 'bg-rose-500'
              }`}
            />
            <h3 className="font-bold text-white text-base tracking-tight truncate" title={s.name}>
              {s.name}
            </h3>
          </div>

          <div className="flex items-center space-x-1.5 shrink-0">
            <span
              className={`text-[10px] font-mono font-medium px-2 py-0.5 rounded-md border ${latencyBadge.className}`}
            >
              {latencyBadge.text}
            </span>
            <span
              className="text-[10px] font-medium px-2 py-0.5 rounded-md bg-slate-800/90 text-slate-300 border border-slate-700/70"
              title={`网络架构: ${s.network_type}`}
            >
              {netTypeLabel}
            </span>
            <div className="flex items-center space-x-0.5 ml-1 pl-1 border-l border-slate-800">
              <button
                onClick={() => onUpgradeAgent(item)}
                className="p-1 text-slate-400 hover:text-sky-400 rounded hover:bg-slate-800 transition cursor-pointer"
                title="自动更新 / 重新安装 Agent 客户端"
              >
                <ArrowUpCircle size={12} />
              </button>
              <button
                onClick={() => onEdit(item)}
                className="p-1 text-slate-400 hover:text-slate-200 rounded hover:bg-slate-800 transition"
                title="编辑节点属性"
              >
                <Edit2 size={12} />
              </button>
              <button
                onClick={() => onDelete(item)}
                className="p-1 text-slate-400 hover:text-rose-400 rounded hover:bg-rose-500/10 transition"
                title="删除节点"
              >
                <Trash2 size={12} />
              </button>
            </div>
          </div>
        </div>

        {/* Network Addresses Block (IPv4 & IPv6 with individual copy buttons) */}
        <div className="bg-slate-950/70 rounded-lg p-2.5 border border-slate-800/70 mb-3.5 space-y-2">
          {/* IPv4 Display & Copy */}
          {ips.ipv4 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-[10px] font-mono px-1.5 py-0.2 rounded font-semibold bg-slate-800 text-slate-300 border border-slate-700/80 shrink-0">
                  IPv4
                </span>
                <span className="font-mono text-slate-200 truncate select-all" title={ips.ipv4}>
                  {ips.ipv4}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv4', ips.ipv4)}
                className="ml-2 px-1.5 py-0.5 rounded text-[11px] text-slate-400 hover:text-white hover:bg-slate-800 transition flex items-center space-x-1 shrink-0 cursor-pointer"
                title="复制 IPv4 地址"
              >
                {copiedField === 'ipv4' ? (
                  <>
                    <Check size={11} className="text-emerald-400" />
                    <span className="text-[10px] text-emerald-400 font-medium">已复制</span>
                  </>
                ) : (
                  <>
                    <Copy size={11} />
                    <span className="text-[10px]">复制</span>
                  </>
                )}
              </button>
            </div>
          )}

          {/* IPv6 Display & Copy */}
          {ips.ipv6 && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-[10px] font-mono px-1.5 py-0.2 rounded font-semibold bg-slate-800 text-slate-300 border border-slate-700/80 shrink-0">
                  IPv6
                </span>
                <span className="font-mono text-slate-200 truncate select-all text-[11px]" title={ips.ipv6}>
                  {ips.ipv6}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'ipv6', ips.ipv6)}
                className="ml-2 px-1.5 py-0.5 rounded text-[11px] text-slate-400 hover:text-white hover:bg-slate-800 transition flex items-center space-x-1 shrink-0 cursor-pointer"
                title="复制 IPv6 地址"
              >
                {copiedField === 'ipv6' ? (
                  <>
                    <Check size={11} className="text-emerald-400" />
                    <span className="text-[10px] text-emerald-400 font-medium">已复制</span>
                  </>
                ) : (
                  <>
                    <Copy size={11} />
                    <span className="text-[10px]">复制</span>
                  </>
                )}
              </button>
            </div>
          )}

          {/* Fallback Domain Display */}
          {ips.domain && (
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-[10px] font-mono px-1.5 py-0.2 rounded font-semibold bg-slate-800 text-slate-400 border border-slate-700 shrink-0">
                  域名
                </span>
                <span className="font-mono text-slate-200 truncate select-all" title={ips.domain}>
                  {ips.domain}
                </span>
              </div>
              <button
                type="button"
                onClick={(e) => handleCopy(e, 'domain', ips.domain)}
                className="ml-2 px-1.5 py-0.5 rounded text-[11px] text-slate-400 hover:text-white hover:bg-slate-800 transition flex items-center space-x-1 shrink-0 cursor-pointer"
                title="复制域名"
              >
                {copiedField === 'domain' ? (
                  <>
                    <Check size={11} className="text-emerald-400" />
                    <span className="text-[10px] text-emerald-400 font-medium">已复制</span>
                  </>
                ) : (
                  <>
                    <Copy size={11} />
                    <span className="text-[10px]">复制</span>
                  </>
                )}
              </button>
            </div>
          )}

          {/* Hardware Specs & Uptime Row */}
          <div className="flex items-center justify-between text-[11px] text-slate-400 pt-1.5 border-t border-slate-800/50">
            <span className="truncate max-w-[200px]" title={stats?.cpu_model ? `${stats.cpu_model} (${stats.cpu_cores}C)` : stats?.os || 'Linux'}>
              {stats?.os ? `${stats.os} (${stats.arch})` : 'Linux'} • {stats?.cpu_cores ? `${stats.cpu_cores}核` : ''}
            </span>
            <div className="flex items-center space-x-2 shrink-0">
              <span className="text-[10px] px-1.5 py-0.2 rounded bg-slate-800 text-slate-300 font-mono" title="当前被控端 Agent 运行版本">
                v{stats?.agent_version || '2.0.1'}
              </span>
              <span className="text-slate-500">
                运行: {formatUptime(stats?.uptime_seconds ?? 0)}
              </span>
            </div>
          </div>
        </div>

        {/* Resource Telemetry Gauges */}
        <div className="bg-slate-950/40 rounded-lg p-3 border border-slate-800/50 space-y-2.5 mb-3.5">
          {/* CPU Gauge */}
          <div>
            <div className="flex justify-between text-[11px] mb-1">
              <span className="text-slate-400 flex items-center space-x-1">
                <Cpu size={11} className="text-sky-400" />
                <span>CPU 使用率</span>
              </span>
              <span className="font-mono text-slate-200 tabular-nums">
                {cpuPercent.toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${cpuBarColor}`}
                style={{ width: `${Math.min(100, Math.max(0, cpuPercent))}%` }}
              />
            </div>
          </div>

          {/* Memory Gauge */}
          <div>
            <div className="flex justify-between text-[11px] mb-1">
              <span className="text-slate-400 flex items-center space-x-1">
                <Layers size={11} className="text-emerald-400" />
                <span>
                  内存 ({formatBytes(stats?.mem_used ?? 0)} / {formatBytes(stats?.mem_total ?? 0)})
                </span>
              </span>
              <span className="font-mono text-slate-200 tabular-nums">
                {(stats?.mem_percent ?? 0).toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${memBarColor}`}
                style={{ width: `${Math.min(100, Math.max(0, stats?.mem_percent ?? 0))}%` }}
              />
            </div>
          </div>

          {/* Disk Gauge */}
          <div>
            <div className="flex justify-between text-[11px] mb-1">
              <span className="text-slate-400 flex items-center space-x-1">
                <HardDrive size={11} className="text-slate-400" />
                <span>
                  磁盘 ({formatBytes(stats?.disk_used ?? 0)} / {formatBytes(stats?.disk_total ?? 0)})
                </span>
              </span>
              <span className="font-mono text-slate-200 tabular-nums">
                {(stats?.disk_percent ?? 0).toFixed(1)}%
              </span>
            </div>
            <div className="w-full bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className={`h-1.5 rounded-sm transition-[width] duration-150 ease-out ${diskBarColor}`}
                style={{ width: `${Math.min(100, Math.max(0, stats?.disk_percent ?? 0))}%` }}
              />
            </div>
          </div>
        </div>

        {/* Real-time Network Rates */}
        <div className="grid grid-cols-2 gap-2 text-xs bg-slate-950/60 p-2.5 rounded-lg border border-slate-800/60 mb-4">
          <div>
            <div className="text-emerald-400 flex items-center text-[11px] font-semibold">
              <span className="mr-1">↑</span>
              <span className="font-mono tabular-nums">{formatSpeed(stats?.net_upload_speed ?? 0)}</span>
            </div>
            <div className="text-[10px] text-slate-400 mt-0.5">
              总出: <span className="font-mono tabular-nums">{formatBytes(stats?.net_total_sent ?? 0)}</span>
            </div>
          </div>
          <div>
            <div className="text-sky-400 flex items-center text-[11px] font-semibold">
              <span className="mr-1">↓</span>
              <span className="font-mono tabular-nums">{formatSpeed(stats?.net_download_speed ?? 0)}</span>
            </div>
            <div className="text-[10px] text-slate-400 mt-0.5">
              总入: <span className="font-mono tabular-nums">{formatBytes(stats?.net_total_recv ?? 0)}</span>
            </div>
          </div>
        </div>
      </div>

      {/* Unified Action Deck: Web TTY + Xray Protocol Extension */}
      <div className="pt-3 border-t border-slate-800/80 flex items-center justify-between text-xs">
        <div className="flex items-center space-x-1.5">
          {/* TTY Terminal Trigger */}
          <button
            onClick={() => onOpenTTY(item)}
            className="px-2.5 py-1.5 text-xs rounded-lg bg-slate-800/90 hover:bg-slate-700 text-slate-200 border border-slate-700/80 transition flex items-center space-x-1.5 cursor-pointer hover:text-white"
            title="打开 Web TTY 交互终端"
          >
            <SquareTerminal size={13} className="text-emerald-400" />
            <span>终端</span>
          </button>

          {/* IP Quality & Songzhong Test */}
          {onCheckIPQuality && (
            <button
              onClick={() => onCheckIPQuality(item)}
              className="px-2 py-1.5 text-xs rounded-lg bg-slate-800/90 hover:bg-slate-700 text-slate-300 hover:text-sky-300 border border-slate-700/80 transition flex items-center space-x-1 cursor-pointer"
              title="IP 质量与送中检测"
            >
              <Globe size={13} className="text-sky-400" />
              <span>纯净度</span>
            </button>
          )}

          {/* Port Connectivity Test */}
          {onCheckPortConnectivity && (
            <button
              onClick={() => onCheckPortConnectivity(item)}
              className="px-2 py-1.5 text-xs rounded-lg bg-slate-800/90 hover:bg-slate-700 text-slate-300 hover:text-sky-300 border border-slate-700/80 transition flex items-center space-x-1 cursor-pointer"
              title="IP 端口连通性检查"
            >
              <Activity size={13} className="text-emerald-400" />
              <span>端口</span>
            </button>
          )}
        </div>

        {/* Xray Extension Operations */}
        <div className="flex items-center space-x-1">
          {node ? (
            <div className="flex items-center space-x-1 bg-slate-950/60 px-2 py-1 rounded-lg border border-slate-800/80">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  node.is_running ? 'bg-emerald-400' : 'bg-slate-500'
                }`}
              />
              <span className="text-[11px] text-slate-300 font-mono mr-1">
                :{node.listen_port}
              </span>

              {/* Start/Stop Service Toggle */}
              <button
                onClick={() => onToggleXray(item, node.is_running ? 'stop' : 'start')}
                className="p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition"
                title={node.is_running ? '停止 Xray 扩展服务' : '启动 Xray 扩展服务'}
              >
                {node.is_running ? <Pause size={12} /> : <Play size={12} />}
              </button>

              {/* Restart Service */}
              <button
                onClick={() => onToggleXray(item, 'restart')}
                className="p-1 rounded text-slate-400 hover:text-white hover:bg-slate-800 transition"
                title="重启 Xray 服务"
              >
                <RotateCw size={12} />
              </button>

              {/* Xray Config */}
              <button
                onClick={() => onManageXrayConfig(item)}
                className="p-1 rounded text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition"
                title="配置与连接详情"
              >
                <FileCode size={12} />
              </button>

              {/* Reconfigure / Deploy */}
              <button
                onClick={() => onDeploy(item)}
                className="p-1 rounded text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition"
                title="重新配置 / 重新部署"
              >
                <Settings size={12} />
              </button>

              {/* Share QR */}
              {node.share_link && (
                <button
                  onClick={() => onShowQR(item)}
                  className="p-1 rounded text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition"
                  title="分享链接与二维码"
                >
                  <QrCode size={12} />
                </button>
              )}

              {/* Uninstall Extension */}
              <button
                onClick={() => onUninstallXray(item)}
                className="p-1 rounded text-slate-400 hover:text-rose-400 hover:bg-slate-800 transition"
                title="卸载 Xray 扩展"
              >
                <Trash2 size={12} />
              </button>
            </div>
          ) : (
            <div className="flex items-center space-x-1.5">
              <button
                onClick={() => onManageXrayConfig(item)}
                className="px-2 py-1 text-[11px] rounded-md border border-slate-800 bg-slate-950/60 hover:bg-slate-800 text-slate-400 hover:text-slate-200 transition flex items-center space-x-1 cursor-pointer"
                title="读取已有 Xray 配置文件"
              >
                <Search size={11} />
                <span>探测配置</span>
              </button>
              <button
                onClick={() => onDeploy(item)}
                className="px-2 py-1 text-[11px] rounded-md bg-slate-800 hover:bg-slate-700 text-sky-400 border border-slate-700 transition flex items-center space-x-1 cursor-pointer"
                title="安装 Xray 协议服务"
              >
                <Plus size={11} />
                <span>部署扩展</span>
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
