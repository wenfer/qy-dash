import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Play,
  Square,
  CheckSquare,
  Loader2,
  CheckCircle2,
  AlertTriangle,
  Clock,
  Terminal,
  RefreshCw,
  Search,
  ChevronRight,
  Layers,
} from 'lucide-react';
import {
  FleetActionType,
  FleetJob,
  FleetJobItem,
  ServerWithStats,
  ShellScript,
} from '../../types';
import { getFleetJob, listFleetJobs, runFleetJobStream } from '../../utils/api';
import { isServerOnline, formatRelativeTime } from '../../utils/format';
import { flagWithFallback } from '../../utils/geo';

interface FleetOpsTabProps {
  servers: ServerWithStats[];
  scripts: ShellScript[];
  onNotify: (text: string, isError?: boolean) => void;
}

const ACTION_OPTIONS: { value: FleetActionType; label: string; desc: string }[] = [
  { value: 'run_script', label: '批量执行脚本', desc: '从脚本库选择脚本并实时回传多机终端输出' },
  { value: 'clean_disk', label: '批量磁盘瘦身', desc: '安全清理系统日志、APT/DNF 缓存与临时文件' },
  { value: 'upgrade_agent', label: '批量升级探针', desc: '向在线 Agent 下发热更新指令拉取最新二进制' },
  { value: 'restart_proxy', label: '批量重启代理核心', desc: '加锁串行重启主机上的 Xray / Sing-box 服务' },
  { value: 'gfw_check', label: '批量 GFW 阻断检测', desc: '批量检查所选主机的公网 IP 与端口连通状态' },
];

