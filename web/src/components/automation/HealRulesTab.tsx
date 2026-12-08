import React, { useState } from 'react';
import {
  Plus,
  ShieldAlert,
  ShieldCheck,
  CheckCircle2,
  XCircle,
  FlaskConical,
  Power,
  Edit2,
  Trash2,
  X,
  AlertTriangle,
  Loader2,
} from 'lucide-react';
import {
  HealActionType,
  HealExecMode,
  HealRule,
  HealRun,
  HealTriggerType,
  ServerWithStats,
  ShellScript,
} from '../../types';
import {
  approveHealRun,
  createHealRule,
  deleteHealRule,
  rejectHealRun,
  testHealRule,
  updateHealRule,
} from '../../utils/api';
import { formatRelativeTime } from '../../utils/format';
import { useModalBackdrop } from '../../hooks/useModalBackdrop';
import { confirmAction } from '../../utils/feedback';

interface HealRulesTabProps {
  rules: HealRule[];
  pendingRuns: HealRun[];
  servers: ServerWithStats[];
  scripts: ShellScript[];
  onRefresh: () => Promise<void> | void;
  onNotify: (text: string, isError?: boolean) => void;
}

const TRIGGER_LABELS: Record<HealTriggerType, { label: string; hasThreshold: boolean; unit: string }> = {
  disk_high: { label: '磁盘占用过高', hasThreshold: true, unit: '%' },
  cpu_high: { label: 'CPU 占用过高', hasThreshold: true, unit: '%' },
  mem_high: { label: '内存占用过高', hasThreshold: true, unit: '%' },
  load_high: { label: 'Load1 负载过高', hasThreshold: true, unit: '' },
  proxy_down: { label: '代理核心异常退出', hasThreshold: false, unit: '' },
  server_offline: { label: '主机心跳离线', hasThreshold: false, unit: '' },
  server_online: { label: '主机恢复上线', hasThreshold: false, unit: '' },
  gfw_blocked: { label: 'GFW 端口/IP 被阻断', hasThreshold: false, unit: '' },
  ping_loss_high: { label: 'Ping 高丢包', hasThreshold: true, unit: '%' },
};

const ACTION_META: Record<HealActionType, { label: string; mutating: boolean }> = {
  clean_disk: { label: '自动磁盘瘦身', mutating: false },
  restart_proxy: { label: '重启代理核心', mutating: false },
  run_script: { label: '执行脚本库脚本', mutating: false },
  collect_diag_notify: { label: '采集诊断快照并告警', mutating: false },
  disable_sub_node: { label: '从订阅池摘除故障节点', mutating: true },
  stop_proxy: { label: '停止代理核心服务', mutating: true },
};

const EXEC_MODE_LABELS: Record<HealExecMode, string> = {
  auto: '全自动执行',
  confirm: '需人工审批',
  dry_run: '仅演练 (Dry-Run)',
};

