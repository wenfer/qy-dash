import React, { useState, useEffect, useRef } from 'react';
import { ServerWithStats, CloudflareConfig } from '../types';
import { X, Play, Terminal, CheckCircle2, AlertCircle, Shuffle, Copy, Check, Loader2 } from 'lucide-react';
import { apiFetch } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { DEFAULT_REALITY_SNI } from '../utils/realitySni';
import { RealitySNIField } from './RealitySNIField';

interface DeployModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: () => void;
  item: ServerWithStats | null;
  cfConfig: CloudflareConfig | null;
}

export const DeployModal: React.FC<DeployModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  item,
  cfConfig,
}) => {
  const [port, setPort] = useState(443);
  const [hysteria2Port, setHysteria2Port] = useState(8443);
  const [core, setCore] = useState<'xray' | 'sing-box'>('sing-box');
  const [enableReality, setEnableReality] = useState(true);
  const [enableHysteria2, setEnableHysteria2] = useState(true);
  const [sni, setSni] = useState(DEFAULT_REALITY_SNI);
  const [subdomain, setSubdomain] = useState('');
  const [autoCF, setAutoCF] = useState(false);

  const [deploying, setDeploying] = useState(false);
  const [deployDone, setDeployDone] = useState(false);
  const [deploySuccess, setDeploySuccess] = useState(false);
  const [logs, setLogs] = useState<string[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [copiedLogs, setCopiedLogs] = useState(false);

  // 记录当前弹窗已初始化的服务器 ID，防止 WebSocket 遥测数据更新触发重渲染时冲掉用户正在修改的端口和域名
  const initializedServerIdRef = useRef<string | null>(null);
  const closeButtonRef = useRef<HTMLButtonElement | null>(null);

  const generateRandomPort = () => {
    if (item?.server.network_type === 'ipv4_nat' && item?.server.nat_port_range) {
      const parts = item.server.nat_port_range.split('-');
      if (parts.length === 2) {
        const min = parseInt(parts[0], 10);
        const max = parseInt(parts[1], 10);
        if (!isNaN(min) && !isNaN(max) && max >= min) {
          return Math.floor(min + Math.random() * (max - min + 1));
        }
      }
    }
    // 生成 10000 - 65000 之间的随机高位端口，避免常用端口被扫描阻断
    return Math.floor(10000 + Math.random() * 55000);
  };

  useEffect(() => {
    if (!isOpen) {
      initializedServerIdRef.current = null;
      return;
    }

    if (item && initializedServerIdRef.current !== item.server.id) {
      initializedServerIdRef.current = item.server.id;
      const s = item.server;
      const existingReality = (item.nodes || []).find((node) => node.protocol === 'vless_reality') || (item.node?.protocol === 'vless_reality' ? item.node : undefined);
      const existingHysteria = (item.nodes || []).find((node) => node.protocol === 'hysteria2');
      const domainNode = [existingReality, existingHysteria, item.node].find((node) => node?.domain);
      let defaultPort = existingReality?.listen_port || 443;
      if (!existingReality && s.network_type === 'ipv4_nat' && s.nat_port_range) {
        const firstPort = parseInt(s.nat_port_range.split('-')[0].split(',')[0]);
        if (!isNaN(firstPort)) defaultPort = firstPort;
      } else if (!existingReality) {
        // 标准 VPS 默认推荐随机高位端口，降低443等敏感端口被主动探测风险
        defaultPort = Math.floor(10000 + Math.random() * 55000);
      }
      setPort(defaultPort);
      let hyPort = generateRandomPort();
      while (hyPort === defaultPort) hyPort = generateRandomPort();
      setHysteria2Port(existingHysteria?.listen_port || hyPort);
      setCore('sing-box');
      setEnableReality(true);
      setEnableHysteria2(true);
      setSni(existingReality?.server_name || DEFAULT_REALITY_SNI);
      setAutoCF(Boolean(cfConfig?.domain && domainNode && (domainNode.cf_record_id_v4 || domainNode.cf_record_id_v6)));
      setSubdomain(domainNode?.domain || '');

      setDeploying(false);
      setDeployDone(false);
      setDeploySuccess(false);
      setLogs([]);
      setErrorMsg('');
      setCopiedLogs(false);
    }
  }, [isOpen, item?.server.id]);

  useEffect(() => {
    if (!isOpen || !item) return;

    const previouslyFocused = document.activeElement as HTMLElement | null;
    const focusTimer = window.setTimeout(() => closeButtonRef.current?.focus(), 0);
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', handleKeyDown);

    return () => {
      window.clearTimeout(focusTimer);
      document.removeEventListener('keydown', handleKeyDown);
      previouslyFocused?.focus();
    };
  }, [isOpen, item?.server.id]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !item) return null;

  const handleCopyLogs = () => {
    navigator.clipboard.writeText(logs.join('\n'));
    setCopiedLogs(true);
    setTimeout(() => setCopiedLogs(false), 2000);
  };

  const handleStartDeploy = async () => {
    setErrorMsg('');
    const domain = subdomain.trim().toLowerCase().replace(/\.$/, '');
    if (subdomain.trim() && (domain.length > 253 || !domain.includes('.') || /^\d+(\.\d+){3}$/.test(domain) || domain.split('.').some((label) => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)))) {
      setErrorMsg('请输入完整域名，例如 node.example.com，不要包含协议、端口或路径');
      return;
    }
    if (autoCF && (!cfConfig?.domain || !domain)) {
      setErrorMsg('自动同步 DNS 需要先配置 Cloudflare 并填写节点连接域名');
      return;
    }

    if (core === 'sing-box' && !enableReality && !enableHysteria2) {
      setErrorMsg('至少选择一种部署协议');
      return;
    }
    if ((core === 'xray' || enableReality) && (!port || port <= 0 || port > 65535)) {
      setErrorMsg('请输入合法的 Reality TCP 端口 (1 - 65535)');
      return;
    }
    if (core === 'sing-box' && enableHysteria2 && (!hysteria2Port || hysteria2Port <= 0 || hysteria2Port > 65535)) {
      setErrorMsg('请输入合法的 Hysteria2 UDP 端口 (1 - 65535)');
      return;
    }
    if (core === 'sing-box' && enableReality && enableHysteria2 && port === hysteria2Port) {
      setErrorMsg('双协议需要使用不同端口，便于防火墙配置和故障定位');
      return;
    }

    setDeploying(true);
    const netStackDesc =
      item.server.detected_ipv4 && item.server.detected_ipv6
        ? '双栈'
        : item.server.detected_ipv6
        ? '仅 IPv6'
        : '仅 IPv4';

    setLogs([
      `[1/6] 准备启动部署任务: ${item.server.name} (${item.server.host})...`,
      `[2/6] 校验 ${core === 'sing-box' ? 'sing-box 多协议端口' : `TCP 端口 ${port}`} 与网络栈 (${netStackDesc})...`,
    ]);

    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/deploy`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          core,
          port,
          reality_port: port,
          hysteria2_port: hysteria2Port,
          enable_reality: core === 'xray' ? true : enableReality,
          enable_hysteria2: core === 'sing-box' && enableHysteria2,
          dest_sni: sni.trim(),
          subdomain: domain,
          auto_bind_cf: autoCF,
        }),
      });

      const data = await res.json();
      if (!res.ok) {
        if (data.logs && Array.isArray(data.logs) && data.logs.length > 0) {
          setLogs([
            `[1/6] 准备启动部署任务: ${item.server.name} (${item.server.host})...`,
            `[2/6] 校验代理协议端口与网络栈 (${netStackDesc})...`,
            ...data.logs,
            `[ERROR] 部署失败: ${data.error || '部署任务失败'}`,
          ]);
        } else {
          setLogs((prev) => [...prev, `[ERROR] 部署失败: ${data.error || '部署任务失败'}`]);
        }
        throw new Error(data.error || '部署任务失败');
      }

      if (data.logs && Array.isArray(data.logs) && data.logs.length > 0) {
        setLogs([
          `[1/6] 准备启动部署任务: ${item.server.name} (${item.server.host})...`,
          `[2/6] 校验端口 ${port} 与网络栈 (${netStackDesc})...`,
          ...data.logs,
          `[OK] 部署成功！客户端链接已生成。`,
        ]);
      } else {
        setLogs((prev) => [
          ...prev,
          `[3/6] 连接节点并检测 Linux 发行版与 CPU 架构...`,
          `[4/6] 正在下载并校验 ${core === 'sing-box' ? 'sing-box' : 'Xray-core'} 二进制...`,
          `[5/6] 自动生成协议密钥并写入代理核心配置...`,
          `[6/6] 配置 systemd 服务并验证 active (running)...`,
          `[OK] 部署成功！客户端链接已生成。`,
        ]);
      }
      setDeploySuccess(true);
      setDeployDone(true);
      onSuccess();
    } catch (err: any) {
      setErrorMsg(err.message || '部署失败');
      setDeploySuccess(false);
      setDeployDone(true);
    } finally {
      setDeploying(false);
    }
  };

  const isNAT = item.server.network_type === 'ipv4_nat';
  const isMigration = Boolean(item.node && item.node.core !== 'sing-box' && core === 'sing-box');

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="deploy-modal-title"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full p-4 sm:p-6 flex flex-col max-h-[90vh] shadow-lg">
        <div className="flex justify-between items-start gap-3 mb-4">
          <div className="min-w-0">
            <h3 id="deploy-modal-title" className="text-lg font-bold text-slate-900 dark:text-white flex items-center space-x-2">
              <Terminal size={18} className="text-sky-500 dark:text-sky-400 shrink-0" />
              <span>{item.node ? '重新安装代理核心' : '部署代理核心'} - [{item.server.name}]</span>
            </h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              目标主机: <span className="font-mono">{item.server.host}</span> &bull; 网络类型: {item.server.network_type}
            </p>
          </div>
          <button
            ref={closeButtonRef}
            type="button"
            onClick={onClose}
            aria-label="关闭部署窗口"
            className="shrink-0 text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {errorMsg && (
          <div className="mb-4 text-xs p-3 rounded-lg bg-slate-50 dark:bg-slate-900 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-800 flex items-center space-x-2">
            <AlertCircle size={15} className="text-rose-500 shrink-0" />
            <span className="font-medium text-rose-600 dark:text-rose-400">{errorMsg}</span>
          </div>
        )}

        {/* Configuration parameters */}
        {!deploying && !deployDone && (
          <div className="space-y-3.5 text-xs mb-4 overflow-y-auto pr-1">
            {isMigration && (
              <div className="rounded-md border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/50 p-3 flex items-start gap-2 text-slate-700 dark:text-slate-300">
                <CheckCircle2 size={14} className="mt-0.5 shrink-0 text-sky-600 dark:text-sky-400" />
                <p>切换到 sing-box 时保留现有 VLESS 连接参数，可添加 Hysteria2 UDP 节点。新配置验证通过后切换服务，失败时恢复原 Xray。</p>
              </div>
            )}
            <fieldset>
              <legend className="text-slate-700 dark:text-slate-300 font-medium mb-1.5">代理核心</legend>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                {([
                  ['sing-box', 'sing-box', '同时支持 TCP 与 QUIC/UDP'],
                  ['xray', 'Xray-core', '兼容原有 Reality 部署'],
                ] as const).map(([value, label, detail]) => (
                  <label key={value} className={`block border rounded-lg p-2.5 cursor-pointer ${core === value ? 'border-sky-500 bg-sky-50 dark:bg-sky-950/30' : 'border-slate-200 dark:border-slate-800'}`}>
                    <span className="flex items-center gap-2 font-medium text-slate-800 dark:text-slate-200">
                      <input type="radio" name="proxy-core" checked={core === value} onChange={() => setCore(value)} />
                      {label}
                    </span>
                    <span className="block mt-1 pl-5 text-slate-500 dark:text-slate-400">{detail}</span>
                  </label>
                ))}
              </div>
            </fieldset>

            {core === 'sing-box' && (
              <fieldset>
                <legend className="text-slate-700 dark:text-slate-300 font-medium mb-1.5">协议实例</legend>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <label className="flex gap-2 border border-slate-200 dark:border-slate-800 rounded-lg p-2.5 cursor-pointer">
                    <input type="checkbox" checked={enableReality} onChange={(e) => setEnableReality(e.target.checked)} />
                    <span><span className="block font-medium text-slate-800 dark:text-slate-200">VLESS Reality</span><span className="text-slate-500 dark:text-slate-400">TCP · Vision</span></span>
                  </label>
                  <label className="flex gap-2 border border-slate-200 dark:border-slate-800 rounded-lg p-2.5 cursor-pointer">
                    <input type="checkbox" checked={enableHysteria2} onChange={(e) => setEnableHysteria2(e.target.checked)} />
                    <span><span className="block font-medium text-slate-800 dark:text-slate-200">Hysteria2</span><span className="text-slate-500 dark:text-slate-400">QUIC · UDP</span></span>
                  </label>
                </div>
              </fieldset>
            )}

            {(core === 'xray' || enableReality) && <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label htmlFor="reality-port" className="block text-slate-700 dark:text-slate-300 font-medium">Reality TCP 端口</label>
                </div>
                <div className="relative flex items-center">
                  <input
                    id="reality-port"
                    type="number"
                    min={1}
                    max={65535}
                    value={port || ''}
                    onChange={(e) => {
                      const v = parseInt(e.target.value);
                      setPort(isNaN(v) ? 0 : v);
                    }}
                    className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg pl-3 pr-16 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500"
                  />
                  <button
                    type="button"
                    onClick={() => setPort(generateRandomPort())}
                    className="absolute right-1.5 px-2 py-1 rounded-sm bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer flex items-center space-x-1"
                    title="重新生成随机端口"
                  >
                    <Shuffle size={10} />
                    <span>随机</span>
                  </button>
                </div>
                <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                  {isNAT
                    ? `必须在 NAT 端口段内: ${item.server.nat_port_range}`
                    : '推荐使用 10000-65535 随机高位端口，降低阻断风险'}
                </p>
              </div>

              <RealitySNIField serverId={item.server.id} value={sni} onChange={setSni} />
            </div>}

            {core === 'sing-box' && enableHysteria2 && (
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label htmlFor="hysteria2-port" className="block text-slate-700 dark:text-slate-300 font-medium">Hysteria2 UDP 端口</label>
                  <button
                    type="button"
                    onClick={() => {
                      let next = generateRandomPort();
                      while (next === port) next = generateRandomPort();
                      setHysteria2Port(next);
                    }}
                    className="text-sky-600 dark:text-sky-400 flex items-center gap-1 cursor-pointer"
                  >
                    <Shuffle size={11} />随机端口
                  </button>
                </div>
                <input
                  id="hysteria2-port"
                  type="number"
                  min={1}
                  max={65535}
                  value={hysteria2Port || ''}
                  onChange={(e) => setHysteria2Port(parseInt(e.target.value, 10) || 0)}
                  className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500"
                />
                <p className="text-slate-500 dark:text-slate-400 mt-1">需要放行 UDP 入站；与 Reality 使用独立端口。</p>
              </div>
            )}

            {core === 'sing-box' && enableHysteria2 && (
              <div className="rounded-md border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-slate-950/50 p-3 text-slate-700 dark:text-slate-300 flex items-start gap-2">
                <AlertCircle size={14} className="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
                <p><strong className="text-slate-900 dark:text-slate-100">证书验证方式：</strong>Hysteria2 当前使用自动生成的长期自签名证书，订阅链接会带 <code className="font-mono">insecure=1</code>。传输仍加密，但客户端不会通过公共 CA 验证服务器身份。</p>
              </div>
            )}

            <div>
              <label htmlFor="node-subdomain" className="block text-slate-700 dark:text-slate-300 font-medium mb-1">节点连接域名（可选）</label>
              <input
                id="node-subdomain"
                type="text"
                placeholder="node.example.com"
                autoCapitalize="none"
                spellCheck={false}
                aria-describedby="node-domain-help"
                value={subdomain}
                onChange={(e) => setSubdomain(e.target.value)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500"
              />
              <p id="node-domain-help" className="text-slate-500 dark:text-slate-400 mt-1">
                留空使用 VPS 地址。填写域名后，客户端将通过该域名连接；它与 Reality 目标伪装域名（SNI）不同。
              </p>
            </div>

            <div className="space-y-1 pt-1">
              <div className="flex items-center space-x-2">
                <input
                  type="checkbox"
                  id="autoCF"
                  checked={autoCF}
                  disabled={!cfConfig?.domain}
                  onChange={(e) => {
                    setAutoCF(e.target.checked);
                    if (e.target.checked && !subdomain.trim() && cfConfig?.domain) {
                      const cleanName = item.server.name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 63).replace(/-$/, '') || 'node';
                      setSubdomain(`${cleanName}.${cfConfig.domain}`);
                    }
                  }}
                  className="w-4 h-4 rounded-sm text-sky-500 bg-white dark:bg-slate-950 border-slate-300 dark:border-slate-800 focus:ring-0 disabled:opacity-50"
                />
                <label htmlFor="autoCF" className="text-slate-700 dark:text-slate-300 text-xs cursor-pointer">
                  通过 Cloudflare 自动配置并维护 DNS
                </label>
              </div>
              {!autoCF && (
                <p className="text-xs text-slate-500 dark:text-slate-400 pl-6">
                  可使用任意 DNS 服务商。请自行将 A / AAAA 记录解析到 VPS 公网 IP，并使用仅 DNS 解析模式；面板不会修改这些记录。
                </p>
              )}
              {!cfConfig?.domain && <p className="text-xs text-slate-500 dark:text-slate-400 pl-6">尚未配置 Cloudflare，不影响使用自定义域名。</p>}
              {autoCF && cfConfig?.domain && (
                <p className="text-xs text-slate-500 dark:text-slate-400 pl-6">
                  已关联 Cloudflare 域名: <span className="font-mono text-slate-700 dark:text-slate-300">{cfConfig.domain}</span>，部署时将自动同步 A / AAAA 记录。
                </p>
              )}
            </div>

            <button
              type="button"
              onClick={handleStartDeploy}
              className="w-full py-2.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-white font-medium text-xs transition flex items-center justify-center space-x-1.5 mt-2 cursor-pointer shadow-xs"
            >
              <Play size={14} />
              <span>{item.node ? '开始重新安装' : '开始部署'}</span>
            </button>
          </div>
        )}

        {/* Live Terminal Output Console */}
        {(deploying || deployDone) && (
          <div className="flex-1 flex flex-col min-h-[280px] overflow-hidden">
            <div className="flex items-center justify-between pb-2 text-xs text-slate-500 dark:text-slate-400">
              <span className="flex items-center space-x-1.5 font-medium text-slate-700 dark:text-slate-300">
                <Terminal size={14} className="text-sky-500 dark:text-sky-400" />
                <span>实时部署输出流</span>
              </span>
              <div className="flex items-center space-x-2">
                <button
                  type="button"
                  onClick={handleCopyLogs}
                  className="px-2 py-0.5 rounded-sm text-xs bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1 cursor-pointer"
                  title="复制当前日志"
                >
                  {copiedLogs ? <Check size={11} className="text-emerald-500 dark:text-emerald-400" /> : <Copy size={11} />}
                  <span>{copiedLogs ? '已复制' : '复制日志'}</span>
                </button>
              </div>
            </div>

            <div className="bg-slate-950 rounded-lg p-3.5 font-mono text-xs text-emerald-400 flex-1 overflow-y-auto border border-slate-800 space-y-1 terminal-scroll">
              {logs.map((line, idx) => (
                <div
                  key={idx}
                  className={
                    line.startsWith('[ERROR]')
                      ? 'text-rose-400 font-bold'
                      : line.startsWith('[OK]')
                      ? 'text-emerald-300 font-bold'
                      : line.includes('✔')
                      ? 'text-emerald-400'
                      : line.includes('⚠')
                      ? 'text-amber-400'
                      : line.startsWith('  [远端]')
                      ? 'text-slate-400 pl-2'
                      : 'text-slate-300'
                  }
                >
                  {line}
                </div>
              ))}
              {deploying && (
                <div className="text-slate-400 flex items-center space-x-2 pt-1 text-xs">
                  <Loader2 size={13} className="animate-spin text-sky-400 shrink-0" />
                  <span>正在执行远端操作，请稍候...</span>
                </div>
              )}
            </div>

            {deployDone && (
              <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center space-x-2 text-xs">
                  {deploySuccess ? (
                    <span className="text-emerald-600 dark:text-emerald-400 flex items-center space-x-1 font-medium">
                      <CheckCircle2 size={16} />
                      <span>部署完成，节点已就绪</span>
                    </span>
                  ) : (
                    <span className="text-rose-600 dark:text-rose-400 flex items-center space-x-1 font-medium">
                      <AlertCircle size={16} />
                      <span>部署未完成</span>
                    </span>
                  )}
                </div>
                <div className="flex items-center space-x-2">
                  <button
                    onClick={onClose}
                    className="px-4 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-white text-xs font-medium cursor-pointer transition shadow-xs"
                  >
                    完成
                  </button>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
