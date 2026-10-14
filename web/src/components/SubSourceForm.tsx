import React, { useState } from 'react';
import { Loader2, Save, X } from 'lucide-react';
import { createSubSource, updateSubSource } from '../utils/api';
import type { SubscriptionSource } from '../types';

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
  const [sourceType, setSourceType] = useState<'remote' | 'builtin_xray'>(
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

  return (
    <div className="fixed inset-0 z-[60] bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-lg w-full max-h-[90vh] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-800">
          <div>
            <h3 className="font-semibold text-slate-100 text-sm">{isEdit ? '编辑订阅源' : '新增订阅源'}</h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              {isEdit ? 'URL 留空表示保持原有地址不变' : '上游 URL 含凭据，服务端加密存储且仅脱敏展示'}
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-4 overflow-y-auto flex-1">
          <div>
            <label className="block text-xs text-slate-400 mb-1.5">名称 *</label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="例如：主力机场"
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
            />
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1.5">源类型</label>
            <div className="grid grid-cols-2 gap-2">
              <button
                onClick={() => setSourceType('remote')}
                disabled={isEdit}
                className={`px-3 py-2 rounded-lg text-xs font-medium border transition cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed ${
                  sourceType === 'remote'
                    ? 'border-sky-500 bg-sky-500/10 text-sky-400'
                    : 'border-slate-800 bg-slate-950 text-slate-400 hover:border-slate-700'
                }`}
              >
                远端订阅
              </button>
              <button
                onClick={() => setSourceType('builtin_xray')}
                disabled={isEdit}
                className={`px-3 py-2 rounded-lg text-xs font-medium border transition cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed ${
                  sourceType === 'builtin_xray'
                    ? 'border-sky-500 bg-sky-500/10 text-sky-400'
                    : 'border-slate-800 bg-slate-950 text-slate-400 hover:border-slate-700'
                }`}
              >
                本系统自建节点
              </button>
            </div>
            {isEdit && <p className="text-[10px] text-amber-400/80 mt-1.5">源类型创建后不可更改</p>}
          </div>

          {sourceType === 'remote' && (
            <div>
              <label className="block text-xs text-slate-400 mb-1.5">
                上游 URL {isEdit && <span className="text-slate-500">（留空则不修改）</span>}
              </label>
              <input
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="https://sub.example.com/link/xxxxxx"
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm font-mono text-slate-200 outline-none focus:border-sky-500 transition"
              />
              {isEdit && source?.url_masked && (
                <p className="text-[10px] text-slate-500 mt-1 font-mono">当前：{source.url_masked}</p>
              )}
            </div>
          )}

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-400 mb-1.5">上游格式</label>
              <select
                value={format}
                onChange={(e) => setFormat(e.target.value as SubscriptionSource['format'])}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
              >
                {FORMAT_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1.5">拼接顺序</label>
              <input
                type="number"
                value={sortOrder}
                onChange={(e) => setSortOrder(Number(e.target.value) || 0)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition tabular-nums"
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-400 mb-1.5">超时（秒）</label>
              <input
                type="number"
                value={timeoutSec}
                min={1}
                max={120}
                onChange={(e) => setTimeoutSec(Number(e.target.value) || 15)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition tabular-nums"
              />
            </div>
            <div className="flex items-end pb-2">
              <label className="flex items-center gap-2 text-xs text-slate-400 cursor-pointer">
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
            <label className="block text-xs text-slate-400 mb-1.5">
              自定义请求头（JSON，可选）
              <span className="text-slate-500 ml-1">部分机场需指定 User-Agent</span>
            </label>
            <input
              value={requestHeaders}
              onChange={(e) => setRequestHeaders(e.target.value)}
              placeholder='{"User-Agent":"clash-verge/v1"}'
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition"
            />
          </div>

          {error && (
            <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/20 rounded-lg px-3 py-2">
              {error}
            </div>
          )}
        </div>

        <div className="px-6 py-3.5 border-t border-slate-800 flex items-center justify-between">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-300 hover:text-white bg-slate-800 hover:bg-slate-700 transition cursor-pointer"
          >
            取消
          </button>
          <button
            onClick={handleSubmit}
            disabled={saving}
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
          >
            {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
            <span>{saving ? '保存中...' : '保存'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};


