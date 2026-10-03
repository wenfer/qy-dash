import React from 'react';
import { GlobalOverview } from '../types';
import { formatBytes, formatSpeed } from '../utils/format';
import { Server, ArrowUp, ArrowDown, Activity, ShieldCheck } from 'lucide-react';

interface OverviewStatsProps {
  overview?: GlobalOverview | null;
}

export const OverviewStats: React.FC<OverviewStatsProps> = ({ overview }) => {
  const onlineCount = overview?.online_servers ?? 0;
  const totalCount = overview?.total_servers ?? 0;
  const activeNodes = overview?.active_xray_nodes ?? 0;
  const totalNodes = overview?.total_xray_nodes ?? 0;

  return (
    <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5 sm:gap-4 mb-6">
      {/* 1. Servers Health */}
      <div className="bg-slate-900/70 border border-slate-800/80 rounded-xl p-4 flex items-center space-x-3.5">
        <div className="w-10 h-10 rounded-lg bg-sky-500/10 border border-sky-500/20 flex items-center justify-center text-sky-400">
          <Server size={18} />
        </div>
        <div>
          <div className="text-[11px] font-medium text-slate-400">在线主机 / 总数</div>
          <div className="text-base font-bold text-white flex items-center space-x-2 mt-0.5">
            <span>{onlineCount} / {totalCount}</span>
            <span className="text-[11px] font-normal text-emerald-400">
              {totalCount > 0 ? Math.round((onlineCount / totalCount) * 100) : 0}% 在线
            </span>
          </div>
        </div>
      </div>

      {/* 2. Bandwidth Rates */}
      <div className="bg-slate-900/70 border border-slate-800/80 rounded-xl p-4 flex items-center space-x-3.5">
        <div className="w-10 h-10 rounded-lg bg-emerald-500/10 border border-emerald-500/20 flex items-center justify-center text-emerald-400">
          <Activity size={18} />
        </div>
        <div className="flex-1 min-w-0">
          <div className="text-[11px] font-medium text-slate-400">全网实时上下行带宽</div>
          <div className="text-xs font-mono font-semibold text-slate-100 flex items-center space-x-3 mt-1">
            <span className="text-emerald-400 flex items-center">
              <ArrowUp size={13} className="mr-0.5" />
              {formatSpeed(overview?.total_upload_speed ?? 0)}
            </span>
            <span className="text-sky-400 flex items-center">
              <ArrowDown size={13} className="mr-0.5" />
              {formatSpeed(overview?.total_download_speed ?? 0)}
            </span>
          </div>
        </div>
      </div>

      {/* 3. Cumulative Traffic */}
      <div className="bg-slate-900/70 border border-slate-800/80 rounded-xl p-4 flex items-center space-x-3.5">
        <div className="w-10 h-10 rounded-lg bg-purple-500/10 border border-purple-500/20 flex items-center justify-center text-purple-400">
          <ArrowDown size={18} />
        </div>
        <div className="flex-1 min-w-0">
          <div className="text-[11px] font-medium text-slate-400">历史累计流量吞吐</div>
          <div className="text-xs font-mono font-semibold text-slate-200 mt-1 truncate">
            <span className="text-slate-400 text-[10px]">出:</span> {formatBytes(overview?.total_sent ?? 0)}
            <span className="mx-1 text-slate-600">|</span>
            <span className="text-slate-400 text-[10px]">入:</span> {formatBytes(overview?.total_recv ?? 0)}
          </div>
        </div>
      </div>

      {/* 4. Xray Nodes */}
      <div className="bg-slate-900/70 border border-slate-800/80 rounded-xl p-4 flex items-center space-x-3.5">
        <div className="w-10 h-10 rounded-lg bg-amber-500/10 border border-amber-500/20 flex items-center justify-center text-amber-400">
          <ShieldCheck size={18} />
        </div>
        <div>
          <div className="text-[11px] font-medium text-slate-400">Xray 活跃节点 / 总数</div>
          <div className="text-base font-bold text-amber-400 mt-0.5">
            {activeNodes} / {totalNodes} <span className="text-xs font-normal text-slate-400">活跃</span>
          </div>
        </div>
      </div>
    </div>
  );
};
