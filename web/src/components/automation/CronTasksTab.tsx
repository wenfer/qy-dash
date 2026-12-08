import React, { useState } from 'react';
import {
  Plus,
  Play,
  Edit2,
  Trash2,
  Clock,
  Power,
  X,
  Loader2,
  Bell,
} from 'lucide-react';
import { FleetActionType, OpsCronTask, ServerWithStats, ShellScript } from '../../types';
import { createCronTask, deleteCronTask, runCronTaskNow, updateCronTask } from '../../utils/api';
import { formatRelativeTime } from '../../utils/format';
import { useModalBackdrop } from '../../hooks/useModalBackdrop';
import { confirmAction } from '../../utils/feedback';

interface CronTasksTabProps {
  tasks: OpsCronTask[];
  servers: ServerWithStats[];
  scripts: ShellScript[];
  onRefresh: () => Promise<void> | void;
  onNotify: (text: string, isError?: boolean) => void;
}

const CRON_PRESETS: { label: string; expr: string }[] = [
  { label: '每 15 分钟', expr: '*/15 * * * *' },
  { label: '每小时整点', expr: '0 * * * *' },
  { label: '每天凌晨 4 点', expr: '0 4 * * *' },
  { label: '每周一凌晨 4 点', expr: '0 4 * * 1' },
  { label: '每月 1 号零点', expr: '0 0 1 * *' },
];

const ACTION_LABELS: Record<FleetActionType, string> = {
  run_script: '执行脚本',
  clean_disk: '磁盘瘦身',
  upgrade_agent: '升级探针',
  restart_proxy: '重启代理核心',
  gfw_check: 'GFW 阻断检测',
};

