import React, { useState, useEffect } from 'react';
import { Check, Copy, Loader2, Save, X } from 'lucide-react';
import { createSubSource, getSubProxyNodes, getSubSourceURL, updateSubSource } from '../utils/api';
import { copyToClipboard } from '../utils/clipboard';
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
  const [probeMode, setProbeMode] = useState(source?.probe_mode || 'direct');
  const [proxyNodes, setProxyNodes] = useState<AvailableProxyNode[]>([]);
  const [loadingProxyNodes, setLoadingProxyNodes] = useState(false);
  const [enabled, setEnabled] = useState(source?.enabled ?? true);

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [loadingUrl, setLoadingUrl] = useState(isEdit && sourceType === 'remote');
  const [copiedUrl, setCopiedUrl] = useState(false);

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
    const ok = await copyToClipboard(url);
    if (!ok) {
      setError('复制到剪贴板失败');
      return;
    }
    setCopiedUrl(true);
    setTimeout(() => setCopiedUrl(false), 2000);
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
          probe_mode: probeMode,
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
          probe_mode: probeMode,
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
      className="fixed inset-0 z-[60] glass-backdrop flex items-center justify-center p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="glass-modal rounded-xl max-w-lg w-full max-h-[90vh] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-6 py-4 border-b glass-chrome">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-slate-100">{isEdit ? '编辑订阅源' : '新增订阅源'}</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              {isEdit ? '修改订阅源配置与上游地址' : '配置远端机场订阅链接与更新参数'}
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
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
              className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent"
            />
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
              节点前缀（可选）
              <span className="text-slate-500 font-normal ml-1">
                未填写则保持原名；若填写将直接拼在节点名前（亦可在转换规则中用 &#123;source&#125; 自定义）
              </span>
            </label>
            <input
              value={prefix}
              onChange={(e) => setPrefix(e.target.value)}
              placeholder="未填写则不加前缀，例如：[专线] 或 VIP-"
              className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent"
            />
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">源类型</label>
            <div className="px-3 py-2 rounded-lg glass-section text-xs text-slate-700 dark:text-slate-400 font-medium">
              {sourceType === 'builtin_xray' ? '本系统自建节点（历史源）' : '远端订阅'}
            </div>
            {sourceType === 'builtin_xray' && (
              <p className="text-2xs text-warn mt-1.5">
                历史兼容源，新配置请在「转换规则」中勾选「并入自建节点」。
              </p>
            )}
          </div>

          {sourceType === 'remote' && (
            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="text-xs font-semibold text-slate-700 dark:text-slate-300 flex items-center gap-1.5">
                  <span>上游 URL *</span>
                  {loadingUrl && <Loader2 size={11} className="animate-spin text-accent" />}
                </label>
                {url && (
                  <button
                    type="button"
                    onClick={handleCopyCurrentUrl}
                    className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm glass-btn text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white cursor-pointer text-2xs"
                    title="复制完整链接"
                  >
                    {copiedUrl ? <Check size={11} className="text-ok" /> : <Copy size={11} />}
                    <span>{copiedUrl ? '已复制' : '复制链接'}</span>
                  </button>
                )}
              </div>
              <input
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                onPaste={handleUrlPaste}
                placeholder="https://sub.example.com/link/xxxxxx"
                className="w-full glass-input rounded-lg px-3 py-2 text-sm font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-accent"
              />
            </div>
          )}

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">上游格式</label>
              <select
                value={format}
                onChange={(e) => setFormat(e.target.value as SubscriptionSource['format'])}
                className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent cursor-pointer"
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
                className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent tabular-nums"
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
                className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent tabular-nums"
              />
            </div>
            <div className="flex items-end pb-2">
              <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={(e) => setEnabled(e.target.checked)}
                  className="accent-accent w-3.5 h-3.5 cursor-pointer"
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
              className="w-full glass-input rounded-lg px-3 py-2 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-accent"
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
                className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent cursor-pointer"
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
                <p className="text-2xs text-warn mt-1">
                  当前指定的探针节点离线，实际拉取时系统将自动降级为直连。
                </p>
              )}
            </div>
          )}

          {sourceType === 'remote' && (
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                节点测活网络
                <span className="text-slate-500 font-normal ml-1">
                  家宽或需前置中转的节点无法从 CN 直连测活，可指定海外在线 VPS 节点代测
                </span>
              </label>
              <select
                value={probeMode}
                onChange={(e) => setProbeMode(e.target.value)}
                className="w-full glass-input rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-100 outline-none focus:border-accent cursor-pointer"
              >
                <option value="direct">直连测活 (控制台本机直接探测，默认)</option>
                <option value="follow">
                  跟随请求网络设置 ({proxyMode === 'direct' ? '当前为直连' : proxyMode === 'auto' ? '当前为自动节点池' : '当前为指定节点'})
                </option>
                <option value="auto">
                  自动海外节点池代测 (优先选择非 CN 在线 VPS{proxyNodes.length > 0 ? ` · ${proxyNodes.length} 个节点就绪` : ''})
                </option>
                {proxyNodes.map((n) => (
                  <option key={n.id} value={`node:${n.id}`}>
                    指定节点代测: {n.name} {n.country_code ? `(${n.country_code})` : ''} {n.latency_ms > 0 ? `· ${Math.round(n.latency_ms)}ms` : ''}
                  </option>
                ))}
                {probeMode.startsWith('node:') && !proxyNodes.some((n) => `node:${n.id}` === probeMode) && (
                  <option value={probeMode} disabled>
                    当前指定代测节点 (离线或不可用): {probeMode.replace('node:', '')}
                  </option>
                )}
              </select>
              {probeMode.startsWith('node:') && !proxyNodes.some((n) => `node:${n.id}` === probeMode) && (
                <p className="text-2xs text-warn mt-1">
                  当前指定的代测节点离线，测活将返回代测不可用提示，不会误回退 CN 直连。
                </p>
              )}
              {probeMode === 'follow' && proxyMode === 'direct' && (
                <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
                  当前「请求网络」为直连，若节点需前置才能通，请将此处改为「自动海外节点池代测」或指定前置节点。
                </p>
              )}
            </div>
          )}

          {error && (
            <div className="text-xs text-bad glass-section rounded-lg px-3 py-2 font-medium">
              {error}
            </div>
          )}
        </div>

        <div className="px-6 py-3.5 border-t glass-chrome flex items-center justify-between">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white glass-btn cursor-pointer"
          >
            取消
          </button>
          <button
            onClick={handleSubmit}
            disabled={saving || loadingUrl}
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-accent hover:bg-accent/85 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
          >
            {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
            <span>{saving ? '保存中...' : '保存'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};