export const HealRulesTab: React.FC<HealRulesTabProps> = ({
  rules,
  pendingRuns,
  servers,
  scripts,
  onRefresh,
  onNotify,
}) => {
  const [busyRunId, setBusyRunId] = useState<string | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<HealRule | null>(null);
  const [saving, setSaving] = useState(false);

  const [testModalRule, setTestModalRule] = useState<HealRule | null>(null);
  const [testServerId, setTestServerId] = useState<string>(servers[0]?.server.id || '');
  const [testDryRun, setTestDryRun] = useState(true);
  const [testing, setTesting] = useState(false);

  // Rule Form State
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [triggerType, setTriggerType] = useState<HealTriggerType>('disk_high');
  const [threshold, setThreshold] = useState(85);
  const [durationSec, setDurationSec] = useState(60);
  const [action, setAction] = useState<HealActionType>('clean_disk');
  const [scriptId, setScriptId] = useState('');
  const [args, setArgs] = useState('');
  const [execMode, setExecMode] = useState<HealExecMode>('auto');
  const [confirmAutoMutating, setConfirmAutoMutating] = useState(false);
  const [cooldownMin, setCooldownMin] = useState(30);
  const [maxDailyRuns, setMaxDailyRuns] = useState(3);
  const [serverIds, setServerIds] = useState<string[]>([]);
  const [enabled, setEnabled] = useState(true);
  const [notify, setNotify] = useState(true);

  const backdropProps = useModalBackdrop(() => {
    if (!saving) setModalOpen(false);
  }, modalOpen);

  const openCreate = () => {
    setEditing(null);
    setName('');
    setDescription('');
    setTriggerType('disk_high');
    setThreshold(85);
    setDurationSec(60);
    setAction('clean_disk');
    setScriptId(scripts[0]?.id || '');
    setArgs('');
    setExecMode('auto');
    setConfirmAutoMutating(false);
    setCooldownMin(30);
    setMaxDailyRuns(3);
    setServerIds([]);
    setEnabled(true);
    setNotify(true);
    setModalOpen(true);
  };

  const openEdit = (r: HealRule) => {
    setEditing(r);
    setName(r.name);
    setDescription(r.description || '');
    setTriggerType(r.trigger_type);
    setThreshold(r.threshold || 0);
    setDurationSec(r.duration_sec || 0);
    setAction(r.action);
    setScriptId(r.script_id || scripts[0]?.id || '');
    setArgs(r.args || '');
    setExecMode(r.exec_mode);
    setConfirmAutoMutating(r.risk_level === 'mutating' && r.exec_mode === 'auto');
    setCooldownMin(r.cooldown_min || 30);
    setMaxDailyRuns(r.max_daily_runs || 3);
    setServerIds(r.server_ids || []);
    setEnabled(r.enabled);
    setNotify(r.notify);
    setModalOpen(true);
  };

  const handleActionChange = (nextAction: HealActionType) => {
    setAction(nextAction);
    if (ACTION_META[nextAction].mutating) {
      setExecMode('confirm');
      setConfirmAutoMutating(false);
    } else if (execMode === 'confirm' && !editing) {
      setExecMode('auto');
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const isMutating = ACTION_META[action].mutating;
    if (isMutating && execMode === 'auto' && !confirmAutoMutating) {
      onNotify('高危变更动作切为全自动执行前，请先勾选风险确认', true);
      return;
    }

    setSaving(true);
    try {
      const payload: Partial<HealRule> = {
        name,
        description,
        enabled,
        trigger_type: triggerType,
        threshold: TRIGGER_LABELS[triggerType].hasThreshold ? threshold : 0,
        duration_sec: durationSec,
        server_ids: serverIds,
        country_codes: [],
        action,
        script_id: action === 'run_script' ? scriptId : '',
        args: action === 'run_script' ? args : '',
        exec_mode: execMode,
        cooldown_min: cooldownMin,
        max_daily_runs: maxDailyRuns,
        notify,
      };
      if (editing) {
        await updateHealRule(editing.id, payload);
        onNotify('自动处理规则已更新');
      } else {
        await createHealRule(payload);
        onNotify('自动处理规则已创建');
      }
      setModalOpen(false);
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '保存自动处理规则失败', true);
    } finally {
      setSaving(false);
    }
  };

  const handleApprove = async (run: HealRun) => {
    setBusyRunId(run.id);
    try {
      const res = await approveHealRun(run.id);
      onNotify(
        res.status === 'success' ? `已批准并成功执行：${res.output || run.rule_name}` : `执行失败：${res.error}`,
        res.status !== 'success'
      );
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '审批执行失败', true);
    } finally {
      setBusyRunId(null);
    }
  };

  const handleReject = async (run: HealRun) => {
    setBusyRunId(run.id);
    try {
      await rejectHealRun(run.id);
      onNotify(`已拒绝“${run.server_name}”的待确认变更`);
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '拒绝失败', true);
    } finally {
      setBusyRunId(null);
    }
  };

  const handleRunTest = async () => {
    if (!testModalRule || !testServerId) return;
    setTesting(true);
    try {
      const res = await testHealRule(testModalRule.id, testServerId, testDryRun);
      onNotify(`测试结果 [${res.status}]：${res.output || res.error || '完成'}`, res.status === 'failed');
      setTestModalRule(null);
      await onRefresh();
    } catch (err: any) {
      onNotify(err?.message || '测试规则失败', true);
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Pending Approvals Banner */}
      {pendingRuns.length > 0 && (
        <div className="glass-panel p-4 border-warn/40 bg-warn/5 space-y-3">
          <div className="flex items-center space-x-2">
            <ShieldAlert size={16} className="text-warn" />
            <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
              待确认队列 ({pendingRuns.length})
            </h3>
            <span className="text-2xs text-slate-500 dark:text-slate-400">
              以下变更操作已触发，需人工确认后才会实际修改配置或服务状态
            </span>
          </div>

          <div className="space-y-2">
            {pendingRuns.map((run) => (
              <div
                key={run.id}
                className="flex flex-wrap items-center justify-between gap-3 p-3 rounded-lg bg-white/70 dark:bg-white/[0.05] border border-warn/25"
              >
                <div className="space-y-0.5 min-w-0">
                  <div className="flex items-center space-x-2 text-xs">
                    <span className="font-semibold text-slate-900 dark:text-white">{run.rule_name}</span>
                    <span className="px-1.5 py-0.5 rounded bg-slate-200/70 dark:bg-white/10 text-2xs font-medium">
                      {run.server_name}
                    </span>
                    <span className="text-2xs text-warn font-medium">
                      动作: {ACTION_META[run.action as HealActionType]?.label || run.action}
                    </span>
                  </div>
                  <p className="text-2xs text-slate-600 dark:text-slate-300">
                    触发原因：{run.trigger_reason} · {formatRelativeTime(run.created_at)}
                  </p>
                </div>
                <div className="flex items-center space-x-2 shrink-0">
                  <button
                    type="button"
                    disabled={busyRunId === run.id}
                    onClick={() => handleReject(run)}
                    className="glass-btn px-3 py-1.5 text-xs text-slate-600 dark:text-slate-300 flex items-center space-x-1 cursor-pointer"
                  >
                    <XCircle size={13} />
                    <span>拒绝</span>
                  </button>
                  <button
                    type="button"
                    disabled={busyRunId === run.id}
                    onClick={() => handleApprove(run)}
                    className="px-3 py-1.5 rounded-lg bg-warn hover:bg-warn/90 text-white text-xs font-semibold flex items-center space-x-1 cursor-pointer"
                  >
                    {busyRunId === run.id ? (
                      <Loader2 size={13} className="animate-spin" />
                    ) : (
                      <CheckCircle2 size={13} />
                    )}
                    <span>批准并执行</span>
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Rules Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold text-slate-900 dark:text-white">自动处理规则</h3>
          <p className="text-2xs text-slate-500 dark:text-slate-400">
            执行策略：只读检查自动执行，修改配置需人工确认，支持演练模式与每日次数上限
          </p>
        </div>
        <button
          type="button"
          onClick={openCreate}
          className="px-3 py-1.5 rounded-full bg-accent hover:bg-accent/90 text-white text-xs font-semibold flex items-center space-x-1.5 cursor-pointer"
        >
          <Plus size={14} />
          <span>新建规则</span>
        </button>
      </div>

      {/* Rules Grid */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        {rules.map((r) => {
          const trig = TRIGGER_LABELS[r.trigger_type];
          const act = ACTION_META[r.action];
          const isMutating = r.risk_level === 'mutating';
          return (
            <div key={r.id} className="glass-panel p-4 space-y-2.5">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className={`w-2 h-2 rounded-full ${r.enabled ? 'bg-ok' : 'bg-slate-400'}`} />
                    <h4 className="text-sm font-semibold text-slate-900 dark:text-white">{r.name}</h4>
                    <span
                      className={`px-1.5 py-0.5 rounded text-2xs flex items-center space-x-1 ${
                        isMutating ? 'bg-warn/15 text-warn' : 'bg-ok/15 text-ok'
                      }`}
                    >
                      {isMutating ? <ShieldAlert size={10} /> : <ShieldCheck size={10} />}
                      <span>{isMutating ? '变更级' : '安全级'}</span>
                    </span>
                    <span className="px-1.5 py-0.5 rounded bg-accent/10 text-accent text-2xs">
                      {EXEC_MODE_LABELS[r.exec_mode] || r.exec_mode}
                    </span>
                  </div>
                  {r.description && (
                    <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">{r.description}</p>
                  )}
                </div>

                <div className="flex items-center space-x-1 shrink-0">
                  <button
                    type="button"
                    onClick={() => {
                      setTestModalRule(r);
                      setTestServerId(servers[0]?.server.id || '');
                      setTestDryRun(true);
                    }}
                    className="glass-btn p-1.5 text-accent cursor-pointer"
                    title="演练 / 测试触发"
                  >
                    <FlaskConical size={13} />
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      await updateHealRule(r.id, { ...r, enabled: !r.enabled });
                      await onRefresh();
                    }}
                    className={`glass-btn p-1.5 cursor-pointer ${r.enabled ? 'text-ok' : 'text-slate-400'}`}
                    title={r.enabled ? '点击禁用' : '点击启用'}
                  >
                    <Power size={13} />
                  </button>
                  <button
                    type="button"
                    onClick={() => openEdit(r)}
                    className="glass-btn p-1.5 text-slate-600 dark:text-slate-300 cursor-pointer"
                    title="编辑"
                  >
                    <Edit2 size={13} />
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const confirmed = await confirmAction({
                        title: '删除自动处理规则',
                        message: `删除规则“${r.name}”后无法恢复。`,
                        confirmLabel: '删除',
                        destructive: true,
                      });
                      if (!confirmed) return;
                      await deleteHealRule(r.id);
                      onNotify('规则已删除');
                      await onRefresh();
                    }}
                    className="glass-btn p-1.5 text-rose-500 cursor-pointer"
                    title="删除"
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>

              <div className="flex flex-wrap gap-1.5 text-2xs text-slate-600 dark:text-slate-300">
                <span className="glass-chip px-2 py-0.5">
                  触发: {trig?.label || r.trigger_type}
                  {trig?.hasThreshold ? ` >= ${r.threshold}${trig.unit}` : ''}
                  {r.duration_sec > 0 ? ` (持续 ${r.duration_sec}s)` : ''}
                </span>
                <span className="glass-chip px-2 py-0.5">动作: {act?.label || r.action}</span>
                <span className="glass-chip px-2 py-0.5">
                  冷却 {r.cooldown_min}m · 日限 {r.max_daily_runs} 次
                </span>
              </div>

              <div className="pt-2 border-t border-slate-200/60 dark:border-slate-800/80 flex items-center justify-between text-2xs text-slate-400">
                <span>范围: {r.server_ids?.length ? `${r.server_ids.length} 台指定主机` : '全部主机'}</span>
                <span>最近触发: {r.last_fired_at ? formatRelativeTime(r.last_fired_at) : '从未'}</span>
              </div>
            </div>
          );
        })}
      </div>

      {/* Create/Edit Rule Modal */}
      {modalOpen && (
        <div
          {...backdropProps}
          className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4 overflow-y-auto"
        >
          <div className="glass-modal w-full max-w-lg p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-base font-semibold text-slate-900 dark:text-white">
                {editing ? '编辑规则' : '新建规则'}
              </h3>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="p-1 text-slate-400 hover:text-slate-600 cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>

            <form onSubmit={handleSave} className="space-y-3 text-xs">
              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">规则名称</label>
                <input
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="glass-input w-full px-3 py-1.5"
                />
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">触发事件</label>
                  <select
                    value={triggerType}
                    onChange={(e) => setTriggerType(e.target.value as HealTriggerType)}
                    className="glass-input w-full px-2.5 py-1.5"
                  >
                    {Object.entries(TRIGGER_LABELS).map(([k, v]) => (
                      <option key={k} value={k}>
                        {v.label}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                      阈值 {TRIGGER_LABELS[triggerType].unit ? `(${TRIGGER_LABELS[triggerType].unit})` : ''}
                    </label>
                    <input
                      type="number"
                      step="0.1"
                      disabled={!TRIGGER_LABELS[triggerType].hasThreshold}
                      value={threshold}
                      onChange={(e) => setThreshold(Number(e.target.value) || 0)}
                      className="glass-input w-full px-2 py-1.5 font-mono disabled:opacity-40"
                    />
                  </div>
                  <div>
                    <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                      持续时间(秒)
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={durationSec}
                      onChange={(e) => setDurationSec(Number(e.target.value) || 0)}
                      className="glass-input w-full px-2 py-1.5 font-mono"
                    />
                  </div>
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">执行动作</label>
                  <select
                    value={action}
                    onChange={(e) => handleActionChange(e.target.value as HealActionType)}
                    className="glass-input w-full px-2.5 py-1.5"
                  >
                    {Object.entries(ACTION_META).map(([k, meta]) => (
                      <option key={k} value={k}>
                        {meta.label} {meta.mutating ? '[变更级]' : '[安全级]'}
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">执行模式</label>
                  <select
                    value={execMode}
                    onChange={(e) => setExecMode(e.target.value as HealExecMode)}
                    className="glass-input w-full px-2.5 py-1.5"
                  >
                    <option value="auto">全自动执行</option>
                    <option value="confirm">触发后人工审批</option>
                    <option value="dry_run">仅演练 (Dry-Run)</option>
                  </select>
                </div>
              </div>

              {ACTION_META[action].mutating && execMode === 'auto' && (
                <div className="p-2.5 rounded-lg bg-warn/10 border border-warn/30 text-2xs text-warn space-y-1.5">
                  <div className="flex items-center space-x-1.5 font-semibold">
                    <AlertTriangle size={13} />
                    <span>安全提示：当前动作为变更级操作，建议保留「触发后人工审批」</span>
                  </div>
                  <label className="flex items-center space-x-1.5 cursor-pointer text-slate-700 dark:text-slate-200">
                    <input
                      type="checkbox"
                      checked={confirmAutoMutating}
                      onChange={(e) => setConfirmAutoMutating(e.target.checked)}
                    />
                    <span>我已知晓风险，确认允许该规则全自动执行</span>
                  </label>
                </div>
              )}

              {action === 'run_script' && (
                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">脚本</label>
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
                    <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">参数</label>
                    <input
                      value={args}
                      onChange={(e) => setArgs(e.target.value)}
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                </div>
              )}

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    冷却时间 (分钟)
                  </label>
                  <input
                    type="number"
                    min={1}
                    value={cooldownMin}
                    onChange={(e) => setCooldownMin(Number(e.target.value) || 30)}
                    className="glass-input w-full px-2.5 py-1.5 font-mono"
                  />
                </div>
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    单机单日上限 (熔断)
                  </label>
                  <input
                    type="number"
                    min={1}
                    value={maxDailyRuns}
                    onChange={(e) => setMaxDailyRuns(Number(e.target.value) || 3)}
                    className="glass-input w-full px-2.5 py-1.5 font-mono"
                  />
                </div>
              </div>

              <div className="flex items-center space-x-4">
                <label className="flex items-center space-x-1.5 cursor-pointer">
                  <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
                  <span>启用规则</span>
                </label>
                <label className="flex items-center space-x-1.5 cursor-pointer">
                  <input type="checkbox" checked={notify} onChange={(e) => setNotify(e.target.checked)} />
                  <span>触发与执行时推送通知</span>
                </label>
              </div>

              <div className="flex justify-end space-x-2 pt-3 border-t border-slate-200/70 dark:border-slate-800">
                <button
                  type="button"
                  onClick={() => setModalOpen(false)}
                  className="glass-btn px-3 py-1.5 cursor-pointer"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/90 text-white font-semibold cursor-pointer disabled:opacity-50"
                >
                  {saving ? '保存中...' : '保存规则'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Test Rule Modal */}
      {testModalRule && (
        <div className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4">
          <div className="glass-modal w-full max-w-md p-5 space-y-3 text-xs">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                演练测试 · {testModalRule.name}
              </h3>
              <button
                type="button"
                onClick={() => setTestModalRule(null)}
                className="p-1 text-slate-400 cursor-pointer"
              >
                <X size={15} />
              </button>
            </div>
            <div>
              <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">选择目标主机</label>
              <select
                value={testServerId}
                onChange={(e) => setTestServerId(e.target.value)}
                className="glass-input w-full px-2.5 py-1.5"
              >
                {servers.map((s) => (
                  <option key={s.server.id} value={s.server.id}>
                    {s.server.name} ({s.server.host})
                  </option>
                ))}
              </select>
            </div>
            <label className="flex items-center space-x-2 cursor-pointer">
              <input type="checkbox" checked={testDryRun} onChange={(e) => setTestDryRun(e.target.checked)} />
              <span>仅演练 Dry-Run（记录审计日志与通知，不真实改动目标主机）</span>
            </label>
            <div className="flex justify-end space-x-2 pt-2">
              <button type="button" onClick={() => setTestModalRule(null)} className="glass-btn px-3 py-1.5 cursor-pointer">
                取消
              </button>
              <button
                type="button"
                disabled={testing || !testServerId}
                onClick={handleRunTest}
                className="px-4 py-1.5 rounded-lg bg-accent text-white font-semibold cursor-pointer disabled:opacity-50"
              >
                {testing ? '执行中...' : '开始测试'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
