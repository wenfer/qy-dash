import React, { useState, useEffect, useCallback } from 'react';
import {
  X,
  RotateCw,
  Activity,
  CheckCircle2,
  XCircle,
  AlertTriangle,
  Zap,
  Globe,
  Radio,
  FileText,
  Settings,
  Copy,
  Check,
  Server as ServerIcon,
  Laptop,
  ArrowRight,
  ShieldCheck,
  Loader2,
} from 'lucide-react';
import { ServerWithStats, XrayProbeResult, BrowserProbeResult } from '../types';
import { probeXrayNode, probeBrowserToNode } from '../utils/api';
import { getAvailableTargets, HostTarget } from './PortCheckModal';

interface XrayProbeModalProps {
  isOpen: boolean;
  onClose: () => void;
  serverItem: ServerWithStats | null;
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'deploy' | 'agent' | 'system') => void;
  onManageXrayConfig?: (item: ServerWithStats) => void;
  onCheckPortConnectivity?: (item: ServerWithStats) => void;
}

export const XrayProbeModal: React.FC<XrayProbeModalProps> = ({
  isOpen,
  onClose,
  serverItem,
  onOpenLogs,
  onManageXrayConfig,
  onCheckPortConnectivity,
}) => {
  const [serverProbeLoading, setServerProbeLoading] = useState(false);
  const [serverProbeResult, setServerProbeResult] = useState<XrayProbeResult | null>(null);
  const [serverProbeError, setServerProbeError] = useState<string | null>(null);

  const [browserProbeLoading, setBrowserProbeLoading] = useState(false);
  const [browserProbeResult, setBrowserProbeResult] = useState<BrowserProbeResult | null>(null);

  const [targets, setTargets] = useState<HostTarget[]>([]);
  const [selectedTargetHost, setSelectedTargetHost] = useState<string>('');
  const [copiedReport, setCopiedReport] = useState(false);

  // Initialize targets and default target host
  useEffect(() => {
    if (isOpen && serverItem) {
      const avail = getAvailableTargets(serverItem);
      setTargets(avail);
      // Prefer domain if present, else ipv4, else first available
      const domainTarget = avail.find((t) => t.type === 'domain');
      const v4Target = avail.find((t) => t.type === 'ipv4');
      const def = domainTarget?.host || v4Target?.host || avail[0]?.host || serverItem.server.host;
      setSelectedTargetHost(def);
    } else {
      setServerProbeResult(null);
      setServerProbeError(null);
      setBrowserProbeResult(null);
    }
  }, [isOpen, serverItem]);

  // Run server-side probe
  const runServerProbe = useCallback(async () => {
    if (!serverItem) return;
    setServerProbeLoading(true);
    setServerProbeError(null);
    try {
      const res = await probeXrayNode(serverItem.server.id);
      setServerProbeResult(res);
    } catch (err: any) {
      setServerProbeError(err.message || '服务端拨测失败');
      setServerProbeResult(null);
    } finally {
      setServerProbeLoading(false);
    }
  }, [serverItem]);

  // Run browser-side probe
  const runBrowserProbe = useCallback(
    async (hostToTest?: string) => {
      if (!serverItem || !serverItem.node) return;
      const host = hostToTest || selectedTargetHost || serverItem.server.host;
      const port = serverItem.node.listen_port;
      setBrowserProbeLoading(true);
      try {
        const res = await probeBrowserToNode(host, port, 3500);
        setBrowserProbeResult(res);
      } catch (err: any) {
        setBrowserProbeResult({
          status: 'error',
          latency_ms: 0,
          target_host: host,
          target_port: port,
          diagnosis: `浏览器发起请求异常: ${err.message || '未知错误'}`,
          tested_at: new Date().toISOString(),
        });
      } finally {
        setBrowserProbeLoading(false);
      }
    },
    [serverItem, selectedTargetHost]
  );

  // Trigger both on open or target change
  const runAllProbes = useCallback(() => {
    runServerProbe();
    runBrowserProbe();
  }, [runServerProbe, runBrowserProbe]);

  // Auto-run when modal opens
  useEffect(() => {
    if (isOpen && serverItem?.node) {
      runAllProbes();
    }
  }, [isOpen, serverItem?.server.id]);

  if (!isOpen || !serverItem) return null;

  const node = serverItem.node;
  const listenPort = node?.listen_port || 0;

  // Synthesize diagnosis
  const getSynthesisAnalysis = () => {
    if (serverProbeLoading || browserProbeLoading) {
      return {
        type: 'loading',
        title: '双维测活进行中...',
        desc: '正在同时执行服务端端到端代理隧道抓取与浏览器本地直连 RTT 测量，请稍候...',
      };
    }

    const serverOk = serverProbeResult?.success;
    const browserOk = browserProbeResult?.status === 'reachable';

    if (serverOk && browserOk) {
      return {
        type: 'healthy',
        title: '双向通信状态优良 (双维度验证通过)',
        desc: '目标 VPS 的 Xray 代理内核成功抓取外网测试页 (HTTP 204)，且您当前的本地网络直连节点端口往返通畅无阻断。该节点已具备高可靠可用性。',
      };
    }

    if (serverOk && !browserOk) {
      return {
        type: 'local_blocked',
        title: '本地网络直连受阻 (服务端内核正常)',
        desc: `服务端拨测成功证明 Xray 核心运行正常且可正常代理；但您当前本地网络直连端口超时（RTT > 3500ms），表明您当前网络或运营商对 IP/端口进行了拦截。建议：更换监听端口、更换公网 IP，或开启 CDN 域名回源。`,
      };
    }

    if (!serverOk && browserOk) {
      return {
        type: 'core_error',
        title: '代理内核服务异常 (本地端口已通达)',
        desc: '本地网络能够与端口建立握手连接，但服务端拨测无法抓取外网数据。表明 Xray 客户端协议参数（如 UUID/ShortID/Key）未匹配，或 VPS 本身无法访问外网。建议查看 Xray 运行日志与配置。',
      };
    }

    return {
      type: 'all_failed',
      title: '节点服务异常或端口阻断',
      desc: '服务端拨测与本地直连测试均失败。请检查 Xray 服务是否处于运行状态、云厂商安全组/防火墙是否放行了该端口，或尝试重启 Xray 服务。',
    };
  };

  const synthesis = getSynthesisAnalysis();

  const handleCopyReport = () => {
    const lines = [
      `【QY-Xray 节点连通性测活报告】`,
      `服务器: ${serverItem.server.name} (${serverItem.server.host})`,
      `端口: :${listenPort} (VLESS-Reality)`,
      `测试时间: ${new Date().toLocaleString()}`,
      `---------------------------------`,
      `[维度 1] 服务端端到端代理隧道拨测:`,
      `  - 状态: ${serverProbeResult?.success ? 'PASS (可用)' : 'FAIL (失败)'}`,
      `  - Reality 握手时延: ${serverProbeResult?.handshake_ms ? `${serverProbeResult.handshake_ms.toFixed(1)} ms` : '--'}`,
      `  - 代理全链路时延: ${serverProbeResult?.latency_ms ? `${serverProbeResult.latency_ms.toFixed(1)} ms` : '--'}`,
      `  - 目标状态码: ${serverProbeResult?.http_status ? `HTTP ${serverProbeResult.http_status}` : '--'}`,
      `  - 诊断: ${serverProbeResult?.diagnosis || serverProbeError || '无'}`,
      `---------------------------------`,
      `[维度 2] 浏览器本地直连 RTT 探测:`,
      `  - 测试目标: ${selectedTargetHost}:${listenPort}`,
      `  - 状态: ${browserProbeResult?.status === 'reachable' ? '直连畅通' : '超时阻断'}`,
      `  - 本地往返延时: ${browserProbeResult?.latency_ms ? `${browserProbeResult.latency_ms} ms` : '--'}`,
      `  - 诊断: ${browserProbeResult?.diagnosis || '无'}`,
      `---------------------------------`,
      `[综合研判] ${synthesis.title}`,
      `  ${synthesis.desc}`,
    ];
    navigator.clipboard.writeText(lines.join('\n'));
    setCopiedReport(true);
    setTimeout(() => setCopiedReport(false), 2000);
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full flex flex-col shadow-lg relative overflow-hidden animate-in fade-in zoom-in-95 duration-150 max-h-[92vh]">
        {/* Header */}
        <div className="p-5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between bg-slate-50/70 dark:bg-slate-950/40">
          <div className="flex items-center space-x-3">
            <Zap size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div>
              <div className="flex items-center space-x-2">
                <h3 className="text-base font-bold text-slate-900 dark:text-white tracking-tight">
                  Xray 节点双维连通性测活
                </h3>
                <span className="text-[11px] font-mono px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-sky-600 dark:text-sky-400 border border-slate-200 dark:border-slate-700">
                  :{listenPort}
                </span>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                {serverItem.server.name}
              </p>
            </div>
          </div>

          <div className="flex items-center space-x-2">
            <button
              onClick={runAllProbes}
              disabled={serverProbeLoading || browserProbeLoading}
              className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-50 shadow-sm"
              title="重新发起双维测活"
            >
              <RotateCw
                size={13}
                className={serverProbeLoading || browserProbeLoading ? 'animate-spin text-sky-500 dark:text-sky-400' : ''}
              />
              <span>重新测活</span>
            </button>
            <button
              onClick={onClose}
              className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* Target Selector & Info Strip */}
        <div className="px-5 py-3 border-b border-slate-200 dark:border-slate-800/80 bg-slate-50/70 dark:bg-slate-950/20 flex flex-wrap items-center justify-between gap-3 text-xs">
          <div className="flex items-center space-x-2 min-w-0">
            <span className="text-slate-600 dark:text-slate-400 font-semibold shrink-0">本地探测目标:</span>
            {targets.length > 1 ? (
              <div className="flex items-center space-x-1 overflow-x-auto py-0.5">
                {targets.map((t) => (
                  <button
                    key={t.id}
                    onClick={() => {
                      setSelectedTargetHost(t.host);
                      runBrowserProbe(t.host);
                    }}
                    className={`px-2.5 py-1 rounded text-xs font-mono transition cursor-pointer border shadow-xs ${
                      selectedTargetHost === t.host
                        ? 'bg-sky-50 dark:bg-sky-500/10 text-sky-700 dark:text-sky-400 border-sky-300 dark:border-sky-500/30 font-semibold'
                        : 'bg-white dark:bg-slate-800/80 text-slate-700 dark:text-slate-400 border-slate-200 dark:border-slate-700/60 hover:text-slate-900 dark:hover:text-slate-200'
                    }`}
                  >
                    <span>{t.label}: </span>
                    <span className="font-semibold">{t.host}</span>
                  </button>
                ))}
              </div>
            ) : (
              <span className="font-mono text-slate-800 dark:text-slate-200 bg-white dark:bg-slate-800 px-2 py-0.5 rounded border border-slate-200 dark:border-slate-700 font-semibold shadow-xs">
                {selectedTargetHost}:{listenPort}
              </span>
            )}
          </div>

          <div className="flex items-center space-x-2 shrink-0">
            <span className="text-[11px] text-slate-500 dark:text-slate-400 font-medium">
              协议: VLESS-Reality
            </span>
          </div>
        </div>

        {/* Modal Scroll Content */}
        <div className="p-5 overflow-y-auto space-y-5 flex-1">
          {/* Dual Dimension Cards Grid */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {/* Dimension 1: Server E2E Proxy Tunnel */}
            <div className="bg-slate-50/70 dark:bg-slate-950/70 border border-slate-200 dark:border-slate-800 rounded-lg p-4 flex flex-col justify-between shadow-xs">
              <div>
                <div className="flex items-center justify-between mb-3">
                  <div className="flex items-center space-x-2">
                    <ServerIcon size={15} className="text-sky-500" />
                    <span className="text-xs font-bold text-slate-900 dark:text-slate-200">
                      服务端端到端代理拨测
                    </span>
                  </div>
                  {serverProbeLoading ? (
                    <span className="inline-flex items-center space-x-1 text-[11px] text-slate-500 dark:text-slate-400 font-medium">
                      <Loader2 size={12} className="animate-spin text-sky-500" />
                      <span>抓取测试中...</span>
                    </span>
                  ) : serverProbeResult?.success ? (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded text-[11px] font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <CheckCircle2 size={12} className="text-emerald-500" />
                      <span>代理完全可用</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded text-[11px] font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <XCircle size={12} className="text-rose-500" />
                      <span>代理拨测失败</span>
                    </span>
                  )}
                </div>

                <p className="text-[11px] text-slate-600 dark:text-slate-400 mb-3">
                  模拟客户端向 Xray 建立 Reality TLS 握手及 VLESS 隧道，抓取 Cloudflare 204 测试页。
                </p>

                {/* Metrics */}
                <div className="grid grid-cols-2 gap-2 mb-3">
                  <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 rounded-lg p-2.5 shadow-xs">
                    <div className="text-[10px] font-semibold text-slate-600 dark:text-slate-400">Reality TLS 握手</div>
                    <div className="text-sm font-bold font-mono text-slate-900 dark:text-slate-200 mt-0.5">
                      {serverProbeLoading ? (
                        '--'
                      ) : serverProbeResult?.handshake_ms ? (
                        <span className="text-sky-600 dark:text-sky-400">
                          {serverProbeResult.handshake_ms.toFixed(1)} ms
                        </span>
                      ) : (
                        '--'
                      )}
                    </div>
                  </div>

                  <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 rounded-lg p-2.5 shadow-xs">
                    <div className="text-[10px] font-semibold text-slate-600 dark:text-slate-400">全链路代理往返</div>
                    <div className="text-sm font-bold font-mono text-slate-900 dark:text-slate-200 mt-0.5">
                      {serverProbeLoading ? (
                        '--'
                      ) : serverProbeResult?.latency_ms ? (
                        <span
                          className={
                            serverProbeResult.latency_ms < 300
                              ? 'text-emerald-600 dark:text-emerald-400'
                              : serverProbeResult.latency_ms < 800
                              ? 'text-amber-600 dark:text-amber-400'
                              : 'text-rose-600 dark:text-rose-400'
                          }
                        >
                          {serverProbeResult.latency_ms.toFixed(1)} ms
                        </span>
                      ) : (
                        '--'
                      )}
                    </div>
                  </div>
                </div>

                {serverProbeResult?.http_status && (
                  <div className="text-[11px] text-slate-600 dark:text-slate-400 flex items-center justify-between px-2.5 py-1.5 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 mb-3 shadow-xs">
                    <span>目标 HTTP 响应码:</span>
                    <span className="font-mono text-emerald-600 dark:text-emerald-400 font-bold">
                      HTTP {serverProbeResult.http_status} No Content
                    </span>
                  </div>
                )}
              </div>

              {/* Server Diagnosis Detail */}
              <div className="p-3 rounded-lg text-xs leading-relaxed border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-300 shadow-xs">
                <div className="font-semibold text-slate-900 dark:text-slate-200 text-[11px] mb-1">服务端拨测分析:</div>
                <div className="text-[11px] text-slate-600 dark:text-slate-400">
                  {serverProbeLoading
                    ? '正在发起 Reality TLS 握手与外网 HTTP 204 数据包...'
                    : serverProbeResult?.diagnosis || serverProbeError || '暂无诊断数据'}
                </div>
              </div>
            </div>

            {/* Dimension 2: Browser Local Direct Connect */}
            <div className="bg-slate-50/70 dark:bg-slate-950/70 border border-slate-200 dark:border-slate-800 rounded-lg p-4 flex flex-col justify-between shadow-xs">
              <div>
                <div className="flex items-center justify-between mb-3">
                  <div className="flex items-center space-x-2">
                    <Laptop size={15} className="text-sky-500" />
                    <span className="text-xs font-bold text-slate-900 dark:text-slate-200">
                      浏览器本地直连 RTT
                    </span>
                  </div>
                  {browserProbeLoading ? (
                    <span className="inline-flex items-center space-x-1 text-[11px] text-slate-500 dark:text-slate-400 font-medium">
                      <Loader2 size={12} className="animate-spin text-sky-500" />
                      <span>本地探测中...</span>
                    </span>
                  ) : browserProbeResult?.status === 'reachable' ? (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded text-[11px] font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <CheckCircle2 size={12} className="text-emerald-500" />
                      <span>本地直连通达</span>
                    </span>
                  ) : browserProbeResult?.status === 'timeout' ? (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded text-[11px] font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <XCircle size={12} className="text-rose-500" />
                      <span>连接超时</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded text-[11px] font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <AlertTriangle size={12} className="text-slate-500" />
                      <span>未就绪</span>
                    </span>
                  )}
                </div>

                <p className="text-[11px] text-slate-600 dark:text-slate-400 mb-3">
                  通过您当前浏览器所在网络直接发起 TLS 握手探测，测量客户端到该 VPS 的实际 RTT。
                </p>

                {/* Metrics */}
                <div className="grid grid-cols-2 gap-2 mb-3">
                  <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 rounded-lg p-2.5 shadow-xs">
                    <div className="text-[10px] font-semibold text-slate-600 dark:text-slate-400">本地到 VPS RTT</div>
                    <div className="text-sm font-bold font-mono text-slate-900 dark:text-slate-200 mt-0.5">
                      {browserProbeLoading ? (
                        '--'
                      ) : browserProbeResult?.status === 'reachable' ? (
                        <span
                          className={
                            browserProbeResult.latency_ms < 100
                              ? 'text-emerald-600 dark:text-emerald-400'
                              : browserProbeResult.latency_ms < 250
                              ? 'text-sky-600 dark:text-sky-400'
                              : 'text-amber-600 dark:text-amber-400'
                          }
                        >
                          {browserProbeResult.latency_ms} ms
                        </span>
                      ) : browserProbeResult?.status === 'timeout' ? (
                        <span className="text-rose-600 dark:text-rose-400">&gt; 3500 ms</span>
                      ) : (
                        '--'
                      )}
                    </div>
                  </div>

                  <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 rounded-lg p-2.5 shadow-xs">
                    <div className="text-[10px] font-semibold text-slate-600 dark:text-slate-400">网络连通状态</div>
                    <div className="text-sm font-bold font-mono mt-0.5 truncate">
                      {browserProbeLoading ? (
                        '--'
                      ) : browserProbeResult?.status === 'reachable' ? (
                        <span className="text-emerald-600 dark:text-emerald-400 font-bold">握手正常</span>
                      ) : (
                        <span className="text-rose-600 dark:text-rose-400 font-bold">无响应 / 阻断</span>
                      )}
                    </div>
                  </div>
                </div>

                <div className="text-[11px] text-slate-600 dark:text-slate-400 flex items-center justify-between px-2.5 py-1.5 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 mb-3 truncate shadow-xs">
                  <span>探测端点:</span>
                  <span className="font-mono text-slate-800 dark:text-slate-300 font-semibold truncate" title={`${selectedTargetHost}:${listenPort}`}>
                    {selectedTargetHost}:{listenPort}
                  </span>
                </div>
              </div>

              {/* Browser Diagnosis Detail */}
              <div className="p-3 rounded-lg text-xs leading-relaxed border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-300 shadow-xs">
                <div className="font-semibold text-slate-900 dark:text-slate-200 text-[11px] mb-1">本地直连分析:</div>
                <div className="text-[11px] text-slate-600 dark:text-slate-400">
                  {browserProbeLoading
                    ? '正在从本地网络向目标端口建立 TLS 探针...'
                    : browserProbeResult?.diagnosis || '暂无诊断数据'}
                </div>
              </div>
            </div>
          </div>

          {/* Comprehensive Synthesis Assessment Card */}
          <div className="p-4 rounded-lg border border-slate-800 bg-slate-950/70 flex items-start space-x-3">
            <div className="mt-0.5 shrink-0">
              {synthesis.type === 'healthy' ? (
                <ShieldCheck size={18} className="text-emerald-400" />
              ) : synthesis.type === 'local_blocked' ? (
                <AlertTriangle size={18} className="text-amber-400" />
              ) : synthesis.type === 'loading' ? (
                <Loader2 size={18} className="animate-spin text-sky-400" />
              ) : (
                <XCircle size={18} className="text-rose-400" />
              )}
            </div>
            <div className="min-w-0 flex-1">
              <h4 className="text-sm font-semibold text-white">
                {synthesis.title}
              </h4>
              <p className="text-xs text-slate-400 leading-relaxed mt-1">
                {synthesis.desc}
              </p>
            </div>
          </div>
        </div>

        {/* Footer Actions */}
        <div className="p-4 border-t border-slate-800/80 bg-slate-950/50 flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-center space-x-2">
            <button
              onClick={handleCopyReport}
              className="px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-200 transition flex items-center space-x-1.5 cursor-pointer"
            >
              {copiedReport ? (
                <>
                  <Check size={13} className="text-emerald-400" />
                  <span className="text-emerald-400">报告已复制</span>
                </>
              ) : (
                <>
                  <Copy size={13} />
                  <span>复制测试报告</span>
                </>
              )}
            </button>

            {onOpenLogs && (
              <button
                onClick={() => {
                  onClose();
                  onOpenLogs(serverItem, 'xray');
                }}
                className="px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-300 transition flex items-center space-x-1.5 cursor-pointer"
              >
                <FileText size={13} className="text-sky-400" />
                <span>服务日志</span>
              </button>
            )}

            {onCheckPortConnectivity && (
              <button
                onClick={() => {
                  onClose();
                  onCheckPortConnectivity(serverItem);
                }}
                className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
              >
                <Activity size={13} />
                <span>TCPing 端口检查</span>
              </button>
            )}

            {onManageXrayConfig && (
              <button
                onClick={() => {
                  onClose();
                  onManageXrayConfig(serverItem);
                }}
                className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
              >
                <Settings size={13} />
                <span>查看配置</span>
              </button>
            )}
          </div>

          <button
            onClick={onClose}
            className="px-4 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-sm"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
