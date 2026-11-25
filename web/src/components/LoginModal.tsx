import React, { useState } from 'react';
import { Lock, User, Activity, AlertCircle, Loader2 } from 'lucide-react';
import { login } from '../utils/api';

interface LoginModalProps {
  isOpen: boolean;
  onLoginSuccess: (username: string) => void;
}

export const LoginModal: React.FC<LoginModalProps> = ({ isOpen, onLoginSuccess }) => {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!isOpen) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim() || !password) {
      setError('请输入用户名和密码');
      return;
    }

    setLoading(true);
    setError(null);

    try {
      const res = await login(username.trim(), password);
      onLoginSuccess(res.username);
    } catch (err: any) {
      setError(err.message || '登录失败，请检查账号密码');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-md bg-slate-950/60 dark:bg-slate-950/80">
      <div className="w-full max-w-sm glass-modal rounded-2xl overflow-hidden animate-in fade-in zoom-in-95 duration-150">
        {/* Header */}
        <div className="p-6 pb-4 border-b border-slate-200 dark:border-slate-800 text-center">
          <Activity size={28} className="mx-auto mb-3 text-accent" />
          <h2 className="text-xl font-semibold text-slate-900 dark:text-white tracking-tight">QY-DASH 控制台</h2>
        </div>

        {/* Form */}
        <form onSubmit={handleSubmit} className="p-6 space-y-4">
          {error && (
            <div className="p-3 rounded-lg bg-bad/10 border border-bad/25 text-xs flex items-center space-x-2">
              <AlertCircle size={15} className="shrink-0 text-bad" />
              <span className="text-bad font-medium">{error}</span>
            </div>
          )}

          <div>
            <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
              用户名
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
                className="w-full pl-9 pr-3 py-2 glass-chip rounded-lg text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent focus:ring-1 focus:ring-accent transition"
              />
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
              访问密码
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
                className="w-full pl-9 pr-3 py-2 glass-chip rounded-lg text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent focus:ring-1 focus:ring-accent transition"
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
                <span>正在验证...</span>
              </>
            ) : (
              <span>登 录</span>
            )}
          </button>
        </form>
      </div>
    </div>
  );
};
