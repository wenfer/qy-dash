import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  X,
  Play,
  Square,
  ExternalLink,
  Copy,
  Check,
  Download,
  ChevronDown,
  ChevronUp,
  Loader2,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Ban,
  Cpu,
  History,
  Terminal,
} from 'lucide-react';
import { ServerWithStats, NQTestOptions, NQTestResult } from '../types';
import {
  getServerNQTestStatus,
  startServerNQTestStream,
  attachServerNQTestStream,
  cancelServerNQTest,
} from '../utils/api';
import { flagOf } from '../utils/geo';
import { getServerIPs } from '../utils/format';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface NQTestModalProps {
  isOpen: boolean;
  onClose: () => void;
  serverItem: ServerWithStats | null;
}

type StageKey = 'sandbox' | 'hardware' | 'ip' | 'net' | 'backroute' | 'report';

interface StageDef {
  key: StageKey;
  label: string;
}

const DEFAULT_OPTIONS: NQTestOptions = {
  hardware_mode: 'y',
  ip_quality_mode: 'y',
  net_quality_mode: 'y',
  backroute_mode: 'y',
  ip_version: '',
  language: 'cn',
};

const STATUS_META: Record<
  NQTestResult['status'],
  { label: string; badgeClass: string; Icon: React.ComponentType<{ size?: number; className?: string }> }
> = {
  completed: {
    label: '已完成',
    badgeClass: 'text-ok',
    Icon: CheckCircle2,
  },
  running: {
    label: '测评中',
    badgeClass: 'text-accent',
    Icon: Loader2,
  },
  cancelled: {
    label: '已取消',
    badgeClass: 'text-warn',
    Icon: Ban,
  },
  failed: {
    label: '失败',
    badgeClass: 'text-bad',
    Icon: XCircle,
  },
};

function buildStageSteps(opts: NQTestOptions): StageDef[] {
  const steps: StageDef[] = [{ key: 'sandbox', label: '准备沙箱' }];
  if (opts.hardware_mode !== 'n') steps.push({ key: 'hardware', label: '硬件测评' });
  if (opts.ip_quality_mode !== 'n') steps.push({ key: 'ip', label: 'IP 质量' });
  if (opts.net_quality_mode !== 'n') steps.push({ key: 'net', label: '网络测速' });
  if (opts.backroute_mode !== 'n') steps.push({ key: 'backroute', label: '回程路由' });
  steps.push({ key: 'report', label: '生成报告' });
  return steps;
}

function stageKeyFromLabel(stage: string, status?: string): StageKey {
  if (status === 'completed') return 'report';
  if (!stage) return 'sandbox';
  if (stage.includes('报告') || stage.includes('清理沙箱')) return 'report';
  if (stage.includes('回程')) return 'backroute';
  if (stage.includes('网络质量')) return 'net';
  if (stage.includes('IP 质量')) return 'ip';
  if (stage.includes('硬件')) return 'hardware';
  return 'sandbox';
}

function formatDuration(ms: number): string {
  const totalSec = Math.max(0, Math.floor(ms / 1000));
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  return m > 0 ? `${m}分${s.toString().padStart(2, '0')}秒` : `${s}秒`;
}

function detectActivePreset(opts: NQTestOptions): 'full' | 'fast' | 'net' | 'custom' {
  if (
    opts.hardware_mode === 'y' &&
    opts.ip_quality_mode === 'y' &&
    opts.net_quality_mode === 'y' &&
    opts.backroute_mode === 'y'
  ) {
    return 'full';
  }
  if (
    opts.hardware_mode === 'f' &&
    opts.ip_quality_mode === 'y' &&
    opts.net_quality_mode === 'l' &&
    opts.backroute_mode === 'y'
  ) {
    return 'fast';
  }
  if (
    opts.hardware_mode === 'n' &&
    opts.ip_quality_mode === 'y' &&
    opts.net_quality_mode === 'y' &&
    opts.backroute_mode === 'y'
  ) {
    return 'net';
  }
  return 'custom';
}

