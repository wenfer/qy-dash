import React, { useEffect, useRef, useState } from 'react';
import {
  Plus,
  LayoutGrid,
  List,
  Activity,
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
  Zap,
  Menu,
  ChevronDown,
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

export const Header: React.FC<HeaderProps> = React.memo(({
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
  const [accountOpen, setAccountOpen] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const accountRef = useRef<HTMLDivElement | null>(null);
  const mobileMenuRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!accountOpen && !mobileMenuOpen) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as Node | null;
      if (accountOpen && accountRef.current && target && !accountRef.current.contains(target)) {
        setAccountOpen(false);
      }
      if (mobileMenuOpen && mobileMenuRef.current && target && !mobileMenuRef.current.contains(target)) {
        setMobileMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setAccountOpen(false);
        setMobileMenuOpen(false);
      }
    };
    document.addEventListener('pointerdown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [accountOpen, mobileMenuOpen]);

  const renderTabIcon = (icon?: string | React.ComponentType<{ className?: string; size?: number }>) => {
    return resolvePluginIcon(icon, 13) || <Boxes size={13} />;
  };

  const navItems: Array<{
    id: NavPage;
    label: string;
    icon: React.ReactNode;
    badge?: number;
  }> = [
    { id: 'servers', label: t('nav.servers'), icon: <Server size={13} /> },
    { id: 'subscriptions', label: t('nav.subscriptions'), icon: <Share2 size={13} /> },
    { id: 'scripts', label: t('nav.scripts'), icon: <FileCode2 size={13} /> },
    {
      id: 'automation',
      label: t('nav.automation'),
      icon: <Zap size={13} />,
      badge: pendingHealCount > 0 ? pendingHealCount : undefined,
    },
    ...pluginTabs.map((tab) => ({
      id: tab.id,
      label: tab.title,
      icon: renderTabIcon(tab.icon),
    })),
  ];

  const wsLabel = wsConnected ? t('header.wsConnected') : t('header.wsReconnecting');

  return (
    <header className="sticky top-3 z-40 px-3 sm:px-4">
      <div className="max-w-[1600px] 2xl:max-w-[1840px] 4xl:max-w-[2200px] 5xl:max-w-[2560px] 6xl:max-w-[2880px] 7xl:max-w-[3360px] mx-auto glass-navbar rounded-[20px] px-3.5 sm:px-5 min-h-14 py-2 flex items-center justify-between gap-3">
        {/* Brand Title, Version & Single Status Dot */}
        <div className="flex items-center space-x-3 min-w-0">
          <div className="flex items-center space-x-2 shrink-0">
            <Activity size={17} className="text-accent shrink-0" />
            <h1 className="text-base font-semibold text-slate-900 dark:text-white tracking-tight font-sans">
              QY-DASH
            </h1>
            <span
              className="text-2xs font-mono text-slate-400 dark:text-slate-500 tabular-nums hidden sm:inline"
              title={`控制台版本: v${APP_VERSION}`}
            >
              v{APP_VERSION}
            </span>
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${wsConnected ? 'bg-ok' : 'bg-warn'}`}
              title={wsLabel}
              aria-label={wsLabel}
            />
          </div>

          {/* Primary Segmented Pill Navigation */}
          <nav
            aria-label="主导航"
            className="hidden sm:flex items-center space-x-0.5 glass-seg rounded-full p-0.5 overflow-x-auto max-w-full"
          >
            {navItems.map((item) => {
              const isActive = currentPage === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => onNavigatePage(item.id)}
                  aria-current={isActive ? 'page' : undefined}
                  className={`px-3 py-1.5 rounded-full text-xs transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                    isActive
                      ? 'glass-seg-active font-semibold'
                      : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100 font-medium'
                  }`}
                  title={item.label}
                >
                  <span className={isActive ? 'text-accent' : ''}>{item.icon}</span>
                  <span>{item.label}</span>
                  {item.badge !== undefined && (
                    <span className="ml-0.5 px-1.5 py-0.2 rounded-full bg-warn text-white text-2xs font-bold leading-tight tabular-nums">
                      {item.badge}
                    </span>
                  )}
                </button>
              );
            })}
          </nav>
        </div>

        {/* Right Controls */}
        <div className="flex items-center gap-1.5 shrink-0">
          {currentPage === 'servers' && (
            <button
              type="button"
              onClick={onAddServer}
              className="px-3 py-1.5 rounded-full bg-accent hover:bg-accent/90 text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap shrink-0"
              title={t('header.addHost')}
              aria-label={t('header.addHost')}
            >
              <Plus size={13} />
              <span className="hidden sm:inline">{t('header.addHost')}</span>
            </button>
          )}

          {currentPage === 'servers' && (
            <div className="hidden sm:flex items-center glass-seg rounded-full p-0.5">
              <button
                type="button"
                onClick={() => onToggleViewMode('grid')}
                className={`p-1.5 rounded-full text-xs transition cursor-pointer ${
                  viewMode === 'grid'
                    ? 'glass-seg-active'
                    : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-200'
                }`}
                title="卡片视图"
                aria-label="卡片视图"
                aria-pressed={viewMode === 'grid'}
              >
                <LayoutGrid size={13} />
              </button>
              <button
                type="button"
                onClick={() => onToggleViewMode('table')}
                className={`p-1.5 rounded-full text-xs transition cursor-pointer ${
                  viewMode === 'table'
                    ? 'glass-seg-active'
                    : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-200'
                }`}
                title="列表视图"
                aria-label="列表视图"
                aria-pressed={viewMode === 'table'}
              >
                <List size={13} />
              </button>
            </div>
          )}

          {onTogglePrivacy && (
            <button
              type="button"
              onClick={onTogglePrivacy}
              className={`p-1.5 rounded-full transition cursor-pointer border ${
                privacyMode
                  ? 'bg-accent/15 border-accent/35 text-accent hover:bg-accent/25'
                  : 'glass-btn border-transparent text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
              }`}
              title={privacyMode ? '显示 IP 与域名' : '隐藏 IP 与域名'}
              aria-label={privacyMode ? '显示 IP 与域名' : '隐藏 IP 与域名'}
              aria-pressed={privacyMode}
            >
              {privacyMode ? <EyeOff size={14} /> : <Eye size={14} />}
            </button>
          )}

          <button
            type="button"
            onClick={onToggleTheme}
            className="glass-btn p-1.5 rounded-full text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer"
            title={theme === 'light' ? '切换深色外观' : '切换浅色外观'}
            aria-label="切换明暗外观"
          >
            {theme === 'light' ? <Moon size={14} /> : <Sun size={14} />}
          </button>

          {onOpenPluginMarket && (
            <button
              type="button"
              onClick={onOpenPluginMarket}
              className="hidden sm:inline-flex glass-btn px-2.5 py-1.5 rounded-full text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition items-center space-x-1.5 cursor-pointer"
              title={t('header.plugins')}
            >
              <Boxes size={13} className="text-accent" />
              <span className="hidden lg:inline">{t('header.plugins')}</span>
            </button>
          )}

          {onOpenSystemSettings && (
            <button
              type="button"
              onClick={onOpenSystemSettings}
              className="hidden sm:inline-flex glass-btn px-2.5 py-1.5 rounded-full text-xs font-medium text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition items-center space-x-1.5 cursor-pointer"
              title={t('header.systemSettings')}
            >
              <Sliders size={13} className="text-slate-500 dark:text-slate-400" />
              <span className="hidden lg:inline">{t('header.systemSettings')}</span>
            </button>
          )}

          {/* Narrow Screen Menu */}
          <div ref={mobileMenuRef} className="relative sm:hidden">
            <button
              type="button"
              onClick={() => setMobileMenuOpen((v) => !v)}
              aria-expanded={mobileMenuOpen}
              aria-label="导航菜单"
              className="glass-btn px-2.5 py-1.5 rounded-full text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1 cursor-pointer"
            >
              <Menu size={13} />
              <span>菜单</span>
            </button>

            {mobileMenuOpen && (
              <div className="glass-popover rounded-2xl p-2.5 w-60 absolute right-0 mt-2 z-50 text-xs space-y-2">
                <div className="grid grid-cols-2 gap-1">
                  {navItems.map((item) => {
                    const isActive = currentPage === item.id;
                    return (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => {
                          onNavigatePage(item.id);
                          setMobileMenuOpen(false);
                        }}
                        className={`px-2.5 py-2 rounded-xl flex items-center gap-1.5 text-left cursor-pointer ${
                          isActive
                            ? 'glass-seg-active font-semibold'
                            : 'text-slate-600 dark:text-slate-300 hover:bg-white/50 dark:hover:bg-white/10'
                        }`}
                      >
                        <span className={isActive ? 'text-accent' : ''}>{item.icon}</span>
                        <span className="truncate">{item.label}</span>
                        {item.badge !== undefined && (
                          <span className="ml-auto px-1.5 py-0.2 rounded-full bg-warn text-white text-2xs font-bold">
                            {item.badge}
                          </span>
                        )}
                      </button>
                    );
                  })}
                </div>
                {(onOpenPluginMarket || onOpenSystemSettings) && (
                  <div className="border-t border-slate-200/70 dark:border-white/10 pt-2 flex flex-wrap gap-1.5">
                    {onOpenPluginMarket && (
                      <button
                        type="button"
                        onClick={() => {
                          setMobileMenuOpen(false);
                          onOpenPluginMarket();
                        }}
                        className="glass-btn px-2.5 py-1.5 rounded-full text-xs text-slate-700 dark:text-slate-200 cursor-pointer"
                      >
                        {t('header.plugins')}
                      </button>
                    )}
                    {onOpenSystemSettings && (
                      <button
                        type="button"
                        onClick={() => {
                          setMobileMenuOpen(false);
                          onOpenSystemSettings();
                        }}
                        className="glass-btn px-2.5 py-1.5 rounded-full text-xs text-slate-700 dark:text-slate-200 cursor-pointer"
                      >
                        {t('header.systemSettings')}
                      </button>
                    )}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Account Menu (Username + Port Test + Sign Out) */}
          <div ref={accountRef} className="relative">
            <button
              type="button"
              onClick={() => setAccountOpen((v) => !v)}
              aria-expanded={accountOpen}
              aria-label="账户菜单"
              className="glass-btn px-2.5 py-1.5 rounded-full text-xs font-mono text-slate-700 dark:text-slate-200 flex items-center gap-1 cursor-pointer"
            >
              <span className="max-w-[84px] truncate">{username || 'admin'}</span>
              <ChevronDown size={12} className="text-slate-400 shrink-0" />
            </button>

            {accountOpen && (
              <div className="glass-popover rounded-2xl p-1.5 w-44 absolute right-0 mt-2 z-50 text-xs space-y-0.5">
                <div className="px-3 py-1.5 text-slate-500 dark:text-slate-400 font-mono border-b border-slate-200/70 dark:border-white/10 truncate">
                  {username || 'admin'}
                </div>
                {onOpenPortCheck && (
                  <button
                    type="button"
                    onClick={() => {
                      setAccountOpen(false);
                      onOpenPortCheck();
                    }}
                    className="w-full text-left px-3 py-2 rounded-xl hover:bg-white/60 dark:hover:bg-white/10 text-slate-700 dark:text-slate-200 flex items-center gap-2 cursor-pointer"
                  >
                    <Network size={13} className="text-slate-500 dark:text-slate-400" />
                    <span>{t('header.portCheck')}</span>
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => {
                    setAccountOpen(false);
                    onLogout();
                  }}
                  className="w-full text-left px-3 py-2 rounded-xl hover:bg-bad/10 text-bad flex items-center gap-2 cursor-pointer"
                >
                  <LogOut size={13} />
                  <span>{t('header.logout')}</span>
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
    </header>
  );
});
