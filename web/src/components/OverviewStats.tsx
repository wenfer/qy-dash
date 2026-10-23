import React from 'react';
import { GlobalOverview } from '../types';
import { formatBytes, formatSpeed } from '../utils/format';
import { Server, ArrowUp, ArrowDown, Activity, ShieldCheck, Zap } from 'lucide-react';

interface OverviewStatsProps {
  overview?: GlobalOverview | null;
}

export const OverviewStats: React.FC<OverviewStatsProps> = ({ overview }) => {
  const onlineCount = overview?.online_servers ?? 0;
  const totalCount = overview?.total_servers ?? 0;
  const activeNodes = overview?.active_xray_nodes ?? 0;
  const totalNodes = overview?.total_xray_nodes ?? 0;

  const onlineRate = totalCount > 0 ? Math.round((onlineCount / totalCount) * 100) : 0;

  return (
    <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5 sm:gap-4 mb-6">
      {/* 1. Host Health Overview */}
      <div className="bg-slate-900/90 border border-slate-800 hover:border-slate-700/90 rounded-xl p-4 shadow-sm shadow-slate-950/20 hover:shadow-md transition-all duration-150 flex flex-col justify-between group">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[11px] font-medium text-slate-300 flex items-center space-x-1.5">
            <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 shadow-sm shadow-emerald-500/50" />
            <span>主机集群状态</span>
          </span>
          <div className="w-7 h-7 rounded-lg bg-slate-850/90 border border-slate-750 flex items-center justify-center text-slate-300 group-hover:text-sky-400 transition-colors">
            <Server size={14} />
          </div>
        </div>
        <div className="mt-1">
          <div className="flex items-baseline space-x-2">
            <span className="text-2xl font-bold text-white tracking-tight tabular-nums">
              {onlineCount}
            </span>
            <span className="text-xs text-slate-400 tabular-nums">/ {totalCount} 台</span>
          </div>
          <div className="flex items-center space-x-2 mt-1.5">
            <div className="flex-1 bg-slate-800 rounded-sm h-1.5 overflow-hidden">
              <div
                className="bg-emerald-400 h-1.5 rounded-sm transition-[width] duration-150 ease-out"
                style={{ width: `${onlineRate}%` }}
              />
            </div>
            <span className="text-[10px] font-medium text-emerald-400 shrink-0 tabular-nums">
              {onlineRate}% 在线
            </span>
          </div>
        </div>
      </div>

      {/* 2. Bandwidth Rates */}
      <div className="bg-slate-900/90 border border-slate-800 hover:border-slate-700/90 rounded-xl p-4 shadow-sm shadow-slate-950/20 hover:shadow-md transition-all duration-150 flex flex-col justify-between group">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[11px] font-medium text-slate-300 flex items-center space-x-1.5">
            <span className="w-1.5 h-1.5 rounded-full bg-sky-400 shadow-sm shadow-sky-500/50" />
            <span>实时总带宽吞吐</span>
          </span>
          <div className="w-7 h-7 rounded-lg bg-slate-850/90 border border-slate-750 flex items-center justify-center text-slate-300 group-hover:text-sky-400 transition-colors">
            <Activity size={14} />
          </div>
        </div>
        <div className="grid grid-cols-2 gap-2 mt-1">
          <div className="bg-slate-950/40 rounded-lg p-2.5 border border-slate-800/70">
            <div className="text-[10px] text-slate-400 flex items-center space-x-1 mb-0.5">
              <ArrowUp size={11} className="text-emerald-400" />
              <span>上传</span>
            </div>
            <div className="text-xs font-mono font-semibold text-emerald-400 truncate tabular-nums">
              {formatSpeed(overview?.total_upload_speed ?? 0)}
            </div>
          </div>
          <div className="bg-slate-950/40 rounded-lg p-2.5 border border-slate-800/70">
            <div className="text-[10px] text-slate-400 flex items-center space-x-1 mb-0.5">
              <ArrowDown size={11} className="text-sky-400" />
              <span>下载</span>
            </div>
            <div className="text-xs font-mono font-semibold text-sky-400 truncate tabular-nums">
              {formatSpeed(overview?.total_download_speed ?? 0)}
            </div>
          </div>
        </div>
      </div>

      {/* 3. Cumulative Traffic */}
      <div className="bg-slate-900/90 border border-slate-800 hover:border-slate-700/90 rounded-xl p-4 shadow-sm shadow-slate-950/20 hover:shadow-md transition-all duration-150 flex flex-col justify-between group">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[11px] font-medium text-slate-300 flex items-center space-x-1.5">
            <span className="w-1.5 h-1.5 rounded-full bg-sky-400 shadow-sm shadow-sky-500/50" />
            <span>历史累计流量</span>
          </span>
          <div className="w-7 h-7 rounded-lg bg-slate-850/90 border border-slate-750 flex items-center justify-center text-slate-300 group-hover:text-sky-400 transition-colors">
            <Zap size={14} />
          </div>
        </div>
        <div className="mt-1 space-y-1.5">
          <div className="flex justify-between items-center text-xs">
            <span className="text-slate-400 text-[11px]">
              累计出站:
            </span>
            <span className="font-mono text-slate-200 font-medium tabular-nums">
              {formatBytes(overview?.total_sent ?? 0)}
            </span>
          </div>
          <div className="flex justify-between items-center text-xs">
            <span className="text-slate-400 text-[11px]">
              累计入站:
            </span>
            <span className="font-mono text-slate-200 font-medium tabular-nums">
              {formatBytes(overview?.total_recv ?? 0)}
            </span>
          </div>
        </div>
      </div>

      {/* 4. Protocol Service Overview */}
      <div className="bg-slate-900/90 border border-slate-800 hover:border-slate-700/90 rounded-xl p-4 shadow-sm shadow-slate-950/20 hover:shadow-md transition-all duration-150 flex flex-col justify-between group">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[11px] font-medium text-slate-300 flex items-center space-x-1.5">
            <span className={`w-1.5 h-1.5 rounded-full ${activeNodes > 0 ? 'bg-emerald-400 shadow-sm shadow-emerald-500/50' : 'bg-slate-500'}`} />
            <span>Xray 扩展服务</span>
          </span>
          <div className="w-7 h-7 rounded-lg bg-slate-850/90 border border-slate-750 flex items-center justify-center text-slate-300 group-hover:text-sky-400 transition-colors">
            <ShieldCheck size={14} />
          </div>
        </div>
        <div className="mt-1">
          {totalNodes > 0 ? (
            <div>
              <div className="flex items-baseline space-x-2">
                <span className="text-2xl font-bold text-white tracking-tight tabular-nums">
                  {activeNodes}
                </span>
                <span className="text-xs text-slate-400 tabular-nums">/ {totalNodes} 运行中</span>
              </div>
              <p className="text-[10px] text-slate-400 mt-1 truncate">
                VLESS + Reality 协议节点已就绪
              </p>
            </div>
          ) : (
              <div>
                <div className="text-base font-semibold text-slate-200">未部署节点</div>
                <p className="text-[10px] text-slate-400 mt-1">
                  可在主机卡片或管理抽屉中部署
                </p>
              </div>
          )}
        </div>
      </div>
    </div>
  );
};
