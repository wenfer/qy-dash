import React from 'react';
import { Settings, Plus, RefreshCw, LayoutGrid, List, Activity, User, LogOut, Network, Share2, Radio, Sun, Moon } from 'lucide-react';
import { APP_VERSION } from '../utils/version';
import { Theme } from '../utils/theme';

interface HeaderProps {
  onAddServer: () => void;
  onOpenCloudflare: () => void;
  onOpenPortCheck?: () => void;
  onOpenNodes?: () => void;
  onOpenSubscription?: () => void;
  onRefresh: () => void;
  viewMode: 'grid' | 'table';
  onToggleViewMode: (mode: 'grid' | 'table') => void;
  wsConnected: boolean;
  username?: string;
  onLogout: () => void;
  theme: Theme;
  onToggleTheme: () => void;
}

export const Header: React.FC<HeaderProps> = ({
  onAddServer,
  onOpenCloudflare,
  onOpenPortCheck,
  onOpenNodes,
  onOpenSubscription,
  onRefresh,
  viewMode,
  onToggleViewMode,
  wsConnected,
  username,
  onLogout,
  theme,
  onToggleTheme,
}) => {
  return (
    <header className="border-b border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 sticky top-0 z-40 transition-colors shadow-[0_1px_3px_0_rgba(15,23,42,0.05)]">
      <div className="max-w-[1600px] mx-auto px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
        {/* Brand Title & Real-time Stream Status */}
        <div className="flex items-center space-x-2.5">
          <Activity size={20} className="text-sky-600 dark:text-sky-400 shrink-0" />
          <div>
            <div className="flex items-center space-x-2">
              <h1 className="text-xl font-bold text-slate-900 dark:text-white tracking-tight font-sans">QY-XRAY</h1>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded font-semibold bg-slate-100 dark:bg-slate-800/90 text-sky-700 dark:text-sky-400 border border-slate-300/80 dark:border-slate-700/80" title={`控制台版本: v${APP_VERSION}`}>
                v{APP_VERSION}
              </span>
            </div>
            <div className="text-[11px] text-slate-600 dark:text-slate-400 flex items-center space-x-1.5">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  wsConnected ? 'bg-emerald-500' : 'bg-amber-400'
                }`}
              />
              <span className="font-medium text-slate-700 dark:text-slate-300">{wsConnected ? '实时监控已连接' : '正在重新连接...'}</span>
            </div>
          </div>
        </div>

        {/* Global Action Controls */}
        <div className="flex items-center space-x-2 sm:space-x-3">
          {/* Theme Switcher (Light / Dark) */}
          <button
            onClick={onToggleTheme}
            className="p-2 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-950 dark:hover:text-white transition cursor-pointer"
            title={theme === 'light' ? '切换至深色模式' : '切换至浅色模式'}
            aria-label="切换明亮/深色主题"
          >
            {theme === 'light' ? (
              <Moon size={15} className="text-slate-700 hover:text-slate-950" />
            ) : (
              <Sun size={15} className="text-amber-400 hover:text-amber-300" />
            )}
          </button>

          {/* Grid / Table View Switcher */}
          <div className="flex items-center bg-slate-200/90 dark:bg-slate-950/60 p-0.5 rounded-lg border border-slate-300/90 dark:border-slate-800">
            <button
              onClick={() => onToggleViewMode('grid')}
              className={`p-1.5 rounded-md text-xs transition cursor-pointer ${
                viewMode === 'grid'
                  ? 'bg-white dark:bg-slate-800 text-sky-700 dark:text-sky-400 shadow-xs font-semibold'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-950 dark:hover:text-white'
              }`}
              title="卡片网格视图"
              aria-pressed={viewMode === 'grid'}
            >
              <LayoutGrid size={15} />
            </button>
            <button
              onClick={() => onToggleViewMode('table')}
              className={`p-1.5 rounded-md text-xs transition cursor-pointer ${
                viewMode === 'table'
                  ? 'bg-white dark:bg-slate-800 text-sky-700 dark:text-sky-400 shadow-xs font-semibold'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-950 dark:hover:text-white'
              }`}
              title="紧凑表格视图"
              aria-pressed={viewMode === 'table'}
            >
              <List size={15} />
            </button>
          </div>

          {/* Refresh Action */}
          <button
            onClick={onRefresh}
            className="p-2 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-950 dark:hover:text-white transition cursor-pointer"
            title="刷新数据"
          >
            <RefreshCw size={15} />
          </button>

          {/* IP Port Connectivity Tool */}
          {onOpenPortCheck && (
            <button
              onClick={onOpenPortCheck}
              className="px-3 py-1.5 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium text-slate-750 dark:text-slate-300 hover:text-slate-950 dark:hover:text-white transition flex items-center space-x-1.5 cursor-pointer"
              title="端口连通性检查 (TCPing)"
            >
              <Network size={14} className="text-sky-600 dark:text-sky-400" />
              <span className="hidden sm:inline font-semibold">端口检测</span>
            </button>
          )}

          {/* Node Management */}
          {onOpenNodes && (
            <button
              onClick={onOpenNodes}
              className="px-3 py-1.5 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium text-slate-750 dark:text-slate-300 hover:text-slate-950 dark:hover:text-white transition flex items-center space-x-1.5 cursor-pointer"
              title="节点管理：查看全部底层节点状态与异步延迟检测"
            >
              <Radio size={14} className="text-sky-600 dark:text-sky-400" />
              <span className="hidden sm:inline font-semibold">节点管理</span>
            </button>
          )}

          {/* Subscription Conversion */}
          {onOpenSubscription && (
            <button
              onClick={onOpenSubscription}
              className="px-3 py-1.5 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium text-slate-750 dark:text-slate-300 hover:text-slate-950 dark:hover:text-white transition flex items-center space-x-1.5 cursor-pointer"
              title="订阅转换：合并多来源节点生成订阅链接"
            >
              <Share2 size={14} className="text-sky-600 dark:text-sky-400" />
              <span className="hidden sm:inline font-semibold">订阅转换</span>
            </button>
          )}

          {/* Cloudflare Integration */}
          <button
            onClick={onOpenCloudflare}
            className="px-3 py-1.5 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium text-slate-750 dark:text-slate-300 hover:text-slate-950 dark:hover:text-white transition flex items-center space-x-1.5 cursor-pointer"
            title="Cloudflare DNS 自动化配置"
          >
            <Settings size={14} className="text-slate-600 dark:text-slate-400" />
            <span className="hidden sm:inline font-semibold">Cloudflare DNS</span>
          </button>

          {/* Add VPS Node */}
          <button
            onClick={onAddServer}
            className="px-3 sm:px-3.5 py-1.5 rounded-lg bg-sky-600 hover:bg-sky-500 dark:bg-sky-500 dark:hover:bg-sky-400 text-xs font-semibold text-white transition flex items-center space-x-1.5 shadow-sm shadow-sky-600/20 cursor-pointer whitespace-nowrap shrink-0"
            title="添加主机"
            aria-label="添加主机"
          >
            <Plus size={14} />
            <span className="hidden sm:inline">添加主机</span>
          </button>

          {/* User Profile & Logout */}
          <div className="h-5 w-[1px] bg-slate-300/80 dark:bg-slate-800 mx-1 hidden sm:block" />
          <div className="hidden md:flex items-center space-x-1.5 px-2.5 py-1.5 rounded-lg border border-slate-300/80 dark:border-slate-800 bg-slate-100/90 dark:bg-slate-950/60 text-slate-800 dark:text-slate-300 text-xs font-semibold">
            <User size={13} className="text-slate-600 dark:text-slate-400" />
            <span>{username || 'admin'}</span>
          </div>
          <button
            onClick={onLogout}
            className="p-2 rounded-lg border border-slate-300/90 dark:border-slate-800/90 bg-white dark:bg-slate-850 hover:bg-rose-50 dark:hover:bg-rose-500/10 hover:border-rose-300 dark:hover:border-rose-500/40 text-slate-600 dark:text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 transition cursor-pointer"
            title="退出登录"
          >
            <LogOut size={15} />
          </button>
        </div>
      </div>
    </header>
  );
};
