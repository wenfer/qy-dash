import React, { useState, useEffect, useCallback } from 'react';
import {
  Link2,
  Check,
  X,
  Copy,
  ShieldCheck,
  ShieldAlert,
  Clock,
  Loader2,
} from 'lucide-react';
import {
  listMCPTokens,
  issueMCPToken,
  revokeMCPToken,
  listMCPConfirmations,
  approveMCPConfirmation,
  rejectMCPConfirmation,
} from '../utils/api';
import { copyToClipboard } from '../utils/clipboard';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import type { AgentMCPToken, AgentConfirmation } from '../types';

interface MCPModalProps {
  isOpen: boolean;
  onClose: () => void;
  tokens?: AgentMCPToken[];
  onRefresh?: () => void;
  embedded?: boolean;
}

/**
 * 通用 MCP 临时访问链接创建与管理弹窗（系统设置与订阅 AI 助手共用）。
 */
export const MCPModal: React.FC<MCPModalProps> = ({
  isOpen,
  onClose,
  tokens,
  onRefresh,
  embedded = false,
}) => {
  const [internalTokens, setInternalTokens] = useState<AgentMCPToken[]>([]);
  const [confirmations, setConfirmations] = useState<AgentConfirmation[]>([]);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [feedback, setFeedback] = useState<{ text: string; isError?: boolean } | null>(null);
  const [confirmRevokeId, setConfirmRevokeId] = useState<string | null>(null);

  const [scope, setScope] = useState<'readonly' | 'readwrite'>('readonly');
  const [ttlSec, setTtlSec] = useState<number>(3600);
  const [note, setNote] = useState('');
  const [generating, setGenerating] = useState(false);
  const [newUrl, setNewUrl] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const backdropProps = useModalBackdrop(onClose, isOpen && !embedded);

  const loadMCPState = useCallback(async () => {
    setLoading(true);
    try {
      const [tokenList, confirmList] = await Promise.all([
        listMCPTokens().catch(() => [] as AgentMCPToken[]),
        listMCPConfirmations().catch(() => [] as AgentConfirmation[]),
      ]);
      setInternalTokens(Array.isArray(tokenList) ? tokenList : []);
      setConfirmations(Array.isArray(confirmList) ? confirmList : []);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!isOpen) {
      setNewUrl(null);
      setCopied(false);
      setConfirmOpen(false);
      return;
    }
    loadMCPState();
  }, [isOpen, loadMCPState]);

  if (!isOpen) return null;

  const safeTokens = Array.isArray(tokens) ? tokens : internalTokens;

  const refreshAll = () => {
    loadMCPState();
    onRefresh?.();
  };

  const handleCopyNew = async () => {
    if (!newUrl) return;
    const ok = await copyToClipboard(newUrl);
    if (ok) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  const handleGenerate = async (e: React.FormEvent) => {
    e.preventDefault();
    setGenerating(true);
    setFeedback(null);
    try {
      const res = await issueMCPToken({
        scope,
        ttl_sec: Number(ttlSec),
        note,
      });
      const fullUrl = res.plain_token
        ? `${window.location.origin}/mcp/${res.plain_token}`
        : res.mcp_url;
      setNewUrl(fullUrl);
      setNote('');
      refreshAll();

      copyToClipboard(fullUrl).then((ok) => {
        if (ok) {
          setCopied(true);
          setTimeout(() => setCopied(false), 2000);
        }
      });
    } catch (err: any) {
      setFeedback({ text: `生成失败: ${err.message || '未知错误'}`, isError: true });
    } finally {
      setGenerating(false);
    }
  };

  const handleRevoke = async (id: string) => {
    setFeedback(null);
    try {
      await revokeMCPToken(id);
      setConfirmRevokeId(null);
      refreshAll();
    } catch (err: any) {
      setFeedback({ text: `撤销失败: ${err.message || '未知错误'}`, isError: true });
    }
  };

  const bodyContent = (
    <div className={embedded ? 'space-y-4 text-xs' : 'p-5 overflow-y-auto space-y-4 text-xs'}>
      {embedded && (
        <div className="flex items-center justify-between gap-2">
          <span className="text-2xs text-slate-500 dark:text-slate-400">
            生成临时 MCP 访问地址供外部客户端接入，支持 Streamable HTTP / SSE
          </span>
          {confirmations.length > 0 && (
            <button
              type="button"
              onClick={() => setConfirmOpen(true)}
              className="px-2.5 py-1 rounded text-2xs font-medium bg-warn text-white flex items-center gap-1 cursor-pointer shadow-xs shrink-0"
            >
              <ShieldAlert size={11} />
              <span>待审批 ({confirmations.length})</span>
            </button>
          )}
        </div>
      )}
      {feedback && (
        <div
          className={`p-2.5 rounded-lg border text-xs ${
            feedback.isError
              ? 'border-bad/40 text-bad bg-bad/10'
              : 'border-ok/40 text-ok bg-ok/10'
          }`}
        >
          {feedback.text}
        </div>
      )}
            {/* 新生成的明文地址 */}
            {newUrl && (
              <div className="p-2.5 rounded-md bg-ok/10 border border-ok/25 space-y-1.5">
                <div className="flex items-center justify-between text-2xs text-ok font-medium">
                  <span>新生成地址（仅展示一次，已兼容 Streamable HTTP / SSE）</span>
                  <button
                    type="button"
                    onClick={handleCopyNew}
                    className="px-2 py-0.5 rounded bg-ok hover:bg-ok text-white font-normal flex items-center gap-1 transition cursor-pointer"
                  >
                    {copied ? <Check size={11} /> : <Copy size={11} />}
                    <span>{copied ? '已复制' : '复制地址'}</span>
                  </button>
                </div>
                <div
                  onClick={handleCopyNew}
                  className="font-mono text-xs select-all break-all text-slate-700 dark:text-slate-300 bg-white/80 dark:bg-slate-900/80 p-1.5 rounded border border-ok/25 cursor-pointer hover:border-ok transition"
                  title="点击复制"
                >
                  {newUrl}
                </div>
              </div>
            )}

            {/* 签发表单 */}
            <form
              onSubmit={handleGenerate}
              className="p-3 rounded-lg glass-section space-y-2.5"
            >
              <div className="grid grid-cols-12 gap-2.5 items-end">
                <div className="col-span-4">
                  <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">权限</label>
                  <div className="grid grid-cols-2 p-0.5 rounded glass-section text-center">
                    <button
                      type="button"
                      onClick={() => setScope('readonly')}
                      className={`py-1 text-2xs font-medium rounded transition cursor-pointer ${
                        scope === 'readonly'
                          ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-slate-100 shadow-xs'
                          : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                      }`}
                    >
                      只读
                    </button>
                    <button
                      type="button"
                      onClick={() => setScope('readwrite')}
                      className={`py-1 text-2xs font-medium rounded transition cursor-pointer ${
                        scope === 'readwrite'
                          ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-slate-100 shadow-xs'
                          : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                      }`}
                    >
                      读写
                    </button>
                  </div>
                </div>

                <div className="col-span-3">
                  <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">有效期</label>
                  <select
                    value={ttlSec}
                    onChange={(e) => setTtlSec(Number(e.target.value))}
                    className="w-full px-2 py-1 text-xs rounded border border-slate-200 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 h-[27px]"
                  >
                    <option value={3600}>1 小时</option>
                    <option value={21600}>6 小时</option>
                    <option value={86400}>24 小时</option>
                  </select>
                </div>

                <div className="col-span-5">
                  <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">备注</label>
                  <div className="flex gap-1.5">
                    <input
                      type="text"
                      value={note}
                      onChange={(e) => setNote(e.target.value)}
                      placeholder="选填"
                      className="flex-1 min-w-0 px-2.5 py-1 text-xs rounded border border-slate-200 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 h-[27px]"
                    />
                    <button
                      type="submit"
                      disabled={generating}
                      className="px-3 py-1 rounded bg-accent hover:bg-accent/85 text-white text-xs font-medium transition cursor-pointer disabled:opacity-50 shrink-0 h-[27px]"
                    >
                      {generating ? '生成中' : '生成'}
                    </button>
                  </div>
                </div>
              </div>
            </form>

            {/* 活跃令牌列表 */}
            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1.5">
                  <span>已签发令牌</span>
                  {loading && <Loader2 size={12} className="animate-spin text-accent" />}
                </span>
                <span className="text-2xs text-slate-400">
                  {safeTokens.filter((t) => !t.revoked_at && new Date(t.expires_at) > new Date()).length}/5 有效
                </span>
              </div>

              {safeTokens.length === 0 ? (
                <div className="text-slate-400 text-center py-4 bg-white/50 dark:bg-white/[0.05] rounded border border-dashed border-slate-200 dark:border-slate-800">
                  {loading ? '正在加载...' : '暂无令牌'}
                </div>
              ) : (
                <div className="space-y-1.5">
                  {safeTokens.map((t) => {
                    const isRevoked = !!t.revoked_at;
                    const isExpired = new Date(t.expires_at) < new Date();
                    return (
                      <div
                        key={t.id}
                        className="px-3 py-2 rounded-md border border-slate-200 dark:border-slate-800 bg-white/75 dark:bg-white/[0.07] flex items-center justify-between gap-2"
                      >
                        <div className="flex items-center gap-2 min-w-0 flex-wrap">
                          <span className="font-mono font-semibold text-slate-800 dark:text-slate-200">
                            {t.token_prefix}****
                          </span>
                          <span
                            className={`px-1.5 py-0.5 rounded text-3xs font-medium border ${
                              t.scope === 'readwrite'
                                ? 'bg-white/55 dark:bg-white/[0.08] text-slate-800 dark:text-slate-200 border-slate-300 dark:border-slate-700'
                                : 'bg-white/55 dark:bg-white/[0.08] text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                            }`}
                          >
                            {t.scope === 'readwrite' ? '读写' : '只读'}
                          </span>
                          {isRevoked ? (
                            <span className="text-3xs text-bad">已撤销</span>
                          ) : isExpired ? (
                            <span className="text-3xs text-slate-400">已过期</span>
                          ) : (
                            <span className="text-3xs text-ok">有效</span>
                          )}
                          <span className="text-2xs text-slate-400">
                            到期: {new Date(t.expires_at).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })}
                          </span>
                          {t.note && (
                            <span className="text-2xs text-slate-500 dark:text-slate-400 truncate max-w-[140px]" title={t.note}>
                              {t.note}
                            </span>
                          )}
                        </div>

                        {!isRevoked && !isExpired && (
                          confirmRevokeId === t.id ? (
                            <div className="flex items-center gap-1 shrink-0">
                              <button
                                type="button"
                                onClick={() => setConfirmRevokeId(null)}
                                className="px-1.5 py-0.5 rounded text-2xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer"
                              >
                                取消
                              </button>
                              <button
                                type="button"
                                onClick={() => handleRevoke(t.id)}
                                className="px-2 py-0.5 rounded text-2xs bg-bad text-white font-medium cursor-pointer"
                              >
                                确认撤销
                              </button>
                            </div>
                          ) : (
                            <button
                              type="button"
                              onClick={() => setConfirmRevokeId(t.id)}
                              className="px-2 py-0.5 rounded text-2xs text-bad hover:bg-bad/10 border border-bad/25 transition cursor-pointer shrink-0"
                            >
                              撤销
                            </button>
                          )
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
    </div>
  );

  return (
    <>
      {embedded ? (
        bodyContent
      ) : (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 glass-backdrop animate-in fade-in duration-150"
          {...backdropProps}
        >
          <div
            className="glass-modal rounded-xl shadow-lg w-full max-w-xl overflow-hidden flex flex-col max-h-[90vh]"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between px-5 py-3 border-b glass-chrome">
              <div className="flex items-center gap-2">
                <Link2 size={16} className="text-accent" />
                <h3 className="text-sm font-semibold text-slate-800 dark:text-slate-100">
                  MCP 临时访问链接
                </h3>
              </div>
              <div className="flex items-center gap-2">
                {confirmations.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setConfirmOpen(true)}
                    className="px-2 py-0.5 rounded text-2xs font-medium bg-warn text-white flex items-center gap-1 cursor-pointer shadow-xs"
                  >
                    <ShieldAlert size={11} />
                    <span>待审批 ({confirmations.length})</span>
                  </button>
                )}
                <button
                  type="button"
                  onClick={onClose}
                  className="p-1 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
                  aria-label="关闭"
                >
                  <X size={15} />
                </button>
              </div>
            </div>
            {bodyContent}
          </div>
        </div>
      )}

      {confirmOpen && (
        <MCPConfirmationsModal
          isOpen={confirmOpen}
          confirmations={confirmations}
          onClose={() => setConfirmOpen(false)}
          onRefresh={refreshAll}
        />
      )}
    </>
  );
};

interface MCPConfirmationsModalProps {
  isOpen: boolean;
  confirmations: AgentConfirmation[];
  onClose: () => void;
  onRefresh: () => void;
}

/**
 * MCP 写操作双确认待审批弹窗。
 */
export const MCPConfirmationsModal: React.FC<MCPConfirmationsModalProps> = ({
  isOpen,
  confirmations = [],
  onClose,
  onRefresh,
}) => {
  const safeConfirms = Array.isArray(confirmations) ? confirmations : [];
  const [processingId, setProcessingId] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const backdropProps = useModalBackdrop(onClose, isOpen);

  if (!isOpen) return null;

  const handleApprove = async (confirmId: string) => {
    setProcessingId(confirmId);
    setActionError(null);
    try {
      await approveMCPConfirmation(confirmId);
      onRefresh();
    } catch (err: any) {
      setActionError(`批准失败: ${err.message || '未知错误'}`);
    } finally {
      setProcessingId(null);
    }
  };

  const handleReject = async (confirmId: string) => {
    setProcessingId(confirmId);
    setActionError(null);
    try {
      await rejectMCPConfirmation(confirmId);
      onRefresh();
    } catch (err: any) {
      setActionError(`拒绝失败: ${err.message || '未知错误'}`);
    } finally {
      setProcessingId(null);
    }
  };

  return (
    <div
      className="fixed inset-0 z-[60] flex items-center justify-center p-4 glass-backdrop animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div
        className="glass-modal rounded-xl shadow-lg w-full max-w-lg overflow-hidden flex flex-col max-h-[90vh]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-5 py-3.5 border-b glass-chrome">
          <div className="flex items-center gap-2">
            <ShieldCheck size={16} className="text-warn" />
            <h3 className="text-sm font-semibold text-slate-800 dark:text-slate-100">
              写操作审批
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
          >
            <X size={15} />
          </button>
        </div>

        <div className="p-5 overflow-y-auto space-y-4 text-xs">
          {actionError && (
            <div className="p-2.5 rounded-lg border border-bad/40 text-bad bg-bad/10">
              {actionError}
            </div>
          )}
          {safeConfirms.length === 0 ? (
            <div className="text-slate-400 italic text-center py-6">
              暂无待审批请求
            </div>
          ) : (
            safeConfirms.map((c) => (
              <div
                key={c.confirm_id}
                className="p-3.5 rounded-lg glass-section space-y-3"
              >
                <div className="flex items-center justify-between">
                  <span className="font-mono font-semibold text-accent">
                    {c.confirm_id}
                  </span>
                  <span className="text-2xs text-warn flex items-center gap-1">
                    <Clock size={11} />
                    <span>到期: {new Date(c.expires_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>
                  </span>
                </div>

                <div className="text-slate-700 dark:text-slate-300 font-medium">
                  {c.plan_digest}
                </div>

                {c.plan_data && (
                  <pre className="p-2 rounded bg-white/70 dark:bg-white/10 border border-slate-200/60 dark:border-slate-800 font-mono text-3xs text-slate-500 overflow-x-auto max-h-32">
                    {c.plan_data}
                  </pre>
                )}

                <div className="flex items-center justify-end gap-2 pt-1 border-t border-slate-200/40 dark:border-slate-800">
                  <button
                    type="button"
                    onClick={() => handleReject(c.confirm_id)}
                    disabled={processingId === c.confirm_id}
                    className="px-3 py-1 rounded text-xs text-bad hover:bg-bad/10 transition cursor-pointer disabled:opacity-50"
                  >
                    拒绝
                  </button>
                  <button
                    type="button"
                    onClick={() => handleApprove(c.confirm_id)}
                    disabled={processingId === c.confirm_id}
                    className="px-3.5 py-1 rounded bg-accent hover:bg-accent/85 text-white font-semibold transition cursor-pointer shadow-xs disabled:opacity-50"
                  >
                    批准写入
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
};
