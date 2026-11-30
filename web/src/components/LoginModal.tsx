import React, { useState, useEffect } from 'react';
import { Lock, User, Activity, AlertCircle, Loader2, ShieldCheck, KeyRound, X } from 'lucide-react';
import { login, verify2FALogin, getAuthProviders } from '../utils/api';
import { useI18n } from '../i18n';

interface LoginModalProps {
  isOpen: boolean;
  onLoginSuccess: (username: string) => void;
  onCancel?: () => void;
  initialError?: string | null;
}

export const LoginModal: React.FC<LoginModalProps> = ({ isOpen, onLoginSuccess, onCancel, initialError }) => {
  const { t } = useI18n();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [totpCode, setTotpCode] = useState('');
  const [tempToken, setTempToken] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(initialError || null);
  const [oidcEnabled, setOidcEnabled] = useState(false);
  const [oidcProvider, setOidcProvider] = useState('SSO');

  useEffect(() => {
    if (initialError) setError(initialError);
  }, [initialError]);

  useEffect(() => {
    if (!isOpen) return;
    getAuthProviders()
      .then((p) => {
        setOidcEnabled(Boolean(p.oidc_enabled));
        if (p.oidc_provider_name) setOidcProvider(p.oidc_provider_name);
      })
      .catch(() => {});
  }, [isOpen]);

  if (!isOpen) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (tempToken) {
      if (!totpCode.trim()) {
        setError('请输入 6 位动态验证码或恢复码');
        return;
      }
      setLoading(true);
      setError(null);
      try {
        const res = await verify2FALogin(tempToken, totpCode.trim());
        setTempToken(null);
        setTotpCode('');
        onLoginSuccess(res.username);
      } catch (err: any) {
        setError(err.message || '两步验证失败');
      } finally {
        setLoading(false);
      }
      return;
    }

    if (!username.trim() || !password) {
      setError('请输入用户名和密码');
      return;
    }

    setLoading(true);
    setError(null);

    try {
      const res = await login(username.trim(), password);
      if (res.requires_2fa && res.temp_token) {
        setTempToken(res.temp_token);
        setTotpCode('');
        return;
      }
      if (res.username) {
        onLoginSuccess(res.username);
      }
    } catch (err: any) {
      setError(err.message || '登录失败，请检查账号密码');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 glass-backdrop">
      <div className="w-full max-w-sm glass-modal rounded-xl overflow-hidden animate-in fade-in zoom-in-95 duration-150 relative">
        {onCancel && (
          <button
            type="button"
            onClick={onCancel}
            className="absolute right-3 top-3 p-1.5 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-pointer"
          >
            <X size={16} />
          </button>
        )}

        {/* Header */}
        <div className="p-6 pb-4 border-b glass-chrome text-center">
          {tempToken ? (
            <ShieldCheck size={28} className="mx-auto mb-3 text-accent" />
          ) : (
            <Activity size={28} className="mx-auto mb-3 text-accent" />
          )}
          <h2 className="text-xl font-semibold text-slate-900 dark:text-white tracking-tight">
            {tempToken ? t('auth.totpTitle') : t('auth.loginTitle')}
          </h2>
          {tempToken && (
            <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">{t('auth.totpHint')}</p>
          )}
        </div>

        {/* Form */}
        <form onSubmit={handleSubmit} className="p-6 space-y-4">
          {error && (
            <div className="p-3 rounded-lg bg-bad/10 border border-bad/25 text-xs flex items-center space-x-2">
              <AlertCircle size={15} className="shrink-0 text-bad" />
              <span className="text-bad font-medium">{error}</span>
            </div>
          )}

          {tempToken ? (
            <>
              <div>
                <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
                  {t('auth.totpCode')}
                </label>
                <div className="relative">
                  <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400">
                    <ShieldCheck size={14} />
                  </div>
                  <input
                    type="text"
                    value={totpCode}
                    onChange={(e) => setTotpCode(e.target.value)}
                    autoFocus
                    placeholder="000000"
                    className="w-full pl-9 pr-3 py-2 glass-input rounded-lg text-xs font-mono tracking-widest text-slate-900 dark:text-white focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
              <button
                type="submit"
                disabled={loading}
                className="w-full py-2.5 px-4 bg-accent hover:bg-accent/85 disabled:opacity-50 text-white text-xs font-semibold rounded-lg transition flex items-center justify-center space-x-2 cursor-pointer"
              >
                {loading ? <Loader2 size={14} className="animate-spin" /> : null}
                <span>{loading ? t('auth.verifying') : t('auth.verifyBtn')}</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  setTempToken(null);
                  setTotpCode('');
                  setError(null);
                }}
                className="w-full py-1.5 text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer"
              >
                {t('auth.back')}
              </button>
            </>
          ) : (
            <>
              <div>
                <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
                  {t('auth.username')}
                </label>
                <div className="relative">
                  <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400 dark:text-slate-500">
                    <User size={14} />
                  </div>
                  <input
                    id="login-username"
                    name="username"
                    autoComplete="username"
                    type="text"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    required
                    autoFocus
                    placeholder="请输入用户名"
                    className="w-full pl-9 pr-3 py-2 glass-input rounded-lg text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent focus:ring-1 focus:ring-accent"
                  />
                </div>
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
                  {t('auth.password')}
                </label>
                <div className="relative">
                  <div className="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none text-slate-400 dark:text-slate-500">
                    <Lock size={14} />
                  </div>
                  <input
                    id="login-password"
                    name="password"
                    autoComplete="current-password"
                    type="password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    required
                    placeholder="请输入密码"
                    className="w-full pl-9 pr-3 py-2 glass-input rounded-lg text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent focus:ring-1 focus:ring-accent"
                  />
                </div>
              </div>

              <button
                id="login-submit"
                type="submit"
                disabled={loading}
                className="w-full mt-2 py-2.5 px-4 bg-accent hover:bg-accent/85 disabled:opacity-50 text-white text-xs font-semibold rounded-lg transition flex items-center justify-center space-x-2 cursor-pointer disabled:cursor-not-allowed shadow-xs"
              >
                {loading ? (
                  <>
                    <Loader2 size={14} className="animate-spin" />
                    <span>{t('auth.verifying')}</span>
                  </>
                ) : (
                  <span>{t('auth.submit')}</span>
                )}
              </button>

              {oidcEnabled && (
                <a
                  href="/api/v1/auth/oidc/login"
                  className="w-full py-2 px-4 glass-btn text-xs font-semibold rounded-lg text-slate-700 dark:text-slate-200 flex items-center justify-center space-x-2"
                >
                  <KeyRound size={14} className="text-accent" />
                  <span>{t('auth.ssoLogin', { provider: oidcProvider })}</span>
                </a>
              )}
            </>
          )}
        </form>
      </div>
    </div>
  );
};
