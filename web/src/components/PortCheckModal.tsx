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
  Server as ServerIcon,
} from 'lucide-react';
import { ServerWithStats, ConnectivityCheckResponse, PortCheckResult } from '../types';
import { checkServerConnectivity, checkNetworkConnectivity } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

export interface HostTarget {
  id: string;
  type: 'domain' | 'ipv4' | 'ipv6' | 'host';
  label: string;
  host: string;
  description?: string;
}

export const getAvailableTargets = (item: ServerWithStats | null): HostTarget[] => {
  if (!item) return [];
  const targets: HostTarget[] = [];
  const seen = new Set<string>();

  // 1. Xray 节点绑定的域名 (若已部署配置)
  const domain = item.node?.domain?.trim();
  if (domain && !seen.has(domain.toLowerCase())) {
    seen.add(domain.toLowerCase());
    targets.push({
      id: 'domain',
      type: 'domain',
      label: 'Xray 域名',
      host: domain,
      description: 'Reality 节点绑定的公网解析域名',
    });
  }

  // 2. 节点检测到的公网 IPv4
  const v4 = item.server.detected_ipv4?.trim();
  if (v4 && !seen.has(v4.toLowerCase())) {
    seen.add(v4.toLowerCase());
    targets.push({
      id: 'ipv4',
      type: 'ipv4',
      label: '公网 IPv4',
      host: v4,
      description: '节点探针探测到的公网 IPv4 地址',
    });
  }

  // 3. 节点检测到的公网 IPv6
  const v6 = item.server.detected_ipv6?.trim();
  if (v6 && !seen.has(v6.toLowerCase())) {
    seen.add(v6.toLowerCase());
    targets.push({
      id: 'ipv6',
      type: 'ipv6',
      label: '公网 IPv6',
      host: v6,
      description: '节点探针探测到的公网 IPv6 地址',
    });
  }

  // 4. 主机地址 (server.host，如果与上述不同)
  const host = item.server.host?.trim();
  if (host && !seen.has(host.toLowerCase())) {
    seen.add(host.toLowerCase());
    const isV6 = host.includes(':');
    const isV4 = /^\d+\.\d+\.\d+\.\d+$/.test(host);
    targets.push({
      id: 'host',
      type: isV6 ? 'ipv6' : isV4 ? 'ipv4' : 'host',
      label: isV6 ? '主机 IPv6' : isV4 ? '主机 IPv4' : '主机地址',
      host: host,
      description: '注册节点时填写的初始主机地址',
    });
  }

  return targets;
};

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

  const [availableTargets, setAvailableTargets] = useState<HostTarget[]>([]);
  const [batchResults, setBatchResults] = useState<Record<string, ConnectivityCheckResponse>>({});
  const [batchLoading, setBatchLoading] = useState(false);

  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<ConnectivityCheckResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!isOpen) {
      setResult(null);
      setError(null);
      setBatchResults({});
      setAvailableTargets([]);
      return;
    }

    if (serverItem) {
      setActiveTab('server');
      const targets = getAvailableTargets(serverItem);
      setAvailableTargets(targets);
      setBatchResults({});

      // 智能选取首选目标：优先 Xray 绑定的域名，其次公网 IPv4，其次公网 IPv6 或 Host
      let preferredHost = serverItem.server.host || '';
      if (targets.length > 0) {
        const domainTarget = targets.find((t) => t.type === 'domain');
        const v4Target = targets.find((t) => t.type === 'ipv4');
        const v6Target = targets.find((t) => t.type === 'ipv6');
        preferredHost = domainTarget ? domainTarget.host : v4Target ? v4Target.host : v6Target ? v6Target.host : targets[0].host;
      }
      setTargetHost(preferredHost);

      // 组装推荐测试端口：SSH端口、Xray监听端口、80、443
      const defaultPorts: number[] = [];
      const sshP = serverItem.server.ssh_port || 22;
      defaultPorts.push(sshP);
      if (serverItem.node?.listen_port && !defaultPorts.includes(serverItem.node.listen_port)) {
        defaultPorts.push(serverItem.node.listen_port);
      }
      if (!defaultPorts.includes(80)) defaultPorts.push(80);
      if (!defaultPorts.includes(443)) defaultPorts.push(443);

      setPortsInput(defaultPorts.join(', '));
      // 开启时自动运行首选目标检查
      handleRunCheck(preferredHost, defaultPorts.join(', '), true);
    } else {
      setActiveTab('custom');
      setTargetHost('');
      setAvailableTargets([]);
      setBatchResults({});
      setPortsInput('80, 443, 22');
    }
  }, [isOpen, serverItem]);

  const handleCheckAllTargets = async () => {
    if (!serverItem || availableTargets.length === 0) return;
    const finalPorts = portsInput.trim();
    if (!finalPorts) {
      setError('请输入待检测的端口列表');
      return;
    }
    setBatchLoading(true);
    setError(null);
    const resultsMap: Record<string, ConnectivityCheckResponse> = {};
    try {
      for (const t of availableTargets) {
        try {
          const data = await checkServerConnectivity(serverItem.server.id, {
            target_host: t.host,
            ports: finalPorts,
            timeout_ms: timeoutMs,
            check_local: checkLocal,
          });
          resultsMap[t.host] = data;
        } catch {
          // ignore single target error in batch
        }
      }
      setBatchResults(resultsMap);
      if (resultsMap[targetHost]) {
        setResult(resultsMap[targetHost]);
      } else if (availableTargets[0] && resultsMap[availableTargets[0].host]) {
        setTargetHost(availableTargets[0].host);
        setResult(resultsMap[availableTargets[0].host]);
      }
    } finally {
      setBatchLoading(false);
    }
  };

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

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen) return null;

  const xrayPort = serverItem?.node?.listen_port;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 dark:bg-slate-950/80 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full max-h-[92vh] flex flex-col overflow-hidden shadow-lg">
        {/* Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/80">
          <div className="flex items-center space-x-3">
            <Activity size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div>
              <h3 className="text-base font-bold text-slate-900 dark:text-slate-100 flex items-center space-x-2">
                <span>IP 端口连通性检查</span>
                {serverItem && (
                  <span className="text-xs px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700">
                    {serverItem.server.name}
                  </span>
                )}
              </h3>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                公网 TCP 端口连通性与防火墙放行诊断
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* Tab Header if serverItem is present */}
        {serverItem && (
          <div className="flex border-b border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/40 px-6 pt-2">
            <button
              onClick={() => {
                setActiveTab('server');
                if (availableTargets.length > 0) {
                  const domainTarget = availableTargets.find((t) => t.type === 'domain');
                  const v4Target = availableTargets.find((t) => t.type === 'ipv4');
                  const v6Target = availableTargets.find((t) => t.type === 'ipv6');
                  const pHost = domainTarget ? domainTarget.host : v4Target ? v4Target.host : v6Target ? v6Target.host : availableTargets[0].host;
                  setTargetHost(pHost);
                } else {
                  setTargetHost(serverItem.server.host);
                }
              }}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'server'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <ServerIcon size={13} />
              <span>本节点诊断 ({serverItem.server.name})</span>
            </button>
            <button
              onClick={() => setActiveTab('custom')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'custom'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <Layers size={13} />
              <span>自定义 IP / 端口测试</span>
            </button>
          </div>
        )}

        {/* Control Form */}
        <div className="px-6 py-4 bg-slate-50/70 dark:bg-slate-950/30 border-b border-slate-200 dark:border-slate-800/80 space-y-3">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div className="sm:col-span-2 space-y-1.5">
              <div className="flex items-center justify-between">
                <label className="text-xs font-semibold text-slate-700 dark:text-slate-400 block">
                  {activeTab === 'server' ? '目标主机 (IP / 域名)' : '自定义目标 IP / 域名'}
                </label>
                {activeTab === 'server' && availableTargets.length > 1 && (
                  <button
                    type="button"
                    onClick={handleCheckAllTargets}
                    disabled={loading || batchLoading}
                    className="text-xs text-sky-700 dark:text-sky-400 hover:text-sky-800 dark:hover:text-sky-300 font-medium px-2 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/50 border border-sky-200 dark:border-sky-800/60 transition cursor-pointer disabled:opacity-50 flex items-center space-x-1 shadow-xs"
                  >
                    {batchLoading && <RotateCw size={11} className="animate-spin" />}
                    <span>{batchLoading ? '正在测试全部地址...' : `一键测试该节点全部地址 (${availableTargets.length})`}</span>
                  </button>
                )}
              </div>
              <input
                type="text"
                value={targetHost}
                onChange={(e) => setTargetHost(e.target.value)}
                placeholder="例如 1.2.3.4 或 example.com"
                className="w-full px-3 py-1.5 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg text-xs font-mono text-slate-900 dark:text-slate-100 placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 transition shadow-xs"
              />

              {activeTab === 'server' && availableTargets.length > 0 && (
                <div className="pt-0.5 space-y-1">
                  <div className="flex flex-wrap gap-1.5">
                    {availableTargets.map((t) => {
                      const isSelected = targetHost.trim() === t.host.trim();
                      return (
                        <button
                          key={t.id + t.host}
                          type="button"
                          onClick={() => {
                            setTargetHost(t.host);
                            handleRunCheck(t.host);
                          }}
                          title={t.description}
                          className={`px-2.5 py-1 rounded-md text-xs font-mono border transition flex items-center space-x-1.5 cursor-pointer shadow-xs ${
                            isSelected
                              ? 'bg-sky-50 dark:bg-sky-500/15 border-sky-300 dark:border-sky-500/80 text-sky-700 dark:text-sky-300 font-semibold'
                              : 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:border-slate-300 dark:hover:border-slate-700'
                          }`}
                        >
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              t.type === 'domain'
                                ? 'bg-amber-400'
                                : t.type === 'ipv4'
                                ? 'bg-emerald-400'
                                : 'bg-sky-400'
                            }`}
                          />
                          <span className="font-sans font-normal text-slate-500">{t.label}:</span>
                          <span className="truncate max-w-[200px]">{t.host}</span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>
            <div className="space-y-1">
              <label className="text-xs font-semibold text-slate-700 dark:text-slate-400 block">单端口超时</label>
              <select
                value={timeoutMs}
                onChange={(e) => setTimeoutMs(Number(e.target.value))}
                className="w-full px-2.5 py-1.5 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg text-xs text-slate-900 dark:text-slate-200 focus:outline-none focus:border-sky-500 transition shadow-xs"
              >
                <option value={1000}>1.0 秒 (快速)</option>
                <option value={2500}>2.5 秒 (标准)</option>
                <option value={5000}>5.0 秒 (容错高)</option>
              </select>
            </div>
          </div>

          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <label className="text-xs font-semibold text-slate-700 dark:text-slate-400">
                测试端口列表 (支持多端口与区间，如 22, 80, 443 或 8000-8005)
              </label>
              <div className="flex items-center space-x-1.5 text-xs">
                <button
                  type="button"
                  onClick={() => handleApplyPreset('22, 80, 443')}
                  className="px-1.5 py-0.5 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent text-2xs font-medium transition shadow-xs"
                >
                  常用基础
                </button>
                {xrayPort && (
                  <button
                    type="button"
                    onClick={() => handleApplyPreset(`${xrayPort}`)}
                    className="px-1.5 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/60 border border-sky-200 dark:border-sky-800/60 text-sky-700 dark:text-sky-300 hover:bg-sky-100 dark:hover:bg-sky-900/60 text-2xs font-medium transition shadow-xs"
                  >
                    Xray ({xrayPort})
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => handleApplyPreset('8080, 8443, 2026, 1080')}
                  className="px-1.5 py-0.5 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent text-2xs font-medium transition shadow-xs"
                >
                  常用代理
                </button>
                <button
                  type="button"
                  onClick={() => setPortsInput('')}
                  className="px-1.5 py-0.5 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 border border-slate-200 dark:border-transparent text-2xs font-medium transition shadow-xs"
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
              className="w-full px-3 py-1.5 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg text-xs font-mono text-slate-900 dark:text-slate-100 placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 transition shadow-xs"
            />
          </div>

          {activeTab === 'server' && (
            <div className="flex items-center space-x-2 pt-0.5">
              <input
                type="checkbox"
                id="checkLocal"
                checked={checkLocal}
                onChange={(e) => setCheckLocal(e.target.checked)}
                className="rounded-sm border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 text-sky-500 focus:ring-0 cursor-pointer"
              />
              <label htmlFor="checkLocal" className="text-xs text-slate-700 dark:text-slate-300 font-medium cursor-pointer">
                远端本地监听交叉校验 (结合 Agent 检查目标 VPS 本地是否处于 LISTEN 状态)
              </label>
            </div>
          )}
        </div>

        {/* Results Body */}
        <div className="p-6 overflow-y-auto space-y-4 flex-1">
          {error && (
            <div className="p-3.5 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 text-xs flex items-start space-x-2.5 font-medium">
              <AlertTriangle size={15} className="mt-0.5 shrink-0 text-rose-500" />
              <div className="flex-1 leading-relaxed">{error}</div>
            </div>
          )}

          {loading && (
            <div className="py-14 text-center">
              <RotateCw size={26} className="animate-spin text-sky-500 mx-auto mb-2.5" />
              <p className="text-xs font-medium text-slate-700 dark:text-slate-200">正在测量端口连通性...</p>
            </div>
          )}

          {!loading && result && (
            <>
              {/* Batch results switcher if multiple targets have results */}
              {Object.keys(batchResults).length > 1 && (
                <div className="flex flex-wrap items-center gap-1.5 p-2 rounded-lg bg-slate-50 dark:bg-slate-950/80 border border-slate-200 dark:border-slate-800 text-xs">
                  <span className="text-xs text-slate-600 dark:text-slate-400 font-semibold mr-1">多地址诊断报告:</span>
                  {availableTargets.map((t) => {
                    const r = batchResults[t.host];
                    if (!r) return null;
                    const isCurrent = (result?.target_host || targetHost).trim() === t.host.trim();
                    const openCount = r.results.filter((p) => p.status === 'open').length;
                    return (
                      <button
                        key={t.host}
                        type="button"
                        onClick={() => {
                          setTargetHost(t.host);
                          setResult(r);
                        }}
                        className={`px-2.5 py-1 rounded-sm text-xs border transition flex items-center space-x-1.5 cursor-pointer shadow-xs ${
                          isCurrent
                            ? 'bg-sky-50 dark:bg-sky-500/20 border-sky-300 dark:border-sky-500 text-sky-700 dark:text-sky-300 font-semibold'
                            : 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
                        }`}
                      >
                        <span className={`w-1.5 h-1.5 rounded-full ${
                          t.type === 'domain' ? 'bg-amber-400' : t.type === 'ipv4' ? 'bg-emerald-400' : 'bg-sky-400'
                        }`} />
                        <span>{t.label}:</span>
                        <span className={`px-1 py-0.5 rounded-sm text-2xs ${openCount > 0 ? 'bg-emerald-100 dark:bg-emerald-950/60 text-emerald-800 dark:text-emerald-400 font-bold' : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400'}`}>
                          <span className="font-mono tabular-nums">{openCount}/{r.results.length}</span> 开放
                        </span>
                      </button>
                    );
                  })}
                </div>
              )}

              {/* Summary Bar */}
              <div className="p-3 rounded-lg bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 text-xs text-slate-700 dark:text-slate-300 flex items-center justify-between shadow-xs">
                <div className="flex items-center space-x-2">
                  <Activity size={14} className="text-sky-500" />
                  <span className="font-semibold text-slate-900 dark:text-slate-200">{result.summary}</span>
                </div>
                <div className="flex items-center space-x-2 text-xs font-mono text-slate-500 dark:text-slate-400">
                  {(() => {
                    const matched = availableTargets.find(
                      (t) => t.host.trim() === result.target_host.trim()
                    );
                    return matched ? (
                      <span className="px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 text-2xs font-sans font-medium">
                        {matched.label}
                      </span>
                    ) : null;
                  })()}
                  <span>目标: {result.target_host}</span>
                </div>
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
                      className="bg-slate-50/70 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-2 hover:border-slate-300 dark:hover:border-slate-700/80 transition shadow-xs"
                    >
                      <div className="flex items-center justify-between">
                        <div className="flex items-center space-x-2.5">
                          <span className="text-sm font-mono font-bold text-slate-900 dark:text-white px-2 py-0.5 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 shadow-xs">
                            :{r.port}
                          </span>
                          <span className="text-xs font-mono text-slate-500 dark:text-slate-400 uppercase font-medium">
                            {r.protocol}
                          </span>
                        </div>

                        {/* Status Badge */}
                        <div className="flex items-center space-x-2">
                          {isOpen && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                              <CheckCircle2 size={13} className="text-emerald-500" />
                              <span>开放</span>
                              <span className="font-mono text-xs ml-1 text-slate-600 dark:text-slate-300 font-semibold">
                                {r.latency_ms.toFixed(1)} ms
                              </span>
                            </span>
                          )}
                          {isClosed && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                              <XCircle size={13} className="text-rose-500" />
                              <span>关闭 / 拒绝</span>
                              <span className="font-mono text-xs ml-1 text-slate-600 dark:text-slate-300 font-semibold">
                                {r.latency_ms.toFixed(1)} ms
                              </span>
                            </span>
                          )}
                          {isTimeout && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs">
                              <Clock size={13} className="text-amber-500" />
                              <span>超时 / 阻断</span>
                            </span>
                          )}
                          {!isOpen && !isClosed && !isTimeout && (
                            <span className="inline-flex items-center space-x-1.5 px-2.5 py-0.5 rounded-md text-xs font-medium bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shadow-xs">
                              <AlertTriangle size={13} className="text-amber-500" />
                              <span>异常: {r.status}</span>
                            </span>
                          )}
                        </div>
                      </div>

                      {/* Local Listen and Diagnosis details */}
                      <div className="pt-1.5 border-t border-slate-200 dark:border-slate-800/60 text-xs flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5">
                        <div className="text-slate-700 dark:text-slate-300 leading-relaxed flex-1">
                          {r.diagnosis}
                        </div>
                        {r.local_listen !== undefined && r.local_listen !== null && (
                          <div className="shrink-0">
                            {r.local_listen ? (
                              <span className="text-xs px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-200 dark:border-slate-700 font-medium">
                                远端本地 <span className="font-mono font-medium">LISTEN</span>
                              </span>
                            ) : (
                              <span className="text-xs px-2 py-0.5 rounded-sm bg-white dark:bg-slate-900 text-slate-600 dark:text-slate-400 border border-slate-200 dark:border-slate-800 font-medium">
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
        <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/90 flex items-center justify-between">
          <div className="text-xs text-slate-500 dark:text-slate-400">
            {result ? (
              <span>检测时间: <span className="font-mono tabular-nums">{new Date(result.tested_at).toLocaleTimeString()}</span></span>
            ) : (
              <span>等待发起检测</span>
            )}
          </div>
          <div className="flex items-center space-x-2.5">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
            >
              关闭
            </button>
            <button
              type="button"
              onClick={() => handleRunCheck()}
              disabled={loading}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
