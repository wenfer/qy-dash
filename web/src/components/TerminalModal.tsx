import React, { useEffect, useRef, useState, useCallback } from 'react';
import { ServerWithStats } from '../types';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import {
  X,
  Maximize2,
  Minimize2,
  RefreshCw,
  Trash2,
  Copy,
  Check,
  Radio,
  Share2,
} from 'lucide-react';
import { TerminalShareModal } from './TerminalShareModal';
import { getWsUrl } from '../utils/api';
import { getServerIPs } from '../utils/format';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface TerminalModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
}

export const TerminalModal: React.FC<TerminalModalProps> = ({ isOpen, onClose, item }) => {
  const terminalRef = useRef<HTMLDivElement>(null);
  const termInstance = useRef<Terminal | null>(null);
  const fitAddonRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  const [status, setStatus] = useState<'connecting' | 'connected' | 'disconnected'>('disconnected');
  const [isMaximized, setIsMaximized] = useState(false);
  const [copiedIP, setCopiedIP] = useState(false);
  const [shareModalOpen, setShareModalOpen] = useState(false);

  // Connect / Reconnect function using Agent passive reverse tunnel
  const connectTerminal = useCallback(() => {
    if (!item || !termInstance.current) return;

    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }

    setStatus('connecting');
    termInstance.current.reset();

    const term = termInstance.current;
    const cols = term.cols || 120;
    const rows = term.rows || 36;

    const wsUrl = getWsUrl('/ws/tty', {
      server_id: item.server.id,
      cols,
      rows,
    });

    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';
    wsRef.current = ws;

    ws.onopen = () => {
      setStatus('connected');
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    };

    ws.onmessage = (event) => {
      if (typeof event.data === 'string') {
        term.write(event.data);
      } else {
        term.write(new Uint8Array(event.data));
      }
    };

    ws.onclose = () => {
      setStatus('disconnected');
    };

    ws.onerror = () => {
      setStatus('disconnected');
    };
  }, [item]);

  // Initialize Terminal on Modal Open
  useEffect(() => {
    if (!isOpen || !item || !terminalRef.current) return;

    // Initialize xterm
    const term = new Terminal({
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

    const fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
    term.open(terminalRef.current);

    termInstance.current = term;
    fitAddonRef.current = fitAddon;

    setTimeout(() => {
      fitAddon.fit();
    }, 50);

    // Forward terminal input to WebSocket
    const onDataDisposable = term.onData((data) => {
      if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
        wsRef.current.send(data);
      }
    });

    // Handle Window Resize
    const handleResize = () => {
      if (fitAddonRef.current && termInstance.current && wsRef.current?.readyState === WebSocket.OPEN) {
        fitAddonRef.current.fit();
        wsRef.current.send(
          JSON.stringify({
            type: 'resize',
            cols: termInstance.current.cols,
            rows: termInstance.current.rows,
          })
        );
      }
    };
    window.addEventListener('resize', handleResize);

    // Auto connect via Agent reverse tunnel
    connectTerminal();

    return () => {
      window.removeEventListener('resize', handleResize);
      onDataDisposable.dispose();
      if (wsRef.current) wsRef.current.close();
      term.dispose();
      termInstance.current = null;
      fitAddonRef.current = null;
      wsRef.current = null;
    };
  }, [isOpen, item]); // eslint-disable-line react-hooks/exhaustive-deps

  // Re-fit when toggle maximize
  useEffect(() => {
    if (fitAddonRef.current && termInstance.current && wsRef.current?.readyState === WebSocket.OPEN) {
      setTimeout(() => {
        fitAddonRef.current?.fit();
        if (termInstance.current) {
          wsRef.current?.send(
            JSON.stringify({
              type: 'resize',
              cols: termInstance.current.cols,
              rows: termInstance.current.rows,
            })
          );
        }
      }, 100);
    }
  }, [isMaximized]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !item) return null;

  const ips = getServerIPs(item.server);
  const displayHost = ips.ipv4 || ips.ipv6 || item.server.host;

  const handleCopyHost = () => {
    if (!displayHost) return;
    navigator.clipboard.writeText(displayHost);
    setCopiedIP(true);
    setTimeout(() => setCopiedIP(false), 1800);
  };

  const handleClear = () => {
    termInstance.current?.clear();
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/90 flex items-center justify-center p-2 sm:p-4"
      {...backdropProps}
    >
      <div
        className={`bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg flex flex-col overflow-hidden shadow-xl dark:shadow-2xl relative ${
          isMaximized ? 'w-full h-full' : 'max-w-5xl w-full h-[85vh]'
        }`}
      >
        {/* Terminal Header */}
        <div className="bg-slate-50 dark:bg-slate-950 px-4 py-2.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between select-none">
          <div className="flex items-center space-x-3 min-w-0">
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                status === 'connected'
                  ? 'bg-emerald-500 dark:bg-emerald-400'
                  : status === 'connecting'
                  ? 'bg-amber-500 dark:bg-amber-400'
                  : 'bg-rose-500'
              }`}
            />
            <div className="flex items-center space-x-2 text-xs truncate">
              <span className="text-slate-900 dark:text-white font-semibold">{item.server.name}</span>
              <span className="text-slate-400 dark:text-slate-500">&bull;</span>
              <button
                type="button"
                onClick={handleCopyHost}
                className="inline-flex items-center space-x-1 text-slate-600 dark:text-slate-300 hover:text-sky-500 dark:hover:text-sky-400 font-mono transition cursor-pointer"
                title="点击复制主机地址"
              >
                <span>{displayHost}</span>
                {copiedIP ? (
                  <Check size={11} className="text-emerald-500 dark:text-emerald-400" />
                ) : (
                  <Copy size={11} className="text-slate-400 dark:text-slate-500" />
                )}
              </button>
            </div>

            <div className="hidden sm:inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700">
              <Radio size={10} className="text-emerald-500 dark:text-emerald-400" />
              <span>多路复用安全直连</span>
            </div>

            <span className="text-2xs text-slate-500 shrink-0">
              ({status === 'connected' ? '在线已连接' : status === 'connecting' ? '正在建立通道...' : '已断开'})
            </span>
          </div>

          <div className="flex items-center space-x-1.5 shrink-0">
            {/* Share Terminal for AI Diagnosis */}
            <button
              type="button"
              onClick={() => setShareModalOpen(true)}
              className="px-2 py-1 text-2xs font-medium text-sky-600 dark:text-sky-400 bg-sky-50 dark:bg-sky-950/60 border border-sky-200 dark:border-sky-800 rounded-md hover:bg-sky-100 dark:hover:bg-sky-900/60 transition cursor-pointer flex items-center space-x-1"
              title="生成临时免密分享链接 (可直接给 AI 排查问题)"
            >
              <Share2 size={12} />
              <span className="hidden sm:inline">分享终端 (AI)</span>
            </button>

            {/* Reconnect */}
            <button
              onClick={() => connectTerminal()}
              className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
              title="重新连接终端"
            >
              <RefreshCw size={14} className={status === 'connecting' ? 'animate-spin text-sky-500 dark:text-sky-400' : ''} />
            </button>

            {/* Clear Screen */}
            <button
              onClick={handleClear}
              className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
              title="清空当前屏幕内容"
            >
              <Trash2 size={14} />
            </button>

            {/* Maximize Toggle */}
            <button
              onClick={() => setIsMaximized(!isMaximized)}
              className="p-1.5 text-slate-400 hover:text-slate-700 dark:hover:text-white rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
              title={isMaximized ? '退出全屏' : '全屏展示'}
            >
              {isMaximized ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
            </button>

            {/* Close */}
            <button
              onClick={onClose}
              className="p-1.5 text-slate-400 hover:text-rose-500 rounded-md hover:bg-slate-200 dark:hover:bg-slate-800 transition cursor-pointer"
              title="关闭终端窗口"
            >
              <X size={15} />
            </button>
          </div>
        </div>

        {/* Terminal Canvas Container */}
        <div className="flex-1 p-2 bg-[#070b14] overflow-hidden relative">
          <div ref={terminalRef} className="w-full h-full" />
        </div>

        {/* Terminal Footer info bar */}
        <div className="bg-slate-950/90 border-t border-slate-800/80 px-3 py-1.5 flex items-center justify-between text-xs text-slate-500 select-none">
          <div className="flex items-center space-x-2">
            <span className="flex items-center space-x-1 font-mono text-slate-400">
              <span>模式:</span>
              <span className="text-emerald-400 font-semibold">单连接多路复用</span>
            </span>
            <span>&bull;</span>
            <span>Web 终端 • 免密登录</span>
          </div>
          <div className="flex items-center space-x-3 text-slate-400 font-mono text-2xs">
            <span>Ctrl+C 中断 / exit 退出</span>
          </div>
        </div>

        {/* Terminal Share Modal */}
        {shareModalOpen && (
          <TerminalShareModal
            isOpen={shareModalOpen}
            onClose={() => setShareModalOpen(false)}
            item={item}
          />
        )}
      </div>
    </div>
  );
};
