import { randomDeploymentPort } from '../utils/deploymentPorts';
import { getProxyNodes } from '../utils/proxyNodes';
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

const getCleanSubdomain = (serverName: string, domain: string) => {
  const cleanName = serverName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 63).replace(/-$/, '') || 'node';
  const cleanDomain = domain.trim().replace(/^\.+|\.+$/g, '');
  return `${cleanName}.${cleanDomain}`;
};

export const DeployModal: React.FC<DeployModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  item,
  cfConfig,
}) => {
  const [port, setPort] = useState(443);
  const [hysteria2Port, setHysteria2Port] = useState(8443);
  const [anytlsPort, setAnytlsPort] = useState(9443);
  const [hysteria2PortHopping, setHysteria2PortHopping] = useState('');
  const [core, setCore] = useState<'xray' | 'sing-box'>('sing-box');
  const [enableReality, setEnableReality] = useState(true);
  const [enableHysteria2, setEnableHysteria2] = useState(true);
  const [enableAnyTLS, setEnableAnyTLS] = useState(false);
  const [sni, setSni] = useState(DEFAULT_REALITY_SNI);
  const [subdomain, setSubdomain] = useState('');
  const [autoCF, setAutoCF] = useState(false);
  const [enableDDNS, setEnableDDNS] = useState(false);
  const [enableBBR, setEnableBBR] = useState(true);

  const [deploying, setDeploying] = useState(false);
  const [deployDone, setDeployDone] = useState(false);
  const [deploySuccess, setDeploySuccess] = useState(false);
  const [logs, setLogs] = useState<string[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [copiedLogs, setCopiedLogs] = useState(false);

  // 记录当前弹窗已初始化的服务器 ID，防止 WebSocket 监控数据更新触发重渲染时冲掉用户正在修改的端口和域名
  const initializedServerIdRef = useRef<string | null>(null);
  const closeButtonRef = useRef<HTMLButtonElement | null>(null);

  const generateRandomPort = (excluded: number[] = []) => randomDeploymentPort(item?.server.network_type === 'ipv4_nat' ? item.server.nat_port_range : undefined, excluded);

  useEffect(() => {
    if (!isOpen) {
      initializedServerIdRef.current = null;
      return;
    }

    if (item && initializedServerIdRef.current !== item.server.id) {
      initializedServerIdRef.current = item.server.id;
      const s = item.server;
      const allNodes = getProxyNodes(item);
      const existingReality = allNodes.find((node) => node.protocol === 'vless_reality');
      const existingHysteria = allNodes.find((node) => node.protocol === 'hysteria2');
      const existingAnyTLS = allNodes.find((node) => node.protocol === 'anytls');
      const domainNode = [existingReality, existingHysteria, existingAnyTLS, item.node].find((node) => node?.domain);
      const ddnsNode = allNodes.find((node) => node?.ddns_enabled);
      let defaultPort = existingReality?.listen_port || 443;
      if (!existingReality && s.network_type === 'ipv4_nat' && s.nat_port_range) {
        const firstPort = parseInt(s.nat_port_range.split('-')[0].split(',')[0]);
        if (!isNaN(firstPort)) defaultPort = firstPort;
      } else if (!existingReality) {
        // 新部署默认使用随机高位端口，已有节点保留原端口。
        defaultPort = Math.floor(10000 + Math.random() * 55000);
      }
      setPort(defaultPort);
      const hyPort = generateRandomPort([defaultPort]);
      const resolvedHyPort = existingHysteria?.listen_port || hyPort;
      setHysteria2Port(resolvedHyPort);
      setHysteria2PortHopping(existingHysteria?.port_hopping || '');
      const anyPort = generateRandomPort([defaultPort, resolvedHyPort]);
      setAnytlsPort(existingAnyTLS?.listen_port || anyPort);
      setCore(item.node?.core === 'xray' || (item.node && !item.node.core) ? 'xray' : 'sing-box');
      setEnableReality(item.node ? Boolean(existingReality) : true);
      setEnableHysteria2(item.node?.core === 'sing-box' ? Boolean(existingHysteria) : true);
      setEnableAnyTLS(item.node?.core === 'sing-box' ? Boolean(existingAnyTLS) : false);
      setSni(existingReality?.server_name || DEFAULT_REALITY_SNI);
      setEnableBBR(true);

      const hasCloudflare = Boolean(
        cfConfig?.domain?.trim() && (cfConfig?.api_token ? cfConfig.api_token.trim() !== '' : true)
      );

      let initialAutoCF = false;
      let initialSubdomain = domainNode?.domain || '';
      const initialEnableDDNS = Boolean(ddnsNode?.ddns_enabled);

      if (hasCloudflare && cfConfig?.domain) {
        if (domainNode?.domain) {
          // 已有节点且有域名：如果原本就是 CF 托管，或域名属于当前 CF Zone，则自动勾选
          const isCFManaged = Boolean(domainNode.cf_record_id_v4 || domainNode.cf_record_id_v6);
          const cleanDomain = cfConfig.domain.trim().replace(/^\.+|\.+$/g, '').toLowerCase();
          const belongsToCFDomain = cleanDomain ? domainNode.domain.toLowerCase().endsWith(cleanDomain) : false;
          initialAutoCF = isCFManaged || belongsToCFDomain || initialEnableDDNS;
        } else {
          // 新部署或已有节点尚未绑定域名：配置了 Cloudflare Key 则默认自动勾选，并按主机名预填子域名
          initialAutoCF = true;
          initialSubdomain = getCleanSubdomain(s.name, cfConfig.domain);
        }
      } else {
        initialAutoCF = Boolean(cfConfig?.domain && domainNode && (domainNode.cf_record_id_v4 || domainNode.cf_record_id_v6 || initialEnableDDNS));
      }

      setAutoCF(initialAutoCF);
      setEnableDDNS(initialAutoCF && initialEnableDDNS);
      setSubdomain(initialSubdomain);

      setDeploying(false);
      setDeployDone(false);
      setDeploySuccess(false);
      setLogs([]);
      setErrorMsg('');
      setCopiedLogs(false);
    }
  }, [isOpen, item?.server.id, cfConfig?.domain, cfConfig?.api_token]);

  useEffect(() => {
    if (!isOpen || !item) return;

    const previouslyFocused = document.activeElement as HTMLElement | null;
    const focusTimer = window.setTimeout(() => closeButtonRef.current?.focus(), 0);
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !deploying) onClose();
    };
    document.addEventListener('keydown', handleKeyDown);

    return () => {
      window.clearTimeout(focusTimer);
      document.removeEventListener('keydown', handleKeyDown);
      previouslyFocused?.focus();
    };
  }, [isOpen, item?.server.id, deploying]);

  const backdropProps = useModalBackdrop(() => { if (!deploying) onClose(); }, isOpen);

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
    if ((autoCF || enableDDNS) && (!cfConfig?.domain || !domain)) {
      setErrorMsg('自动同步 DNS / 开启 DDNS 需要先配置 Cloudflare 并填写节点连接域名');
      return;
    }

    if (core === 'sing-box' && !enableReality && !enableHysteria2 && !enableAnyTLS) {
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
    if (core === 'sing-box' && enableAnyTLS && (!anytlsPort || anytlsPort <= 0 || anytlsPort > 65535)) {
      setErrorMsg('请输入合法的 AnyTLS TCP 端口 (1 - 65535)');
      return;
    }
    if (core === 'sing-box') {
      const activePorts: number[] = [];
      if (enableReality) activePorts.push(port);
      if (enableHysteria2) activePorts.push(hysteria2Port);
      if (enableAnyTLS) activePorts.push(anytlsPort);
      if (new Set(activePorts).size !== activePorts.length) {
        setErrorMsg('同时部署多协议时请使用互不相同的端口，便于防火墙配置与排障');
        return;
      }
    }
    if (core === 'sing-box' && enableHysteria2 && hysteria2PortHopping.trim()) {
      const m = /^(\d+)-(\d+)$/.exec(hysteria2PortHopping.trim());
      if (!m || Number(m[1]) < 1 || Number(m[2]) > 65535 || Number(m[1]) >= Number(m[2])) {
        setErrorMsg('端口跳跃范围格式无效（应为 起始端口-结束端口，如 20000-30000）');
        return;
      }
    }

    setDeploying(true);
    const netStackDesc =
      item.server.detected_ipv4 && item.server.detected_ipv6
        ? '双栈'
        : item.server.detected_ipv6
        ? '仅 IPv6'
        : '仅 IPv4';

    setLogs([
      `[准备] ${item.server.name} (${item.server.host})`,
      `[参数] ${core === 'sing-box' ? 'sing-box' : 'Xray-core'} · ${netStackDesc}${enableBBR ? ' · 启用 BBR' : ''}${enableDDNS ? ' · 开启 DDNS' : ''}`,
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
          anytls_port: anytlsPort,
          hysteria2_port_hopping: enableHysteria2 ? hysteria2PortHopping.trim() : '',
          enable_reality: core === 'xray' ? true : enableReality,
          enable_hysteria2: core === 'sing-box' && enableHysteria2,
          enable_anytls: core === 'sing-box' && enableAnyTLS,
          enable_bbr: enableBBR,
          dest_sni: sni.trim(),
          subdomain: domain,
          auto_bind_cf: autoCF || enableDDNS,
          enable_ddns: enableDDNS,
        }),
      });

      const data = await res.json();
      if (!res.ok) {
        if (data.logs && Array.isArray(data.logs) && data.logs.length > 0) {
          setLogs([
            `[准备] ${item.server.name} (${item.server.host})`,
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
          `[准备] ${item.server.name} (${item.server.host})`,
          ...data.logs,
          '[OK] 核心安装完成，客户端链接已生成。',
        ]);
      } else {
        setLogs((prev) => [
          ...prev,
          '[OK] 核心安装完成，客户端链接已生成。',
        ]);
      }
      if (data.dns_error) {
        setErrorMsg(`核心已安装，但 DNS 配置失败：${data.dns_error}`);
        setLogs((prev) => [...prev, `[DNS] ${data.dns_error}`]);
      }
      setDeploySuccess(true);
      setDeployDone(true);
      onSuccess();
    } catch (err: any) {
      setErrorMsg(err.message || '部署失败');
      setDeploySuccess(false);
      setDeployDone(true);
      onSuccess();
    } finally {
      setDeploying(false);
    }
  };

  const isNAT = item.server.network_type === 'ipv4_nat';
  const isReinstall = getProxyNodes(item).length > 0;

  return (
    <div
      className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="deploy-modal-title"
      {...backdropProps}
    >
      <div className="glass-modal rounded-xl max-w-2xl w-full p-4 sm:p-6 flex flex-col max-h-[90vh]">
        <div className="flex justify-between items-start gap-3 mb-4">
          <div className="min-w-0">
            <h3 id="deploy-modal-title" className="text-base font-semibold text-slate-900 dark:text-white flex items-center space-x-2">
              <Terminal size={18} className="text-accent shrink-0" />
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
            disabled={deploying}
            aria-label="关闭部署窗口"
            className="shrink-0 text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-sm hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {errorMsg && (
          <div className="mb-4 text-xs p-3 rounded-lg glass-section text-slate-700 dark:text-slate-300 flex items-center space-x-2">
            <AlertCircle size={15} className="text-bad shrink-0" />
            <span className="font-medium text-bad">{errorMsg}</span>
          </div>
        )}

        {/* Configuration parameters */}
        {!deploying && !deployDone && (
          <div className="space-y-3.5 text-xs mb-4 overflow-y-auto pr-1">
            {isReinstall && (
              <p className="text-slate-600 dark:text-slate-400">
                重新安装会停止并清理旧核心与配置，期间代理会短暂中断。
              </p>
            )}
            <fieldset>
              <legend className="text-slate-700 dark:text-slate-300 font-medium mb-1.5">代理核心</legend>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                {([
                  ['sing-box', 'sing-box', '同时支持 TCP 与 QUIC/UDP'],
                  ['xray', 'Xray-core', '兼容原有 Reality 部署'],
                ] as const).map(([value, label, detail]) => (
                  <label key={value} className={`block border rounded-lg p-2.5 cursor-pointer transition ${core === value ? 'border-accent/40 bg-accent/10' : 'glass-section'}`}>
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
                <legend className="text-slate-700 dark:text-slate-300 font-medium mb-1.5">部署协议（支持多协议共存）</legend>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                  <label className="flex items-start gap-2 py-1 cursor-pointer">
                    <input className="mt-0.5" type="checkbox" checked={enableReality} onChange={(e) => setEnableReality(e.target.checked)} />
                    <span><span className="block font-medium text-slate-800 dark:text-slate-200">VLESS Reality</span><span className="text-slate-500 dark:text-slate-400">TCP · Vision</span></span>
                  </label>
                  <label className="flex items-start gap-2 py-1 cursor-pointer">
                    <input className="mt-0.5" type="checkbox" checked={enableHysteria2} onChange={(e) => setEnableHysteria2(e.target.checked)} />
                    <span><span className="block font-medium text-slate-800 dark:text-slate-200">Hysteria2</span><span className="text-slate-500 dark:text-slate-400">QUIC · UDP 跳跃</span></span>
                  </label>
                  <label className="flex items-start gap-2 py-1 cursor-pointer">
                    <input className="mt-0.5" type="checkbox" checked={enableAnyTLS} onChange={(e) => setEnableAnyTLS(e.target.checked)} />
                    <span><span className="block font-medium text-slate-800 dark:text-slate-200">AnyTLS</span><span className="text-slate-500 dark:text-slate-400">TCP · 填充抗阻断</span></span>
                  </label>
                </div>
              </fieldset>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              {(core === 'xray' || enableReality) && <div>
                <div className="flex items-center justify-between mb-1">
                  <label htmlFor="reality-port" className="block text-slate-700 dark:text-slate-300 font-medium">Reality TCP 端口</label>
                  <button
                    type="button"
                    onClick={() => setPort(generateRandomPort(core === 'sing-box' ? [enableHysteria2 ? hysteria2Port : 0, enableAnyTLS ? anytlsPort : 0].filter(Boolean) : []))}
                    className="text-accent flex items-center gap-1 cursor-pointer"
                    title="随机选择 TCP 端口"
                  >
                    <Shuffle size={11} />随机
                  </button>
                </div>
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
                  className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent"
                />
                <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                  {isNAT
                    ? `必须在 NAT 端口段内: ${item.server.nat_port_range}`
                    : '请在 VPS 防火墙和安全组中放行此 TCP 端口。'}
                </p>
              </div>}

              {core === 'sing-box' && enableHysteria2 && (
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label htmlFor="hysteria2-port" className="block text-slate-700 dark:text-slate-300 font-medium">Hysteria2 UDP 端口</label>
                    <button
                      type="button"
                      onClick={() => {
                        setHysteria2Port(generateRandomPort([enableReality ? port : 0, enableAnyTLS ? anytlsPort : 0].filter(Boolean)));
                      }}
                      className="text-accent flex items-center gap-1 cursor-pointer"
                      title="随机选择 UDP 端口"
                    >
                      <Shuffle size={11} />随机
                    </button>
                  </div>
                  <input
                    id="hysteria2-port"
                    type="number"
                    min={1}
                    max={65535}
                    value={hysteria2Port || ''}
                    onChange={(e) => setHysteria2Port(parseInt(e.target.value, 10) || 0)}
                    className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent"
                  />
                  <p className="text-slate-500 dark:text-slate-400 mt-1">需要放行 UDP 入站；与 Reality 使用独立端口。</p>
                </div>
              )}

              {core === 'sing-box' && enableAnyTLS && (
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label htmlFor="anytls-port" className="block text-slate-700 dark:text-slate-300 font-medium">AnyTLS TCP 端口</label>
                    <button
                      type="button"
                      onClick={() => {
                        setAnytlsPort(generateRandomPort([enableReality ? port : 0, enableHysteria2 ? hysteria2Port : 0].filter(Boolean)));
                      }}
                      className="text-accent flex items-center gap-1 cursor-pointer"
                      title="随机选择 AnyTLS TCP 端口"
                    >
                      <Shuffle size={11} />随机
                    </button>
                  </div>
                  <input
                    id="anytls-port"
                    type="number"
                    min={1}
                    max={65535}
                    value={anytlsPort || ''}
                    onChange={(e) => setAnytlsPort(parseInt(e.target.value, 10) || 0)}
                    className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent"
                  />
                  <p className="text-slate-500 dark:text-slate-400 mt-1">TLS 流量填充抗封锁协议，需要放行此 TCP 端口。</p>
                </div>
              )}

              {core === 'sing-box' && enableHysteria2 && (
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label htmlFor="hy2-port-hopping" className="block text-slate-700 dark:text-slate-300 font-medium">
                      Hy2 端口跳跃范围（选填）
                    </label>
                    <button
                      type="button"
                      onClick={() => setHysteria2PortHopping('20000-30000')}
                      className="text-accent cursor-pointer"
                    >
                      填入 20000-30000
                    </button>
                  </div>
                  <input
                    id="hy2-port-hopping"
                    type="text"
                    placeholder="例如: 20000-30000（留空不启用）"
                    value={hysteria2PortHopping}
                    onChange={(e) => setHysteria2PortHopping(e.target.value)}
                    className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent"
                  />
                  <p className="text-slate-500 dark:text-slate-400 mt-1">
                    {isNAT
                      ? `NAT 机型的跳跃段必须完全落在 [${item.server.nat_port_range}] 内。`
                      : '自动配置 iptables NAT REDIRECT 并将 mport 写入订阅分享链接。'}
                  </p>
                </div>
              )}
            </div>

            {(core === 'xray' || enableReality) && <RealitySNIField serverId={item.server.id} value={sni} onChange={setSni} />}

            {core === 'sing-box' && (enableHysteria2 || enableAnyTLS) && (
              <p className="text-2xs text-slate-500 dark:text-slate-400">
                Hysteria2 与 AnyTLS 默认使用自签名 TLS 证书（分享链接自动携带 <code className="font-mono">insecure=1</code>）。
              </p>
            )}

            <div>
              <div className="flex items-center justify-between mb-1">
                <label htmlFor="node-subdomain" className="block text-slate-700 dark:text-slate-300 font-medium">节点连接域名（可选）</label>
                {cfConfig?.domain && (
                  <button
                    type="button"
                    onClick={() => {
                      setSubdomain(getCleanSubdomain(item.server.name, cfConfig.domain));
                    }}
                    className="text-2xs text-accent hover:text-accent cursor-pointer"
                  >
                    按主机名填入
                  </button>
                )}
              </div>
              <input
                id="node-subdomain"
                type="text"
                placeholder={cfConfig?.domain ? `例如: ${getCleanSubdomain(item.server.name, cfConfig.domain)}` : "node.example.com"}
                autoCapitalize="none"
                spellCheck={false}
                aria-describedby="node-domain-help"
                value={subdomain}
                onChange={(e) => setSubdomain(e.target.value)}
                className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent"
              />
              <p id="node-domain-help" className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
                留空则直连 VPS IP（与 Reality 伪装域名 SNI 互不冲突）。
              </p>
            </div>

            <div className="space-y-1.5 pt-1">
              <div className="flex items-center space-x-2">
                <input
                  type="checkbox"
                  id="autoCF"
                  checked={autoCF}
                  disabled={!cfConfig?.domain}
                  onChange={(e) => {
                    const checked = e.target.checked;
                    setAutoCF(checked);
                    if (!checked) {
                      setEnableDDNS(false);
                    } else if (!subdomain.trim() && cfConfig?.domain) {
                      setSubdomain(getCleanSubdomain(item.server.name, cfConfig.domain));
                    }
                  }}
                  className="w-4 h-4 rounded-sm text-accent bg-white/75 dark:bg-white/[0.07] border-slate-300 dark:border-slate-800 focus:ring-0 disabled:opacity-50"
                />
                <label htmlFor="autoCF" className="text-slate-700 dark:text-slate-300 text-xs cursor-pointer">
                  通过 Cloudflare 自动配置并维护 DNS
                </label>
              </div>
              {!autoCF && (
                <p className="text-2xs text-slate-500 dark:text-slate-400 pl-6">
                  {cfConfig?.domain ? '需自行解析域名 A / AAAA 记录并关闭 CDN 代理。' : '未配置 Cloudflare，自定义域名需自行解析并关闭 CDN 代理。'}
                </p>
              )}
              {autoCF && cfConfig?.domain && (
                <p className="text-2xs text-slate-500 dark:text-slate-400 pl-6">
                  将自动同步到 <span className="font-mono text-slate-700 dark:text-slate-300">{cfConfig.domain}</span>
                </p>
              )}

              <div className="flex items-center space-x-2 pl-6 pt-1">
                <input
                  type="checkbox"
                  id="enableDDNS"
                  checked={enableDDNS}
                  disabled={!cfConfig?.domain}
                  onChange={(e) => {
                    const checked = e.target.checked;
                    setEnableDDNS(checked);
                    if (checked) {
                      setAutoCF(true);
                      if (!subdomain.trim() && cfConfig?.domain) {
                        setSubdomain(getCleanSubdomain(item.server.name, cfConfig.domain));
                      }
                    }
                  }}
                  className="w-4 h-4 rounded-sm text-accent bg-white/75 dark:bg-white/[0.07] border-slate-300 dark:border-slate-800 focus:ring-0 disabled:opacity-50 cursor-pointer"
                />
                <label htmlFor="enableDDNS" className="text-slate-700 dark:text-slate-300 text-xs cursor-pointer select-none font-medium">
                  开启 DDNS（IP 变更自动更新解析）
                </label>
              </div>
            </div>

            {/* BBR Congestion Control Option */}
            <div className="pt-1">
              <div className="flex items-center space-x-2">
                <input
                  type="checkbox"
                  id="enableBBR"
                  checked={enableBBR}
                  onChange={(e) => setEnableBBR(e.target.checked)}
                  className="w-4 h-4 rounded-sm text-accent bg-white/75 dark:bg-white/[0.07] border-slate-300 dark:border-slate-800 focus:ring-0 cursor-pointer"
                />
                <label htmlFor="enableBBR" className="text-slate-700 dark:text-slate-300 text-xs cursor-pointer select-none font-medium">
                  启用 BBR 拥塞控制（推荐）
                </label>
              </div>
            </div>

            <button
              type="button"
              onClick={handleStartDeploy}
              className="w-full py-2.5 rounded-lg bg-accent hover:bg-accent/85 text-white font-medium text-xs transition flex items-center justify-center space-x-1.5 mt-2 cursor-pointer shadow-xs"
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
                <Terminal size={14} className="text-accent" />
                <span>安装日志</span>
              </span>
              <div className="flex items-center space-x-2">
                <button
                  type="button"
                  onClick={handleCopyLogs}
                  className="px-2 py-0.5 rounded-sm text-xs bg-white/55 dark:bg-white/[0.08] hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1 cursor-pointer"
                  title="复制当前日志"
                >
                  {copiedLogs ? <Check size={11} className="text-ok" /> : <Copy size={11} />}
                  <span>{copiedLogs ? '已复制' : '复制日志'}</span>
                </button>
              </div>
            </div>

            <div className="bg-slate-950 rounded-lg p-3.5 font-mono text-xs text-ok flex-1 overflow-y-auto border border-slate-800 space-y-1 terminal-scroll">
              {logs.map((line, idx) => (
                <div
                  key={idx}
                  className={
                    line.startsWith('[ERROR]')
                      ? 'text-bad font-bold'
                      : line.startsWith('[OK]')
                      ? 'text-ok font-bold'
                      : line.includes('✔')
                      ? 'text-ok'
                      : line.includes('⚠')
                      ? 'text-warn'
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
                  <Loader2 size={13} className="animate-spin text-accent shrink-0" />
                  <span>正在安装，完成后显示远端日志…</span>
                </div>
              )}
            </div>

            {deployDone && (
              <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center space-x-2 text-xs">
                  {deploySuccess ? (
                    <span className="text-ok flex items-center space-x-1 font-medium">
                      <CheckCircle2 size={16} />
                      <span>安装完成</span>
                    </span>
                  ) : (
                    <span className="text-bad flex items-center space-x-1 font-medium">
                      <AlertCircle size={16} />
                      <span>部署未完成</span>
                    </span>
                  )}
                </div>
                <div className="flex items-center space-x-2">
                  <button
                    onClick={onClose}
                    className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-medium cursor-pointer transition shadow-xs"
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
