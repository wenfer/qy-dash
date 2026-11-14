import React, { useState } from 'react';
import { Check, Copy, Eye, EyeOff, Loader2, Save, X } from 'lucide-react';
import { createSubSource, getSubSourceURL, updateSubSource } from '../utils/api';
import type { SubscriptionSource } from '../types';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface SubSourceFormProps {
  /** 编辑时传入；新增时为 null */
  source?: SubscriptionSource | null;
  onClose: () => void;
  onSaved: () => void;
}

const FORMAT_OPTIONS = [
  { value: 'auto', label: '自动识别 (推荐)' },
  { value: 'v2ray', label: 'v2ray Base64' },
  { value: 'clash', label: 'Clash YAML' },
  { value: 'singbox', label: 'sing-box JSON' },
];

export const SubSourceForm: React.FC<SubSourceFormProps> = ({ source, onClose, onSaved }) => {
  const isEdit = !!source;
  const [name, setName] = useState(source?.name || '');
  // 源类型创建后不可更改，且新建只允许 remote（见下方源类型区块的说明），
  // 因此这里只读不写
  const [sourceType] = useState<'remote' | 'builtin_xray'>(
    source?.source_type || 'remote'
  );
  const [url, setUrl] = useState('');
  const [format, setFormat] = useState(source?.format || 'auto');
  const [sortOrder, setSortOrder] = useState(source?.sort_order ?? 0);
  const [requestHeaders, setRequestHeaders] = useState(source?.request_headers || '');
  const [timeoutSec, setTimeoutSec] = useState(source?.timeout_sec ?? 15);
  const [enabled, setEnabled] = useState(source?.enabled ?? true);

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [plainUrl, setPlainUrl] = useState<string | null>(null);
  const [showPlain, setShowPlain] = useState(false);
  const [loadingUrl, setLoadingUrl] = useState(false);
  const [copiedUrl, setCopiedUrl] = useState(false);

  const fetchCurrentUrl = async (): Promise<string> => {
    if (plainUrl) return plainUrl;
    if (!source) return '';
    setLoadingUrl(true);
    try {
      const res = await getSubSourceURL(source.id);
      setPlainUrl(res.url);
      return res.url;
    } catch (e) {
      setError(e instanceof Error ? e.message : '获取完整 URL 失败');
      return '';
    } finally {
      setLoadingUrl(false);
    }
  };

  const handleCopyCurrentUrl = async () => {
    const full = await fetchCurrentUrl();
    if (!full) return;
    try {
      await navigator.clipboard.writeText(full);
      setCopiedUrl(true);
      setTimeout(() => setCopiedUrl(false), 2000);
    } catch {
      setError('复制到剪贴板失败');
    }
  };

  const handleToggleReveal = async () => {
    if (showPlain) {
      setShowPlain(false);
      return;
    }
    const full = await fetchCurrentUrl();
    if (full) {
      setShowPlain(true);
    }
  };

  const handleFillCurrentUrl = async () => {
    const full = await fetchCurrentUrl();
    if (full) {
      setUrl(full);
    }
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写订阅源名称');
      return;
    }
    if (sourceType === 'remote' && !isEdit && !url.trim()) {
      setError('远端订阅源必须填写 URL');
      return;
    }
    // 自定义请求头必须是合法 JSON 对象
    if (requestHeaders.trim()) {
      try {
        const parsed = JSON.parse(requestHeaders);
        if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
          setError('自定义请求头必须是 JSON 对象，如 {"User-Agent":"clash-verge/v1"}');
          return;
        }
      } catch {
        setError('自定义请求头不是合法的 JSON');
        return;
      }
    }

    setSaving(true);
    setError('');
    try {
      if (isEdit && source) {
        // 编辑时留空 URL 表示保持原地址（服务端不会覆盖密文）
        await updateSubSource(source.id, {
          name: name.trim(),
          ...(url.trim() ? { url: url.trim() } : {}),
          format,
          sort_order: sortOrder,
          request_headers: requestHeaders.trim(),
          timeout_sec: timeoutSec,
          enabled,
        });
      } else {
        await createSubSource({
          name: name.trim(),
          source_type: sourceType,
          url: url.trim(),
          format,
          sort_order: sortOrder,
          request_headers: requestHeaders.trim(),
          timeout_sec: timeoutSec,
          enabled,
        });
      }
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  return (
    <div
      className="fixed inset-0 z-[60] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg max-w-lg w-full max-h-[90vh] flex flex-col overflow-hidden shadow-lg dark:shadow-[0_4px_20px_rgba(0,0,0,0.5)]">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-750 bg-slate-50/70 dark:bg-slate-950/60">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-slate-100">{isEdit ? '编辑订阅源' : '新增订阅源'}</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              {isEdit ? 'URL 留空表示保持原有地址不变' : '上游 URL 含凭据，服务端加密存储且仅脱敏展示'}
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-4 overflow-y-auto flex-1">
          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">名称 *</label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="例如：主力机场"
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
            />
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">源类型</label>
            <div className="px-3 py-2 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-100 dark:bg-slate-950 text-xs text-slate-700 dark:text-slate-400 font-medium">
              {sourceType === 'builtin_xray' ? '本系统自建节点（历史源）' : '远端订阅'}
            </div>
            <p className="text-2xs text-slate-500 mt-1.5">
              {sourceType === 'builtin_xray'
                ? '该源为旧版冗余入口，已不建议使用。建议改由「转换规则」的「并入本系统自建节点」控制'
                : '自建节点请在「转换规则」中勾选「并入本系统自建节点」，无需单独建源'}
            </p>
          </div>

          {sourceType === 'remote' && (
            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="text-xs font-semibold text-slate-700 dark:text-slate-300">
                  上游 URL {isEdit && <span className="text-slate-500 font-normal">（留空则不修改）</span>}
                </label>
                {isEdit && source && (
                  <div className="flex items-center gap-2 text-2xs">
                    <button
                      type="button"
                      onClick={handleCopyCurrentUrl}
                      disabled={loadingUrl}
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer disabled:opacity-50"
                      title="复制完整链接"
                    >
                      {copiedUrl ? <Check size={11} className="text-emerald-500" /> : <Copy size={11} />}
                      <span>{copiedUrl ? '已复制' : '复制原链接'}</span>
                    </button>
                    <button
                      type="button"
                      onClick={handleToggleReveal}
                      disabled={loadingUrl}
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer disabled:opacity-50"
                      title={showPlain ? '隐藏原链接' : '查看原链接'}
                    >
                      {loadingUrl ? (
                        <Loader2 size={11} className="animate-spin" />
                      ) : showPlain ? (
                        <EyeOff size={11} />
                      ) : (
                        <Eye size={11} />
                      )}
                      <span>{showPlain ? '隐藏原链接' : '查看原链接'}</span>
                    </button>
                    {!url && (
                      <button
                        type="button"
                        onClick={handleFillCurrentUrl}
                        disabled={loadingUrl}
                        className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer disabled:opacity-50"
                        title="将当前完整链接填入输入框，方便修改"
                      >
                        填入以编辑
                      </button>
                    )}
                  </div>
                )}
              </div>
              <input
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="https://sub.example.com/link/xxxxxx"
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
              />
              {isEdit && source?.url_masked && (
                <div className="flex items-center justify-between text-2xs text-slate-500 mt-1 font-mono">
                  <span className="truncate select-all" title={showPlain && plainUrl ? plainUrl : source.url_masked}>
                    当前：{showPlain && plainUrl ? plainUrl : source.url_masked}
                  </span>
                </div>
              )}
            </div>
          )}

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">上游格式</label>
              <select
                value={format}
                onChange={(e) => setFormat(e.target.value as SubscriptionSource['format'])}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition cursor-pointer"
              >
                {FORMAT_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">拼接顺序</label>
              <input
                type="number"
                value={sortOrder}
                onChange={(e) => setSortOrder(Number(e.target.value) || 0)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition tabular-nums"
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">超时（秒）</label>
              <input
                type="number"
                value={timeoutSec}
                min={1}
                max={120}
                onChange={(e) => setTimeoutSec(Number(e.target.value) || 15)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition tabular-nums"
              />
            </div>
            <div className="flex items-end pb-2">
              <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={(e) => setEnabled(e.target.checked)}
                  className="accent-sky-500 w-3.5 h-3.5 cursor-pointer"
                />
                启用该源
              </label>
            </div>
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
              自定义请求头（JSON，可选）
              <span className="text-slate-500 font-normal ml-1">部分机场需指定 User-Agent</span>
            </label>
            <input
              value={requestHeaders}
              onChange={(e) => setRequestHeaders(e.target.value)}
              placeholder='{"User-Agent":"clash-verge/v1"}'
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
            />
          </div>

          {error && (
            <div className="text-xs text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 font-medium">
              {error}
            </div>
          )}
        </div>

        <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-950/40 flex items-center justify-between">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            取消
          </button>
          <button
            onClick={handleSubmit}
            disabled={saving}
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
          >
            {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
            <span>{saving ? '保存中...' : '保存'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};


