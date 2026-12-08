import React, { useState, useEffect } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { PublicStatusConfig, OIDCConfig, ThemeConfig, ThemePack, CloudflareConfig, ServerWithStats } from '../types';
import {
  getPublicStatusSettings,
  savePublicStatusSettings,
  get2FAStatus,
  setup2FA,
  enable2FA,
  disable2FA,
  getOIDCSettings,
  saveOIDCSettings,
  getThemes,
  saveThemeSettings,
} from '../utils/api';
import { BUILTIN_THEME_PACKS, Theme, applyThemeToDocument } from '../utils/theme';
import { copyToClipboard } from '../utils/clipboard';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { CloudflareModal } from './CloudflareModal';
import { NotificationModal } from './NotificationModal';
import { PingTasksModal } from './PingTasksModal';
import { MCPModal } from './MCPModal';
import {
  X,
  Globe,
  ShieldCheck,
  KeyRound,
  Palette,
  Check,
  Copy,
  Loader2,
  AlertCircle,
  CheckCircle2,
  Trash2,
  Upload,
  ExternalLink,
  Radio,
  Cloud,
  Bell,
  Link2,
} from 'lucide-react';

export type SystemSettingsTab =
  | 'cloudflare'
  | 'notifications'
  | 'ping'
  | 'mcp'
  | 'public'
  | '2fa'
  | 'oidc'
  | 'appearance';

interface SystemSettingsModalProps {
  isOpen: boolean;
  onClose: () => void;
  initialTab?: SystemSettingsTab;
  theme: Theme;
  onThemeChange: (t: Theme) => void;
  onThemePackApplied?: (pack: ThemePack | null) => void;
  cfConfig?: CloudflareConfig | null;
  onCfConfigSuccess?: (cfg: CloudflareConfig) => void;
  servers?: ServerWithStats[];
}

