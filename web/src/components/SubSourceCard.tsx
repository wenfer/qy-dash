import React, { useState } from 'react';
import { AlertCircle, Check, Copy, Database, Edit3, ExternalLink, Eye, EyeOff, Globe, Loader2, Power, RotateCw, Trash2 } from 'lucide-react';
import { deleteSubSource, getSubSourceURL, refreshSubSource, updateSubSource } from '../utils/api';
import { copyToClipboard } from '../utils/clipboard';
import type { SubscriptionSource } from '../types';
import { SubTrafficInfo } from './SubTrafficInfo';
import { hasTrafficStats, parseSubUserInfo } from '../utils/subUserinfo';

interface SubSourceCardProps {
  source: SubscriptionSource;
  onEdit: (source: SubscriptionSource) => void;
  onChanged: () => void;
  onPreview: (source: SubscriptionSource) => void;
  onViewNodes?: (sourceId: string) => void;
}

/** 状态灯语义：绿=正常、琥珀=进行中、灰=从未拉取、红=失败、灰白=已停用 */
function statusMeta(source: SubscriptionSource): { dot: string; text: string } {
  if (!source.enabled) return { dot: 'bg-slate-400 dark:bg-slate-600', text: '已停用' };
  if (source.last_status === 'ok') return { dot: 'bg-ok', text: '正常' };
  if (source.last_status === 'error') return { dot: 'bg-bad', text: '失败' };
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
  const [toggling, setToggling] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);
  const [showPlain, setShowPlain] = useState(false);
  const [plainUrl, setPlainUrl] = useState<string | null>(null);
  const [loadingUrl, setLoadingUrl] = useState(false);
  const status = statusMeta(source);

  const isBuiltin = source.source_type === 'builtin_xray';

  const handleToggleEnabled = async () => {
    setToggling(true);
    setError('');
    try {
      await updateSubSource(source.id, { enabled: !source.enabled });
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : '更新状态失败');
    } finally {
      setToggling(false);
    }
  };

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
      const ok = await copyToClipboard(urlToCopy);
      if (!ok) {
        throw new Error('复制到剪贴板失败');
      }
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
    <div className="glass-modal rounded-lg p-3 sm:p-4 space-y-3 shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition-colors">
      {/* 顶栏：状态灯 + 源名称 + 格式/状态标签 + 关键指标 (节点数/更新时间) + 快捷操作组 */}
      <div className="flex items-center justify-between gap-3 min-w-0">
        <div className="flex items-center gap-2 min-w-0 flex-wrap">
          <div
            className={`w-2 h-2 rounded-full shrink-0 ${status.dot}`}
            title={`状态: ${status.text}`}
          />
          <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate" title={source.name}>
            {source.name}
          </span>
          <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 shrink-0 font-medium">
            {isBuiltin ? '内置' : source.format}
          </span>
          {source.prefix && (
            <span
              className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 shrink-0 font-medium font-mono"
              title={`节点名称前缀: ${source.prefix}`}
            >
              前缀: {source.prefix}
            </span>
          )}
          {source.proxy_mode && source.proxy_mode !== 'direct' && (
            <span
              className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 shrink-0 font-medium"
              title={source.proxy_mode === 'auto' ? '通过可用节点池自动优选代拉' : `指定节点代拉 (${source.proxy_mode})`}
            >
              {source.proxy_mode === 'auto' ? '代拉: 自动' : '代拉: 指定节点'}
            </span>
          )}
          {source.probe_mode && source.probe_mode !== 'direct' && (
            <span
              className="text-2xs px-1.5 py-0.5 rounded-sm bg-accent/10 border border-accent/25 text-accent shrink-0 font-medium"
              title={
                source.probe_mode === 'follow'
                  ? `节点测活跟随请求网络 (${source.proxy_mode || 'direct'})`
                  : source.probe_mode === 'auto'
                    ? '通过在线海外 VPS 节点池自动代测存活与延迟'
                    : `指定 VPS 节点代测存活与延迟 (${source.probe_mode})`
              }
            >
              {source.probe_mode === 'follow'
                ? '代测: 跟随代拉'
                : source.probe_mode === 'auto'
                  ? '代测: 自动'
                  : '代测: 指定节点'}
            </span>
          )}
          {!source.enabled && (
            <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] border border-slate-200 dark:border-slate-700 text-slate-500 dark:text-slate-400 shrink-0 font-medium">
              已停用
            </span>
          )}

          {/* 节点数与上次拉取时间（紧凑内联展示） */}
          <div className="flex items-center gap-2 text-xs text-slate-500 dark:text-slate-400 pl-0.5 shrink-0">
            <span className="text-slate-300 dark:text-slate-700 font-mono">/</span>
            {onViewNodes && !isBuiltin ? (
              <button
                type="button"
                onClick={() => onViewNodes(source.id)}
                className="tabular-nums hover:text-accent cursor-pointer flex items-center gap-1 group text-left"
                title="点击跳转至节点池查看该源所有节点"
              >
                <span>节点</span>
                <span className="text-slate-900 dark:text-slate-100 font-semibold group-hover:text-accent dark:group-hover:text-accent underline underline-offset-2">
                  {source.node_count}
                </span>
                <ExternalLink size={10} className="text-slate-400 group-hover:text-accent opacity-60 group-hover:opacity-100 transition-opacity" />
              </button>
            ) : (
              <span className="tabular-nums">
                节点 <span className="text-slate-900 dark:text-slate-100 font-semibold">{source.node_count}</span>
              </span>
            )}
            <span className="text-slate-300 dark:text-slate-700 font-mono">&bull;</span>
            <span className="text-xs font-mono" title={formatTime(source.last_success_at)}>
              拉取 {relativeTime(source.last_success_at) || '从未'}
            </span>
          </div>
        </div>

        {/* 右侧操作按钮组 */}
        <div className="flex items-center gap-0.5 shrink-0">
          {!isBuiltin && (
            <button
              onClick={handleCopyUrl}
              disabled={loadingUrl}
              title={copied ? '已复制订阅链接' : '复制订阅链接'}
              className="p-1 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
            >
              {loadingUrl ? (
                <Loader2 size={13} className="animate-spin" />
              ) : copied ? (
                <Check size={13} className="text-ok" />
              ) : (
                <Copy size={13} />
              )}
            </button>
          )}
          <button
            onClick={handleRefresh}
            disabled={refreshing}
            title="立即拉取并刷新节点"
            className="p-1 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {refreshing ? <Loader2 size={13} className="animate-spin" /> : <RotateCw size={13} />}
          </button>
          <button
            onClick={() => onPreview(source)}
            title="试拉取并预览解析结果"
            className="p-1 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Eye size={13} />
          </button>
          <button
            onClick={handleToggleEnabled}
            disabled={toggling}
            title={source.enabled ? '停用订阅源' : '启用订阅源'}
            className="p-1 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {toggling ? (
              <Loader2 size={13} className="animate-spin" />
            ) : (
              <Power size={13} className={source.enabled ? 'text-ok' : 'text-slate-400'} />
            )}
          </button>
          <button
            onClick={onEdit.bind(null, source)}
            title="编辑"
            className="p-1 rounded-md text-slate-500 dark:text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Edit3 size={13} />
          </button>
          <button
            onClick={handleDelete}
            disabled={deleting}
            title="删除"
            className="p-1 rounded-md text-slate-500 dark:text-slate-400 hover:text-bad hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
          >
            {deleting ? <Loader2 size={13} className="animate-spin" /> : <Trash2 size={13} />}
          </button>
        </div>
      </div>

      {/* URL 区域：紧凑单行栏 */}
      <div className="flex items-center justify-between gap-2 px-3 py-1.5 rounded-md bg-slate-50/80 dark:bg-slate-950/60 border border-slate-200/80 dark:border-slate-800/80 text-xs">
        <div className="flex items-center gap-1.5 min-w-0 flex-1">
          {isBuiltin ? (
            <Database size={11} className="shrink-0 text-slate-400" />
          ) : (
            <Globe size={11} className="shrink-0 text-slate-400" />
          )}
          <span
            className="font-mono text-xs sm:text-xs text-slate-700 dark:text-slate-300 truncate select-all"
            title={isBuiltin ? 'xray_nodes.share_link' : (showPlain && plainUrl ? plainUrl : source.url_masked || '未配置 URL')}
          >
            {isBuiltin
              ? 'xray_nodes.share_link (从系统自建节点池自动拉取)'
              : showPlain && plainUrl
              ? plainUrl
              : source.url_masked || '未配置 URL'}
          </span>
        </div>
        {!isBuiltin && (
          <div className="flex items-center gap-1 shrink-0">
            <button
              type="button"
              onClick={handleToggleReveal}
              disabled={loadingUrl}
              title={showPlain ? '隐藏完整链接' : '查看完整链接'}
              className="p-0.5 rounded text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-800 transition cursor-pointer"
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
              className="p-0.5 rounded text-slate-400 hover:text-accent hover:bg-slate-200/60 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              {copied ? <Check size={11} className="text-ok" /> : <Copy size={11} />}
            </button>
          </div>
        )}
      </div>

      {/* 流量信息（仅当上游响应了统计流量时展示） */}
      {hasTrafficStats(parseSubUserInfo(source.last_userinfo)) && (
        <SubTrafficInfo userinfo={source.last_userinfo} />
      )}

      {/* 错误提示 */}
      {source.last_status === 'error' && source.last_error && (
        <div className="flex items-start gap-1.5 text-xs text-bad bg-bad/10 border border-bad/25 rounded-sm px-2.5 py-1.5 font-medium">
          <AlertCircle size={12} className="mt-0.5 shrink-0 text-bad" />
          <span className="break-all">{source.last_error}</span>
        </div>
      )}

      {error && (
        <div className="flex items-start gap-1.5 text-xs text-bad bg-bad/10 border border-bad/25 rounded-sm px-2.5 py-1.5 font-medium">
          <AlertCircle size={12} className="mt-0.5 shrink-0 text-bad" />
          <span className="break-all">{error}</span>
        </div>
      )}
    </div>
  );
};