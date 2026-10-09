import React, { useState, useEffect } from 'react';
import {
  X,
  RotateCw,
  Activity,
  AlertTriangle,
  CheckCircle2,
  XCircle,
  Clock,
  Layers,
  ArrowRight,
  Server as ServerIcon,
} from 'lucide-react';
import { ServerWithStats, ConnectivityCheckResponse, PortCheckResult } from '../types';
import { checkServerConnectivity, checkNetworkConnectivity } from '../utils/api';

interface PortCheckModalProps {
  isOpen: boolean;
  onClose: () => void;
  serverItem: ServerWithStats | null;
}

export const PortCheckModal: React.FC<PortCheckModalProps> = ({
  isOpen,
  onClose,
  serverItem,
}) => {
  const [activeTab, setActiveTab] = useState<'server' | 'custom'>('server');
  const [targetHost, setTargetHost] = useState('');
  const [portsInput, setPortsInput] = useState('');
  const [timeoutMs, setTimeoutMs] = useState(2500);
  const [checkLocal, setCheckLocal] = useState(true);

  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<ConnectivityCheckResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!isOpen) {
      setResult(null);
      setError(null);
      return;
    }

    if (serverItem) {
      setActiveTab('server');
      setTargetHost(serverItem.server.host || '');
      // Assemble default recommended port list
      const defaultPorts: number[] = [];
      const sshP = serverItem.server.ssh_port || 22;
      defaultPorts.push(sshP);
      if (serverItem.node?.listen_port && !defaultPorts.includes(serverItem.node.listen_port)) {
        defaultPorts.push(serverItem.node.listen_port);
      }
      if (!defaultPorts.includes(80)) defaultPorts.push(80);
      if (!defaultPorts.includes(443)) defaultPorts.push(443);

      setPortsInput(defaultPorts.join(', '));
      // Auto run first check when opened
      handleRunCheck(serverItem.server.host, defaultPorts.join(', '), true);
    } else {
      setActiveTab('custom');
      setTargetHost('');
      setPortsInput('80, 443, 22');
    }
  }, [isOpen, serverItem]);

  const handleRunCheck = async (
    hostToTest?: string,
    portsToTest?: string,
    isLocalCheck?: boolean
  ) => {
    const finalHost = (hostToTest ?? targetHost).trim();
    const finalPorts = (portsToTest ?? portsInput).trim();
    const shouldCheckLocal = isLocalCheck ?? checkLocal;

    if (!finalPorts) {
      setError('请输入待检测的端口列表');
      return;
    }

    setLoading(true);
    setError(null);

    try {
      if (activeTab === 'server' && serverItem) {
        const data = await checkServerConnectivity(serverItem.server.id, {
          target_host: finalHost,
          ports: finalPorts,
          timeout_ms: timeoutMs,
          check_local: shouldCheckLocal,
        });
        setResult(data);
      } else {
        if (!finalHost) {
          setError('请输入目标主机 IP 或域名');
          setLoading(false);
          return;
        }
        const data = await checkNetworkConnectivity(finalHost, finalPorts, timeoutMs);
        setResult(data);
      }
    } catch (err: any) {
      setError(err.message || '端口连通性检查发生异常');
    } finally {
      setLoading(false);
    }
  };

  const handleApplyPreset = (presetPorts: string) => {
    setPortsInput(presetPorts);
  };

  if (!isOpen) return null;

  const xrayPort = serverItem?.node?.listen_port;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/80 animate-in fade-in duration-150">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-2xl w-full max-h-[92vh] flex flex-col overflow-hidden">
        {/* Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-800 bg-slate-900/80">
          <div className="flex items-center space-x-3">
            <div className="p-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200">
              <Activity size={18} />
            </div>
            <div>
              <h3 className="font-semibold text-slate-100 flex items-center space-x-2">
                <span>IP 端口连通性检查</span>
                {serverItem && (
                  <span className="text-xs font-mono px-2 py-0.5 rounded bg-slate-800 text-slate-300 border border-slate-700">
                    {serverItem.server.name}
                  </span>
                )}
              </h3>
              <p className="text-xs text-slate-400 mt-0.5 font-mono">
                公网 TCP 握手时延测量与远端监听交叉排障
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* Tab Header if serverItem is present */}
        {serverItem && (
          <div className="flex border-b border-slate-800 bg-slate-950/40 px-6 pt-2">
            <button
              onClick={() => {
                setActiveTab('server');
                setTargetHost(serverItem.server.host);
              }}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 ${
                activeTab === 'server'
                  ? 'border-sky-500 text-sky-400'
                  : 'border-transparent text-slate-400 hover:text-slate-200'
              }`}
            >
              <ServerIcon size={13} />
              <span>本节点诊断 ({serverItem.server.name})</span>
            </button>
            <button
              onClick={() => setActiveTab('custom')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 ${
                activeTab === 'custom'
                  ? 'border-sky-500 text-sky-400'
                  : 'border-transparent text-slate-400 hover:text-slate-200'
              }`}
            >
              <Layers size={13} />
              <span>自定义目标 TCPing</span>
            </button>
          </div>
        )}

        {/* Control Form */}
        <div className="px-6 py-4 bg-slate-950/30 border-b border-slate-800/80 space-y-3">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2 space-y-1">
              <label className="text-[11px] font-medium text-slate-400 block">
                {activeTab === 'server' ? '目标主机 (IP / 域名)' : '自定义目标 IP / 域名'}
              </label>
              <input
                type="text"
                value={targetHost}
                onChange={(e) => setTargetHost(e.target.value)}
                placeholder="例如 1.2.3.4 或 example.com"
                className="w-full px-3 py-1.5 bg-slate-900 border border-slate-800 rounded-lg text-xs font-mono text-slate-100 placeholder-slate-500 focus:outline-none focus:border-sky-500 transition"
              />
            </div>
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-slate-400 block">单端口超时</label>
              <select
                value={timeoutMs}
                onChange={(e) => setTimeoutMs(Number(e.target.value))}
                className="w-full px-2.5 py-1.5 bg-slate-900 border border-slate-800 rounded-lg text-xs text-slate-200 focus:outline-none focus:border-sky-500 transition"
              >
                <option value={1000}>1.0 秒 (快速)</option>
                <option value={2500}>2.5 秒 (标准)</option>
                <option value={5000}>5.0 秒 (容错高)</option>
              </select>
            </div>
          </div>

          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <label className="text-[11px] font-medium text-slate-400">
                测试端口列表 (支持多端口与区间，如 22, 80, 443 或 8000-8005)
              </label>
              <div className="flex items-center space-x-1.5 text-[11px]">
                <button
                  type="button"
                  onClick={() => handleApplyPreset('22, 80, 443')}
                  className="px-1.5 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-300 text-[10px] transition"
                >
                  常用基础
                </button>
                {xrayPort && (
                  <button
                    type="button"
                    onClick={() => handleApplyPreset(`${xrayPort}`)}
                    className="px-1.5 py-0.5 rounded bg-sky-950/60 border border-sky-800/60 text-sky-300 hover:bg-sky-900/60 text-[10px] transition"
                  >
                    Xray ({xrayPort})
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => handleApplyPreset('8080, 8443, 2026, 1080')}
                  className="px-1.5 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-300 text-[10px] transition"
                >
                  常用代理
                </button>
                <button
                  type="button"
                  onClick={() => setPortsInput('')}
                  className="px-1.5 py-0.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-400 text-[10px] transition"
                >
                  清空
                </button>
              </div>
            </div>
            <input
              type="text"
              value={portsInput}
              onChange={(e) => setPortsInput(e.target.value)}
              placeholder="例如: 22, 80, 443, 8443 或 10000-10005"
              className="w-full px-3 py-1.5 bg-slate-900 border border-slate-800 rounded-lg text-xs font-mono text-slate-100 placeholder-slate-500 focus:outline-none focus:border-sky-500 transition"
            />
          </div>

          {activeTab === 'server' && (
            <div className="flex items-center space-x-2 pt-0.5">
              <input
                type="checkbox"
                id="checkLocal"
                checked={checkLocal}
                onChange={(e) => setCheckLocal(e.target.checked)}
                className="rounded border-slate-700 bg-slate-900 text-sky-500 focus:ring-0 cursor-pointer"
              />
              <label htmlFor="checkLocal" className="text-xs text-slate-300 cursor-pointer">
                远端本地监听交叉校验 (结合 Agent 检查目标 VPS 本地是否处于 LISTEN 状态)
              </label>
            </div>
          )}
        </div>

        {/* Results Body */}
        <div className="p-6 overflow-y-auto space-y-4 flex-1">
          {error && (
            <div className="p-3.5 rounded-lg bg-rose-950/40 border border-rose-800/60 text-rose-300 text-xs flex items-start space-x-2.5">
              <AlertTriangle size={15} className="mt-0.5 shrink-0 text-rose-400" />
              <div className="flex-1 leading-relaxed">{error}</div>
            </div>
          )}

          {loading && (
            <div className="py-14 text-center">
              <RotateCw size={26} className="animate-spin text-sky-400 mx-auto mb-2.5" />
              <p className="text-xs font-medium text-slate-200">正在并发执行目标端口 TCP 握手测量...</p>
              <p className="text-[11px] text-slate-400 mt-1">测量公网往返时延及分析端口过滤特征</p>
            </div>
          )}

          {!loading && result && (
            <>
              {/* Summary Bar */}
              <div className="p-3 rounded-lg bg-slate-950 border border-slate-800 text-xs text-slate-300 flex items-center justify-between">
                <div className="flex items-center space-x-2">
                  <Activity size={14} className="text-sky-400" />
                  <span className="font-medium text-slate-200">{result.summary}</span>
                </div>
                <span className="text-[11px] font-mono text-slate-400">
                  目标: {result.target_host}
                </span>
              </div>

              {/* Port Result Cards */}
              <div className="space-y-2.5">
                {result.results.map((r: PortCheckResult) => {
                  const isOpen = r.status === 'open';
                  const isClosed = r.status === 'closed';
                  const isTimeout = r.status === 'timeout';

                  return (
                    <div
                      key={r.port}
                      className="bg-slate-950/60 border border-slate-800 rounded-lg p-3.5 space-y-2 hover:border-slate-700/80 transition"
                    >
                      <div className="flex items-center justify-between">
                        <div className="flex items-center space-x-2.5">
                          <span className="text-sm font-mono font-bold text-white px-2 py-0.5 rounded bg-slate-900 border border-slate-800">
                            :{r.port}
                          </span>
                          <span className="text-xs font-mono text-slate-400 uppercase">
                            {r.protocol}
                          </span>
                        </div>

                        {/* Status Badge */}
                        <div className="flex items-center space-x-2">
                          {isOpen && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-slate-800 text-slate-200 border border-slate-700">
                              <CheckCircle2 size={13} className="text-emerald-400" />
                              <span>开放 (Open)</span>
                              <span className="font-mono text-[11px] ml-1 text-slate-300">
                                {r.latency_ms.toFixed(1)} ms
                              </span>
                            </span>
                          )}
                          {isClosed && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-slate-800 text-slate-200 border border-slate-700">
                              <XCircle size={13} className="text-rose-400" />
                              <span>关闭 / 拒绝 (Closed)</span>
                              <span className="font-mono text-[11px] ml-1 text-slate-300">
                                {r.latency_ms.toFixed(1)} ms
                              </span>
                            </span>
                          )}
                          {isTimeout && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-slate-800 text-slate-200 border border-slate-700">
                              <Clock size={13} className="text-amber-400" />
                              <span>超时 / 阻断 (Filtered)</span>
                            </span>
                          )}
                          {!isOpen && !isClosed && !isTimeout && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-slate-800 text-slate-300 border border-slate-700">
                              <AlertTriangle size={13} className="text-amber-400" />
                              <span>异常: {r.status}</span>
                            </span>
                          )}
                        </div>
                      </div>

                      {/* Local Listen and Diagnosis details */}
                      <div className="pt-1.5 border-t border-slate-800/60 text-xs flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5">
                        <div className="text-slate-300 leading-relaxed flex-1">
                          {r.diagnosis}
                        </div>
                        {r.local_listen !== undefined && r.local_listen !== null && (
                          <div className="shrink-0">
                            {r.local_listen ? (
                              <span className="text-[11px] font-mono px-2 py-0.5 rounded bg-emerald-950/30 text-emerald-300 border border-emerald-800/40">
                                远端本地 LISTEN
                              </span>
                            ) : (
                              <span className="text-[11px] font-mono px-2 py-0.5 rounded bg-slate-900 text-slate-400 border border-slate-800">
                                远端本地未监听
                              </span>
                            )}
                          </div>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </>
          )}

          {!loading && !result && !error && (
            <div className="py-16 text-center text-xs text-slate-500">
              <Activity size={24} className="text-slate-600 mx-auto mb-2" />
              <span>输入目标端口并点击“开始检测”测量网络连通性与时延</span>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-6 py-3.5 border-t border-slate-800 bg-slate-900/90 flex items-center justify-between">
          <div className="text-[11px] text-slate-400 font-mono">
            {result ? (
              <span>检测时间: {new Date(result.tested_at).toLocaleTimeString()}</span>
            ) : (
              <span>等待发起检测</span>
            )}
          </div>
          <div className="flex items-center space-x-2.5">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-300 hover:text-white bg-slate-800 hover:bg-slate-700 transition cursor-pointer"
            >
              关闭
            </button>
            <button
              type="button"
              onClick={() => handleRunCheck()}
              disabled={loading}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
            >
              <RotateCw size={12} className={loading ? 'animate-spin' : ''} />
              <span>{loading ? '正在检测中...' : '开始检测'}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
