import React, { useState, useEffect, useCallback } from 'react';
import {
  X,
  RotateCw,
  CheckCircle2,
  XCircle,
  AlertTriangle,
  Zap,
  Copy,
  Check,
  Server as ServerIcon,
  Laptop,
  ShieldCheck,
  Loader2,
} from 'lucide-react';
import { ServerWithStats, XrayProbeResult, BrowserProbeResult, BrowserExitInfo } from '../types';
import { probeXrayNode, probeBrowserToNode, detectBrowserExitNetwork } from '../utils/api';
import { getAvailableTargets, HostTarget } from './PortCheckModal';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface XrayProbeModalProps {
  isOpen: boolean;
  onClose: () => void;
  serverItem: ServerWithStats | null;
}

export const XrayProbeModal: React.FC<XrayProbeModalProps> = ({
  isOpen,
  onClose,
  serverItem,
}) => {
  const [serverProbeLoading, setServerProbeLoading] = useState(false);
  const [serverProbeResult, setServerProbeResult] = useState<XrayProbeResult | null>(null);
  const [serverProbeError, setServerProbeError] = useState<string | null>(null);

  const [browserProbeLoading, setBrowserProbeLoading] = useState(false);
  const [browserProbeResult, setBrowserProbeResult] = useState<BrowserProbeResult | null>(null);
  const [browserExit, setBrowserExit] = useState<BrowserExitInfo | null>(null);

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
      setBrowserExit(null);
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
      setServerProbeError(err.message || '节点出网测试失败');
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
        const [exitInfo, res] = await Promise.all([
          detectBrowserExitNetwork(2500),
          probeBrowserToNode(host, port, 3500),
        ]);
        setBrowserExit(exitInfo);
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

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !serverItem) return null;

  const node = serverItem.node;
  const listenPort = node?.listen_port || 0;

  // Synthesize diagnosis
  const getSynthesisAnalysis = () => {
    if (serverProbeLoading || browserProbeLoading) {
      return {
        type: 'loading',
        title: '正在检测节点连通性...',
        desc: '正在测试代理出网与本地直连，请稍候。',
      };
    }

    const serverOk = serverProbeResult?.success;
    const browserOk = browserProbeResult?.status === 'reachable';

    if (serverOk && browserOk) {
      return {
        type: 'healthy',
        title: '代理出网与本地直连测试通过',
        desc: '代理已成功请求外网测试页，本地直连测试也已完成。',
      };
    }

    if (serverOk && !browserOk) {
      return {
        type: 'local_blocked',
        title: '代理出网正常，本地直连未通过',
        desc: '代理已成功请求外网测试页，本地连接未通过测试。请检查安全组、防火墙和本地网络。',
      };
    }

    if (!serverOk && browserOk) {
      return {
        type: 'core_error',
        title: '代理出网未通过',
        desc: '本地直连测试已完成，代理未能请求外网测试页。请检查代理配置、运行日志及 VPS 的外网连接。',
      };
    }

    return {
      type: 'all_failed',
      title: '代理出网与本地直连均未通过',
      desc: '请检查代理服务是否运行，以及安全组、防火墙是否放行节点端口。',
    };
  };

  const synthesis = getSynthesisAnalysis();

  const handleCopyReport = () => {
    const lines = [
      `【QY-DASH 节点连通性诊断报告】`,
      `服务器: ${serverItem.server.name} (${serverItem.server.host})`,
      `端口: :${listenPort} (VLESS-Reality)`,
      `测试时间: ${new Date().toLocaleString()}`,
      `---------------------------------`,
      `[测试 1] 节点代理出网能力:`,
      `  - 状态: ${serverProbeResult?.success ? '正常 (可用)' : '失败 (不可用)'}`,
      `  - TLS 握手耗时: ${serverProbeResult?.handshake_ms ? `${serverProbeResult.handshake_ms.toFixed(1)} ms` : '--'}`,
      `  - 代理出网延迟: ${serverProbeResult?.latency_ms ? `${serverProbeResult.latency_ms.toFixed(1)} ms` : '--'}`,
      `  - 响应状态码: ${serverProbeResult?.http_status ? `HTTP ${serverProbeResult.http_status}` : '--'}`,
      `  - 诊断信息: ${serverProbeResult?.diagnosis || serverProbeError || '无'}`,
      `---------------------------------`,
      `[测试 2] 本地网络直连延时:`,
      `  - 测试目标: ${selectedTargetHost}:${listenPort}`,
      `  - 状态: ${browserProbeResult?.status === 'reachable' ? '连接通畅' : '超时阻断'}`,
      `  - 本地直连延迟: ${browserProbeResult?.latency_ms ? `${browserProbeResult.latency_ms} ms` : '--'}`,
      `  - 诊断信息: ${browserProbeResult?.diagnosis || '无'}`,
      `---------------------------------`,
      `[综合结论] ${synthesis.title}`,
      `  ${synthesis.desc}`,
    ];
    navigator.clipboard.writeText(lines.join('\n'));
    setCopiedReport(true);
    setTimeout(() => setCopiedReport(false), 2000);
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div role="dialog" aria-modal="true" aria-labelledby="xray-probe-title" className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full flex flex-col shadow-xl dark:shadow-2xl relative overflow-hidden animate-in fade-in zoom-in-95 duration-150 max-h-[92vh]">
        {/* Header */}
        <div className="p-5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-3 bg-slate-50/70 dark:bg-slate-950/60">
          <div className="flex items-center space-x-3 min-w-0">
            <Zap size={18} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h3 id="xray-probe-title" className="text-base font-semibold text-slate-900 dark:text-white tracking-tight">
                  Xray 节点连通性诊断
                </h3>
                <span className="text-xs font-mono px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-sky-600 dark:text-sky-400 border border-slate-200 dark:border-slate-700">
                  :{listenPort}
                </span>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                服务器出网能力与本地网络直连双向检测 · {serverItem.server.name}
              </p>
            </div>
          </div>

          <div className="flex items-center space-x-2 shrink-0 ml-auto">
            <button
              onClick={runAllProbes}
              disabled={serverProbeLoading || browserProbeLoading}
              className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-50 shadow-xs"
              title="重新测试节点"
            >
              <RotateCw
                size={13}
                className={serverProbeLoading || browserProbeLoading ? 'animate-spin text-sky-500 dark:text-sky-400' : ''}
              />
              <span>重新测试</span>
            </button>
            <button
              onClick={onClose}
              aria-label="关闭连通性诊断"
              className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* Target Selector & Info Strip */}
        <div className="px-5 py-3 border-b border-slate-200 dark:border-slate-800/80 bg-slate-50/70 dark:bg-slate-950/20 flex flex-wrap items-center justify-between gap-3 text-xs">
          <div className="flex items-center space-x-2 min-w-0">
            <span className="text-slate-600 dark:text-slate-400 font-semibold shrink-0">本地测试目标:</span>
            {targets.length > 1 ? (
              <div className="flex items-center space-x-1 overflow-x-auto py-0.5">
                {targets.map((t) => (
                  <button
                    key={t.id}
                    onClick={() => {
                      setSelectedTargetHost(t.host);
                      runBrowserProbe(t.host);
                    }}
                    className={`px-2.5 py-1 rounded-sm text-xs transition cursor-pointer border shadow-xs ${
                      selectedTargetHost === t.host
                        ? 'bg-white dark:bg-slate-800 text-sky-600 dark:text-sky-400 border-sky-500 dark:border-sky-400 font-semibold'
                        : 'bg-white dark:bg-slate-800/80 text-slate-700 dark:text-slate-400 border-slate-200 dark:border-slate-700/60 hover:text-slate-900 dark:hover:text-slate-200'
                    }`}
                  >
                    <span>{t.label}: </span>
                    <span className="font-mono font-semibold">{t.host}</span>
                  </button>
                ))}
              </div>
            ) : (
              <span className="font-mono text-slate-800 dark:text-slate-200 bg-white dark:bg-slate-800 px-2 py-0.5 rounded-sm border border-slate-200 dark:border-slate-700 font-semibold shadow-xs">
                {selectedTargetHost}:{listenPort}
              </span>
            )}
          </div>

          <div className="flex items-center space-x-2 shrink-0">
            <span className="text-xs text-slate-500 dark:text-slate-400 font-medium">
              协议: VLESS-Reality
            </span>
          </div>
        </div>

        {/* Modal Scroll Content */}
        <div className="p-5 overflow-y-auto space-y-5 flex-1">
          {/* Two diagnostic columns share one surface and use rules for grouping. */}
          <div className="grid grid-cols-1 md:grid-cols-2 border-y border-slate-200 dark:border-slate-800 divide-y md:divide-y-0 md:divide-x divide-slate-200 dark:divide-slate-800">
            {/* Dimension 1: Server E2E Proxy Tunnel */}
            <section className="py-4 md:pr-4 flex flex-col justify-between">
              <div>
                <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
                  <div className="flex items-center space-x-2 shrink-0">
                    <ServerIcon size={15} className="text-sky-500" />
                    <span className="text-xs font-bold text-slate-900 dark:text-slate-200">
                      代理出网测试
                    </span>
                  </div>
                  {serverProbeLoading ? (
                    <span className="inline-flex items-center space-x-1 text-xs text-slate-500 dark:text-slate-400 font-medium">
                      <Loader2 size={12} className="animate-spin text-sky-500" />
                      <span>正在测试出网...</span>
                    </span>
                  ) : serverProbeResult?.success ? (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <CheckCircle2 size={12} className="text-emerald-500" />
                      <span>出网正常 (代理可用)</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <XCircle size={12} className="text-rose-500" />
                      <span>出网失败 (代理异常)</span>
                    </span>
                  )}
                </div>

                <p className="text-xs text-slate-600 dark:text-slate-400 mb-3 leading-relaxed">
                  从 VPS 建立 VLESS 连接并请求外网测试地址，确认代理链路可用。
                </p>

                {/* Metrics */}
                <div className="grid grid-cols-2 divide-x divide-slate-200 dark:divide-slate-800 border-y border-slate-200 dark:border-slate-800 mb-3">
                  <div className="py-2.5 pr-3">
                    <div className="text-2xs font-semibold text-slate-600 dark:text-slate-400">TLS 握手耗时</div>
                    <div className="text-sm font-bold tabular-nums text-slate-900 dark:text-slate-200 mt-0.5">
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

                  <div className="py-2.5 pl-3">
                    <div className="text-2xs font-semibold text-slate-600 dark:text-slate-400">代理出网延迟</div>
                    <div className="text-sm font-bold tabular-nums text-slate-900 dark:text-slate-200 mt-0.5">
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
                  <div className="text-xs text-slate-600 dark:text-slate-400 flex items-center justify-between mb-3">
                    <span>外网 HTTP 状态码:</span>
                    <span className="font-mono text-emerald-600 dark:text-emerald-400 font-bold">
                      HTTP {serverProbeResult.http_status} No Content
                    </span>
                  </div>
                )}
              </div>

              {/* Server Diagnosis Detail */}
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 text-xs leading-relaxed text-slate-700 dark:text-slate-300">
                <div className="font-semibold text-slate-900 dark:text-slate-200 text-xs mb-1">出网分析：</div>
                <div className="text-xs text-slate-600 dark:text-slate-400">
                  {serverProbeLoading
                    ? '正在向目标端口发起连接并测试访问外网...'
                    : serverProbeResult?.diagnosis || serverProbeError || '暂无诊断数据'}
                </div>
              </div>
            </section>

            {/* Dimension 2: Browser Local Direct Connect */}
            <section className="py-4 md:pl-4 flex flex-col justify-between">
              <div>
                <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
                  <div className="flex items-center space-x-2 shrink-0">
                    <Laptop size={15} className="text-sky-500" />
                    <span className="text-xs font-bold text-slate-900 dark:text-slate-200">
                      本地直连测试
                    </span>
                  </div>
                  {browserProbeLoading ? (
                    <span className="inline-flex items-center space-x-1 text-xs text-slate-500 dark:text-slate-400 font-medium">
                      <Loader2 size={12} className="animate-spin text-sky-500" />
                      <span>正在测试直连...</span>
                    </span>
                  ) : browserProbeResult?.status === 'reachable' ? (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <CheckCircle2 size={12} className="text-emerald-500" />
                      <span>直连通畅 (未被阻断)</span>
                    </span>
                  ) : browserProbeResult?.status === 'timeout' ? (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <XCircle size={12} className="text-rose-500" />
                      <span>连接超时 (可能被阻断)</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-400 border border-slate-200 dark:border-slate-700 shadow-xs">
                      <AlertTriangle size={12} className="text-slate-500" />
                      <span>未测试</span>
                    </span>
                  )}
                </div>

                <p className="text-xs text-slate-600 dark:text-slate-400 mb-3 leading-relaxed">
                  从当前浏览器连接节点端口，确认本地网络是否可以直达。
                </p>

                {browserExit && !browserExit.is_china && (
                  <div className="mb-3 px-2.5 py-2 rounded-sm border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 text-xs text-slate-700 dark:text-slate-300 leading-relaxed">
                    <span className="font-semibold text-amber-700 dark:text-amber-400 mr-1.5">代理环境提醒</span>
                    检测到当前浏览器海外出口为 {browserExit.country ? `${browserExit.country} (${browserExit.country_code})` : browserExit.country_code}
                    {browserExit.ip ? ` · ${browserExit.ip}` : ''}（代理或海外网络），直连探测可能绕过 GFW，结果仅供参考。
                  </div>
                )}

                {/* Metrics */}
                <div className="grid grid-cols-2 divide-x divide-slate-200 dark:divide-slate-800 border-y border-slate-200 dark:border-slate-800 mb-3">
                  <div className="py-2.5 pr-3">
                    <div className="text-2xs font-semibold text-slate-600 dark:text-slate-400">本地直连延迟</div>
                    <div className="text-sm font-bold tabular-nums text-slate-900 dark:text-slate-200 mt-0.5">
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

                  <div className="py-2.5 pl-3">
                    <div className="text-2xs font-semibold text-slate-600 dark:text-slate-400">本地连接状态</div>
                    <div className="text-sm font-bold mt-0.5 truncate">
                      {browserProbeLoading ? (
                        '--'
                      ) : browserProbeResult?.status === 'reachable' ? (
                        <span className="text-emerald-600 dark:text-emerald-400 font-bold">连接通畅</span>
                      ) : (
                        <span className="text-rose-600 dark:text-rose-400 font-bold">无响应 / 超时</span>
                      )}
                    </div>
                  </div>
                </div>

                <div className="text-xs text-slate-600 dark:text-slate-400 flex items-center justify-between mb-3 truncate">
                  <span>测试地址:</span>
                  <span className="font-mono text-slate-800 dark:text-slate-300 font-semibold truncate" title={`${selectedTargetHost}:${listenPort}`}>
                    {selectedTargetHost}:{listenPort}
                  </span>
                </div>
              </div>

              {/* Browser Diagnosis Detail */}
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 text-xs leading-relaxed text-slate-700 dark:text-slate-300">
                <div className="font-semibold text-slate-900 dark:text-slate-200 text-xs mb-1">直连分析：</div>
                <div className="text-xs text-slate-600 dark:text-slate-400">
                  {browserProbeLoading
                    ? '正在从本地网络向目标端口建立连接测试...'
                    : browserProbeResult?.diagnosis || '暂无诊断数据'}
                </div>
              </div>
            </section>
          </div>

          {/* One summary surface remains because it is the diagnostic outcome. */}
          <div className="p-4 rounded-md border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/50 flex items-start space-x-3">
            <div className="mt-0.5 shrink-0">
              {synthesis.type === 'healthy' ? (
                <ShieldCheck size={20} className="text-emerald-600 dark:text-emerald-400" />
              ) : synthesis.type === 'local_blocked' ? (
                <AlertTriangle size={20} className="text-amber-600 dark:text-amber-400" />
              ) : synthesis.type === 'loading' ? (
                <Loader2 size={20} className="animate-spin text-sky-500" />
              ) : (
                <XCircle size={20} className="text-rose-600 dark:text-rose-400" />
              )}
            </div>
            <div className="min-w-0 flex-1">
              <h4
                className={`text-sm font-bold ${
                  synthesis.type === 'healthy'
                    ? 'text-emerald-900 dark:text-emerald-400'
                    : synthesis.type === 'local_blocked'
                    ? 'text-amber-900 dark:text-amber-400'
                    : synthesis.type === 'loading'
                    ? 'text-sky-900 dark:text-sky-400'
                    : 'text-rose-900 dark:text-rose-400'
                }`}
              >
                {synthesis.title}
              </h4>
              <p className="text-xs text-slate-700 dark:text-slate-300 leading-relaxed mt-1">
                {synthesis.desc}
              </p>
            </div>
          </div>
        </div>

        {/* Footer Actions */}
        <div className="p-4 border-t border-slate-200 dark:border-slate-800/80 bg-slate-50/70 dark:bg-slate-950/50 flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-center space-x-2">
            <button
              onClick={handleCopyReport}
              className="px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
            >
              {copiedReport ? (
                <>
                  <Check size={13} className="text-emerald-600 dark:text-emerald-400" />
                  <span className="text-emerald-600 dark:text-emerald-400 font-semibold">报告已复制</span>
                </>
              ) : (
                <>
                  <Copy size={13} />
                  <span>复制诊断报告</span>
                </>
              )}
            </button>

          </div>

          <button
            onClick={onClose}
            className="px-4 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
