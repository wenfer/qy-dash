import React from 'react';
import { Settings, Plus, LayoutGrid, List, Activity, User, LogOut, Network, Share2, Sun, Moon, Server, Bell, Boxes, FileCode2, Eye, EyeOff, Radio, Sliders } from 'lucide-react';
import * as LucideIcons from 'lucide-react';
import { APP_VERSION } from '../utils/version';
import { Theme } from '../utils/theme';
import { usePluginTabs } from '../plugins/registry';
import { LOCALE_OPTIONS, useI18n } from '../i18n';

export type NavPage = 'servers' | 'subscriptions' | 'scripts' | string;

interface HeaderProps {
  currentPage: NavPage;
  onNavigatePage: (page: NavPage) => void;
  onAddServer: () => void;
  onOpenCloudflare: () => void;
  onOpenNotification?: () => void;
  onOpenPortCheck?: () => void;
  onOpenPluginMarket?: () => void;
  onOpenPingTasks?: () => void;
  onOpenSystemSettings?: () => void;
  viewMode: 'grid' | 'table';
  onToggleViewMode: (mode: 'grid' | 'table') => void;
  wsConnected: boolean;
  username?: string;
  onLogout: () => void;
  theme: Theme;
  onToggleTheme: () => void;
  privacyMode?: boolean;
  onTogglePrivacy?: () => void;
}

