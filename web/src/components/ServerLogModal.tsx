import React, { useState, useEffect, useRef, useCallback } from 'react';
import { ServerWithStats } from '../types';
import {
  X,
  RefreshCw,
  Copy,
  Check,
  Maximize2,
  Minimize2,
  Search,
  FileText,
  Activity,
  Play,
  Radio,
  Cpu,
  Download,
  AlertTriangle,
  ArrowDownToLine,
} from 'lucide-react';
import { apiFetch } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface ServerLogModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  initialTab?: 'xray' | 'deploy' | 'agent' | 'system';
}

type LogService = 'xray' | 'deploy' | 'agent' | 'system';

export const ServerLogModal: React.FC<ServerLogModalProps> = ({
  isOpen,
  onClose,
  item,
  initialTab = 'xray',
}) => {
  const [activeTab, setActiveTab] = useState<LogService>(initialTab);
  const [linesCount, setLinesCount] = useState<number>(100);
  const [logText, setLogText] = useState<string>('');
  const [loading, setLoading] = useState<boolean>(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [autoRefresh, setAutoRefresh] = useState<boolean>(false);
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [isMaximized, setIsMaximized] = useState<boolean>(false);
  const [copied, setCopied] = useState<boolean>(false);
  const [stickToBottom, setStickToBottom] = useState<boolean>(true);

  const logContainerRef = useRef<HTMLDivElement>(null);
  const refreshTimerRef = useRef<any>(null);

  useEffect(() => {
    if (isOpen) {
      setActiveTab(initialTab);
    }
  }, [isOpen, initialTab]);

  const fetchLogs = useCallback(async () => {
    if (!item) return;
    setLoading(true);
    setErrorMsg(null);

    try {
      const res = await apiFetch(
        `/api/v1/servers/${item.server.id}/logs?service=${activeTab}&lines=${linesCount}`
      );
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '获取日志失败');
      }

      if (activeTab === 'deploy') {
        if (data.logs && Array.isArray(data.logs)) {
          if (data.logs.length === 0) {
            setLogText('暂无本次会话的部署执行日志记录。');
          } else {
            setLogText(data.logs.join('\n'));
          }
        } else {
          setLogText(data.content || '暂无部署日志。');
        }
      } else {
        const content = data.content || '';
        setLogText(content.trim() ? content : '暂无运行日志输出 (输出流为空或进程未产生新记录)。');
      }
    } catch (err: any) {
      setErrorMsg(err.message || '无法拉取日志');
    } finally {
      setLoading(false);
    }
  }, [item, activeTab, linesCount]);

  useEffect(() => {
    if (isOpen && item) {
      fetchLogs();
    }
  }, [isOpen, item, activeTab, linesCount, fetchLogs]);

  // Auto-refresh interval
  useEffect(() => {
    if (refreshTimerRef.current) {
      clearInterval(refreshTimerRef.current);
      refreshTimerRef.current = null;
    }

    if (isOpen && autoRefresh && !loading) {
      refreshTimerRef.current = setInterval(() => {
        fetchLogs();
      }, 5000);
    }

    return () => {
      if (refreshTimerRef.current) {
        clearInterval(refreshTimerRef.current);
      }
    };
  }, [isOpen, autoRefresh, fetchLogs, loading]);

  // Auto scroll to bottom when new logs arrive and stickToBottom is enabled
  useEffect(() => {
    if (stickToBottom && logContainerRef.current) {
      logContainerRef.current.scrollTop = logContainerRef.current.scrollHeight;
    }
  }, [logText, stickToBottom]);

  if (!isOpen || !item) return null;

  const handleCopy = () => {
    navigator.clipboard.writeText(logText);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const handleDownload = () => {
    const blob = new Blob([logText], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = `${item.server.name}_${activeTab}_log_${new Date().toISOString().slice(0, 19)}.txt`;
    link.click();
    URL.revokeObjectURL(url);
  };

  // Filter lines if search query is active
  const filteredLines = logText
    ? logText.split('\n').filter((line) => {
        if (!searchQuery.trim()) return true;
        return line.toLowerCase().includes(searchQuery.toLowerCase().trim());
      })
    : [];

  // Syntax highlighting for log line
  const renderLogLine = (line: string, index: number) => {
    const lower = line.toLowerCase();
    let textColor = 'text-slate-300';

    if (
      lower.includes('error') ||
      lower.includes('failed') ||
      lower.includes('fatal') ||
      lower.includes('panic') ||
      lower.includes('err:') ||
      lower.includes('[error]') ||
      lower.includes('✖') ||
      lower.includes('❌')
    ) {
      textColor = 'text-rose-400 font-medium';
    } else if (
      lower.includes('warn') ||
      lower.includes('warning') ||
      lower.includes('⚠')
    ) {
      textColor = 'text-amber-400';
    } else if (
      lower.includes('✔') ||
      lower.includes('success') ||
      lower.includes('active (running)') ||
      lower.includes('ready') ||
      lower.includes('[ok]')
    ) {
      textColor = 'text-emerald-400 font-medium';
    } else if (
      lower.includes('info') ||
      lower.includes('download') ||
      lower.includes('connecting') ||
      lower.includes('正在') ||
      lower.includes('[1/6]') ||
      lower.includes('[2/6]') ||
      lower.includes('[3/6]') ||
      lower.includes('[4/6]') ||
      lower.includes('[5/6]') ||
      lower.includes('[6/6]')
    ) {
      textColor = 'text-sky-300';
    }

    return (
      <div key={index} className={`flex items-start font-mono text-xs py-0.5 px-2 hover:bg-slate-900/60 transition-colors ${textColor}`}>
        <span className="w-10 select-none text-right pr-3 text-slate-600 shrink-0 font-mono text-xs">
          {index + 1}
        </span>
        <span className="whitespace-pre-wrap break-all flex-1">{line}</span>
      </div>
    );
  };

  const backdropProps = useModalBackdrop(onClose);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5 bg-slate-950/60 dark:bg-black/80 animate-in fade-in duration-200"
      {...backdropProps}
    >
      <div
        className={`bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg flex flex-col overflow-hidden shadow-lg ${
          isMaximized ? 'w-full h-full rounded-none' : 'w-full max-w-5xl h-[85vh] max-h-[850px]'
        }`}
      >
        {/* Header */}
        <div className="px-5 py-3.5 bg-slate-50/70 dark:bg-slate-900/90 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between shrink-0">
          <div className="flex items-center space-x-3 min-w-0">
            <FileText size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div className="min-w-0">
              <div className="flex items-center space-x-2">
                <h3 className="text-base font-bold text-slate-900 dark:text-white tracking-tight truncate">
                  节点运行与部署日志
                </h3>
                <span className="text-xs px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-sky-600 dark:text-sky-300 border border-slate-200 dark:border-slate-700 truncate">
                  {item.server.name}
                </span>
                <span className="hidden sm:inline-block text-xs font-mono text-slate-500 dark:text-slate-400">
                  ({item.server.host})
                </span>
              </div>
              <div className="text-xs text-slate-500 dark:text-slate-400 flex items-center space-x-2 mt-0.5">
                <span>实时日志流与检索</span>
                {autoRefresh && (
                  <span className="flex items-center space-x-1.5 text-emerald-600 dark:text-emerald-400 font-medium">
                    <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 dark:bg-emerald-400" />
                    <span>自动刷新开启 (5s)</span>
                  </span>
                )}
              </div>
            </div>
          </div>

          <div className="flex items-center space-x-2 shrink-0">
            <button
              onClick={() => setIsMaximized(!isMaximized)}
              className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
              title={isMaximized ? '还原窗口' : '最大化'}
            >
              {isMaximized ? <Minimize2 size={16} /> : <Maximize2 size={16} />}
            </button>
            <button
              onClick={onClose}
              className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
              title="关闭"
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* Tab & Filter Bar */}
        <div className="px-4 py-2.5 bg-slate-50/80 dark:bg-slate-950/60 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2.5 shrink-0">
          {/* Tab Navigation */}
          <div className="flex items-center space-x-1 bg-white dark:bg-slate-900 p-1 rounded-lg border border-slate-200 dark:border-slate-800 text-xs shadow-xs">
            <button
              onClick={() => setActiveTab('xray')}
              className={`px-3 py-1.5 rounded-md font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'xray'
                  ? 'bg-sky-600 text-white shadow-sm'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
              }`}
            >
              <Activity size={13} />
              <span>Xray 服务日志</span>
            </button>
            <button
              onClick={() => setActiveTab('deploy')}
              className={`px-3 py-1.5 rounded-md font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'deploy'
                  ? 'bg-sky-600 text-white shadow-sm'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
              }`}
            >
              <Play size={13} />
              <span>最近部署执行</span>
            </button>
            <button
              onClick={() => setActiveTab('agent')}
              className={`px-3 py-1.5 rounded-md font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'agent'
                  ? 'bg-sky-600 text-white shadow-sm'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
              }`}
            >
              <Radio size={13} />
              <span>QY-Agent 探针</span>
            </button>
            <button
              onClick={() => setActiveTab('system')}
              className={`px-3 py-1.5 rounded-md font-medium transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'system'
                  ? 'bg-sky-600 text-white shadow-sm'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
              }`}
            >
              <Cpu size={13} />
              <span>系统日志</span>
            </button>
          </div>

          {/* Action Toolbar */}
          <div className="flex items-center space-x-2 shrink-0">
            {/* Search Input */}
            <div className="relative">
              <Search
                size={13}
                className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400 dark:text-slate-500"
              />
              <input
                type="text"
                placeholder="过滤日志..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-32 sm:w-44 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700/80 rounded-md pl-8 pr-2.5 py-1 text-xs text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 shadow-xs"
              />
              {searchQuery && (
                <button
                  onClick={() => setSearchQuery('')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-300"
                >
                  <X size={12} />
                </button>
              )}
            </div>

            {/* Line Count Selector */}
            {activeTab !== 'deploy' && (
              <select
                value={linesCount}
                onChange={(e) => setLinesCount(Number(e.target.value))}
                className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700/80 rounded-md px-2 py-1 text-xs text-slate-700 dark:text-slate-300 focus:outline-none focus:border-sky-500 cursor-pointer shadow-xs"
              >
                <option value={50}>50 行</option>
                <option value={100}>100 行</option>
                <option value={200}>200 行</option>
                <option value={500}>500 行</option>
              </select>
            )}

            {/* Auto Refresh Toggle */}
            <button
              onClick={() => setAutoRefresh(!autoRefresh)}
              className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1 shadow-xs ${
                autoRefresh
                  ? 'bg-emerald-50 dark:bg-emerald-950/60 border-emerald-300 dark:border-emerald-600 text-emerald-700 dark:text-emerald-300'
                  : 'bg-white dark:bg-slate-800/80 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
              }`}
              title="自动每5秒重新拉取最新日志"
            >
              <RefreshCw size={11} className={autoRefresh ? 'animate-spin' : ''} />
              <span className="hidden sm:inline">自动刷新</span>
            </button>

            {/* Manual Refresh */}
            <button
              onClick={fetchLogs}
              disabled={loading}
              className="p-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition disabled:opacity-50 cursor-pointer shadow-xs"
              title="刷新日志"
            >
              <RefreshCw size={13} className={loading ? 'animate-spin text-sky-500 dark:text-sky-400' : ''} />
            </button>

            {/* Stick to bottom toggle */}
            <button
              onClick={() => setStickToBottom(!stickToBottom)}
              className={`p-1.5 rounded-md border transition cursor-pointer shadow-xs ${
                stickToBottom
                  ? 'bg-sky-50 dark:bg-sky-950/60 border-sky-300 dark:border-sky-600 text-sky-700 dark:text-sky-300'
                  : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
              }`}
              title="自动滚动至底部"
            >
              <ArrowDownToLine size={13} />
            </button>

            {/* Copy All */}
            <button
              onClick={handleCopy}
              className="p-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer shadow-xs"
              title="复制全部日志"
            >
              {copied ? <Check size={13} className="text-emerald-500 dark:text-emerald-400" /> : <Copy size={13} />}
            </button>

            {/* Download */}
            <button
              onClick={handleDownload}
              className="p-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer shadow-xs"
              title="下载日志为文本文件"
            >
              <Download size={13} />
            </button>
          </div>
        </div>

        {/* Error Alert Bar */}
        {errorMsg && (
          <div className="bg-rose-50 dark:bg-rose-950/50 border-b border-rose-200 dark:border-rose-900/60 px-4 py-2 flex items-center justify-between text-xs text-rose-700 dark:text-rose-300">
            <div className="flex items-center space-x-2">
              <AlertTriangle size={14} className="text-rose-500 dark:text-rose-400 shrink-0" />
              <span>{errorMsg}</span>
            </div>
            <button
              onClick={() => setErrorMsg(null)}
              className="text-rose-500 dark:text-rose-400 hover:text-rose-700 dark:hover:text-rose-200 text-xs ml-4"
            >
              关闭
            </button>
          </div>
        )}

        {/* Terminal Content Body */}
        <div
          ref={logContainerRef}
          className="flex-1 bg-slate-950 overflow-y-auto overflow-x-hidden p-2 select-text"
        >
          {loading && !logText ? (
            <div className="h-full flex flex-col items-center justify-center space-y-3 text-slate-500">
              <RefreshCw size={24} className="animate-spin text-sky-400" />
              <div className="text-xs">正在加载日志...</div>
            </div>
          ) : filteredLines.length > 0 ? (
            <div className="py-1">
              {filteredLines.map((line, idx) => renderLogLine(line, idx))}
            </div>
          ) : (
            <div className="h-full flex flex-col items-center justify-center space-y-2 text-slate-500 py-16">
              <FileText size={28} className="text-slate-600" />
              <div className="text-xs">
                {searchQuery ? `未找到匹配 "${searchQuery}" 的日志行` : '暂无日志记录'}
              </div>
            </div>
          )}
        </div>

        {/* Footer Info */}
        <div className="px-4 py-2.5 bg-slate-50/80 dark:bg-slate-900 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between text-xs text-slate-600 dark:text-slate-400 shrink-0">
          <div className="flex items-center space-x-3">
            <span>
              总计: <span className="text-slate-900 dark:text-slate-200 font-mono font-medium">{filteredLines.length}</span> 行
            </span>
            {searchQuery && (
              <span className="text-sky-600 dark:text-sky-400 font-medium">已过滤: &quot;{searchQuery}&quot;</span>
            )}
            <span>服务类型: <span className="text-slate-900 dark:text-slate-200 font-mono uppercase">{activeTab}</span></span>
          </div>
          <div>
            <button
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs font-medium"
            >
              关闭
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
