import React, { useMemo } from 'react';
import { GlobalOverview, ServerWithStats } from '../types';
import { formatBytes, formatSpeed } from '../utils/format';
import { ArrowUp, ArrowDown, ShieldCheck } from 'lucide-react';
import { usePluginWidgets } from '../plugins/registry';
import { PluginErrorBoundary } from '../plugins/PluginErrorBoundary';
import { OverviewWidgetContext } from '../plugins/types';
import { requestJson, requestPostJson, requestDelete } from '../utils/api';

interface OverviewStatsProps {
  overview?: GlobalOverview | null;
  servers?: ServerWithStats[];
}

export const OverviewStats: React.FC<OverviewStatsProps> = ({ overview, servers }) => {
  const onlineCount = overview?.online_servers ?? 0;
  const totalCount = overview?.total_servers ?? 0;
  const activeNodes = overview?.active_xray_nodes ?? 0;
  const totalNodes = overview?.total_xray_nodes ?? 0;

  const onlineRate = totalCount > 0 ? Math.round((onlineCount / totalCount) * 100) : 0;
  const widgets = usePluginWidgets();

  const widgetContext: OverviewWidgetContext = useMemo(
    () => ({
      overview,
      servers,
      api: {
        get: <T = any>(url: string) => requestJson<T>(url),
        post: <T = any>(url: string, body?: any) => requestPostJson<T>(url, body),
        delete: <T = any>(url: string) => requestDelete(url) as Promise<T>,
      },
    }),
    [overview, servers]
  );

  const getSpanClass = (span?: number) => {
    switch (span) {
      case 2:
        return 'col-span-1 sm:col-span-2 lg:col-span-2 5xl:col-span-2';
      case 3:
        return 'col-span-1 sm:col-span-2 lg:col-span-3 5xl:col-span-3';
      case 4:
        return 'col-span-1 sm:col-span-2 lg:col-span-4 5xl:col-span-4';
      default:
        return 'col-span-1';
    }
  };

  return (
    <>
      <div className={`grid grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5 ${widgets.length > 0 ? 'mb-2.5' : 'mb-3'}`}>
        {/* 1. Host Health Overview */}
        <div className="bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 rounded-md px-3 py-2 flex flex-col justify-between shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
          <div className="flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400">
            <span className="font-medium">集群状态</span>
            <span className="font-mono text-emerald-600 dark:text-emerald-400 font-semibold tabular-nums">
              {onlineRate}% 在线
            </span>
          </div>
          <div className="mt-1 flex items-baseline justify-between">
            <div className="flex items-baseline space-x-1">
              <span className="text-base sm:text-lg font-bold text-slate-900 dark:text-white tabular-nums tracking-tight">
                {onlineCount}
              </span>
              <span className="text-2xs text-slate-400 dark:text-slate-500 font-normal tabular-nums">
                / {totalCount} 台
              </span>
            </div>
            <div className="w-16 bg-slate-100 dark:bg-slate-800 rounded-full h-1 overflow-hidden">
              <div
                className="bg-emerald-500 dark:bg-emerald-400 h-1 rounded-full transition-[width] duration-150 ease-out"
                style={{ width: `${onlineRate}%` }}
              />
            </div>
          </div>
        </div>

        {/* 2. Bandwidth Rates */}
        <div className="bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 rounded-md px-3 py-2 flex flex-col justify-between shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400">
            实时带宽
          </div>
          <div className="mt-1 flex items-center justify-between text-xs font-mono">
            <div className="flex items-center space-x-1 text-sky-600 dark:text-sky-400 font-semibold tabular-nums">
              <ArrowUp size={11} className="shrink-0" />
              <span>{formatSpeed(overview?.total_upload_speed ?? 0)}</span>
            </div>
            <div className="flex items-center space-x-1 text-emerald-600 dark:text-emerald-400 font-semibold tabular-nums">
              <ArrowDown size={11} className="shrink-0" />
              <span>{formatSpeed(overview?.total_download_speed ?? 0)}</span>
            </div>
          </div>
        </div>

        {/* 3. Cumulative Traffic (Current Natural Month) */}
        <div className="bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 rounded-md px-3 py-2 flex flex-col justify-between shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400">
            当月流量
          </div>
          <div className="mt-1 flex items-center justify-between text-2xs sm:text-xs font-mono">
            <div className="flex items-center space-x-1 text-slate-700 dark:text-slate-300 tabular-nums">
              <span className="w-1.5 h-1.5 rounded-full bg-sky-500 shrink-0" />
              <span className="text-slate-400 dark:text-slate-500 text-3xs">出</span>
              <span className="font-semibold">{formatBytes(overview?.total_sent ?? 0)}</span>
            </div>
            <div className="flex items-center space-x-1 text-slate-700 dark:text-slate-300 tabular-nums">
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 shrink-0" />
              <span className="text-slate-400 dark:text-slate-500 text-3xs">入</span>
              <span className="font-semibold">{formatBytes(overview?.total_recv ?? 0)}</span>
            </div>
          </div>
        </div>

        {/* 4. Protocol Service Overview */}
        <div className="bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 rounded-md px-3 py-2 flex flex-col justify-between shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
          <div className="flex items-center justify-between text-2xs font-medium text-slate-500 dark:text-slate-400">
            <span>代理核心</span>
            <ShieldCheck size={13} className="text-sky-500 dark:text-sky-400 shrink-0" />
          </div>
          <div className="mt-1 flex items-baseline space-x-1">
            {totalNodes > 0 ? (
              <>
                <span className="text-base sm:text-lg font-bold text-slate-900 dark:text-white tabular-nums tracking-tight">
                  {activeNodes}
                </span>
                <span className="text-2xs text-slate-400 dark:text-slate-500 font-normal tabular-nums">
                  / {totalNodes} 运行中
                </span>
              </>
            ) : (
              <span className="text-xs text-slate-400 dark:text-slate-500">
                暂未部署节点
              </span>
            )}
          </div>
        </div>
      </div>

      {/* Dynamic Plugin Overview Widgets Grid */}
      {widgets.length > 0 && (
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 3xl:grid-cols-5 5xl:grid-cols-6 7xl:grid-cols-[repeat(7,minmax(0,1fr))] gap-4 mb-6">
          {widgets.map((widget) => {
            const Component = widget.component;
            return (
              <div key={widget.id} className={getSpanClass(widget.span)}>
                <PluginErrorBoundary pluginId={widget.pluginId} componentName={widget.title || widget.id}>
                  <Component overview={overview} servers={servers} context={widgetContext} />
                </PluginErrorBoundary>
              </div>
            );
          })}
        </div>
      )}
    </>
  );
};
