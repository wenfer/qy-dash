import React, { useState, useEffect } from 'react';
import { Server, NetworkType, AgentInstallInfo } from '../types';
import { X, Copy, Check, Terminal, Radio, AlertCircle, Calendar, DollarSign, Store, Sparkles, AlertTriangle } from 'lucide-react';
import { apiFetch } from '../utils/api';
import { formatDateTime, formatRelativeTime } from '../utils/format';
import {
  BILLING_CYCLES,
  COMMON_CURRENCIES,
  COMMON_PROVIDERS,
  calculateNextDueDate,
  getRenewalInfo,
} from '../utils/billing';

interface ServerModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: () => void;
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
  const [copiedType, setCopiedType] = useState<'sh' | 'docker' | null>(null);
  const [shTool, setShTool] = useState<'curl' | 'wget'>('curl');

  // Edit states
  const [name, setName] = useState('');
  const [networkType, setNetworkType] = useState<NetworkType>('ipv4_only');
  const [natPortRange, setNatPortRange] = useState('');
  // VPS 商家与账单续费字段
  const [provider, setProvider] = useState('');
  const [billingPrice, setBillingPrice] = useState<string>('');
  const [billingCurrency, setBillingCurrency] = useState('USD');
  const [billingCycle, setBillingCycle] = useState('annually');
  const [billingStartAt, setBillingStartAt] = useState('');
  const [expiresAt, setExpiresAt] = useState('');
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    if (!isOpen) return;

    if (initialServer) {
      setName(initialServer.name);
      setNetworkType(initialServer.network_type);
      setNatPortRange(initialServer.nat_port_range || '');
      setProvider(initialServer.provider || '');
      setBillingPrice(
        initialServer.billing_price !== undefined && initialServer.billing_price !== null
          ? String(initialServer.billing_price)
          : ''
      );
      setBillingCurrency(initialServer.billing_currency || 'USD');
      setBillingCycle(initialServer.billing_cycle || 'annually');
      setBillingStartAt(initialServer.billing_start_at ? initialServer.billing_start_at.slice(0, 10) : '');
      setExpiresAt(initialServer.expires_at ? initialServer.expires_at.slice(0, 10) : '');
    } else {
      setName('');
      setNetworkType('ipv4_only');
      setNatPortRange('');
      setProvider('');
      setBillingPrice('');
      setBillingCurrency('USD');
      setBillingCycle('annually');
      setBillingStartAt('');
      setExpiresAt('');
      setCustomNodeName('');

      // Fetch Agent Install Info
      const defaultOrigin = window.location.origin;
      setCustomServerUrl(defaultOrigin);

      apiFetch('/api/v1/agent/install-info')
        .then((res) => (res.ok ? res.json() : null))
        .then((data: AgentInstallInfo | null) => {
          if (data) {
            setInstallInfo(data);
            if (data.server_url) {
              setCustomServerUrl(data.server_url);
            }
          }
        })
        .catch(() => {
          setInstallInfo({
            server_url: defaultOrigin,
            secret: 'qy-agent-token',
            install_cmd: `curl -fsSL ${defaultOrigin}/install.sh | sh -s -- --server ${defaultOrigin}`,
            docker_cmd: `docker run -d --name qy-agent --restart always --net=host ghcr.io/wenfer/qy-xray:latest /app/qy-agent --server ${defaultOrigin}`,
          });
        });
    }
    setErrorMsg('');
  }, [initialServer, isOpen]);

  if (!isOpen) return null;

  // Build real-time install command based on user inputs
  const serverUrl = customServerUrl.trim() || window.location.origin;
  const secret = installInfo?.secret || '';
  const nodeNameParam = customNodeName.trim() ? ` --name "${customNodeName.trim()}"` : '';

  const shellCurlCommand = `curl -fsSL ${serverUrl}/install.sh | sh -s -- --server ${serverUrl} --secret ${secret}${nodeNameParam}`;
  const shellWgetCommand = `wget -qO- ${serverUrl}/install.sh | sh -s -- --server ${serverUrl} --secret ${secret}${nodeNameParam}`;
  const activeShellCommand = shTool === 'curl' ? shellCurlCommand : shellWgetCommand;
  const dockerCommand = `docker run -d --name qy-agent --restart always --net=host ghcr.io/wenfer/qy-xray:latest /app/qy-agent --server ${serverUrl} --secret ${secret}${nodeNameParam}`;

  const copyToClipboard = (text: string, type: 'sh' | 'docker') => {
    navigator.clipboard.writeText(text);
    setCopiedType(type);
    setTimeout(() => setCopiedType(null), 2500);
  };

  const handleAutoCalculateExpires = () => {
    if (!billingStartAt) {
      setErrorMsg('请先选择计费起始日期再进行自动推算');
      return;
    }
    const calculated = calculateNextDueDate(billingStartAt, billingCycle);
    if (calculated) {
      setExpiresAt(calculated);
      setErrorMsg('');
    } else {
      setErrorMsg('无法根据当前周期推算到期时间');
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

    setLoading(true);
    try {
      const payload = {
        name: name.trim(),
        network_type: networkType,
        nat_port_range: natPortRange.trim(),
        provider: provider.trim(),
        billing_price: billingPrice.trim() ? parseFloat(billingPrice) : 0,
        billing_currency: billingCurrency.trim().toUpperCase(),
        billing_cycle: billingCycle,
        billing_start_at: billingStartAt ? `${billingStartAt}T00:00:00Z` : null,
        expires_at: expiresAt ? `${expiresAt}T00:00:00Z` : null,
      };

      const res = await apiFetch(`/api/v1/servers/${initialServer.id}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });

      if (!res.ok) {
        const data = await res.json();
        throw new Error(data.error || '更新服务器失败');
      }

      onSuccess();
      onClose();
    } catch (err: any) {
      setErrorMsg(err.message || '网络请求错误');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-xl w-full max-h-[92vh] flex flex-col p-6 relative overflow-hidden shadow-lg">
        {/* Header */}
        <div className="flex justify-between items-center mb-4">
          <div className="flex items-center space-x-2.5">
            <Terminal size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div>
              <h3 className="text-base font-bold text-slate-900 dark:text-white">
                {initialServer ? '编辑主机' : '添加主机'}
              </h3>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            title="关闭"
            aria-label="关闭"
          >
            <X size={18} />
          </button>
        </div>

        {errorMsg && (
          <div className="mb-4 text-xs p-3 rounded-lg bg-rose-50 dark:bg-slate-950 text-rose-700 dark:text-slate-200 border border-rose-200 dark:border-slate-800 flex items-center space-x-2">
            <AlertCircle size={15} className="text-rose-500 dark:text-rose-400 shrink-0" />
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
                  className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 text-xs"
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
                  className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white placeholder-slate-400 dark:placeholder-slate-500 focus:outline-none focus:border-sky-500 text-xs"
                />
              </div>
            </div>

            {/* Shell Command */}
            <div className="space-y-1.5">
              <div className="flex justify-between items-center text-slate-700 dark:text-slate-300">
                <div className="flex items-center space-x-2">
                  <span className="font-medium flex items-center space-x-1.5 text-xs">
                    <Terminal size={13} className="text-sky-500 dark:text-sky-400" />
                    <span>Linux 一键安装</span>
                  </span>
                  <div className="flex items-center bg-slate-100 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded p-0.5 text-[10px]">
                    <button
                      type="button"
                      onClick={() => setShTool('curl')}
                      className={`px-2 py-0.5 rounded transition-colors cursor-pointer ${
                        shTool === 'curl'
                          ? 'bg-sky-500/10 dark:bg-sky-500/20 text-sky-600 dark:text-sky-400 font-medium'
                          : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                      }`}
                    >
                      curl (通用)
                    </button>
                    <button
                      type="button"
                      onClick={() => setShTool('wget')}
                      className={`px-2 py-0.5 rounded transition-colors cursor-pointer ${
                        shTool === 'wget'
                          ? 'bg-sky-500/10 dark:bg-sky-500/20 text-sky-600 dark:text-sky-400 font-medium'
                          : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                      }`}
                    >
                      wget (Alpine / 精简版)
                    </button>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => copyToClipboard(activeShellCommand, 'sh')}
                  className="text-sky-600 dark:text-sky-400 hover:text-sky-700 dark:hover:text-sky-300 flex items-center space-x-1 text-[11px] cursor-pointer"
                >
                  {copiedType === 'sh' ? (
                    <>
                      <Check size={12} className="text-emerald-500 dark:text-emerald-400" />
                      <span className="text-emerald-600 dark:text-emerald-400 font-medium">已复制命令</span>
                    </>
                  ) : (
                    <>
                      <Copy size={12} />
                      <span>复制</span>
                    </>
                  )}
                </button>
              </div>
              <div className="bg-slate-50 dark:bg-slate-900/90 border border-slate-200 dark:border-slate-800 rounded-md p-2.5 font-mono text-[11px] text-slate-800 dark:text-slate-300 break-all select-all leading-relaxed">
                {activeShellCommand}
              </div>
            </div>

            {/* Docker Command */}
            <div className="space-y-1.5">
              <div className="flex justify-between items-center text-slate-700 dark:text-slate-300">
                <span className="font-medium flex items-center space-x-1.5">
                  <Terminal size={13} className="text-emerald-500 dark:text-emerald-400" />
                  <span>Docker 运行命令 (可选)</span>
                </span>
                <button
                  type="button"
                  onClick={() => copyToClipboard(dockerCommand, 'docker')}
                  className="text-sky-600 dark:text-sky-400 hover:text-sky-700 dark:hover:text-sky-300 flex items-center space-x-1 text-[11px] cursor-pointer"
                >
                  {copiedType === 'docker' ? (
                    <>
                      <Check size={12} className="text-emerald-500 dark:text-emerald-400" />
                      <span className="text-emerald-600 dark:text-emerald-400 font-medium">已复制命令</span>
                    </>
                  ) : (
                    <>
                      <Copy size={12} />
                      <span>复制</span>
                    </>
                  )}
                </button>
              </div>
              <div className="bg-slate-50 dark:bg-slate-900/90 border border-slate-200 dark:border-slate-800 rounded-md p-2.5 font-mono text-[11px] text-slate-600 dark:text-slate-400 break-all select-all leading-relaxed">
                {dockerCommand}
              </div>
            </div>

            {/* Live Listener Prompt */}
            <div className="p-3 bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg flex items-center justify-between text-slate-700 dark:text-slate-300 text-xs">
              <div className="flex items-center space-x-2">
                <Radio size={14} className="text-emerald-500 dark:text-emerald-400 shrink-0" />
                <span>等待探针上线...</span>
              </div>
              <button
                type="button"
                onClick={() => {
                  onSuccess();
                  onClose();
                }}
                className="px-3 py-1 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent text-xs font-medium transition cursor-pointer shadow-sm"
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
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white focus:outline-none focus:border-sky-500"
              />
            </div>

            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                主机通信地址 <span className="text-slate-400 dark:text-slate-500 font-normal">(由探针自动上报)</span>
              </label>
              <div className="w-full bg-slate-50 dark:bg-slate-950/70 border border-slate-200 dark:border-slate-800/80 rounded-lg px-3 py-2 text-slate-600 dark:text-slate-400 font-mono select-all">
                {initialServer.host}
              </div>
            </div>

            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                最后上报时间 <span className="text-slate-400 dark:text-slate-500 font-normal">(实时在线状态)</span>
              </label>
              <div className="w-full bg-slate-50 dark:bg-slate-950/70 border border-slate-200 dark:border-slate-800/80 rounded-lg px-3 py-2 text-slate-700 dark:text-slate-300 font-mono text-xs flex items-center justify-between">
                <span>{initialServer.last_reported_at ? formatDateTime(initialServer.last_reported_at) : '从未上报'}</span>
                {initialServer.last_reported_at && (
                  <span className="text-slate-500 dark:text-slate-400 text-[11px]">
                    ({formatRelativeTime(initialServer.last_reported_at)})
                  </span>
                )}
              </div>
            </div>

            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">网络类型</label>
              <select
                value={networkType}
                onChange={(e) => setNetworkType(e.target.value as NetworkType)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white focus:outline-none focus:border-sky-500"
              >
                <option value="ipv4_only">仅 IPv4 (IPv4 Only)</option>
                <option value="dual_stack">IPv4 & IPv6 双栈 (Dual-Stack)</option>
                <option value="ipv4_nat">IPv4 NAT (共享IP/端口映射)</option>
                <option value="ipv6_only">仅 IPv6 (IPv6 Only / 自动NAT64)</option>
              </select>
            </div>

            {networkType === 'ipv4_nat' && (
              <div className="bg-slate-50 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg p-3 space-y-1.5">
                <label className="block text-slate-700 dark:text-slate-300 font-medium">
                  NAT 可用端口范围 <span className="text-rose-500 dark:text-rose-400">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="例如: 10000-10020, 10050"
                  value={natPortRange}
                  onChange={(e) => setNatPortRange(e.target.value)}
                  className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500"
                />
                <p className="text-[11px] text-slate-500 dark:text-slate-400">
                  部署 Xray 节点时将强制限制端口必须在上述端口段内。
                </p>
              </div>
            )}

            {/* VPS 商家与账单续费管理 */}
            <div className="bg-slate-50/70 dark:bg-slate-950/50 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-3">
              <div className="flex items-center justify-between pb-1 border-b border-slate-200/80 dark:border-slate-800/60">
                <div className="flex items-center space-x-1.5 font-semibold text-slate-800 dark:text-slate-200">
                  <Store size={14} className="text-sky-500 dark:text-sky-400" />
                  <span>VPS 商家与账单续费</span>
                </div>
                <span className="text-[10px] text-slate-500 dark:text-slate-400">
                  到期前 7 天自动亮起预警提醒
                </span>
              </div>

              {/* 商家 Provider */}
              <div>
                <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                  服务商 / 商家名称
                </label>
                <input
                  type="text"
                  list="vps-provider-list"
                  placeholder="如: 搬瓦工 BandwagonHost, RackNerd, DMIT..."
                  value={provider}
                  onChange={(e) => setProvider(e.target.value)}
                  className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-sky-500"
                />
                <datalist id="vps-provider-list">
                  {COMMON_PROVIDERS.map((p) => (
                    <option key={p} value={p} />
                  ))}
                </datalist>
              </div>

              {/* 价格与币种 & 账单周期 */}
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    续费价格与币种
                  </label>
                  <div className="flex rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 focus-within:border-sky-500 focus-within:ring-1 focus-within:ring-sky-500">
                    <select
                      value={billingCurrency}
                      onChange={(e) => setBillingCurrency(e.target.value)}
                      className="bg-transparent pl-2.5 pr-1 py-1.5 text-slate-700 dark:text-slate-300 border-r border-slate-200 dark:border-slate-800 font-medium text-xs focus:outline-none cursor-pointer"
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
                    onChange={(e) => {
                      const nextCycle = e.target.value;
                      setBillingCycle(nextCycle);
                      if (billingStartAt && nextCycle !== 'once') {
                        const nextDue = calculateNextDueDate(billingStartAt, nextCycle);
                        if (nextDue) setExpiresAt(nextDue);
                      }
                    }}
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-sky-500"
                  >
                    {BILLING_CYCLES.map((c) => (
                      <option key={c.value} value={c.value}>
                        {c.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {/* 起算日期 & 到期时间 */}
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    计费起算 / 上次续费日
                  </label>
                  <input
                    type="date"
                    value={billingStartAt}
                    onChange={(e) => {
                      const nextStart = e.target.value;
                      setBillingStartAt(nextStart);
                      if (nextStart && billingCycle && billingCycle !== 'once') {
                        const nextDue = calculateNextDueDate(nextStart, billingCycle);
                        if (nextDue) setExpiresAt(nextDue);
                      }
                    }}
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-sky-500"
                  />
                </div>

                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label className="text-slate-700 dark:text-slate-300 font-medium">
                      到期时间 (下次续费)
                    </label>
                    {billingStartAt && billingCycle !== 'once' && (
                      <button
                        type="button"
                        onClick={handleAutoCalculateExpires}
                        className="text-[11px] text-sky-600 dark:text-sky-400 hover:underline flex items-center gap-0.5 cursor-pointer"
                        title="按起算日期与周期自动顺推计算"
                      >
                        <Sparkles size={11} />
                        <span>自动顺推</span>
                      </button>
                    )}
                  </div>
                  <input
                    type="date"
                    value={expiresAt}
                    onChange={(e) => setExpiresAt(e.target.value)}
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-slate-900 dark:text-white focus:outline-none focus:border-sky-500"
                  />
                </div>
              </div>

              {/* 续费状态实时预览反馈 */}
              {renewalInfo && renewalInfo.hasExpiry && (
                <div
                  className={`p-2.5 rounded-lg border text-xs flex items-center justify-between ${
                    renewalInfo.status === 'expired'
                      ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-800 dark:text-rose-300 border-rose-200 dark:border-rose-900/60'
                      : renewalInfo.isWarning
                      ? 'bg-amber-50 dark:bg-amber-950/40 text-amber-800 dark:text-amber-300 border-amber-200 dark:border-amber-900/60'
                      : 'bg-emerald-50/70 dark:bg-emerald-950/30 text-emerald-800 dark:text-emerald-300 border-emerald-200 dark:border-emerald-900/40'
                  }`}
                >
                  <div className="flex items-center space-x-1.5">
                    {renewalInfo.isWarning ? (
                      <AlertTriangle size={13} className="shrink-0 text-amber-600 dark:text-amber-400" />
                    ) : (
                      <Calendar size={13} className="shrink-0 text-emerald-600 dark:text-emerald-400" />
                    )}
                    <span>
                      {renewalInfo.status === 'expired' && <strong>已逾期：</strong>}
                      {renewalInfo.status === 'today' && <strong>续费提醒：</strong>}
                      {renewalInfo.status === 'warning' && <strong>提前7天预警生效：</strong>}
                      {renewalInfo.status === 'normal' && <span>续费状态正常：</span>}
                      {renewalInfo.badgeText} ({renewalInfo.dateFormatted})
                    </span>
                  </div>
                  {renewalInfo.isWarning && (
                    <span className="text-[10px] font-semibold uppercase px-1.5 py-0.5 rounded bg-amber-200/60 dark:bg-amber-800/50">
                      需续费
                    </span>
                  )}
                </div>
              )}
            </div>

            <div className="flex justify-end space-x-2.5 pt-3 border-t border-slate-200 dark:border-slate-800">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-sm"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={loading}
                className="px-5 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-white font-medium transition cursor-pointer shadow-sm"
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
