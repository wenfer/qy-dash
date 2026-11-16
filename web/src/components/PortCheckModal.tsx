import { useDialogFocus } from '../hooks/useDialogFocus';
import React, { useEffect, useRef, useState } from 'react';
import { X, CheckCircle2, AlertTriangle, XCircle } from 'lucide-react';
import type { ServerWithStats, ConnectivityCheckResponse } from '../types';
import { checkServerConnectivity, checkNetworkConnectivity } from '../utils/api';
import { getProxyNodes, nodePortTargets } from '../utils/proxyNodes';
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

  // Include the connection domains of every protocol instance.
  for (const node of getProxyNodes(item)) {
  const domain = node.domain?.trim();
  if (domain && !seen.has(domain.toLowerCase())) {
    seen.add(domain.toLowerCase());
    targets.push({
      id: `domain-${domain}`,
      type: 'domain',
      label: '节点域名',
      host: domain,
      description: '客户端连接该节点使用的域名',
    });
  }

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

export const PortCheckModal: React.FC<PortCheckModalProps> = ({ isOpen, onClose, serverItem }) => {
  const [custom, setCustom] = useState(false);
  const [targetHost, setTargetHost] = useState('');
  const [portsInput, setPortsInput] = useState('');
  const [timeoutMs, setTimeoutMs] = useState(2500);
  const [checkLocal, setCheckLocal] = useState(true);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<ConnectivityCheckResponse | null>(null);
  const [reports, setReports] = useState<Record<string, ConnectivityCheckResponse>>({});
  const [error, setError] = useState('');
  const sequence = useRef(0);
  const targets = getAvailableTargets(serverItem);
  const backdropProps = useModalBackdrop(onClose);
  const dialogRef = useDialogFocus(isOpen, onClose);

  const run = async (host = targetHost, ports = portsInput, all = false, local = checkLocal, asCustom = custom) => {
    const requestId = ++sequence.current;
    setResult(null);
    setReports({});
    setError('');
    if (!host.trim() || !ports.trim()) { setError('请填写目标主机和协议端口'); return; }
    setLoading(true);
    const hosts = all ? targets.map((target) => target.host) : [host.trim()];
    const responses = await Promise.allSettled(hosts.map((target) =>
      serverItem && !asCustom
        ? checkServerConnectivity(serverItem.server.id, { target_host: target, ports, timeout_ms: timeoutMs, check_local: local })
        : checkNetworkConnectivity(target, ports, timeoutMs)
    ));
    if (requestId !== sequence.current) return;
    const completed: Record<string, ConnectivityCheckResponse> = {};
    const failures: string[] = [];
    responses.forEach((response, i) => {
      if (response.status === 'fulfilled') completed[hosts[i]] = response.value;
      else failures.push(`${hosts[i]}：${response.reason?.message || '检测失败'}`);
    });
    setReports(completed);
    setResult(completed[host] || Object.values(completed)[0] || null);
    setError(failures.join('；'));
    setLoading(false);
  };

  useEffect(() => {
    ++sequence.current;
    setResult(null); setReports({}); setError(''); setLoading(false);
    if (!isOpen) return;
    const hasTargets = targets.length > 0;
    setCustom(!serverItem || !hasTargets);
    const host = targets[0]?.host || serverItem?.server.host || '';
    const ports = serverItem
      ? [...new Set([`tcp:${serverItem.server.ssh_port || 22}`, ...nodePortTargets(serverItem).split(', ').filter(Boolean)])].join(', ')
      : 'tcp:80, tcp:443';
    setTargetHost(host); setPortsInput(ports); setCheckLocal(true);
    if (serverItem && host) void run(host, ports, false, true, false);
    return () => { ++sequence.current; };
  }, [isOpen, serverItem?.server.id]);

  const invalidate = () => { ++sequence.current; setResult(null); setReports({}); setError(''); setLoading(false); };
  const inputClass = 'w-full min-w-0 px-3 py-2 rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-900 dark:text-slate-100 text-xs';
  if (!isOpen) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-4 bg-slate-950/60 dark:bg-slate-950/85" {...backdropProps}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby="port-check-title" className="w-full max-w-2xl max-h-[92vh] flex flex-col min-w-0 rounded-lg border border-slate-200 dark:border-slate-750 bg-white dark:bg-slate-900 shadow-lg dark:shadow-[0_4px_20px_rgba(0,0,0,0.5)] overflow-hidden">
        <div className="p-4 flex items-start justify-between gap-3 border-b border-slate-200 dark:border-slate-750 bg-slate-50/70 dark:bg-slate-950/60">
          <div className="min-w-0">
            <h3 id="port-check-title" className="text-base font-semibold text-slate-900 dark:text-white">端口连通性检查</h3>
            <p className="text-xs text-slate-500 mt-1 break-words">{serverItem?.server.name || '自定义主机'} · TCP 握手 / QUIC UDP 应答与本地监听</p>
          </div>
          <button onClick={onClose} aria-label="关闭端口检查" className="p-1.5 shrink-0 rounded-md hover:bg-slate-100 dark:hover:bg-slate-800"><X size={18} /></button>
        </div>
        <div className="p-4 overflow-y-auto min-h-0 space-y-4 text-xs">
          {serverItem && <div className="flex flex-wrap gap-3 items-center">
            <label className={targets.length === 0 ? 'opacity-50 cursor-not-allowed' : ''}>
              <input type="radio" name="port-check-mode" disabled={targets.length === 0} checked={!custom} onChange={() => { invalidate(); setCustom(false); setTargetHost(targets[0]?.host || ''); }} /> 本 VPS
            </label>
            <label><input type="radio" name="port-check-mode" checked={custom} onChange={() => { invalidate(); setCustom(true); }} /> 自定义主机</label>
            {targets.length === 0 && <span className="text-2xs text-amber-600 dark:text-amber-400">当前主机暂未获取到公网 IP，可手动输入目标 IP 探测</span>}
          </div>}
          <div className="space-y-1.5">
            <label htmlFor="port-target-host" className="block font-medium">目标 IP / 域名</label>
            <input id="port-target-host" value={targetHost} onChange={(e) => { invalidate(); setTargetHost(e.target.value); }} className={`${inputClass} font-mono`} />
            {!custom && <div className="flex flex-wrap gap-1.5">{targets.map((target) => <button key={target.host} title={target.description} onClick={() => { invalidate(); setTargetHost(target.host); }} className="max-w-full text-left break-all px-2 py-1 border border-slate-200 dark:border-slate-700 rounded-md">{target.label}：{target.host}</button>)}</div>}
          </div>
          <div className="space-y-1.5">
            <label htmlFor="port-targets" className="block font-medium">协议与端口</label>
            <input id="port-targets" value={portsInput} onChange={(e) => { invalidate(); setPortsInput(e.target.value); }} className={`${inputClass} font-mono`} aria-describedby="port-format-help" />
            <p id="port-format-help" className="text-slate-500">例如 tcp:443, udp:8443；支持 tcp:8000-8005。不写协议时按 TCP 检测。</p>
            <div className="flex flex-wrap gap-2">
              {serverItem && nodePortTargets(serverItem) && <button onClick={() => { invalidate(); setPortsInput(nodePortTargets(serverItem)); }} className="text-sky-700 dark:text-sky-400 underline underline-offset-2">全部代理端口</button>}
              <button onClick={() => { invalidate(); setPortsInput('tcp:22, tcp:80, tcp:443'); }} className="text-sky-700 dark:text-sky-400 underline underline-offset-2">常用 TCP 端口</button>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <label htmlFor="port-timeout">单端口超时</label>
            <select id="port-timeout" value={timeoutMs} onChange={(e) => { invalidate(); setTimeoutMs(Number(e.target.value)); }} className="p-1.5 rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950">
              <option value={1000}>1 秒</option><option value={2500}>2.5 秒</option><option value={5000}>5 秒</option>
            </select>
            {!custom && <label className="flex items-center gap-1.5"><input type="checkbox" checked={checkLocal} onChange={(e) => { invalidate(); setCheckLocal(e.target.checked); }} /> 同时检查 VPS 上的 TCP / UDP 监听</label>}
          </div>
          <p className="text-slate-500 leading-relaxed">UDP 使用 QUIC 版本协商探测。收到响应可确认 UDP 往返；无响应时显示“未确认”，不能直接判定端口关闭，也不代表 Hysteria2 代理已通过认证或出网测试。</p>
          {error && <p role="alert" className="text-rose-600 dark:text-rose-400 break-words">{error}</p>}
          <div aria-live="polite" aria-busy={loading} className="space-y-3">
            {loading && <p role="status">正在检测协议端口…</p>}
            {Object.keys(reports).length > 1 && <div className="flex flex-wrap gap-2">{Object.values(reports).map((report) => <button key={report.target_host} onClick={() => setResult(report)} className="px-2 py-1 border border-slate-200 dark:border-slate-700 rounded-md max-w-full break-all">{report.target_host}</button>)}</div>}
            {result && <>
              <div className="space-y-1"><p className="font-medium">{result.summary}</p><p className="font-mono break-all text-slate-500">目标：{result.target_host}</p></div>
              <ul className="divide-y divide-slate-200 dark:divide-slate-800 border-y border-slate-200 dark:border-slate-800">
                {result.results.map((port) => <li key={`${port.protocol}:${port.port}`} className="py-3 space-y-2">
                  <div className="flex flex-wrap justify-between gap-2">
                    <span className="font-mono font-semibold">{port.protocol.toUpperCase()} :{port.port}</span>
                    <span className="inline-flex items-center gap-1.5">
                      {port.status === 'open' ? <CheckCircle2 size={14} className="text-emerald-600" /> : port.status === 'closed' ? <XCircle size={14} className="text-rose-500" /> : <AlertTriangle size={14} className="text-amber-600" />}
                      {port.status === 'open' ? (port.protocol === 'udp' ? 'QUIC 响应' : 'TCP 可达') : port.status === 'unconfirmed' ? 'UDP 未确认' : port.status === 'closed' ? '关闭 / 拒绝' : port.status === 'timeout' ? 'TCP 超时' : '检测异常'}
                      {port.status === 'open' && <span className="font-mono">{port.latency_ms.toFixed(1)} ms</span>}
                    </span>
                  </div>
                  <p className="leading-relaxed break-words text-slate-600 dark:text-slate-300">{port.diagnosis}</p>
                  <p className="text-slate-500">VPS 本地 {port.protocol.toUpperCase()}：{port.local_listen == null ? '未检查 / 无法读取' : port.local_listen ? '已监听' : '未监听'}</p>
                </li>)}
              </ul>
            </>}
          </div>
        </div>
        <div className="p-4 border-t border-slate-200 dark:border-slate-800 flex flex-wrap justify-end gap-2">
          {!custom && targets.length > 1 && <button onClick={() => void run(targetHost, portsInput, true)} disabled={loading} className="px-3 py-2 border border-slate-300 dark:border-slate-700 rounded-md disabled:opacity-50">检测全部地址</button>}
          <button onClick={() => void run()} disabled={loading} className="px-3 py-2 bg-sky-600 text-white rounded-md disabled:opacity-50">{loading ? '检测中…' : '开始检测'}</button>
        </div>
      </div>
    </div>
  );
};