export const NQTestModal: React.FC<NQTestModalProps> = ({ isOpen, onClose, serverItem }) => {
  const [options, setOptions] = useState<NQTestOptions>(DEFAULT_OPTIONS);
  const [showAdvanced, setShowAdvanced] = useState(false);

  const [loadingInit, setLoadingInit] = useState(false);
  const [running, setRunning] = useState(false);
  const [confirmStop, setConfirmStop] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [stage, setStage] = useState('');
  const [liveOutput, setLiveOutput] = useState('');
  const [reportUrl, setReportUrl] = useState('');
  const [activeResult, setActiveResult] = useState<NQTestResult | null>(null);
  const [history, setHistory] = useState<NQTestResult[]>([]);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [elapsedMs, setElapsedMs] = useState(0);
  const [followOutput, setFollowOutput] = useState(true);
  const [wrapLines, setWrapLines] = useState(false);
  const [copiedType, setCopiedType] = useState<'url' | 'md' | 'log' | null>(null);

  const abortRef = useRef<AbortController | null>(null);
  const preRef = useRef<HTMLPreElement | null>(null);
  const activeServerRef = useRef<string | null>(null);

  const handleClose = useCallback(() => {
    abortRef.current?.abort();
    setConfirmStop(false);
    onClose();
  }, [onClose]);

  const backdropProps = useModalBackdrop(handleClose);

  useEffect(() => {
    if (!isOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        handleClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [isOpen, handleClose]);

  useEffect(() => {
    if (!isOpen || !serverItem) {
      abortRef.current?.abort();
      abortRef.current = null;
      activeServerRef.current = null;
      return;
    }

    const sid = serverItem.server.id;
    if (activeServerRef.current === sid) return;
    activeServerRef.current = sid;

    setErrorMsg(null);
    setLiveOutput('');
    setReportUrl('');
    setStage('');
    setActiveResult(null);
    setRunning(false);
    setConfirmStop(false);
    setCancelling(false);
    setFollowOutput(true);
    setLoadingInit(true);

    const ac = new AbortController();
    abortRef.current = ac;

    getServerNQTestStatus(sid)
      .then((res) => {
        if (activeServerRef.current !== sid) return;
        setHistory(res.history || []);

        if (res.running && res.current) {
          setRunning(true);
          setActiveResult(res.current);
          setStage(res.current.stage || '正在运行测评');
          setReportUrl(res.current.report_url || '');
          if (res.current.raw_output) {
            setLiveOutput(res.current.raw_output);
          }
          attachServerNQTestStream(
            sid,
            {
              onMeta: (meta) => {
                setActiveResult(meta);
                setStage(meta.stage || '正在运行测评');
                if (meta.report_url) setReportUrl(meta.report_url);
              },
              onStage: (s) => setStage(s),
              onReportUrl: (u) => setReportUrl(u),
              onOutput: (chunk) => setLiveOutput((prev) => prev + chunk),
              onDone: (finalRec) => {
                setRunning(false);
                setConfirmStop(false);
                setCancelling(false);
                setActiveResult(finalRec);
                setStage(finalRec.stage);
                if (finalRec.report_url) setReportUrl(finalRec.report_url);
                if (finalRec.error && finalRec.status !== 'completed') {
                  setErrorMsg(finalRec.error);
                }
                getServerNQTestStatus(sid).then((r) => setHistory(r.history || [])).catch(() => {});
              },
            },
            ac.signal
          ).catch((err) => {
            if (err?.name !== 'AbortError') {
              setRunning(false);
              setErrorMsg(err?.message || '连接实时输出流失败');
            }
          });
        } else if (res.latest) {
          setActiveResult(res.latest);
          setLiveOutput(res.latest.raw_output || '');
          setReportUrl(res.latest.report_url || '');
          setStage(res.latest.stage || '');
          if (res.latest.error && res.latest.status === 'failed') {
            setErrorMsg(res.latest.error);
          }
        }
      })
      .catch((err) => {
        if (activeServerRef.current === sid) {
          setErrorMsg(err?.message || '加载 NodeQuality 历史记录失败');
        }
      })
      .finally(() => {
        if (activeServerRef.current === sid) {
          setLoadingInit(false);
        }
      });

    return () => {
      ac.abort();
    };
  }, [isOpen, serverItem]);

  useEffect(() => {
    if (!running) return;
    const baseTime = activeResult?.started_at ? new Date(activeResult.started_at).getTime() : Date.now();
    const update = () => setElapsedMs(Math.max(0, Date.now() - baseTime));
    update();
    const timer = window.setInterval(update, 1000);
    return () => window.clearInterval(timer);
  }, [running, activeResult?.started_at]);

  useEffect(() => {
    if (!followOutput || !preRef.current) return;
    preRef.current.scrollTop = preRef.current.scrollHeight;
  }, [liveOutput, followOutput]);

  const stageSteps = useMemo(
    () => buildStageSteps(activeResult?.options ?? options),
    [activeResult?.options, options]
  );

  const activeStepIdx = useMemo(() => {
    const key = stageKeyFromLabel(stage, activeResult?.status);
    const idx = stageSteps.findIndex((s) => s.key === key);
    return idx >= 0 ? idx : 0;
  }, [stage, activeResult?.status, stageSteps]);

  const activePreset = useMemo(() => detectActivePreset(options), [options]);

  if (!isOpen || !serverItem) return null;

  const srv = serverItem.server;
  const ips = getServerIPs(srv);
  const displayIP = ips.ipv4 || ips.ipv6 || srv.host;

  const applyPreset = (preset: 'full' | 'fast' | 'net') => {
    if (preset === 'full') {
      setOptions({ ...options, hardware_mode: 'y', ip_quality_mode: 'y', net_quality_mode: 'y', backroute_mode: 'y' });
    } else if (preset === 'fast') {
      setOptions({ ...options, hardware_mode: 'f', ip_quality_mode: 'y', net_quality_mode: 'l', backroute_mode: 'y' });
    } else {
      setOptions({ ...options, hardware_mode: 'n', ip_quality_mode: 'y', net_quality_mode: 'y', backroute_mode: 'y' });
    }
  };

  const handleStart = async () => {
    if (running || !srv.id) return;
    abortRef.current?.abort();
    const ac = new AbortController();
    abortRef.current = ac;

    setRunning(true);
    setConfirmStop(false);
    setCancelling(false);
    setErrorMsg(null);
    setLiveOutput('');
    setReportUrl('');
    setStage('正在启动测评脚本');
    setActiveResult(null);
    setFollowOutput(true);

    try {
      const finalRec = await startServerNQTestStream(
        srv.id,
        options,
        {
          onMeta: (meta) => {
            setActiveResult(meta);
            setStage(meta.stage || '正在启动测评脚本');
          },
          onStage: (s) => setStage(s),
          onReportUrl: (u) => setReportUrl(u),
          onOutput: (chunk) => setLiveOutput((prev) => prev + chunk),
          onDone: (rec) => {
            setActiveResult(rec);
            setStage(rec.stage);
            if (rec.report_url) setReportUrl(rec.report_url);
            if (rec.error && rec.status === 'failed') {
              setErrorMsg(rec.error);
            }
          },
        },
        ac.signal
      );
      setActiveResult(finalRec);
      const latestStatus = await getServerNQTestStatus(srv.id).catch(() => null);
      if (latestStatus?.history) setHistory(latestStatus.history);
    } catch (err: any) {
      if (err?.name !== 'AbortError') {
        setErrorMsg(err?.message || 'NodeQuality 测评执行失败');
      }
    } finally {
      setRunning(false);
      setConfirmStop(false);
      setCancelling(false);
    }
  };

  const handleConfirmCancel = async () => {
    if (!running || cancelling) return;
    setCancelling(true);
    setConfirmStop(false);
    try {
      await cancelServerNQTest(srv.id);
    } catch (err: any) {
      setErrorMsg(err?.message || '发送停止指令失败');
      setCancelling(false);
    }
  };

  const handleCopy = async (text: string, type: 'url' | 'md' | 'log') => {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      setCopiedType(type);
      window.setTimeout(() => setCopiedType(null), 2000);
    } catch {
      // ignore clipboard errors
    }
  };

  const handleDownloadLog = () => {
    const content = liveOutput || activeResult?.raw_output || '';
    if (!content) return;
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `nodequality-${srv.name || srv.id}-${new Date().toISOString().slice(0, 10)}.txt`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const selectHistoryItem = (item: NQTestResult) => {
    if (running) return;
    setActiveResult(item);
    setLiveOutput(item.raw_output || '');
    setReportUrl(item.report_url || '');
    setStage(item.stage || '');
    setErrorMsg(item.status === 'failed' ? item.error || '测评未完成' : null);
  };

  const durationText = running
    ? formatDuration(elapsedMs)
    : activeResult?.duration_ms
      ? formatDuration(activeResult.duration_ms)
      : '';

  const currentStatusMeta = activeResult ? STATUS_META[activeResult.status] : STATUS_META.running;
  const stageDisplayText =
    stage ||
    (running ? '正在准备无痕测评环境' : activeResult ? currentStatusMeta.label : '');

  return (
    <div
      className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-3 sm:p-4 overflow-y-auto"
      {...backdropProps}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="nq-modal-title"
        className="relative w-full max-w-4xl glass-modal rounded-xl flex flex-col max-h-[92vh] overflow-hidden my-auto animate-in fade-in zoom-in-95 duration-150 motion-reduce:animate-none"
      >
        {/* Modal Chrome Header */}
        <div className="px-5 py-3.5 border-b glass-chrome flex flex-wrap items-center justify-between gap-3 sticky top-0 z-10">
          <div className="flex items-center space-x-3 min-w-0 pr-2">
            <div className="p-2 rounded-lg glass-section text-slate-700 dark:text-slate-300 shrink-0">
              <Cpu size={18} />
            </div>
            <div className="min-w-0">
              <div className="flex items-center space-x-2">
                <h3 id="nq-modal-title" className="text-base font-semibold text-slate-900 dark:text-slate-100 truncate">
                  NodeQuality 综合体检
                </h3>
                <span className="text-sm" aria-hidden="true">{flagOf(srv.country_code)}</span>
                <span className="text-xs font-medium text-slate-700 dark:text-slate-300 truncate max-w-[160px]">
                  {srv.name}
                </span>
              </div>
              <div className="text-xs text-slate-600 dark:text-slate-400 flex items-center space-x-2 mt-0.5 truncate">
                <span className="font-mono tabular-nums">{displayIP}</span>
                <span aria-hidden="true">·</span>
                <span>BenchOS 无痕沙箱</span>
              </div>
            </div>
          </div>

          <div className="flex items-center space-x-2 shrink-0">
            {durationText && (
              <span className="min-h-8 inline-flex items-center text-xs font-mono tabular-nums px-2.5 rounded-lg bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300">
                {durationText}
              </span>
            )}

            {running ? (
              confirmStop ? (
                <div className="flex items-center space-x-1.5">
                  <button
                    type="button"
                    disabled={cancelling}
                    onClick={handleConfirmCancel}
                    className="min-h-8 px-3 py-1.5 rounded-lg bg-bad hover:opacity-90 text-white text-xs font-medium transition cursor-pointer disabled:opacity-60"
                  >
                    确认停止
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmStop(false)}
                    className="min-h-8 px-2.5 py-1.5 rounded-lg glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer"
                  >
                    继续
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  disabled={cancelling}
                  onClick={() => setConfirmStop(true)}
                  className="min-h-8 px-3 py-1.5 rounded-lg border border-bad/40 bg-bad/10 hover:bg-bad/15 text-bad text-xs font-medium inline-flex items-center space-x-1.5 transition cursor-pointer disabled:opacity-60"
                >
                  {cancelling ? (
                    <Loader2 size={13} className="animate-spin motion-reduce:animate-none" />
                  ) : (
                    <Square size={12} />
                  )}
                  <span>{cancelling ? '正在清理...' : '停止测评'}</span>
                </button>
              )
            ) : (
              <button
                type="button"
                disabled={loadingInit}
                onClick={handleStart}
                className="min-h-8 px-3.5 py-1.5 rounded-lg bg-accent hover:bg-accent/90 text-white text-xs font-medium inline-flex items-center space-x-1.5 transition cursor-pointer disabled:opacity-60"
              >
                <Play size={13} />
                <span>{activeResult ? '重新测评' : '开始测评'}</span>
              </button>
            )}

            <button
              type="button"
              onClick={handleClose}
              aria-label="关闭弹窗"
              className="min-h-8 min-w-8 p-1.5 rounded-lg text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-100 hover:bg-slate-200/60 dark:hover:bg-white/10 inline-flex items-center justify-center transition cursor-pointer"
              title={running ? '关闭窗口（后台测评将继续运行）' : '关闭'}
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* Body */}
        <div className="p-5 space-y-4 overflow-y-auto flex-1">
          {/* Segmented Preset Bar & Disclosure */}
          <div className="glass-section rounded-xl p-3 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div
                role="group"
                aria-label="测评方案预设"
                className="inline-flex items-center p-0.5 rounded-lg bg-slate-200/75 dark:bg-slate-800/90 border border-slate-200/80 dark:border-slate-700/80"
              >
                {[
                  { id: 'full' as const, label: '标准全项' },
                  { id: 'fast' as const, label: '快速省流' },
                  { id: 'net' as const, label: '网络与 IP' },
                ].map((preset) => {
                  const selected = activePreset === preset.id;
                  return (
                    <button
                      key={preset.id}
                      type="button"
                      disabled={running}
                      aria-pressed={selected}
                      onClick={() => applyPreset(preset.id)}
                      className={`min-h-7 sm:min-h-8 px-3 py-1 rounded-md text-xs font-medium transition cursor-pointer disabled:opacity-50 ${
                        selected
                          ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-white shadow-xs'
                          : 'text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
                      }`}
                    >
                      {preset.label}
                    </button>
                  );
                })}
                {activePreset === 'custom' && (
                  <span className="px-2.5 text-xs font-medium text-accent">自定义</span>
                )}
              </div>

              <button
                type="button"
                aria-expanded={showAdvanced}
                onClick={() => setShowAdvanced((v) => !v)}
                className="min-h-8 px-2.5 py-1 rounded-lg text-xs font-medium text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white hover:bg-slate-200/50 dark:hover:bg-white/10 inline-flex items-center space-x-1 transition cursor-pointer"
              >
                <span>参数选项</span>
                {showAdvanced ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
              </button>
            </div>

            {showAdvanced && (
              <div className="pt-3 border-t border-slate-200/80 dark:border-slate-800 grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2.5 text-xs">
                <label className="space-y-1">
                  <span className="text-slate-600 dark:text-slate-400 block font-medium">硬件测评</span>
                  <select
                    disabled={running}
                    value={options.hardware_mode}
                    onChange={(e) => setOptions({ ...options, hardware_mode: e.target.value as NQTestOptions['hardware_mode'] })}
                    className="w-full min-h-8 rounded-lg glass-input px-2.5 py-1 text-slate-800 dark:text-slate-100"
                  >
                    <option value="y">标准</option>
                    <option value="f">快速</option>
                    <option value="v">深度</option>
                    <option value="n">跳过</option>
                  </select>
                </label>

                <label className="space-y-1">
                  <span className="text-slate-600 dark:text-slate-400 block font-medium">IP 质量</span>
                  <select
                    disabled={running}
                    value={options.ip_quality_mode}
                    onChange={(e) => setOptions({ ...options, ip_quality_mode: e.target.value as NQTestOptions['ip_quality_mode'] })}
                    className="w-full min-h-8 rounded-lg glass-input px-2.5 py-1 text-slate-800 dark:text-slate-100"
                  >
                    <option value="y">测试</option>
                    <option value="n">跳过</option>
                  </select>
                </label>

                <label className="space-y-1">
                  <span className="text-slate-600 dark:text-slate-400 block font-medium">网络测速</span>
                  <select
                    disabled={running}
                    value={options.net_quality_mode}
                    onChange={(e) => setOptions({ ...options, net_quality_mode: e.target.value as NQTestOptions['net_quality_mode'] })}
                    className="w-full min-h-8 rounded-lg glass-input px-2.5 py-1 text-slate-800 dark:text-slate-100"
                  >
                    <option value="y">标准</option>
                    <option value="l">低流量</option>
                    <option value="n">跳过</option>
                  </select>
                </label>

                <label className="space-y-1">
                  <span className="text-slate-600 dark:text-slate-400 block font-medium">回程路由</span>
                  <select
                    disabled={running}
                    value={options.backroute_mode}
                    onChange={(e) => setOptions({ ...options, backroute_mode: e.target.value as NQTestOptions['backroute_mode'] })}
                    className="w-full min-h-8 rounded-lg glass-input px-2.5 py-1 text-slate-800 dark:text-slate-100"
                  >
                    <option value="y">测试</option>
                    <option value="n">跳过</option>
                  </select>
                </label>

                <label className="space-y-1">
                  <span className="text-slate-600 dark:text-slate-400 block font-medium">IP 协议栈</span>
                  <select
                    disabled={running}
                    value={options.ip_version}
                    onChange={(e) => setOptions({ ...options, ip_version: e.target.value as NQTestOptions['ip_version'] })}
                    className="w-full min-h-8 rounded-lg glass-input px-2.5 py-1 text-slate-800 dark:text-slate-100"
                  >
                    <option value="">自动双栈</option>
                    <option value="4">仅 IPv4</option>
                    <option value="6">仅 IPv6</option>
                  </select>
                </label>

                <label className="space-y-1">
                  <span className="text-slate-600 dark:text-slate-400 block font-medium">报告语言</span>
                  <select
                    disabled={running}
                    value={options.language}
                    onChange={(e) => setOptions({ ...options, language: e.target.value as NQTestOptions['language'] })}
                    className="w-full min-h-8 rounded-lg glass-input px-2.5 py-1 text-slate-800 dark:text-slate-100"
                  >
                    <option value="cn">中文</option>
                    <option value="en">English</option>
                  </select>
                </label>
              </div>
            )}
          </div>

          {/* Accurate Determinate Stage Progress */}
          {(running || activeResult) && (
            <div className="glass-section rounded-xl px-4 py-3 space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex items-center space-x-2 font-medium text-slate-800 dark:text-slate-100">
                  {running ? (
                    <Loader2 size={14} className="animate-spin motion-reduce:animate-none text-accent shrink-0" />
                  ) : (
                    <currentStatusMeta.Icon size={14} className={`${currentStatusMeta.badgeClass} shrink-0`} />
                  )}
                  <span>当前状态：{stageDisplayText}</span>
                </div>
                {running && (
                  <span className="text-slate-600 dark:text-slate-400 text-2xs">
                    关闭弹窗不影响主机后台测评，重开可继续查看
                  </span>
                )}
              </div>

              <div
                className="grid gap-1.5"
                style={{ gridTemplateColumns: `repeat(${stageSteps.length}, minmax(0, 1fr))` }}
              >
                {stageSteps.map((step, idx) => {
                  const done = activeResult?.status === 'completed' || idx < activeStepIdx;
                  const current = running && idx === activeStepIdx;
                  return (
                    <div key={step.key} className="space-y-1 min-w-0">
                      <div
                        className={`h-1.5 rounded-full transition-colors ${
                          done
                            ? 'bg-ok'
                            : current
                              ? 'bg-accent animate-pulse motion-reduce:animate-none'
                              : 'bg-slate-200 dark:bg-slate-800'
                        }`}
                      />
                      <div
                        className={`text-2xs text-center truncate ${
                          done || current
                            ? 'text-slate-800 dark:text-slate-200 font-medium'
                            : 'text-slate-600 dark:text-slate-400'
                        }`}
                      >
                        {step.label}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {/* Focal Online Report Card */}
          {reportUrl && (
            <div className="glass-section rounded-xl border-ok/35 bg-ok/5 p-3.5 flex flex-wrap items-center justify-between gap-3">
              <div className="min-w-0">
                <div className="text-xs font-semibold text-ok flex items-center space-x-1.5">
                  <CheckCircle2 size={14} className="shrink-0" />
                  <span>NodeQuality 在线报告已生成</span>
                </div>
                <a
                  href={reportUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-xs font-mono text-slate-700 dark:text-slate-200 hover:text-accent underline break-all mt-1 inline-block"
                >
                  {reportUrl}
                </a>
              </div>
              <div className="flex flex-wrap items-center gap-2 shrink-0">
                <a
                  href={reportUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="min-h-8 px-3 py-1.5 rounded-lg bg-ok hover:opacity-90 text-white text-xs font-medium inline-flex items-center space-x-1.5 transition"
                >
                  <ExternalLink size={12} />
                  <span>查看报告</span>
                </a>
                <button
                  type="button"
                  onClick={() => handleCopy(reportUrl, 'url')}
                  className="min-h-8 px-2.5 py-1.5 rounded-lg glass-btn text-slate-700 dark:text-slate-200 text-xs font-medium inline-flex items-center space-x-1.5 cursor-pointer"
                >
                  {copiedType === 'url' ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                  <span>{copiedType === 'url' ? '已复制' : '复制链接'}</span>
                </button>
                <button
                  type="button"
                  onClick={() => handleCopy(`[${srv.name} NodeQuality 报告](${reportUrl})`, 'md')}
                  className="min-h-8 px-2.5 py-1.5 rounded-lg glass-btn text-slate-700 dark:text-slate-200 text-xs font-medium inline-flex items-center space-x-1.5 cursor-pointer"
                >
                  {copiedType === 'md' ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                  <span>{copiedType === 'md' ? '已复制' : '复制 Markdown'}</span>
                </button>
              </div>
            </div>
          )}

          {/* Error Banner */}
          {errorMsg && (
            <div className="rounded-xl border border-bad/35 bg-bad/8 px-3.5 py-2.5 text-xs text-bad flex items-center space-x-2">
              <AlertTriangle size={14} className="shrink-0" />
              <span>{errorMsg}</span>
            </div>
          )}

          {/* Monospace Console Output (Preserves ASCII Table Alignment) */}
          <div className="rounded-xl border border-slate-800 bg-slate-950 overflow-hidden">
            <div className="px-3.5 py-2 bg-slate-900 border-b border-slate-800 flex flex-wrap items-center justify-between gap-2 text-xs text-slate-300">
              <div className="flex items-center space-x-2">
                <Terminal size={13} className="text-slate-400" />
                <span className="font-medium">测评输出</span>
              </div>
              <div className="flex items-center space-x-3">
                <label className="min-h-7 flex items-center space-x-1.5 cursor-pointer select-none text-slate-300">
                  <input
                    type="checkbox"
                    checked={wrapLines}
                    onChange={(e) => setWrapLines(e.target.checked)}
                    className="rounded border-slate-600"
                  />
                  <span>自动换行</span>
                </label>
                <label className="min-h-7 flex items-center space-x-1.5 cursor-pointer select-none text-slate-300">
                  <input
                    type="checkbox"
                    checked={followOutput}
                    onChange={(e) => setFollowOutput(e.target.checked)}
                    className="rounded border-slate-600"
                  />
                  <span>锁定底部</span>
                </label>
                <button
                  type="button"
                  disabled={!liveOutput}
                  onClick={() => handleCopy(liveOutput, 'log')}
                  className="min-h-7 px-1.5 text-slate-300 hover:text-white inline-flex items-center space-x-1 cursor-pointer disabled:opacity-40"
                >
                  {copiedType === 'log' ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                  <span>{copiedType === 'log' ? '已复制' : '复制'}</span>
                </button>
                <button
                  type="button"
                  disabled={!liveOutput}
                  onClick={handleDownloadLog}
                  className="min-h-7 px-1.5 text-slate-300 hover:text-white inline-flex items-center space-x-1 cursor-pointer disabled:opacity-40"
                >
                  <Download size={12} />
                  <span>导出</span>
                </button>
              </div>
            </div>
            <pre
              ref={preRef}
              className={`p-3.5 h-80 overflow-auto text-xs leading-5 font-mono tabular-nums text-slate-200 terminal-scroll ${
                wrapLines ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'
              }`}
            >
              {loadingInit && !liveOutput
                ? '正在读取主机 NodeQuality 测评状态...'
                : liveOutput || '点击右上角「开始测评」将在目标主机的 BenchOS 无痕沙箱中运行 NodeQuality，自动应答交互选项并实时回显报告。'}
            </pre>
          </div>

          {/* History Strip with Accessible Icon + Text Status */}
          {history.length > 0 && (
            <div className="space-y-2">
              <div className="text-xs font-medium text-slate-600 dark:text-slate-400 flex items-center space-x-1.5">
                <History size={13} />
                <span>近期测评历史 ({history.length})</span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {history.map((h) => {
                  const selected = activeResult?.id === h.id;
                  const meta = STATUS_META[h.status] || STATUS_META.completed;
                  const StatusIcon = meta.Icon;
                  return (
                    <button
                      key={h.id}
                      type="button"
                      disabled={running}
                      onClick={() => selectHistoryItem(h)}
                      aria-pressed={selected}
                      className={`min-h-8 px-2.5 py-1 rounded-lg border text-xs inline-flex items-center space-x-1.5 transition cursor-pointer disabled:opacity-60 ${
                        selected
                          ? 'bg-accent/10 border-accent text-slate-900 dark:text-white font-medium'
                          : 'bg-white/70 dark:bg-slate-900/60 border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 hover:bg-slate-100/80 dark:hover:bg-slate-800/80'
                      }`}
                    >
                      <StatusIcon
                        size={12}
                        className={`${meta.badgeClass} ${h.status === 'running' ? 'animate-spin motion-reduce:animate-none' : ''} shrink-0`}
                      />
                      <span>{meta.label}</span>
                      <span className="text-slate-400 dark:text-slate-500" aria-hidden="true">·</span>
                      <span className="tabular-nums">{new Date(h.started_at).toLocaleString()}</span>
                      {h.report_url && <span className="text-ok font-medium">[含报告]</span>}
                    </button>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
