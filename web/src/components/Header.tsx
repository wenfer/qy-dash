import React from 'react';
import { Settings, Plus, RefreshCw, LayoutGrid, List, Activity, User, LogOut, Network, Share2, Globe } from 'lucide-react';
import { APP_VERSION } from '../utils/version';

interface HeaderProps {
  onAddServer: () => void;
  onOpenCloudflare: () => void;
  onOpenPortCheck?: () => void;
  onResolveGeo?: () => void;
  onOpenSubscription?: () => void;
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
  onOpenPortCheck,
  onResolveGeo,
  onOpenSubscription,
  onRefresh,
  viewMode,
  onToggleViewMode,
  wsConnected,
  username,
  onLogout,
}) => {
  return (
    <header className="border-b border-slate-800/80 bg-slate-900/85 backdrop-blur-md sticky top-0 z-40 shadow-sm shadow-slate-950/20">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between">
        {/* Brand Title & Real-time Stream Status */}
        <div className="flex items-center space-x-3">
          <div className="w-9 h-9 rounded-lg bg-sky-500/10 border border-sky-500/30 flex items-center justify-center text-sky-400 shadow-sm shadow-sky-500/10">
            <Activity size={18} />
          </div>
          <div>
            <div className="flex items-center space-x-2">
              <h1 className="text-xl font-bold text-white tracking-tight font-sans">QY-XRAY</h1>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded font-medium bg-slate-800/90 text-sky-400 border border-slate-700/80" title={`控制台版本: v${APP_VERSION}`}>
                v{APP_VERSION}
              </span>
            </div>
            <div className="text-[11px] text-slate-400 flex items-center space-x-1.5">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  wsConnected ? 'bg-emerald-400 shadow-sm shadow-emerald-500/50' : 'bg-amber-400'
                }`}
              />
              <span className="font-medium text-slate-300">{wsConnected ? '实时监控已连接' : '正在重新连接...'}</span>
            </div>
          </div>
        </div>

        {/* Global Action Controls */}
        <div className="flex items-center space-x-2 sm:space-x-3">
          {/* Grid / Table View Switcher */}
          <div className="flex items-center bg-slate-950/60 p-0.5 rounded-lg border border-slate-800">
            <button
              onClick={() => onToggleViewMode('grid')}
              className={`p-1.5 rounded-md text-xs transition cursor-pointer ${
                viewMode === 'grid'
                  ? 'bg-slate-800 text-sky-400 shadow-sm font-medium'
                  : 'text-slate-400 hover:text-white'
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
                  ? 'bg-slate-800 text-sky-400 shadow-sm font-medium'
                  : 'text-slate-400 hover:text-white'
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
            className="p-2 rounded-lg border border-slate-800/90 bg-slate-850/80 hover:bg-slate-800 text-slate-300 hover:text-white transition cursor-pointer shadow-sm"
            title="刷新数据"
          >
            <RefreshCw size={15} />
          </button>

          {/* GeoIP Resolve Action */}
          {onResolveGeo && (
            <button
              onClick={onResolveGeo}
              className="p-2 rounded-lg border border-slate-800/90 bg-slate-850/80 hover:bg-slate-800 text-slate-300 hover:text-white transition cursor-pointer shadow-sm"
              title="立即解析各节点的归属地（后台自动巡检间隔较长）"
            >
              <Globe size={15} />
            </button>
          )}

          {/* IP Port Connectivity Tool */}
          {onOpenPortCheck && (
            <button
              onClick={onOpenPortCheck}
              className="px-3 py-1.5 rounded-lg border border-slate-800/90 bg-slate-850/80 hover:bg-slate-800 text-xs font-medium text-slate-300 hover:text-white transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
              title="端口连通性检查 (TCPing)"
            >
              <Network size={14} className="text-sky-400" />
              <span className="hidden sm:inline">端口检测</span>
            </button>
          )}

          {/* Subscription Conversion */}
          {onOpenSubscription && (
            <button
              onClick={onOpenSubscription}
              className="px-3 py-1.5 rounded-lg border border-slate-800/90 bg-slate-850/80 hover:bg-slate-800 text-xs font-medium text-slate-300 hover:text-white transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
              title="订阅转换：合并多来源节点生成订阅链接"
            >
              <Share2 size={14} className="text-sky-400" />
              <span className="hidden sm:inline">订阅转换</span>
            </button>
          )}

          {/* Cloudflare Integration */}
          <button
            onClick={onOpenCloudflare}
            className="px-3 py-1.5 rounded-lg border border-slate-800/90 bg-slate-850/80 hover:bg-slate-800 text-xs font-medium text-slate-300 hover:text-white transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
            title="Cloudflare DNS 自动化配置"
          >
            <Settings size={14} className="text-slate-400" />
            <span className="hidden sm:inline">Cloudflare DNS</span>
          </button>

          {/* Add VPS Node */}
          <button
            onClick={onAddServer}
            className="px-3.5 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-400 text-xs font-semibold text-white transition flex items-center space-x-1.5 shadow-md shadow-sky-500/20 cursor-pointer"
          >
            <Plus size={14} />
            <span>添加主机</span>
          </button>

          {/* User Profile & Logout */}
          <div className="h-5 w-[1px] bg-slate-800 mx-1 hidden sm:block" />
          <div className="hidden md:flex items-center space-x-1.5 px-2.5 py-1.5 rounded-lg border border-slate-800 bg-slate-950/60 text-slate-300 text-xs font-medium">
            <User size={13} className="text-slate-400" />
            <span>{username || 'admin'}</span>
          </div>
          <button
            onClick={onLogout}
            className="p-2 rounded-lg border border-slate-800/90 bg-slate-850/80 hover:bg-rose-500/10 hover:border-rose-500/40 text-slate-400 hover:text-rose-400 transition cursor-pointer shadow-sm"
            title="退出登录"
          >
            <LogOut size={15} />
          </button>
        </div>
      </div>
    </header>
  );
};
