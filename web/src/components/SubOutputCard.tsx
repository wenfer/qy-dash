import React, { useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import {
  Copy,
  Eye,
  KeyRound,
  Loader2,
  Pencil,
  Power,
  QrCode,
  Trash2,
  TriangleAlert,
} from 'lucide-react';
import { deleteSubOutput, rotateSubOutputToken, updateSubOutput } from '../utils/api';
import type { SubProfile, SubscriptionOutput } from '../types';

interface SubOutputCardProps {
  output: SubscriptionOutput;
  /** 用于把 profile_id 显示成方案名；列表为空时退化为「内置默认」 */
  profiles?: SubProfile[];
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
  onEdit,
  onChanged,
  onPreview,
}) => {
  const [copied, setCopied] = useState(false);
  const [showQR, setShowQR] = useState(false);
  const [rotating, setRotating] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [toggling, setToggling] = useState(false);
  const [error, setError] = useState('');

  const url = output.sub_url || '';

  const handleCopy = () => {
    if (!url) return;
    navigator.clipboard.writeText(url);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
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

  return (
    <div className="bg-slate-950/40 border border-slate-800 rounded-lg p-4 space-y-3">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="text-sm font-medium text-slate-200 truncate">{output.name}</span>
            <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-800 border border-slate-700 text-slate-400 shrink-0">
              {FORMAT_LABELS[output.format] || output.format}
            </span>
            {!output.enabled && (
              <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-800 border border-slate-700 text-amber-400 shrink-0">
                已停用
              </span>
            )}
          </div>
          <div className="flex items-center gap-3 text-[11px] text-slate-400 mt-1">
            <span className="tabular-nums">
              {/* 后端已用 nonNilStrings 兜底不会返回 null，
                  这里用 ?. 再兜一层：单个 null 字段不该让整张卡片白屏。 */}
              源 <span className="text-slate-300">{output.source_ids?.length ?? 0}</span> 个
            </span>
            <span className="tabular-nums">
              规则 <span className="text-slate-300">{output.rule_ids?.length ?? 0}</span> 条
            </span>
            <span className="tabular-nums">
              分流{' '}
              <span className="text-slate-300">
                {output.profile_id
                  ? profiles?.find((p) => p.id === output.profile_id)?.name || '已删除'
                  : '内置默认'}
              </span>
            </span>
            <span className="tabular-nums">
              命中 <span className="text-slate-300">{output.hit_count}</span> 次
            </span>
            <span className="tabular-nums">缓存 {output.cache_ttl_sec}s</span>
          </div>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          <button
            onClick={() => onPreview(output)}
            title="预览转换结果"
            className="p-1.5 rounded-md text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition cursor-pointer"
          >
            <Eye size={13} />
          </button>
          <button
            onClick={handleToggle}
            disabled={toggling}
            title={output.enabled ? '停用' : '启用'}
            className="p-1.5 rounded-md text-slate-400 hover:text-amber-400 hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {toggling ? <Loader2 size={13} className="animate-spin" /> : <Power size={13} />}
          </button>
          <button
            onClick={onEdit.bind(null, output)}
            title="编辑"
            className="p-1.5 rounded-md text-slate-400 hover:text-sky-400 hover:bg-slate-800 transition cursor-pointer"
          >
            <Pencil size={13} />
          </button>
          <button
            onClick={handleRotate}
            disabled={rotating}
            title="重置 Token（旧链接立即失效）"
            className="p-1.5 rounded-md text-slate-400 hover:text-amber-400 hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {rotating ? <Loader2 size={13} className="animate-spin" /> : <KeyRound size={13} />}
          </button>
          <button
            onClick={handleDelete}
            disabled={deleting}
            title="删除"
            className="p-1.5 rounded-md text-slate-400 hover:text-rose-400 hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {deleting ? <Loader2 size={13} className="animate-spin" /> : <Trash2 size={13} />}
          </button>
        </div>
      </div>

      <div className="flex items-center gap-2">
        <div className="flex-1 min-w-0 bg-slate-900 border border-slate-800 rounded-lg px-3 py-2">
          <code className="text-[11px] font-mono text-sky-400/90 truncate block" title={url}>
            {url || '链接生成中...'}
          </code>
        </div>
        <button
          onClick={handleCopy}
          disabled={!url}
          title="复制订阅链接"
          className={`px-3 py-2 rounded-lg text-xs font-medium transition flex items-center gap-1.5 disabled:opacity-50 cursor-pointer ${
            copied ? 'bg-emerald-600 text-white' : 'bg-sky-600 hover:bg-sky-500 text-white'
          }`}
        >
          <Copy size={12} />
          <span className="hidden sm:inline">{copied ? '已复制' : '复制'}</span>
        </button>
        <button
          onClick={() => setShowQR((v) => !v)}
          title="显示二维码"
          className="p-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 transition cursor-pointer"
        >
          <QrCode size={13} />
        </button>
      </div>

      {showQR && url && (
        <div className="bg-white p-3.5 rounded-md inline-block my-1">
          <QRCodeSVG value={url} size={180} level="M" />
        </div>
      )}

      <p className="text-[10px] text-slate-500 flex items-start gap-1">
        <TriangleAlert size={11} className="mt-0.5 shrink-0" />
        <span>
          链接即凭据，任何人拿到都可拉取。客户端按 User-Agent 自动适配格式，也可追加
          <code className="font-mono text-slate-400">/clash</code>、
          <code className="font-mono text-slate-400">/singbox</code>、
          <code className="font-mono text-slate-400">/shoes</code> 或
          <code className="font-mono text-slate-400">?format=clash</code> 强制指定。
        </span>
      </p>

      {error && (
        <div className="text-[11px] text-rose-400 bg-rose-500/10 border border-rose-500/20 rounded px-2.5 py-1.5">
          {error}
        </div>
      )}
    </div>
  );
};