export const FleetOpsTab: React.FC<FleetOpsTabProps> = ({ servers, scripts, onNotify }) => {
  const [selectedIds, setSelectedIds] = useState<string[]>(() =>
    servers.filter((s) => isServerOnline(s.server, s.stats)).map((s) => s.server.id)
  );
  const [search, setSearch] = useState('');
  const [countryFilter, setCountryFilter] = useState('all');
  const [onlineOnlyFilter, setOnlineOnlyFilter] = useState(false);

  const [action, setAction] = useState<FleetActionType>('run_script');
  const [scriptId, setScriptId] = useState<string>(scripts[0]?.id || '');
  const [args, setArgs] = useState('');
  const [concurrency, setConcurrency] = useState(5);
  const [timeoutSec, setTimeoutSec] = useState(120);

  const [running, setRunning] = useState(false);
  const [activeJob, setActiveJob] = useState<FleetJob | null>(null);
  const [itemMap, setItemMap] = useState<Record<string, FleetJobItem>>({});
  const [outputMap, setOutputMap] = useState<Record<string, string>>({});
  const [focusedServerId, setFocusedServerId] = useState<string>('');
  const [historyJobs, setHistoryJobs] = useState<FleetJob[]>([]);
  const [loadingHistory, setLoadingHistory] = useState(false);

  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    return () => {
      abortRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    if (!scriptId && scripts.length > 0) {
      setScriptId(scripts[0].id);
    }
  }, [scripts, scriptId]);

  const loadHistory = useCallback(async () => {
    setLoadingHistory(true);
    try {
      const jobs = await listFleetJobs(25);
      setHistoryJobs(jobs);
    } catch {
      // ignore
    } finally {
      setLoadingHistory(false);
    }
  }, []);

  useEffect(() => {
    loadHistory();
  }, [loadHistory]);

  const countries = useMemo(() => {
    const set = new Set<string>();
    for (const s of servers) {
      if (s.server.country_code) set.add(s.server.country_code.toUpperCase());
    }
    return Array.from(set).sort();
  }, [servers]);

  const filteredServers = useMemo(() => {
    const q = search.trim().toLowerCase();
    return servers.filter((s) => {
      if (onlineOnlyFilter && !isServerOnline(s.server, s.stats)) return false;
      if (countryFilter !== 'all' && (s.server.country_code || '').toUpperCase() !== countryFilter) return false;
      if (q) {
        const hay = `${s.server.name} ${s.server.host} ${s.server.country_code}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [servers, search, countryFilter, onlineOnlyFilter]);

  const toggleServer = (id: string) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const selectAllFiltered = () => {
    const ids = filteredServers.map((s) => s.server.id);
    setSelectedIds((prev) => Array.from(new Set([...prev, ...ids])));
  };

  const clearSelection = () => setSelectedIds([]);

  const handleRun = async () => {
    if (selectedIds.length === 0) {
      onNotify('请至少选择一台目标主机', true);
      return;
    }
    if (action === 'run_script' && !scriptId) {
      onNotify('请选择要执行的脚本', true);
      return;
    }

    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;

    setRunning(true);
    setOutputMap({});
    setItemMap({});
    setFocusedServerId(selectedIds[0]);

    try {
      const finalJob = await runFleetJobStream(
        {
          action,
          script_id: action === 'run_script' ? scriptId : undefined,
          args: action === 'run_script' ? args : undefined,
          server_ids: selectedIds,
          concurrency,
          timeout_sec: timeoutSec,
        },
        {
          onJobStart: (job) => {
            setActiveJob(job);
            const map: Record<string, FleetJobItem> = {};
            for (const it of job.items || []) {
              map[it.server_id] = it;
            }
            setItemMap(map);
            if (job.items && job.items.length > 0) {
              setFocusedServerId(job.items[0].server_id);
            }
          },
          onItemStart: (item) => {
            setItemMap((prev) => ({ ...prev, [item.server_id]: item }));
          },
          onItemOutput: (sid, chunk) => {
            setOutputMap((prev) => ({ ...prev, [sid]: (prev[sid] || '') + chunk }));
          },
          onItemDone: (item) => {
            setItemMap((prev) => ({ ...prev, [item.server_id]: item }));
            if (item.output) {
              setOutputMap((prev) => (prev[item.server_id] ? prev : { ...prev, [item.server_id]: item.output }));
            }
          },
          onJobDone: (job) => {
            setActiveJob(job);
            const map: Record<string, FleetJobItem> = {};
            for (const it of job.items || []) {
              map[it.server_id] = it;
            }
            setItemMap(map);
          },
        },
        ctrl.signal
      );

      onNotify(`批量任务已完成：成功 ${finalJob.success_count} / 共 ${finalJob.total_count} 台`, finalJob.failed_count > 0);
      loadHistory();
    } catch (err: any) {
      if (err?.name !== 'AbortError') {
        onNotify(err?.message || '批量任务执行失败', true);
      }
    } finally {
      setRunning(false);
    }
  };

  const handleInspectHistory = async (jobId: string) => {
    try {
      const detail = await getFleetJob(jobId);
      setActiveJob(detail);
      const iMap: Record<string, FleetJobItem> = {};
      const oMap: Record<string, string> = {};
      for (const it of detail.items || []) {
        iMap[it.server_id] = it;
        oMap[it.server_id] = it.output || it.error || '';
      }
      setItemMap(iMap);
      setOutputMap(oMap);
      if (detail.items && detail.items.length > 0) {
        setFocusedServerId(detail.items[0].server_id);
      }
    } catch (err: any) {
      onNotify(err?.message || '加载任务明细失败', true);
    }
  };

  const activeItems = useMemo(() => {
    if (activeJob?.items && activeJob.items.length > 0) {
      return activeJob.items.map((it) => itemMap[it.server_id] || it);
    }
    return Object.values(itemMap);
  }, [activeJob, itemMap]);

  const focusedItem = focusedServerId ? itemMap[focusedServerId] : undefined;
  const focusedOutput = focusedServerId ? outputMap[focusedServerId] || focusedItem?.output || '' : '';

  return (
    <div className="space-y-4">
      {/* Control Grid: Target Selection + Action Config */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
        {/* Left: Target Server Picker */}
        <div className="lg:col-span-5 glass-panel p-4 flex flex-col">
          <div className="flex items-center justify-between gap-2 mb-3">
            <div>
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                选择目标主机 ({selectedIds.length}/{servers.length})
              </h3>
              <p className="text-2xs text-slate-500 dark:text-slate-400">支持按地区、在线状态批量勾选</p>
            </div>
            <div className="flex items-center space-x-1.5">
              <button
                type="button"
                onClick={selectAllFiltered}
                className="glass-btn px-2 py-1 text-2xs text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                全选筛选
              </button>
              <button
                type="button"
                onClick={clearSelection}
                className="glass-btn px-2 py-1 text-2xs text-slate-500 dark:text-slate-400 cursor-pointer"
              >
                清空
              </button>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 mb-2.5">
            <div className="relative flex-1 min-w-[140px]">
              <Search size={12} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="搜索主机名或 IP..."
                className="glass-input w-full pl-7 pr-2.5 py-1 text-xs"
              />
            </div>
            <select
              value={countryFilter}
              onChange={(e) => setCountryFilter(e.target.value)}
              className="glass-input px-2 py-1 text-xs"
            >
              <option value="all">全部地区</option>
              {countries.map((cc) => (
                <option key={cc} value={cc}>
                  {flagWithFallback(cc)} {cc}
                </option>
              ))}
            </select>
            <label className="flex items-center space-x-1 text-2xs text-slate-600 dark:text-slate-300 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={onlineOnlyFilter}
                onChange={(e) => setOnlineOnlyFilter(e.target.checked)}
                className="rounded border-slate-300"
              />
              <span>仅在线</span>
            </label>
          </div>

          <div className="flex-1 max-h-64 overflow-y-auto space-y-1 pr-1">
            {filteredServers.length === 0 ? (
              <div className="py-8 text-center text-xs text-slate-400">无匹配主机</div>
            ) : (
              filteredServers.map((s) => {
                const online = isServerOnline(s.server, s.stats);
                const checked = selectedIds.includes(s.server.id);
                return (
                  <button
                    key={s.server.id}
                    type="button"
                    onClick={() => toggleServer(s.server.id)}
                    className={`w-full flex items-center justify-between px-2.5 py-1.5 rounded-lg text-left text-xs transition cursor-pointer border ${
                      checked
                        ? 'bg-accent/10 border-accent/30 text-slate-900 dark:text-white'
                        : 'bg-white/40 dark:bg-white/[0.03] border-transparent hover:border-slate-300/60 dark:hover:border-slate-700 text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    <div className="flex items-center space-x-2 min-w-0">
                      {checked ? (
                        <CheckSquare size={14} className="text-accent shrink-0" />
                      ) : (
                        <Square size={14} className="text-slate-400 shrink-0" />
                      )}
                      <span className="truncate font-medium">
                        {s.server.country_code ? `${flagWithFallback(s.server.country_code)} ` : ''}
                        {s.server.name}
                      </span>
                    </div>
                    <div className="flex items-center space-x-2 shrink-0 ml-2">
                      <span className="text-2xs font-mono text-slate-400 hidden sm:inline">{s.server.host}</span>
                      <span
                        className={`w-2 h-2 rounded-full ${online ? 'bg-ok' : 'bg-slate-400'}`}
                        title={online ? '在线' : '离线'}
                      />
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* Right: Action Parameters */}
        <div className="lg:col-span-7 glass-panel p-4 flex flex-col justify-between space-y-3">
          <div className="space-y-3">
            <div>
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white mb-2">操作类型与并发数</h3>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                {ACTION_OPTIONS.map((opt) => {
                  const active = action === opt.value;
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      onClick={() => setAction(opt.value)}
                      className={`p-2.5 rounded-lg text-left border transition cursor-pointer ${
                        active
                          ? 'bg-accent/12 border-accent/40 text-slate-900 dark:text-white'
                          : 'bg-white/45 dark:bg-white/[0.03] border-slate-200/70 dark:border-slate-800 text-slate-700 dark:text-slate-300 hover:border-slate-300 dark:hover:border-slate-700'
                      }`}
                    >
                      <div className="text-xs font-semibold">{opt.label}</div>
                      <div className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5 line-clamp-1">{opt.desc}</div>
                    </button>
                  );
                })}
              </div>
            </div>

            {action === 'run_script' && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    选择脚本库脚本
                  </label>
                  <select
                    value={scriptId}
                    onChange={(e) => setScriptId(e.target.value)}
                    className="glass-input w-full px-2.5 py-1.5 text-xs"
                  >
                    {scripts.length === 0 && <option value="">脚本库暂无脚本，请先创建</option>}
                    {scripts.map((sc) => (
                      <option key={sc.id} value={sc.id}>
                        {sc.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    脚本参数 (可选)
                  </label>
                  <input
                    type="text"
                    value={args}
                    onChange={(e) => setArgs(e.target.value)}
                    placeholder="例如: --clean --yes"
                    className="glass-input w-full px-2.5 py-1.5 text-xs font-mono"
                  />
                </div>
              </div>
            )}

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  并发度 (1-20)
                </label>
                <input
                  type="number"
                  min={1}
                  max={20}
                  value={concurrency}
                  onChange={(e) => setConcurrency(Math.max(1, Math.min(20, Number(e.target.value) || 5)))}
                  className="glass-input w-full px-2.5 py-1.5 text-xs font-mono"
                />
              </div>
              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  单机超时上限 (秒)
                </label>
                <input
                  type="number"
                  min={5}
                  max={300}
                  value={timeoutSec}
                  onChange={(e) => setTimeoutSec(Math.max(5, Math.min(300, Number(e.target.value) || 120)))}
                  className="glass-input w-full px-2.5 py-1.5 text-xs font-mono"
                />
              </div>
            </div>
          </div>

          <div className="flex items-center justify-between pt-2 border-t border-slate-200/70 dark:border-slate-800/80">
            <span className="text-2xs text-slate-500 dark:text-slate-400">
              优先经 Agent 长连接隧道实时流式执行；离线且有 SSH 凭据时自动降级 SSH
            </span>
            <div className="flex items-center space-x-2">
              {running && (
                <button
                  type="button"
                  onClick={() => abortRef.current?.abort()}
                  className="glass-btn px-3 py-1.5 text-xs text-warn cursor-pointer"
                >
                  中止连接
                </button>
              )}
              <button
                type="button"
                disabled={running || selectedIds.length === 0}
                onClick={handleRun}
                className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/90 disabled:opacity-50 text-white text-xs font-semibold flex items-center space-x-1.5 cursor-pointer transition"
              >
                {running ? <Loader2 size={13} className="animate-spin" /> : <Play size={13} />}
                <span>{running ? '批量执行中...' : `立即对 ${selectedIds.length} 台执行`}</span>
              </button>
            </div>
          </div>
        </div>
      </div>

      {/* Live Split-Pane Output Terminal */}
      {activeJob && (
        <div className="glass-panel p-4">
          <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
            <div className="flex items-center space-x-2">
              <Terminal size={15} className="text-accent" />
              <span className="text-sm font-semibold text-slate-900 dark:text-white">
                任务执行面板 · {ACTION_OPTIONS.find((a) => a.value === activeJob.action)?.label || activeJob.action}
                {activeJob.script_name ? ` (${activeJob.script_name})` : ''}
              </span>
              <span
                className={`px-2 py-0.5 rounded-full text-2xs font-medium ${
                  activeJob.status === 'success'
                    ? 'bg-ok/15 text-ok'
                    : activeJob.status === 'partial'
                    ? 'bg-warn/15 text-warn'
                    : activeJob.status === 'failed'
                    ? 'bg-rose-500/15 text-rose-500'
                    : 'bg-accent/15 text-accent'
                }`}
              >
                {activeJob.status === 'running'
                  ? '执行中'
                  : `成功 ${activeJob.success_count} / 失败 ${activeJob.failed_count} / 共 ${activeJob.total_count}`}
              </span>
            </div>
            <span className="text-2xs font-mono text-slate-400">Job #{activeJob.id.slice(0, 8)}</span>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-12 gap-3">
            <div className="lg:col-span-4 max-h-72 overflow-y-auto space-y-1 pr-1">
              {activeItems.map((it) => {
                const selected = focusedServerId === it.server_id;
                return (
                  <button
                    key={it.server_id}
                    type="button"
                    onClick={() => setFocusedServerId(it.server_id)}
                    className={`w-full flex items-center justify-between px-2.5 py-2 rounded-lg text-xs text-left border cursor-pointer transition ${
                      selected
                        ? 'bg-accent/12 border-accent/40 text-slate-900 dark:text-white'
                        : 'bg-white/40 dark:bg-white/[0.03] border-slate-200/60 dark:border-slate-800 text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    <div className="flex items-center space-x-2 min-w-0">
                      {it.status === 'running' && <Loader2 size={13} className="text-accent animate-spin shrink-0" />}
                      {it.status === 'pending' && <Clock size={13} className="text-slate-400 shrink-0" />}
                      {it.status === 'success' && <CheckCircle2 size={13} className="text-ok shrink-0" />}
                      {it.status === 'failed' && <AlertTriangle size={13} className="text-rose-500 shrink-0" />}
                      <span className="truncate font-medium">{it.server_name}</span>
                    </div>
                    <div className="flex items-center space-x-1.5 shrink-0 text-2xs font-mono text-slate-400">
                      {it.duration_ms > 0 && <span>{it.duration_ms}ms</span>}
                      <ChevronRight size={12} />
                    </div>
                  </button>
                );
              })}
            </div>

            <div className="lg:col-span-8 rounded-lg bg-slate-950 text-slate-100 p-3 font-mono text-xs flex flex-col">
              <div className="flex items-center justify-between pb-2 mb-2 border-b border-slate-800 text-2xs text-slate-400">
                <span>
                  {focusedItem ? `${focusedItem.server_name} (${focusedItem.server_host || '-'}) · 通道: ${focusedItem.channel || '等待中'}` : '请选择左侧节点查看输出'}
                </span>
                {focusedItem && (
                  <span>
                    退出码: {focusedItem.exit_code} {focusedItem.error ? `· ${focusedItem.error}` : ''}
                  </span>
                )}
              </div>
              <pre className="flex-1 max-h-60 overflow-auto whitespace-pre-wrap break-all text-emerald-300/90 leading-relaxed">
                {focusedOutput || (focusedItem?.status === 'pending' ? '排队等待执行...' : '(暂无标准输出)')}
              </pre>
            </div>
          </div>
        </div>
      )}

      {/* Recent Fleet Job History */}
      <div className="glass-panel p-4">
        <div className="flex items-center justify-between mb-3">
          <div className="flex items-center space-x-2">
            <Layers size={15} className="text-accent" />
            <h3 className="text-sm font-semibold text-slate-900 dark:text-white">最近批量操作记录</h3>
          </div>
          <button
            type="button"
            onClick={loadHistory}
            className="glass-btn px-2.5 py-1 text-2xs flex items-center space-x-1 cursor-pointer"
          >
            <RefreshCw size={12} className={loadingHistory ? 'animate-spin' : ''} />
            <span>刷新</span>
          </button>
        </div>

        {historyJobs.length === 0 ? (
          <div className="py-6 text-center text-xs text-slate-400">暂无批量操作记录</div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs text-left">
              <thead>
                <tr className="text-2xs text-slate-500 dark:text-slate-400 border-b border-slate-200/70 dark:border-slate-800">
                  <th className="py-2 pr-3 font-medium">动作 / 脚本</th>
                  <th className="py-2 pr-3 font-medium">来源</th>
                  <th className="py-2 pr-3 font-medium">执行结果</th>
                  <th className="py-2 pr-3 font-medium">时间</th>
                  <th className="py-2 text-right font-medium">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200/50 dark:divide-slate-800/60">
                {historyJobs.map((j) => (
                  <tr key={j.id} className="hover:bg-white/30 dark:hover:bg-white/[0.02]">
                    <td className="py-2 pr-3 font-medium text-slate-800 dark:text-slate-200">
                      {ACTION_OPTIONS.find((a) => a.value === j.action)?.label || j.action}
                      {j.script_name ? <span className="text-2xs text-slate-400 ml-1">({j.script_name})</span> : null}
                    </td>
                    <td className="py-2 pr-3 text-2xs text-slate-500">
                      {j.trigger_source === 'cron' ? '定时调度' : '手动触发'}
                    </td>
                    <td className="py-2 pr-3">
                      <span
                        className={`px-2 py-0.5 rounded-full text-2xs ${
                          j.status === 'success'
                            ? 'bg-ok/15 text-ok'
                            : j.status === 'partial'
                            ? 'bg-warn/15 text-warn'
                            : j.status === 'running'
                            ? 'bg-accent/15 text-accent'
                            : 'bg-rose-500/15 text-rose-500'
                        }`}
                      >
                        {j.success_count}/{j.total_count} 成功
                      </span>
                    </td>
                    <td className="py-2 pr-3 text-2xs text-slate-500">{formatRelativeTime(j.started_at)}</td>
                    <td className="py-2 text-right">
                      <button
                        type="button"
                        onClick={() => handleInspectHistory(j.id)}
                        className="text-accent hover:underline text-2xs cursor-pointer"
                      >
                        查看明细
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};
