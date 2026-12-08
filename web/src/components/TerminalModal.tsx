import React, { useEffect, useRef, useState, useCallback, useMemo } from 'react';
import { createPortal } from 'react-dom';
import { ServerWithStats } from '../types';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import {
  X,
  Maximize2,
  Minimize2,
  Minus,
  RefreshCw,
  Trash2,
  Copy,
  Check,
  Share2,
  Plus,
  Terminal as TerminalIcon,
  Search,
  Columns2,
  LayoutGrid,
  Square,
  Radio,
} from 'lucide-react';
import { TerminalShareModal } from './TerminalShareModal';
import { getWsUrl } from '../utils/api';
import { getServerIPs } from '../utils/format';
import { confirmAction } from '../utils/feedback';

interface TerminalTab {
  id: string; // server.id
  item: ServerWithStats;
  status: 'connecting' | 'connected' | 'disconnected';
  termSize: { cols: number; rows: number } | null;
}

interface TerminalModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  servers?: ServerWithStats[];
}

export type TerminalLayoutMode = 'single' | 'split-2' | 'grid-4';

export const TerminalModal: React.FC<TerminalModalProps> = ({
  isOpen,
  onClose,
  item,
  servers = [],
}) => {
  const [tabs, setTabs] = useState<TerminalTab[]>([]);
  const [activeTabId, setActiveTabId] = useState<string>('');
  const [layoutMode, setLayoutMode] = useState<TerminalLayoutMode>('single');
  const [isBroadcasting, setIsBroadcasting] = useState(false);
  const isBroadcastingRef = useRef(false);
  isBroadcastingRef.current = isBroadcasting;

  const [isMinimized, setIsMinimized] = useState(false);
  const [isMaximized, setIsMaximized] = useState(false);
  const [copiedIP, setCopiedIP] = useState(false);
  const [shareModalItem, setShareModalItem] = useState<ServerWithStats | null>(null);
  const [addDropdownOpen, setAddDropdownOpen] = useState(false);
  const [serverSearchQuery, setServerSearchQuery] = useState('');

  const containerRefs = useRef<Record<string, HTMLDivElement | null>>({});
  const termInstances = useRef<Record<string, Terminal | null>>({});
  const fitAddons = useRef<Record<string, FitAddon | null>>({});
  const wsRefs = useRef<Record<string, WebSocket | null>>({});
  const dropdownRef = useRef<HTMLDivElement>(null);
  const tabsRef = useRef<TerminalTab[]>(tabs);
  tabsRef.current = tabs;

  // Compute visible tab IDs based on layoutMode and activeTabId
  const visibleTabIds = useMemo(() => {
    if (tabs.length === 0) return [];
    if (layoutMode === 'single') {
      return [activeTabId || tabs[0].id];
    }
    if (layoutMode === 'split-2') {
      if (tabs.length <= 2) {
        return tabs.map((t) => t.id);
      }
      const activeIdx = Math.max(0, tabs.findIndex((t) => t.id === activeTabId));
      const partnerIdx = activeIdx === 0 ? 1 : activeIdx - 1;
      const minI = Math.min(activeIdx, partnerIdx);
      const maxI = Math.max(activeIdx, partnerIdx);
      return [tabs[minI]?.id, tabs[maxI]?.id].filter(Boolean) as string[];
    }
    if (layoutMode === 'grid-4') {
      if (tabs.length <= 4) {
        return tabs.map((t) => t.id);
      }
      const activeIdx = Math.max(0, tabs.findIndex((t) => t.id === activeTabId));
      if (activeIdx < 4) {
        return tabs.slice(0, 4).map((t) => t.id);
      }
      const start = Math.max(0, Math.min(activeIdx - 3, tabs.length - 4));
      return tabs.slice(start, start + 4).map((t) => t.id);
    }
    return [activeTabId || tabs[0].id];
  }, [tabs, activeTabId, layoutMode]);

  // Synchronize incoming item prop (e.g. user clicked "终端" on a server card)
  useEffect(() => {
    if (!isOpen || !item) return;
    setIsMinimized(false);
    setActiveTabId(item.server.id);
    setTabs((prev) => {
      if (prev.some((t) => t.id === item.server.id)) {
        return prev;
      }
      const newTab: TerminalTab = {
        id: item.server.id,
        item,
        status: 'connecting',
        termSize: null,
      };
      return [...prev, newTab];
    });
  }, [isOpen, item]);

  // Connect or Reconnect a specific tab session
  const connectSession = useCallback((tabId: string, serverItem: ServerWithStats) => {
    const container = containerRefs.current[tabId];
    if (!container) return;

    // Close existing WebSocket if any
    if (wsRefs.current[tabId]) {
      wsRefs.current[tabId]?.close();
      wsRefs.current[tabId] = null;
    }

    setTabs((prev) =>
      prev.map((t) => (t.id === tabId ? { ...t, status: 'connecting' } : t))
    );

    let term = termInstances.current[tabId];
    let fitAddon = fitAddons.current[tabId];

    if (!term) {
      term = new Terminal({
        cursorBlink: true,
        cursorStyle: 'block',
        fontSize: 13,
        fontFamily: 'JetBrains Mono, Menlo, Monaco, Consolas, monospace',
        lineHeight: 1.25,
        theme: {
          background: '#070b14',
          foreground: '#e2e8f0',
          cursor: '#38bdf8',
          selectionBackground: 'rgba(56, 189, 248, 0.3)',
          black: '#0f172a',
          red: '#f43f5e',
          green: '#10b981',
          yellow: '#f59e0b',
          blue: '#0ea5e9',
          magenta: '#d946ef',
          cyan: '#06b6d4',
          white: '#f8fafc',
          brightBlack: '#475569',
          brightRed: '#fb7185',
          brightGreen: '#34d399',
          brightYellow: '#fbbf24',
          brightBlue: '#38bdf8',
          brightMagenta: '#e879f9',
          brightCyan: '#22d3ee',
          brightWhite: '#ffffff',
        },
      });

      fitAddon = new FitAddon();
      term.loadAddon(fitAddon);
      term.open(container);

      termInstances.current[tabId] = term;
      fitAddons.current[tabId] = fitAddon;

      term.onData((data) => {
        if (isBroadcastingRef.current) {
          // 广播模式：将按键输入同步分发至所有已连接的 WebSocket
          Object.values(wsRefs.current).forEach((ws) => {
            if (ws && ws.readyState === WebSocket.OPEN) {
              ws.send(data);
            }
          });
        } else {
          const ws = wsRefs.current[tabId];
          if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(data);
          }
        }
      });
    } else {
      term.reset();
    }

    setTimeout(() => {
      fitAddon?.fit();
      if (term) {
        setTabs((prev) =>
          prev.map((t) =>
            t.id === tabId
              ? { ...t, termSize: { cols: term!.cols, rows: term!.rows } }
              : t
          )
        );
      }
    }, 50);

    const cols = term.cols || 120;
    const rows = term.rows || 36;
    const wsUrl = getWsUrl('/ws/tty', {
      server_id: serverItem.server.id,
      cols,
      rows,
    });

    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';
    wsRefs.current[tabId] = ws;

    ws.onopen = () => {
      setTabs((prev) =>
        prev.map((t) => (t.id === tabId ? { ...t, status: 'connected' } : t))
      );
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    };

    ws.onmessage = (event) => {
      if (typeof event.data === 'string') {
        term?.write(event.data);
      } else {
        term?.write(new Uint8Array(event.data));
      }
    };

    ws.onclose = () => {
      setTabs((prev) =>
        prev.map((t) => (t.id === tabId ? { ...t, status: 'disconnected' } : t))
      );
    };

    ws.onerror = () => {
      setTabs((prev) =>
        prev.map((t) => (t.id === tabId ? { ...t, status: 'disconnected' } : t))
      );
    };
  }, []);

  // Initialize tabs when containers become available
  useEffect(() => {
    tabs.forEach((tab) => {
      if (!termInstances.current[tab.id] && containerRefs.current[tab.id]) {
        connectSession(tab.id, tab.item);
      }
    });
  }, [tabs, connectSession]);

  const visibleTabKey = visibleTabIds.join(',');

  // Re-fit all visible terminals whenever layout, activeTab, or window size changes
  const refitVisibleTerms = useCallback(() => {
    const ids = visibleTabKey ? visibleTabKey.split(',') : [];
    const sizeUpdates: Record<string, { cols: number; rows: number }> = {};

    ids.forEach((id) => {
      const fitAddon = fitAddons.current[id];
      const term = termInstances.current[id];
      const ws = wsRefs.current[id];
      if (fitAddon && term) {
        try {
          const prevCols = term.cols;
          const prevRows = term.rows;
          fitAddon.fit();
          sizeUpdates[id] = { cols: term.cols, rows: term.rows };
          if (ws && ws.readyState === WebSocket.OPEN && (term.cols !== prevCols || term.rows !== prevRows)) {
            ws.send(
              JSON.stringify({
                type: 'resize',
                cols: term.cols,
                rows: term.rows,
              })
            );
          }
        } catch {
          // ignore
        }
      }
    });

    if (Object.keys(sizeUpdates).length > 0) {
      setTabs((prev) => {
        let changed = false;
        const next = prev.map((t) => {
          const nextSize = sizeUpdates[t.id];
          if (nextSize && (t.termSize?.cols !== nextSize.cols || t.termSize?.rows !== nextSize.rows)) {
            changed = true;
            return { ...t, termSize: nextSize };
          }
          return t;
        });
        return changed ? next : prev;
      });
    }
  }, [visibleTabKey]);

  // Re-fit when switching active tab, restoring from minimized, or changing layout mode
  useEffect(() => {
    if (!activeTabId) return;
    const timer = setTimeout(() => {
      refitVisibleTerms();
    }, 60);
    return () => clearTimeout(timer);
  }, [activeTabId, isMinimized, layoutMode, refitVisibleTerms]);

  // Focus active terminal only when switching tabs or restoring from minimized
  useEffect(() => {
    if (!activeTabId || isMinimized) return;
    const timer = setTimeout(() => {
      termInstances.current[activeTabId]?.focus();
    }, 80);
    return () => clearTimeout(timer);
  }, [activeTabId, isMinimized]);

  // Handle Window Resize and Maximize
  useEffect(() => {
    const handleResize = () => {
      refitVisibleTerms();
    };
    window.addEventListener('resize', handleResize);
    return () => window.removeEventListener('resize', handleResize);
  }, [refitVisibleTerms]);

  // Re-fit on maximize change
  useEffect(() => {
    const timer = setTimeout(() => {
      refitVisibleTerms();
    }, 100);
    return () => clearTimeout(timer);
  }, [isMaximized, refitVisibleTerms]);

  // Keyboard shortcut: Alt + 1..9 to switch tabs
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.altKey && e.key >= '1' && e.key <= '9') {
        const idx = parseInt(e.key, 10) - 1;
        if (tabs[idx]) {
          e.preventDefault();
          setActiveTabId(tabs[idx].id);
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [tabs]);

  // Click outside to close Add Dropdown
  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (dropdownRef.current && !dropdownRef.current.contains(e.target as Node)) {
        setAddDropdownOpen(false);
      }
    };
    if (addDropdownOpen) {
      document.addEventListener('mousedown', handleClickOutside);
    }
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, [addDropdownOpen]);

  // Cleanup all sessions on unmount
  useEffect(() => {
    return () => {
      Object.keys(wsRefs.current).forEach((id) => {
        wsRefs.current[id]?.close();
        wsRefs.current[id] = null;
      });
      Object.keys(termInstances.current).forEach((id) => {
        termInstances.current[id]?.dispose();
        termInstances.current[id] = null;
      });
      fitAddons.current = {};
      containerRefs.current = {};
    };
  }, []);

  // Close single tab
  const handleCloseTab = useCallback(
    (tabId: string, e?: React.MouseEvent) => {
      if (e) e.stopPropagation();

      if (wsRefs.current[tabId]) {
        wsRefs.current[tabId]?.close();
        wsRefs.current[tabId] = null;
      }
      if (termInstances.current[tabId]) {
        termInstances.current[tabId]?.dispose();
        termInstances.current[tabId] = null;
      }
      fitAddons.current[tabId] = null;
      containerRefs.current[tabId] = null;

      const currentTabs = tabsRef.current;
      const nextTabs = currentTabs.filter((t) => t.id !== tabId);
      setTabs(nextTabs);
      if (nextTabs.length === 0) {
        onClose();
        return;
      }
      if (activeTabId === tabId) {
        const closedIndex = currentTabs.findIndex((t) => t.id === tabId);
        const newActive = nextTabs[Math.max(0, closedIndex - 1)] || nextTabs[0];
        setActiveTabId(newActive.id);
      }
    },
    [activeTabId, onClose]
  );

  // Close all tabs
  const handleCloseAll = useCallback(async () => {
    if (tabs.length > 1) {
      const confirmed = await confirmAction({
        title: '关闭全部终端',
        message: `当前有 ${tabs.length} 个终端会话正在运行，确定关闭全部吗？`,
        confirmLabel: '关闭',
        destructive: true,
      });
      if (!confirmed) return;
    }
    tabs.forEach((tab) => {
      if (wsRefs.current[tab.id]) {
        wsRefs.current[tab.id]?.close();
        wsRefs.current[tab.id] = null;
      }
      if (termInstances.current[tab.id]) {
        termInstances.current[tab.id]?.dispose();
        termInstances.current[tab.id] = null;
      }
      fitAddons.current[tab.id] = null;
      containerRefs.current[tab.id] = null;
    });
    setTabs([]);
    onClose();
  }, [tabs, onClose]);

  // Add server as new tab
  const handleAddServerTab = (targetServer: ServerWithStats) => {
    setAddDropdownOpen(false);
    setServerSearchQuery('');
    setTabs((prev) => {
      const exists = prev.find((t) => t.id === targetServer.server.id);
      if (exists) {
        setActiveTabId(targetServer.server.id);
        return prev;
      }
      const newTab: TerminalTab = {
        id: targetServer.server.id,
        item: targetServer,
        status: 'connecting',
        termSize: null,
      };
      setActiveTabId(targetServer.server.id);
      return [...prev, newTab];
    });
  };

  if (!isOpen || tabs.length === 0) return null;

  const activeTab = tabs.find((t) => t.id === activeTabId) || tabs[0];
  const ips = activeTab ? getServerIPs(activeTab.item.server) : { ipv4: '', ipv6: '' };
  const displayHost = ips.ipv4 || ips.ipv6 || activeTab?.item.server.host || '';

  const handleCopyHost = () => {
    if (!displayHost) return;
    navigator.clipboard.writeText(displayHost);
    setCopiedIP(true);
    setTimeout(() => setCopiedIP(false), 1800);
  };

  const handleClearActive = () => {
    if (activeTabId && termInstances.current[activeTabId]) {
      termInstances.current[activeTabId]?.clear();
    }
  };

  const handleReconnectActive = () => {
    if (activeTabId && activeTab) {
      connectSession(activeTabId, activeTab.item);
    }
  };

  // Filter servers for quick-add dropdown
  const filteredServers = servers.filter((s) => {
    const q = serverSearchQuery.trim().toLowerCase();
    if (!q) return true;
    return (
      s.server.name.toLowerCase().includes(q) ||
      (s.server.host && s.server.host.toLowerCase().includes(q))
    );
  });

  // Calculate summary state for minimized dock
  const allConnected = tabs.every((t) => t.status === 'connected');
  const anyConnecting = tabs.some((t) => t.status === 'connecting');
  const dockDotColor = allConnected
    ? 'bg-ok'
    : anyConnecting
    ? 'bg-warn'
    : 'bg-bad';

  return (
    <>
      {/* 最小化悬浮托盘 (Minimized Dock) */}
      {isMinimized && (
        <div
          onClick={() => setIsMinimized(false)}
          className="fixed bottom-5 right-5 z-50 flex items-center gap-2.5 bg-slate-900 border border-slate-700/80 hover:border-accent/25 text-white px-3 py-1.5 rounded-md shadow-md transition cursor-pointer select-none group"
          title="点击还原多开终端窗口"
        >
          <TerminalIcon size={13} className="text-accent shrink-0" />
          <div className="flex items-center space-x-1.5 text-xs font-semibold">
            <span>终端</span>
            <span className="px-1.5 py-0.2 rounded text-2xs bg-slate-800 text-slate-300 font-mono">
              {tabs.length}
            </span>
          </div>
          <span className="text-slate-600">&bull;</span>
          <span className="text-2xs text-slate-300 max-w-[110px] truncate">
            {activeTab?.item.server.name}
          </span>
          <span className={`w-2 h-2 rounded-full shrink-0 ${dockDotColor}`} />

          <div className="flex items-center ml-1 space-x-1">
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                setIsMinimized(false);
              }}
              className="p-1 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
              title="还原窗口"
            >
              <Maximize2 size={12} />
            </button>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                handleCloseAll();
              }}
              className="p-1 text-slate-400 hover:text-bad rounded hover:bg-slate-800 transition"
              title="关闭全部终端"
            >
              <X size={12} />
            </button>
          </div>
        </div>
      )}

      {/* 主多终端弹窗容器 */}
      <div
        className={`fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-2 sm:p-4 transition-opacity ${
          isMinimized ? 'opacity-0 pointer-events-none' : 'opacity-100'
        }`}
        onClick={(e) => {
          if (e.target === e.currentTarget) {
            setIsMinimized(true);
          }
        }}
      >
        <div
          className={`glass-modal rounded-lg flex flex-col overflow-hidden relative ${
            isMaximized ? 'w-full h-full' : 'max-w-6xl w-full h-[88vh]'
          }`}
        >
          {/* 顶部标签栏与工具条 (Tab Bar & Actions) */}
          <div className="bg-white/55 dark:bg-white/[0.06] px-2 py-1.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between select-none gap-2">
            {/* 左侧多主机标签页列表 + 外部 [+] 新建按钮（避免 overflow-x-auto 裁切下拉列表） */}
            <div className="flex items-center gap-1 min-w-0 flex-1">
              <div className="flex items-center gap-1 min-w-0 overflow-x-auto scrollbar-none">
                {tabs.map((tab, idx) => {
                  const isActive = tab.id === activeTabId;
                  const statusDot =
                    tab.status === 'connected'
                      ? 'bg-ok'
                      : tab.status === 'connecting'
                      ? 'bg-warn'
                      : 'bg-bad';

                  return (
                    <div
                      key={tab.id}
                      onClick={() => setActiveTabId(tab.id)}
                      className={`group flex items-center space-x-1.5 px-3 py-1.5 rounded-md text-xs cursor-pointer transition shrink-0 max-w-[180px] border ${
                        isActive
                          ? 'bg-slate-900 dark:bg-slate-900 text-white font-medium border-slate-800 shadow-xs'
                          : 'bg-slate-200/60 dark:bg-slate-900/40 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 border-transparent hover:bg-slate-200 dark:hover:bg-slate-800/80'
                      }`}
                      title={`${tab.item.server.name} (${tab.item.server.host || '待分配 IP'}) - Alt+${idx + 1}`}
                    >
                      <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDot}`} />
                      <span className="truncate">{tab.item.server.name}</span>
                      <button
                        type="button"
                        onClick={(e) => handleCloseTab(tab.id, e)}
                        className={`p-0.5 rounded hover:bg-slate-700 text-slate-400 hover:text-bad transition ml-0.5 shrink-0 ${
                          isActive ? 'opacity-80 hover:opacity-100' : 'opacity-40 group-hover:opacity-100'
                        }`}
                        title="关闭此终端"
                      >
                        <X size={11} />
                      </button>
                    </div>
                  );
                })}
              </div>

              {/* 快速新建标签页 [+] 按钮及下拉菜单 */}
              <div className="relative shrink-0" ref={dropdownRef}>
                <button
                  type="button"
                  onClick={() => setAddDropdownOpen(!addDropdownOpen)}
                  className="p-1.5 rounded-md text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer flex items-center gap-1"
                  title="打开其他主机终端"
                >
                  <Plus size={14} />
                </button>

                {addDropdownOpen && (
                  <div className="absolute left-0 mt-1.5 w-64 glass-modal rounded-lg z-50 p-1.5 text-xs">
                    <div className="px-2 py-1 text-2xs font-medium text-slate-400 border-b border-slate-100 dark:border-slate-800 flex items-center gap-1.5 mb-1">
                      <Search size={11} />
                      <input
                        type="text"
                        value={serverSearchQuery}
                        onChange={(e) => setServerSearchQuery(e.target.value)}
                        placeholder="搜索目标主机..."
                        className="w-full bg-transparent outline-none text-slate-800 dark:text-slate-200 placeholder-slate-400"
                        autoFocus
                      />
                    </div>
                    <div className="max-h-48 overflow-y-auto space-y-0.5">
                      {filteredServers.length === 0 ? (
                        <div className="text-slate-400 text-center py-2 text-2xs">未找到匹配主机</div>
                      ) : (
                        filteredServers.map((s) => {
                          const isOpenAlready = tabs.some((t) => t.id === s.server.id);
                          return (
                            <button
                              key={s.server.id}
                              type="button"
                              onClick={() => handleAddServerTab(s)}
                              className={`w-full px-2.5 py-1.5 rounded text-left flex items-center justify-between transition cursor-pointer ${
                                isOpenAlready
                                  ? 'text-slate-400 dark:text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800/50'
                                  : 'text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800'
                              }`}
                            >
                              <span className="truncate">{s.server.name}</span>
                              {isOpenAlready && (
                                <span className="text-3xs text-accent">已打开</span>
                              )}
                            </button>
                          );
                        })
                      )}
                    </div>
                  </div>
                )}
              </div>
            </div>

            {/* 右侧工具栏操作 */}
            <div className="flex items-center space-x-1.5 shrink-0 text-slate-600 dark:text-slate-400">
              {/* 多屏布局切换 (单屏 / 双分屏 / 四宫格) */}
              <div className="flex items-center bg-slate-200/60 dark:bg-slate-900/80 rounded-md p-0.5 border border-slate-300/40 dark:border-slate-800">
                <button
                  type="button"
                  onClick={() => setLayoutMode('single')}
                  className={`p-1 rounded transition cursor-pointer ${
                    layoutMode === 'single'
                      ? 'bg-white/70 dark:bg-white/10 text-accent shadow-xs'
                      : 'text-slate-400 hover:text-slate-200'
                  }`}
                  title="单屏全尺寸视图"
                >
                  <Square size={12} />
                </button>
                <button
                  type="button"
                  onClick={() => setLayoutMode('split-2')}
                  className={`p-1 rounded transition cursor-pointer ${
                    layoutMode === 'split-2'
                      ? 'bg-white/70 dark:bg-white/10 text-accent shadow-xs'
                      : 'text-slate-400 hover:text-slate-200'
                  }`}
                  title="左右双分屏对照视图"
                >
                  <Columns2 size={12} />
                </button>
                <button
                  type="button"
                  onClick={() => setLayoutMode('grid-4')}
                  className={`p-1 rounded transition cursor-pointer ${
                    layoutMode === 'grid-4'
                      ? 'bg-white/70 dark:bg-white/10 text-accent shadow-xs'
                      : 'text-slate-400 hover:text-slate-200'
                  }`}
                  title="四宫格多屏网格视图"
                >
                  <LayoutGrid size={12} />
                </button>
              </div>

              {/* 键盘广播同步开关 */}
              <button
                type="button"
                onClick={() => setIsBroadcasting(!isBroadcasting)}
                className={`px-2 py-1 text-2xs font-medium rounded-md flex items-center space-x-1 transition cursor-pointer border ${
                  isBroadcasting
                    ? 'bg-slate-800 text-warn border-warn'
                    : 'bg-slate-200/50 dark:bg-slate-900/60 text-slate-400 hover:text-slate-200 border-transparent hover:border-slate-700'
                }`}
                title={
                  isBroadcasting
                    ? '正在广播模式：输入将实时同步分发至所有连接中的终端'
                    : '开启多终端同步广播（在任一终端输入，所有终端同时执行）'
                }
              >
                <Radio size={12} className={isBroadcasting ? 'text-warn' : ''} />
                <span className="hidden sm:inline">广播</span>
                <span>{isBroadcasting ? '开' : '关'}</span>
              </button>

              <span className="h-3 w-px bg-slate-200 dark:bg-slate-800 mx-0.5" />

              {/* 当前活跃主机地址与复制 */}
              {displayHost && (
                <button
                  type="button"
                  onClick={handleCopyHost}
                  className="hidden md:inline-flex items-center space-x-1 text-2xs px-2 py-1 rounded bg-slate-200/50 dark:bg-slate-900/60 hover:text-accent font-mono transition cursor-pointer"
                  title="点击复制当前活跃主机地址"
                >
                  <span className="max-w-[110px] truncate">{displayHost}</span>
                  {copiedIP ? (
                    <Check size={11} className="text-ok" />
                  ) : (
                    <Copy size={11} className="text-slate-400" />
                  )}
                </button>
              )}

              {/* 分享当前终端 */}
              {activeTab && (
                <button
                  type="button"
                  onClick={() => setShareModalItem(activeTab.item)}
                  className="px-2 py-1 text-2xs font-medium text-accent bg-accent/10 border border-accent/25 rounded-md hover:bg-accent/15 dark:hover:bg-accent/15 transition cursor-pointer flex items-center space-x-1"
                  title="生成临时终端分享链接 (可用于 AI 排查问题)"
                >
                  <Share2 size={12} />
                  <span className="hidden sm:inline">分享</span>
                </button>
              )}

              {/* 重连当前会话 */}
              <button
                onClick={handleReconnectActive}
                className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
                title="重新连接当前终端"
              >
                <RefreshCw
                  size={13}
                  className={
                    activeTab?.status === 'connecting'
                      ? 'animate-spin text-accent'
                      : ''
                  }
                />
              </button>

              {/* 清屏 */}
              <button
                onClick={handleClearActive}
                className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
                title="清空当前屏幕内容"
              >
                <Trash2 size={13} />
              </button>

              {/* 最小化到托盘 */}
              <button
                onClick={() => setIsMinimized(true)}
                className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
                title="最小化到右下角托盘 (保持后台连接)"
              >
                <Minus size={13} />
              </button>

              {/* 全屏切换 */}
              <button
                onClick={() => setIsMaximized(!isMaximized)}
                className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
                title={isMaximized ? '退出全屏' : '全屏展示'}
              >
                {isMaximized ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
              </button>

              {/* 关闭窗口 */}
              <button
                onClick={handleCloseAll}
                className="p-1.5 text-slate-400 hover:text-bad rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
                title="关闭多开终端"
              >
                <X size={14} />
              </button>
            </div>
          </div>

          {/* 广播模式开启提示条 */}
          {isBroadcasting && (
            <div className="bg-slate-900 border-b border-slate-800 px-3 py-1.5 flex items-center justify-between text-xs text-slate-300 select-none">
              <div className="flex items-center space-x-2">
                <Radio size={13} className="text-warn shrink-0" />
                <span className="font-medium text-warn">键盘输入广播已开启</span>
                <span className="text-slate-400 text-2xs hidden sm:inline">
                  当前终端键入的内容将实时同步分发至全部 {tabs.length} 台运行中的主机。
                </span>
              </div>
              <button
                type="button"
                onClick={() => setIsBroadcasting(false)}
                className="px-2 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700 transition text-2xs cursor-pointer"
              >
                关闭广播
              </button>
            </div>
          )}

          {/* 终端画布容器区 (支持单屏、双分屏与四宫格网格布局) */}
          <div
            className={`flex-1 bg-[#070b14] overflow-hidden relative ${
              layoutMode === 'single'
                ? 'p-2'
                : layoutMode === 'split-2'
                ? 'grid grid-cols-1 md:grid-cols-2 gap-1.5 p-1.5 bg-slate-950'
                : 'grid grid-cols-1 md:grid-cols-2 grid-rows-2 gap-1.5 p-1.5 bg-slate-950'
            }`}
          >
            {tabs.map((tab) => {
              const isVisible = visibleTabIds.includes(tab.id);
              const isActive = tab.id === activeTabId;
              const statusDot =
                tab.status === 'connected'
                  ? 'bg-ok'
                  : tab.status === 'connecting'
                  ? 'bg-warn'
                  : 'bg-bad';

              if (layoutMode === 'single') {
                return (
                  <div
                    key={tab.id}
                    ref={(el) => {
                      containerRefs.current[tab.id] = el;
                    }}
                    style={{ display: isActive ? 'block' : 'none' }}
                    className="w-full h-full"
                  />
                );
              }

              // 多分屏模式：渲染带独立微型标题栏的终端面板
              return (
                <div
                  key={tab.id}
                  onClick={() => {
                    if (activeTabId !== tab.id) {
                      setActiveTabId(tab.id);
                      termInstances.current[tab.id]?.focus();
                    }
                  }}
                  className={`flex flex-col h-full w-full rounded overflow-hidden border transition relative ${
                    isActive
                      ? 'border-accent/25'
                      : 'border-slate-800 hover:border-slate-700'
                  }`}
                  style={{ display: isVisible ? 'flex' : 'none' }}
                >
                  {/* 分屏小窗标题条 */}
                  <div
                    className={`px-2.5 py-1 text-xs flex items-center justify-between border-b select-none shrink-0 ${
                      isActive
                        ? 'bg-slate-900 border-accent/25 text-slate-200'
                        : 'bg-slate-950 border-slate-800 text-slate-400'
                    }`}
                  >
                    <div className="flex items-center space-x-1.5 min-w-0">
                      <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDot}`} />
                      <span className="font-semibold text-xs truncate">{tab.item.server.name}</span>
                      <span className="text-2xs text-slate-500 font-mono hidden sm:inline truncate max-w-[120px]">
                        {tab.item.server.host || '待分配 IP'}
                      </span>
                    </div>

                    <div className="flex items-center space-x-1 shrink-0">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          connectSession(tab.id, tab.item);
                        }}
                        className="p-1 hover:text-white rounded hover:bg-slate-800 text-slate-400 transition"
                        title="重新连接此终端"
                      >
                        <RefreshCw size={11} />
                      </button>
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          setLayoutMode('single');
                          setActiveTabId(tab.id);
                        }}
                        className="p-1 hover:text-white rounded hover:bg-slate-800 text-slate-400 transition"
                        title="放大为此终端单屏"
                      >
                        <Maximize2 size={11} />
                      </button>
                      <button
                        type="button"
                        onClick={(e) => handleCloseTab(tab.id, e)}
                        className="p-1 hover:text-bad rounded hover:bg-slate-800 text-slate-400 transition"
                        title="关闭此终端"
                      >
                        <X size={11} />
                      </button>
                    </div>
                  </div>

                  {/* 终端内容容器 */}
                  <div
                    ref={(el) => {
                      containerRefs.current[tab.id] = el;
                    }}
                    className="flex-1 w-full h-full bg-[#070b14] p-1 overflow-hidden relative"
                  />
                </div>
              );
            })}

            {/* 辅助占位槽位 (当分屏模式下打开的终端数量不足时) */}
            {layoutMode === 'split-2' && visibleTabIds.length === 1 && (
              <div className="flex flex-col items-center justify-center h-full w-full rounded border border-dashed border-slate-800 bg-slate-950/40 p-4 text-center select-none">
                <Columns2 size={24} className="text-slate-600 mb-2" />
                <div className="text-xs font-medium text-slate-400 mb-1">分屏待就绪</div>
                <div className="text-2xs text-slate-600 mb-3 max-w-[200px]">
                  打开第二台主机以进行左右双屏对照操作
                </div>
                <button
                  type="button"
                  onClick={() => setAddDropdownOpen(true)}
                  className="px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs flex items-center gap-1.5 transition cursor-pointer"
                >
                  <Plus size={13} />
                  <span>添加主机终端</span>
                </button>
              </div>
            )}

            {layoutMode === 'grid-4' && visibleTabIds.length < 4 && (
              <div className="flex flex-col items-center justify-center h-full w-full rounded border border-dashed border-slate-800 bg-slate-950/40 p-4 text-center select-none">
                <LayoutGrid size={24} className="text-slate-600 mb-2" />
                <div className="text-xs font-medium text-slate-400 mb-1">四宫格槽位空闲</div>
                <div className="text-2xs text-slate-600 mb-2 max-w-[200px]">
                  可打开更多主机终端以进行多节点实时对照
                </div>
                <button
                  type="button"
                  onClick={() => setAddDropdownOpen(true)}
                  className="px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs flex items-center gap-1.5 transition cursor-pointer"
                >
                  <Plus size={13} />
                  <span>添加主机终端</span>
                </button>
              </div>
            )}
          </div>

          {/* 终端底部状态栏 */}
          <div className="bg-slate-950/90 border-t border-slate-800/80 px-3 py-1.5 flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400 font-mono select-none">
            <div className="flex items-center space-x-2">
              <span className="text-slate-300 font-semibold">{activeTab?.item.server.name}</span>
              <span className="text-slate-600">&bull;</span>
              <span>
                {activeTab?.status === 'connected'
                  ? '已连接'
                  : activeTab?.status === 'connecting'
                  ? '正在连接...'
                  : '已断开'}
              </span>
              {layoutMode !== 'single' && (
                <>
                  <span className="text-slate-600">&bull;</span>
                  <span className="text-accent font-sans">
                    {layoutMode === 'split-2' ? '左右双屏' : '四宫格'} (显示 {visibleTabIds.length}/{tabs.length})
                  </span>
                </>
              )}
              {isBroadcasting && (
                <>
                  <span className="text-slate-600">&bull;</span>
                  <span className="text-warn">键盘广播中</span>
                </>
              )}
              {activeTab?.termSize && (
                <>
                  <span className="text-slate-600">&bull;</span>
                  <span>
                    {activeTab.termSize.cols} &times; {activeTab.termSize.rows}
                  </span>
                </>
              )}
            </div>
            <div className="flex items-center space-x-3 text-slate-500">
              <span className="hidden sm:inline">Alt+1~9 切标签</span>
              <span>Ctrl+C 中断 / exit 退出</span>
            </div>
          </div>

          {/* 诊断分享弹窗（通过 Portal 挂载到 body，避免受 .glass-modal backdrop-filter 与 overflow-hidden 裁切） */}
          {shareModalItem && createPortal(
            <TerminalShareModal
              isOpen={Boolean(shareModalItem)}
              onClose={() => setShareModalItem(null)}
              item={shareModalItem}
            />,
            document.body
          )}
        </div>
      </div>
    </>
  );
};
