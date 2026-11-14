import { useDialogFocus } from '../hooks/useDialogFocus';
import { useEffect, useRef, useState } from 'react';
import { Copy, X } from 'lucide-react';
import type { ServerWithStats } from '../types';
import { apiFetch } from '../utils/api';
import { getProxyNodes, nodePortLabel } from '../utils/proxyNodes';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

export function SingBoxConfigModal({ isOpen, onClose, item }: { isOpen: boolean; onClose: () => void; item: ServerWithStats | null }) {
  const [config, setConfig] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [copied, setCopied] = useState('');
  const generation = useRef(0);
  const backdrop = useModalBackdrop(onClose);
  const dialogRef = useDialogFocus(isOpen, onClose);
  useEffect(() => {
    const id = ++generation.current;
    setConfig(''); setError(''); setCopied('');
    if (!isOpen || !item) return;
    setLoading(true);
    apiFetch(`/api/v1/servers/${item.server.id}/xray/config`).then(async (response) => {
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || '读取配置失败');
      if (id === generation.current) setConfig(JSON.stringify(JSON.parse(data.raw_config), null, 2));
    }).catch((err) => { if (id === generation.current) setError(err.message); })
      .finally(() => { if (id === generation.current) setLoading(false); });
    return () => { ++generation.current; };
  }, [isOpen, item?.server.id]);
  if (!isOpen || !item) return null;
  const copy = async (value: string, key: string) => {
    try { await navigator.clipboard.writeText(value); setCopied(key); }
    catch { setError('复制失败，请手动复制'); }
  };
  return <div className="fixed inset-0 z-50 flex items-center justify-center p-3 bg-slate-950/60 dark:bg-slate-950/85" {...backdrop}>
    <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby="sing-box-config-title" className="w-full max-w-2xl max-h-[90vh] flex flex-col rounded-lg bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 shadow-lg dark:shadow-[0_4px_20px_rgba(0,0,0,0.5)] overflow-hidden">
      <div className="p-4 flex justify-between gap-3 border-b border-slate-200 dark:border-slate-750 bg-slate-50/70 dark:bg-slate-950/60">
        <h3 id="sing-box-config-title" className="text-base font-semibold text-slate-900 dark:text-white">sing-box 配置与连接</h3>
        <button onClick={onClose} aria-label="关闭配置窗口" className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"><X size={18} /></button>
      </div>
      <div className="p-4 overflow-y-auto space-y-4 text-xs">
        <p className="text-slate-500 break-words">{item.server.name} · 修改协议或端口请使用“重新安装”。</p>
        <ul className="divide-y divide-slate-200 dark:divide-slate-800">{getProxyNodes(item).map((node) => <li key={node.id} className="py-3 space-y-2">
          <div className="flex flex-wrap justify-between gap-2"><span className="font-medium text-slate-800 dark:text-slate-200">{nodePortLabel(node)}</span><button onClick={() => void copy(node.share_link, node.id)} className="inline-flex gap-1 items-center text-sky-600 dark:text-sky-400 font-medium cursor-pointer"><Copy size={12} />{copied === node.id ? '已复制' : '复制链接'}</button></div>
          <p className="break-all font-mono text-slate-500 dark:text-slate-400 select-all">{node.share_link}</p>
        </li>)}</ul>
        <div className="flex justify-between gap-2"><h4 className="font-medium text-slate-800 dark:text-slate-200">远端配置</h4>{config && <button onClick={() => void copy(config, 'config')} className="text-sky-600 dark:text-sky-400 font-medium cursor-pointer">{copied === 'config' ? '已复制' : '复制配置'}</button>}</div>
        {loading && <p role="status" className="text-slate-500">正在读取 sing-box 配置…</p>}
        {error && <p role="alert" className="text-rose-600 dark:text-rose-400 break-words">{error}</p>}
        {config && <pre className="font-mono whitespace-pre-wrap break-all bg-slate-50 dark:bg-slate-950 p-3 rounded-md border border-slate-200 dark:border-slate-800 text-slate-800 dark:text-slate-200">{config}</pre>}
      </div>
    </div>
  </div>;
}
