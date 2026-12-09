import React, { useState, useEffect, useCallback } from 'react';
import { X, Copy, Check, ExternalLink, ArrowUpCircle } from 'lucide-react';
import { PortForwardSession, ServerWithStats } from '../types';
import { ApiError, createPortForward, listPortForwards, revokePortForward } from '../utils/api';
import { isServerOnline } from '../utils/format';
import { maskHost } from '../utils/privacy';
import { copyToClipboard } from '../utils/clipboard';
import { showToast } from '../utils/feedback';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface PortForwardModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  onUpgradeAgent?: (item: ServerWithStats) => void;
  privacyMode?: boolean;
}

const DURATION_OPTIONS = [
  { label: '15分钟', value: 15 },
  { label: '1小时', value: 60 },
  { label: '6小时', value: 360 },
  { label: '24小时', value: 1440 },
];

function remainingMinutesLabel(expiresAt: string): string {
  const diffMs = new Date(expiresAt).getTime() - Date.now();
  const mins = Math.max(1, Math.ceil(diffMs / 60000));
  return `${mins} 分钟后过期`;
}

export const PortForwardModal: React.FC<PortForwardModalProps> = ({
  isOpen,
  onClose,
  item,
  onUpgradeAgent,
  privacyMode = false,
}) => {
  const [portInput, setPortInput] = useState('8080');
  const [scheme, setScheme] = useState<'http' | 'https'>('http');
  const [durationMinutes, setDurationMinutes] = useState(60);
  const [mappings, setMappings] = useState<PortForwardSession[]>([]);
  const [creating, setCreating] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [needsUpgrade, setNeedsUpgrade] = useState(false);
  const [copiedToken, setCopiedToken] = useState<string | null>(null);

  const backdropProps = useModalBackdrop(onClose, isOpen);
  const server = item?.server;
  const online = server ? isServerOnline(server) : false;
  const noTunnel = Boolean(server?.stealth_report && server?.stealth_no_tunnel);

  const fetchMappings = useCallback(async () => {
    if (!server) return;
    try {
      const list = await listPortForwards(server.id);
      setMappings(list);
    } catch {
      // Ignore transient poll errors
    }
  }, [server?.id]);

  useEffect(() => {
    if (!isOpen || !server) {
      setErrorMsg(null);
      setNeedsUpgrade(false);
      setCopiedToken(null);
      return;
    }
    fetchMappings();
    const timer = window.setInterval(fetchMappings, 15000);
    return () => window.clearInterval(timer);
  }, [isOpen, server?.id, fetchMappings]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!server) return;
    const portNum = Number.parseInt(portInput.trim(), 10);
    if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
      setErrorMsg('端口号必须在 1–65535 之间');
      return;
    }
    setCreating(true);
    setErrorMsg(null);
    setNeedsUpgrade(false);
    try {
      await createPortForward(server.id, {
        port: portNum,
        scheme,
        duration_minutes: durationMinutes,
      });
      await fetchMappings();
    } catch (err: any) {
      if (err instanceof ApiError && err.code === 'agent_upgrade_required') {
        setNeedsUpgrade(true);
        setErrorMsg('当前节点探针版本不支持端口映射');
      } else {
        setErrorMsg(err?.message || '创建映射失败');
      }
    } finally {
      setCreating(false);
    }
  };

  const handleStop = async (token: string) => {
    if (!server) return;
    try {
      await revokePortForward(server.id, token);
      await fetchMappings();
    } catch (err: any) {
      showToast(err?.message || '停止映射失败', 'error');
    }
  };

  const handleCopy = async (token: string, url: string) => {
    const ok = await copyToClipboard(url);
    if (ok) {
      setCopiedToken(token);
      window.setTimeout(() => {
        setCopiedToken((prev) => (prev === token ? null : prev));
      }, 2000);
    }
  };

  if (!isOpen || !item || !server) return null;

  const displayHost = server.host ? (privacyMode ? maskHost(server.host) : server.host) : '';
  const blockedNotice = !online
    ? '主机已离线'
    : noTunnel
    ? '已开启无长连模式，无法创建端口映射'
    : errorMsg;

  return (
    <div
      className="fixed inset-0 z-[60] glass-backdrop flex items-center justify-center p-3 sm:p-4"
      {...backdropProps}
    >
      <div className="glass-modal rounded-xl max-w-2xl w-full flex flex-col overflow-hidden animate-in fade-in zoom-in-95 duration-150 max-h-[88vh]">
        {/* Header */}
        <div className="px-5 py-3.5 border-b glass-chrome flex items-center justify-between gap-3">
          <div className="min-w-0">
            <h3 className="text-sm font-bold text-slate-900 dark:text-white">临时端口映射</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 font-mono truncate mt-0.5">
              {server.name}
              {displayHost ? ` (${displayHost})` : ''}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭"
            className="p-1.5 rounded-full text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer shrink-0"
          >
            <X size={16} />
          </button>
        </div>

        <div className="p-5 overflow-y-auto space-y-4 text-xs">
          {/* Create Form */}
          <form
            onSubmit={handleCreate}
            className="p-4 rounded-lg bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 space-y-3"
          >
            <div className="flex flex-wrap items-center gap-4">
              <div className="flex items-center gap-2">
                <label className="font-medium text-slate-700 dark:text-slate-200">端口</label>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={portInput}
                  onChange={(e) => setPortInput(e.target.value)}
                  disabled={!online || noTunnel}
                  className="w-24 px-2.5 py-1.5 rounded-md font-mono bg-white/80 dark:bg-slate-900/70 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white focus:outline-none focus:border-accent"
                />
              </div>

              <div className="flex items-center gap-2">
                <span className="font-medium text-slate-700 dark:text-slate-200">协议</span>
                <div className="inline-flex rounded-md border border-slate-200 dark:border-slate-700 overflow-hidden">
                  {(['http', 'https'] as const).map((proto) => (
                    <button
                      key={proto}
                      type="button"
                      onClick={() => setScheme(proto)}
                      className={`px-3 py-1 font-medium uppercase transition cursor-pointer ${
                        scheme === proto
                          ? 'bg-accent text-white'
                          : 'bg-white/70 dark:bg-white/5 text-slate-600 dark:text-slate-300'
                      }`}
                    >
                      {proto.toUpperCase()}
                    </button>
                  ))}
                </div>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2 flex-wrap">
                <span className="font-medium text-slate-700 dark:text-slate-200">时长</span>
                <div className="flex items-center gap-1.5 flex-wrap">
                  {DURATION_OPTIONS.map((opt) => (
                    <button
                      key={opt.value}
                      type="button"
                      onClick={() => setDurationMinutes(opt.value)}
                      className={`px-2.5 py-1 rounded-md border transition cursor-pointer ${
                        durationMinutes === opt.value
                          ? 'bg-accent/15 border-accent/35 text-accent font-medium'
                          : 'bg-white/70 dark:bg-white/5 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300'
                      }`}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              </div>

              <button
                type="submit"
                disabled={!online || noTunnel || creating}
                className="px-4 py-1.5 rounded-md bg-accent hover:bg-accent/90 text-white font-medium transition cursor-pointer disabled:opacity-45"
              >
                创建映射
              </button>
            </div>

            {blockedNotice && (
              <div className="pt-1 flex items-center justify-between gap-2 text-bad">
                <span>{blockedNotice}</span>
                {needsUpgrade && onUpgradeAgent && (
                  <button
                    type="button"
                    onClick={() => {
                      onClose();
                      onUpgradeAgent(item);
                    }}
                    className="px-2.5 py-1 rounded-full bg-warn/15 hover:bg-warn/25 text-warn border border-warn/30 font-medium inline-flex items-center gap-1 cursor-pointer shrink-0"
                  >
                    <ArrowUpCircle size={13} />
                    <span>更新探针</span>
                  </button>
                )}
              </div>
            )}
          </form>

          {/* Active Forward Mappings */}
          {mappings.map((m) => (
            <div
              key={m.token}
              className="p-3.5 rounded-lg bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 space-y-2"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 font-mono">
                  <span className="font-semibold text-slate-900 dark:text-white">:{m.port}</span>
                  <span className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-white/10 text-slate-600 dark:text-slate-300 uppercase">
                    {m.scheme}
                  </span>
                </div>
                <span className="text-slate-500 dark:text-slate-400">
                  {remainingMinutesLabel(m.expires_at)}
                  {m.active_connections > 0 ? ` · ${m.active_connections}连接` : ''}
                </span>
              </div>

              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={m.url}
                  onFocus={(e) => e.currentTarget.select()}
                  className="flex-1 min-w-0 px-2.5 py-1.5 rounded-md font-mono bg-white/80 dark:bg-slate-900/70 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 focus:outline-none"
                />
                <a
                  href={m.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="px-2.5 py-1.5 rounded-md glass-btn text-accent font-medium inline-flex items-center gap-1 shrink-0"
                >
                  <ExternalLink size={12} />
                  <span>打开</span>
                </a>
                <button
                  type="button"
                  onClick={() => handleCopy(m.token, m.url)}
                  className="px-2.5 py-1.5 rounded-md glass-btn text-slate-700 dark:text-slate-200 font-medium inline-flex items-center gap-1 cursor-pointer shrink-0"
                >
                  {copiedToken === m.token ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                  <span>{copiedToken === m.token ? '已复制' : '复制'}</span>
                </button>
                <button
                  type="button"
                  onClick={() => handleStop(m.token)}
                  className="px-2.5 py-1.5 rounded-md glass-btn text-bad font-medium cursor-pointer shrink-0"
                >
                  停止
                </button>
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
};
