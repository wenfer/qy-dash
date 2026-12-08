import React, { useEffect, useState } from 'react';
import { X, Shield, Sparkles, Loader2, CheckCircle2, AlertTriangle, Globe } from 'lucide-react';
import { ServerWARPConfig, ServerWithStats } from '../types';
import { getServerWARP, registerFreeWARP, saveServerWARP } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface WARPConfigModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: () => void;
  item: ServerWithStats | null;
}

const PRESET_META: { id: string; label: string; desc: string }[] = [
  { id: 'openai', label: 'OpenAI / ChatGPT', desc: 'openai.com, chatgpt.com' },
  { id: 'claude', label: 'Anthropic Claude', desc: 'claude.ai, anthropic.com' },
  { id: 'gemini', label: 'Google Gemini', desc: 'gemini.google.com, aistudio' },
  { id: 'google', label: 'Google / YouTube (防送中)', desc: 'google.com, youtube.com' },
  { id: 'netflix', label: 'Netflix', desc: 'netflix.com, nflxvideo.net' },
  { id: 'disney', label: 'Disney+', desc: 'disneyplus.com' },
  { id: 'tiktok', label: 'TikTok', desc: 'tiktok.com, tiktokv.com' },
];

export const WARPConfigModal: React.FC<WARPConfigModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  item,
}) => {
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [registering, setRegistering] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [statusMsg, setStatusMsg] = useState('');

  const [enabled, setEnabled] = useState(false);
  const [mode, setMode] = useState<'wireguard' | 'socks5'>('wireguard');
  const [routeMode, setRouteMode] = useState<'domains' | 'global'>('domains');
  const [presets, setPresets] = useState<string[]>(['openai', 'claude', 'gemini']);
  const [customDomainsText, setCustomDomainsText] = useState('');

  const [socksAddr, setSocksAddr] = useState('127.0.0.1:40000');
  const [socksUser, setSocksUser] = useState('');
  const [socksPass, setSocksPass] = useState('');
  const [hasSocksPass, setHasSocksPass] = useState(false);

  const [wgEndpoint, setWgEndpoint] = useState('engage.cloudflareclient.com:2408');
  const [wgPrivateKey, setWgPrivateKey] = useState('');
  const [hasWgPrivateKey, setHasWgPrivateKey] = useState(false);
  const [wgPublicKey, setWgPublicKey] = useState('bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=');
  const [wgAddrV4, setWgAddrV4] = useState('');
  const [wgAddrV6, setWgAddrV6] = useState('');
  const [wgReservedText, setWgReservedText] = useState('');
  const [wgMtu, setWgMtu] = useState(1280);

  const backdropProps = useModalBackdrop(() => {
    if (!saving && !registering) onClose();
  }, isOpen);

  useEffect(() => {
    if (!isOpen || !item) return;
    setErrorMsg('');
    setStatusMsg('');
    setLoading(true);
    getServerWARP(item.server.id)
      .then((res) => {
        const c = res.config;
        setEnabled(Boolean(c.enabled));
        setMode(c.mode === 'socks5' ? 'socks5' : 'wireguard');
        setRouteMode(c.route_mode === 'global' ? 'global' : 'domains');
        setPresets(c.presets || []);
        setCustomDomainsText((c.custom_domains || []).join('\n'));
        setSocksAddr(c.socks_addr || '127.0.0.1:40000');
        setSocksUser(c.socks_user || '');
        setSocksPass('');
        setHasSocksPass(Boolean(c.has_socks_pass));
        setWgEndpoint(c.wg_endpoint || 'engage.cloudflareclient.com:2408');
        setWgPrivateKey('');
        setHasWgPrivateKey(Boolean(c.has_wg_private_key));
        setWgPublicKey(c.wg_public_key || 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=');
        setWgAddrV4(c.wg_address_v4 || '');
        setWgAddrV6(c.wg_address_v6 || '');
        setWgReservedText((c.wg_reserved || []).join(','));
        setWgMtu(c.wg_mtu || 1280);
      })
      .catch((err) => setErrorMsg(err?.message || '读取 WARP 配置失败'))
      .finally(() => setLoading(false));
  }, [isOpen, item?.server.id]);

  if (!isOpen || !item) return null;

  const togglePreset = (id: string) => {
    setPresets((prev) => (prev.includes(id) ? prev.filter((p) => p !== id) : [...prev, id]));
  };

  const handleRegisterFree = async () => {
    setRegistering(true);
    setErrorMsg('');
    setStatusMsg('');
    try {
      const reg = await registerFreeWARP();
      setEnabled(true);
      setMode('wireguard');
      setWgEndpoint(reg.wg_endpoint || 'engage.cloudflareclient.com:2408');
      setWgPrivateKey(reg.wg_private_key || '');
      setHasWgPrivateKey(true);
      setWgPublicKey(reg.wg_public_key || 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=');
      setWgAddrV4(reg.wg_address_v4 || '');
      setWgAddrV6(reg.wg_address_v6 || '');
      setWgReservedText((reg.wg_reserved || []).join(','));
      setStatusMsg('已成功向 Cloudflare 注册免费 WARP 密钥与地址，请点击下方「保存并应用」写入核心。');
    } catch (err: any) {
      setErrorMsg(err?.message || '自动注册 WARP 失败');
    } finally {
      setRegistering(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorMsg('');
    setStatusMsg('');
    try {
      const reservedNums = wgReservedText
        .split(/[,，\s]+/)
        .map((s) => s.trim())
        .filter(Boolean)
        .map((s) => Number(s))
        .filter((n) => !Number.isNaN(n));

      const customDomains = customDomainsText
        .split(/[\n,，\s]+/)
        .map((s) => s.trim())
        .filter(Boolean);

      const payload: ServerWARPConfig = {
        enabled,
        mode,
        route_mode: routeMode,
        presets,
        custom_domains: customDomains,
        socks_addr: socksAddr.trim(),
        socks_user: socksUser.trim(),
        socks_pass: socksPass.trim(),
        wg_endpoint: wgEndpoint.trim(),
        wg_private_key: wgPrivateKey.trim(),
        wg_public_key: wgPublicKey.trim(),
        wg_address_v4: wgAddrV4.trim(),
        wg_address_v6: wgAddrV6.trim(),
        wg_reserved: reservedNums,
        wg_mtu: wgMtu || 1280,
      };
      const res = await saveServerWARP(item.server.id, payload);
      setStatusMsg(res.message);
      onSuccess();
    } catch (err: any) {
      setErrorMsg(err?.message || '保存 WARP 配置失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      {...backdropProps}
    >
      <div
        className="glass-modal rounded-xl max-w-2xl w-full p-4 sm:p-6 flex flex-col max-h-[90vh]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3 mb-4">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-white flex items-center space-x-2">
              <Shield size={18} className="text-accent shrink-0" />
              <span>节点级 WARP 出站分流 - [{item.server.name}]</span>
            </h3>
            <p className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
              由 VPS 上运行的 sing-box / Xray 核心直连 Cloudflare WARP 出口，解锁 AI 与流媒体并拉回送中定位
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            disabled={saving}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {errorMsg && (
          <div className="mb-3 p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-xs text-rose-600 dark:text-rose-300 flex items-center space-x-2">
            <AlertTriangle size={14} className="shrink-0" />
            <span>{errorMsg}</span>
          </div>
        )}
        {statusMsg && (
          <div className="mb-3 p-2.5 rounded-lg bg-ok/10 border border-ok/30 text-xs text-ok flex items-center space-x-2">
            <CheckCircle2 size={14} className="shrink-0" />
            <span>{statusMsg}</span>
          </div>
        )}

        {loading ? (
          <div className="py-12 flex items-center justify-center text-xs text-slate-500 space-x-2">
            <Loader2 size={15} className="animate-spin" />
            <span>正在加载 WARP 分流配置...</span>
          </div>
        ) : (
          <form onSubmit={handleSave} className="space-y-4 overflow-y-auto pr-1 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2 p-3 rounded-lg glass-section">
              <label className="flex items-center space-x-2 cursor-pointer font-medium text-slate-800 dark:text-white">
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={(e) => setEnabled(e.target.checked)}
                />
                <span>启用本节点 WARP 分流出站</span>
              </label>
              <button
                type="button"
                disabled={registering}
                onClick={handleRegisterFree}
                className="px-3 py-1.5 rounded-lg bg-accent/15 hover:bg-accent/25 border border-accent/30 text-accent font-semibold flex items-center space-x-1.5 cursor-pointer disabled:opacity-50"
              >
                {registering ? <Loader2 size={13} className="animate-spin" /> : <Sparkles size={13} />}
                <span>{registering ? '获取中...' : '获取免费 WARP 密钥'}</span>
              </button>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  WARP 接入方式
                </label>
                <select
                  value={mode}
                  onChange={(e) => setMode(e.target.value as 'wireguard' | 'socks5')}
                  className="glass-input w-full px-2.5 py-1.5"
                >
                  <option value="wireguard">核心原生 WireGuard（推荐，零额外进程）</option>
                  <option value="socks5">本机 WARP SOCKS5 代理（127.0.0.1:40000）</option>
                </select>
              </div>
              <div>
                <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  出站分流模式
                </label>
                <select
                  value={routeMode}
                  onChange={(e) => setRouteMode(e.target.value as 'domains' | 'global')}
                  className="glass-input w-full px-2.5 py-1.5"
                >
                  <option value="domains">仅命中解锁域名走 WARP（其余直连）</option>
                  <option value="global">全局流量走 WARP（兜底纯 IPv6 / 送中机）</option>
                </select>
              </div>
            </div>

            {mode === 'wireguard' ? (
              <div className="p-3 rounded-lg glass-section space-y-2.5">
                <div className="text-2xs font-semibold text-slate-700 dark:text-slate-200">WireGuard 隧道参数</div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-2xs text-slate-500 mb-1">Endpoint</label>
                    <input
                      value={wgEndpoint}
                      onChange={(e) => setWgEndpoint(e.target.value)}
                      placeholder="engage.cloudflareclient.com:2408"
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-2xs text-slate-500 mb-1">
                      私钥 Private Key {hasWgPrivateKey && !wgPrivateKey ? '（已安全保存，留空不修改）' : ''}
                    </label>
                    <input
                      type="password"
                      value={wgPrivateKey}
                      onChange={(e) => setWgPrivateKey(e.target.value)}
                      placeholder={hasWgPrivateKey ? '********（已保存）' : '点击上方按钮获取或粘贴私钥'}
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-2xs text-slate-500 mb-1">内网 IPv4 CIDR</label>
                    <input
                      value={wgAddrV4}
                      onChange={(e) => setWgAddrV4(e.target.value)}
                      placeholder="172.16.0.2/32"
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-2xs text-slate-500 mb-1">内网 IPv6 CIDR</label>
                    <input
                      value={wgAddrV6}
                      onChange={(e) => setWgAddrV6(e.target.value)}
                      placeholder="2606:4700:110:... /128"
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                  <div>
                    <label className="block text-2xs text-slate-500 mb-1">对端公钥 Public Key</label>
                    <input
                      value={wgPublicKey}
                      onChange={(e) => setWgPublicKey(e.target.value)}
                      className="glass-input w-full px-2.5 py-1.5 font-mono"
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label className="block text-2xs text-slate-500 mb-1">Reserved (3字节)</label>
                      <input
                        value={wgReservedText}
                        onChange={(e) => setWgReservedText(e.target.value)}
                        placeholder="如 12,34,56"
                        className="glass-input w-full px-2 py-1.5 font-mono"
                      />
                    </div>
                    <div>
                      <label className="block text-2xs text-slate-500 mb-1">MTU</label>
                      <input
                        type="number"
                        value={wgMtu}
                        onChange={(e) => setWgMtu(Number(e.target.value) || 1280)}
                        className="glass-input w-full px-2 py-1.5 font-mono"
                      />
                    </div>
                  </div>
                </div>
              </div>
            ) : (
              <div className="p-3 rounded-lg glass-section grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div>
                  <label className="block text-2xs text-slate-500 mb-1">SOCKS5 地址</label>
                  <input
                    value={socksAddr}
                    onChange={(e) => setSocksAddr(e.target.value)}
                    placeholder="127.0.0.1:40000"
                    className="glass-input w-full px-2.5 py-1.5 font-mono"
                  />
                </div>
                <div>
                  <label className="block text-2xs text-slate-500 mb-1">用户名 (可选)</label>
                  <input
                    value={socksUser}
                    onChange={(e) => setSocksUser(e.target.value)}
                    className="glass-input w-full px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="block text-2xs text-slate-500 mb-1">
                    密码 {hasSocksPass && !socksPass ? '(已保存)' : '(可选)'}
                  </label>
                  <input
                    type="password"
                    value={socksPass}
                    onChange={(e) => setSocksPass(e.target.value)}
                    placeholder={hasSocksPass ? '********' : ''}
                    className="glass-input w-full px-2.5 py-1.5"
                  />
                </div>
              </div>
            )}

            {routeMode === 'domains' && (
              <div className="space-y-2.5">
                <div>
                  <div className="flex items-center space-x-1.5 text-2xs font-semibold text-slate-700 dark:text-slate-200 mb-1.5">
                    <Globe size={12} className="text-accent" />
                    <span>快捷分流解锁预设</span>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {PRESET_META.map((p) => {
                      const active = presets.includes(p.id);
                      return (
                        <button
                          key={p.id}
                          type="button"
                          onClick={() => togglePreset(p.id)}
                          title={p.desc}
                          className={`px-2.5 py-1 rounded-lg border text-2xs transition cursor-pointer ${
                            active
                              ? 'bg-accent/15 border-accent/40 text-accent font-semibold'
                              : 'bg-white/40 dark:bg-white/[0.03] border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300'
                          }`}
                        >
                          {p.label}
                        </button>
                      );
                    })}
                  </div>
                </div>
                <div>
                  <label className="block text-2xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                    自定义域名后缀（每行或逗号分隔，如 <code className="font-mono">ipinfo.io</code>）
                  </label>
                  <textarea
                    rows={3}
                    value={customDomainsText}
                    onChange={(e) => setCustomDomainsText(e.target.value)}
                    placeholder="perplexity.ai&#10;grok.com"
                    className="glass-input w-full px-2.5 py-1.5 font-mono"
                  />
                </div>
              </div>
            )}

            <div className="flex justify-end space-x-2 pt-3 border-t border-slate-200/70 dark:border-slate-800">
              <button
                type="button"
                onClick={onClose}
                className="glass-btn px-3 py-1.5 cursor-pointer"
              >
                关闭
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/90 text-white font-semibold flex items-center space-x-1.5 cursor-pointer disabled:opacity-50"
              >
                {saving && <Loader2 size={13} className="animate-spin" />}
                <span>{saving ? '下发并重载核心中...' : '保存并热应用到核心'}</span>
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
};
