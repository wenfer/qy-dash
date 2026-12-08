import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  X,
  Play,
  Terminal,
  Loader2,
  CheckCircle2,
  AlertTriangle,
  Copy,
  Check,
  Download,
  ChevronDown,
  ChevronUp,
  Search,
  Server as ServerIcon,
  FileCode2,
} from 'lucide-react';
import { ServerWithStats, ShellScript, ScriptExecution } from '../types';
import { listScripts, runScriptOnServerStream } from '../utils/api';
import { isServerOnline, getServerIPs } from '../utils/format';
import { flagWithFallback } from '../utils/geo';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface RunScriptModalProps {
  isOpen: boolean;
  onClose: () => void;
  servers: ServerWithStats[];
  /** 指定脚本入口：从脚本库点击“运行”时传入 */
  initialScript?: ShellScript | null;
  /** 指定 VPS 节点入口：从主机管理抽屉点击“运行脚本”时传入 */
  initialServer?: ServerWithStats | null;
  /** 外部传入的脚本列表（可选，不传则弹窗打开时自动拉取） */
  scripts?: ShellScript[];
  onExecuted?: (exec: ScriptExecution) => void;
}

const stripAnsi = (input: string): string =>
  // eslint-disable-next-line no-control-regex
  input.replace(/\u001b\[[0-9;?]*[a-zA-Z]/g, '');

export const RunScriptModal: React.FC<RunScriptModalProps> = ({
  isOpen,
  onClose,
  servers,
  initialScript = null,
  initialServer = null,
  scripts: externalScripts,
  onExecuted,
}) => {
  const [availableScripts, setAvailableScripts] = useState<ShellScript[]>(externalScripts || []);
  const [loadingScripts, setLoadingScripts] = useState(false);
  const [selectedScriptId, setSelectedScriptId] = useState<string>('');
  const [selectedServerId, setSelectedServerId] = useState<string>('');
  const [scriptSearch, setScriptSearch] = useState('');
  const [args, setArgs] = useState('');
  const [timeoutSec, setTimeoutSec] = useState<number>(120);
  const [showPreview, setShowPreview] = useState(false);

  const [running, setRunning] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [statusLogs, setStatusLogs] = useState<string[]>([]);
  const [liveOutput, setLiveOutput] = useState('');
  const [elapsedMs, setElapsedMs] = useState(0);
  const [result, setResult] = useState<ScriptExecution | null>(null);
  const [copiedOutput, setCopiedOutput] = useState(false);

  const wasOpenRef = useRef(false);
  const outputPreRef = useRef<HTMLPreElement | null>(null);
  const abortRef = useRef<AbortController | null>(null);

  const backdropProps = useModalBackdrop(() => {
    if (!running) onClose();
  }, isOpen);

  // 仅在弹窗由关闭变为打开时重置表单与输出，避免后台 WebSocket 刷新 servers 列表时把执行结果黑窗冲掉
  useEffect(() => {
    if (!isOpen) {
      wasOpenRef.current = false;
      abortRef.current?.abort();
      abortRef.current = null;
      return;
    }
    if (wasOpenRef.current) {
      return;
    }
    wasOpenRef.current = true;

    setErrorMsg(null);
    setStatusLogs([]);
    setLiveOutput('');
    setElapsedMs(0);
    setResult(null);
    setArgs('');
    setScriptSearch('');
    setShowPreview(false);

    if (initialScript) {
      setSelectedScriptId(initialScript.id);
    } else if (externalScripts && externalScripts.length > 0) {
      setSelectedScriptId((prev) => prev || externalScripts[0].id);
    }

    if (initialServer) {
      setSelectedServerId(initialServer.server.id);
    } else if (servers.length > 0) {
      const firstOnline = servers.find((s) => isServerOnline(s.server, s.stats));
      setSelectedServerId((firstOnline || servers[0]).server.id);
    } else {
      setSelectedServerId('');
    }
  }, [isOpen, initialScript, initialServer, servers, externalScripts]);

  // 实时计时器
  useEffect(() => {
    if (!running) return;
    const startedAt = Date.now();
    setElapsedMs(0);
    const timer = window.setInterval(() => {
      setElapsedMs(Date.now() - startedAt);
    }, 100);
    return () => window.clearInterval(timer);
  }, [running]);

  // 输出更新时自动滚动到底部
  useEffect(() => {
    const el = outputPreRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [statusLogs, liveOutput, result]);

  useEffect(() => {
    if (!isOpen) return;
    if (externalScripts) {
      setAvailableScripts(externalScripts);
      return;
    }
    let mounted = true;
    setLoadingScripts(true);
    listScripts()
      .then((list) => {
        if (!mounted) return;
        setAvailableScripts(list);
        if (!initialScript && list.length > 0) {
          setSelectedScriptId((prev) => (prev && list.some((s) => s.id === prev) ? prev : list[0].id));
        }
      })
      .catch((err) => {
        if (mounted) setErrorMsg(err?.message || '加载脚本库失败');
      })
      .finally(() => {
        if (mounted) setLoadingScripts(false);
      });
    return () => {
      mounted = false;
    };
  }, [isOpen, externalScripts, initialScript]);

  const activeScript = useMemo(() => {
    if (initialScript && initialScript.id === selectedScriptId) return initialScript;
    return availableScripts.find((s) => s.id === selectedScriptId) || initialScript || null;
  }, [availableScripts, selectedScriptId, initialScript]);

  const filteredScripts = useMemo(() => {
    const q = scriptSearch.trim().toLowerCase();
    if (!q) return availableScripts;
    return availableScripts.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        s.description.toLowerCase().includes(q) ||
        s.tags.toLowerCase().includes(q)
    );
  }, [availableScripts, scriptSearch]);

  const activeServer = useMemo(
    () => servers.find((s) => s.server.id === selectedServerId) || initialServer || null,
    [servers, selectedServerId, initialServer]
  );

  if (!isOpen) return null;

  const handleRun = async () => {
    if (!selectedScriptId) {
      setErrorMsg('请选择要运行的脚本');
      return;
    }
    if (!selectedServerId) {
      setErrorMsg('请选择目标 VPS 节点');
      return;
    }
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;

    setRunning(true);
    setErrorMsg(null);
    setStatusLogs([]);
    setLiveOutput('');
    setResult(null);
    try {
      const exec = await runScriptOnServerStream(
        selectedScriptId,
        selectedServerId,
        {
          args: args.trim(),
          timeout_sec: timeoutSec,
          signal: controller.signal,
        },
        {
          onLog: (msg) => {
            setStatusLogs((prev) => [...prev, msg]);
          },
          onOutput: (chunk) => {
            setLiveOutput((prev) => prev + chunk);
          },
          onDone: (execRes) => {
            setResult(execRes);
          },
        }
      );
      setResult(exec);
      onExecuted?.(exec);
    } catch (err: any) {
      if (err?.name !== 'AbortError') {
        setErrorMsg(err?.message || '运行脚本失败');
      }
    } finally {
      setRunning(false);
    }
  };

  const cleanLiveOutput = stripAnsi(liveOutput);
  const cleanResultOutput = result ? stripAnsi(result.output || '') : '';
  const displayOutput = cleanLiveOutput || cleanResultOutput;
  const fullCopyText = displayOutput || statusLogs.join('\n');

  const handleCopyOutput = () => {
    if (!fullCopyText) return;
    navigator.clipboard.writeText(fullCopyText);
    setCopiedOutput(true);
    setTimeout(() => setCopiedOutput(false), 1800);
  };

  const handleDownloadOutput = () => {
    const content = [statusLogs.join('\n'), displayOutput].filter(Boolean).join('\n\n');
    const blob = new Blob([content || '(无输出)'], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    const scriptName = result?.script_name || activeScript?.name || 'script';
    const serverName = result?.server_name || activeServer?.server.name || 'server';
    a.download = `${scriptName}_${serverName}_${new Date().toISOString().slice(0, 19)}.log`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
      {...backdropProps}
    >
      <div
        className="w-full max-w-3xl glass-modal rounded-xl overflow-hidden flex flex-col max-h-[90vh]"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
          <div className="flex items-center space-x-2.5 min-w-0">
            <Terminal size={16} className="text-accent shrink-0" />
            <div className="min-w-0">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white truncate">
                {initialServer
                  ? `在节点「${initialServer.server.name}」运行脚本`
                  : initialScript
                  ? `运行脚本 · ${initialScript.name}`
                  : '在 VPS 节点运行脚本'}
              </h3>
              <p className="text-2xs text-slate-500 dark:text-slate-400 truncate">
                优先通过 Agent 安全隧道执行；Agent 离线时自动回退 SSH 通道
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-md text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            aria-label="关闭"
          >
            <X size={16} />
          </button>
        </div>

        {/* Body */}
        <div className="p-5 overflow-y-auto space-y-4">
          {/* Script Picker (when opened from ServerDrawer or without locked script) */}
          {!initialScript && (
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300 flex items-center gap-1.5">
                  <FileCode2 size={13} className="text-accent" />
                  <span>选择要运行的脚本</span>
                </label>
                {availableScripts.length > 5 && (
                  <div className="relative w-48">
                    <Search size={12} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400" />
                    <input
                      type="text"
                      value={scriptSearch}
                      onChange={(e) => setScriptSearch(e.target.value)}
                      placeholder="筛选脚本..."
                      className="w-full pl-7 pr-2.5 py-1 glass-input rounded-md text-xs text-slate-900 dark:text-white"
                    />
                  </div>
                )}
              </div>

              {loadingScripts ? (
                <div className="py-4 text-xs text-slate-500 flex items-center gap-2">
                  <Loader2 size={14} className="animate-spin text-accent" />
                  <span>正在加载脚本库...</span>
                </div>
              ) : availableScripts.length === 0 ? (
                <div className="p-3 rounded-lg glass-section text-xs text-slate-500 dark:text-slate-400">
                  脚本库中暂无脚本，请先前往顶部「脚本库」页面添加、导入或订阅脚本。
                </div>
              ) : (
                <select
                  value={selectedScriptId}
                  onChange={(e) => setSelectedScriptId(e.target.value)}
                  className="w-full px-3 py-2 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                >
                  {filteredScripts.map((sc) => (
                    <option key={sc.id} value={sc.id}>
                      {sc.name}
                      {sc.tags ? ` [${sc.tags}]` : ''}
                      {sc.description ? ` - ${sc.description}` : ''}
                    </option>
                  ))}
                </select>
              )}
            </div>
          )}

          {/* Target VPS Server Picker (when opened from ScriptLibrary or without locked server) */}
          {!initialServer && (
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300 flex items-center gap-1.5">
                <ServerIcon size={13} className="text-accent" />
                <span>选择目标 VPS 节点</span>
              </label>
              {servers.length === 0 ? (
                <div className="p-3 rounded-lg glass-section text-xs text-slate-500 dark:text-slate-400">
                  暂无已添加的 VPS 节点。
                </div>
              ) : (
                <select
                  value={selectedServerId}
                  onChange={(e) => setSelectedServerId(e.target.value)}
                  className="w-full px-3 py-2 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                >
                  {servers.map((item) => {
                    const online = isServerOnline(item.server, item.stats);
                    const ips = getServerIPs(item.server);
                    const ipLabel = ips.ipv4 || ips.ipv6 || item.server.host;
                    return (
                      <option key={item.server.id} value={item.server.id}>
                        {flagWithFallback(item.server.country_code)} {item.server.name} ({ipLabel}) ·{' '}
                        {online ? 'Agent 在线' : 'Agent 离线 (尝试 SSH)'}
                      </option>
                    );
                  })}
                </select>
              )}
            </div>
          )}

          {/* Selected target summary & Script preview toggle */}
          {activeScript && (
            <div className="rounded-lg glass-section p-3 space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="text-xs font-semibold text-slate-800 dark:text-white truncate">
                    {activeScript.name}
                  </div>
                  {activeScript.description && (
                    <div className="text-2xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                      {activeScript.description}
                    </div>
                  )}
                </div>
                <button
                  type="button"
                  onClick={() => setShowPreview((v) => !v)}
                  className="px-2 py-1 rounded-md bg-white/70 dark:bg-white/10 border border-slate-200 dark:border-slate-700 text-2xs text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white flex items-center gap-1 shrink-0 cursor-pointer"
                >
                  <span>{showPreview ? '收起内容' : '预览脚本'}</span>
                  {showPreview ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
                </button>
              </div>
              {showPreview && (
                <pre className="p-2.5 rounded-md bg-slate-950 text-slate-200 font-mono text-2xs overflow-x-auto max-h-48 leading-relaxed">
                  {activeScript.content}
                </pre>
              )}
            </div>
          )}

          {/* Parameters & Timeout */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2 space-y-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">
                命令行参数 (可选，作为 $1 $2... 传入)
              </label>
              <input
                type="text"
                value={args}
                onChange={(e) => setArgs(e.target.value)}
                placeholder="例如: --check-only 或 port 443"
                className="w-full px-3 py-1.5 glass-input rounded-lg text-xs font-mono text-slate-900 dark:text-white"
              />
            </div>
            <div className="space-y-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">超时上限</label>
              <select
                value={timeoutSec}
                onChange={(e) => setTimeoutSec(Number(e.target.value))}
                className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
              >
                <option value={30}>30 秒</option>
                <option value={60}>60 秒</option>
                <option value={120}>120 秒 (默认)</option>
                <option value={180}>180 秒 (上限)</option>
              </select>
            </div>
          </div>

          {activeServer && !isServerOnline(activeServer.server, activeServer.stats) && (
            <div className="px-3 py-2 rounded-lg bg-warn/10 border border-warn/25 text-2xs text-warn flex items-center gap-2">
              <AlertTriangle size={13} className="shrink-0" />
              <span>
                节点「{activeServer.server.name}」Agent 当前离线，执行时将尝试使用已保存的 SSH 凭据连接。
              </span>
            </div>
          )}

          {errorMsg && (
            <div className="px-3 py-2 rounded-lg bg-bad/10 border border-bad/25 text-xs text-bad flex items-start gap-2">
              <AlertTriangle size={14} className="shrink-0 mt-0.5" />
              <span>{errorMsg}</span>
            </div>
          )}

          {/* Execution Live Log & Result Terminal */}
          {(running || result || statusLogs.length > 0 || displayOutput.length > 0) && (
            <div className="rounded-lg border border-slate-200 dark:border-slate-800 overflow-hidden bg-slate-950">
              <div className="px-3 py-2 bg-slate-900 border-b border-slate-800 flex flex-wrap items-center justify-between gap-2 text-2xs">
                <div className="flex items-center gap-2">
                  {running ? (
                    <span className="inline-flex items-center gap-1.5 text-accent font-semibold">
                      <Loader2 size={12} className="animate-spin" />
                      <span>正在实时执行...</span>
                    </span>
                  ) : result ? (
                    result.status === 'success' ? (
                      <span className="inline-flex items-center gap-1 text-ok font-semibold">
                        <CheckCircle2 size={12} />
                        <span>执行成功 (Exit 0)</span>
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-1 text-bad font-semibold">
                        <AlertTriangle size={12} />
                        <span>执行失败 (Exit {result.exit_code})</span>
                      </span>
                    )
                  ) : (
                    <span className="inline-flex items-center gap-1 text-bad font-semibold">
                      <AlertTriangle size={12} />
                      <span>执行中断</span>
                    </span>
                  )}
                  {result && (
                    <span className="text-slate-400 font-mono">
                      通道: {result.channel === 'ssh' ? 'SSH' : 'Agent'}
                    </span>
                  )}
                  <span className="text-slate-400 font-mono tabular-nums">
                    耗时: {result ? `${result.duration_ms}ms` : `${(elapsedMs / 1000).toFixed(1)}s`}
                  </span>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={!fullCopyText}
                    onClick={handleCopyOutput}
                    className="px-2 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-300 flex items-center gap-1 cursor-pointer disabled:opacity-40"
                  >
                    {copiedOutput ? <Check size={11} className="text-ok" /> : <Copy size={11} />}
                    <span>{copiedOutput ? '已复制' : '复制输出'}</span>
                  </button>
                  <button
                    type="button"
                    disabled={!fullCopyText}
                    onClick={handleDownloadOutput}
                    className="px-2 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-300 flex items-center gap-1 cursor-pointer disabled:opacity-40"
                  >
                    <Download size={11} />
                    <span>下载日志</span>
                  </button>
                </div>
              </div>
              <pre
                ref={outputPreRef}
                className="p-3 text-xs font-mono text-slate-200 overflow-auto max-h-72 whitespace-pre-wrap break-all leading-relaxed space-y-1"
              >
                {statusLogs.length > 0 && (
                  <div className="text-slate-400 space-y-0.5 pb-1.5 mb-1.5 border-b border-slate-800/80">
                    {statusLogs.map((line, i) => (
                      <div key={i}>{line}</div>
                    ))}
                  </div>
                )}
                {displayOutput.trim()
                  ? displayOutput
                  : running
                  ? '等待远端输出...'
                  : '(脚本执行完成，无标准输出)'}
              </pre>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700 transition cursor-pointer"
          >
            关闭
          </button>
          <button
            type="button"
            disabled={running || !selectedScriptId || !selectedServerId}
            onClick={handleRun}
            className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold transition flex items-center gap-1.5 cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {running ? (
              <>
                <Loader2 size={13} className="animate-spin" />
                <span>正在执行...</span>
              </>
            ) : (
              <>
                <Play size={13} />
                <span>立即运行</span>
              </>
            )}
          </button>
        </div>
      </div>
    </div>
  );
};
