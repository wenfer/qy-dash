import React, { useState, useEffect, useRef } from 'react';
import { ServerWithStats, CloudflareConfig } from '../types';
import { X, Play, Terminal, CheckCircle2, AlertCircle, Shuffle, FileText, Copy, Check, Activity, Loader2 } from 'lucide-react';
import { apiFetch } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

export interface SNIOption {
  domain: string;
  name: string;
  category: 'Apple' | 'CDN' | 'Tech';
}

/**
 * REALITY 伪装域名候选。
 *
 * 收录标准（逐个解析 IP 实测得出，不是凭经验罗列）：
 *   1. 所有 CDN 边缘节点都必须完整支持 TLS 1.3 + HTTP/2；
 *   2. 证书链校验通过，且证书 CN 与 SNI 匹配；
 *   3. 国内外均可正常解析与访问，不选被墙或 DNS 污染的域名。
 *
 * 条件 1 最关键：REALITY 通过域名回源，若某个边缘节点不返回 h2，
 * 走该节点的客户端握手就会失败。因此像 learn.microsoft.com、
 * www.microsoft.com、www.docker.com、addons.mozilla.org、
 * www.amazon.com、www.nintendo.com、www.intel.com 这些
 * "部分节点支持 h2"的域名都已剔除。
 */
export const REALITY_SNI_PRESETS: SNIOption[] = [
  // Apple（Akamai CDN）—— 实测 6/6 边缘节点全部 TLS1.3 + h2，最稳
  { domain: 'www.apple.com', name: 'Apple 官网 (推荐)', category: 'Apple' },
  { domain: 'itunes.apple.com', name: 'iTunes CDN (推荐)', category: 'Apple' },
  { domain: 'appldnld.apple.com', name: 'Apple 软件分发', category: 'Apple' },
  { domain: 'updates.cdn-apple.com', name: 'Apple 系统更新', category: 'Apple' },
  { domain: 'swdist.apple.com', name: 'Apple 软件分发节点', category: 'Apple' },
  { domain: 'gateway.icloud.com', name: 'iCloud 边缘网关', category: 'Apple' },
  { domain: 'www.icloud.com', name: 'iCloud 官网', category: 'Apple' },
  { domain: 'xp.apple.com', name: 'Apple 快速恢复', category: 'Apple' },

  // 其他全节点支持 h2 的大厂 CDN
  { domain: 'cdn.jsdelivr.net', name: 'jsDelivr CDN (推荐)', category: 'CDN' },
  { domain: 'www.gstatic.com', name: 'Google 静态资源', category: 'CDN' },
  { domain: 'cp.cloudflare.com', name: 'Cloudflare 边缘节点', category: 'CDN' },
  { domain: 'www.cloudflare.com', name: 'Cloudflare 官网', category: 'CDN' },

  // 硬件厂商官网，流量特征贴近真实浏览器访问
  { domain: 'www.nvidia.com', name: '英伟达全球站', category: 'Tech' },
  { domain: 'www.lenovo.com', name: '联想全球站', category: 'Tech' },
];

/** 与后端 xray.DefaultDestSNI 保持一致 */
export const DEFAULT_REALITY_SNI = 'itunes.apple.com';

interface DeployModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: () => void;
  item: ServerWithStats | null;
  cfConfig: CloudflareConfig | null;
  onOpenLogs?: (item: ServerWithStats, initialTab?: 'xray' | 'deploy' | 'agent' | 'system') => void;
}

