import React, { useState, useEffect } from 'react';
import { PingTask, PingTaskSummary, PingTaskType, ServerWithStats } from '../types';
import {
  listPingTasks,
  createPingTask,
  updatePingTask,
  deletePingTask,
  runPingTaskNow,
  getPingTaskRecords,
  HistoryRange,
} from '../utils/api';
import { SVGLineChart } from './MetricsChart';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { Radio, X, Plus, Trash2, Play, Loader2, CheckCircle2, AlertCircle } from 'lucide-react';

interface PingTasksModalProps {
  isOpen: boolean;
  onClose: () => void;
  servers: ServerWithStats[];
  embedded?: boolean;
}

const PRESETS: { name: string; type: PingTaskType; target: string }[] = [
  { name: '中国电信 (上海)', type: 'tcp', target: '202.96.209.5:53' },
  { name: '中国联通 (上海)', type: 'tcp', target: '210.22.97.1:53' },
  { name: '中国移动 (广州)', type: 'tcp', target: '211.136.192.6:53' },
  { name: 'Cloudflare 1.1.1.1', type: 'icmp', target: '1.1.1.1' },
  { name: 'Google HTTPS', type: 'http', target: 'https://www.google.com/generate_204' },
];

export const PingTasksModal: React.FC<PingTasksModalProps> = ({
  isOpen,
  onClose,
  servers,
  embedded = false,
}) => {
  const [tasks, setTasks] = useState<PingTask[]>([]);
  const [loading, setLoading] = useState(false);
  const [selectedTaskId, setSelectedTaskId] = useState<string>('');
  const [selectedServerId, setSelectedServerId] = useState<string>('');
  const [range, setRange] = useState<HistoryRange>('1h');
  const [summary, setSummary] = useState<PingTaskSummary | null>(null);
  const [loadingSummary, setLoadingSummary] = useState(false);

  // Create form
  const [showCreate, setShowCreate] = useState(false);
  const [name, setName] = useState('');
  const [type, setType] = useState<PingTaskType>('tcp');
  const [target, setTarget] = useState('');
  const [intervalSec, setIntervalSec] = useState(60);
  const [timeoutMs, setTimeoutMs] = useState(3000);
  const [selectedServers, setSelectedServers] = useState<string[]>([]);
  const [feedback, setFeedback] = useState<{ text: string; error?: boolean } | null>(null);

  const backdropProps = useModalBackdrop(onClose, isOpen && !embedded);

  const loadTasks = async () => {
    setLoading(true);
    try {
      const list = await listPingTasks();
      setTasks(list || []);
      if (list && list.length > 0 && !selectedTaskId) {
        setSelectedTaskId(list[0].id);
      }
    } catch (e: any) {
      setFeedback({ text: e.message || '加载任务失败', error: true });
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (isOpen) {
      void loadTasks();
    }
  }, [isOpen]);

  useEffect(() => {
    if (!isOpen || !selectedTaskId) {
      setSummary(null);
      return;
    }
    setLoadingSummary(true);
    getPingTaskRecords(selectedTaskId, range, selectedServerId)
      .then((res) => setSummary(res))
      .catch(() => setSummary(null))
      .finally(() => setLoadingSummary(false));
  }, [isOpen, selectedTaskId, selectedServerId, range]);

  if (!isOpen) return null;

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    try {
      const created = await createPingTask({
        name: name.trim(),
        type,
        target: target.trim(),
        interval_sec: intervalSec,
        timeout_ms: timeoutMs,
        server_ids: selectedServers,
        enabled: true,
      });
      setTasks((prev) => [...prev, created]);
      setSelectedTaskId(created.id);
      setShowCreate(false);
      setName('');
      setTarget('');
      setSelectedServers([]);
      setFeedback({ text: `已创建定时 Ping 任务「${created.name}」` });
    } catch (err: any) {
      setFeedback({ text: err.message || '创建失败', error: true });
    }
  };

  const handleToggleEnabled = async (task: PingTask) => {
    try {
      const updated = await updatePingTask(task.id, { ...task, enabled: !task.enabled });
      setTasks((prev) => prev.map((t) => (t.id === task.id ? updated : t)));
    } catch (err: any) {
      setFeedback({ text: err.message, error: true });
    }
  };

  const handleDelete = async (id: string) => {
    try {
      await deletePingTask(id);
      setTasks((prev) => prev.filter((t) => t.id !== id));
      if (selectedTaskId === id) setSelectedTaskId('');
    } catch (err: any) {
      setFeedback({ text: err.message, error: true });
    }
  };

  const handleRunNow = async (id: string) => {
    try {
      await runPingTaskNow(id);
      setFeedback({ text: '已向在线探针下发立即 Ping 指令，稍后刷新即可看到最新数据' });
      setTimeout(() => {
        if (selectedTaskId === id) {
          getPingTaskRecords(id, range, selectedServerId).then(setSummary).catch(() => {});
        }
      }, 2500);
    } catch (err: any) {
      setFeedback({ text: err.message, error: true });
    }
  };

  const innerContent = (
    <div className={embedded ? 'space-y-4 text-xs' : 'p-5 space-y-4 max-h-[75vh] overflow-y-auto text-xs'}>
      {embedded && (
        <div className="flex items-center justify-between gap-2">
          <span className="text-2xs text-slate-500 dark:text-slate-400">
            周期性从各探针节点执行 ICMP / TCP / HTTP Ping 延迟与丢包率检测
          </span>
          <button
            type="button"
            onClick={() => setShowCreate((v) => !v)}
            className="px-3 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1 cursor-pointer shrink-0"
          >
            <Plus size={13} />
            <span>{showCreate ? '收起新建' : '新建任务'}</span>
          </button>
        </div>
      )}
          {feedback && (
            <div className={`p-2.5 rounded-lg border flex items-center gap-2 glass-section ${feedback.error ? 'border-bad/40 text-bad' : 'border-ok/40 text-ok'}`}>
              {feedback.error ? <AlertCircle size={14} /> : <CheckCircle2 size={14} />}
              <span>{feedback.text}</span>
            </div>
          )}

          {showCreate && (
            <form onSubmit={handleCreate} className="p-4 rounded-lg glass-section space-y-3 border border-accent/25">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-2xs text-slate-500">快速预设:</span>
                {PRESETS.map((p) => (
                  <button
                    key={p.name}
                    type="button"
                    onClick={() => {
                      setName(p.name);
                      setType(p.type);
                      setTarget(p.target);
                    }}
                    className="px-2 py-0.5 rounded glass-btn text-2xs text-slate-700 dark:text-slate-200 cursor-pointer"
                  >
                    {p.name}
                  </button>
                ))}
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div>
                  <label className="block font-medium mb-1">任务名称</label>
                  <input
                    type="text"
                    required
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="如: 电信三网 TCP"
                    className="w-full glass-input rounded-lg px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="block font-medium mb-1">Ping 协议</label>
                  <select value={type} onChange={(e) => setType(e.target.value as PingTaskType)} className="w-full glass-input rounded-lg px-2.5 py-1.5">
                    <option value="tcp">TCP Ping (host:port)</option>
                    <option value="icmp">ICMP Ping (IP/域名)</option>
                    <option value="http">HTTP(S) 响应</option>
                  </select>
                </div>
                <div>
                  <label className="block font-medium mb-1">探测目标</label>
                  <input
                    type="text"
                    required
                    value={target}
                    onChange={(e) => setTarget(e.target.value)}
                    placeholder={type === 'http' ? 'https://1.1.1.1/cdn-cgi/trace' : type === 'tcp' ? '202.96.209.5:53' : '1.1.1.1'}
                    className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono"
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
                <div>
                  <label className="block font-medium mb-1">Ping 间隔 (秒, 最低10)</label>
                  <input type="number" min={10} value={intervalSec} onChange={(e) => setIntervalSec(Number(e.target.value))} className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono" />
                </div>
                <div>
                  <label className="block font-medium mb-1">超时时间 (毫秒)</label>
                  <input type="number" min={200} value={timeoutMs} onChange={(e) => setTimeoutMs(Number(e.target.value))} className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono" />
                </div>
                <div>
                  <label className="block font-medium mb-1">执行节点 (留空=全部在线主机)</label>
                  <select
                    multiple
                    value={selectedServers}
                    onChange={(e) => setSelectedServers(Array.from(e.target.selectedOptions, (o) => o.value))}
                    className="w-full glass-input rounded-lg px-2 py-1 text-2xs h-16"
                  >
                    {servers.map((s) => (
                      <option key={s.server.id} value={s.server.id}>
                        {s.server.name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="flex justify-end gap-2">
                <button type="button" onClick={() => setShowCreate(false)} className="px-3 py-1.5 rounded-lg glass-btn cursor-pointer">
                  取消
                </button>
                <button type="submit" className="px-3.5 py-1.5 rounded-lg bg-accent text-white font-semibold cursor-pointer">
                  创建任务
                </button>
              </div>
            </form>
          )}

          {loading ? (
            <div className="py-8 flex justify-center text-slate-400">
              <Loader2 size={18} className="animate-spin text-accent" />
            </div>
          ) : tasks.length === 0 ? (
            <div className="py-8 text-center text-slate-400">暂无定时 Ping 任务，点击右上角「新建任务」添加</div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              {/* Task list */}
              <div className="space-y-2">
                {tasks.map((task) => (
                  <div
                    key={task.id}
                    onClick={() => setSelectedTaskId(task.id)}
                    className={`p-3 rounded-lg border cursor-pointer transition ${
                      selectedTaskId === task.id
                        ? 'border-accent/50 bg-accent/10'
                        : 'border-slate-200 dark:border-slate-800 glass-section hover:border-slate-300'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-semibold text-slate-900 dark:text-white truncate">{task.name}</span>
                      <span className="text-2xs font-mono uppercase px-1.5 py-0.5 rounded bg-white/60 dark:bg-white/10">
                        {task.type}
                      </span>
                    </div>
                    <div className="text-2xs font-mono text-slate-500 truncate mt-1">{task.target}</div>
                    <div className="mt-2 flex items-center justify-between">
                      <span className="text-2xs text-slate-400">每 {task.interval_sec}s</span>
                      <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
                        <button
                          type="button"
                          onClick={() => handleRunNow(task.id)}
                          className="p-1 rounded hover:bg-white/60 dark:hover:bg-white/10 text-accent cursor-pointer"
                          title="立即执行一次"
                        >
                          <Play size={12} />
                        </button>
                        <button
                          type="button"
                          onClick={() => handleToggleEnabled(task)}
                          className={`px-1.5 py-0.5 rounded text-2xs cursor-pointer ${task.enabled ? 'bg-ok/15 text-ok' : 'bg-slate-200 dark:bg-slate-700 text-slate-500'}`}
                        >
                          {task.enabled ? '启用' : '暂停'}
                        </button>
                        <button
                          type="button"
                          onClick={() => handleDelete(task.id)}
                          className="p-1 rounded hover:bg-bad/10 text-bad cursor-pointer"
                          title="删除"
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>
                  </div>
                ))}
              </div>

              {/* Detail chart */}
              <div className="md:col-span-2 p-3.5 rounded-lg glass-section space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <select
                    value={selectedServerId}
                    onChange={(e) => setSelectedServerId(e.target.value)}
                    className="glass-input rounded-lg px-2.5 py-1 text-xs"
                  >
                    <option value="">全部节点汇总</option>
                    {servers.map((s) => (
                      <option key={s.server.id} value={s.server.id}>
                        {s.server.name}
                      </option>
                    ))}
                  </select>
                  <div className="flex items-center glass-chip p-0.5 text-2xs font-mono">
                    {(['1h', '24h', '7d', '30d'] as HistoryRange[]).map((r) => (
                      <button
                        key={r}
                        type="button"
                        onClick={() => setRange(r)}
                        className={`px-2 py-0.5 rounded cursor-pointer ${range === r ? 'bg-white/80 dark:bg-white/15 text-accent font-semibold' : 'text-slate-500'}`}
                      >
                        {r}
                      </button>
                    ))}
                  </div>
                </div>

                {loadingSummary ? (
                  <div className="py-10 flex justify-center">
                    <Loader2 size={16} className="animate-spin text-accent" />
                  </div>
                ) : summary ? (
                  <>
                    <div className="grid grid-cols-4 gap-2 text-center">
                      <div className="p-2 rounded glass-chip">
                        <div className="text-2xs text-slate-400">平均延迟</div>
                        <div className="font-mono font-semibold text-slate-900 dark:text-white mt-0.5">
                          {summary.avg_latency_ms > 0 ? `${summary.avg_latency_ms.toFixed(1)} ms` : '--'}
                        </div>
                      </div>
                      <div className="p-2 rounded glass-chip">
                        <div className="text-2xs text-slate-400">最低 / 最高</div>
                        <div className="font-mono font-semibold text-slate-900 dark:text-white mt-0.5">
                          {summary.min_latency_ms > 0 ? `${summary.min_latency_ms.toFixed(0)} / ${summary.max_latency_ms.toFixed(0)}` : '--'}
                        </div>
                      </div>
                      <div className="p-2 rounded glass-chip">
                        <div className="text-2xs text-slate-400">丢包率</div>
                        <div className={`font-mono font-semibold mt-0.5 ${summary.loss_rate > 10 ? 'text-bad' : summary.loss_rate > 0 ? 'text-warn' : 'text-ok'}`}>
                          {summary.loss_rate.toFixed(1)}%
                        </div>
                      </div>
                      <div className="p-2 rounded glass-chip">
                        <div className="text-2xs text-slate-400">样本数</div>
                        <div className="font-mono font-semibold text-slate-900 dark:text-white mt-0.5">
                          {summary.total_count}
                        </div>
                      </div>
                    </div>

                    {summary.records && summary.records.length > 0 ? (
                      <SVGLineChart
                        timestamps={summary.records.map((r) => r.ts)}
                        series={[
                          {
                            key: summary.task_id,
                            label: summary.task_name,
                            color: '#0a84ff',
                            values: summary.records.map((r) => (r.success ? r.latency_ms : null)),
                          },
                        ]}
                        height={150}
                        formatValue={(v) => `${v.toFixed(0)}ms`}
                      />
                    ) : (
                      <div className="py-8 text-center text-slate-400">暂无该时段 Ping 记录，等待下一次定时执行或点击左侧运行按钮立即 Ping</div>
                    )}
                  </>
                ) : (
                  <div className="py-8 text-center text-slate-400">请选择左侧任务查看走势</div>
                )}
              </div>
            </div>
          )}
    </div>
  );

  if (embedded) return innerContent;

  return (
    <div className="fixed inset-0 z-50 overflow-y-auto glass-backdrop flex items-center justify-center p-3 sm:p-4" {...backdropProps}>
      <div className="relative glass-modal rounded-xl w-full max-w-3xl overflow-hidden my-6" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between px-5 py-4 border-b glass-chrome">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-white flex items-center gap-2">
              <Radio size={18} className="text-accent" />
              <span>定时 Ping 任务 (ICMP / TCP / HTTP)</span>
            </h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              周期性从各探针节点执行三网及目标服务 Ping 延迟与丢包率检测
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setShowCreate((v) => !v)}
              className="px-3 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1 cursor-pointer"
            >
              <Plus size={13} />
              <span>新建任务</span>
            </button>
            <button onClick={onClose} className="p-1.5 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-pointer">
              <X size={18} />
            </button>
          </div>
        </div>
        {innerContent}
      </div>
    </div>
  );
};