export const CronTasksTab: React.FC<CronTasksTabProps> = ({
  tasks,
  servers,
  scripts,
  onRefresh,
  onNotify,
}) => {
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<OpsCronTask | null>(null);
  const [runningId, setRunningId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [cronExpr, setCronExpr] = useState('0 4 * * *');
  const [action, setAction] = useState<FleetActionType>('clean_disk');
  const [scriptId, setScriptId] = useState('');
  const [args, setArgs] = useState('');
  const [serverIds, setServerIds] = useState<string[]>([]);
  const [onlineOnly, setOnlineOnly] = useState(true);
  const [concurrency, setConcurrency] = useState(5);
  const [timeoutSec, setTimeoutSec] = useState(120);
  const [enabled, setEnabled] = useState(true);
  const [notifyFailure, setNotifyFailure] = useState(true);
  const [notifySuccess, setNotifySuccess] = useState(false);

  const backdropProps = useModalBackdrop(() => {
    if (!saving) setModalOpen(false);
  }, modalOpen);

  const openCreate = () => {
    setEditing(null);
    setName('');
    setDescription('');
    setCronExpr('0 4 * * *');
    setAction('clean_disk');
    setScriptId(scripts[0]?.id || '');
    setArgs('');
    setServerIds([]);
    setOnlineOnly(true);
    setConcurrency(5);
    setTimeoutSec(120);
    setEnabled(true);
    setNotifyFailure(true);
    setNotifySuccess(false);
    setModalOpen(true);
  };

  const openEdit = (t: OpsCronTask) => {
    setEditing(t);
    setName(t.name);
    setDescription(t.description || '');
    setCronExpr(t.cron_expr);
    setAction(t.action);
    setScriptId(t.script_id || scripts[0]?.id || '');
    setArgs(t.args || '');
    setServerIds(t.server_ids || []);
    setOnlineOnly(t.online_only);
    setConcurrency(t.concurrency || 5);
    setTimeoutSec(t.timeout_sec || 120);
    setEnabled(t.enabled);
    setNotifyFailure(t.notify_on_failure);
    setNotifySuccess(t.notify_on_success);
    setModalOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const payload: Partial<OpsCronTask> = {
        name,
        description,
        cron_expr: cronExpr,
        action,
        script_id: action === 'run_script' ? scriptId : '',
        args: action === 'run_script' ? args : '',
        server_ids: serverIds,
        country_codes: [],
        online_only: onlineOnly,
        concurrency,
        timeout_sec: timeoutSec,
        enabled,
        notify_on_failure: notifyFailure,
        notify_on_success: notifySuccess,
      };
      if (editing) {
        await updateCronTask(editing.id, payload);
        onNotify('定时任务已更新');
      } else {
        await createCronTask(payload);
        onNotify('定时任务已创建');
      }
      setModalOpen(false);
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '保存定时任务失败', true);
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async (t: OpsCronTask) => {
    try {
      await updateCronTask(t.id, { ...t, enabled: !t.enabled });
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '切换任务状态失败', true);
    }
  };

  const handleRunNow = async (t: OpsCronTask) => {
    setRunningId(t.id);
    try {
      const res = await runCronTaskNow(t.id);
      const j = res.job;
      if (j) {
        onNotify(`任务「${t.name}」执行完成：${j.success_count}/${j.total_count} 成功`, j.failed_count > 0);
      } else {
        onNotify(`任务「${t.name}」已触发`);
      }
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '执行定时任务失败', true);
    } finally {
      setRunningId(null);
    }
  };

  const handleDelete = async (t: OpsCronTask) => {
    const confirmed = await confirmAction({
      title: '删除定时任务',
      message: `删除定时任务“${t.name}”后无法恢复。`,
      confirmLabel: '删除',
      destructive: true,
    });
    if (!confirmed) return;
    try {
      await deleteCronTask(t.id);
      onNotify('定时任务已删除');
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '删除定时任务失败', true);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold text-slate-900 dark:text-white">定时运维任务 (Cron)</h3>
          <p className="text-2xs text-slate-500 dark:text-slate-400">
            按标准 5 段 Cron 表达式定时批量巡检、清理磁盘或运行脚本，支持失败告警
          </p>
        </div>
        <button
          type="button"
          onClick={openCreate}
          className="px-3 py-1.5 rounded-lg bg-accent hover:bg-accent/90 text-white text-xs font-semibold flex items-center space-x-1.5 cursor-pointer transition"
        >
          <Plus size={14} />
          <span>新建定时任务</span>
        </button>
      </div>

      {tasks.length === 0 ? (
        <div className="glass-panel py-12 text-center text-xs text-slate-400">
          暂无定时任务，点击右上角「新建定时任务」开始配置
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          {tasks.map((t) => (
            <div key={t.id} className="glass-panel p-4 space-y-2.5">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center space-x-2">
                    <span className={`w-2 h-2 rounded-full ${t.enabled ? 'bg-ok' : 'bg-slate-400'}`} />
                    <h4 className="text-sm font-semibold text-slate-900 dark:text-white truncate">{t.name}</h4>
                    <span className="px-2 py-0.5 rounded bg-accent/10 text-accent text-2xs font-mono">
                      {t.cron_expr}
                    </span>
                  </div>
                  {t.description && (
                    <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">{t.description}</p>
                  )}
                </div>

                <div className="flex items-center space-x-1 shrink-0">
                  <button
                    type="button"
                    onClick={() => handleRunNow(t)}
                    disabled={runningId === t.id}
                    className="glass-btn p-1.5 text-accent cursor-pointer"
                    title="立即执行一次"
                  >
                    {runningId === t.id ? <Loader2 size={13} className="animate-spin" /> : <Play size={13} />}
                  </button>
                  <button
                    type="button"
                    onClick={() => handleToggle(t)}
                    className={`glass-btn p-1.5 cursor-pointer ${t.enabled ? 'text-ok' : 'text-slate-400'}`}
                    title={t.enabled ? '点击禁用' : '点击启用'}
                  >
                    <Power size={13} />
                  </button>
                  <button
                    type="button"
                    onClick={() => openEdit(t)}
                    className="glass-btn p-1.5 text-slate-600 dark:text-slate-300 cursor-pointer"
                    title="编辑"
                  >
                    <Edit2 size={13} />
                  </button>
                  <button
                    type="button"
                    onClick={() => handleDelete(t)}
                    className="glass-btn p-1.5 text-rose-500 cursor-pointer"
                    title="删除"
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2 text-2xs text-slate-600 dark:text-slate-300">
                <span className="glass-chip px-2 py-0.5">动作: {ACTION_LABELS[t.action] || t.action}</span>
                <span className="glass-chip px-2 py-0.5">
                  范围: {t.server_ids?.length ? `${t.server_ids.length} 台指定主机` : '全部主机'}
                </span>
                {t.notify_on_failure && (
                  <span className="glass-chip px-2 py-0.5 flex items-center space-x-1">
                    <Bell size={10} />
                    <span>失败通知</span>
                  </span>
                )}
              </div>

              <div className="pt-2 border-t border-slate-200/60 dark:border-slate-800/80 flex flex-wrap items-center justify-between gap-2 text-2xs text-slate-500 dark:text-slate-400">
                <span className="flex items-center space-x-1">
                  <Clock size={11} />
                  <span>
                    上次: {t.last_run_at ? `${formatRelativeTime(t.last_run_at)} (${t.last_summary || t.last_status})` : '尚未执行'}
                  </span>
                </span>
                {t.enabled && t.next_run_at && (
                  <span>下次: {new Date(t.next_run_at).toLocaleString()}</span>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {modalOpen && (
        <div
          {...backdropProps}
          className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4 overflow-y-auto"
        >
          <div className="glass-modal w-full max-w-lg p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-base font-semibold text-slate-900 dark:text-white">
                {editing ? '编辑定时运维任务' : '新建定时运维任务'}
              </h3>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="p-1 rounded-md text-slate-400 hover:text-slate-600 cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>

            <form onSubmit={handleSave} className="space-y-3 text-xs">
              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">任务名称</label>
                <input
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：每日凌晨日志与缓存清理"
                  className="glass-input w-full px-3 py-1.5"
                />
              </div>

              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  Cron 表达式 (分 时 日 月 周)
                </label>
                <input
                  required
                  value={cronExpr}
                  onChange={(e) => setCronExpr(e.target.value)}
                  placeholder="0 4 * * *"
                  className="glass-input w-full px-3 py-1.5 font-mono"
                />
                <div className="flex flex-wrap gap-1.5 mt-1.5">
                  {CRON_PRESETS.map((p) => (
                    <button
                      key={p.expr}
                      type="button"
                      onClick={() => setCronExpr(p.expr)}
                      className="px-2 py-0.5 rounded bg-white/60 dark:bg-white/[0.06] border border-slate-200/70 dark:border-slate-700 text-2xs hover:border-accent cursor-pointer"
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">执行动作</label>
                  <select
                    value={action}
                    onChange={(e) => setAction(e.target.value as FleetActionType)}
                    className="glass-input w-full px-2.5 py-1.5"
                  >
                    {Object.entries(ACTION_LABELS).map(([k, label]) => (
                      <option key={k} value={k}>
                        {label}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    并发度 / 超时(秒)
                  </label>
                  <div className="flex space-x-2">
                    <input
                      type="number"
                      min={1}
                      max={20}
                      value={concurrency}
                      onChange={(e) => setConcurrency(Number(e.target.value) || 5)}
                      className="glass-input w-1/2 px-2 py-1.5 font-mono"
                    />
                    <input
                      type="number"
                      min={5}
                      max={300}
                      value={timeoutSec}
                      onChange={(e) => setTimeoutSec(Number(e.target.value) || 120)}
                      className="glass-input w-1/2 px-2 py-1.5 font-mono"
                    />
                  </div>
                </div>
              </div>

              {action === 'run_script' && (
                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">选择脚本</label>
                    <select
                      value={scriptId}
                      onChange={(e) => setScriptId(e.target.value)}
                      className="glass-input w-full px-2.5 py-1.5"
                    >
                      {scripts.map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.name}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">参数 (可选)</label>
                    <input
                      value={args}
                      onChange={(e) => setArgs(e.target.value)}
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                </div>
              )}

              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  目标主机（不勾选则作用于全部主机）
                </label>
                <div className="max-h-28 overflow-y-auto p-2 rounded-lg bg-white/40 dark:bg-white/[0.03] border border-slate-200/70 dark:border-slate-800 flex flex-wrap gap-1.5">
                  {servers.map((s) => {
                    const active = serverIds.includes(s.server.id);
                    return (
                      <button
                        key={s.server.id}
                        type="button"
                        onClick={() =>
                          setServerIds((prev) =>
                            prev.includes(s.server.id)
                              ? prev.filter((id) => id !== s.server.id)
                              : [...prev, s.server.id]
                          )
                        }
                        className={`px-2 py-0.5 rounded text-2xs border cursor-pointer ${
                          active
                            ? 'bg-accent/15 border-accent/40 text-accent font-medium'
                            : 'border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300'
                        }`}
                      >
                        {s.server.name}
                      </button>
                    );
                  })}
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-4 pt-1">
                <label className="flex items-center space-x-1.5 cursor-pointer">
                  <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
                  <span>启用调度</span>
                </label>
                <label className="flex items-center space-x-1.5 cursor-pointer">
                  <input type="checkbox" checked={onlineOnly} onChange={(e) => setOnlineOnly(e.target.checked)} />
                  <span>仅在线主机</span>
                </label>
                <label className="flex items-center space-x-1.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={notifyFailure}
                    onChange={(e) => setNotifyFailure(e.target.checked)}
                  />
                  <span>失败通知</span>
                </label>
                <label className="flex items-center space-x-1.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={notifySuccess}
                    onChange={(e) => setNotifySuccess(e.target.checked)}
                  />
                  <span>成功也通知</span>
                </label>
              </div>

              <div className="flex justify-end space-x-2 pt-3 border-t border-slate-200/70 dark:border-slate-800">
                <button
                  type="button"
                  onClick={() => setModalOpen(false)}
                  className="glass-btn px-3 py-1.5 text-slate-600 dark:text-slate-300 cursor-pointer"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/90 text-white font-semibold cursor-pointer disabled:opacity-50"
                >
                  {saving ? '保存中...' : '保存任务'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
};
