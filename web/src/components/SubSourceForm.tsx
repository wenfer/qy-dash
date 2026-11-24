import React, { useState, useEffect } from 'react';
import { Check, Copy, Loader2, Save, X } from 'lucide-react';
import { createSubSource, getSubProxyNodes, getSubSourceURL, updateSubSource } from '../utils/api';
import type { AvailableProxyNode, SubscriptionSource } from '../types';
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

/**
 * 规范化用户输入或粘贴的订阅 URL：
 * 1. 提取客户端一键导入链接 (如 clash://install-config?url=...) 内的真实 HTTP(S) 地址
 * 2. 补全误丢失或未携带的 https:// 协议头，防止 https 被过滤
 */
export function normalizeSubUrl(raw: string): string {
  let val = raw.trim();
  if (!val) return '';

  // 1. 如果是从客户端一键导入链接 (如 clash:// / stash:// / sub:// 等) 提取真实 URL 参数
  if (/^[a-zA-Z0-9_-]+:\/\//i.test(val) && !val.startsWith('http://') && !val.startsWith('https://')) {
    try {
      const match = val.match(/[?&]url=([^&]+)/i);
      if (match && match[1]) {
        val = decodeURIComponent(match[1]).trim();
      }
    } catch {}
  }

  // 2. 如果误丢了 https (如粘贴为 ://sub.example.com/...) 或缺少协议头 (如 sub.example.com/...)
  if (val.startsWith('://')) {
    val = 'https' + val;
  } else if (!val.startsWith('http://') && !val.startsWith('https://')) {
    val = 'https://' + val;
  }

  return val;
}

