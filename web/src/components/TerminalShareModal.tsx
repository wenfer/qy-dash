import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { ServerWithStats, TerminalShareSession, CreateTerminalShareResponse } from '../types';
import { createTerminalShare, listTerminalShares, revokeTerminalShare } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import {
  X,
  Share2,
  Copy,
  Check,
  Bot,
  Terminal,
  Clock,
  Trash2,
  ExternalLink,
  ShieldCheck,
  Code2,
  AlertCircle,
  RotateCw,
} from 'lucide-react';

interface TerminalShareModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
}

const DURATION_OPTIONS = [
  { label: '15 分钟', value: 15 },
  { label: '1 小时 (推荐)', value: 60 },
  { label: '6 小时', value: 360 },
  { label: '24 小时', value: 1440 },
];

export const TerminalShareModal: React.FC<TerminalShareModalProps> = ({ isOpen, onClose, item }) => {
  const [durationMinutes, setDurationMinutes] = useState<number>(60);
  const [activeShares, setActiveShares] = useState<TerminalShareSession[]>([]);
  const [latestShare, setLatestShare] = useState<CreateTerminalShareResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [listLoading, setListLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Copy states
  const [copiedWeb, setCopiedWeb] = useState(false);
  const [copiedPrompt, setCopiedPrompt] = useState(false);
  const [copiedCurl, setCopiedCurl] = useState(false);

  const backdropProps = useModalBackdrop(onClose);

  const fetchShares = useCallback(async () => {
    if (!item) return;
    setListLoading(true);
    try {
      const list = await listTerminalShares(item.server.id);
      setActiveShares(list || []);
    } catch (err: any) {
      console.error('Failed to list terminal shares:', err);
    } finally {
      setListLoading(false);
    }
  }, [item]);

  useEffect(() => {
    if (isOpen && item) {
      setError(null);
      fetchShares();
    } else {
      setLatestShare(null);
      setError(null);
    }
  }, [isOpen, item, fetchShares]);

  const handleCreate = async () => {
    if (!item) return;
    setLoading(true);
    setError(null);
    try {
      const res = await createTerminalShare(item.server.id, durationMinutes);
      setLatestShare(res);
      await fetchShares();
    } catch (err: any) {
      setError(err.message || '生成终端分享链接失败');
    } finally {
      setLoading(false);
    }
  };

  const handleRevoke = async (token: string) => {
    if (!item) return;
    try {
      await revokeTerminalShare(item.server.id, token);
      if (latestShare?.token === token) {
        setLatestShare(null);
      }
      await fetchShares();
    } catch (err: any) {
      alert(`吊销失败: ${err.message}`);
    }
  };

  // Generate URLs and Prompts
  const origin = window.location.origin;
  const currentToken = latestShare?.token || (activeShares.length > 0 ? activeShares[0].token : '');
  const currentExpiry = latestShare?.expires_at || (activeShares.length > 0 ? activeShares[0].expires_at : '');

  const fullWebUrl = currentToken ? `${origin}/terminal/share/${currentToken}` : '';
  const fullApiExecUrl = currentToken ? `${origin}/api/v1/terminal/share/${currentToken}/exec` : '';

  const aiPromptText = useMemo(() => {
    if (!item || !currentToken) return '';
    const expiryStr = currentExpiry ? new Date(currentExpiry).toLocaleString() : '1小时内有效';
    return `【VPS 临时终端排查授权】
- 目标主机: ${item.server.name} (${item.server.host})
- 授权有效截止: ${expiryStr}
- 网页交互终端 (人类排查使用): ${fullWebUrl}

【AI 命令行执行接口 (推荐 AI 直接使用)】
你拥有该服务器的临时诊断执行权限，可直接通过发送 HTTP POST 请求执行 Linux 命令排查问题：
- API 接口: ${fullApiExecUrl}
- 请求方式: POST
- 请求头: Content-Type: application/json
- 请求体: {"command": "你的 Linux 诊断命令"}

cURL 命令行调用示例:
curl -s -X POST "${fullApiExecUrl}" \\
  -H "Content-Type: application/json" \\
  -d '{"command": "uname -a && ip a"}'

接口响应格式:
{"output": "命令标准输出及标准错误内容", "exit_code": 0, "duration_ms": 128}

排查指引:
请先按需执行系统负载、网卡配置、路由链路或服务状态等关键诊断命令，并根据输出给出分析诊断结论。`;
  }, [item, currentToken, currentExpiry, fullWebUrl, fullApiExecUrl]);

  const curlExample = useMemo(() => {
    if (!fullApiExecUrl) return '';
    return `curl -s -X POST "${fullApiExecUrl}" -H "Content-Type: application/json" -d '{"command": "ip a"}'`;
  }, [fullApiExecUrl]);

  const copyToClipboard = (text: string, setter: (val: boolean) => void) => {
    navigator.clipboard.writeText(text);
    setter(true);
    setTimeout(() => setter(false), 2000);
  };

  if (!isOpen || !item) return null;

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/90 flex items-center justify-center p-3 sm:p-4 backdrop-blur-xs"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl max-w-2xl w-full flex flex-col overflow-hidden shadow-2xl animate-in fade-in zoom-in-95 duration-150 max-h-[90vh]">
        {/* Modal Header */}
        <div className="px-5 py-4 border-b border-slate-100 dark:border-slate-800 flex items-center justify-between bg-slate-50/50 dark:bg-slate-950/40">
          <div className="flex items-center space-x-2.5">
            <div className="w-8 h-8 rounded-lg bg-sky-50 dark:bg-sky-950/50 border border-sky-200 dark:border-sky-800 flex items-center justify-center text-sky-600 dark:text-sky-400">
              <Share2 size={16} />
            </div>
            <div>
              <div className="flex items-center space-x-2">
                <h3 className="text-sm font-bold text-slate-900 dark:text-white">
                  分享临时终端 (AI 排查授权)
                </h3>
                <span className="text-2xs px-1.5 py-0.5 rounded-full font-medium bg-emerald-50 dark:bg-emerald-950/60 text-emerald-600 dark:text-emerald-400 border border-emerald-200 dark:border-emerald-800/80 flex items-center gap-1">
                  <Bot size={10} />
                  <span>支持 AI 调取</span>
                </span>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                主机: <span className="font-semibold text-slate-700 dark:text-slate-300">{item.server.name}</span> ({item.server.host})
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={16} />
          </button>
        </div>

        {/* Modal Body */}
        <div className="p-5 overflow-y-auto space-y-5 text-xs text-slate-700 dark:text-slate-300">
          {error && (
            <div className="p-3 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900/60 text-rose-600 dark:text-rose-400 flex items-start space-x-2">
              <AlertCircle size={15} className="shrink-0 mt-0.5" />
              <span>{error}</span>
            </div>
          )}

          {/* Create Section */}
          <div className="p-4 rounded-xl bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 space-y-3">
            <div className="flex items-center justify-between">
              <label className="font-medium text-slate-900 dark:text-white flex items-center gap-1.5">
                <Clock size={13} className="text-sky-500" />
                <span>授权有效时长</span>
              </label>
              <span className="text-2xs text-slate-400">到期后权限自动作废，会话即刻断开</span>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              {DURATION_OPTIONS.map((opt) => (
                <button
                  key={opt.value}
                  type="button"
                  onClick={() => setDurationMinutes(opt.value)}
                  className={`py-2 px-3 rounded-lg text-xs font-medium border transition cursor-pointer text-center ${
                    durationMinutes === opt.value
                      ? 'bg-sky-50 dark:bg-sky-950/80 border-sky-500 text-sky-700 dark:text-sky-300 shadow-xs'
                      : 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:border-slate-300 dark:hover:border-slate-700'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>

            <button
              type="button"
              onClick={handleCreate}
              disabled={loading}
              className="w-full py-2.5 px-4 rounded-lg bg-sky-600 hover:bg-sky-700 dark:bg-sky-500 dark:hover:bg-sky-600 text-white font-medium flex items-center justify-center space-x-2 transition cursor-pointer shadow-xs disabled:opacity-50"
            >
              {loading ? (
                <>
                  <RotateCw size={14} className="animate-spin" />
                  <span>正在生成安全令牌...</span>
                </>
              ) : (
                <>
                  <Share2 size={14} />
                  <span>生成新的临时分享链接</span>
                </>
              )}
            </button>
          </div>

          {/* Links & AI Snippets Display */}
          {currentToken && (
            <div className="space-y-4 pt-1 border-t border-slate-100 dark:border-slate-800">
              {/* Option A: One-Click AI Prompt */}
              <div className="p-4 rounded-xl bg-gradient-to-br from-sky-500/5 to-indigo-500/5 border border-sky-200 dark:border-sky-900/60 space-y-2.5">
                <div className="flex items-center justify-between">
                  <div className="flex items-center space-x-1.5 font-bold text-slate-900 dark:text-white">
                    <Bot size={14} className="text-sky-500" />
                    <span>给 AI 的诊断提示词 (推荐)</span>
                  </div>
                  <button
                    type="button"
                    onClick={() => copyToClipboard(aiPromptText, setCopiedPrompt)}
                    className="inline-flex items-center space-x-1.5 px-2.5 py-1 rounded-md bg-sky-600 hover:bg-sky-700 text-white font-medium text-xs shadow-xs transition cursor-pointer"
                  >
                    {copiedPrompt ? <Check size={12} /> : <Copy size={12} />}
                    <span>{copiedPrompt ? '已复制提示词' : '一键复制完整 AI 提示词'}</span>
                  </button>
                </div>
                <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  直接复制并粘贴给各类 AI Agent（如 Claude、GPT-4、DeepSeek、Gemini），AI 即可通过内置的 API 接口直接在 VPS 上发送排查命令并分析结果。
                </p>
                <div className="p-2.5 rounded-lg bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 text-2xs font-mono text-slate-600 dark:text-slate-300 max-h-28 overflow-y-auto whitespace-pre-wrap select-all">
                  {aiPromptText}
                </div>
              </div>

              {/* Option B: Web Terminal URL */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <label className="font-medium text-slate-900 dark:text-white flex items-center gap-1.5">
                    <Terminal size={13} className="text-emerald-500" />
                    <span>网页交互终端链接 (人类操作使用)</span>
                  </label>
                  <a
                    href={fullWebUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="text-2xs text-sky-600 dark:text-sky-400 hover:underline inline-flex items-center gap-0.5"
                  >
                    <span>在新标签页打开</span>
                    <ExternalLink size={10} />
                  </a>
                </div>
                <div className="flex items-center space-x-2">
                  <input
                    type="text"
                    readOnly
                    value={fullWebUrl}
                    className="flex-1 px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-950 font-mono text-xs text-slate-800 dark:text-slate-200 select-all"
                  />
                  <button
                    type="button"
                    onClick={() => copyToClipboard(fullWebUrl, setCopiedWeb)}
                    className="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer flex items-center gap-1 shrink-0"
                  >
                    {copiedWeb ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                    <span>{copiedWeb ? '已复制' : '复制链接'}</span>
                  </button>
                </div>
              </div>

              {/* Option C: cURL Command */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <label className="font-medium text-slate-900 dark:text-white flex items-center gap-1.5">
                    <Code2 size={13} className="text-amber-500" />
                    <span>cURL 命令行直接调用示例</span>
                  </label>
                </div>
                <div className="flex items-center space-x-2">
                  <input
                    type="text"
                    readOnly
                    value={curlExample}
                    className="flex-1 px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-950 font-mono text-2xs text-slate-800 dark:text-slate-200 select-all"
                  />
                  <button
                    type="button"
                    onClick={() => copyToClipboard(curlExample, setCopiedCurl)}
                    className="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer flex items-center gap-1 shrink-0"
                  >
                    {copiedCurl ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                    <span>{copiedCurl ? '已复制' : '复制命令'}</span>
                  </button>
                </div>
              </div>
            </div>
          )}

          {/* Active Shares List */}
          <div className="space-y-2 pt-2 border-t border-slate-100 dark:border-slate-800">
            <div className="flex items-center justify-between">
              <h4 className="font-semibold text-slate-900 dark:text-white flex items-center gap-1.5">
                <ShieldCheck size={13} className="text-sky-500" />
                <span>当前有效分享凭据 ({activeShares.length})</span>
              </h4>
              <button
                type="button"
                onClick={fetchShares}
                disabled={listLoading}
                className="text-2xs text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 transition flex items-center gap-1"
              >
                <RotateCw size={10} className={listLoading ? 'animate-spin' : ''} />
                <span>刷新</span>
              </button>
            </div>

            {activeShares.length === 0 ? (
              <div className="py-4 text-center text-2xs text-slate-400 bg-slate-50/50 dark:bg-slate-950/40 rounded-lg border border-dashed border-slate-200 dark:border-slate-800">
                暂无活跃的临时分享链接
              </div>
            ) : (
              <div className="space-y-2">
                {activeShares.map((s) => {
                  const isExpired = new Date(s.expires_at).getTime() < Date.now();
                  return (
                    <div
                      key={s.token}
                      className="p-2.5 rounded-lg bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 flex items-center justify-between gap-3 text-xs"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center space-x-2">
                          <span className="font-mono text-2xs text-slate-800 dark:text-slate-200 font-medium truncate">
                            {s.token.slice(0, 16)}...{s.token.slice(-8)}
                          </span>
                          <span
                            className={`text-2xs px-1.5 py-0.2 rounded-sm font-medium ${
                              isExpired
                                ? 'bg-rose-100 dark:bg-rose-950/60 text-rose-600 dark:text-rose-400'
                                : 'bg-emerald-100 dark:bg-emerald-950/60 text-emerald-600 dark:text-emerald-400'
                            }`}
                          >
                            {isExpired ? '已过期' : '生效中'}
                          </span>
                        </div>
                        <div className="text-2xs text-slate-400 mt-0.5 flex items-center gap-2">
                          <span>创建: {new Date(s.created_at).toLocaleTimeString()}</span>
                          <span>&bull;</span>
                          <span>到期: {new Date(s.expires_at).toLocaleTimeString()}</span>
                        </div>
                      </div>

                      <div className="flex items-center space-x-1.5 shrink-0">
                        <button
                          type="button"
                          onClick={() => {
                            const url = `${origin}/terminal/share/${s.token}`;
                            copyToClipboard(url, () => {});
                            alert('已复制该分享链接');
                          }}
                          className="p-1.5 text-slate-500 hover:text-sky-600 rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="复制此分享链接"
                        >
                          <Copy size={13} />
                        </button>
                        <button
                          type="button"
                          onClick={() => handleRevoke(s.token)}
                          className="p-1.5 text-slate-400 hover:text-rose-600 rounded-md hover:bg-rose-50 dark:hover:bg-rose-950/40 transition cursor-pointer"
                          title="立即吊销此链接"
                        >
                          <Trash2 size={13} />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>

        {/* Modal Footer */}
        <div className="px-5 py-3 border-t border-slate-100 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-950/40 flex items-center justify-end">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
