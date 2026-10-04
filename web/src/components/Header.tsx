import React from 'react';
import { Settings, Plus, RefreshCw, LayoutGrid, List, Activity, User, LogOut } from 'lucide-react';

interface HeaderProps {
  onAddServer: () => void;
  onOpenCloudflare: () => void;
  onRefresh: () => void;
  viewMode: 'grid' | 'table';
  onToggleViewMode: (mode: 'grid' | 'table') => void;
  wsConnected: boolean;
  username?: string;
  onLogout: () => void;
}

export const Header: React.FC<HeaderProps> = ({
  onAddServer,
  onOpenCloudflare,
  onRefresh,
  viewMode,
  onToggleViewMode,
  wsConnected,
  username,
  onLogout,
}) => {
  return (
    <header className="border-b border-slate-800 bg-slate-900 sticky top-0 z-40">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
        {/* Brand */}
        <div className="flex items-center space-x-3">
          <div className="w-9 h-9 rounded-lg bg-slate-800 border border-slate-700 flex items-center justify-center text-sky-400">
            <Activity size={18} />
          </div>
          <div>
            <div className="flex items-center space-x-2">
              <h1 className="text-lg font-bold text-white tracking-tight">QY-XRAY</h1>
              <span className="text-[11px] px-1.5 py-0.5 rounded font-medium bg-slate-800 text-slate-300 border border-slate-700">
                v2.0 Core
              </span>
            </div>
            <div className="text-[11px] text-slate-400 flex items-center space-x-1.5">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  wsConnected ? 'bg-emerald-400' : 'bg-amber-400'
                }`}
              />
              <span>{wsConnected ? '探针流已连接' : '正在重连...'}</span>
            </div>
          </div>
        </div>

        {/* Action Controls */}
        <div className="flex items-center space-x-2 sm:space-x-3">
          {/* View Toggle */}
          <div className="hidden sm:flex items-center bg-slate-950 p-1 rounded-lg border border-slate-800">
            <button
              onClick={() => onToggleViewMode('grid')}
              className={`p-1.5 rounded text-xs transition ${
                viewMode === 'grid'
                  ? 'bg-slate-800 text-sky-400 shadow-sm'
                  : 'text-slate-400 hover:text-white'
              }`}
              title="卡片视图"
            >
              <LayoutGrid size={15} />
            </button>
            <button
              onClick={() => onToggleViewMode('table')}
              className={`p-1.5 rounded text-xs transition ${
                viewMode === 'table'
                  ? 'bg-slate-800 text-sky-400 shadow-sm'
                  : 'text-slate-400 hover:text-white'
              }`}
              title="表格视图"
            >
              <List size={15} />
            </button>
          </div>

          {/* Refresh */}
          <button
            onClick={onRefresh}
            className="p-2 rounded-lg border border-slate-800 bg-slate-900 hover:bg-slate-800 text-slate-300 transition"
            title="刷新数据"
          >
            <RefreshCw size={15} />
          </button>

          {/* Cloudflare Settings */}
          <button
            onClick={onOpenCloudflare}
            className="px-3 py-1.5 rounded-lg border border-slate-800 bg-slate-900 hover:bg-slate-800 text-xs font-medium text-slate-300 transition flex items-center space-x-1.5"
          >
            <Settings size={14} className="text-slate-400" />
            <span className="hidden sm:inline">Cloudflare 设置</span>
          </button>

          {/* Add VPS */}
          <button
            onClick={onAddServer}
            className="px-3.5 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-xs font-medium text-white transition flex items-center space-x-1.5"
          >
            <Plus size={14} />
            <span>添加服务器</span>
          </button>

          {/* User & Logout */}
          <div className="h-5 w-[1px] bg-slate-800 mx-1 hidden sm:block" />
          <div className="hidden md:flex items-center space-x-1.5 px-2.5 py-1.5 rounded-lg border border-slate-800 bg-slate-950 text-slate-300 text-xs font-mono">
            <User size={13} className="text-slate-400" />
            <span>{username || 'admin'}</span>
          </div>
          <button
            onClick={onLogout}
            className="p-2 rounded-lg border border-slate-800 bg-slate-900 hover:bg-rose-500/10 hover:border-rose-500/30 text-slate-400 hover:text-rose-400 transition"
            title="退出登录"
          >
            <LogOut size={15} />
          </button>
        </div>
      </div>
    </header>
  );
};