export const SubSourceForm: React.FC<SubSourceFormProps> = ({ source, onClose, onSaved }) => {
  const isEdit = !!source;
  const [name, setName] = useState(source?.name || '');
  const [prefix, setPrefix] = useState(source?.prefix || '');
  // 源类型创建后不可更改，且新建只允许 remote（见下方源类型区块的说明），因此这里只读不写
  const [sourceType] = useState<'remote' | 'builtin_xray'>(
    source?.source_type || 'remote'
  );
  const [url, setUrl] = useState('');
  const [format, setFormat] = useState(source?.format || 'auto');
  const [sortOrder, setSortOrder] = useState(source?.sort_order ?? 0);
  const [requestHeaders, setRequestHeaders] = useState(source?.request_headers || '');
  const [timeoutSec, setTimeoutSec] = useState(source?.timeout_sec ?? 15);
  const [proxyMode, setProxyMode] = useState(source?.proxy_mode || 'direct');
  const [proxyNodes, setProxyNodes] = useState<AvailableProxyNode[]>([]);
  const [loadingProxyNodes, setLoadingProxyNodes] = useState(false);
  const [enabled, setEnabled] = useState(source?.enabled ?? true);

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [loadingUrl, setLoadingUrl] = useState(isEdit && sourceType === 'remote');
  const [copiedUrl, setCopiedUrl] = useState(false);

  const fallbackPrefix = (() => {
    const trimmed = name.trim();
    if (!trimmed) return '';
    if ((trimmed.startsWith('[') && trimmed.endsWith(']')) || (trimmed.startsWith('【') && trimmed.endsWith('】'))) {
      return trimmed;
    }
    return `[${trimmed}]`;
  })();

  // 编辑模式下挂载时直接拉取完整、未脱敏的真实地址，无需隐藏或手动展开
  // 编辑模式下挂载时直接拉取完整、未脱敏的真实地址，无需隐藏或手动展开
  useEffect(() => {
    if (isEdit && source && source.source_type !== 'builtin_xray') {
      let isMounted = true;
      setLoadingUrl(true);
      getSubSourceURL(source.id)
        .then((res) => {
          if (isMounted && res.url) {
            setUrl(res.url);
          }
        })
        .catch((e) => {
          if (isMounted) {
            setError(e instanceof Error ? e.message : '获取完整订阅链接失败');
          }
        })
        .finally(() => {
          if (isMounted) {
            setLoadingUrl(false);
          }
        });
      return () => {
        isMounted = false;
      };
    }
  }, [isEdit, source]);

  useEffect(() => {
    let isMounted = true;
    setLoadingProxyNodes(true);
    getSubProxyNodes()
      .then((nodes) => {
        if (isMounted) {
          setProxyNodes(nodes);
        }
      })
      .catch(() => {})
      .finally(() => {
        if (isMounted) {
          setLoadingProxyNodes(false);
        }
      });
    return () => {
      isMounted = false;
    };
  }, []);

  const handleCopyCurrentUrl = async () => {
    if (!url) return;
    try {
      await navigator.clipboard.writeText(url);
      setCopiedUrl(true);
      setTimeout(() => setCopiedUrl(false), 2000);
    } catch {
      setError('复制到剪贴板失败');
    }
  };

  const handleUrlPaste = (e: React.ClipboardEvent<HTMLInputElement>) => {
    const text = e.clipboardData.getData('text');
    if (text) {
      e.preventDefault();
      const normalized = normalizeSubUrl(text);
      setUrl(normalized);
    }
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写订阅源名称');
      return;
    }
    const finalUrl = sourceType === 'remote' ? normalizeSubUrl(url) : '';
    if (sourceType === 'remote' && !finalUrl) {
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
        await updateSubSource(source.id, {
          name: name.trim(),
          prefix,
          url: finalUrl,
          format,
          sort_order: sortOrder,
          request_headers: requestHeaders.trim(),
          timeout_sec: timeoutSec,
          proxy_mode: proxyMode,
          enabled,
        });
      } else {
        await createSubSource({
          name: name.trim(),
          prefix,
          source_type: sourceType,
          url: finalUrl,
          format,
          sort_order: sortOrder,
          request_headers: requestHeaders.trim(),
          timeout_sec: timeoutSec,
          proxy_mode: proxyMode,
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
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-lg w-full max-h-[90vh] flex flex-col overflow-hidden shadow-lg">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-slate-100">{isEdit ? '编辑订阅源' : '新增订阅源'}</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              {isEdit ? '修改订阅源配置与上游地址' : '配置远端机场订阅链接与更新参数'}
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
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
              节点前缀（可选）
              <span className="text-slate-500 font-normal ml-1">
                拼接在该订阅源下全部节点名称的前面；未填写则默认使用源名称包装，如 {fallbackPrefix || '[源名称]'}
              </span>
            </label>
            <input
              value={prefix}
              onChange={(e) => setPrefix(e.target.value)}
              placeholder={fallbackPrefix ? `未填写则默认使用：${fallbackPrefix}` : '未填写则默认包装源名称，例如：[香港专线] 或 VIP-'}
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
            />
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">源类型</label>
            <div className="px-3 py-2 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-100 dark:bg-slate-950 text-xs text-slate-700 dark:text-slate-400 font-medium">
              {sourceType === 'builtin_xray' ? '本系统自建节点（历史源）' : '远端订阅'}
            </div>
            {sourceType === 'builtin_xray' && (
              <p className="text-2xs text-amber-600 dark:text-amber-400 mt-1.5">
                历史兼容源，新配置请在「转换规则」中勾选「并入自建节点」。
              </p>
            )}
          </div>

          {sourceType === 'remote' && (
            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="text-xs font-semibold text-slate-700 dark:text-slate-300 flex items-center gap-1.5">
                  <span>上游 URL *</span>
                  {loadingUrl && <Loader2 size={11} className="animate-spin text-sky-500" />}
                </label>
                {url && (
                  <button
                    type="button"
                    onClick={handleCopyCurrentUrl}
                    className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer text-2xs"
                    title="复制完整链接"
                  >
                    {copiedUrl ? <Check size={11} className="text-emerald-500" /> : <Copy size={11} />}
                    <span>{copiedUrl ? '已复制' : '复制链接'}</span>
                  </button>
                )}
              </div>
              <input
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                onPaste={handleUrlPaste}
                placeholder="https://sub.example.com/link/xxxxxx"
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
              />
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

          {sourceType === 'remote' && (
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                请求网络
                <span className="text-slate-500 font-normal ml-1">
                  若订阅源被墙或需境外网络，可由在线节点代拉
                </span>
              </label>
              <select
                value={proxyMode}
                onChange={(e) => setProxyMode(e.target.value)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition cursor-pointer"
              >
                <option value="direct">直连 (控制台本机网络直接拉取)</option>
                <option value="auto">
                  自动节点池代拉 (自动优选在线延迟最低节点{proxyNodes.length > 0 ? ` · ${proxyNodes.length} 个节点就绪` : ''})
                </option>
                {proxyNodes.map((n) => (
                  <option key={n.id} value={`node:${n.id}`}>
                    指定节点代拉: {n.name} {n.country_code ? `(${n.country_code})` : ''} {n.latency_ms > 0 ? `· ${Math.round(n.latency_ms)}ms` : ''}
                  </option>
                ))}
                {proxyMode.startsWith('node:') && !proxyNodes.some((n) => `node:${n.id}` === proxyMode) && (
                  <option value={proxyMode} disabled>
                    当前指定节点 (离线或不可用): {proxyMode.replace('node:', '')}
                  </option>
                )}
              </select>
              {proxyMode.startsWith('node:') && !proxyNodes.some((n) => `node:${n.id}` === proxyMode) && (
                <p className="text-2xs text-amber-600 dark:text-amber-400 mt-1">
                  当前指定的探针节点离线，实际拉取时系统将自动降级为直连。
                </p>
              )}
            </div>
          )}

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
            disabled={saving || loadingUrl}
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


