import React, { useState, useEffect, useRef } from 'react';
import { Server, NetworkType, AgentInstallInfo } from '../types';
import { X, Copy, Check, Terminal, Radio, AlertCircle, Calendar, Store, AlertTriangle, RefreshCw } from 'lucide-react';
import { apiFetch, getAgentInstallInfo } from '../utils/api';
import { buildAgentInstallCommands, generateNodeClientId } from '../utils/agentInstall';
import { copyToClipboard as copyText } from '../utils/clipboard';
import { formatDateTime, formatRelativeTime } from '../utils/format';
import {
  BILLING_CYCLES,
  COMMON_CURRENCIES,
  getRenewalInfo,
} from '../utils/billing';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface ServerModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: (updatedServer?: Server) => void;
  initialServer?: Server | null;
}

export const ServerModal: React.FC<ServerModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  initialServer,
}) => {
  // Agent C/S states for registration
  const [installInfo, setInstallInfo] = useState<AgentInstallInfo | null>(null);
  const [customServerUrl, setCustomServerUrl] = useState('');
  const [customNodeName, setCustomNodeName] = useState('');
  const [nodeId, setNodeId] = useState('');
  const [copiedType, setCopiedType] = useState<'sh' | 'docker' | 'reinstall' | null>(null);
  const [shTool, setShTool] = useState<'curl' | 'wget'>('curl');
  const [reinstallTool, setReinstallTool] = useState<'curl' | 'wget' | 'docker'>('curl');
  const nodeIdManuallyChangedRef = useRef(false);
  const [showEditInstallCmd, setShowEditInstallCmd] = useState(false);
  const [useSudo, setUseSudo] = useState(false);

  // Edit states
  const [name, setName] = useState('');
  const [ipv4, setIpv4] = useState('');
  const [ipv6, setIpv6] = useState('');
  const [networkType, setNetworkType] = useState<NetworkType>('ipv4_only');
  const [natPortRange, setNatPortRange] = useState('');
  // VPS 商家与账单续费字段
  const [provider, setProvider] = useState('');
  const [providerUrl, setProviderUrl] = useState('');
  const [billingPrice, setBillingPrice] = useState<string>('');
  const [billingCurrency, setBillingCurrency] = useState('USD');
  const [billingCycle, setBillingCycle] = useState('annually');
  const [expiresAt, setExpiresAt] = useState('');
  const [trafficLimitGB, setTrafficLimitGB] = useState('');
  const [trafficResetDay, setTrafficResetDay] = useState('0');
  const [trafficCalcMode, setTrafficCalcMode] = useState<'both' | 'out' | 'in' | 'max'>('both');
  const [publicVisible, setPublicVisible] = useState(true);
  const [stealthReport, setStealthReport] = useState(false);
  const [stealthIntervalSec, setStealthIntervalSec] = useState('60');
  const [stealthConnThreshold, setStealthConnThreshold] = useState('300');
  const [stealthNoTunnel, setStealthNoTunnel] = useState(false);
  const [customServiceName, setCustomServiceName] = useState('');
  const [installPlatform, setInstallPlatform] = useState<'unix' | 'windows'>('unix');
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  // 记录当前弹窗已初始化的服务器 ID，防止 WebSocket 探针数据或心跳刷新时冲掉用户正在编辑的表单输入
  const initializedServerIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (!isOpen) {
      initializedServerIdRef.current = null;
      return;
    }

    const currentId = initialServer?.id ?? '__create__';
    if (initializedServerIdRef.current === currentId) {
      return;
    }
    initializedServerIdRef.current = currentId;

    const defaultOrigin = window.location.origin;

    if (initialServer) {
      setName(initialServer.name);
      setNetworkType(initialServer.network_type);
      setNatPortRange(initialServer.nat_port_range || '');
      const initialV4 = initialServer.detected_ipv4 || (/^(\d{1,3}\.){3}\d{1,3}$/.test(initialServer.host || '') ? initialServer.host : '');
      setIpv4(initialV4 || '');
      const initialV6 = initialServer.detected_ipv6 || (initialServer.host?.includes(':') ? initialServer.host : '');
      setIpv6(initialV6 || '');
      setProvider(initialServer.provider || '');
      setProviderUrl(initialServer.provider_url || '');
      setBillingPrice(
        initialServer.billing_price !== undefined && initialServer.billing_price !== null
          ? String(initialServer.billing_price)
          : ''
      );
      setBillingCurrency(initialServer.billing_currency || 'USD');
      setBillingCycle(initialServer.billing_cycle || 'annually');
      setExpiresAt(initialServer.expires_at ? initialServer.expires_at.slice(0, 10) : '');
      setTrafficLimitGB(
        initialServer.traffic_limit_bytes && initialServer.traffic_limit_bytes > 0
          ? String(Math.round((initialServer.traffic_limit_bytes / (1024 * 1024 * 1024)) * 100) / 100)
          : ''
      );
      setTrafficResetDay(String(initialServer.traffic_reset_day ?? 0));
      setTrafficCalcMode((initialServer.traffic_calc_mode as 'both' | 'out' | 'in' | 'max') || 'both');
      setPublicVisible(initialServer.public_visible !== false);
      setStealthReport(Boolean(initialServer.stealth_report));
      setStealthIntervalSec(String(initialServer.stealth_interval_sec && initialServer.stealth_interval_sec > 0 ? initialServer.stealth_interval_sec : 60));
      setStealthConnThreshold(String(initialServer.stealth_conn_threshold && initialServer.stealth_conn_threshold > 0 ? initialServer.stealth_conn_threshold : 300));
      setStealthNoTunnel(Boolean(initialServer.stealth_no_tunnel));
      setCustomServiceName('');
      setCustomServerUrl(defaultOrigin);
      setShowEditInstallCmd(false);
      setUseSudo(false);

      getAgentInstallInfo(initialServer.id)
        .then((data) => {
          setInstallInfo(data);
          if (data.server_url) {
            setCustomServerUrl(data.server_url);
          }
        })
        .catch(() => {
          // 忽略拉取失败，展开时保留 fallback
        });
    } else {
      setName('');
      setIpv4('');
      setIpv6('');
      setNetworkType('ipv4_only');
      setNatPortRange('');
      setProvider('');
      setProviderUrl('');
      setBillingPrice('');
      setBillingCurrency('USD');
      setBillingCycle('annually');
      setExpiresAt('');
      setCustomNodeName('');
      setNodeId(generateNodeClientId());
      nodeIdManuallyChangedRef.current = false;
      setUseSudo(false);
      setStealthReport(false);
      setStealthIntervalSec('60');
      setStealthConnThreshold('300');
      setStealthNoTunnel(false);
      setCustomServiceName('');

      // Fetch Agent Install Info
      setCustomServerUrl(defaultOrigin);
      let cancelled = false;

      getAgentInstallInfo()
        .then((data) => {
          if (cancelled) return;
          setInstallInfo(data);
          if (data.server_url) {
            setCustomServerUrl(data.server_url);
          }
          if (data.node_id && !nodeIdManuallyChangedRef.current) {
            setNodeId(data.node_id);
          }
        })
        .catch(() => {
          if (cancelled) return;
          const fallbackId = generateNodeClientId();
          if (!nodeIdManuallyChangedRef.current) {
            setNodeId(fallbackId);
          }
          setInstallInfo({
            server_url: defaultOrigin,
            secret: 'qy-agent-token',
            node_id: fallbackId,
            install_cmd: `curl -fsSL ${defaultOrigin}/install.sh | sh -s -- --server ${defaultOrigin} --id ${fallbackId}`,
            docker_cmd: `docker run -d --name qy-dash-agent --restart always --net=host ghcr.io/wenfer/qy-dash:latest /app/qy-dash-agent --server ${defaultOrigin} --id ${fallbackId}`,
          });
        });
      return () => {
        cancelled = true;
      };
    }
    setErrorMsg('');
  }, [initialServer, isOpen]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen) return null;

  // Build real-time install command based on user inputs
  const serverUrl = customServerUrl.trim() || window.location.origin;
  const secret = installInfo?.secret || '';
  const activeNodeId = initialServer ? initialServer.id : nodeId;
  const commands = buildAgentInstallCommands({
    serverUrl,
    secret,
    nodeId: activeNodeId,
    nodeName: initialServer ? undefined : customNodeName,
    useSudo,
    stealthReport,
    stealthNoTunnel,
    serviceName: customServiceName,
  });

  const activeShellCommand = shTool === 'curl' ? commands.curlCommand : commands.wgetCommand;
  const windowsCommand =
    installInfo?.windows_cmd ||
    `$s="$env:TEMP\\qy-install.ps1"; irm ${serverUrl.replace(/\/+$/, '')}/install.ps1 -OutFile $s; & $s -Server '${serverUrl.replace(/\/+$/, '')}' -Secret '${secret}' -Id '${activeNodeId}'`;
  const dockerCommand = commands.dockerCommand;
  const editReinstallCommand =
    reinstallTool === 'curl'
      ? commands.curlCommand
      : reinstallTool === 'wget'
      ? commands.wgetCommand
      : commands.dockerCommand;

  const copyToClipboard = async (text: string, type: 'sh' | 'docker' | 'reinstall') => {
    const ok = await copyText(text);
    if (ok) {
      setCopiedType(type);
      setTimeout(() => setCopiedType(null), 2500);
    }
  };

  const renewalInfo = expiresAt ? getRenewalInfo(expiresAt) : null;

  const handleEditSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!initialServer) return;
    setErrorMsg('');

    if (!name.trim()) {
      setErrorMsg('服务器别名不能为空');
      return;
    }

    if (networkType === 'ipv4_nat' && !natPortRange.trim()) {
      setErrorMsg('IPv4 NAT 类型的机器必须指定可用端口范围 (如 10000-10020)');
      return;
    }

    const trimmedIPv4 = ipv4.trim();
    if (trimmedIPv4) {
      const v4Regex = /^(?:(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.){3}(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)$/;
      if (!v4Regex.test(trimmedIPv4)) {
        setErrorMsg('请输入合法的 IPv4 地址 (例如: 154.21.34.56)');
        return;
      }
      if (networkType === 'ipv6_only') {
        setErrorMsg('当前网络类型为“仅 IPv6”，不可配置 IPv4。如需使用 IPv4 请切换为“IPv4 NAT”或“双栈”');
        return;
      }
    }

    const trimmedIPv6 = ipv6.trim();
    if (trimmedIPv6) {
      if (!trimmedIPv6.includes(':')) {
        setErrorMsg('请输入合法的 IPv6 地址 (例如: 2400:8902::55)');
        return;
      }
      if (networkType === 'ipv4_only') {
        setErrorMsg('当前网络类型为“仅 IPv4”，不可配置 IPv6。如需使用 IPv6 请切换为“双栈”或“仅 IPv6”');
        return;
      }
    }

    setLoading(true);
    try {
      const limitGBNum = parseFloat(trafficLimitGB);
      const trafficLimitBytes = !Number.isNaN(limitGBNum) && limitGBNum > 0
        ? Math.round(limitGBNum * 1024 * 1024 * 1024)
        : 0;
      const resetDayNum = Math.max(0, Math.min(31, parseInt(trafficResetDay, 10) || 0));

      const payload = {
        name: name.trim(),
        ipv4: trimmedIPv4,
        ipv6: trimmedIPv6,
        network_type: networkType,
        nat_port_range: natPortRange.trim(),
        provider: provider.trim(),
        provider_url: providerUrl.trim(),
        billing_price: billingPrice.trim() ? parseFloat(billingPrice) : 0,
        billing_currency: billingCurrency.trim().toUpperCase(),
        billing_cycle: billingCycle,
        expires_at: expiresAt ? `${expiresAt}T00:00:00Z` : null,
        traffic_limit_bytes: trafficLimitBytes,
        traffic_reset_day: resetDayNum,
        traffic_calc_mode: trafficCalcMode,
        public_visible: publicVisible,
        stealth_report: stealthReport,
        stealth_interval_sec: Math.max(15, Math.min(600, parseInt(stealthIntervalSec, 10) || 60)),
        stealth_conn_threshold: Math.max(20, Math.min(100000, parseInt(stealthConnThreshold, 10) || 300)),
        stealth_no_tunnel: stealthReport && stealthNoTunnel,
      };

      const res = await apiFetch(`/api/v1/servers/${initialServer.id}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });

      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        throw new Error(data.error || '更新服务器失败');
      }

      const updatedServer: Server = await res.json().catch(() => null);

      onSuccess(updatedServer);
      onClose();
    } catch (err: any) {
      setErrorMsg(err.message || '网络请求错误');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="glass-modal rounded-xl max-w-xl w-full max-h-[92vh] flex flex-col p-6 relative overflow-hidden">
        {/* Header */}
        <div className="flex justify-between items-center mb-4">
          <div className="flex items-center space-x-2.5">
            <Terminal size={18} className="text-accent shrink-0" />
            <div>
              <h3 className="text-base font-semibold text-slate-900 dark:text-white">
                {initialServer ? '编辑主机' : '添加主机'}
              </h3>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-lg hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
            title="关闭"
            aria-label="关闭"
          >
            <X size={18} />
          </button>
        </div>

        {errorMsg && (
          <div className="mb-4 text-xs p-3 rounded-lg glass-section text-slate-800 dark:text-slate-200 flex items-center space-x-2">
            <AlertCircle size={15} className="text-bad shrink-0" />
            <span>{errorMsg}</span>
          </div>
        )}

        {/* 1. 添加模式：强制命令行注册 */}
        {!initialServer ? (
          <div className="space-y-4 text-xs">
            {/* Custom Inputs */}
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                  节点别名 (可选)
                </label>
                <input
                  type="text"
                  placeholder="留空自动使用机器主机名"
                  value={customNodeName}
                  onChange={(e) => setCustomNodeName(e.target.value)}
                  className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent text-xs"
                />
              </div>
              <div>
                <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                  服务端地址 (供 VPS 通信)
                </label>
                <input
                  type="text"
                  placeholder="http://ip:port"
                  value={customServerUrl}
                  onChange={(e) => setCustomServerUrl(e.target.value)}
                  className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent text-xs"
                />
              </div>
            </div>

            {stealthReport && (
              <div className="px-3 py-2 glass-section rounded-md flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-700 dark:text-slate-300 cursor-pointer select-none shrink-0"
                  title="关闭常驻 WebSocket 长连接，改为纯低频 HTTPS 短连接上报（平时 0 常驻连接；启用时无法使用 Web 终端等实时反向指令，可随时关闭恢复）"
                >
                  <input
                    type="checkbox"
                    checked={stealthNoTunnel}
                    onChange={(e) => setStealthNoTunnel(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>关闭常驻连接 (0 常驻)</span>
                </label>
                <div className="flex items-center space-x-2 flex-1 min-w-0 sm:max-w-[260px]">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">伪装服务名</span>
                  <input
                    type="text"
                    placeholder="如: sys-metricsd，留空默认 qy-agent"
                    value={customServiceName}
                    onChange={(e) => setCustomServiceName(e.target.value.replace(/[^A-Za-z0-9._-]/g, ''))}
                    className="w-full glass-input rounded-md px-2 py-1 text-2xs font-mono text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
            )}

            {/* Bound Node ID Bar */}
            <div className="px-3 py-2 glass-section rounded-md flex items-center justify-between gap-2">
              <div className="flex items-center space-x-2 min-w-0">
                <span className="text-slate-500 dark:text-slate-400 shrink-0">绑定节点编码</span>
                <code className="font-mono font-semibold text-slate-900 dark:text-white select-all truncate">{nodeId}</code>
              </div>
              <div className="flex items-center space-x-3 shrink-0">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-600 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer select-none"
                  title="拉长上报间隔（默认 60 秒带随机抖动），并在 TCP 连接数过高时自动暂停上报，防止被商家风控查出连接特征"
                >
                  <input
                    type="checkbox"
                    checked={stealthReport}
                    onChange={(e) => setStealthReport(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>静默上报</span>
                </label>
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-600 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer select-none"
                  title="勾选后使用 sudo 安装，远程终端将自动复用当前登录用户权限"
                >
                  <input
                    type="checkbox"
                    checked={useSudo}
                    onChange={(e) => setUseSudo(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>使用 sudo</span>
                </label>
                <button
                  type="button"
                  onClick={() => {
                    nodeIdManuallyChangedRef.current = true;
                    setNodeId(generateNodeClientId());
                    setCopiedType(null);
                  }}
                  className="px-2 py-1 rounded-sm glass-btn text-2xs font-medium text-slate-700 dark:text-slate-200 inline-flex items-center space-x-1 shrink-0 cursor-pointer"
                  title="生成一个新的节点编码用于接入另一台主机"
                >
                  <RefreshCw size={11} />
                  <span>换新编码</span>
                </button>
              </div>
            </div>

            {stealthReport && (
              <div className="px-3 py-2 glass-section rounded-md flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-700 dark:text-slate-300 cursor-pointer select-none shrink-0"
                  title="关闭常驻 WebSocket 长连接，改为纯低频 HTTPS 短连接上报（平时 0 常驻连接；启用时无法使用 Web 终端等实时反向指令，可随时关闭恢复）"
                >
                  <input
                    type="checkbox"
                    checked={stealthNoTunnel}
                    onChange={(e) => setStealthNoTunnel(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>关闭常驻连接 (0 常驻)</span>
                </label>
                <div className="flex items-center space-x-2 flex-1 min-w-0 sm:max-w-[260px]">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">伪装服务名</span>
                  <input
                    type="text"
                    placeholder="如: sys-metricsd，留空默认 qy-agent"
                    value={customServiceName}
                    onChange={(e) => setCustomServiceName(e.target.value.replace(/[^A-Za-z0-9._-]/g, ''))}
                    className="w-full glass-input rounded-md px-2 py-1 text-2xs font-mono text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
            )}

            {/* Shell / Windows Command */}
            <div className="space-y-1.5">
              <div className="flex justify-between items-center text-slate-700 dark:text-slate-300">
                <div className="flex items-center space-x-2">
                  <span className="font-medium flex items-center space-x-1.5 text-xs">
                    <Terminal size={13} className="text-accent" />
                    <span>一键安装</span>
                  </span>
                  <div className="flex items-center bg-white/55 dark:bg-white/[0.06] border border-slate-200 dark:border-slate-800 rounded-sm p-0.5 text-2xs">
                    <button
                      type="button"
                      onClick={() => { setInstallPlatform('unix'); setShTool('curl'); }}
                      className={`px-2 py-0.5 rounded-sm transition-colors cursor-pointer ${
                        installPlatform === 'unix' && shTool === 'curl'
                          ? 'bg-white/70 dark:bg-white/10 text-accent font-semibold shadow-xs'
                          : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                      }`}
                    >
                      Linux / macOS (curl)
                    </button>
                    <button
                      type="button"
                      onClick={() => { setInstallPlatform('unix'); setShTool('wget'); }}
                      className={`px-2 py-0.5 rounded-sm transition-colors cursor-pointer ${
                        installPlatform === 'unix' && shTool === 'wget'
                          ? 'bg-white/70 dark:bg-white/10 text-accent font-semibold shadow-xs'
                          : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                      }`}
                    >
                      wget (Alpine)
                    </button>
                    <button
                      type="button"
                      onClick={() => setInstallPlatform('windows')}
                      className={`px-2 py-0.5 rounded-sm transition-colors cursor-pointer ${
                        installPlatform === 'windows'
                          ? 'bg-white/70 dark:bg-white/10 text-accent font-semibold shadow-xs'
                          : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                      }`}
                    >
                      Windows (PowerShell)
                    </button>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => copyToClipboard(installPlatform === 'windows' ? windowsCommand : activeShellCommand, 'sh')}
                  className="text-accent hover:text-accent flex items-center space-x-1 text-xs cursor-pointer"
                >
                  {copiedType === 'sh' ? (
                    <>
                      <Check size={12} className="text-ok" />
                      <span className="text-ok font-medium">已复制命令</span>
                    </>
                  ) : (
                    <>
                      <Copy size={12} />
                      <span>复制</span>
                    </>
                  )}
                </button>
              </div>
              <div className="glass-section rounded-md p-2.5 font-mono text-xs text-slate-800 dark:text-slate-300 break-all select-all leading-relaxed">
                {installPlatform === 'windows' ? windowsCommand : activeShellCommand}
              </div>
            </div>

            {stealthReport && (
              <div className="px-3 py-2 glass-section rounded-md flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-700 dark:text-slate-300 cursor-pointer select-none shrink-0"
                  title="关闭常驻 WebSocket 长连接，改为纯低频 HTTPS 短连接上报（平时 0 常驻连接；启用时无法使用 Web 终端等实时反向指令，可随时关闭恢复）"
                >
                  <input
                    type="checkbox"
                    checked={stealthNoTunnel}
                    onChange={(e) => setStealthNoTunnel(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>关闭常驻连接 (0 常驻)</span>
                </label>
                <div className="flex items-center space-x-2 flex-1 min-w-0 sm:max-w-[260px]">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">伪装服务名</span>
                  <input
                    type="text"
                    placeholder="如: sys-metricsd，留空默认 qy-agent"
                    value={customServiceName}
                    onChange={(e) => setCustomServiceName(e.target.value.replace(/[^A-Za-z0-9._-]/g, ''))}
                    className="w-full glass-input rounded-md px-2 py-1 text-2xs font-mono text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
            )}

            {/* Docker Command */}
            <div className="space-y-1.5">
              <div className="flex justify-between items-center text-slate-700 dark:text-slate-300">
                <span className="font-medium flex items-center space-x-1.5">
                  <Terminal size={13} className="text-ok" />
                  <span>Docker 运行命令 (可选)</span>
                </span>
                <button
                  type="button"
                  onClick={() => copyToClipboard(dockerCommand, 'docker')}
                  className="text-accent hover:text-accent flex items-center space-x-1 text-xs cursor-pointer"
                >
                  {copiedType === 'docker' ? (
                    <>
                      <Check size={12} className="text-ok" />
                      <span className="text-ok font-medium">已复制命令</span>
                    </>
                  ) : (
                    <>
                      <Copy size={12} />
                      <span>复制</span>
                    </>
                  )}
                </button>
              </div>
              <div className="glass-section rounded-md p-2.5 font-mono text-xs text-slate-600 dark:text-slate-400 break-all select-all leading-relaxed">
                {dockerCommand}
              </div>
            </div>

            {stealthReport && (
              <div className="px-3 py-2 glass-section rounded-md flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-700 dark:text-slate-300 cursor-pointer select-none shrink-0"
                  title="关闭常驻 WebSocket 长连接，改为纯低频 HTTPS 短连接上报（平时 0 常驻连接；启用时无法使用 Web 终端等实时反向指令，可随时关闭恢复）"
                >
                  <input
                    type="checkbox"
                    checked={stealthNoTunnel}
                    onChange={(e) => setStealthNoTunnel(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>关闭常驻连接 (0 常驻)</span>
                </label>
                <div className="flex items-center space-x-2 flex-1 min-w-0 sm:max-w-[260px]">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">伪装服务名</span>
                  <input
                    type="text"
                    placeholder="如: sys-metricsd，留空默认 qy-agent"
                    value={customServiceName}
                    onChange={(e) => setCustomServiceName(e.target.value.replace(/[^A-Za-z0-9._-]/g, ''))}
                    className="w-full glass-input rounded-md px-2 py-1 text-2xs font-mono text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
            )}

            {/* Live Listener Prompt */}
            <div className="p-3 glass-section rounded-lg flex items-center justify-between text-slate-700 dark:text-slate-300 text-xs">
              <div className="flex items-center space-x-2">
                <Radio size={14} className="text-ok shrink-0" />
                <span>等待探针上线...</span>
              </div>
              <button
                type="button"
                onClick={() => {
                  onSuccess();
                  onClose();
                }}
                className="px-3 py-1 rounded-sm glass-btn text-slate-700 dark:text-slate-200 text-xs font-medium cursor-pointer"
              >
                完成
              </button>
            </div>
          </div>
        ) : (
          /* 2. 编辑模式：仅修改名称与网络配置 */
          <form onSubmit={handleEditSubmit} className="space-y-3.5 text-xs overflow-y-auto pr-1">
            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">服务器别名</label>
              <input
                type="text"
                required
                placeholder="例如: HK-BGP-01"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white focus:outline-none focus:border-accent"
              />
            </div>

            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">网络类型</label>
              <select
                value={networkType}
                onChange={(e) => setNetworkType(e.target.value as NetworkType)}
                className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white focus:outline-none focus:border-accent cursor-pointer"
              >
                <option value="ipv4_only">仅 IPv4</option>
                <option value="dual_stack">双栈</option>
                <option value="ipv4_nat">IPv4 NAT (共享IP/端口映射)</option>
                <option value="ipv6_only">仅 IPv6 (NAT64)</option>
              </select>
            </div>

            {networkType === 'ipv4_nat' && (
              <div className="glass-section rounded-lg p-3 space-y-1.5">
                <label className="block text-slate-700 dark:text-slate-300 font-medium">
                  NAT 可用端口范围 <span className="text-bad">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="例如: 10000-10020, 10050"
                  value={natPortRange}
                  onChange={(e) => setNatPortRange(e.target.value)}
                  className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent"
                />
                <p className="text-xs text-slate-500 dark:text-slate-400">
                  部署 Xray 节点时将强制限制端口必须在上述端口段内。
                </p>
              </div>
            )}

            {/* IPv4 手动编辑 */}
            <div>
              <div className="flex items-center justify-between mb-1">
                <label className="block text-slate-700 dark:text-slate-300 font-medium">
                  IPv4 地址 <span className="text-slate-400 dark:text-slate-500 font-normal">(公网 / NAT 入口 IP)</span>
                </label>
                {initialServer.detected_ipv4 && (
                  <span className="text-2xs text-slate-500 dark:text-slate-400 dark:text-slate-500 font-mono">
                    探针上报: {initialServer.detected_ipv4}
                  </span>
                )}
              </div>
              <input
                type="text"
                placeholder="例如: 154.21.34.56 (留空由探针自动探测)"
                value={ipv4}
                onChange={(e) => setIpv4(e.target.value.trim())}
                disabled={networkType === 'ipv6_only'}
                className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent disabled:opacity-50 disabled:cursor-not-allowed"
              />
              <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
                {networkType === 'ipv4_nat'
                  ? 'NAT 机器需填入服务商分配的公网入口 IPv4。'
                  : '留空由探针自动上报，NAT 转发环境可手动指定入口 IPv4。'}
              </p>
            </div>

            {/* IPv6 手动编辑 */}
            <div>
              <div className="flex items-center justify-between mb-1">
                <label className="block text-slate-700 dark:text-slate-300 font-medium">
                  IPv6 地址
                </label>
                {initialServer.detected_ipv6 && (
                  <span className="text-2xs text-slate-400 dark:text-slate-500 font-mono">
                    探针上报: {initialServer.detected_ipv6}
                  </span>
                )}
              </div>
              <input
                type="text"
                placeholder="例如: 2400:8902::55 (留空由探针自动探测)"
                value={ipv6}
                onChange={(e) => setIpv6(e.target.value.trim())}
                disabled={networkType === 'ipv4_only'}
                className="w-full glass-input rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-accent disabled:opacity-50 disabled:cursor-not-allowed"
              />
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <div>
                <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                  主机通信地址
                </label>
                <div
                  className="w-full glass-section rounded-lg px-3 py-2 text-slate-600 dark:text-slate-400 font-mono text-xs truncate select-all"
                  title={initialServer.host}
                >
                  {initialServer.host || '-'}
                </div>
              </div>
              <div>
                <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                  最后上报时间
                </label>
                <div className="w-full glass-section rounded-lg px-3 py-2 text-slate-700 dark:text-slate-300 font-mono text-xs flex items-center justify-between">
                  <span>{initialServer.last_reported_at ? formatDateTime(initialServer.last_reported_at) : '从未上报'}</span>
                  {initialServer.last_reported_at && (
                    <span className="text-slate-500 dark:text-slate-400 text-xs">
                      ({formatRelativeTime(initialServer.last_reported_at)})
                    </span>
                  )}
                </div>
              </div>
            </div>

            {stealthReport && (
              <div className="px-3 py-2 glass-section rounded-md flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-700 dark:text-slate-300 cursor-pointer select-none shrink-0"
                  title="关闭常驻 WebSocket 长连接，改为纯低频 HTTPS 短连接上报（平时 0 常驻连接；启用时无法使用 Web 终端等实时反向指令，可随时关闭恢复）"
                >
                  <input
                    type="checkbox"
                    checked={stealthNoTunnel}
                    onChange={(e) => setStealthNoTunnel(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>关闭常驻连接 (0 常驻)</span>
                </label>
                <div className="flex items-center space-x-2 flex-1 min-w-0 sm:max-w-[260px]">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">伪装服务名</span>
                  <input
                    type="text"
                    placeholder="如: sys-metricsd，留空默认 qy-agent"
                    value={customServiceName}
                    onChange={(e) => setCustomServiceName(e.target.value.replace(/[^A-Za-z0-9._-]/g, ''))}
                    className="w-full glass-input rounded-md px-2 py-1 text-2xs font-mono text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
            )}

            {/* 指定节点重新接入命令（重装系统 / 迁移恢复原节点） */}
            <div className="glass-section rounded-lg p-3 space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <div className="font-medium text-slate-800 dark:text-slate-200 flex items-center space-x-1.5 min-w-0">
                  <Terminal size={13} className="text-accent shrink-0" />
                  <span>重新接入此节点</span>
                  <code className="font-mono text-xs text-slate-500 dark:text-slate-400 select-all">{initialServer.id}</code>
                </div>
                <button
                  type="button"
                  onClick={() => setShowEditInstallCmd((v) => !v)}
                  className="px-2.5 py-1 rounded-sm glass-btn text-2xs font-medium text-slate-700 dark:text-slate-200 shrink-0 cursor-pointer"
                >
                  {showEditInstallCmd ? '收起命令' : '查看接入命令'}
                </button>
              </div>

              {showEditInstallCmd && (
                <div className="space-y-2 pt-2 border-t border-slate-200 dark:border-slate-800">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center space-x-2">
                      <div className="flex items-center bg-white/55 dark:bg-white/[0.06] border border-slate-200 dark:border-slate-800 rounded-sm p-0.5 text-2xs">
                        {(['curl', 'wget', 'docker'] as const).map((tool) => (
                          <button
                            key={tool}
                            type="button"
                            onClick={() => setReinstallTool(tool)}
                            className={`px-2 py-0.5 rounded-sm transition-colors cursor-pointer ${
                              reinstallTool === tool
                                ? 'bg-white/70 dark:bg-white/10 text-accent font-semibold'
                                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                            }`}
                          >
                            {tool === 'curl' ? 'curl (通用)' : tool === 'wget' ? 'wget (精简)' : 'Docker'}
                          </button>
                        ))}
                      </div>
                      <label
                        className="inline-flex items-center space-x-1.5 text-2xs text-slate-600 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer select-none"
                        title="勾选后使用 sudo 安装，远程终端将自动复用当前登录用户权限"
                      >
                        <input
                          type="checkbox"
                          checked={useSudo}
                          onChange={(e) => setUseSudo(e.target.checked)}
                          className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                        />
                        <span>使用 sudo</span>
                      </label>
                    </div>
                    <button
                      type="button"
                      onClick={() => copyToClipboard(editReinstallCommand, 'reinstall')}
                      className="text-accent hover:text-accent flex items-center space-x-1 text-xs cursor-pointer"
                    >
                      {copiedType === 'reinstall' ? (
                        <>
                          <Check size={12} className="text-ok" />
                          <span className="text-ok font-medium">已复制</span>
                        </>
                      ) : (
                        <>
                          <Copy size={12} />
                          <span>复制命令</span>
                        </>
                      )}
                    </button>
                  </div>
                  <div className="glass-chip rounded-sm p-2.5 font-mono text-xs text-slate-700 dark:text-slate-300 break-all select-all leading-relaxed">
                    {installInfo ? editReinstallCommand : '正在加载接入命令...'}
                  </div>
                </div>
              )}
            </div>

            {/* VPS 商家与账单续费管理 */}
            <div className="glass-section rounded-lg p-3.5 space-y-3">
              <div className="flex items-center justify-between pb-1 border-b border-slate-200/70 dark:border-white/10">
                <div className="flex items-center space-x-1.5 font-semibold text-slate-800 dark:text-slate-200">
                  <Store size={14} className="text-accent" />
                  <span>VPS 商家与账单续费</span>
                </div>
              </div>

              {/* 商家 Provider 与 官网地址 */}
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    服务商
                  </label>
                  <input
                    type="text"
                    placeholder="如: 搬瓦工, RackNerd, DMIT..."
                    value={provider}
                    onChange={(e) => setProvider(e.target.value)}
                    className="w-full glass-input rounded-lg px-3 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-accent"
                  />
                </div>

                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    官网地址
                  </label>
                  <input
                    type="text"
                    placeholder="如: https://bandwagonhost.com"
                    value={providerUrl}
                    onChange={(e) => setProviderUrl(e.target.value)}
                    className="w-full glass-input rounded-lg px-3 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-accent"
                  />
                </div>
              </div>

              {/* 价格与币种 & 账单周期 */}
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    续费价格与币种
                  </label>
                  <div className="flex rounded-lg glass-input focus-within:border-accent focus-within:ring-1 focus-within:ring-accent">
                    <select
                      value={billingCurrency}
                      onChange={(e) => setBillingCurrency(e.target.value)}
                      className="bg-transparent pl-2.5 pr-1 py-1.5 text-slate-700 dark:text-slate-300 border-r border-slate-200/80 dark:border-white/10 font-medium text-xs focus:outline-none cursor-pointer"
                    >
                      {COMMON_CURRENCIES.map((c) => (
                        <option key={c.code} value={c.code}>
                          {c.code} ({c.symbol})
                        </option>
                      ))}
                    </select>
                    <input
                      type="number"
                      step="any"
                      min="0"
                      placeholder="0.00"
                      value={billingPrice}
                      onChange={(e) => setBillingPrice(e.target.value)}
                      className="w-full bg-transparent px-2.5 py-1.5 text-slate-900 dark:text-white font-mono text-xs focus:outline-none"
                    />
                  </div>
                </div>

                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    账单周期
                  </label>
                  <select
                    value={billingCycle}
                    onChange={(e) => setBillingCycle(e.target.value)}
                    className="w-full glass-input rounded-lg px-2.5 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-accent cursor-pointer"
                  >
                    {BILLING_CYCLES.map((c) => (
                      <option key={c.value} value={c.value}>
                        {c.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {/* 到期日 */}
              <div>
                <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                  到期日
                </label>
                <input
                  type="date"
                  value={expiresAt}
                  onChange={(e) => setExpiresAt(e.target.value)}
                  className="w-full glass-input rounded-lg px-2.5 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-accent"
                />
              </div>

              {/* 续费状态实时预览反馈 */}
              {renewalInfo && renewalInfo.hasExpiry && (
                <div
                  className="p-2.5 rounded-md glass-section text-xs text-slate-700 dark:text-slate-300 flex items-center justify-between"
                >
                  <div className="flex items-center space-x-1.5">
                    {renewalInfo.isWarning ? (
                      <AlertTriangle size={13} className="shrink-0 text-warn" />
                    ) : (
                      <Calendar size={13} className="shrink-0 text-slate-500 dark:text-slate-400" />
                    )}
                    <span>
                      {renewalInfo.statusLabel && <strong>{renewalInfo.statusLabel}</strong>}
                      {renewalInfo.badgeText} ({renewalInfo.dateFormatted})
                    </span>
                  </div>
                  {renewalInfo.isWarning && (
                    <span className="text-2xs font-semibold text-warn">
                      待续费
                    </span>
                  )}
                </div>
              )}
            </div>

            {/* 月度流量配额与公开状态页可见性 */}
            <div className="glass-section rounded-lg p-3.5 space-y-3">
              <div className="font-semibold text-slate-800 dark:text-slate-200 pb-1 border-b border-slate-200/70 dark:border-white/10">
                月度流量配额与访客可见性
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    月流量上限 (GB, 0=不限)
                  </label>
                  <input
                    type="number"
                    min="0"
                    step="any"
                    placeholder="如: 1000"
                    value={trafficLimitGB}
                    onChange={(e) => setTrafficLimitGB(e.target.value)}
                    className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono"
                  />
                </div>
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    账单重置日 (0=自然月)
                  </label>
                  <input
                    type="number"
                    min="0"
                    max="31"
                    value={trafficResetDay}
                    onChange={(e) => setTrafficResetDay(e.target.value)}
                    className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono"
                  />
                </div>
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    流量计费口径
                  </label>
                  <select
                    value={trafficCalcMode}
                    onChange={(e) => setTrafficCalcMode(e.target.value as any)}
                    className="w-full glass-input rounded-lg px-2.5 py-1.5 cursor-pointer"
                  >
                    <option value="both">双向合计 (上行+下行)</option>
                    <option value="out">仅出站 (上行)</option>
                    <option value="in">仅入站 (下行)</option>
                    <option value="max">取大值 (Max)</option>
                  </select>
                </div>
              </div>
              <label className="flex items-center justify-between pt-1 cursor-pointer">
                <span className="text-slate-700 dark:text-slate-300">在公开只读状态页对访客展示此节点</span>
                <input
                  type="checkbox"
                  checked={publicVisible}
                  onChange={(e) => setPublicVisible(e.target.checked)}
                  className="h-4 w-4 cursor-pointer"
                />
              </label>

              <div className="pt-2.5 border-t border-slate-200/70 dark:border-white/10 space-y-2.5">
                <label className="flex items-center justify-between cursor-pointer gap-3">
                  <div>
                    <div className="font-medium text-slate-800 dark:text-slate-200">
                      静默上报（防商家连接特征检测）
                    </div>
                    <div className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
                      始终复用单条加密长连接；启用后自动拉长随机心跳间隔，并在活跃 TCP 连接数达到阈值时自动暂停指标上报，实时下发生效无需重启。
                    </div>
                  </div>
                  <input
                    type="checkbox"
                    checked={stealthReport}
                    onChange={(e) => setStealthReport(e.target.checked)}
                    className="h-4 w-4 shrink-0 cursor-pointer"
                  />
                </label>

                {stealthReport && (
                  <div className="space-y-2.5 pt-0.5">
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                      <div>
                        <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                          静默上报间隔 (秒, 15-600)
                        </label>
                        <input
                          type="number"
                          min="15"
                          max="600"
                          value={stealthIntervalSec}
                          onChange={(e) => setStealthIntervalSec(e.target.value)}
                          className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono"
                        />
                      </div>
                      <div>
                        <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                          高连接静默阈值 (TCP/Conntrack &ge;)
                        </label>
                        <input
                          type="number"
                          min="20"
                          max="100000"
                          value={stealthConnThreshold}
                          onChange={(e) => setStealthConnThreshold(e.target.value)}
                          className="w-full glass-input rounded-lg px-2.5 py-1.5 font-mono"
                        />
                      </div>
                    </div>
                    <label className="flex items-center justify-between cursor-pointer gap-3 pt-1">
                      <div>
                        <div className="text-slate-700 dark:text-slate-300 font-medium">
                          关闭常驻长连接（0 常驻模式）
                        </div>
                        <div className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
                          仅低频随机短连接上报，平时 0 常驻 TCP 连接（将暂停 Web 终端与实时指令，取消勾选并在下次上报后自动恢复）。
                        </div>
                      </div>
                      <input
                        type="checkbox"
                        checked={stealthNoTunnel}
                        onChange={(e) => setStealthNoTunnel(e.target.checked)}
                        className="h-4 w-4 shrink-0 cursor-pointer"
                      />
                    </label>
                  </div>
                )}
              </div>
            </div>

            {stealthReport && (
              <div className="px-3 py-2 glass-section rounded-md flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <label
                  className="inline-flex items-center space-x-1.5 text-2xs text-slate-700 dark:text-slate-300 cursor-pointer select-none shrink-0"
                  title="关闭常驻 WebSocket 长连接，改为纯低频 HTTPS 短连接上报（平时 0 常驻连接；启用时无法使用 Web 终端等实时反向指令，可随时关闭恢复）"
                >
                  <input
                    type="checkbox"
                    checked={stealthNoTunnel}
                    onChange={(e) => setStealthNoTunnel(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-accent focus:ring-accent cursor-pointer h-3.5 w-3.5"
                  />
                  <span>关闭常驻连接 (0 常驻)</span>
                </label>
                <div className="flex items-center space-x-2 flex-1 min-w-0 sm:max-w-[260px]">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">伪装服务名</span>
                  <input
                    type="text"
                    placeholder="如: sys-metricsd，留空默认 qy-agent"
                    value={customServiceName}
                    onChange={(e) => setCustomServiceName(e.target.value.replace(/[^A-Za-z0-9._-]/g, ''))}
                    className="w-full glass-input rounded-md px-2 py-1 text-2xs font-mono text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-accent"
                  />
                </div>
              </div>
            )}

            <div className="flex justify-end space-x-2.5 pt-3 border-t border-slate-200/70 dark:border-white/10">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-lg glass-btn text-slate-700 dark:text-slate-300 font-medium cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={loading}
                className="px-5 py-2 rounded-lg bg-accent hover:bg-accent/85 disabled:opacity-50 text-white font-medium transition cursor-pointer shadow-xs"
              >
                {loading ? '正在保存...' : '确认保存'}
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
};
