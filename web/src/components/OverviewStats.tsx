import React from 'react';
import { GlobalOverview } from '../types';
import { formatBytes, formatSpeed } from '../utils/format';
import { ArrowUp, ArrowDown, ShieldCheck } from 'lucide-react';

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
    <div className="grid grid-cols-2 lg:grid-cols-4 gap-4 mb-6">
      {/* 1. Host Health Overview */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg p-4 flex flex-col justify-between shadow-xs dark:shadow-[0_2px_8px_rgba(0,0,0,0.35)] hover:border-slate-300 dark:hover:border-slate-650 transition-colors">
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400 mb-2">
          集群在线状态
        </div>
        <div className="mt-1">
          <div className="flex items-baseline space-x-1.5">
            <span className="text-2xl font-semibold text-slate-900 dark:text-white tabular-nums tracking-tight">
              {onlineCount}
            </span>
            <span className="text-xs text-slate-400 dark:text-slate-500 font-normal tabular-nums">
              / {totalCount} 台
            </span>
          </div>
          <div className="flex items-center space-x-2 mt-2">
            <div className="flex-1 bg-slate-100 dark:bg-slate-800 rounded-full h-1 overflow-hidden">
              <div
                className="bg-emerald-500 dark:bg-emerald-400 h-1 rounded-full transition-[width] duration-150 ease-out"
                style={{ width: `${onlineRate}%` }}
              />
            </div>
            <span className="text-2xs font-mono font-medium text-emerald-600 dark:text-emerald-400 shrink-0 tabular-nums">
              {onlineRate}% 在线
            </span>
          </div>
        </div>
      </div>

      {/* 2. Bandwidth Rates */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg p-4 flex flex-col justify-between shadow-xs dark:shadow-[0_2px_8px_rgba(0,0,0,0.35)] hover:border-slate-300 dark:hover:border-slate-650 transition-colors">
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400 mb-2">
          实时带宽吞吐
        </div>
        <div className="grid grid-cols-2 gap-3 mt-1">
          <div>
            <div className="text-2xs text-sky-600 dark:text-sky-400 font-medium flex items-center space-x-1 mb-1">
              <ArrowUp size={10} className="text-sky-500 dark:text-sky-400 font-bold" />
              <span>上传</span>
            </div>
            <div className="text-sm font-semibold text-slate-900 dark:text-white truncate tabular-nums">
              {formatSpeed(overview?.total_upload_speed ?? 0)}
            </div>
          </div>
          <div>
            <div className="text-2xs text-emerald-600 dark:text-emerald-400 font-medium flex items-center space-x-1 mb-1">
              <ArrowDown size={10} className="text-emerald-500 dark:text-emerald-400 font-bold" />
              <span>下载</span>
            </div>
            <div className="text-sm font-semibold text-slate-900 dark:text-white truncate tabular-nums">
              {formatSpeed(overview?.total_download_speed ?? 0)}
            </div>
          </div>
        </div>
      </div>

      {/* 3. Cumulative Traffic (Current Natural Month) */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg p-4 flex flex-col justify-between shadow-xs dark:shadow-[0_2px_8px_rgba(0,0,0,0.35)] hover:border-slate-300 dark:hover:border-slate-650 transition-colors">
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400 mb-2">
          当月累计流量
        </div>
        <div className="mt-1 space-y-1.5">
          <div className="flex justify-between items-center text-xs">
            <span className="text-slate-500 dark:text-slate-400 text-xs font-normal flex items-center gap-1.5">
              <span className="w-1.5 h-1.5 rounded-full bg-sky-500 shrink-0" />
              <span>出站:</span>
            </span>
            <span className="text-slate-900 dark:text-slate-100 font-mono text-xs font-medium tabular-nums">
              {formatBytes(overview?.total_sent ?? 0)}
            </span>
          </div>
          <div className="flex justify-between items-center text-xs">
            <span className="text-slate-500 dark:text-slate-400 text-xs font-normal flex items-center gap-1.5">
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 shrink-0" />
              <span>入站:</span>
            </span>
            <span className="text-slate-900 dark:text-slate-100 font-mono text-xs font-medium tabular-nums">
              {formatBytes(overview?.total_recv ?? 0)}
            </span>
          </div>
        </div>
      </div>

      {/* 4. Protocol Service Overview */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg p-4 flex flex-col justify-between shadow-xs dark:shadow-[0_2px_8px_rgba(0,0,0,0.35)] hover:border-slate-300 dark:hover:border-slate-650 transition-colors">
        <div className="flex items-center justify-between text-xs font-medium text-slate-500 dark:text-slate-400 mb-2">
          <span>代理核心实例</span>
          <ShieldCheck size={14} className="text-indigo-500 dark:text-indigo-400" />
        </div>
        <div className="mt-1">
          {totalNodes > 0 ? (
            <div>
              <div className="flex items-baseline space-x-1.5">
                <span className="text-2xl font-semibold text-slate-900 dark:text-white tabular-nums tracking-tight">
                  {activeNodes}
                </span>
                <span className="text-xs text-slate-400 dark:text-slate-500 font-normal tabular-nums">
                  / {totalNodes} 运行中
                </span>
              </div>
            </div>
          ) : (
            <div>
              <div className="text-sm font-medium text-slate-700 dark:text-slate-300">未部署节点</div>
              <p className="text-2xs text-slate-400 dark:text-slate-500 mt-1 font-normal">
                可在主机卡片或管理抽屉中部署
              </p>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
