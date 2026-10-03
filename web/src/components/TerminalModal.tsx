import React, { useEffect, useRef, useState } from 'react';
import { ServerWithStats } from '../types';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { X, Maximize2, Minimize2, RefreshCw, Trash2 } from 'lucide-react';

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

  const [status, setStatus] = useState<'connecting' | 'connected' | 'disconnected'>('connecting');
  const [isMaximized, setIsMaximized] = useState(false);

  useEffect(() => {
    if (!isOpen || !item || !terminalRef.current) return;

    setStatus('connecting');

    // 1. Initialize xterm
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

    // 2. Connect WebSocket
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const cols = term.cols || 120;
    const rows = term.rows || 36;
    const wsUrl = `${protocol}//${window.location.host}/ws/tty?server_id=${item.server.id}&cols=${cols}&rows=${rows}`;

    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';
    wsRef.current = ws;

    ws.onopen = () => {
      setStatus('connected');
      // Send initial size
      ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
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

    // Forward terminal input to WebSocket
    const onDataDisposable = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(data);
      }
    });

    // Handle Window Resize
    const handleResize = () => {
      if (fitAddonRef.current && termInstance.current && ws.readyState === WebSocket.OPEN) {
        fitAddonRef.current.fit();
        ws.send(
          JSON.stringify({
            type: 'resize',
            cols: termInstance.current.cols,
            rows: termInstance.current.rows,
          })
        );
      }
    };

    window.addEventListener('resize', handleResize);

    return () => {
      window.removeEventListener('resize', handleResize);
      onDataDisposable.dispose();
      ws.close();
      term.dispose();
      termInstance.current = null;
      fitAddonRef.current = null;
      wsRef.current = null;
    };
  }, [isOpen, item]);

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

  if (!isOpen || !item) return null;

  const handleReconnect = () => {
    if (wsRef.current) wsRef.current.close();
    setStatus('connecting');
    if (termInstance.current) termInstance.current.reset();

    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const cols = termInstance.current?.cols || 120;
    const rows = termInstance.current?.rows || 36;
    const wsUrl = `${protocol}//${window.location.host}/ws/tty?server_id=${item.server.id}&cols=${cols}&rows=${rows}`;

    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';
    wsRef.current = ws;

    ws.onopen = () => {
      setStatus('connected');
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    };

    ws.onmessage = (event) => {
      if (typeof event.data === 'string') {
        termInstance.current?.write(event.data);
      } else {
        termInstance.current?.write(new Uint8Array(event.data));
      }
    };

    ws.onclose = () => setStatus('disconnected');
    ws.onerror = () => setStatus('disconnected');
  };

  const handleClear = () => {
    termInstance.current?.clear();
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/80 backdrop-blur-sm flex items-center justify-center p-2 sm:p-4">
      <div
        className={`bg-slate-900 border border-slate-800 rounded-xl shadow-2xl flex flex-col transition-all duration-200 overflow-hidden ${
          isMaximized ? 'w-full h-full' : 'max-w-5xl w-full h-[85vh]'
        }`}
      >
        {/* Terminal Header */}
        <div className="bg-slate-950 px-4 py-2.5 border-b border-slate-800 flex items-center justify-between select-none">
          <div className="flex items-center space-x-3">
            <span
              className={`w-2 h-2 rounded-full ${
                status === 'connected'
                  ? 'bg-emerald-400 animate-pulse'
                  : status === 'connecting'
                  ? 'bg-amber-400 animate-bounce'
                  : 'bg-rose-500'
              }`}
            />
            <div className="flex items-center space-x-2 text-xs font-mono">
              <span className="text-white font-bold">{item.server.name}</span>
              <span className="text-slate-500">&bull;</span>
              <span className="text-slate-400">
                {item.server.ssh_user}@{item.server.host}:{item.server.ssh_port}
              </span>
            </div>
            <span className="text-[10px] text-slate-500 font-mono">
              ({status === 'connected' ? '在线已连接' : status === 'connecting' ? '正在连接' : '已断开'})
            </span>
          </div>

          <div className="flex items-center space-x-2">
            <button
              onClick={handleReconnect}
              className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
              title="重新连接"
            >
              <RefreshCw size={13} />
            </button>
            <button
              onClick={handleClear}
              className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
              title="清空终端屏幕"
            >
              <Trash2 size={13} />
            </button>
            <button
              onClick={() => setIsMaximized(!isMaximized)}
              className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
              title={isMaximized ? '还原窗口' : '最大化窗口'}
            >
              {isMaximized ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
            </button>
            <button
              onClick={onClose}
              className="p-1.5 text-slate-400 hover:text-white rounded hover:bg-slate-800 transition"
              title="关闭终端 (Esc)"
            >
              <X size={15} />
            </button>
          </div>
        </div>

        {/* Terminal Container */}
        <div className="flex-1 bg-[#070b14] p-2 overflow-hidden relative">
          <div ref={terminalRef} className="w-full h-full" />
        </div>
      </div>
    </div>
  );
};
