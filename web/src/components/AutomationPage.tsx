import React, { useCallback, useEffect, useState } from 'react';
import {
  Zap,
  Clock,
  ShieldCheck,
  History,
  Layers,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
} from 'lucide-react';
import {
  AutomationSummary,
  HealRule,
  HealRun,
  OpsCronTask,
  ServerWithStats,
  ShellScript,
} from '../types';
import {
  getAutomationSummary,
  listCronTasks,
  listHealRules,
  listHealRuns,
  listScripts,
} from '../utils/api';
import { formatRelativeTime } from '../utils/format';
import { FleetOpsTab } from './automation/FleetOpsTab';
import { CronTasksTab } from './automation/CronTasksTab';
import { HealRulesTab } from './automation/HealRulesTab';

export type AutomationSubTab = 'fleet' | 'cron' | 'heal' | 'audit';

interface AutomationPageProps {
  servers: ServerWithStats[];
  onPendingCountChange?: (count: number) => void;
}

export const AutomationPage: React.FC<AutomationPageProps> = ({ servers, onPendingCountChange }) => {
  const [activeTab, setActiveTab] = useState<AutomationSubTab>('fleet');
  const [summary, setSummary] = useState<AutomationSummary | null>(null);
  const [scripts, setScripts] = useState<ShellScript[]>([]);
  const [cronTasks, setCronTasks] = useState<OpsCronTask[]>([]);
  const [healRules, setHealRules] = useState<HealRule[]>([]);
  const [healRuns, setHealRuns] = useState<HealRun[]>([]);
  const [auditFilter, setAuditFilter] = useState<string>('all');
  const [loading, setLoading] = useState(false);
  const [toast, setToast] = useState<{ text: string; isError?: boolean } | null>(null);

  const notify = useCallback((text: string, isError = false) => {
    setToast({ text, isError });
    window.setTimeout(() => {
      setToast((prev) => (prev?.text === text ? null : prev));
    }, 4500);
  }, []);

  const refreshAll = useCallback(async () => {
    setLoading(true);
    try {
      const [sum, sc, crons, rules, runs] = await Promise.all([
        getAutomationSummary(),
        listScripts(),
        listCronTasks(),
        listHealRules(),
        listHealRuns({ limit: 100 }),
      ]);
      setSummary(sum);
      setScripts(sc);
      setCronTasks(crons);
      setHealRules(rules);
      setHealRuns(runs);
      onPendingCountChange?.(sum.pending_approvals || 0);
    } catch (err: any) {
      notify(err?.message || '加载运维自动化数据失败', true);
    } finally {
      setLoading(false);
    }
  }, [notify, onPendingCountChange]);

  useEffect(() => {
    refreshAll();
  }, [refreshAll]);

  const pendingRuns = healRuns.filter((r) => r.status === 'pending_approval');
  const filteredAuditRuns =
    auditFilter === 'all' ? healRuns : healRuns.filter((r) => r.status === auditFilter);

  return (
    <div className="space-y-4">
      {toast && (
        <div
          className={`fixed bottom-5 right-5 z-50 px-4 py-2.5 rounded-xl border text-xs font-medium shadow-lg backdrop-blur-md flex items-center space-x-2 ${
            toast.isError
              ? 'bg-rose-500/15 border-rose-500/35 text-rose-600 dark:text-rose-300'
              : 'bg-ok/15 border-ok/35 text-ok'
          }`}
        >
          {toast.isError ? <AlertTriangle size={14} /> : <CheckCircle2 size={14} />}
          <span>{toast.text}</span>
        </div>
      )}

      {/* Top Overview Cards */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <button
          type="button"
          onClick={() => setActiveTab('heal')}
          className="glass-panel p-3.5 text-left cursor-pointer hover:border-accent/40 transition"
        >
          <div className="text-2xs text-slate-500 dark:text-slate-400">待审批自愈任务</div>
          <div className="mt-1 flex items-baseline justify-between">
            <span
              className={`text-xl font-bold font-mono tabular-nums ${
                (summary?.pending_approvals || 0) > 0 ? 'text-warn' : 'text-slate-900 dark:text-white'
              }`}
            >
              {summary?.pending_approvals ?? 0}
            </span>
            <span className="text-2xs text-slate-400">点击处理</span>
          </div>
        </button>

        <div className="glass-panel p-3.5">
          <div className="text-2xs text-slate-500 dark:text-slate-400">启用自愈规则</div>
          <div className="mt-1 flex items-baseline justify-between">
            <span className="text-xl font-bold font-mono tabular-nums text-slate-900 dark:text-white">
              {summary?.enabled_rules ?? 0}
              <span className="text-xs font-normal text-slate-400"> / {summary?.total_rules ?? 0}</span>
            </span>
            <span className="text-2xs text-ok">分级护栏</span>
          </div>
        </div>

        <div className="glass-panel p-3.5">
          <div className="text-2xs text-slate-500 dark:text-slate-400">活跃定时任务</div>
          <div className="mt-1 flex items-baseline justify-between">
            <span className="text-xl font-bold font-mono tabular-nums text-slate-900 dark:text-white">
              {summary?.enabled_cron_tasks ?? 0}
              <span className="text-xs font-normal text-slate-400"> / {summary?.total_cron_tasks ?? 0}</span>
            </span>
            <span className="text-2xs text-accent">Cron 调度</span>
          </div>
        </div>

        <div className="glass-panel p-3.5">
          <div className="text-2xs text-slate-500 dark:text-slate-400">今日自愈触发</div>
          <div className="mt-1 flex items-baseline justify-between">
            <span className="text-xl font-bold font-mono tabular-nums text-slate-900 dark:text-white">
              {summary?.today_heal_runs ?? 0}
            </span>
            <span className="text-2xs text-slate-400">
              成功 {summary?.today_heal_success ?? 0} · 失败 {summary?.today_heal_failed ?? 0}
            </span>
          </div>
        </div>
      </div>

      {/* Sub-navigation Tabs */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center space-x-1 glass-chip p-1">
          <button
            type="button"
            onClick={() => setActiveTab('fleet')}
            className={`px-3 py-1.5 rounded-md text-xs font-medium flex items-center space-x-1.5 cursor-pointer transition ${
              activeTab === 'fleet'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Layers size={13} className={activeTab === 'fleet' ? 'text-accent' : ''} />
            <span>批量编排</span>
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('cron')}
            className={`px-3 py-1.5 rounded-md text-xs font-medium flex items-center space-x-1.5 cursor-pointer transition ${
              activeTab === 'cron'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Clock size={13} className={activeTab === 'cron' ? 'text-accent' : ''} />
            <span>定时任务</span>
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('heal')}
            className={`px-3 py-1.5 rounded-md text-xs font-medium flex items-center space-x-1.5 cursor-pointer transition ${
              activeTab === 'heal'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <ShieldCheck size={13} className={activeTab === 'heal' ? 'text-accent' : ''} />
            <span>自愈规则</span>
            {pendingRuns.length > 0 && (
              <span className="px-1.5 py-0.2 rounded-full bg-warn text-white text-2xs font-bold">
                {pendingRuns.length}
              </span>
            )}
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('audit')}
            className={`px-3 py-1.5 rounded-md text-xs font-medium flex items-center space-x-1.5 cursor-pointer transition ${
              activeTab === 'audit'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <History size={13} className={activeTab === 'audit' ? 'text-accent' : ''} />
            <span>执行审计</span>
          </button>
        </div>

        <button
          type="button"
          onClick={refreshAll}
          className="glass-btn px-3 py-1.5 text-xs flex items-center space-x-1.5 cursor-pointer"
        >
          <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
          <span>刷新状态</span>
        </button>
      </div>

      {/* Tab Content */}
      {activeTab === 'fleet' && <FleetOpsTab servers={servers} scripts={scripts} onNotify={notify} />}

      {activeTab === 'cron' && (
        <CronTasksTab
          tasks={cronTasks}
          servers={servers}
          scripts={scripts}
          onRefresh={refreshAll}
          onNotify={notify}
        />
      )}

      {activeTab === 'heal' && (
        <HealRulesTab
          rules={healRules}
          pendingRuns={pendingRuns}
          servers={servers}
          scripts={scripts}
          onRefresh={refreshAll}
          onNotify={notify}
        />
      )}

      {activeTab === 'audit' && (
        <div className="glass-panel p-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center space-x-2">
              <Zap size={15} className="text-accent" />
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">自愈触发与审批审计日志</h3>
            </div>
            <select
              value={auditFilter}
              onChange={(e) => setAuditFilter(e.target.value)}
              className="glass-input px-2.5 py-1 text-xs"
            >
              <option value="all">全部状态</option>
              <option value="pending_approval">待审批</option>
              <option value="success">成功</option>
              <option value="failed">失败</option>
              <option value="dry_run">演练 (Dry-Run)</option>
              <option value="rejected">已拒绝</option>
            </select>
          </div>

          {filteredAuditRuns.length === 0 ? (
            <div className="py-10 text-center text-xs text-slate-400">暂无符合条件的自愈审计记录</div>
          ) : (
            <div className="space-y-2">
              {filteredAuditRuns.map((run) => (
                <div
                  key={run.id}
                  className="p-3 rounded-lg bg-white/45 dark:bg-white/[0.03] border border-slate-200/70 dark:border-slate-800 space-y-1.5 text-xs"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`px-2 py-0.5 rounded-full text-2xs font-medium ${
                          run.status === 'success'
                            ? 'bg-ok/15 text-ok'
                            : run.status === 'pending_approval'
                            ? 'bg-warn/15 text-warn'
                            : run.status === 'dry_run'
                            ? 'bg-accent/15 text-accent'
                            : run.status === 'rejected'
                            ? 'bg-slate-500/15 text-slate-500'
                            : 'bg-rose-500/15 text-rose-500'
                        }`}
                      >
                        {run.status}
                      </span>
                      <span className="font-semibold text-slate-900 dark:text-white">{run.rule_name}</span>
                      <span className="text-2xs text-slate-500">节点: {run.server_name}</span>
                      <span className="text-2xs font-mono text-slate-400">{run.action}</span>
                    </div>
                    <span className="text-2xs text-slate-400">
                      {formatRelativeTime(run.created_at)}
                      {run.duration_ms > 0 ? ` · ${run.duration_ms}ms` : ''}
                    </span>
                  </div>
                  <div className="text-2xs text-slate-600 dark:text-slate-300">触发原因：{run.trigger_reason}</div>
                  {(run.output || run.error) && (
                    <pre className="p-2 rounded bg-slate-950/90 text-emerald-300/90 font-mono text-2xs whitespace-pre-wrap break-all max-h-36 overflow-auto">
                      {run.output || run.error}
                    </pre>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
