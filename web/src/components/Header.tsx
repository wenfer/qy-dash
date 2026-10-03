import React from 'react';
import { Server, Settings, Plus, RefreshCw, LayoutGrid, List } from 'lucide-react';

interface HeaderProps {
  onAddServer: () => void;
  onOpenCloudflare: () => void;
  onRefresh: () => void;
  viewMode: 'grid' | 'table';
  onToggleViewMode: (mode: 'grid' | 'table') => void;
  wsConnected: boolean;
}

export const Header: React.FC<HeaderProps> = ({
  onAddServer,
  onOpenCloudflare,
  onRefresh,
  viewMode,
  onToggleViewMode,
  wsConnected,
}) => {
  return (
    <header className="border-b border-slate-800/80 bg-slate-900/90 backdrop-blur sticky top-0 z-40">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
        {/* Brand */}
        <div className="flex items-center space-x-3">
          <div className="w-9 h-9 rounded-lg bg-sky-500/15 border border-sky-500/30 flex items-center justify-center text-sky-400 font-bold text-lg">
            ⚡
          </div>
          <div>
            <div className="flex items-center space-x-2">
              <span className="text-base font-bold text-white tracking-wide">QY-XRAY</span>
              <span className="text-[11px] px-1.5 py-0.5 rounded font-mono font-medium bg-sky-500/10 text-sky-400 border border-sky-500/20">
                v2.0 Core
              </span>
            </div>
            <div className="text-[11px] text-slate-400 flex items-center space-x-1.5">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  wsConnected ? 'bg-emerald-400 animate-pulse' : 'bg-amber-400'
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
            className="px-3.5 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-xs font-medium text-white shadow-sm shadow-sky-500/20 transition flex items-center space-x-1.5"
          >
            <Plus size={14} />
            <span>添加服务器</span>
          </button>
        </div>
      </div>
    </header>
  );
};
