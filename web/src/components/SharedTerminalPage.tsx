import React, { useEffect, useRef, useState, useCallback, useMemo } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import {
  Terminal as TerminalIcon,
  RefreshCw,
  Trash2,
  Clock,
  Bot,
  Code2,
  Copy,
  Check,
  AlertTriangle,
  ExternalLink,
  ShieldCheck,
  X,
  HelpCircle,
} from 'lucide-react';
import { getSharedTerminalInfo } from '../utils/api';
import { TerminalShareInfoResponse } from '../types';

interface SharedTerminalPageProps {
  token: string;
}

export const SharedTerminalPage: React.FC<SharedTerminalPageProps> = ({ token }) => {
  const terminalRef = useRef<HTMLDivElement>(null);
  const termInstance = useRef<Terminal | null>(null);
  const fitAddonRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  const [shareInfo, setShareInfo] = useState<TerminalShareInfoResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [status, setStatus] = useState<'connecting' | 'connected' | 'disconnected'>('disconnected');
  const [remainingSeconds, setRemainingSeconds] = useState<number>(0);
  const [showAiModal, setShowAiModal] = useState(false);
  const [copiedCurl, setCopiedCurl] = useState(false);
  const [copiedAiPrompt, setCopiedAiPrompt] = useState(false);

  // 1. Fetch token validity and metadata on load
  const loadShareInfo = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const info = await getSharedTerminalInfo(token);
      setShareInfo(info);
      setRemainingSeconds(info.remaining_seconds);
    } catch (err: any) {
      setError(err.message || '临时终端分享链接无效或已过期');
    } finally {
      setLoading(false);
    }
  }, [token]);

  useEffect(() => {
    loadShareInfo();
  }, [loadShareInfo]);

  // 2. Countdown timer ticker
  useEffect(() => {
    if (remainingSeconds <= 0) return;
    const interval = setInterval(() => {
      setRemainingSeconds((prev) => {
        if (prev <= 1) {
          clearInterval(interval);
          setStatus('disconnected');
          setError('临时授权时间已截止，该终端会话已自动终止。');
          return 0;
        }
        return prev - 1;
      });
    }, 1000);
    return () => clearInterval(interval);
  }, [remainingSeconds]);

  const formattedRemaining = useMemo(() => {
    if (remainingSeconds <= 0) return '已到期';
    const hours = Math.floor(remainingSeconds / 3600);
    const minutes = Math.floor((remainingSeconds % 3600) / 60);
    const seconds = remainingSeconds % 60;
    if (hours > 0) {
      return `${hours}小时 ${minutes}分 ${seconds}秒`;
    }
    return `${minutes}分 ${seconds}秒`;
  }, [remainingSeconds]);

  // 3. Connect / Reconnect function over WebSocket
  const connectTerminal = useCallback(() => {
    if (!token || !termInstance.current || remainingSeconds <= 0) return;

    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }

    setStatus('connecting');
    termInstance.current.reset();

    const term = termInstance.current;
    const cols = term.cols || 120;
    const rows = term.rows || 36;

    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/ws/terminal/share/${encodeURIComponent(token)}?cols=${cols}&rows=${rows}`;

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
  }, [token, remainingSeconds]);

  // 4. Initialize Terminal once shareInfo is loaded
  useEffect(() => {
    if (!shareInfo || !terminalRef.current) return;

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

    const onDataDisposable = term.onData((data) => {
      if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
        wsRef.current.send(data);
      }
    });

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
  }, [shareInfo, connectTerminal]);

  const handleClear = () => {
    if (termInstance.current) {
      termInstance.current.clear();
    }
  };

  // cURL & AI Prompt snippets
  const origin = window.location.origin;
  const apiExecUrl = `${origin}/api/v1/terminal/share/${encodeURIComponent(token)}/exec`;
  const curlSnippet = `curl -s -X POST "${apiExecUrl}" \\
  -H "Content-Type: application/json" \\
  -d '{"command": "uname -a && ip a"}'`;

  const aiPromptSnippet = `【VPS 临时终端排查授权】
- 目标主机: ${shareInfo?.server_name || 'VPS'}
- 有效期截止: ${shareInfo?.expires_at ? new Date(shareInfo.expires_at).toLocaleString() : '见网页'}
- 网页终端: ${window.location.href}

【AI 命令行执行接口】
- API 地址: ${apiExecUrl}
- 请求方式: POST
- Header: Content-Type: application/json
- 请求体: {"command": "你的 Linux 诊断命令"}

cURL 示例:
curl -s -X POST "${apiExecUrl}" -H "Content-Type: application/json" -d '{"command": "uname -a && ip a"}'

响应格式:
{"output": "命令标准输出及错误", "exit_code": 0, "duration_ms": 128}`;

  const copyToClipboard = (text: string, setter: (val: boolean) => void) => {
    navigator.clipboard.writeText(text);
    setter(true);
    setTimeout(() => setter(false), 2000);
  };

  // Error view
  if (!loading && error) {
    return (
      <div className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-4">
        <div className="max-w-md w-full p-6 rounded-2xl bg-slate-900 border border-slate-800 shadow-2xl text-center space-y-4">
          <div className="w-12 h-12 rounded-full bg-rose-950/60 border border-rose-800/80 text-rose-500 mx-auto flex items-center justify-center">
            <AlertTriangle size={24} />
          </div>
          <div>
            <h2 className="text-base font-bold text-white">终端分享链接已失效</h2>
            <p className="text-xs text-slate-400 mt-2 leading-relaxed">
              {error}
            </p>
          </div>
          <div className="pt-2">
            <button
              onClick={() => (window.location.href = '/')}
              className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 transition cursor-pointer"
            >
              返回控制台首页
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="h-screen w-screen bg-[#070b14] text-slate-200 flex flex-col overflow-hidden font-sans select-none">
      {/* Top Navigation Bar */}
      <header className="h-11 bg-slate-950 border-b border-slate-800/80 px-3 sm:px-4 flex items-center justify-between shrink-0">
        {/* Left: Server Name & Diagnostic Badge */}
        <div className="flex items-center space-x-3 min-w-0">
          <div className="flex items-center space-x-2">
            <div className="w-6 h-6 rounded-md bg-sky-500/10 border border-sky-500/30 flex items-center justify-center text-sky-400">
              <TerminalIcon size={13} />
            </div>
            <span className="font-bold text-xs sm:text-sm text-white truncate max-w-[160px] sm:max-w-[260px]">
              {shareInfo?.server_name || '连接中...'}
            </span>
          </div>

          <span className="hidden sm:inline-flex items-center space-x-1 px-2 py-0.5 rounded-full text-2xs font-medium bg-sky-950/60 text-sky-300 border border-sky-800/60">
            <Bot size={10} />
            <span>临时排查终端</span>
          </span>

          {/* Connection Status Dot */}
          <div className="flex items-center space-x-1.5 text-2xs">
            <span
              className={`w-2 h-2 rounded-full ${
                status === 'connected'
                  ? 'bg-emerald-400 shadow-sm shadow-emerald-500/50'
                  : status === 'connecting'
                  ? 'bg-amber-400 animate-pulse'
                  : 'bg-rose-500'
              }`}
            />
            <span className="text-slate-400 hidden md:inline">
              {status === 'connected' ? '在线已连接' : status === 'connecting' ? '正在建立通道...' : '已断开'}
            </span>
          </div>
        </div>

        {/* Center: Countdown Timer */}
        <div className="flex items-center space-x-1.5 text-2xs sm:text-xs font-mono font-medium px-2.5 py-1 rounded-md bg-slate-900 border border-slate-800 text-slate-300">
          <Clock size={12} className={remainingSeconds < 300 ? 'text-rose-400 animate-pulse' : 'text-amber-400'} />
          <span className="text-slate-400 hidden sm:inline">剩余有效时间:</span>
          <span className={remainingSeconds < 300 ? 'text-rose-400 font-bold' : 'text-amber-300'}>
            {formattedRemaining}
          </span>
        </div>

        {/* Right: Actions */}
        <div className="flex items-center space-x-1 sm:space-x-2">
          {/* AI Guide Button */}
          <button
            type="button"
            onClick={() => setShowAiModal(true)}
            className="inline-flex items-center space-x-1 px-2.5 py-1 rounded-md bg-indigo-950/80 border border-indigo-700/60 text-indigo-300 hover:bg-indigo-900 text-2xs sm:text-xs font-medium transition cursor-pointer"
          >
            <Bot size={12} />
            <span>AI 接口说明</span>
          </button>

          {/* Reconnect */}
          <button
            type="button"
            onClick={connectTerminal}
            className="p-1.5 text-slate-400 hover:text-white rounded-md hover:bg-slate-800 transition cursor-pointer"
            title="重新连接终端"
          >
            <RefreshCw size={13} className={status === 'connecting' ? 'animate-spin text-sky-400' : ''} />
          </button>

          {/* Clear */}
          <button
            type="button"
            onClick={handleClear}
            className="p-1.5 text-slate-400 hover:text-white rounded-md hover:bg-slate-800 transition cursor-pointer"
            title="清屏"
          >
            <Trash2 size={13} />
          </button>
        </div>
      </header>

      {/* Terminal Viewport Container */}
      <main className="flex-1 w-full h-[calc(100vh-2.75rem)] relative overflow-hidden bg-[#070b14] p-1 sm:p-2">
        <div ref={terminalRef} className="w-full h-full select-text" />
      </main>

      {/* AI Help & cURL Modal */}
      {showAiModal && (
        <div className="fixed inset-0 z-50 bg-black/70 backdrop-blur-xs flex items-center justify-center p-3 sm:p-4">
          <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-xl w-full p-5 space-y-4 shadow-2xl animate-in fade-in zoom-in-95 duration-150">
            <div className="flex items-center justify-between border-b border-slate-800 pb-3">
              <div className="flex items-center space-x-2">
                <Bot size={16} className="text-sky-400" />
                <h3 className="font-bold text-sm text-white">AI 诊断接口调用说明</h3>
              </div>
              <button
                onClick={() => setShowAiModal(false)}
                className="text-slate-400 hover:text-white p-1 rounded-md hover:bg-slate-800 transition cursor-pointer"
              >
                <X size={15} />
              </button>
            </div>

            <div className="space-y-3 text-xs text-slate-300">
              <p className="leading-relaxed text-slate-400">
                本临时终端除了支持在当前网页上直接敲击命令行交互外，还向 AI Agent 开放了免认证的 HTTP POST 接口。AI 可直接发送诊断命令排查网络、路由与系统状态：
              </p>

              {/* cURL Snippet */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between font-mono text-2xs text-slate-400">
                  <span className="flex items-center gap-1 font-semibold text-slate-200">
                    <Code2 size={12} className="text-sky-400" />
                    <span>cURL 执行命令示例:</span>
                  </span>
                  <button
                    onClick={() => copyToClipboard(curlSnippet, setCopiedCurl)}
                    className="text-sky-400 hover:underline flex items-center gap-1 cursor-pointer"
                  >
                    {copiedCurl ? <Check size={11} /> : <Copy size={11} />}
                    <span>{copiedCurl ? '已复制' : '复制命令'}</span>
                  </button>
                </div>
                <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-2xs text-sky-200 whitespace-pre-wrap overflow-x-auto select-all">
                  {curlSnippet}
                </pre>
              </div>

              {/* AI Prompt Snippet */}
              <div className="space-y-1.5 pt-1">
                <div className="flex items-center justify-between font-mono text-2xs text-slate-400">
                  <span className="flex items-center gap-1 font-semibold text-slate-200">
                    <Bot size={12} className="text-indigo-400" />
                    <span>完整 AI 提示词 (可直接发给 AI):</span>
                  </span>
                  <button
                    onClick={() => copyToClipboard(aiPromptSnippet, setCopiedAiPrompt)}
                    className="text-indigo-400 hover:underline flex items-center gap-1 cursor-pointer"
                  >
                    {copiedAiPrompt ? <Check size={11} /> : <Copy size={11} />}
                    <span>{copiedAiPrompt ? '已复制' : '一键复制'}</span>
                  </button>
                </div>
                <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-2xs text-slate-300 max-h-36 whitespace-pre-wrap overflow-y-auto select-all">
                  {aiPromptSnippet}
                </pre>
              </div>
            </div>

            <div className="pt-2 flex justify-end">
              <button
                type="button"
                onClick={() => setShowAiModal(false)}
                className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white font-medium transition cursor-pointer"
              >
                我知道了
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
