import React, { useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import {
  Calendar,
  Copy,
  Eye,
  Gauge,
  KeyRound,
  Loader2,
  Pencil,
  Power,
  QrCode,
  RotateCcw,
  Trash2,
  TriangleAlert,
} from 'lucide-react';
import { deleteSubOutput, resetSubOutputTraffic, rotateSubOutputToken, updateSubOutput } from '../utils/api';
import { formatBytes } from '../utils/format';
import { copyToClipboard } from '../utils/clipboard';
import type { SubProfile, SubscriptionOutput, SubscriptionSource } from '../types';

interface SubOutputCardProps {
  output: SubscriptionOutput;
  /** 用于把 profile_id 显示成方案名；列表为空时退化为「内置默认」 */
  profiles?: SubProfile[];
  sources?: SubscriptionSource[];
  onEdit: (output: SubscriptionOutput) => void;
  onChanged: () => void;
  onPreview: (output: SubscriptionOutput) => void;
}

const FORMAT_LABELS: Record<string, string> = {
  v2ray: 'v2ray (Base64)',
  clash: 'Clash',
  clash_meta: 'Clash.Meta',
  singbox: 'sing-box',
  shoes: 'Shoes',
};

export const SubOutputCard: React.FC<SubOutputCardProps> = ({
  output,
  profiles,
  sources,
  onEdit,
  onChanged,
  onPreview,
}) => {
  const [copied, setCopied] = useState(false);
  const [showQR, setShowQR] = useState(false);
  const [rotating, setRotating] = useState(false);
  const [resettingTraffic, setResettingTraffic] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [toggling, setToggling] = useState(false);
  const [error, setError] = useState('');

  const url = output.sub_url || '';

  const isOverQuota = (output.traffic_limit_bytes ?? 0) > 0 && (output.traffic_used_bytes ?? 0) >= (output.traffic_limit_bytes ?? 0);
  const isExpired = !!output.traffic_expire_at && new Date(output.traffic_expire_at).getTime() < Date.now();
  const hasTrafficManagement = (output.traffic_limit_bytes ?? 0) > 0 || !!output.traffic_expire_at || (output.traffic_reset_day ?? 0) > 0;

  const sourceIssues = React.useMemo(() => {
    if (!sources || !output.source_ids || output.source_ids.length === 0) return null;
    const referenced = output.source_ids.map((id) => sources.find((s) => s.id === id));
    const missing = referenced.filter((s) => !s).length;
    const errors = referenced.filter((s) => s && s.last_status === 'error').length;
    const disabled = referenced.filter((s) => s && !s.enabled).length;
    if (errors > 0 || missing > 0) {
      return {
        type: 'error' as const,
        text: missing > 0 ? `${errors + missing} 个源异常或缺失` : `${errors} 个源抓取异常`,
      };
    }
    if (disabled > 0) {
      return { type: 'warn' as const, text: `${disabled} 个源已停用` };
    }
    return null;
  }, [sources, output.source_ids]);

  const handleCopy = async () => {
    if (!url) return;
    const ok = await copyToClipboard(url);
    if (ok) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  const handleRotate = async () => {
    if (
      !window.confirm(
        '重置 Token 后旧订阅链接将立即失效，已导入的客户端需要重新订阅。确定继续？'
      )
    ) {
      return;
    }
    setRotating(true);
    setError('');
    try {
      await rotateSubOutputToken(output.id);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '重置 Token 失败');
    } finally {
      setRotating(false);
    }
  };

  const handleToggle = async () => {
    setToggling(true);
    setError('');
    try {
      await updateSubOutput(output.id, { enabled: !output.enabled });
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '切换状态失败');
    } finally {
      setToggling(false);
    }
  };

  const handleDelete = async () => {
    if (!window.confirm(`确定删除输出订阅「${output.name}」？`)) return;
    setDeleting(true);
    setError('');
    try {
      await deleteSubOutput(output.id);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '删除失败');
    } finally {
      setDeleting(false);
    }
  };

  const handleResetTraffic = async () => {
    if (!window.confirm(`确定要重置订阅「${output.name}」的已用流量统计吗？`)) {
      return;
    }
    setResettingTraffic(true);
    setError('');
    try {
      await resetSubOutputTraffic(output.id);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '重置流量失败');
    } finally {
      setResettingTraffic(false);
    }
  };

  return (
    <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-4 space-y-3 shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">{output.name}</span>
            <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
              {FORMAT_LABELS[output.format] || output.format}
            </span>
            {isOverQuota && (
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-rose-50 dark:bg-rose-950/60 border border-rose-200 dark:border-rose-900/40 text-rose-600 dark:text-rose-400 font-semibold shrink-0">
                已超额
              </span>
            )}
            {isExpired && (
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-rose-50 dark:bg-rose-950/60 border border-rose-200 dark:border-rose-900/40 text-rose-600 dark:text-rose-400 font-semibold shrink-0">
                已到期
              </span>
            )}
            {!output.enabled && (
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-500 dark:text-slate-400 font-medium shrink-0">
                已停用
              </span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-slate-600 dark:text-slate-400 mt-1">
            <span className="tabular-nums flex items-center gap-1.5">
              <span>
                源 <span className="text-slate-900 dark:text-slate-200 font-semibold">{output.source_ids?.length ?? 0}</span> 个
              </span>
              {sourceIssues && (
                <span
                  title={sourceIssues.text}
                  className={`inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-medium border ${
                    sourceIssues.type === 'error'
                      ? 'text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border-rose-200 dark:border-rose-900/40'
                      : 'text-amber-600 dark:text-amber-400 bg-slate-50 dark:bg-slate-900 border-amber-200 dark:border-amber-800/40'
                  }`}
                >
                  <TriangleAlert size={10} />
                  <span>{sourceIssues.text}</span>
                </span>
              )}
            </span>
            <span className="tabular-nums">
              规则 <span className="text-slate-900 dark:text-slate-200 font-semibold">全局生效</span>
            </span>
            <span className="tabular-nums">
              分流{' '}
              <span className="text-slate-900 dark:text-slate-200 font-semibold">
                {(() => {
                  const p = profiles?.find((item) => item.id === output.profile_id);
                  if (p) return p.name;
                  if (output.profile_id) return '自定义分流';
                  return profiles && profiles.length > 0 ? `${profiles[0].name} (默认)` : '内置默认';
                })()}
              </span>
            </span>
            <span className="tabular-nums">
              命中 <span className="text-slate-900 dark:text-slate-200 font-semibold">{output.hit_count}</span> 次
            </span>
            <span className="tabular-nums">缓存 <span className="text-slate-800 dark:text-slate-300 font-mono">{output.cache_ttl_sec}s</span></span>
          </div>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          <button
            onClick={() => onPreview(output)}
            title="预览转换结果"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Eye size={13} />
          </button>
          <button
            onClick={handleToggle}
            disabled={toggling}
            title={output.enabled ? '停用' : '启用'}
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-amber-600 dark:hover:text-amber-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {toggling ? <Loader2 size={13} className="animate-spin" /> : <Power size={13} />}
          </button>
          {hasTrafficManagement && (
            <button
              onClick={handleResetTraffic}
              disabled={resettingTraffic}
              title="重置已用流量统计"
              className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
            >
              {resettingTraffic ? <Loader2 size={13} className="animate-spin" /> : <RotateCcw size={13} />}
            </button>
          )}
          <button
            onClick={onEdit.bind(null, output)}
            title="编辑"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Pencil size={13} />
          </button>
          <button
            onClick={handleRotate}
            disabled={rotating}
            title="重置 Token（旧链接立即失效）"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-amber-600 dark:hover:text-amber-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {rotating ? <Loader2 size={13} className="animate-spin" /> : <KeyRound size={13} />}
          </button>
          <button
            onClick={handleDelete}
            disabled={deleting}
            title="删除"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {deleting ? <Loader2 size={13} className="animate-spin" /> : <Trash2 size={13} />}
          </button>
        </div>
      </div>

      {hasTrafficManagement && (
        <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2 text-xs">
          <div className="flex items-center justify-between text-2xs font-normal text-slate-600 dark:text-slate-400">
            <span className="flex items-center gap-1.5">
              <Gauge size={12} className="text-slate-400 shrink-0" />
              <span>流量配额：</span>
              <span className="font-mono font-medium text-slate-900 dark:text-slate-100 tabular-nums">
                {formatBytes(output.traffic_used_bytes || 0)}
              </span>
              <span>/</span>
              <span className="font-mono tabular-nums">
                {(output.traffic_limit_bytes ?? 0) > 0 ? formatBytes(output.traffic_limit_bytes!) : '不限'}
              </span>
              {(output.traffic_limit_bytes ?? 0) > 0 && (
                <span className="text-slate-400 font-mono tabular-nums">
                  ({Math.min(100, Math.round(((output.traffic_used_bytes || 0) / output.traffic_limit_bytes!) * 100))}%)
                </span>
              )}
            </span>
            <div className="flex items-center gap-2">
              {output.traffic_reset_day ? (
                <span className="text-slate-400 dark:text-slate-500">
                  每月 {output.traffic_reset_day} 号重置
                </span>
              ) : null}
              {output.traffic_expire_at && (
                <span className={`flex items-center gap-0.5 ${isExpired ? 'text-rose-600 dark:text-rose-400 font-medium' : 'text-slate-400 dark:text-slate-500'}`}>
                  <Calendar size={11} />
                  <span>到期: {output.traffic_expire_at.split('T')[0]}</span>
                </span>
              )}
            </div>
          </div>
          {(output.traffic_limit_bytes ?? 0) > 0 && (
            <div className="w-full h-1 bg-slate-200 dark:bg-slate-800 rounded-full overflow-hidden">
              <div
                className={`h-full transition-[width] duration-150 ease-out rounded-full ${
                  isOverQuota
                    ? 'bg-rose-500'
                    : ((output.traffic_used_bytes || 0) / output.traffic_limit_bytes!) >= 0.8
                    ? 'bg-amber-500'
                    : 'bg-slate-600 dark:bg-slate-300'
                }`}
                style={{
                  width: `${Math.min(100, Math.round(((output.traffic_used_bytes || 0) / output.traffic_limit_bytes!) * 100))}%`,
                }}
              />
            </div>
          )}
        </div>
      )}

      <div className="flex items-center gap-2">
        <div className="flex-1 min-w-0 bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2">
          <code className="text-xs font-mono text-slate-800 dark:text-slate-200 font-normal truncate block select-all" title={url}>
            {url || '链接生成中...'}
          </code>
        </div>
        <button
          onClick={handleCopy}
          disabled={!url}
          title="复制订阅链接"
          className={`px-3 py-2 rounded-lg text-xs font-medium transition flex items-center gap-1.5 disabled:opacity-50 cursor-pointer shadow-xs ${
            copied ? 'bg-emerald-600 text-white' : 'bg-sky-500 hover:bg-sky-600 text-white'
          }`}
        >
          <Copy size={12} />
          <span className="hidden sm:inline">{copied ? '已复制' : '复制'}</span>
        </button>
        <button
          onClick={() => setShowQR((v) => !v)}
          title="显示二维码"
          className="p-2 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
        >
          <QrCode size={13} />
        </button>
      </div>

      {showQR && url && (
        <div className="bg-white p-3 rounded-lg inline-block my-1 border border-slate-200 shadow-xs">
          <QRCodeSVG value={url} size={180} level="M" />
        </div>
      )}

      <p className="text-2xs text-slate-600 dark:text-slate-400 flex items-start gap-1">
        <TriangleAlert size={11} className="mt-0.5 shrink-0 text-amber-500 dark:text-amber-400" />
        <span>
          链接即凭据，任何人拿到都可拉取。客户端按 User-Agent 自动适配格式，也可追加
          <code className="font-mono text-slate-800 dark:text-slate-300 bg-slate-100 dark:bg-slate-800 px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">/clash</code>、
          <code className="font-mono text-slate-800 dark:text-slate-300 bg-slate-100 dark:bg-slate-800 px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">/singbox</code>、
          <code className="font-mono text-slate-800 dark:text-slate-300 bg-slate-100 dark:bg-slate-800 px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">/shoes</code> 或
          <code className="font-mono text-slate-800 dark:text-slate-300 bg-slate-100 dark:bg-slate-800 px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">?format=clash</code> 强制指定。
        </span>
      </p>

      {error && (
        <div className="text-xs text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-3 py-2 font-medium">
          {error}
        </div>
      )}
    </div>
  );
};