export const SystemSettingsModal: React.FC<SystemSettingsModalProps> = ({
  isOpen,
  onClose,
  initialTab = 'cloudflare',
  theme,
  onThemeChange,
  onThemePackApplied,
  cfConfig = null,
  onCfConfigSuccess,
  servers = [],
}) => {
  const [activeTab, setActiveTab] = useState<SystemSettingsTab>(initialTab);
  const [statusMsg, setStatusMsg] = useState<{ text: string; error?: boolean } | null>(null);
  const [loading, setLoading] = useState(false);

  // Public status state
  const [pubCfg, setPubCfg] = useState<PublicStatusConfig>({
    enabled: false,
    site_title: 'QY-DASH Status',
    site_subtitle: 'Real-time Server & Network Telemetry',
    show_offline_servers: true,
    show_ping_charts: true,
  });

  // 2FA state
  const [twoFAEnabled, setTwoFAEnabled] = useState(false);
  const [recoveryCount, setRecoveryCount] = useState(0);
  const [setupSecret, setSetupSecret] = useState('');
  const [setupURL, setSetupURL] = useState('');
  const [verifyCode, setVerifyCode] = useState('');
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [disablePass, setDisablePass] = useState('');
  const [disableCode, setDisableCode] = useState('');

  // OIDC state
  const [oidcCfg, setOidcCfg] = useState<OIDCConfig>({
    enabled: false,
    provider_name: 'Authentik / Authelia',
    issuer_url: '',
    client_id: '',
    client_secret: '',
    redirect_url: '',
    scopes: 'openid profile email',
    allowed_users: [],
    allow_all_users: false,
  });
  const [allowedUsersText, setAllowedUsersText] = useState('');

  // Theme config state
  const [themeCfg, setThemeCfg] = useState<ThemeConfig>({
    active_theme_id: 'apple-glass',
    default_mode: theme,
    custom_packs: [],
  });
  const [importJSON, setImportJSON] = useState('');
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const backdropProps = useModalBackdrop(onClose, isOpen);

  useEffect(() => {
    if (!isOpen) return;
    setActiveTab(initialTab);
    setStatusMsg(null);
    setLoading(true);
    Promise.all([
      getPublicStatusSettings().catch(() => null),
      get2FAStatus().catch(() => null),
      getOIDCSettings().catch(() => null),
      getThemes().catch(() => null),
    ])
      .then(([pub, tfa, oidc, thm]) => {
        if (pub) setPubCfg(pub);
        if (tfa) {
          setTwoFAEnabled(tfa.enabled);
          setRecoveryCount(tfa.recovery_codes_count || 0);
        }
        if (oidc) {
          setOidcCfg(oidc);
          setAllowedUsersText((oidc.allowed_users || []).join(', '));
        }
        if (thm) setThemeCfg(thm);
      })
      .finally(() => setLoading(false));
  }, [isOpen, initialTab]);

  if (!isOpen) return null;

  const copyText = (val: string, key: string) => {
    void copyToClipboard(val);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(null), 1800);
  };

  const handleSavePublic = async (e: React.FormEvent) => {
    e.preventDefault();
    setStatusMsg(null);
    try {
      const saved = await savePublicStatusSettings(pubCfg);
      setPubCfg(saved);
      setStatusMsg({ text: '公开状态页配置已保存' });
    } catch (err: any) {
      setStatusMsg({ text: err.message, error: true });
    }
  };

  const handleSetup2FA = async () => {
    setStatusMsg(null);
    try {
      const res = await setup2FA();
      setSetupSecret(res.secret);
      setSetupURL(res.otpauth_url);
      setRecoveryCodes([]);
    } catch (err: any) {
      setStatusMsg({ text: err.message, error: true });
    }
  };

  const handleEnable2FA = async (e: React.FormEvent) => {
    e.preventDefault();
    setStatusMsg(null);
    try {
      const res = await enable2FA(verifyCode.trim());
      setTwoFAEnabled(true);
      setRecoveryCodes(res.recovery_codes || []);
      setRecoveryCount(res.recovery_codes?.length || 8);
      setSetupSecret('');
      setSetupURL('');
      setVerifyCode('');
      setStatusMsg({ text: '两步验证 (2FA) 已启用！请妥善保存下方恢复码。' });
    } catch (err: any) {
      setStatusMsg({ text: err.message, error: true });
    }
  };

  const handleDisable2FA = async (e: React.FormEvent) => {
    e.preventDefault();
    setStatusMsg(null);
    try {
      await disable2FA(disablePass, disableCode.trim());
      setTwoFAEnabled(false);
      setRecoveryCodes([]);
      setDisablePass('');
      setDisableCode('');
      setStatusMsg({ text: '已关闭两步验证 (2FA)' });
    } catch (err: any) {
      setStatusMsg({ text: err.message, error: true });
    }
  };

  const handleSaveOIDC = async (e: React.FormEvent) => {
    e.preventDefault();
    setStatusMsg(null);
    const allowed = allowedUsersText
      .split(/[\n,]/)
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      await saveOIDCSettings({ ...oidcCfg, allowed_users: allowed });
      setStatusMsg({ text: 'OIDC 单点登录配置已保存' });
    } catch (err: any) {
      setStatusMsg({ text: err.message, error: true });
    }
  };

  const allPacks: ThemePack[] = [...BUILTIN_THEME_PACKS, ...(themeCfg.custom_packs || [])];

  const handleSelectPack = async (pack: ThemePack) => {
    const nextCfg: ThemeConfig = { ...themeCfg, active_theme_id: pack.id, default_mode: theme };
    setThemeCfg(nextCfg);
    applyThemeToDocument(theme, pack);
    onThemePackApplied?.(pack);
    try {
      await saveThemeSettings(nextCfg);
      setStatusMsg({ text: `已应用主题「${pack.name}」` });
    } catch (err: any) {
      setStatusMsg({ text: err.message, error: true });
    }
  };

  const handleImportPack = async () => {
    setStatusMsg(null);
    try {
      const parsed = JSON.parse(importJSON) as ThemePack;
      if (!parsed.id || !parsed.name) {
        throw new Error('主题包 JSON 必须包含 id 与 name 字段');
      }
      const filtered = (themeCfg.custom_packs || []).filter((p) => p.id !== parsed.id);
      const nextCfg: ThemeConfig = {
        ...themeCfg,
        active_theme_id: parsed.id,
        custom_packs: [...filtered, parsed],
      };
      await saveThemeSettings(nextCfg);
      setThemeCfg(nextCfg);
      applyThemeToDocument(theme, parsed);
      onThemePackApplied?.(parsed);
      setImportJSON('');
      setStatusMsg({ text: `已导入并应用主题包「${parsed.name}」` });
    } catch (err: any) {
      setStatusMsg({ text: err.message || '主题包 JSON 格式无效', error: true });
    }
  };

  const handleDeleteCustomPack = async (id: string) => {
    const remaining = (themeCfg.custom_packs || []).filter((p) => p.id !== id);
    const activeId = themeCfg.active_theme_id === id ? 'apple-glass' : themeCfg.active_theme_id;
    const nextCfg: ThemeConfig = { ...themeCfg, active_theme_id: activeId, custom_packs: remaining };
    await saveThemeSettings(nextCfg);
    setThemeCfg(nextCfg);
    const fallback = BUILTIN_THEME_PACKS[0];
    if (activeId === 'apple-glass') {
      applyThemeToDocument(theme, fallback);
      onThemePackApplied?.(fallback);
    }
  };

  const publicUrl = `${window.location.origin}/#/status`;
  const oidcCallbackUrl = `${window.location.origin}/api/v1/auth/oidc/callback`;

  const settingsGroups: Array<{
    group: string;
    items: ReadonlyArray<{ id: SystemSettingsTab; label: string; icon: React.ComponentType<{ size?: number; className?: string }> }>;
  }> = [
    {
      group: '网络',
      items: [
        { id: 'cloudflare', label: 'Cloudflare', icon: Cloud },
        { id: 'ping', label: '定时 Ping', icon: Radio },
        { id: 'mcp', label: 'MCP', icon: Link2 },
      ],
    },
    {
      group: '通用',
      items: [
        { id: 'notifications', label: '通知', icon: Bell },
        { id: 'public', label: '状态页', icon: Globe },
        { id: 'appearance', label: '外观', icon: Palette },
      ],
    },
    {
      group: '安全',
      items: [
        { id: '2fa', label: '两步验证', icon: ShieldCheck },
        { id: 'oidc', label: 'OIDC', icon: KeyRound },
      ],
    },
  ];
  const activeGroupLabel = settingsGroups.find((g) => g.items.some((i) => i.id === activeTab))?.group || '网络';

  return (
    <div className="fixed inset-0 z-50 overflow-y-auto glass-backdrop flex items-center justify-center p-3 sm:p-4" {...backdropProps}>
      <div className="relative glass-modal rounded-[22px] w-full max-w-4xl overflow-hidden my-6 flex flex-col max-h-[90vh]" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between px-5 py-3.5 border-b glass-chrome shrink-0">
          <div className="flex items-center gap-2.5">
            <h3 className="text-base font-semibold text-slate-900 dark:text-white">设置</h3>
            <span className="text-xs text-slate-500 dark:text-slate-400">{activeGroupLabel}</span>
          </div>
          <button onClick={onClose} className="p-1.5 rounded-full text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-white/60 dark:hover:bg-white/10 cursor-pointer" aria-label="关闭设置">
            <X size={17} />
          </button>
        </div>

        {/* 窄屏横向分类导航 */}
        <div className="md:hidden flex border-b glass-chrome px-4 py-2 gap-1.5 overflow-x-auto shrink-0">
          {settingsGroups.flatMap((g) => g.items).map((tab) => {
            const Icon = tab.icon;
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => {
                  setActiveTab(tab.id);
                  setStatusMsg(null);
                }}
                className={`px-3 py-1 rounded-full text-xs font-medium transition flex items-center gap-1.5 whitespace-nowrap cursor-pointer ${
                  active
                    ? 'glass-seg-active font-semibold'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                }`}
              >
                <Icon size={13} className={active ? 'text-accent' : ''} />
                <span>{tab.label}</span>
              </button>
            );
          })}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-12 flex-1 min-h-0 overflow-hidden">
          {/* 桌面左侧分组侧栏 */}
          <aside className="hidden md:block md:col-span-4 lg:col-span-3 border-r glass-chrome p-3 space-y-4 overflow-y-auto">
            {settingsGroups.map((grp) => (
              <div key={grp.group} className="space-y-1">
                <div className="px-2.5 text-2xs font-semibold text-slate-500 dark:text-slate-400">{grp.group}</div>
                {grp.items.map((tab) => {
                  const Icon = tab.icon;
                  const active = activeTab === tab.id;
                  return (
                    <button
                      key={tab.id}
                      type="button"
                      onClick={() => {
                        setActiveTab(tab.id);
                        setStatusMsg(null);
                      }}
                      className={`w-full text-left px-2.5 py-2 rounded-[10px] text-xs transition flex items-center gap-2 cursor-pointer ${
                        active
                          ? 'glass-seg-active font-semibold'
                          : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-white/40 dark:hover:bg-white/[0.06]'
                      }`}
                    >
                      <Icon size={14} className={active ? 'text-accent' : ''} />
                      <span>{tab.label}</span>
                    </button>
                  );
                })}
              </div>
            ))}
          </aside>

          {/* 右侧配置内容区 */}
          <div className="md:col-span-8 lg:col-span-9 p-5 sm:p-6 space-y-4 overflow-y-auto text-xs">
          {statusMsg && (
            <div className={`p-3 rounded-lg border flex items-center gap-2 glass-section ${statusMsg.error ? 'border-bad/40 text-bad' : 'border-ok/40 text-ok'}`}>
              {statusMsg.error ? <AlertCircle size={14} /> : <CheckCircle2 size={14} />}
              <span>{statusMsg.text}</span>
            </div>
          )}

          {activeTab === 'cloudflare' ? (
            <CloudflareModal
              embedded
              isOpen={isOpen && activeTab === 'cloudflare'}
              onClose={onClose}
              initialConfig={cfConfig}
              onSuccess={(cfg) => onCfConfigSuccess?.(cfg)}
            />
          ) : activeTab === 'notifications' ? (
            <NotificationModal
              embedded
              isOpen={isOpen && activeTab === 'notifications'}
              onClose={onClose}
            />
          ) : activeTab === 'ping' ? (
            <PingTasksModal
              embedded
              isOpen={isOpen && activeTab === 'ping'}
              onClose={onClose}
              servers={servers}
            />
          ) : activeTab === 'mcp' ? (
            <MCPModal
              embedded
              isOpen={isOpen && activeTab === 'mcp'}
              onClose={onClose}
            />
          ) : loading ? (
            <div className="py-10 flex justify-center">
              <Loader2 size={18} className="animate-spin text-accent" />
            </div>
          ) : activeTab === 'public' ? (
            <form onSubmit={handleSavePublic} className="space-y-3.5">
              <div className="flex items-center justify-between p-3.5 rounded-lg glass-section">
                <div>
                  <div className="font-semibold text-slate-900 dark:text-white">启用公开只读状态页</div>
                  <div className="text-2xs text-slate-500 mt-0.5">
                    访客无需登录即可查看公开节点负载与 Ping 趋势，自动隐藏 IP、账单与管理入口
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={pubCfg.enabled}
                  onChange={(e) => setPubCfg({ ...pubCfg, enabled: e.target.checked })}
                  className="h-4 w-4 accent-blue-600 cursor-pointer"
                />
              </div>

              <div className="p-3 rounded-lg glass-section flex items-center justify-between gap-2">
                <div className="truncate font-mono text-slate-600 dark:text-slate-300">{publicUrl}</div>
                <div className="flex items-center gap-2 shrink-0">
                  <button type="button" onClick={() => copyText(publicUrl, 'pub')} className="px-2.5 py-1 rounded glass-btn flex items-center gap-1 cursor-pointer">
                    {copiedKey === 'pub' ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                    <span>复制链接</span>
                  </button>
                  <a href="#/status" target="_blank" rel="noreferrer" className="px-2.5 py-1 rounded glass-btn flex items-center gap-1 text-accent">
                    <ExternalLink size={12} />
                    <span>预览</span>
                  </a>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block font-medium mb-1">状态页标题</label>
                  <input
                    type="text"
                    value={pubCfg.site_title}
                    onChange={(e) => setPubCfg({ ...pubCfg, site_title: e.target.value })}
                    className="w-full glass-input rounded-lg px-3 py-2"
                  />
                </div>
                <div>
                  <label className="block font-medium mb-1">副标题 / 公告</label>
                  <input
                    type="text"
                    value={pubCfg.site_subtitle}
                    onChange={(e) => setPubCfg({ ...pubCfg, site_subtitle: e.target.value })}
                    className="w-full glass-input rounded-lg px-3 py-2"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <label className="flex items-center justify-between p-3 rounded-lg glass-section cursor-pointer">
                  <span>显示离线主机</span>
                  <input
                    type="checkbox"
                    checked={pubCfg.show_offline_servers}
                    onChange={(e) => setPubCfg({ ...pubCfg, show_offline_servers: e.target.checked })}
                    className="h-4 w-4"
                  />
                </label>
                <label className="flex items-center justify-between p-3 rounded-lg glass-section cursor-pointer">
                  <span>向访客开放 Ping 走势</span>
                  <input
                    type="checkbox"
                    checked={pubCfg.show_ping_charts}
                    onChange={(e) => setPubCfg({ ...pubCfg, show_ping_charts: e.target.checked })}
                    className="h-4 w-4"
                  />
                </label>
              </div>

              <div className="flex items-center justify-end">
                <button type="submit" className="px-4 py-2 rounded-lg bg-accent text-white font-semibold cursor-pointer">
                  保存状态页配置
                </button>
              </div>
            </form>
          ) : activeTab === '2fa' ? (
            <div className="space-y-4">
              <div className="p-3.5 rounded-lg glass-section flex items-center justify-between">
                <div>
                  <div className="font-semibold text-slate-900 dark:text-white">
                    TOTP 两步验证状态：{twoFAEnabled ? <span className="text-ok">已启用</span> : <span className="text-slate-500">未启用</span>}
                  </div>
                  <div className="text-2xs text-slate-500 mt-0.5">
                    支持 Google Authenticator / Authy / 1Password / Bitwarden ({twoFAEnabled ? `剩余 ${recoveryCount} 个恢复码` : '建议开启以防止口令泄露'})
                  </div>
                </div>
                {!twoFAEnabled && !setupSecret && (
                  <button type="button" onClick={handleSetup2FA} className="px-3 py-1.5 rounded-lg bg-accent text-white font-semibold cursor-pointer">
                    开始绑定 2FA
                  </button>
                )}
              </div>

              {setupSecret && (
                <form onSubmit={handleEnable2FA} className="p-4 rounded-lg glass-section space-y-3 border border-accent/25">
                  <div className="flex flex-col sm:flex-row items-center gap-4">
                    <div className="p-2.5 bg-white rounded-lg shrink-0">
                      <QRCodeSVG value={setupURL} size={132} />
                    </div>
                    <div className="space-y-2 flex-1 min-w-0">
                      <div className="font-semibold text-slate-800 dark:text-white">1. 使用验证器 App 扫描左侧二维码</div>
                      <div className="text-2xs text-slate-500">或手动输入密钥:</div>
                      <div className="flex items-center gap-2">
                        <code className="px-2 py-1 rounded glass-chip font-mono text-xs break-all">{setupSecret}</code>
                        <button type="button" onClick={() => copyText(setupSecret, 'totp')} className="p-1.5 rounded glass-btn cursor-pointer">
                          {copiedKey === 'totp' ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                        </button>
                      </div>
                      <div className="font-semibold text-slate-800 dark:text-white pt-1">2. 输入 6 位动态验证码确认启用</div>
                      <div className="flex items-center gap-2">
                        <input
                          type="text"
                          required
                          maxLength={6}
                          value={verifyCode}
                          onChange={(e) => setVerifyCode(e.target.value)}
                          placeholder="000000"
                          className="w-36 glass-input rounded-lg px-3 py-1.5 font-mono text-center tracking-widest"
                        />
                        <button type="submit" className="px-4 py-1.5 rounded-lg bg-accent text-white font-semibold cursor-pointer">
                          验证并启用
                        </button>
                      </div>
                    </div>
                  </div>
                </form>
              )}

              {recoveryCodes.length > 0 && (
                <div className="p-4 rounded-lg border border-warn/40 glass-section space-y-2">
                  <div className="font-semibold text-warn">请立即保存备用恢复码（仅显示一次）</div>
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 font-mono text-xs">
                    {recoveryCodes.map((c) => (
                      <div key={c} className="px-2 py-1 rounded glass-chip text-center select-all">
                        {c}
                      </div>
                    ))}
                  </div>
                  <button
                    type="button"
                    onClick={() => copyText(recoveryCodes.join('\n'), 'rec')}
                    className="px-3 py-1 rounded glass-btn text-2xs inline-flex items-center gap-1 cursor-pointer"
                  >
                    {copiedKey === 'rec' ? <Check size={12} className="text-ok" /> : <Copy size={12} />}
                    <span>复制全部恢复码</span>
                  </button>
                </div>
              )}

              {twoFAEnabled && (
                <form onSubmit={handleDisable2FA} className="p-4 rounded-lg glass-section space-y-3 border border-bad/25">
                  <div className="font-semibold text-bad">关闭两步验证</div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    <input
                      type="password"
                      required
                      value={disablePass}
                      onChange={(e) => setDisablePass(e.target.value)}
                      placeholder="当前管理员密码"
                      className="glass-input rounded-lg px-3 py-1.5"
                    />
                    <input
                      type="text"
                      required
                      value={disableCode}
                      onChange={(e) => setDisableCode(e.target.value)}
                      placeholder="6 位动态码或恢复码"
                      className="glass-input rounded-lg px-3 py-1.5 font-mono"
                    />
                  </div>
                  <button type="submit" className="px-3.5 py-1.5 rounded-lg bg-bad text-white font-semibold cursor-pointer">
                    确认停用 2FA
                  </button>
                </form>
              )}
            </div>
          ) : activeTab === 'oidc' ? (
            <form onSubmit={handleSaveOIDC} className="space-y-3">
              <div className="flex items-center justify-between p-3.5 rounded-lg glass-section">
                <div>
                  <div className="font-semibold text-slate-900 dark:text-white">启用 OIDC / OAuth2 单点登录</div>
                  <div className="text-2xs text-slate-500 mt-0.5">兼容 Authentik、Authelia、Keycloak、Cloudflare Access、Google 等</div>
                </div>
                <input
                  type="checkbox"
                  checked={oidcCfg.enabled}
                  onChange={(e) => setOidcCfg({ ...oidcCfg, enabled: e.target.checked })}
                  className="h-4 w-4 cursor-pointer"
                />
              </div>

              <div className="p-3 rounded-lg glass-section flex items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="text-2xs text-slate-400">回调地址 (Redirect URI)</div>
                  <div className="font-mono truncate text-slate-700 dark:text-slate-300">{oidcCallbackUrl}</div>
                </div>
                <button type="button" onClick={() => copyText(oidcCallbackUrl, 'oidc')} className="px-2.5 py-1 rounded glass-btn shrink-0 cursor-pointer">
                  {copiedKey === 'oidc' ? '已复制' : '复制'}
                </button>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block font-medium mb-1">按钮显示名称</label>
                  <input
                    type="text"
                    value={oidcCfg.provider_name}
                    onChange={(e) => setOidcCfg({ ...oidcCfg, provider_name: e.target.value })}
                    placeholder="Authentik / Google"
                    className="w-full glass-input rounded-lg px-3 py-1.5"
                  />
                </div>
                <div>
                  <label className="block font-medium mb-1">Issuer URL (自动发现 .well-known)</label>
                  <input
                    type="url"
                    value={oidcCfg.issuer_url}
                    onChange={(e) => setOidcCfg({ ...oidcCfg, issuer_url: e.target.value })}
                    placeholder="https://auth.example.com/application/o/qy-dash/"
                    className="w-full glass-input rounded-lg px-3 py-1.5 font-mono"
                  />
                </div>
                <div>
                  <label className="block font-medium mb-1">Client ID</label>
                  <input
                    type="text"
                    value={oidcCfg.client_id}
                    onChange={(e) => setOidcCfg({ ...oidcCfg, client_id: e.target.value })}
                    className="w-full glass-input rounded-lg px-3 py-1.5 font-mono"
                  />
                </div>
                <div>
                  <label className="block font-medium mb-1">Client Secret</label>
                  <input
                    type="password"
                    value={oidcCfg.client_secret || ''}
                    onChange={(e) => setOidcCfg({ ...oidcCfg, client_secret: e.target.value })}
                    className="w-full glass-input rounded-lg px-3 py-1.5 font-mono"
                  />
                </div>
              </div>

              <div>
                <label className="block font-medium mb-1">允许登录的用户白名单（邮箱或用户名，逗号分隔）</label>
                <input
                  type="text"
                  value={allowedUsersText}
                  onChange={(e) => setAllowedUsersText(e.target.value)}
                  placeholder="admin@example.com, alice"
                  className="w-full glass-input rounded-lg px-3 py-1.5 font-mono"
                />
              </div>

              <label className="flex items-center justify-between p-3 rounded-lg glass-section cursor-pointer">
                <span className="text-slate-700 dark:text-slate-300">允许该 IdP 下所有已认证用户直接登录管理面板（仅私密 IdP 推荐）</span>
                <input
                  type="checkbox"
                  checked={oidcCfg.allow_all_users}
                  onChange={(e) => setOidcCfg({ ...oidcCfg, allow_all_users: e.target.checked })}
                  className="h-4 w-4"
                />
              </label>

              <div className="flex justify-end">
                <button type="submit" className="px-4 py-2 rounded-lg bg-accent text-white font-semibold cursor-pointer">
                  保存 OIDC 配置
                </button>
              </div>
            </form>
          ) : (
            <div className="space-y-4">
              {/* Color Mode */}
              <div className="p-3 rounded-lg glass-section flex items-center justify-between gap-3">
                <span className="font-semibold">明暗外观模式</span>
                <div className="flex gap-2 w-48">
                  {(['light', 'dark'] as Theme[]).map((m) => (
                    <button
                      key={m}
                      type="button"
                      onClick={() => onThemeChange(m)}
                      className={`flex-1 py-1.5 rounded-lg border font-medium cursor-pointer ${
                        theme === m ? 'border-accent bg-accent/10 text-accent' : 'border-slate-200 dark:border-slate-700'
                      }`}
                    >
                      {m === 'light' ? '浅色' : '深色'}
                    </button>
                  ))}
                </div>
              </div>

              {/* Theme Packs */}
              <div className="space-y-2">
                <div className="font-semibold text-slate-800 dark:text-white">内置与社区主题包</div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  {allPacks.map((pack) => {
                    const isActive = themeCfg.active_theme_id === pack.id;
                    const isCustom = (themeCfg.custom_packs || []).some((c) => c.id === pack.id);
                    const accentColor = (theme === 'dark' ? pack.dark?.['--accent'] : pack.light?.['--accent']) || '#0a84ff';
                    return (
                      <div
                        key={pack.id}
                        onClick={() => handleSelectPack(pack)}
                        className={`p-3 rounded-lg border cursor-pointer transition flex items-center justify-between gap-2 ${
                          isActive ? 'border-accent bg-accent/10' : 'border-slate-200 dark:border-slate-800 glass-section'
                        }`}
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-2 font-semibold text-slate-900 dark:text-white">
                            <span className="w-3 h-3 rounded-full shrink-0" style={{ backgroundColor: accentColor }} />
                            <span className="truncate">{pack.name}</span>
                          </div>
                          <div className="text-2xs text-slate-500 truncate mt-0.5">
                            {pack.description || pack.author || pack.id}
                          </div>
                        </div>
                        <div className="flex items-center gap-1 shrink-0">
                          {isActive && <Check size={14} className="text-accent" />}
                          {isCustom && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                handleDeleteCustomPack(pack.id);
                              }}
                              className="p-1 rounded hover:bg-bad/10 text-bad"
                            >
                              <Trash2 size={12} />
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>

              {/* Community Theme Pack JSON Importer */}
              <div className="p-3.5 rounded-lg glass-section space-y-2">
                <div className="flex items-center justify-between">
                  <span className="font-semibold flex items-center gap-1.5">
                    <Upload size={13} className="text-accent" />
                    <span>导入社区主题包 (JSON)</span>
                  </span>
                  <button
                    type="button"
                    onClick={() =>
                      setImportJSON(
                        JSON.stringify(
                          {
                            id: 'nord-frost',
                            name: 'Nord Frost',
                            author: 'Community',
                            description: '北欧极光冷色调主题包',
                            light: { '--accent': '#5e81ac', '--ok': '#a3be8c', '--warn': '#ebcb8b', '--bad': '#bf616a' },
                            dark: { '--accent': '#88c0d0', '--ok': '#a3be8c', '--warn': '#ebcb8b', '--bad': '#bf616a' },
                          },
                          null,
                          2
                        )
                      )
                    }
                    className="text-2xs text-accent hover:underline cursor-pointer"
                  >
                    填入示例模板
                  </button>
                </div>
                <textarea
                  rows={4}
                  value={importJSON}
                  onChange={(e) => setImportJSON(e.target.value)}
                  placeholder='{"id":"my-theme","name":"My Theme","light":{"--accent":"#0a84ff"},"dark":{"--accent":"#409cff"}}'
                  className="w-full glass-input rounded-lg p-2.5 font-mono text-2xs"
                />
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={handleImportPack}
                    disabled={!importJSON.trim()}
                    className="px-3.5 py-1.5 rounded-lg bg-accent disabled:opacity-50 text-white font-semibold cursor-pointer"
                  >
                    导入并应用主题包
                  </button>
                </div>
              </div>
            </div>
          )}
          </div>
        </div>
      </div>
    </div>
  );
};
