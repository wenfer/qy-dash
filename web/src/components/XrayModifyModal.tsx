import React, { useState, useEffect, useRef } from 'react';
import { ServerWithStats, XrayNode } from '../types';
import {
  X,
  Shuffle,
  CheckCircle2,
  AlertCircle,
  Loader2,
  Copy,
  Check,
  QrCode,
  Globe,
  SlidersHorizontal,
  Key,
  ShieldCheck,
} from 'lucide-react';
import { modifyXrayNode } from '../utils/api';
import { REALITY_SNI_PRESETS, DEFAULT_REALITY_SNI } from './DeployModal';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface XrayModifyModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: () => void;
  item: ServerWithStats | null;
  onShowQR?: (link: string, title: string) => void;
}

export const XrayModifyModal: React.FC<XrayModifyModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  item,
  onShowQR,
}) => {
  const [port, setPort] = useState<number>(443);
  const [sni, setSni] = useState<string>(DEFAULT_REALITY_SNI);
  const [regenerateKeys, setRegenerateKeys] = useState<boolean>(false);

  const [saving, setSaving] = useState<boolean>(false);
  const [errorMsg, setErrorMsg] = useState<string>('');
  const [successResult, setSuccessResult] = useState<{
    message: string;
    node: XrayNode;
    shareLink: string;
  } | null>(null);
  const [copiedLink, setCopiedLink] = useState<boolean>(false);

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
    // 随机推荐 10000 - 65000 高位端口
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
      setSuccessResult(null);
      setErrorMsg('');
      return;
    }

    if (item && initializedServerIdRef.current !== item.server.id) {
      initializedServerIdRef.current = item.server.id;
      setSuccessResult(null);
      setErrorMsg('');

      const currentNode = item.node;
      if (currentNode) {
        setPort(currentNode.listen_port || 443);
        setSni(currentNode.server_name || DEFAULT_REALITY_SNI);
      } else {
        setPort(443);
        setSni(DEFAULT_REALITY_SNI);
      }

      setRegenerateKeys(false); // 默认保留既有 UUID 和密钥对
    }
  }, [isOpen, item]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !item) return null;

  const { server: s, node } = item;
  const isNAT = s.network_type === 'ipv4_nat';

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');

    if (!port || isNaN(port) || port < 1 || port > 65535) {
      setErrorMsg('请输入合法的端口号 (1 - 65535)');
      return;
    }

    // NAT 端口范围校验
    if (isNAT && s.nat_port_range) {
      const parts = s.nat_port_range.split('-');
      if (parts.length === 2) {
        const min = parseInt(parts[0], 10);
        const max = parseInt(parts[1], 10);
        if (!isNaN(min) && !isNaN(max)) {
          if (port < min || port > max) {
            setErrorMsg(`当前服务器为 IPv4 NAT 架构，端口必须在分配区间 ${s.nat_port_range} 之内`);
            return;
          }
        }
      }
    }

    if (!sni.trim()) {
      setErrorMsg('请输入 Reality 伪装域名 (SNI)');
      return;
    }

    setSaving(true);
    try {
      const res = await modifyXrayNode(s.id, {
        port,
        dest_sni: sni.trim(),
        regenerate_keys: regenerateKeys,
      });

      setSuccessResult({
        message: res.message || 'Xray 节点配置已热更新并平滑重启成功',
        node: res.node,
        shareLink: res.share_link || res.node.share_link,
      });
      onSuccess();
    } catch (err: any) {
      setErrorMsg(err.message || '修改节点配置失败');
    } finally {
      setSaving(false);
    }
  };

  const handleCopyLink = () => {
    if (!successResult?.shareLink) return;
    navigator.clipboard.writeText(successResult.shareLink);
    setCopiedLink(true);
    setTimeout(() => setCopiedLink(false), 2000);
  };

  return (
    <div
      className="fixed inset-0 z-50 overflow-y-auto bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="relative w-full max-w-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden animate-in fade-in zoom-in-95 duration-150 shadow-lg">
        {/* Header */}
        <div className="p-5 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex items-center justify-between">
          <div className="flex items-center space-x-2.5">
            <SlidersHorizontal size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div>
              <h3 className="text-base font-bold text-slate-900 dark:text-white">修改 Xray 节点配置</h3>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                {s.name} (<span className="font-mono text-slate-700 dark:text-slate-300">{s.host}</span>)
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            disabled={saving}
            className="p-1.5 rounded-md text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* Success View */}
        {successResult ? (
          <div className="p-6 space-y-5">
            <div className="p-4 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 flex items-start space-x-3">
              <CheckCircle2 size={18} className="text-emerald-600 dark:text-emerald-400 shrink-0 mt-0.5" />
              <div className="space-y-1">
                <div className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                  {successResult.message}
                </div>
                <div className="text-xs text-slate-600 dark:text-slate-400">
                  新配置已通过 <code className="text-slate-800 dark:text-slate-300 font-mono">xray -test</code> 校验，防火墙放行规则已同步，服务热重载生效。
                </div>
              </div>
            </div>

            {/* Current Updated Summary */}
            <div className="bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-2 text-xs">
              <div className="grid grid-cols-2 gap-2">
                <div className="p-2 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/60">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 block">新监听端口</span>
                  <span className="font-mono text-slate-900 dark:text-white font-semibold">
                    :{successResult.node.listen_port}
                  </span>
                </div>
                <div className="p-2 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/60">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 block">伪装 SNI</span>
                  <span className="font-mono text-sky-600 dark:text-sky-400 truncate block">
                    {successResult.node.server_name}
                  </span>
                </div>
              </div>

              {successResult.node.domain && (
                <div className="p-2 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/60 font-mono truncate">
                  <span className="text-2xs text-slate-500 dark:text-slate-400 block">连接域名</span>
                  <span className="text-slate-800 dark:text-slate-200">{successResult.node.domain}</span>
                </div>
              )}
            </div>

            {/* Share Link Box */}
            <div className="space-y-2">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300 flex items-center justify-between">
                <span>更新后的客户端连接链接 (VLESS-Reality):</span>
                {regenerateKeys ? (
                  <span className="text-2xs text-amber-600 dark:text-amber-400">UUID 与密钥已重新生成，需重新导入客户端</span>
                ) : (
                  <span className="text-2xs text-emerald-600 dark:text-emerald-400">已保留原有 UUID 与私钥</span>
                )}
              </label>
              <div className="p-3 bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg font-mono text-xs text-sky-700 dark:text-sky-400 break-all select-all max-h-24 overflow-y-auto shadow-inner">
                {successResult.shareLink}
              </div>
            </div>

            {/* Action Buttons */}
            <div className="flex items-center justify-end space-x-2 pt-3 border-t border-slate-200 dark:border-slate-800">
              <button
                type="button"
                onClick={handleCopyLink}
                className="px-3.5 py-2 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                {copiedLink ? (
                  <>
                    <Check size={13} className="text-emerald-500 dark:text-emerald-400" />
                    <span>已复制链接</span>
                  </>
                ) : (
                  <>
                    <Copy size={13} />
                    <span>复制链接</span>
                  </>
                )}
              </button>

              {onShowQR && (
                <button
                  type="button"
                  onClick={() => {
                    onShowQR(successResult.shareLink, `${s.name} - ${successResult.node.server_name}`);
                  }}
                  className="px-3.5 py-2 rounded-lg bg-sky-50 dark:bg-sky-950/60 hover:bg-sky-100 dark:hover:bg-sky-900/80 border border-sky-300 dark:border-sky-800/60 text-xs font-semibold text-sky-700 dark:text-sky-300 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                >
                  <QrCode size={13} />
                  <span>扫码连接</span>
                </button>
              )}

              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 text-xs font-semibold text-white transition cursor-pointer shadow-xs"
              >
                完成
              </button>
            </div>
          </div>
        ) : (
          /* Form View */
          <form onSubmit={handleSubmit} className="p-6 space-y-5">
            {errorMsg && (
              <div className="p-3.5 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-700 dark:text-slate-300 flex items-start space-x-2">
                <AlertCircle size={16} className="text-rose-500 shrink-0 mt-0.5" />
                <div className="break-all font-medium text-rose-600 dark:text-rose-400">{errorMsg}</div>
              </div>
            )}

            {/* Port Setting */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">
                  监听端口
                </label>
                <button
                  type="button"
                  onClick={() => setPort(generateRandomPort())}
                  disabled={saving}
                  className="text-xs text-sky-600 dark:text-sky-400 hover:text-sky-500 dark:hover:text-sky-300 flex items-center space-x-1 cursor-pointer transition"
                >
                  <Shuffle size={11} />
                  <span>随机推荐端口</span>
                </button>
              </div>
              <input
                type="number"
                value={port || ''}
                onChange={(e) => setPort(parseInt(e.target.value, 10))}
                disabled={saving}
                placeholder="443"
                className="w-full px-3 py-2 bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg text-sm text-slate-900 dark:text-white placeholder-slate-400 focus:outline-none focus:border-sky-500 font-mono transition"
                min={1}
                max={65535}
              />
              {isNAT ? (
                <p className="text-xs text-amber-600 dark:text-amber-400/90 leading-tight">
                  当前为 NAT 主机，必须输入服务商分配的端口 (允许范围: {s.nat_port_range || '未配置'})
                </p>
              ) : (
                <p className="text-xs text-slate-500 leading-tight">
                  修改端口后，系统会自动更新远端 UFW/Firewalld/iptables 防火墙规则并重载服务。
                </p>
              )}
            </div>

            {/* Reality SNI Setting */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">
                  Reality 伪装域名 (ServerName / SNI)
                </label>
                <button
                  type="button"
                  onClick={pickRandomSNI}
                  disabled={saving}
                  className="text-xs text-sky-600 dark:text-sky-400 hover:text-sky-500 dark:hover:text-sky-300 flex items-center space-x-1 cursor-pointer transition"
                >
                  <Shuffle size={11} />
                  <span>换一个 SNI</span>
                </button>
              </div>
              <input
                type="text"
                value={sni}
                onChange={(e) => setSni(e.target.value)}
                disabled={saving}
                placeholder={DEFAULT_REALITY_SNI}
                className="w-full px-3 py-2 bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg text-sm text-slate-900 dark:text-white placeholder-slate-400 focus:outline-none focus:border-sky-500 font-mono transition"
              />

              {/* Quick Preset Tags */}
              <div className="pt-1">
                <div className="text-xs text-slate-500 mb-1.5">常用优质预设:</div>
                <div className="flex flex-wrap gap-1.5 max-h-20 overflow-y-auto">
                  {REALITY_SNI_PRESETS.map((p) => (
                    <button
                      key={p.domain}
                      type="button"
                      disabled={saving}
                      onClick={() => setSni(p.domain)}
                      className={`px-2 py-0.5 rounded-sm text-2xs font-medium border transition cursor-pointer ${
                        sni === p.domain
                          ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border-sky-400 dark:border-sky-700 font-medium'
                          : 'bg-slate-100 dark:bg-slate-950/60 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700 hover:text-slate-900 dark:hover:text-slate-300'
                      }`}
                    >
                      {p.name.split(' ')[0]} ({p.domain})
                    </button>
                  ))}
                </div>
              </div>
            </div>

            {/* Domain Info (Untouched) */}
            {node?.domain && (
              <div className="p-3 rounded-lg bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 flex items-center justify-between text-xs">
                <span className="text-slate-500 dark:text-slate-400 flex items-center space-x-1.5">
                  <Globe size={13} className="text-slate-400" />
                  <span>已绑定连接域名 (保持不变)</span>
                </span>
                <span className="font-mono text-slate-700 dark:text-slate-200">{node.domain}</span>
              </div>
            )}

            {/* Keypair Preservation Settings */}
            <div className="p-3.5 bg-slate-50/70 dark:bg-slate-950/80 border border-slate-200 dark:border-slate-800 rounded-lg space-y-2">
              <div className="flex items-start justify-between">
                <div className="flex items-center space-x-2">
                  <Key size={14} className={regenerateKeys ? 'text-amber-500 dark:text-amber-400' : 'text-emerald-500 dark:text-emerald-400'} />
                  <span className="text-xs font-medium text-slate-800 dark:text-slate-200">
                    客户端凭据与密钥策略
                  </span>
                </div>
                <span
                  className={`text-2xs font-semibold px-1.5 py-0.5 rounded-sm border ${
                    !regenerateKeys
                      ? 'bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                      : 'bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border-slate-200 dark:border-slate-700'
                  }`}
                >
                  {!regenerateKeys ? '保留现有凭据 (免重扫)' : '重新生成密钥'}
                </span>
              </div>

              <label className="flex items-start space-x-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer pt-1">
                <input
                  type="checkbox"
                  checked={!regenerateKeys}
                  onChange={(e) => setRegenerateKeys(!e.target.checked)}
                  disabled={saving}
                  className="mt-0.5 rounded-sm bg-white dark:bg-slate-900 border-slate-300 dark:border-slate-700 text-sky-500 focus:ring-0 focus:ring-offset-0"
                />
                <span className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  <strong className="text-slate-800 dark:text-slate-200">保留现有 UUID、ShortID 与 x25519 密钥对 (强烈推荐)</strong>
                  <br />
                  仅热更新监听端口或伪装 SNI，已导入的客户端（Shadowrocket/Clash/v2rayN）无需重新导入或扫码。若取消勾选，将重新生成密钥并使既有客户端失效。
                </span>
              </label>
            </div>

            {/* Footer Buttons */}
            <div className="flex items-center justify-end space-x-2.5 pt-3 border-t border-slate-200 dark:border-slate-800">
              <button
                type="button"
                onClick={onClose}
                disabled={saving}
                className="px-4 py-2 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-4 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-xs font-semibold text-white transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                {saving ? (
                  <>
                    <Loader2 size={13} className="animate-spin text-white" />
                    <span>正在热更新服务...</span>
                  </>
                ) : (
                  <>
                    <ShieldCheck size={13} />
                    <span>保存并热生效</span>
                  </>
                )}
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
};
