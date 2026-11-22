import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { ServerWithStats, TerminalShareSession, CreateTerminalShareResponse } from '../types';
import { createTerminalShare, listTerminalShares, revokeTerminalShare } from '../utils/api';
import { buildTerminalShareCurl, buildTerminalSharePrompt } from '../utils/terminalShare';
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
  { label: '1 小时', value: 60 },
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
    return buildTerminalSharePrompt({
      serverName: item.server.name,
      serverHost: item.server.host,
      expiresAt: currentExpiry || undefined,
      webUrl: fullWebUrl,
      apiExecUrl: fullApiExecUrl,
    });
  }, [item, currentToken, currentExpiry, fullWebUrl, fullApiExecUrl]);

  const curlExample = useMemo(() => {
    return buildTerminalShareCurl(fullApiExecUrl);
  }, [fullApiExecUrl]);

  const copyToClipboard = (text: string, setter: (val: boolean) => void) => {
    navigator.clipboard.writeText(text);
    setter(true);
    setTimeout(() => setter(false), 2000);
  };

  if (!isOpen || !item) return null;

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-3 sm:p-4"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full flex flex-col overflow-hidden shadow-xl dark:shadow-2xl animate-in fade-in zoom-in-95 duration-150 max-h-[90vh]">
        {/* Modal Header */}
        <div className="px-5 py-4 border-b border-slate-100 dark:border-slate-800 flex items-center justify-between bg-slate-50/50 dark:bg-slate-950/40">
          <div className="flex items-center space-x-2.5">
            <Share2 size={16} className="text-sky-600 dark:text-sky-400 shrink-0" />
            <div>
              <h3 className="text-sm font-bold text-slate-900 dark:text-white">
                分享临时终端
              </h3>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                主机: <span className="font-semibold text-slate-700 dark:text-slate-300">{item.server.name}</span> ({item.server.host})
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={16} />
          </button>
        </div>

        {/* Modal Body */}
        <div className="p-5 overflow-y-auto space-y-5 text-xs text-slate-700 dark:text-slate-300">
          {error && (
            <div className="p-2.5 rounded-md bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 flex items-start space-x-2">
              <AlertCircle size={15} className="text-rose-500 shrink-0 mt-0.5" />
              <span>
                <strong className="font-semibold text-rose-600 dark:text-rose-400 mr-1">错误:</strong>
                {error}
              </span>
            </div>
          )}

          {/* Create Section */}
          <div className="p-4 rounded-md bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 space-y-3">
            <div className="flex items-center justify-between">
              <label className="font-medium text-slate-900 dark:text-white flex items-center gap-1.5">
                <Clock size={13} className="text-sky-500" />
                <span>有效时长</span>
              </label>
              <span className="text-2xs text-slate-400">到期后链接自动失效</span>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
              {DURATION_OPTIONS.map((opt) => (
                <button
                  key={opt.value}
                  type="button"
                  onClick={() => setDurationMinutes(opt.value)}
                  className={`py-2 px-3 rounded-sm text-xs font-medium border transition cursor-pointer text-center ${
                    durationMinutes === opt.value
                      ? 'bg-sky-50 dark:bg-sky-950/80 border-sky-500 text-sky-700 dark:text-sky-300'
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
              className="w-full py-2 px-4 rounded-md bg-sky-600 hover:bg-sky-700 dark:bg-sky-500 dark:hover:bg-sky-600 text-white font-medium flex items-center justify-center space-x-2 transition cursor-pointer disabled:opacity-50"
            >
              {loading ? (
                <>
                  <RotateCw size={14} className="animate-spin" />
                  <span>生成中...</span>
                </>
              ) : (
                <>
                  <Share2 size={14} />
                  <span>生成分享链接</span>
                </>
              )}
            </button>
          </div>

          {/* Links & AI Snippets Display */}
          {currentToken && (
            <div className="space-y-4 pt-3 border-t border-slate-100 dark:border-slate-800">
              {/* Option A: One-Click AI Prompt */}
              <div className="p-4 rounded-md bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 space-y-2.5">
                <div className="flex items-center justify-between">
                  <div className="flex items-center space-x-1.5 font-semibold text-slate-900 dark:text-white">
                    <Bot size={14} className="text-sky-500" />
                    <span>AI 接入提示词</span>
                  </div>
                  <button
                    type="button"
                    onClick={() => copyToClipboard(aiPromptText, setCopiedPrompt)}
                    className="inline-flex items-center space-x-1.5 px-2.5 py-1 rounded-sm bg-sky-600 hover:bg-sky-700 text-white font-medium text-xs transition cursor-pointer"
                  >
                    {copiedPrompt ? <Check size={12} /> : <Copy size={12} />}
                    <span>{copiedPrompt ? '已复制' : '复制提示词'}</span>
                  </button>
                </div>
                <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  复制发给 AI 助手后，它可以直接调用接口在这台服务器上执行命令。
                </p>
                <div className="p-2.5 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-2xs font-mono text-slate-600 dark:text-slate-300 max-h-28 overflow-y-auto whitespace-pre-wrap select-all">
                  {aiPromptText}
                </div>
              </div>

              {/* Option B: Web Terminal URL */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between">
                  <label className="font-medium text-slate-900 dark:text-white flex items-center gap-1.5">
                    <Terminal size={13} className="text-emerald-500" />
                    <span>网页终端链接</span>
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
                    className="flex-1 px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-950 font-mono text-xs text-slate-800 dark:text-slate-200 select-all"
                  />
                  <button
                    type="button"
                    onClick={() => copyToClipboard(fullWebUrl, setCopiedWeb)}
                    className="px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer flex items-center gap-1 shrink-0"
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
                    <Code2 size={13} className="text-slate-500 dark:text-slate-400" />
                    <span>cURL 调用示例</span>
                  </label>
                </div>
                <div className="flex items-center space-x-2">
                  <input
                    type="text"
                    readOnly
                    value={curlExample}
                    className="flex-1 px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-950 font-mono text-2xs text-slate-800 dark:text-slate-200 select-all"
                  />
                  <button
                    type="button"
                    onClick={() => copyToClipboard(curlExample, setCopiedCurl)}
                    className="px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 font-medium text-slate-700 dark:text-slate-200 transition cursor-pointer flex items-center gap-1 shrink-0"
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
                <span>已生成的有效链接 ({activeShares.length})</span>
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
              <div className="py-4 text-center text-2xs text-slate-400 bg-slate-50/50 dark:bg-slate-950/40 rounded-md border border-dashed border-slate-200 dark:border-slate-800">
                暂无活跃的临时分享链接
              </div>
            ) : (
              <div className="space-y-2">
                {activeShares.map((s) => {
                  const isExpired = new Date(s.expires_at).getTime() < Date.now();
                  return (
                    <div
                      key={s.token}
                      className="p-2.5 rounded-md bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 flex items-center justify-between gap-3 text-xs"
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
            className="px-4 py-2 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