export const Header: React.FC<HeaderProps> = ({
  currentPage,
  onNavigatePage,
  onAddServer,
  onOpenCloudflare,
  onOpenNotification,
  onOpenPortCheck,
  onOpenPluginMarket,
  onOpenPingTasks,
  onOpenSystemSettings,
  viewMode,
  onToggleViewMode,
  wsConnected,
  username,
  onLogout,
  theme,
  onToggleTheme,
  privacyMode = false,
  onTogglePrivacy,
}) => {
  const { locale, setLocale, t } = useI18n();
  const pluginTabs = usePluginTabs();

  const renderTabIcon = (icon?: string | React.ComponentType<{ className?: string; size?: number }>) => {
    if (!icon) return <Boxes size={13} />;
    if (typeof icon === 'function') {
      const IconComp = icon;
      return <IconComp size={13} />;
    }
    const LucideIcon = (LucideIcons as any)[icon];
    if (LucideIcon) {
      return <LucideIcon size={13} />;
    }
    return <Boxes size={13} />;
  };
  return (
    <header className="sticky top-3 z-40 px-3 sm:px-4">
      <div className="max-w-[1600px] 2xl:max-w-[1840px] 4xl:max-w-[2200px] 5xl:max-w-[2560px] 6xl:max-w-[2880px] 7xl:max-w-[3360px] mx-auto glass-panel px-4 sm:px-5 min-h-14 py-2.5 flex flex-wrap items-center justify-between gap-3">
        {/* Brand Title & Real-time Stream Status */}
        <div className="flex items-center space-x-3 sm:space-x-4">
          <div className="flex items-center space-x-2.5">
            <Activity size={18} className="text-accent shrink-0" />
            <div>
              <div className="flex items-center space-x-2">
                <h1 className="text-base font-semibold text-slate-900 dark:text-white tracking-tight font-sans">QY-DASH</h1>
                <span className="text-xs font-mono text-slate-400 dark:text-slate-500 tabular-nums" title={`控制台版本: v${APP_VERSION}`}>
                  v{APP_VERSION}
                </span>
              </div>
              <div className="text-2xs text-slate-500 dark:text-slate-400 flex items-center space-x-1.5">
                <span
                  className={`w-1.5 h-1.5 rounded-full ${
                    wsConnected ? 'bg-ok' : 'bg-warn'
                  }`}
                />
                <span className="font-normal text-slate-600 dark:text-slate-400">{wsConnected ? t('header.wsConnected') : t('header.wsReconnecting')}</span>
              </div>
            </div>
          </div>

          <div className="h-5 w-px bg-slate-200 dark:bg-slate-800 hidden sm:block mx-1" />

          {/* Navigation Tabs: 主机监控 & 订阅转换 */}
          <nav className="flex items-center space-x-1 glass-chip p-0.5">
            <button
              onClick={() => onNavigatePage('servers')}
              className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                currentPage === 'servers'
                  ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <Server size={13} className={currentPage === 'servers' ? 'text-accent' : ''} />
              <span>{t('nav.servers')}</span>
            </button>
            <button
              onClick={() => onNavigatePage('subscriptions')}
              className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                currentPage === 'subscriptions'
                  ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <Share2 size={13} className={currentPage === 'subscriptions' ? 'text-accent' : ''} />
              <span>{t('nav.subscriptions')}</span>
            </button>
            <button
              onClick={() => onNavigatePage('scripts')}
              className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                currentPage === 'scripts'
                  ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <FileCode2 size={13} className={currentPage === 'scripts' ? 'text-accent' : ''} />
              <span>{t('nav.scripts')}</span>
            </button>

            {/* Dynamic Plugin Navigation Tabs */}
            {pluginTabs.map((tab) => {
              const isActive = currentPage === tab.id;
              return (
                <button
                  key={tab.id}
                  onClick={() => onNavigatePage(tab.id)}
                  className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                    isActive
                      ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                      : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                  }`}
                  title={tab.title}
                >
                  <span className={isActive ? 'text-accent' : ''}>
                    {renderTabIcon(tab.icon)}
                  </span>
                  <span>{tab.title}</span>
                </button>
              );
            })}
          </nav>
        </div>

        {/* Global Action Controls */}
        <div className="flex flex-wrap items-center gap-2 sm:gap-3">
          {/* Privacy / Screenshot Masking Toggle */}
          {onTogglePrivacy && (
            <button
              type="button"
              onClick={onTogglePrivacy}
              className={`p-1.5 rounded-md transition cursor-pointer border ${
                privacyMode
                  ? 'bg-accent/15 border-accent/35 text-accent hover:bg-accent/25'
                  : 'glass-btn border-transparent text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
              }`}
              title={privacyMode ? '已隐藏 IP 等关键信息（截图脱敏中，点击恢复显示）' : '隐藏 IP 等关键信息（方便截图外发）'}
              aria-label={privacyMode ? '恢复显示 IP 等关键信息' : '隐藏 IP 等关键信息'}
              aria-pressed={privacyMode}
            >
              {privacyMode ? <EyeOff size={14} /> : <Eye size={14} />}
            </button>
          )}

          {/* Language Switcher */}
          <select
            aria-label="Language"
            value={locale}
            onChange={(e) => setLocale(e.target.value as any)}
            className="hidden sm:block glass-chip px-2 py-1 rounded-md text-xs text-slate-700 dark:text-slate-200 cursor-pointer"
          >
            {LOCALE_OPTIONS.map((opt) => (
              <option key={opt.code} value={opt.code}>
                {opt.label}
              </option>
            ))}
          </select>

          {/* Theme Switcher (Light / Dark) */}
          <button
            onClick={onToggleTheme}
            className="glass-btn p-1.5 rounded-md text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer"
            title={theme === 'light' ? '切换至深色模式' : '切换至浅色模式'}
            aria-label="切换明亮/深色主题"
          >
            {theme === 'light' ? (
              <Moon size={14} className="text-slate-600 hover:text-slate-900" />
            ) : (
              <Sun size={14} className="text-slate-300 hover:text-white" />
            )}
          </button>

          {/* Grid / Table View Switcher (Only on Servers page) */}
          {currentPage === 'servers' && (
            <div className="flex items-center glass-chip p-0.5">
              <button
                onClick={() => onToggleViewMode('grid')}
                className={`p-1 rounded text-xs transition cursor-pointer ${
                  viewMode === 'grid'
                    ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white'
                    : 'text-slate-400 hover:text-slate-700 dark:hover:text-slate-300'
                }`}
                title="卡片网格视图"
                aria-pressed={viewMode === 'grid'}
              >
                <LayoutGrid size={14} />
              </button>
              <button
                onClick={() => onToggleViewMode('table')}
                className={`p-1 rounded text-xs transition cursor-pointer ${
                  viewMode === 'table'
                    ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white'
                    : 'text-slate-400 hover:text-slate-700 dark:hover:text-slate-300'
                }`}
                title="紧凑表格视图"
                aria-pressed={viewMode === 'table'}
              >
                <List size={14} />
              </button>
            </div>
          )}

          {/* IP Port Connectivity Tool */}
          {onOpenPortCheck && (
            <button
              onClick={onOpenPortCheck}
              className="hidden sm:flex glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition items-center space-x-1.5 cursor-pointer"
              title="端口连通性检查 (TCPing)"
            >
              <Network size={13} className="text-slate-500 dark:text-slate-400" />
              <span className="hidden sm:inline">端口检测</span>
            </button>
          )}

          {/* Cloudflare Integration */}
          <button
            onClick={onOpenCloudflare}
            className="hidden sm:flex glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition items-center space-x-1.5 cursor-pointer"
            title="Cloudflare DNS 自动化配置"
          >
            <Settings size={13} className="text-slate-500 dark:text-slate-400" />
            <span className="hidden sm:inline">Cloudflare DNS</span>
          </button>

          {/* Notifications & Alerts */}
          {onOpenNotification && (
            <button
              onClick={onOpenNotification}
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition inline-flex items-center space-x-1.5 cursor-pointer"
              title="告警通知配置 (Telegram / Webhook)"
            >
              <Bell size={13} className="text-slate-500 dark:text-slate-400" />
              <span className="hidden sm:inline">告警通知</span>
            </button>
          )}

          {/* Scheduled Ping Monitor */}
          {onOpenPingTasks && (
            <button
              onClick={onOpenPingTasks}
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition inline-flex items-center space-x-1.5 cursor-pointer"
              title="定时 Ping 拨测与丢包监控"
            >
              <Radio size={13} className="text-accent" />
              <span className="hidden sm:inline">{t('nav.ping')}</span>
            </button>
          )}

          {/* Plugin Marketplace & Center */}
          {onOpenPluginMarket && (
            <button
              onClick={onOpenPluginMarket}
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition inline-flex items-center space-x-1.5 cursor-pointer"
              title="插件中心与扩展市场"
            >
              <Boxes size={13} className="text-accent" />
              <span className="hidden sm:inline">{t('header.plugins')}</span>
            </button>
          )}

          {/* System Settings (Public Status / 2FA / OIDC / Theme Packs) */}
          {onOpenSystemSettings && (
            <button
              onClick={onOpenSystemSettings}
              className="glass-btn p-1.5 rounded-md text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer"
              title="系统设置 (状态页 / 2FA / OIDC / 主题包)"
            >
              <Sliders size={14} />
            </button>
          )}

          {/* Add VPS Node (Only on Servers page) */}
          {currentPage === 'servers' && (
            <button
              onClick={onAddServer}
              className="px-3 py-1.5 rounded-md bg-accent hover:bg-accent/85 text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap shrink-0 shadow-xs"
              title="添加主机"
              aria-label="添加主机"
            >
              <Plus size={13} />
              <span className="hidden sm:inline">添加主机</span>
            </button>
          )}

          {/* User Profile & Logout */}
          <div className="h-4 w-px bg-slate-200 dark:bg-slate-800 mx-0.5 hidden sm:block" />
          <div className="hidden md:flex items-center space-x-1.5 px-2 py-1 glass-chip text-slate-600 dark:text-slate-400 text-xs font-mono">
            <User size={12} className="text-slate-400 dark:text-slate-500" />
            <span>{username || 'admin'}</span>
          </div>
          <button
            onClick={onLogout}
            className="glass-btn p-1.5 rounded-md text-slate-500 dark:text-slate-400 hover:text-bad hover:border-bad/40 transition cursor-pointer"
            title="退出登录"
          >
            <LogOut size={14} />
          </button>
        </div>
      </div>
    </header>
  );
};
