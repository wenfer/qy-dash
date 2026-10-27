import React, { useState, useEffect, useRef } from 'react';
import {
  X,
  RotateCw,
  GitFork,
  Radio,
  Zap,
  ChevronDown,
  ChevronUp,
  Clock,
  Sparkles,
  Server as ServerIcon,
  CheckCircle2,
  AlertCircle,
  Activity,
  Layers,
  Loader2,
} from 'lucide-react';
import { ServerWithStats, ServerRouteTestResult, RouteTargetResult, RouteCarrier } from '../types';
import { getServerRouteTest, runServerRouteTest } from '../utils/api';
import { flagOf } from '../utils/geo';

interface RouteTestModalProps {
  isOpen: boolean;
  onClose: () => void;
  serverItem: ServerWithStats | null;
}

export const RouteTestModal: React.FC<RouteTestModalProps> = ({
  isOpen,
  onClose,
  serverItem,
}) => {
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<ServerRouteTestResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selectedCarrier, setSelectedCarrier] = useState<'all' | RouteCarrier>('all');
  const [expandedHops, setExpandedHops] = useState<Record<string, boolean>>({});
  const activeServerIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (!isOpen || !serverItem) {
      setResult(null);
      setError(null);
      setExpandedHops({});
      activeServerIdRef.current = null;
      return;
    }

    if (activeServerIdRef.current !== serverItem.server.id) {
      activeServerIdRef.current = serverItem.server.id;
      setError(null);
      setExpandedHops({});
      loadExistingOrRun(serverItem.server.id);
    }
  }, [isOpen, serverItem]);

  const loadExistingOrRun = async (serverId: string) => {
    setLoading(true);
    setError(null);
    try {
      const data = await getServerRouteTest(serverId);
      if (data && 'tested' in data && data.tested === false) {
        // Not tested yet, automatically trigger first run
        const newRes = await runServerRouteTest(serverId);
        setResult(newRes);
      } else {
        setResult(data as ServerRouteTestResult);
      }
    } catch (err: any) {
      setError(err.message || '加载线路检测结果失败');
    } finally {
      setLoading(false);
    }
  };

  const handleRunTest = async () => {
    if (!serverItem || loading) return;
    setLoading(true);
    setError(null);
    try {
      const newRes = await runServerRouteTest(serverItem.server.id);
      setResult(newRes);
    } catch (err: any) {
      setError(err.message || '执行线路探测失败');
    } finally {
      setLoading(false);
    }
  };

  const toggleHopExpand = (targetKey: string) => {
    setExpandedHops((prev) => ({
      ...prev,
      [targetKey]: !prev[targetKey],
    }));
  };

  if (!isOpen || !serverItem) return null;

  const srv = serverItem.server;
  const filteredResults = result?.results.filter((r) => {
    if (selectedCarrier === 'all') return true;
    return r.carrier === selectedCarrier;
  }) || [];

  return (
    <div className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 overflow-y-auto">
      <div className="relative w-full max-w-4xl bg-white dark:bg-slate-900 rounded-lg shadow-lg border border-slate-200 dark:border-slate-800 flex flex-col max-h-[92vh] overflow-hidden my-auto animate-in fade-in zoom-in-95 duration-150">
        
        {/* Header */}
        <div className="px-5 py-4 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between bg-white dark:bg-slate-900 sticky top-0 z-10">
          <div className="flex items-center space-x-3 min-w-0 pr-3">
            <div className="p-2 rounded-lg bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shrink-0">
              <GitFork size={18} />
            </div>
            <div className="min-w-0">
              <div className="flex items-center space-x-2">
                <h3 className="text-base font-semibold text-slate-900 dark:text-slate-100 truncate">
                  三网回程线路测试
                </h3>
                {result?.tested_at && (
                  <span className="hidden sm:inline-flex items-center gap-1 text-[11px] text-slate-500 dark:text-slate-400 font-normal">
                    <Clock size={12} />
                    {new Date(result.tested_at).toLocaleTimeString()} 测试
                  </span>
                )}
              </div>
              <div className="flex items-center gap-2 text-xs text-slate-500 dark:text-slate-400 mt-0.5 truncate">
                <span>{flagOf(srv.country_code)}</span>
                <span className="font-medium text-slate-700 dark:text-slate-300">{srv.name}</span>
                <span className="font-mono text-slate-500">({srv.detected_ipv4 || srv.host})</span>
              </div>
            </div>
          </div>

          <div className="flex items-center space-x-2 shrink-0">
            <button
              onClick={handleRunTest}
              disabled={loading}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-slate-900 dark:bg-slate-100 hover:bg-slate-800 dark:hover:bg-white text-white dark:text-slate-900 transition disabled:opacity-50 cursor-pointer shadow-xs"
            >
              <RotateCw size={13} className={loading ? 'animate-spin' : ''} />
              <span>{loading ? '探测中...' : '重新测试'}</span>
            </button>
            <button
              onClick={onClose}
              className="p-1.5 rounded-lg text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* Modal Body */}
        <div className="flex-1 overflow-y-auto p-5 space-y-4 bg-slate-100/60 dark:bg-slate-950/30">
          
          {/* Error Banner */}
          {error && (
            <div className="p-3.5 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800/60 text-xs text-rose-700 dark:text-rose-300 flex items-start gap-2.5">
              <AlertCircle size={16} className="shrink-0 mt-0.5 text-rose-600 dark:text-rose-400" />
              <div className="flex-1 min-w-0">
                <div className="font-medium">探测执行失败</div>
                <div className="mt-0.5 text-rose-600 dark:text-rose-400">{error}</div>
              </div>
            </div>
          )}

          {/* Loading Skeleton / Progress */}
          {loading && !result && (
            <div className="py-12 px-4 flex flex-col items-center justify-center text-center space-y-3 bg-white dark:bg-slate-900 rounded-lg border border-slate-200 dark:border-slate-800 shadow-2xs">
              <div className="p-2.5 rounded-lg bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400">
                <Loader2 size={24} className="animate-spin" />
              </div>
              <div className="text-sm font-medium text-slate-800 dark:text-slate-200">
                正在执行三网回程多路径并发嗅探...
              </div>
              <div className="text-xs text-slate-500 dark:text-slate-400 max-w-md">
                正在向中国电信、中国联通、中国移动的北京、上海、广州、成都等核心节点发送 TTL 探测并分析骨干路由特征（约需 3-5 秒）
              </div>
            </div>
          )}

          {/* Results Display */}
          {result && (
            <>
              {/* Overall Summary Banner */}
              <div className="p-3.5 rounded-lg bg-white dark:bg-slate-900 border border-slate-200/90 dark:border-slate-800 shadow-2xs flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3">
                <div className="flex items-center space-x-2.5 min-w-0">
                  <Sparkles size={18} className="text-slate-500 dark:text-slate-400 shrink-0" />
                  <div>
                    <div className="text-xs font-medium text-slate-500 dark:text-slate-400">
                      综合线路评级
                    </div>
                    <div className="text-base sm:text-lg font-bold text-slate-900 dark:text-slate-100 mt-0.5 flex items-center gap-2">
                      <span>{result.overall_summary || '普通公网 / 国际绕路'}</span>
                      {result.overall_summary && (result.overall_summary.includes('9929') || result.overall_summary.includes('CN2') || result.overall_summary.includes('CMIN2')) && (
                        <span className="text-[10px] px-1.5 py-0.5 rounded-md bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800/60 font-medium">
                          优质网络
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                <div className="text-xs text-slate-500 dark:text-slate-400 flex items-center gap-2 self-end sm:self-auto font-mono">
                  <Activity size={14} className="text-slate-400" />
                  <span>已完成 12 个重点节点回程路由分析</span>
                </div>
              </div>

              {/* 3 Carrier Summary Cards */}
              <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                {result.carrier_summaries.map((c) => {
                  const isCU = c.carrier === 'unicom';
                  const isCM = c.carrier === 'mobile';

                  let brandTitle = '中国电信';
                  if (isCU) {
                    brandTitle = '中国联通';
                  } else if (isCM) {
                    brandTitle = '中国移动';
                  }

                  return (
                    <div
                      key={c.carrier}
                      className="p-3.5 rounded-lg bg-white dark:bg-slate-900 border border-slate-200/90 dark:border-slate-800 shadow-2xs flex flex-col justify-between space-y-3"
                    >
                      <div className="flex items-center justify-between">
                        <div className="flex items-center space-x-2">
                          <span
                            className={`w-2 h-2 rounded-full ${
                              c.is_premium
                                ? 'bg-emerald-600 dark:bg-emerald-400'
                                : 'bg-slate-400 dark:bg-slate-500'
                            }`}
                          />
                          <span className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                            {brandTitle}
                          </span>
                        </div>
                        {c.avg_latency > 0 && (
                          <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 tabular-nums">
                            均延 <span className="font-semibold text-slate-700 dark:text-slate-300">{c.avg_latency}</span> ms
                          </div>
                        )}
                      </div>

                      <div className="space-y-1">
                        <div className="flex items-center gap-1.5 flex-wrap">
                          <span
                            className={`text-xs px-2.5 py-1 rounded-md font-semibold border ${
                              c.is_premium
                                ? 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60'
                                : c.line_code.includes('4837') || c.line_code.includes('163') || c.line_code.includes('cmi')
                                ? 'bg-sky-50 dark:bg-sky-950/40 text-sky-700 dark:text-sky-300 border-sky-200 dark:border-sky-800/60'
                                : 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700'
                            }`}
                          >
                            {c.line_name}
                          </span>
                        </div>
                        <div className="text-[11px] text-slate-500 dark:text-slate-400">
                          {c.line_code === 'cu_9929' && '联通 A 网 / VIP 优质骨干网，晚高峰低延迟高稳定'}
                          {c.line_code === 'cu_10099' && '中国联通国际 CUG 精品专线，跨境低损耗'}
                          {c.line_code === 'cu_4837' && '中国联通 169 骨干网直连，高性价比大带宽'}
                          {c.line_code === 'ct_cn2_gia' && '电信 CN2 GIA 顶级专线，全程 59.43 无拥堵'}
                          {c.line_code === 'ct_cn2_gt' && '电信 CN2 GT，国际段 59.43 + 国内段 163 骨干'}
                          {c.line_code === 'ct_163' && '电信 ChinaNet 163 骨干网，直连回国'}
                          {c.line_code === 'cm_cmin2' && '移动 CMIN2 精品网，对标电信 GIA 与联通 9929'}
                          {c.line_code === 'cm_cmi' && '中国移动国际 CMI 骨干直连'}
                          {c.line_code === 'cm_cmnet' && '中国移动国内 CMNET 骨干网'}
                          {c.line_code.includes('other') && '国际公网普通绕路，无特定优质骨干直连'}
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>

              {/* Target Breakdown Section */}
              <div className="bg-white dark:bg-slate-900 rounded-lg border border-slate-200/90 dark:border-slate-800 shadow-2xs overflow-hidden">
                {/* Tabs Filter */}
                <div className="px-4 py-3 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between gap-2 flex-wrap bg-slate-50/50 dark:bg-slate-900">
                  <div className="flex items-center space-x-1.5">
                    <button
                      onClick={() => setSelectedCarrier('all')}
                      className={`px-2.5 py-1 rounded-md text-xs font-medium transition cursor-pointer ${
                        selectedCarrier === 'all'
                          ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                          : 'text-slate-600 dark:text-slate-400 hover:bg-slate-200/60 dark:hover:bg-slate-800'
                      }`}
                    >
                      全部 POP ({result.results.length})
                    </button>
                    <button
                      onClick={() => setSelectedCarrier('telecom')}
                      className={`px-2.5 py-1 rounded-md text-xs font-medium transition cursor-pointer ${
                        selectedCarrier === 'telecom'
                          ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                          : 'text-slate-600 dark:text-slate-400 hover:bg-slate-200/60 dark:hover:bg-slate-800'
                      }`}
                    >
                      中国电信 ({result.results.filter((r) => r.carrier === 'telecom').length})
                    </button>
                    <button
                      onClick={() => setSelectedCarrier('unicom')}
                      className={`px-2.5 py-1 rounded-md text-xs font-medium transition cursor-pointer ${
                        selectedCarrier === 'unicom'
                          ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                          : 'text-slate-600 dark:text-slate-400 hover:bg-slate-200/60 dark:hover:bg-slate-800'
                      }`}
                    >
                      中国联通 ({result.results.filter((r) => r.carrier === 'unicom').length})
                    </button>
                    <button
                      onClick={() => setSelectedCarrier('mobile')}
                      className={`px-2.5 py-1 rounded-md text-xs font-medium transition cursor-pointer ${
                        selectedCarrier === 'mobile'
                          ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                          : 'text-slate-600 dark:text-slate-400 hover:bg-slate-200/60 dark:hover:bg-slate-800'
                      }`}
                    >
                      中国移动 ({result.results.filter((r) => r.carrier === 'mobile').length})
                    </button>
                  </div>

                  <span className="text-[11px] text-slate-500 dark:text-slate-400">
                    点击目标卡片可展开逐跳路由详情
                  </span>
                </div>

                {/* Target Rows */}
                <div className="divide-y divide-slate-100 dark:divide-slate-800">
                  {filteredResults.map((target, idx) => {
                    const key = `${target.carrier}_${target.city}_${target.target_ip}`;
                    const isExpanded = !!expandedHops[key];

                    // Latency coloring
                    let latColor = 'text-slate-700 dark:text-slate-300';
                    let latDot = 'bg-slate-400';
                    if (target.latency_ms > 0) {
                      if (target.latency_ms < 60) {
                        latColor = 'text-emerald-700 dark:text-emerald-400';
                        latDot = 'bg-emerald-500';
                      } else if (target.latency_ms < 140) {
                        latColor = 'text-amber-700 dark:text-amber-400';
                        latDot = 'bg-amber-500';
                      } else {
                        latColor = 'text-slate-700 dark:text-slate-400';
                        latDot = 'bg-slate-400';
                      }
                    }

                    return (
                      <div key={key} className="flex flex-col hover:bg-slate-50/70 dark:hover:bg-slate-800/40 transition">
                        <div
                          onClick={() => toggleHopExpand(key)}
                          className="px-4 py-3 flex items-center justify-between gap-3 cursor-pointer select-none"
                        >
                          <div className="flex items-center space-x-3 min-w-0">
                            <span
                              className={`text-[10px] px-1.5 py-0.5 rounded font-medium shrink-0 ${
                                target.carrier === 'telecom'
                                  ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800/60'
                                  : target.carrier === 'unicom'
                                  ? 'bg-amber-50 dark:bg-amber-950/60 text-amber-700 dark:text-amber-300 border border-amber-200 dark:border-amber-800/60'
                                  : 'bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800/60'
                              }`}
                            >
                              {target.carrier_name}
                            </span>
                            <span className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                              {target.city}
                            </span>
                            <span className="text-xs font-mono text-slate-500 dark:text-slate-400 hidden sm:inline">
                              {target.target_ip}
                            </span>
                          </div>

                          <div className="flex items-center space-x-3 shrink-0">
                            {/* Line Badge */}
                            <span
                              className={`text-xs px-2 py-0.5 rounded font-medium border ${
                                target.is_premium
                                  ? 'bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800/60'
                                  : target.line_code.includes('4837') || target.line_code.includes('163') || target.line_code.includes('cmi')
                                  ? 'bg-sky-50 dark:bg-sky-950/40 text-sky-700 dark:text-sky-300 border-sky-200 dark:border-sky-800/60'
                                  : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                              }`}
                            >
                              {target.line_name}
                            </span>

                            {/* Latency */}
                            <div className="flex items-center space-x-1.5 min-w-[70px] justify-end">
                              <span className={`w-1.5 h-1.5 rounded-full ${latDot}`} />
                              <span className={`text-xs font-mono font-semibold tabular-nums ${latColor}`}>
                                {target.latency_ms > 0 ? `${target.latency_ms} ms` : '超时'}
                              </span>
                            </div>

                            {/* Hop Count & Chevron */}
                            <div className="flex items-center space-x-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200">
                              <span className="text-[11px] font-mono">{target.hop_count} 跳</span>
                              {isExpanded ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
                            </div>
                          </div>
                        </div>

                        {/* Expanded Hops Trace */}
                        {isExpanded && (
                          <div className="px-4 pb-3.5 pt-1 bg-slate-50/90 dark:bg-slate-950/60 border-t border-slate-100 dark:border-slate-800/80">
                            <div className="text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-2 flex items-center gap-1.5">
                              <Layers size={13} />
                              <span>路由跳点详情 ({target.city} - {target.target_ip}):</span>
                            </div>

                            {target.hops && target.hops.length > 0 ? (
                              <div className="space-y-1 font-mono text-xs">
                                {target.hops.map((h) => {
                                  const isIdentified = !!h.asn;
                                  return (
                                    <div
                                      key={h.hop}
                                      className={`flex items-center justify-between py-1 px-2.5 rounded border ${
                                        isIdentified
                                          ? 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800 shadow-2xs'
                                          : 'bg-transparent border-transparent'
                                      }`}
                                    >
                                      <div className="flex items-center space-x-2.5 min-w-0">
                                        <span className="w-5 text-slate-400 dark:text-slate-500 text-[11px] text-right shrink-0">
                                          #{h.hop}
                                        </span>
                                        <span className="text-slate-700 dark:text-slate-300 shrink-0 font-medium">
                                          {h.ip === '*' ? '* * *' : h.ip}
                                        </span>
                                        {h.asn && (
                                          <span className="text-[10px] px-1.5 py-0.2 rounded bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 border border-slate-200 dark:border-slate-700 shrink-0">
                                            {h.asn}
                                          </span>
                                        )}
                                        {h.isp && (
                                          <span className="text-[11px] text-slate-500 dark:text-slate-400 truncate">
                                            {h.isp}
                                          </span>
                                        )}
                                      </div>

                                      {h.latency_ms > 0 && (
                                        <div className="text-[11px] text-slate-500 dark:text-slate-400 tabular-nums shrink-0 ml-2">
                                          {h.latency_ms.toFixed(1)} ms
                                        </div>
                                      )}
                                    </div>
                                  );
                                })}
                              </div>
                            ) : (
                              <div className="text-xs text-slate-400 py-2">未记录到中间跳点响应</div>
                            )}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </div>
            </>
          )}

        </div>

        {/* Modal Footer */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-white dark:bg-slate-900">
          <div className="text-xs text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
            <Radio size={13} className="text-slate-400" />
            <span>智能识别 9929 / 4837 / CN2 GIA / CN2 GT / 163 / CMIN2 / CMI 回程链路</span>
          </div>
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-700 transition cursor-pointer"
          >
            关闭
          </button>
        </div>

      </div>
    </div>
  );
};
