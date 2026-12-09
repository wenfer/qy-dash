import React, { useState, useEffect, useMemo } from 'react';
import { MetricSample, PingTaskSummary } from '../types';
import { HistoryRange, getServerMetricsHistory, getServerPingRecords } from '../utils/api';
import { formatSpeed } from '../utils/format';
import { useI18n } from '../i18n';
import { Activity, Loader2, Radio } from 'lucide-react';

export interface ChartSeries {
  key: string;
  label: string;
  color: string;
  values: (number | null)[];
}

interface SVGLineChartProps {
  timestamps: number[];
  series: ChartSeries[];
  height?: number;
  maxFixed?: number;
  formatValue: (v: number) => string;
}

export const SVGLineChart: React.FC<SVGLineChartProps> = ({
  timestamps,
  series,
  height = 150,
  maxFixed,
  formatValue,
}) => {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const width = 560;
  const padL = 48;
  const padR = 12;
  const padT = 12;
  const padB = 22;
  const innerW = width - padL - padR;
  const innerH = height - padT - padB;

  const { maxVal, minVal } = useMemo(() => {
    if (maxFixed !== undefined) return { maxVal: maxFixed, minVal: 0 };
    let max = 0;
    for (const s of series) {
      for (const v of s.values) {
        if (v !== null && Number.isFinite(v) && v > max) {
          max = v;
        }
      }
    }
    return { maxVal: max > 0 ? max * 1.12 : 10, minVal: 0 };
  }, [series, maxFixed]);

  const n = timestamps.length;
  const xFor = (i: number) => (n <= 1 ? padL + innerW / 2 : padL + (i / (n - 1)) * innerW);
  const yFor = (v: number) => {
    const ratio = (v - minVal) / (maxVal - minVal || 1);
    return padT + innerH - Math.min(1, Math.max(0, ratio)) * innerH;
  };

  // Precompute SVG path strings only when series/scale data changes, not on hoverIdx updates
  const seriesPaths = useMemo(() => {
    return series.map((s) => {
      let segment: string[] = [];
      const paths: string[] = [];
      for (let i = 0; i < n; i++) {
        const v = s.values[i];
        if (v === null || !Number.isFinite(v) || v < 0) {
          if (segment.length > 0) {
            paths.push(`M ${segment.join(' L ')}`);
            segment = [];
          }
          continue;
        }
        const x = n <= 1 ? padL + innerW / 2 : padL + (i / (n - 1)) * innerW;
        const ratio = (v - minVal) / (maxVal - minVal || 1);
        const y = padT + innerH - Math.min(1, Math.max(0, ratio)) * innerH;
        segment.push(`${x.toFixed(1)},${y.toFixed(1)}`);
      }
      if (segment.length > 0) {
        paths.push(`M ${segment.join(' L ')}`);
      }
      return { key: s.key, color: s.color, paths };
    });
  }, [series, n, minVal, maxVal, padL, padT, innerW, innerH]);

  const formatTime = (ts: number) => {
    const d = new Date(ts * 1000);
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    if (n > 0 && timestamps[n - 1] - timestamps[0] > 36 * 3600) {
      return `${d.getMonth() + 1}/${d.getDate()} ${hh}:${mm}`;
    }
    return `${hh}:${mm}`;
  };

  const formatTooltipTime = (ts: number) => {
    const d = new Date(ts * 1000);
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    const ss = String(d.getSeconds()).padStart(2, '0');
    if (n > 0 && timestamps[n - 1] - timestamps[0] > 24 * 3600) {
      const month = String(d.getMonth() + 1).padStart(2, '0');
      const day = String(d.getDate()).padStart(2, '0');
      return `${month}/${day} ${hh}:${mm}:${ss}`;
    }
    return `${hh}:${mm}:${ss}`;
  };

  const handlePointerMove = (e: React.PointerEvent<SVGSVGElement>) => {
    if (n === 0) return;
    const rect = e.currentTarget.getBoundingClientRect();
    const relX = ((e.clientX - rect.left) / rect.width) * width;
    const clamped = Math.max(padL, Math.min(padL + innerW, relX));
    const idx = n === 1 ? 0 : Math.round(((clamped - padL) / innerW) * (n - 1));
    setHoverIdx(idx);
  };

  const handleKeyDown = (e: React.KeyboardEvent<SVGSVGElement>) => {
    if (n === 0) return;
    if (e.key === 'Escape') {
      setHoverIdx(null);
      return;
    }
    if (e.key === 'ArrowLeft') {
      e.preventDefault();
      setHoverIdx((cur) => (cur === null ? n - 1 : Math.max(0, cur - 1)));
    } else if (e.key === 'ArrowRight') {
      e.preventDefault();
      setHoverIdx((cur) => (cur === null ? 0 : Math.min(n - 1, cur + 1)));
    }
  };

  const hoverXPct = hoverIdx !== null && n > 0 ? (xFor(hoverIdx) / width) * 100 : 0;
  const flipTooltipLeft = hoverXPct > 50;

  return (
    <div className="select-none">
      <div className="relative">
        <svg
          viewBox={`0 0 ${width} ${height}`}
          tabIndex={0}
          className="w-full h-auto overflow-visible focus:outline-none focus-visible:ring-1 focus-visible:ring-accent/60 rounded"
          onPointerMove={handlePointerMove}
          onPointerLeave={() => setHoverIdx(null)}
          onBlur={() => setHoverIdx(null)}
          onKeyDown={handleKeyDown}
        >
        {/* Horizontal grid lines */}
        {[0, 0.25, 0.5, 0.75, 1].map((tick) => {
          const val = minVal + (maxVal - minVal) * tick;
          const y = yFor(val);
          return (
            <g key={tick}>
              <line
                x1={padL}
                y1={y}
                x2={width - padR}
                y2={y}
                className="stroke-slate-200/70 dark:stroke-slate-700/60"
                strokeDasharray="2 3"
                strokeWidth="1"
              />
              <text
                x={padL - 6}
                y={y + 3}
                textAnchor="end"
                className="fill-slate-400 dark:fill-slate-500 text-[11px] tabular-nums"
              >
                {formatValue(val)}
              </text>
            </g>
          );
        })}

        {/* X axis labels */}
        {n > 0 &&
          [0, Math.floor((n - 1) / 2), n - 1]
            .filter((v, i, a) => a.indexOf(v) === i)
            .map((idx) => (
              <text
                key={idx}
                x={xFor(idx)}
                y={height - 4}
                textAnchor={idx === 0 ? 'start' : idx === n - 1 ? 'end' : 'middle'}
                className="fill-slate-400 dark:fill-slate-500 text-[11px] tabular-nums"
              >
                {formatTime(timestamps[idx])}
              </text>
            ))}

        {/* Series paths */}
        {series.map((s, si) => {
          const paths = seriesPaths[si]?.paths || [];
          return (
            <g key={s.key}>
              {paths.map((d, pi) => (
                <path
                  key={pi}
                  d={d}
                  fill="none"
                  stroke={s.color}
                  strokeWidth="1.75"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              ))}
              {hoverIdx !== null &&
                s.values[hoverIdx] !== null &&
                s.values[hoverIdx]! >= 0 && (
                  <circle
                    cx={xFor(hoverIdx)}
                    cy={yFor(s.values[hoverIdx]!)}
                    r="3.2"
                    fill={s.color}
                    stroke="white"
                    strokeWidth="1.2"
                  />
                )}
            </g>
          );
        })}

        {/* Hover crosshair */}
        {hoverIdx !== null && n > 0 && (
          <line
            x1={xFor(hoverIdx)}
            y1={padT}
            x2={xFor(hoverIdx)}
            y2={padT + innerH}
            className="stroke-slate-400/70 dark:stroke-slate-500/70"
            strokeWidth="1"
            strokeDasharray="3 2"
          />
        )}
        </svg>

        {/* Floating In-Chart Tooltip */}
        {hoverIdx !== null && timestamps[hoverIdx] !== undefined && (
          <div
            role="tooltip"
            style={
              flipTooltipLeft
                ? { right: `${100 - hoverXPct}%`, marginRight: '8px' }
                : { left: `${hoverXPct}%`, marginLeft: '8px' }
            }
            className="pointer-events-none absolute top-1.5 z-10 px-2 py-1.5 rounded-lg glass-popover text-3xs font-mono tabular-nums space-y-0.5 whitespace-nowrap"
          >
            <div className="text-slate-500 dark:text-slate-400 border-b border-slate-200/60 dark:border-white/10 pb-0.5 mb-0.5">
              {formatTooltipTime(timestamps[hoverIdx])}
            </div>
            {series.map((s) => {
              const v = s.values[hoverIdx];
              return (
                <div key={s.key} className="flex items-center justify-between gap-3">
                  <span className="inline-flex items-center gap-1.5 min-w-0">
                    <span className="w-1.5 h-1.5 rounded-full shrink-0" style={{ backgroundColor: s.color }} />
                    <span className="text-slate-600 dark:text-slate-300 max-w-[110px] truncate">{s.label}</span>
                  </span>
                  <span className="font-semibold text-slate-900 dark:text-white shrink-0">
                    {v !== null && v >= 0 ? formatValue(v) : '--'}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Legend */}
      <div className="mt-1.5 flex flex-wrap items-center gap-3 text-2xs text-slate-600 dark:text-slate-400">
        {series.map((s) => (
          <span key={s.key} className="inline-flex items-center gap-1.5">
            <span className="w-2.5 h-0.5 rounded-full" style={{ backgroundColor: s.color }} />
            <span>{s.label}</span>
          </span>
        ))}
      </div>
    </div>
  );
};

interface ServerChartsSectionProps {
  serverId: string;
  isPublic?: boolean;
  showPingCharts?: boolean;
}

export const ServerChartsSection: React.FC<ServerChartsSectionProps> = ({
  serverId,
  isPublic = false,
  showPingCharts = true,
}) => {
  const { t } = useI18n();
  const [range, setRange] = useState<HistoryRange>('1h');
  const [chartTab, setChartTab] = useState<'compute' | 'network' | 'latency' | 'ping'>('compute');
  const [samples, setSamples] = useState<MetricSample[]>([]);
  const [pingSummaries, setPingSummaries] = useState<PingTaskSummary[]>([]);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    Promise.all([
      getServerMetricsHistory(serverId, range, isPublic).catch(() => ({ samples: [] })),
      showPingCharts
        ? getServerPingRecords(serverId, range, isPublic).catch(() => ({ summaries: [] }))
        : Promise.resolve({ summaries: [] }),
    ])
      .then(([mRes, pRes]) => {
        if (cancelled) return;
        setSamples(mRes.samples || []);
        setPingSummaries(pRes.summaries || []);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [serverId, range, isPublic, showPingCharts]);

  const timestamps = useMemo(() => samples.map((s) => s.ts), [samples]);

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center space-x-2">
          <Activity size={15} className="text-accent shrink-0" />
          <span className="text-sm font-semibold text-slate-800 dark:text-white">
            {t('chart.title')}
          </span>
        </div>
        <div className="flex items-center glass-chip p-0.5 text-2xs font-mono">
          {(['1h', '24h', '7d', '30d'] as HistoryRange[]).map((r) => (
            <button
              key={r}
              type="button"
              onClick={() => setRange(r)}
              className={`px-2 py-0.5 rounded transition cursor-pointer ${
                range === r
                  ? 'bg-white/80 dark:bg-white/15 text-accent font-semibold'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              {r}
            </button>
          ))}
        </div>
      </div>

      {/* Sub-tabs */}
      <div className="flex flex-wrap items-center gap-1.5 text-2xs">
        {(
          [
            { id: 'compute', label: t('chart.cpuMem') },
            { id: 'network', label: t('chart.network') },
            { id: 'latency', label: t('chart.latency') },
            ...(showPingCharts ? [{ id: 'ping', label: t('chart.pingTitle') }] : []),
          ] as { id: 'compute' | 'network' | 'latency' | 'ping'; label: string }[]
        ).map((tab) => (
          <button
            key={tab.id}
            type="button"
            onClick={() => setChartTab(tab.id)}
            className={`px-2.5 py-1 rounded-md border transition cursor-pointer ${
              chartTab === tab.id
                ? 'border-accent/40 bg-accent/10 text-accent font-semibold'
                : 'border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      <div className="p-3 rounded-lg glass-section">
        {loading ? (
          <div className="py-8 flex items-center justify-center text-xs text-slate-400 gap-2">
            <Loader2 size={14} className="animate-spin text-accent" />
            <span>Loading...</span>
          </div>
        ) : chartTab === 'ping' ? (
          pingSummaries.length === 0 ? (
            <div className="py-6 text-center text-xs text-slate-400">
              暂无定时 Ping 任务或采样数据
            </div>
          ) : (
            <div className="space-y-4">
              {pingSummaries.map((sum) => (
                <div key={sum.task_id} className="space-y-1.5">
                  <div className="flex items-center justify-between text-xs">
                    <div className="flex items-center gap-1.5 font-medium text-slate-800 dark:text-slate-200">
                      <Radio size={12} className="text-accent" />
                      <span>{sum.task_name}</span>
                      <span className="text-2xs font-mono text-slate-400">
                        ({sum.type.toUpperCase()} {sum.target})
                      </span>
                    </div>
                    <div className="flex items-center gap-2 font-mono text-2xs">
                      <span className="text-slate-600 dark:text-slate-300">
                        Avg {sum.avg_latency_ms > 0 ? `${sum.avg_latency_ms.toFixed(1)}ms` : '--'}
                      </span>
                      <span
                        className={
                          sum.loss_rate > 10
                            ? 'text-bad font-semibold'
                            : sum.loss_rate > 0
                            ? 'text-warn font-semibold'
                            : 'text-ok'
                        }
                      >
                        {t('chart.lossRate')} {sum.loss_rate.toFixed(1)}%
                      </span>
                    </div>
                  </div>
                  {sum.records && sum.records.length > 0 ? (
                    <SVGLineChart
                      timestamps={sum.records.map((r) => r.ts)}
                      series={[
                        {
                          key: sum.task_id,
                          label: sum.task_name,
                          color: '#0a84ff',
                          values: sum.records.map((r) => (r.success ? r.latency_ms : null)),
                        },
                      ]}
                      height={115}
                      formatValue={(v) => `${v.toFixed(0)}ms`}
                    />
                  ) : (
                    <div className="text-2xs text-slate-400 py-2">暂无记录</div>
                  )}
                </div>
              ))}
            </div>
          )
        ) : samples.length === 0 ? (
          <div className="py-6 text-center text-xs text-slate-400">{t('chart.noData')}</div>
        ) : chartTab === 'compute' ? (
          <SVGLineChart
            timestamps={timestamps}
            maxFixed={100}
            formatValue={(v) => `${v.toFixed(0)}%`}
            series={[
              { key: 'cpu', label: 'CPU %', color: '#0a84ff', values: samples.map((s) => s.cpu_percent) },
              { key: 'mem', label: 'RAM %', color: '#6366f1', values: samples.map((s) => s.mem_percent) },
              { key: 'disk', label: 'Disk %', color: '#14b8a6', values: samples.map((s) => s.disk_percent) },
            ]}
          />
        ) : chartTab === 'network' ? (
          <SVGLineChart
            timestamps={timestamps}
            formatValue={(v) => formatSpeed(v)}
            series={[
              { key: 'up', label: 'Upload ↑', color: '#0a84ff', values: samples.map((s) => s.net_upload_speed) },
              { key: 'down', label: 'Download ↓', color: '#13854a', values: samples.map((s) => s.net_download_speed) },
            ]}
          />
        ) : (
          <SVGLineChart
            timestamps={timestamps}
            formatValue={(v) => `${v.toFixed(0)}`}
            series={[
              {
                key: 'ping',
                label: 'Ping (ms)',
                color: '#f59e0b',
                values: samples.map((s) => (s.ping_latency_ms >= 0 ? s.ping_latency_ms : null)),
              },
              {
                key: 'tcp',
                label: 'TCP Conns',
                color: '#8b5cf6',
                values: samples.map((s) => s.tcp_conn_count),
              },
            ]}
          />
        )}
      </div>
    </div>
  );
};