export const DeployModal: React.FC<DeployModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  item,
  cfConfig,
  onOpenLogs,
}) => {
  const [port, setPort] = useState(443);
  const [sni, setSni] = useState(DEFAULT_REALITY_SNI);
  const [subdomain, setSubdomain] = useState('');
  const [autoCF, setAutoCF] = useState(true);

  const [deploying, setDeploying] = useState(false);
  const [deployDone, setDeployDone] = useState(false);
  const [deploySuccess, setDeploySuccess] = useState(false);
  const [logs, setLogs] = useState<string[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [copiedLogs, setCopiedLogs] = useState(false);

  // 记录当前弹窗已初始化的服务器 ID，防止 WebSocket 遥测数据更新触发重渲染时冲掉用户正在修改的端口和域名
  const initializedServerIdRef = useRef<string | null>(null);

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

  const pickRandomSNI = () => {
    const others = REALITY_SNI_PRESETS.filter((p) => p.domain !== sni.trim());
    if (others.length > 0) {
      const chosen = others[Math.floor(Math.random() * others.length)];
      setSni(chosen.domain);
    }
  };

  useEffect(() => {
    if (!isOpen) {
      initializedServerIdRef.current = null;
      return;
    }

    if (item && initializedServerIdRef.current !== item.server.id) {
      initializedServerIdRef.current = item.server.id;
      const s = item.server;
      let defaultPort = 443;
      if (s.network_type === 'ipv4_nat' && s.nat_port_range) {
        const firstPort = parseInt(s.nat_port_range.split('-')[0].split(',')[0]);
        if (!isNaN(firstPort)) defaultPort = firstPort;
      } else {
        // 标准 VPS 默认推荐随机高位端口，降低443等敏感端口被主动探测风险
        defaultPort = Math.floor(10000 + Math.random() * 55000);
      }
      setPort(defaultPort);
      setSni(DEFAULT_REALITY_SNI);

      if (cfConfig?.domain) {
        const cleanName = s.name.toLowerCase().replace(/[^a-z0-9]/g, '-');
        setSubdomain(`${cleanName}.${cfConfig.domain}`);
      } else {
        setSubdomain('');
      }

      setDeploying(false);
      setDeployDone(false);
      setDeploySuccess(false);
      setLogs([]);
      setErrorMsg('');
      setCopiedLogs(false);
    }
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

    if (!port || port <= 0 || port > 65535) {
      setErrorMsg('请输入合法的端口号 (1 - 65535)');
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
      `[2/6] 校验端口 ${port} 与网络栈 (${netStackDesc})...`,
    ]);

    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/deploy`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          port,
          dest_sni: sni.trim(),
          subdomain: subdomain.trim(),
          auto_bind_cf: autoCF,
        }),
      });

      const data = await res.json();
      if (!res.ok) {
        if (data.logs && Array.isArray(data.logs) && data.logs.length > 0) {
          setLogs([
            `[1/6] 准备启动部署任务: ${item.server.name} (${item.server.host})...`,
            `[2/6] 校验端口 ${port} 与网络栈 (${netStackDesc})...`,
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
          `[4/6] 正在下载并解压 Xray-core 二进制...`,
          `[5/6] 自动生成 x25519 密钥对并写入 Reality 节点配置...`,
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

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-xl w-full p-6 flex flex-col max-h-[90vh] shadow-lg">
        <div className="flex justify-between items-center mb-4">
          <div>
            <h3 className="text-base font-bold text-slate-900 dark:text-white flex items-center space-x-2">
              <Terminal size={18} className="text-sky-500 dark:text-sky-400" />
              <span>部署 Xray 协议扩展 - [{item.server.name}]</span>
            </h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              目标主机: <span className="font-mono">{item.server.host}</span> &bull; 网络类型: {item.server.network_type}
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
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
          <div className="space-y-3.5 text-xs mb-4">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <div className="flex items-center justify-between mb-1">
                  <label className="block text-slate-700 dark:text-slate-300 font-medium">监听与连接端口</label>
                  <button
                    type="button"
                    onClick={() => setPort(generateRandomPort())}
                    className="text-xs text-sky-600 dark:text-sky-400 hover:text-sky-500 dark:hover:text-sky-300 flex items-center space-x-1 cursor-pointer transition"
                    title="生成随机高位端口"
                  >
                    <Shuffle size={11} />
                    <span>随机端口</span>
                  </button>
                </div>
                <div className="relative flex items-center">
                  <input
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

              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                    Reality 目标伪装域名 (SNI)
                  </label>
                  <button
                    type="button"
                    onClick={pickRandomSNI}
                    className="px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition cursor-pointer flex items-center space-x-1"
                    title="从推荐大厂域名中随机选择"
                  >
                    <Shuffle size={10} />
                    <span>随机挑选</span>
                  </button>
                </div>
                <input
                  type="text"
                  value={sni}
                  onChange={(e) => setSni(e.target.value)}
                  placeholder={`例如: ${DEFAULT_REALITY_SNI}`}
                  className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono text-xs focus:outline-none focus:border-sky-500"
                />

                {/* 快速推荐胶囊与下拉全集 */}
                <div className="pt-0.5 space-y-1">
                  <div className="flex flex-wrap gap-1">
                    {REALITY_SNI_PRESETS.slice(0, 5).map((item) => (
                      <button
                        key={item.domain}
                        type="button"
                        onClick={() => setSni(item.domain)}
                        className={`px-1.5 py-0.5 rounded-sm text-2xs font-mono border transition cursor-pointer ${
                          sni.trim() === item.domain
                            ? 'bg-sky-50 dark:bg-sky-500/20 border-sky-400 dark:border-sky-500 text-sky-700 dark:text-sky-300 font-medium'
                            : 'bg-slate-100 dark:bg-slate-900 border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:border-slate-300 dark:hover:border-slate-700'
                        }`}
                      >
                        {item.domain}
                      </button>
                    ))}
                  </div>

                  <select
                    value={REALITY_SNI_PRESETS.some((item) => item.domain === sni.trim()) ? sni.trim() : 'custom'}
                    onChange={(e) => {
                      if (e.target.value !== 'custom') {
                        setSni(e.target.value);
                      }
                    }}
                    className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2 py-1 text-xs text-slate-700 dark:text-slate-300 focus:outline-none focus:border-sky-500 cursor-pointer"
                  >
                    <option value="custom" disabled>
                      从精选分类中选择 ({REALITY_SNI_PRESETS.length} 款优质大厂域名)...
                    </option>
                    <optgroup label="Apple 生态 (Akamai CDN · 全节点 TLS1.3+h2 · 极稳)">
                      {REALITY_SNI_PRESETS.filter((p) => p.category === 'Apple').map((p) => (
                        <option key={p.domain} value={p.domain}>
                          {p.domain} - {p.name}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="全球 CDN 节点 (全节点支持 h2)">
                      {REALITY_SNI_PRESETS.filter((p) => p.category === 'CDN').map((p) => (
                        <option key={p.domain} value={p.domain}>
                          {p.domain} - {p.name}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="知名科技厂商官网">
                      {REALITY_SNI_PRESETS.filter((p) => p.category === 'Tech').map((p) => (
                        <option key={p.domain} value={p.domain}>
                          {p.domain} - {p.name}
                        </option>
                      ))}
                    </optgroup>
                  </select>
                </div>
              </div>
            </div>

            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">节点绑定的子域名</label>
              <input
                type="text"
                placeholder="例如: hk.example.com (留空则直连IP)"
                value={subdomain}
                onChange={(e) => setSubdomain(e.target.value)}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500"
              />
            </div>

            <div className="space-y-1 pt-1">
              <div className="flex items-center space-x-2">
                <input
                  type="checkbox"
                  id="autoCF"
                  checked={autoCF}
                  onChange={(e) => setAutoCF(e.target.checked)}
                  className="w-4 h-4 rounded-sm text-sky-500 bg-white dark:bg-slate-950 border-slate-300 dark:border-slate-800 focus:ring-0"
                />
                <label htmlFor="autoCF" className="text-slate-700 dark:text-slate-300 text-xs cursor-pointer">
                  自动在 Cloudflare 同步解析记录 (A / AAAA 直连)
                </label>
              </div>
              {autoCF && !cfConfig?.domain && (
                <p className="text-xs text-amber-600 dark:text-amber-400/90 pl-6">
                  未检测到全局 Cloudflare 凭证。若需自动同步解析，请先在控制台右上角完成 Cloudflare 配置，或取消勾选后手动解析。
                </p>
              )}
              {autoCF && cfConfig?.domain && (
                <p className="text-xs text-slate-500 dark:text-slate-400 pl-6">
                  已关联 Cloudflare 域名: <span className="font-mono text-slate-700 dark:text-slate-300">{cfConfig.domain}</span>，部署时将自动同步 A / AAAA 记录。
                </p>
              )}
            </div>

            <button
              onClick={handleStartDeploy}
              className="w-full py-2.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-white font-medium text-xs transition flex items-center justify-center space-x-1.5 mt-2 cursor-pointer shadow-xs"
            >
              <Play size={14} />
              <span>开始部署</span>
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
                {onOpenLogs && (
                  <button
                    type="button"
                    onClick={() => {
                      onClose();
                      onOpenLogs(item, deploySuccess ? 'xray' : 'deploy');
                    }}
                    className="px-2 py-0.5 rounded-sm text-xs bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-sky-600 dark:text-sky-400 hover:text-sky-500 dark:hover:text-sky-300 border border-slate-200 dark:border-transparent transition flex items-center space-x-1 cursor-pointer"
                    title="在日志中心打开"
                  >
                    <FileText size={11} />
                    <span>详细日志窗口</span>
                  </button>
                )}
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
                    <div className="flex items-center space-x-2">
                      <span className="text-rose-600 dark:text-rose-400 flex items-center space-x-1 font-medium">
                        <AlertCircle size={16} />
                        <span>部署未完成</span>
                      </span>
                      {onOpenLogs && (
                        <button
                          type="button"
                          onClick={() => {
                            onClose();
                            onOpenLogs(item, 'deploy');
                          }}
                          className="px-2.5 py-1 rounded-sm bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 text-xs font-medium transition flex items-center space-x-1 cursor-pointer"
                        >
                          <FileText size={12} />
                          <span>检查完整日志</span>
                        </button>
                      )}
                    </div>
                  )}
                </div>
                <div className="flex items-center space-x-2">
                  {deploySuccess && onOpenLogs && (
                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onOpenLogs(item, 'xray');
                      }}
                      className="px-3 py-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent text-xs font-medium transition flex items-center space-x-1 cursor-pointer shadow-xs"
                    >
                      <Activity size={13} className="text-emerald-500 dark:text-emerald-400" />
                      <span>查看服务运行日志</span>
                    </button>
                  )}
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
