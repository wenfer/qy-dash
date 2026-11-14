import React, { useState, useEffect, useCallback } from 'react';
import {
  CloudflareConfig,
  CloudflareTokenVerifyResult,
  DDNSStatus,
  DDNSSyncResult,
} from '../types';
import {
  X,
  CheckCircle2,
  AlertCircle,
  ShieldCheck,
  Loader2,
  Globe,
  Check,
  RefreshCw,
} from 'lucide-react';
import { apiFetch } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

/** 巡检间隔可选项（秒）。值受后端 min/max 约束。 */
const INTERVAL_OPTIONS = [
  { value: 30, label: '30 秒' },
  { value: 60, label: '1 分钟' },
  { value: 300, label: '5 分钟' },
  { value: 900, label: '15 分钟' },
  { value: 3600, label: '1 小时' },
];

interface CloudflareModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: (cfg: CloudflareConfig) => void;
  initialConfig: CloudflareConfig | null;
}

export const CloudflareModal: React.FC<CloudflareModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  initialConfig,
}) => {
  const [token, setToken] = useState('');
  const [domain, setDomain] = useState('');
  const [zoneId, setZoneId] = useState('');
  const [saving, setSaving] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [verifyResult, setVerifyResult] = useState<CloudflareTokenVerifyResult | null>(null);
  const [statusMsg, setStatusMsg] = useState<{ type: 'success' | 'error'; text: string } | null>(
    null
  );

  // IP 自动维护 (DDNS)
  const [ddnsStatus, setDdnsStatus] = useState<DDNSStatus | null>(null);
  const [ddnsEnabled, setDdnsEnabled] = useState(false);
  const [ddnsInterval, setDdnsInterval] = useState(30);
  const [ddnsLoading, setDdnsLoading] = useState(false);
  const [syncingNow, setSyncingNow] = useState(false);
  const [ddnsSyncMsg, setDdnsSyncMsg] = useState<{ type: 'success' | 'error'; text: string } | null>(
    null
  );

  const loadDdnsStatus = useCallback(async () => {
    try {
      const res = await apiFetch('/api/v1/ddns');
      const data: DDNSStatus = await res.json();
      setDdnsStatus(data);
      setDdnsEnabled(data.enabled);
      setDdnsInterval(data.interval || 30);
    } catch {
      // 状态读取失败不应阻断 Cloudflare 配置本身，静默降级即可
    }
  }, []);

  useEffect(() => {
    if (isOpen) {
      void loadDdnsStatus();
    }
  }, [isOpen, loadDdnsStatus]);

  useEffect(() => {
    if (initialConfig) {
      setToken(initialConfig.api_token || '');
      setDomain(initialConfig.domain || initialConfig.zone_name || '');
      setZoneId(initialConfig.zone_id || '');
    } else {
      setToken('');
      setDomain('');
      setZoneId('');
    }
    setVerifyResult(null);
    setStatusMsg(null);
    setDdnsSyncMsg(null);
  }, [initialConfig, isOpen]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen) return null;

  const persistDdns = async (enabled: boolean, interval: number) => {
    setDdnsLoading(true);
    setDdnsSyncMsg(null);
    try {
      await apiFetch('/api/v1/ddns', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled, interval }),
      });
      setDdnsEnabled(enabled);
      await loadDdnsStatus();
      setDdnsSyncMsg({
        type: 'success',
        text: enabled ? 'IP 自动维护已开启，将持续跟踪节点 IP 变化' : 'IP 自动维护已关闭',
      });
    } catch (err: any) {
      setDdnsSyncMsg({ type: 'error', text: err.message || '保存自动维护设置失败' });
      // 回滚开关，避免 UI 与后端状态不一致
      await loadDdnsStatus();
    } finally {
      setDdnsLoading(false);
    }
  };

  const handleToggleDDNS = () => {
    void persistDdns(!ddnsEnabled, ddnsInterval);
  };

  const handleSyncNow = async () => {
    setSyncingNow(true);
    setDdnsSyncMsg(null);
    try {
      const res = await apiFetch('/api/v1/ddns/sync', { method: 'POST' });
      const data: DDNSSyncResult = await res.json();
      const changed = data.changed ?? 0;
      const failed = data.failed ?? 0;
      const checked = data.checked ?? 0;
      setDdnsSyncMsg({
        type: failed > 0 ? 'error' : 'success',
        text: `巡检 ${checked} 个节点，更新 ${changed} 个${failed > 0 ? `，失败 ${failed} 个` : ''}`,
      });
      await loadDdnsStatus();
    } catch (err: any) {
      setDdnsSyncMsg({ type: 'error', text: err.message || '同步失败' });
    } finally {
      setSyncingNow(false);
    }
  };

  const handleVerify = async () => {
    const targetToken = token.trim();
    if (!targetToken && !initialConfig?.api_token) {
      setStatusMsg({ type: 'error', text: '请先填写 Cloudflare API Token 再进行验证' });
      return;
    }

    setVerifying(true);
    setStatusMsg(null);
    try {
      const res = await apiFetch('/api/v1/settings/cloudflare/verify', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          api_token: targetToken,
          domain: domain.trim(),
        }),
      });

      const data: CloudflareTokenVerifyResult = await res.json();
      setVerifyResult(data);

      if (data.valid) {
        if (data.zone_id) {
          setZoneId(data.zone_id);
        }
        if (!domain.trim() && data.zones && data.zones.length === 1) {
          setDomain(data.zones[0].name);
          setZoneId(data.zones[0].id);
        }
      }
    } catch (err: any) {
      setVerifyResult({
        valid: false,
        message: err.message || '网络请求错误，无法连接验证端点',
      });
    } finally {
      setVerifying(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setStatusMsg(null);

    try {
      const res = await apiFetch('/api/v1/settings/cloudflare', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          api_token: token.trim(),
          domain: domain.trim(),
          zone_id: zoneId.trim(),
        }),
      });

      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || 'Cloudflare 校验保存失败');
      }

      const updatedCfg: CloudflareConfig = {
        api_token: token.trim(),
        zone_id: data.zone_id || zoneId.trim() || '',
        zone_name: data.zone_name || domain.trim(),
        domain: data.domain || domain.trim(),
      };

      setStatusMsg({
        type: 'success',
        text: `配置保存成功！已关联 Zone: ${data.zone_id || zoneId.trim() || domain.trim() || '已生效'}`,
      });
      onSuccess(updatedCfg);
      setTimeout(() => {
        onClose();
      }, 1000);
    } catch (err: any) {
      setStatusMsg({
        type: 'error',
        text: err.message || '网络请求错误',
      });
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg max-w-lg w-full p-6 relative shadow-lg dark:shadow-[0_4px_20px_rgba(0,0,0,0.5)] animate-in fade-in zoom-in-95 duration-150">
        <div className="flex justify-between items-center mb-4">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-white">Cloudflare API 配置</h3>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {statusMsg && (
          <div
            className={`mb-4 text-xs p-3 rounded-lg flex items-center space-x-2 border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 ${
              statusMsg.type === 'success'
                ? 'text-emerald-700 dark:text-emerald-400 font-medium'
                : 'text-rose-600 dark:text-rose-400 font-medium'
            }`}
          >
            {statusMsg.type === 'success' ? (
              <CheckCircle2 size={16} className="shrink-0 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <AlertCircle size={16} className="shrink-0 text-rose-600 dark:text-rose-400" />
            )}
            <span>{statusMsg.text}</span>
          </div>
        )}

        <form onSubmit={handleSave} className="space-y-4 text-xs">
          {/* Token Input with Validation Action */}
          <div>
            <div className="flex items-center justify-between mb-1.5">
              <label className="text-slate-700 dark:text-slate-300 font-semibold">
                Cloudflare API Token
              </label>
              <button
                type="button"
                onClick={handleVerify}
                disabled={verifying}
                className="inline-flex items-center space-x-1 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-sky-600 dark:text-sky-400 disabled:opacity-50 transition border border-slate-300 dark:border-slate-700/80 cursor-pointer shadow-xs"
                title="向 Cloudflare API 发起鉴权以验证有效性"
              >
                {verifying ? (
                  <>
                    <Loader2 size={12} className="animate-spin shrink-0" />
                    <span>正在验证...</span>
                  </>
                ) : (
                  <>
                    <ShieldCheck size={12} className="shrink-0" />
                    <span>验证 Token</span>
                  </>
                )}
              </button>
            </div>
            <input
              type="password"
              required
              placeholder="需具备 Zone.DNS 编辑权限的 API Token"
              value={token}
              onChange={(e) => {
                setToken(e.target.value);
                setVerifyResult(null);
              }}
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500 shadow-xs"
            />
            <p className="text-2xs text-slate-500 mt-1">
              权限建议: 账户资源 &gt; 区域 (Zone) &gt; DNS &gt; 编辑 (Edit)
            </p>
          </div>

          {/* Verification Result Feedback Card */}
          {verifying && (
            <div className="bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 flex items-center space-x-2 text-slate-600 dark:text-slate-400">
              <Loader2 size={14} className="animate-spin text-sky-500 shrink-0" />
              <span>正在向 Cloudflare API 校验 Token 鉴权状态并检索托管 Zone...</span>
            </div>
          )}

          {verifyResult && !verifying && (
            <div
              className={`rounded-lg p-3 border text-xs space-y-2 bg-slate-50 dark:bg-slate-950 ${
                verifyResult.valid
                  ? 'border-emerald-200 dark:border-emerald-900/60 text-slate-800 dark:text-slate-300'
                  : 'border-rose-200 dark:border-rose-900/60 text-rose-800 dark:text-rose-300'
              }`}
            >
              <div className="flex items-center justify-between">
                <div className="flex items-center space-x-1.5 font-semibold">
                  {verifyResult.valid ? (
                    <>
                      <CheckCircle2 size={14} className="text-emerald-600 dark:text-emerald-400 shrink-0" />
                      <span className="text-emerald-700 dark:text-emerald-400">Token 验证通过 (状态: {verifyResult.status || 'active'})</span>
                    </>
                  ) : (
                    <>
                      <AlertCircle size={14} className="text-rose-600 dark:text-rose-400 shrink-0" />
                      <span className="text-rose-700 dark:text-rose-400">Token 验证失败</span>
                    </>
                  )}
                </div>
                {verifyResult.id && (
                  <span className="text-2xs font-mono text-slate-500">
                    ID: {verifyResult.id}
                  </span>
                )}
              </div>

              {!verifyResult.valid && (
                <div className="text-xs text-rose-700 dark:text-slate-400 break-all mt-1">
                  {verifyResult.message}
                </div>
              )}

              {verifyResult.valid && (
                <>
                  {verifyResult.zones && verifyResult.zones.length > 0 ? (
                    <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80">
                      <div className="text-xs text-slate-600 dark:text-slate-400 mb-1 flex items-center space-x-1 font-medium">
                        <Globe size={12} className="text-slate-500 shrink-0" />
                        <span>检测到授权托管域名 (点击直接填入):</span>
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {verifyResult.zones.map((z) => (
                          <button
                            key={z.id}
                            type="button"
                            onClick={() => {
                              setDomain(z.name);
                              setZoneId(z.id);
                            }}
                            className={`px-2 py-0.5 rounded-sm text-xs font-mono border transition cursor-pointer ${
                              domain === z.name
                                ? 'bg-sky-50 dark:bg-sky-500/20 border-sky-300 dark:border-sky-500 text-sky-700 dark:text-sky-300 font-semibold shadow-xs'
                                : 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-700/80 text-slate-700 dark:text-slate-300 hover:border-slate-400 dark:hover:border-slate-500 hover:text-slate-900 dark:hover:text-white shadow-xs'
                            }`}
                          >
                            {z.name}
                            {domain === z.name && <Check size={11} className="inline ml-1 text-sky-600 dark:text-sky-400" />}
                          </button>
                        ))}
                      </div>
                    </div>
                  ) : (
                    <div className="text-2xs text-slate-500 pt-1">
                      提示: Token 鉴权正常；该 Token 权限已收敛，未开启全局 Zone 列表读取权限。
                    </div>
                  )}

                  {domain.trim() && (
                    <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80 text-xs">
                      {verifyResult.domain_matched ? (
                        <div className="text-emerald-700 dark:text-emerald-400 flex items-center space-x-1.5 font-medium">
                          <CheckCircle2 size={13} className="shrink-0" />
                          <span>
                            域名 <span className="font-mono font-semibold">{verifyResult.domain}</span> 权限校验通过 (Zone ID: <span className="font-mono">{verifyResult.zone_id}</span>)
                          </span>
                        </div>
                      ) : (
                        <div className="text-amber-700 dark:text-amber-400 flex items-center space-x-1.5 font-medium">
                          <AlertCircle size={13} className="shrink-0" />
                          <span>
                            {verifyResult.domain_error || `域名 ${domain} 未在当前 Token 授权范围匹配到`}
                          </span>
                        </div>
                      )}
                    </div>
                  )}
                </>
              )}
            </div>
          )}

          {/* Domain Input */}
          <div>
            <label className="block text-slate-700 dark:text-slate-300 font-semibold mb-1">
              托管顶级主域名 (Domain)
            </label>
            <input
              type="text"
              required
              placeholder="例如: example.com"
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500 shadow-xs"
            />
            <p className="text-2xs text-slate-500 mt-1">
              用于节点自动生成解析并绑定子域名 (Proxied=false)
            </p>
          </div>

          {/* Zone ID Input (Optional/Auto-detected) */}
          <div>
            <div className="flex items-center justify-between mb-1">
              <label className="block text-slate-700 dark:text-slate-300 font-semibold">
                Zone ID (区域 ID)
              </label>
              <span className="text-2xs text-slate-500 font-medium">
                {zoneId ? '已自动获取 / 填充' : '选填，系统通常自动检索'}
              </span>
            </div>
            <input
              type="text"
              placeholder="例如: 023e105f4ecef8ad9ca31a8372d0c353 (可选)"
              value={zoneId}
              onChange={(e) => setZoneId(e.target.value)}
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono focus:outline-none focus:border-sky-500 text-xs shadow-xs"
            />
            <p className="text-2xs text-slate-500 mt-1">
              若 Token 仅具备 DNS 编辑而未开放全局区域读取权限，可在此直接填入对应域名的 Zone ID
            </p>
          </div>

          {/* IP 自动维护 (DDNS) */}
          <div className="pt-3 border-t border-slate-200 dark:border-slate-800">
            <div className="flex items-center justify-between mb-2">
              <div>
                <div className="text-slate-800 dark:text-slate-300 font-semibold flex items-center gap-1.5">
                  <RefreshCw size={13} className={ddnsEnabled ? 'text-emerald-500' : 'text-slate-400'} />
                  <span>IP 自动维护</span>
                </div>
                <p className="text-2xs text-slate-500 mt-0.5">
                  VPS / 容器更换公网 IP 后，自动改写 Cloudflare 解析记录
                </p>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={ddnsEnabled}
                disabled={ddnsLoading || saving}
                onClick={handleToggleDDNS}
                className={`relative w-11 h-6 rounded-full transition-colors shrink-0 cursor-pointer disabled:opacity-50 ${
                  ddnsEnabled ? 'bg-sky-500' : 'bg-slate-300 dark:bg-slate-700'
                }`}
                title={ddnsEnabled ? '点击关闭自动维护' : '点击开启自动维护'}
              >
                <span
                  className={`absolute top-0.5 w-5 h-5 bg-white rounded-full transition-[left] shadow-xs ${
                    ddnsEnabled ? 'left-[22px]' : 'left-0.5'
                  }`}
                />
              </button>
            </div>

            {ddnsStatus && (
              <div className="bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 space-y-2.5 text-xs shadow-xs">
                <div className="flex items-center justify-between text-slate-600 dark:text-slate-400 font-medium">
                  <span>自动维护的节点</span>
                  <span className="tabular-nums text-slate-900 dark:text-slate-200 font-semibold">
                    {ddnsStatus.managed_nodes} 个
                  </span>
                </div>

                <div className="flex items-center justify-between text-slate-600 dark:text-slate-400 font-medium">
                  <span>巡检间隔</span>
                  <select
                    value={ddnsInterval}
                    onChange={(e) => setDdnsInterval(Number(e.target.value))}
                    disabled={!ddnsEnabled || ddnsLoading}
                    className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2 py-0.5 text-slate-900 dark:text-slate-200 text-xs focus:outline-none focus:border-sky-500 disabled:opacity-50 cursor-pointer shadow-xs"
                  >
                    {INTERVAL_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>

                <div className="flex items-center justify-between text-slate-600 dark:text-slate-400 font-medium">
                  <span>上次巡检</span>
                  <span className="tabular-nums text-slate-700 dark:text-slate-300">
                    {ddnsStatus.last_sync_at
                      ? new Date(ddnsStatus.last_sync_at).toLocaleString('zh-CN')
                      : '尚未执行'}
                  </span>
                </div>

                {ddnsStatus.last_result && (
                  <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80 text-slate-600 dark:text-slate-400 leading-relaxed">
                    {ddnsStatus.last_result}
                  </div>
                )}

                <button
                  type="button"
                  onClick={handleSyncNow}
                  disabled={syncingNow || ddnsLoading}
                  className="w-full inline-flex items-center justify-center space-x-1.5 px-3 py-1.5 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-sky-600 dark:text-sky-400 disabled:opacity-50 transition border border-slate-200 dark:border-slate-700/80 cursor-pointer font-medium shadow-xs"
                >
                  {syncingNow ? (
                    <>
                      <Loader2 size={12} className="animate-spin shrink-0" />
                      <span>正在校验并同步...</span>
                    </>
                  ) : (
                    <>
                      <RefreshCw size={12} className="shrink-0" />
                      <span>立即巡检全部节点</span>
                    </>
                  )}
                </button>
              </div>
            )}

            {ddnsSyncMsg && (
              <div
                className={`mt-2 text-xs px-3 py-2 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 ${
                  ddnsSyncMsg.type === 'success'
                    ? 'text-emerald-700 dark:text-emerald-400 font-medium'
                    : 'text-rose-600 dark:text-rose-400 font-medium'
                }`}
              >
                {ddnsSyncMsg.text}
              </div>
            )}
          </div>

          {/* Modal Actions */}
          <div className="flex items-center justify-end space-x-2.5 pt-3 border-t border-slate-200 dark:border-slate-800">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-lg bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={saving || verifying}
              className="px-5 py-2 rounded-lg bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-white font-medium transition cursor-pointer shadow-xs"
            >
              {saving ? '正在保存...' : '保存配置'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
