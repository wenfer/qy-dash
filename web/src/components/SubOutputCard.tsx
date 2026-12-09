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
import { confirmAction } from '../utils/feedback';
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
    const formatNames = (names: string[]) =>
      names.length > 2 ? `${names.slice(0, 2).join('、')} 等` : names.join('、');

    const missingIds: string[] = [];
    const errorSources: SubscriptionSource[] = [];
    const disabledSources: SubscriptionSource[] = [];

    for (const id of output.source_ids) {
      const found = sources.find((s) => s.id === id);
      if (!found) {
        missingIds.push(id);
        continue;
      }
      if (found.last_status === 'error') {
        errorSources.push(found);
      } else if (!found.enabled) {
        disabledSources.push(found);
      }
    }

    const problemCount = errorSources.length + missingIds.length;
    if (problemCount > 0) {
      const names = [
        ...errorSources.map((s) => s.name),
        ...missingIds.map((id) => id.slice(0, 8)),
      ];
      let text: string;
      if (problemCount === 1 && errorSources.length === 1) {
        text = `抓取异常：${errorSources[0].name}`;
      } else if (problemCount === 1 && missingIds.length === 1) {
        text = `源缺失：${missingIds[0].slice(0, 8)}`;
      } else {
        text = `${problemCount} 个源${missingIds.length > 0 ? '异常或缺失' : '抓取异常'}：${formatNames(names)}`;
      }
      const detail = [
        ...errorSources.map(
          (s) => `${s.name}${!s.enabled ? '（已停用）' : ''}：${s.last_error || '抓取失败'}`
        ),
        ...missingIds.map((id) => `源已缺失：${id}`),
      ].join('\n');
      return { type: 'error' as const, text, detail };
    }

    if (disabledSources.length > 0) {
      const names = disabledSources.map((s) => s.name);
      const text =
        disabledSources.length === 1
          ? `已停用：${disabledSources[0].name}`
          : `${disabledSources.length} 个源已停用：${formatNames(names)}`;
      const detail = `已停用源：${names.join('、')}`;
      return { type: 'warn' as const, text, detail };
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
    const confirmed = await confirmAction({
      title: '重置订阅链接',
      message: '重置 Token 后旧订阅链接会立即失效，客户端需要重新订阅。',
      confirmLabel: '重置',
      destructive: true,
    });
    if (!confirmed) {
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
    const confirmed = await confirmAction({
      title: '删除输出订阅',
      message: `删除输出订阅“${output.name}”后无法恢复。`,
      confirmLabel: '删除',
      destructive: true,
    });
    if (!confirmed) return;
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
    const confirmed = await confirmAction({
      title: '重置流量统计',
      message: `确定清零订阅“${output.name}”的已用流量统计吗？`,
      confirmLabel: '重置',
      destructive: true,
    });
    if (!confirmed) {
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
    <div className="glass-modal rounded-lg p-4 space-y-3 shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">{output.name}</span>
            <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
              {FORMAT_LABELS[output.format] || output.format}
            </span>
            {isOverQuota && (
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-bad/10 border border-bad/25 text-bad font-semibold shrink-0">
                已超额
              </span>
            )}
            {isExpired && (
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-bad/10 border border-bad/25 text-bad font-semibold shrink-0">
                已到期
              </span>
            )}
            {!output.enabled && (
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] border border-slate-200 dark:border-slate-700 text-slate-500 dark:text-slate-400 font-medium shrink-0">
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
                  title={sourceIssues.detail}
                  className={`inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-medium border max-w-[260px] ${
                    sourceIssues.type === 'error'
                      ? 'text-bad bg-white/50 dark:bg-white/[0.05] border-bad/25'
                      : 'text-warn bg-white/50 dark:bg-white/[0.05] border-warn/25'
                  }`}
                >
                  <TriangleAlert size={10} className="shrink-0" />
                  <span className="truncate">{sourceIssues.text}</span>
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
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Eye size={13} />
          </button>
          <button
            onClick={handleToggle}
            disabled={toggling}
            title={output.enabled ? '停用' : '启用'}
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-warn hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {toggling ? <Loader2 size={13} className="animate-spin" /> : <Power size={13} />}
          </button>
          {hasTrafficManagement && (
            <button
              onClick={handleResetTraffic}
              disabled={resettingTraffic}
              title="重置已用流量统计"
              className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
            >
              {resettingTraffic ? <Loader2 size={13} className="animate-spin" /> : <RotateCcw size={13} />}
            </button>
          )}
          <button
            onClick={onEdit.bind(null, output)}
            title="编辑"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Pencil size={13} />
          </button>
          <button
            onClick={handleRotate}
            disabled={rotating}
            title="重置 Token（旧链接立即失效）"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-warn hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {rotating ? <Loader2 size={13} className="animate-spin" /> : <KeyRound size={13} />}
          </button>
          <button
            onClick={handleDelete}
            disabled={deleting}
            title="删除"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-bad hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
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
                <span className={`flex items-center gap-0.5 ${isExpired ? 'text-bad font-medium' : 'text-slate-400 dark:text-slate-500'}`}>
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
                    ? 'bg-bad'
                    : ((output.traffic_used_bytes || 0) / output.traffic_limit_bytes!) >= 0.8
                    ? 'bg-warn'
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
        <div className="flex-1 min-w-0 bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2">
          <code className="text-xs font-mono text-slate-800 dark:text-slate-200 font-normal truncate block select-all" title={url}>
            {url || '链接生成中...'}
          </code>
        </div>
        <button
          onClick={handleCopy}
          disabled={!url}
          title="复制订阅链接"
          className={`px-3 py-2 rounded-lg text-xs font-medium transition flex items-center gap-1.5 disabled:opacity-50 cursor-pointer shadow-xs ${
            copied ? 'bg-ok text-white' : 'bg-accent hover:bg-accent/85 text-white'
          }`}
        >
          <Copy size={12} />
          <span className="hidden sm:inline">{copied ? '已复制' : '复制'}</span>
        </button>
        <button
          onClick={() => setShowQR((v) => !v)}
          title="显示二维码"
          className="p-2 rounded-lg bg-white/70 dark:bg-white/10 hover:bg-white/90 dark:hover:bg-white/15 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
        >
          <QrCode size={13} />
        </button>
      </div>

      {showQR && url && (
        <div className="bg-white p-3 rounded-lg inline-block my-1 border border-slate-200 shadow-xs">
          <QRCodeSVG value={url} size={180} level="M" />
        </div>
      )}

      <p className="text-2xs text-slate-500 dark:text-slate-400">
        按 User-Agent 自动适配格式，或追加
        <code className="font-mono text-slate-800 dark:text-slate-300 bg-white/55 dark:bg-white/[0.08] px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">/clash</code>、
        <code className="font-mono text-slate-800 dark:text-slate-300 bg-white/55 dark:bg-white/[0.08] px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">/singbox</code>、
        <code className="font-mono text-slate-800 dark:text-slate-300 bg-white/55 dark:bg-white/[0.08] px-1 py-0.5 mx-0.5 rounded-sm border border-slate-200 dark:border-slate-700">/shoes</code>
      </p>

      {error && (
        <div className="text-xs text-bad bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-3 py-2 font-medium">
          {error}
        </div>
      )}
    </div>
  );
};