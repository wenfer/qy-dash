import React, { useState } from 'react';
import { AlertCircle, Check, Copy, Database, Edit3, ExternalLink, Eye, EyeOff, Globe, Loader2, RotateCw, Trash2 } from 'lucide-react';
import { deleteSubSource, getSubSourceURL, refreshSubSource } from '../utils/api';
import type { SubscriptionSource } from '../types';
import { SubTrafficInfo } from './SubTrafficInfo';

interface SubSourceCardProps {
  source: SubscriptionSource;
  onEdit: (source: SubscriptionSource) => void;
  onChanged: () => void;
  onPreview: (source: SubscriptionSource) => void;
  onViewNodes?: (sourceId: string) => void;
}

/** 状态灯语义：绿=正常、琥珀=进行中、灰=从未拉取、红=失败 */
function statusMeta(source: SubscriptionSource): { dot: string; text: string } {
  if (source.last_status === 'ok') return { dot: 'bg-emerald-400', text: '正常' };
  if (source.last_status === 'error') return { dot: 'bg-rose-400', text: '失败' };
  return { dot: 'bg-slate-500', text: '未拉取' };
}

function formatTime(value?: string): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('zh-CN', { hour12: false });
}

/** 相对时间，避免长列表里绝对时间难比较 */
function relativeTime(value?: string): string {
  if (!value) return '';
  const d = new Date(value).getTime();
  if (Number.isNaN(d)) return '';
  const diff = Date.now() - d;
  const mins = Math.floor(diff / 60000);
  if (mins < 1) return '刚刚';
  if (mins < 60) return `${mins} 分钟前`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours} 小时前`;
  return `${Math.floor(hours / 24)} 天前`;
}

export const SubSourceCard: React.FC<SubSourceCardProps> = ({
  source,
  onEdit,
  onChanged,
  onPreview,
  onViewNodes,
}) => {
  const [deleting, setDeleting] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);
  const [showPlain, setShowPlain] = useState(false);
  const [plainUrl, setPlainUrl] = useState<string | null>(null);
  const [loadingUrl, setLoadingUrl] = useState(false);
  const status = statusMeta(source);

  const isBuiltin = source.source_type === 'builtin_xray';

  const fetchPlainUrl = async (): Promise<string> => {
    if (plainUrl) return plainUrl;
    setLoadingUrl(true);
    try {
      const res = await getSubSourceURL(source.id);
      setPlainUrl(res.url);
      return res.url;
    } finally {
      setLoadingUrl(false);
    }
  };

  const handleCopyUrl = async () => {
    if (isBuiltin) return;
    setError('');
    try {
      const urlToCopy = await fetchPlainUrl();
      if (!urlToCopy) {
        throw new Error('未配置上游 URL');
      }
      await navigator.clipboard.writeText(urlToCopy);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (e) {
      setError(e instanceof Error ? e.message : '复制失败');
    }
  };

  const handleToggleReveal = async () => {
    if (isBuiltin) return;
    if (showPlain) {
      setShowPlain(false);
      return;
    }
    setError('');
    try {
      await fetchPlainUrl();
      setShowPlain(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : '获取完整 URL 失败');
    }
  };

  const handleRefresh = async () => {
    setRefreshing(true);
    setError('');
    try {
      await refreshSubSource(source.id);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '刷新订阅源失败');
    } finally {
      setRefreshing(false);
    }
  };

  const handleDelete = async () => {
    if (!window.confirm(`确定删除订阅源「${source.name}」？`)) return;
    setDeleting(true);
    setError('');
    try {
      await deleteSubSource(source.id);
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '删除失败');
    } finally {
      setDeleting(false);
    }
  };

  return (
    <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg p-4 space-y-3 shadow-xs dark:shadow-[0_2px_8px_rgba(0,0,0,0.35)] hover:border-slate-300 dark:hover:border-slate-650 transition-colors">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-start gap-2.5 min-w-0">
          {/* 状态由颜色 + 文字共同表达；刷新中另有明确文案，无需脉冲动效 */}
          <div
            className={`mt-1.5 w-1.5 h-1.5 rounded-full shrink-0 ${status.dot}`}
            title={status.text}
          />
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">{source.name}</span>
              <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 shrink-0 font-medium">
                {isBuiltin ? '内置' : source.format}
              </span>
              {!source.enabled && (
                <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-500 dark:text-slate-400 shrink-0 font-medium">
                  已停用
                </span>
              )}
            </div>
            <div className="flex items-center gap-1.5 mt-1 text-xs text-slate-600 dark:text-slate-400 min-w-0">
              {isBuiltin ? <Database size={11} className="shrink-0" /> : <Globe size={11} className="shrink-0" />}
              <span
                className="font-mono text-slate-800 dark:text-slate-300 truncate select-all"
                title={isBuiltin ? 'xray_nodes.share_link' : (showPlain && plainUrl ? plainUrl : source.url_masked || '未配置 URL')}
              >
                {isBuiltin
                  ? 'xray_nodes.share_link'
                  : showPlain && plainUrl
                  ? plainUrl
                  : source.url_masked || '未配置 URL'}
              </span>
              {!isBuiltin && (
                <div className="flex items-center gap-1 shrink-0 ml-1">
                  <button
                    type="button"
                    onClick={handleToggleReveal}
                    disabled={loadingUrl}
                    title={showPlain ? '隐藏完整链接' : '查看完整链接'}
                    className="p-0.5 rounded text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                  >
                    {loadingUrl ? (
                      <Loader2 size={11} className="animate-spin" />
                    ) : showPlain ? (
                      <EyeOff size={11} />
                    ) : (
                      <Eye size={11} />
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={handleCopyUrl}
                    disabled={loadingUrl}
                    title={copied ? '已复制' : '复制完整链接'}
                    className="p-0.5 rounded text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                  >
                    {copied ? <Check size={11} className="text-emerald-500" /> : <Copy size={11} />}
                  </button>
                </div>
              )}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {!isBuiltin && (
            <button
              onClick={handleCopyUrl}
              disabled={loadingUrl}
              title={copied ? '已复制订阅链接' : '复制订阅链接'}
              className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
            >
              {loadingUrl ? (
                <Loader2 size={13} className="animate-spin" />
              ) : copied ? (
                <Check size={13} className="text-emerald-500" />
              ) : (
                <Copy size={13} />
              )}
            </button>
          )}
          <button
            onClick={handleRefresh}
            disabled={refreshing}
            title="立即拉取并刷新节点"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {refreshing ? <Loader2 size={13} className="animate-spin" /> : <RotateCw size={13} />}
          </button>
          <button
            onClick={() => onPreview(source)}
            title="试拉取并预览解析结果"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Eye size={13} />
          </button>
          <button
            onClick={onEdit.bind(null, source)}
            title="编辑"
            className="p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Edit3 size={13} />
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

      <div className="flex items-center gap-4 text-xs text-slate-600 dark:text-slate-400 pl-4">
        {onViewNodes && !isBuiltin ? (
          <button
            type="button"
            onClick={() => onViewNodes(source.id)}
            className="tabular-nums hover:text-sky-600 dark:hover:text-sky-400 cursor-pointer flex items-center gap-1 group text-left"
            title="点击跳转至节点池查看该源所有节点"
          >
            <span>节点</span>
            <span className="text-slate-900 dark:text-slate-100 font-semibold group-hover:text-sky-600 dark:group-hover:text-sky-400 underline underline-offset-2">
              {source.node_count}
            </span>
            <ExternalLink size={11} className="text-slate-400 group-hover:text-sky-500 opacity-60 group-hover:opacity-100 transition-opacity" />
          </button>
        ) : (
          <span className="tabular-nums">
            节点 <span className="text-slate-900 dark:text-slate-100 font-semibold">{source.node_count}</span>
          </span>
        )}
        <span title={formatTime(source.last_success_at)}>
          上次拉取 {relativeTime(source.last_success_at) || '—'}
        </span>
      </div>

      {source.last_userinfo && (
        <SubTrafficInfo userinfo={source.last_userinfo} />
      )}

      {source.last_status === 'error' && source.last_error && (
        <div className="flex items-start gap-1.5 text-xs text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 font-medium">
          <AlertCircle size={12} className="mt-0.5 shrink-0 text-rose-500" />
          <span className="break-all">{source.last_error}</span>
        </div>
      )}

      {error && (
        <div className="flex items-start gap-1.5 text-xs text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 font-medium">
          <AlertCircle size={12} className="mt-0.5 shrink-0 text-rose-500" />
          <span className="break-all">{error}</span>
        </div>
      )}
    </div>
  );
};