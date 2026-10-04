import React, { useState, useEffect } from 'react';
import { Server, NetworkType } from '../types';
import { X } from 'lucide-react';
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
  const [name, setName] = useState('');
  const [host, setHost] = useState('');
  const [port, setPort] = useState(22);
  const [user, setUser] = useState('root');
  const [authType, setAuthType] = useState<'password' | 'private_key'>('password');
  const [credential, setCredential] = useState('');
  const [networkType, setNetworkType] = useState<NetworkType>('ipv4_only');
  const [natPortRange, setNatPortRange] = useState('');
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    if (initialServer) {
      setName(initialServer.name);
      setHost(initialServer.host);
      setPort(initialServer.ssh_port);
      setUser(initialServer.ssh_user);
      setAuthType(initialServer.auth_type);
      setNetworkType(initialServer.network_type);
      setNatPortRange(initialServer.nat_port_range || '');
      setCredential(''); // Leave empty for security unless editing
    } else {
      setName('');
      setHost('');
      setPort(22);
      setUser('root');
      setAuthType('password');
      setCredential('');
      setNetworkType('ipv4_only');
      setNatPortRange('');
    }
    setErrorMsg('');
  }, [initialServer, isOpen]);

  if (!isOpen) return null;

  const handleSubmit = async (e: React.FormEvent) => {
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
    <div className="fixed inset-0 z-50 bg-slate-950/85 flex items-center justify-center p-4">
      <div className="bg-slate-900 border border-slate-800 rounded-lg max-w-lg w-full p-6 relative">
        <div className="flex justify-between items-center mb-4">
          <h3 className="text-base font-bold text-white">
            {initialServer ? '编辑 VPS 服务器' : '添加 VPS 服务器'}
          </h3>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-white p-1 rounded hover:bg-slate-800 transition"
          >
            <X size={18} />
          </button>
        </div>

        {errorMsg && (
          <div className="mb-4 text-xs p-3 rounded-lg bg-rose-500/10 text-rose-400 border border-rose-500/20">
            {errorMsg}
          </div>
        )}

        <form onSubmit={handleSubmit} className="space-y-3.5 text-xs">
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
              <label className="block text-slate-300 font-medium mb-1">认证方式</label>
              <select
                value={authType}
                onChange={(e) => setAuthType(e.target.value as any)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-white focus:outline-none focus:border-sky-500"
              >
                <option value="password">密码 (Password)</option>
                <option value="private_key">私钥 (Private Key)</option>
              </select>
            </div>
          </div>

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
              className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 font-medium transition"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={loading}
              className="px-5 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-white font-medium transition"
            >
              {loading ? '正在保存...' : '确认保存'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
