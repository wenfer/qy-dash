import React from 'react';
import {
  Plus,
  LayoutGrid,
  List,
  Activity,
  User,
  LogOut,
  Network,
  Share2,
  Sun,
  Moon,
  Server,
  Boxes,
  FileCode2,
  Eye,
  EyeOff,
  Sliders,
  Globe,
  ShieldCheck,
  Database,
  Terminal,
  Cpu,
  Bell,
  Zap,
} from 'lucide-react';
import { APP_VERSION } from '../utils/version';
import { Theme } from '../utils/theme';
import { usePluginTabs } from '../plugins/registry';
import { useI18n } from '../i18n';
import { resolvePluginIcon } from '../utils/pluginIcons';

export type NavPage = 'servers' | 'subscriptions' | 'scripts' | 'automation' | string;

interface HeaderProps {
  currentPage: NavPage;
  onNavigatePage: (page: NavPage) => void;
  onAddServer: () => void;
  onOpenPortCheck?: () => void;
  onOpenPluginMarket?: () => void;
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
  pendingHealCount?: number;
}

export const Header: React.FC<HeaderProps> = ({
  currentPage,
  onNavigatePage,
  onAddServer,
  onOpenPortCheck,
  onOpenPluginMarket,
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
  pendingHealCount = 0,
}) => {
  const { t } = useI18n();
  const pluginTabs = usePluginTabs();

  const renderTabIcon = (icon?: string | React.ComponentType<{ className?: string; size?: number }>) => {
    return resolvePluginIcon(icon, 13) || <Boxes size={13} />;
  };
  return (
    <header className="sticky top-3 z-40 px-3 sm:px-4">
      <div className="max-w-[1600px] 2xl:max-w-[1840px] 4xl:max-w-[2200px] 5xl:max-w-[2560px] 6xl:max-w-[2880px] 7xl:max-w-[3360px] mx-auto glass-navbar px-4 sm:px-5 min-h-14 py-2.5 flex flex-wrap items-center justify-between gap-3">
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
            <button
              onClick={() => onNavigatePage('automation')}
              className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                currentPage === 'automation'
                  ? 'bg-white/80 dark:bg-white/15 text-slate-900 dark:text-white font-semibold'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <Zap size={13} className={currentPage === 'automation' ? 'text-accent' : ''} />
              <span>{t('nav.automation')}</span>
              {pendingHealCount > 0 && (
                <span className="ml-0.5 px-1.5 py-0.2 rounded-full bg-warn text-white text-2xs font-bold leading-tight">
                  {pendingHealCount}
                </span>
              )}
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
        <div className="flex flex-wrap items-center gap-2">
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
              title={privacyMode ? '已隐藏敏感信息（点击恢复）' : '隐藏 IP/域名等敏感信息'}
              aria-label={privacyMode ? '恢复显示敏感信息' : '隐藏敏感信息'}
              aria-pressed={privacyMode}
            >
              {privacyMode ? <EyeOff size={14} /> : <Eye size={14} />}
            </button>
          )}

          {/* Theme Switcher (Light / Dark) */}
          <button
            onClick={onToggleTheme}
            className="glass-btn p-1.5 rounded-md text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer"
            title={theme === 'light' ? '切换深色模式' : '切换浅色模式'}
            aria-label="切换明暗主题"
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
                title="卡片视图"
                aria-label="卡片视图"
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
                title="表格视图"
                aria-label="表格视图"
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
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition inline-flex items-center space-x-1.5 cursor-pointer"
              title="端口检测 (TCP/UDP)"
            >
              <Network size={13} className="text-slate-500 dark:text-slate-400" />
              <span className="hidden md:inline">端口检测</span>
            </button>
          )}

          {/* Plugin Marketplace & Center */}
          {onOpenPluginMarket && (
            <button
              onClick={onOpenPluginMarket}
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition inline-flex items-center space-x-1.5 cursor-pointer"
              title="插件中心"
            >
              <Boxes size={13} className="text-accent" />
              <span className="hidden md:inline">插件中心</span>
            </button>
          )}

          {/* Unified System Settings */}
          {onOpenSystemSettings && (
            <button
              onClick={onOpenSystemSettings}
              className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition inline-flex items-center space-x-1.5 cursor-pointer"
              title="系统设置"
            >
              <Sliders size={13} className="text-slate-500 dark:text-slate-400" />
              <span className="hidden sm:inline">系统设置</span>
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
