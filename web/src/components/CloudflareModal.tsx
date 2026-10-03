import React, { useState, useEffect } from 'react';
import { CloudflareConfig } from '../types';
import { X, CheckCircle2, AlertCircle } from 'lucide-react';

interface CloudflareModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: (cfg: CloudflareConfig) => void;
  initialConfig: CloudflareConfig | null;
}

export const CloudflareModal: React.FC<CloudflareModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  initialConfig,
}) => {
  const [token, setToken] = useState('');
  const [domain, setDomain] = useState('');
  const [loading, setLoading] = useState(false);
  const [statusMsg, setStatusMsg] = useState<{ type: 'success' | 'error'; text: string } | null>(
    null
  );

  useEffect(() => {
    if (initialConfig) {
      setToken(initialConfig.api_token || '');
      setDomain(initialConfig.domain || '');
    }
    setStatusMsg(null);
  }, [initialConfig, isOpen]);

  if (!isOpen) return null;

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setStatusMsg(null);

    try {
      const res = await fetch('/api/v1/settings/cloudflare', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          api_token: token,
          domain,
        }),
      });

      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || 'Cloudflare 校验保存失败');
      }

      const updatedCfg: CloudflareConfig = {
        api_token: token,
        zone_id: data.zone_id || '',
        zone_name: domain,
        domain,
      };

      setStatusMsg({
        type: 'success',
        text: `✔ 验证成功！已关联 Zone ID: ${data.zone_id || '成功'}`,
      });
      onSuccess(updatedCfg);
    } catch (err: any) {
      setStatusMsg({
        type: 'error',
        text: err.message || '网络请求错误',
      });
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/70 backdrop-blur-sm flex items-center justify-center p-4">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-md w-full p-6 shadow-2xl relative">
        <div className="flex justify-between items-center mb-4">
          <div>
            <h3 className="text-base font-bold text-white">Cloudflare API 与双栈配置</h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              用于自动化下发 A / AAAA 直连解析记录
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-white p-1 rounded hover:bg-slate-800 transition"
          >
            <X size={18} />
          </button>
        </div>

        {statusMsg && (
          <div
            className={`mb-4 text-xs p-3 rounded-lg flex items-center space-x-2 border ${
              statusMsg.type === 'success'
                ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/20'
                : 'bg-rose-500/10 text-rose-400 border-rose-500/20'
            }`}
          >
            {statusMsg.type === 'success' ? (
              <CheckCircle2 size={16} />
            ) : (
              <AlertCircle size={16} />
            )}
            <span>{statusMsg.text}</span>
          </div>
        )}

        <form onSubmit={handleSave} className="space-y-3.5 text-xs">
          <div>
            <label className="block text-slate-300 font-medium mb-1">
              Cloudflare API Token
            </label>
            <input
              type="password"
              required
              placeholder="需具备 Zone.DNS 编辑权限"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white font-mono focus:outline-none focus:border-sky-500"
            />
          </div>

          <div>
            <label className="block text-slate-300 font-medium mb-1">
              托管顶级主域名 (Domain)
            </label>
            <input
              type="text"
              required
              placeholder="例如: example.com"
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white font-mono focus:outline-none focus:border-sky-500"
            />
          </div>

          <div className="flex justify-end space-x-2.5 pt-3 border-t border-slate-800">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 font-medium transition"
            >
              关闭
            </button>
            <button
              type="submit"
              disabled={loading}
              className="px-5 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-white font-medium shadow-sm transition"
            >
              {loading ? '正在验证...' : '验证并保存'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
