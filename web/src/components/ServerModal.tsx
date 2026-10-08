import React, { useState, useEffect } from 'react';
import { Server, NetworkType, AgentInstallInfo } from '../types';
import { X, Copy, Check, Terminal, Radio, Shield, Settings2, AlertCircle } from 'lucide-react';
import { apiFetch } from '../utils/api';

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
  // Mode tabs: 'agent' (C/S 架构, 命令行安装) or 'manual' (手动 SSH 配置)
  const [activeTab, setActiveTab] = useState<'agent' | 'manual'>('agent');

  // Agent C/S states
  const [installInfo, setInstallInfo] = useState<AgentInstallInfo | null>(null);
  const [customServerUrl, setCustomServerUrl] = useState('');
  const [customNodeName, setCustomNodeName] = useState('');
  const [copiedType, setCopiedType] = useState<'sh' | 'docker' | null>(null);

  // Manual / Edit states
  const [name, setName] = useState('');
  const [host, setHost] = useState('');
  const [port, setPort] = useState(22);
  const [user, setUser] = useState('root');
  const [authType, setAuthType] = useState<'password' | 'private_key' | 'agent'>('agent');
  const [credential, setCredential] = useState('');
  const [networkType, setNetworkType] = useState<NetworkType>('ipv4_only');
  const [natPortRange, setNatPortRange] = useState('');
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    if (!isOpen) return;

    if (initialServer) {
      setActiveTab('manual');
      setName(initialServer.name);
      setHost(initialServer.host);
      setPort(initialServer.ssh_port);
      setUser(initialServer.ssh_user);
      setAuthType(initialServer.auth_type);
      setNetworkType(initialServer.network_type);
      setNatPortRange(initialServer.nat_port_range || '');
      setCredential('');
    } else {
      setActiveTab('agent');
      setName('');
      setHost('');
      setPort(22);
      setUser('root');
      setAuthType('agent');
      setCredential('');
      setNetworkType('ipv4_only');
      setNatPortRange('');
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
          // Fallback if not loaded
          setInstallInfo({
            server_url: defaultOrigin,
            secret: 'qy-agent-token',
            install_cmd: `curl -fsSL ${defaultOrigin}/install.sh | bash -s -- --server ${defaultOrigin}`,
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

  const shellCommand = `curl -fsSL ${serverUrl}/install.sh | bash -s -- --server ${serverUrl} --secret ${secret}${nodeNameParam}`;
  const dockerCommand = `docker run -d --name qy-agent --restart always --net=host ghcr.io/wenfer/qy-xray:latest /app/qy-agent --server ${serverUrl} --secret ${secret}${nodeNameParam}`;

  const copyToClipboard = (text: string, type: 'sh' | 'docker') => {
    navigator.clipboard.writeText(text);
    setCopiedType(type);
    setTimeout(() => setCopiedType(null), 2500);
  };

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');

    if (networkType === 'ipv4_nat' && !natPortRange.trim()) {
      setErrorMsg('IPv4 NAT 类型的机器必须指定可用端口范围 (如 10000-10020)');
      return;
    }

    setLoading(true);
    try {
      const payload = {
        name,
        host,
        ssh_port: port,
        ssh_user: user,
        auth_type: authType,
        credential,
        network_type: networkType,
        nat_port_range: natPortRange,
      };

      const res = await apiFetch('/api/v1/servers', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });

      if (!res.ok) {
        const data = await res.json();
        throw new Error(data.error || '保存服务器失败');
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
    <div className="fixed inset-0 z-50 bg-slate-950/85 flex items-center justify-center p-4 backdrop-blur-sm">
      <div className="bg-slate-900 border border-slate-800 rounded-lg max-w-xl w-full p-6 relative shadow-2xl overflow-hidden">
        {/* Header */}
        <div className="flex justify-between items-center mb-4">
          <div className="flex items-center space-x-2.5">
            <div className="w-8 h-8 rounded-lg bg-slate-800 border border-slate-700 flex items-center justify-center text-sky-400">
              <Terminal size={17} />
            </div>
            <div>
              <h3 className="text-base font-bold text-white">
                {initialServer ? '编辑 VPS 节点' : '添加 VPS 监控节点'}
              </h3>
              <p className="text-[11px] text-slate-400">
                {initialServer
                  ? '修改节点网络属性与基础配置'
                  : '主流 C/S 客户端架构，命令行一键安装并自动注册'}
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-white p-1 rounded-lg hover:bg-slate-800 transition"
          >
            <X size={18} />
          </button>
        </div>

        {/* Tab Switcher (Only shown when creating new server) */}
        {!initialServer && (
          <div className="flex bg-slate-950 p-1 rounded-lg border border-slate-800 mb-5 text-xs font-medium">
            <button
              onClick={() => setActiveTab('agent')}
              className={`flex-1 py-1.5 px-3 rounded-md transition flex items-center justify-center space-x-1.5 cursor-pointer ${
                activeTab === 'agent'
                  ? 'bg-sky-500 text-white shadow'
                  : 'text-slate-400 hover:text-slate-200'
              }`}
            >
              <Terminal size={13} />
              <span>命令行一键安装 (推荐)</span>
            </button>
            <button
              onClick={() => setActiveTab('manual')}
              className={`flex-1 py-1.5 px-3 rounded-md transition flex items-center justify-center space-x-1.5 cursor-pointer ${
                activeTab === 'manual'
                  ? 'bg-slate-800 text-slate-200 shadow'
                  : 'text-slate-400 hover:text-slate-200'
              }`}
            >
              <Settings2 size={13} />
              <span>手动配置 / SSH 模式</span>
            </button>
          </div>
        )}

        {errorMsg && (
          <div className="mb-4 text-xs p-3 rounded-lg bg-slate-950 text-slate-200 border border-slate-800 flex items-center space-x-2">
            <AlertCircle size={15} className="text-rose-400 shrink-0" />
            <span>{errorMsg}</span>
          </div>
        )}

        {/* TAB 1: C/S 架构一键命令行安装 */}
        {activeTab === 'agent' && !initialServer && (
          <div className="space-y-4 text-xs">
            {/* Custom Inputs */}
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-slate-300 font-medium mb-1">
                  节点别名 (可选)
                </label>
                <input
                  type="text"
                  placeholder="留空自动使用机器主机名"
                  value={customNodeName}
                  onChange={(e) => setCustomNodeName(e.target.value)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white placeholder-slate-500 focus:outline-none focus:border-sky-500 text-xs"
                />
              </div>
              <div>
                <label className="block text-slate-300 font-medium mb-1">
                  服务端地址 (供 VPS 通信)
                </label>
                <input
                  type="text"
                  placeholder="http://vps-or-domain:2026"
                  value={customServerUrl}
                  onChange={(e) => setCustomServerUrl(e.target.value)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white font-mono placeholder-slate-500 focus:outline-none focus:border-sky-500 text-xs"
                />
              </div>
            </div>

            {/* Linux Systemd One-Click Install */}
            <div className="bg-slate-950 border border-slate-800/90 rounded-lg p-3.5 space-y-2">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-sky-400 flex items-center space-x-1.5">
                  <Terminal size={14} />
                  <span>Linux 原生安装命令 (Systemd 守护进程)</span>
                </span>
                <button
                  type="button"
                  onClick={() => copyToClipboard(shellCommand, 'sh')}
                  className="px-2.5 py-1 bg-sky-500 hover:bg-sky-600 text-white rounded-md text-[11px] font-medium transition flex items-center space-x-1 cursor-pointer"
                >
                  {copiedType === 'sh' ? (
                    <>
                      <Check size={12} />
                      <span>已复制!</span>
                    </>
                  ) : (
                    <>
                      <Copy size={12} />
                      <span>复制命令</span>
                    </>
                  )}
                </button>
              </div>
              <div className="bg-slate-900/90 border border-slate-800 rounded-md p-2.5 font-mono text-[11px] text-slate-300 break-all select-all leading-relaxed">
                {shellCommand}
              </div>
              <p className="text-[11px] text-slate-400">
                支持 Debian, Ubuntu, CentOS, Rocky, Alpine 等，全自动注册并常驻后台。
              </p>
            </div>

            {/* Docker Install Command */}
            <div className="bg-slate-950 border border-slate-800/90 rounded-lg p-3.5 space-y-2">
              <div className="flex items-center justify-between">
                <span className="font-semibold text-slate-300 flex items-center space-x-1.5">
                  <Shield size={14} className="text-slate-400" />
                  <span>Docker 容器运行命令 (可选)</span>
                </span>
                <button
                  type="button"
                  onClick={() => copyToClipboard(dockerCommand, 'docker')}
                  className="px-2.5 py-1 bg-slate-800 hover:bg-slate-700 text-slate-300 rounded-md text-[11px] font-medium transition flex items-center space-x-1 cursor-pointer"
                >
                  {copiedType === 'docker' ? (
                    <>
                      <Check size={12} />
                      <span>已复制!</span>
                    </>
                  ) : (
                    <>
                      <Copy size={12} />
                      <span>复制</span>
                    </>
                  )}
                </button>
              </div>
              <div className="bg-slate-900/90 border border-slate-800 rounded-md p-2.5 font-mono text-[11px] text-slate-400 break-all select-all leading-relaxed">
                {dockerCommand}
              </div>
            </div>

            {/* Live Listener Prompt */}
            <div className="p-3 bg-slate-950 border border-slate-800 rounded-lg flex items-center justify-between text-slate-300 text-xs">
              <div className="flex items-center space-x-2">
                <Radio size={14} className="text-emerald-400 shrink-0" />
                <span>正在等待客户端上线... 运行上方命令后节点将自动出现在列表。</span>
              </div>
              <button
                type="button"
                onClick={() => {
                  onSuccess();
                  onClose();
                }}
                className="text-[11px] font-semibold text-slate-400 hover:text-white underline cursor-pointer"
              >
                完成关闭
              </button>
            </div>
          </div>
        )}

        {/* TAB 2: 手动配置 / 编辑模式 */}
        {(activeTab === 'manual' || initialServer) && (
          <form onSubmit={handleManualSubmit} className="space-y-3.5 text-xs">
            <div>
              <label className="block text-slate-300 font-medium mb-1">服务器别名</label>
              <input
                type="text"
                required
                placeholder="例如: HK-BGP-01"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500"
              />
            </div>

            <div className="grid grid-cols-3 gap-3">
              <div className="col-span-2">
                <label className="block text-slate-300 font-medium mb-1">主机 IP 或域名</label>
                <input
                  type="text"
                  required
                  placeholder="1.2.3.4 或 hk.node.com"
                  value={host}
                  onChange={(e) => setHost(e.target.value)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500 font-mono"
                />
              </div>
              <div>
                <label className="block text-slate-300 font-medium mb-1">SSH 端口</label>
                <input
                  type="number"
                  required
                  value={port}
                  onChange={(e) => setPort(parseInt(e.target.value))}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500 font-mono"
                />
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-slate-300 font-medium mb-1">SSH 用户名</label>
                <input
                  type="text"
                  required
                  value={user}
                  onChange={(e) => setUser(e.target.value)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500 font-mono"
                />
              </div>
              <div>
                <label className="block text-slate-300 font-medium mb-1">连接与管理方式</label>
                <select
                  value={authType}
                  onChange={(e) => setAuthType(e.target.value as any)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500"
                >
                  <option value="agent">C/S 客户端监控 (Agent 自动上报)</option>
                  <option value="password">SSH 密码模式 (Password)</option>
                  <option value="private_key">SSH 私钥模式 (Private Key)</option>
                </select>
              </div>
            </div>

            {authType !== 'agent' && (
              <div>
                <label className="block text-slate-300 font-medium mb-1">
                  {authType === 'password' ? 'SSH 登录密码' : 'SSH 私钥内容'}
                </label>
                <textarea
                  required={!initialServer}
                  rows={2}
                  placeholder={initialServer ? '留空表示不修改原密码/私钥' : '输入 root 密码或粘贴私钥内容'}
                  value={credential}
                  onChange={(e) => setCredential(e.target.value)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white font-mono focus:outline-none focus:border-sky-500"
                />
              </div>
            )}

            <div>
              <label className="block text-slate-300 font-medium mb-1">网络类型</label>
              <select
                value={networkType}
                onChange={(e) => setNetworkType(e.target.value as NetworkType)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500"
              >
                <option value="ipv4_only">仅 IPv4 (IPv4 Only)</option>
                <option value="dual_stack">IPv4 & IPv6 双栈 (Dual-Stack)</option>
                <option value="ipv4_nat">IPv4 NAT (共享IP/端口映射)</option>
                <option value="ipv6_only">仅 IPv6 (IPv6 Only / 自动NAT64)</option>
              </select>
            </div>

            {networkType === 'ipv4_nat' && (
              <div className="bg-slate-950/60 border border-slate-800 rounded-lg p-3 space-y-1.5">
                <label className="block text-slate-300 font-medium">
                  NAT 可用端口范围 <span className="text-rose-400">*</span>
                </label>
                <input
                  type="text"
                  required
                  placeholder="例如: 10000-10020, 10050"
                  value={natPortRange}
                  onChange={(e) => setNatPortRange(e.target.value)}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white font-mono focus:outline-none focus:border-sky-500"
                />
                <p className="text-[11px] text-slate-400">
                  部署 Xray 节点时将强制限制端口必须在上述端口段内。
                </p>
              </div>
            )}

            <div className="flex justify-end space-x-2.5 pt-3 border-t border-slate-800">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 font-medium transition cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={loading}
                className="px-5 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-white font-medium transition cursor-pointer"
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
