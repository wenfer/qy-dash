import React, { useState, useEffect, useRef } from 'react';
import {
  X,
  RotateCw,
  Globe,
  ShieldCheck,
  ShieldAlert,
  AlertTriangle,
  CheckCircle2,
  XCircle,
  HelpCircle,
  Tv,
  Bot,
  Zap,
  Server as ServerIcon,
  ExternalLink,
  RefreshCw,
  Network,
} from 'lucide-react';
import { ServerWithStats, IPQualityResult } from '../types';
import { getServerIPQuality, runServerIPQualityTest, getServerLocationShield, setServerLocationShield, runSongzhongInject, getServerIPStack, setServerIPStack } from '../utils/api';
import type { LocationShieldStatus, ServerIPStackStatus } from '../utils/api';
import { flagOf } from '../utils/geo';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface IPQualityModalProps {
  isOpen: boolean;
  onClose: () => void;
  serverItem: ServerWithStats | null;
}

export const IPQualityModal: React.FC<IPQualityModalProps> = ({
  isOpen,
  onClose,
  serverItem,
}) => {
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<IPQualityResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [shieldBusy, setShieldBusy] = useState(false);
  const [shieldStatus, setShieldStatus] = useState<LocationShieldStatus | null>(null);
  const [shieldStatusLoading, setShieldStatusLoading] = useState(false);
  const [ipStack, setIPStack] = useState<ServerIPStackStatus | null>(null);
  const [ipStackLoading, setIPStackLoading] = useState(false);
  const [ipStackBusy, setIPStackBusy] = useState<'ipv4' | 'ipv6' | null>(null);
  const [ipStackFeedback, setIPStackFeedback] = useState<string | null>(null);
  const [injectBusy, setInjectBusy] = useState(false);
  const [actionFeedback, setActionFeedback] = useState<string | null>(null);
  const activeServerIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (!isOpen || !serverItem) {
      setResult(null);
      setError(null);
      setActionFeedback(null);
      setShieldStatus(null);
      setIPStack(null);
      setIPStackFeedback(null);
      activeServerIdRef.current = null;
      return;
    }

    // Only load initial data when opening or switching servers
    if (activeServerIdRef.current !== serverItem.server.id) {
      activeServerIdRef.current = serverItem.server.id;
      setError(null);
      setActionFeedback(null);
      setShieldStatus(null);
      setIPStack(null);
      setIPStackFeedback(null);
      loadExistingOrRun(serverItem.server.id);
      fetchShieldStatus(serverItem.server.id);
      fetchIPStack(serverItem.server.id);
    }
  }, [isOpen, serverItem]);

  // 熔断状态需要通过 SSH/Agent 通道在主机上实时检查 iptables，可能较慢，故后台静默加载
  const fetchShieldStatus = async (serverId: string) => {
    setShieldStatusLoading(true);
    try {
      const status = await getServerLocationShield(serverId);
      // 慢查询返回时可能已切换服务器，仅回填当前正在查看的服务器
      if (activeServerIdRef.current === serverId) {
        setShieldStatus(status);
      }
    } catch {
      // 主机离线或无执行通道时静默失败，不阻塞检测结果展示
    } finally {
      if (activeServerIdRef.current === serverId) {
        setShieldStatusLoading(false);
      }
    }
  };

  // 协议栈出口状态同样依赖主机执行通道，后台静默加载
  const fetchIPStack = async (serverId: string) => {
    setIPStackLoading(true);
    try {
      const data = await getServerIPStack(serverId);
      if (activeServerIdRef.current === serverId) {
        setIPStack(data);
      }
    } catch {
      if (activeServerIdRef.current === serverId) {
        setIPStack(null);
      }
    } finally {
      if (activeServerIdRef.current === serverId) {
        setIPStackLoading(false);
      }
    }
  };

  const handleToggleIPStack = async (family: 'ipv4' | 'ipv6') => {
    if (!serverItem || ipStackBusy) return;
    const state = family === 'ipv4' ? ipStack?.ipv4 : ipStack?.ipv6;
    if (!state || !state.supported) return;
    const action = state.enabled ? 'disable' : 'enable';
    const label = family === 'ipv4' ? 'IPv4' : 'IPv6';

    if (action === 'disable') {
      const warning = state.control_channel
        ? `${label} 承载着面板管理通道，系统将自动配置管理通道豁免规则（保障面板与主机通信不中断）。\n` +
          `但禁用后主机向外访问互联网的 ${label} 出站流量将被全面阻断（用于解决 IPv6 送中等场景）。\n`
        : `禁用后主机经 ${label} 的出站流量将被全面阻断（用于解决 IPv6 送中等场景），入站连接与管理通道不受影响。\n`;
      if (!window.confirm(`确认禁用 ${label} 出口？\n\n${warning}`)) {
        return;
      }
    }

    setIPStackBusy(family);
    setIPStackFeedback(null);
    try {
      const res = await setServerIPStack(serverItem.server.id, family, action);
      if (activeServerIdRef.current === serverItem.server.id) {
        setIPStack(res);
        setIPStackFeedback(res.message);
      }
    } catch (err: any) {
      setIPStackFeedback(err.message || '配置协议栈出口开关失败');
    } finally {
      setIPStackBusy(null);
    }
  };

  const loadExistingOrRun = async (serverId: string) => {
    setLoading(true);
    setError(null);
    try {
      const data = await getServerIPQuality(serverId);
      if (data && 'tested' in data && data.tested === false) {
        // Not tested yet, run automatically
        const newRes = await runServerIPQualityTest(serverId);
        setResult(newRes);
      } else {
        setResult(data as IPQualityResult);
      }
    } catch (err: any) {
      setError(err.message || '加载检测结果失败');
    } finally {
      setLoading(false);
    }
  };

  const handleRunTest = async () => {
    if (!serverItem || loading) return;
    setLoading(true);
    setError(null);
    try {
      const data = await runServerIPQualityTest(serverItem.server.id);
      setResult(data);
    } catch (err: any) {
      setError(err.message || '执行 IP 质量检测失败');
    } finally {
      setLoading(false);
    }
  };

  const handleTriggerShield = async () => {
    if (!serverItem || shieldBusy) return;
    const targetAction = shieldStatus?.enabled ? 'disable' : 'enable';
    setShieldBusy(true);
    setActionFeedback(null);
    try {
      const res = await setServerLocationShield(serverItem.server.id, targetAction);
      setShieldStatus(res);
      setActionFeedback(res.message);
    } catch (err: any) {
      setActionFeedback(`${targetAction === 'enable' ? '开启' : '关闭'}定位熔断失败: ${err.message}`);
    } finally {
      setShieldBusy(false);
    }
  };

  const handleRunInject = async () => {
    if (!serverItem || injectBusy) return;
    setInjectBusy(true);
    setActionFeedback(null);
    try {
      const res = await runSongzhongInject(serverItem.server.id, result?.country_code);
      setActionFeedback(`洗白注入执行完成：${res.message} (当前探测 Google: ${res.current_g_loc || '未重定向'}, YouTube: ${res.current_yt_gl || '未知'})`);
    } catch (err: any) {
      setActionFeedback(`执行洗白注入失败: ${err.message}`);
    } finally {
      setInjectBusy(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !serverItem) return null;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 dark:bg-slate-950/80 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full max-h-[90vh] flex flex-col overflow-hidden shadow-lg">
        {/* Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/80">
          <div className="flex items-center space-x-3">
            <Globe size={20} className="text-slate-500 dark:text-slate-300 shrink-0" />
            <div>
              <h3 className="text-base font-bold text-slate-900 dark:text-slate-100 flex items-center space-x-2">
                <span>IP 质量与送中检测</span>
                <span className="text-xs px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700">
                  {serverItem.server.name}
                </span>
              </h3>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                目标主机: <span className="font-mono">{serverItem.server.host}</span>
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* Content Body */}
        <div className="p-6 overflow-y-auto space-y-5 flex-1">
          {error && (
            <div className="p-3.5 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 text-xs flex items-start space-x-2.5">
              <AlertTriangle size={15} className="mt-0.5 shrink-0 text-rose-500" />
              <div className="flex-1 leading-relaxed">{error}</div>
            </div>
          )}

          {loading && !result && (
            <div className="py-16 text-center">
              <RotateCw size={28} className="animate-spin text-sky-500 dark:text-sky-400 mx-auto mb-3" />
              <p className="text-xs font-medium text-slate-700 dark:text-slate-200">正在执行 IP 与流媒体解锁探测...</p>
            </div>
          )}

          {result && (
            <>
              {/* Songzhong Hero Banner */}
              <div className="p-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/60 flex items-start space-x-3.5">
                <div className="mt-0.5 shrink-0">
                  {result.is_songzhong ? (
                    <AlertTriangle size={20} className="text-rose-500 dark:text-rose-400" />
                  ) : (
                    <ShieldCheck size={20} className="text-emerald-500 dark:text-emerald-400" />
                  )}
                </div>
                <div className="flex-1 min-w-0">
                  <div className="flex items-center justify-between mb-1">
                    <span className={`font-semibold text-sm ${result.is_songzhong ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'}`}>
                      {result.is_songzhong ? '该 IP 已被 Google 判定送中' : '未被送中 (正常)'}
                    </span>
                    <div className="flex items-center gap-1.5">
                      <span className="text-xs font-mono px-2 py-0.5 rounded-md font-medium border bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300">
                        Google 定位: {result.google_region || '未知'}
                      </span>
                    </div>
                  </div>
                  <p className="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
                    {result.songzhong_reason}
                  </p>

                  {/* 防送中定位熔断与救砖操作区 */}
                  <div className="mt-3 pt-3 border-t border-slate-200 dark:border-slate-800/80 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                    <div className="flex items-center space-x-2.5 min-w-0 pr-2">
                      <ShieldAlert size={16} className={shieldStatus?.enabled ? 'text-emerald-500 dark:text-emerald-400 shrink-0' : 'text-slate-400 shrink-0'} />
                      <div className="min-w-0">
                        <div className="flex items-center space-x-1.5">
                          <span className="text-xs font-medium text-slate-800 dark:text-white">防送中定位熔断</span>
                          {shieldStatusLoading && !shieldStatus ? (
                            <span className="text-2xs px-1.5 py-0.5 rounded-sm border bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400 border-slate-200 dark:border-slate-700">
                              查询中...
                            </span>
                          ) : shieldStatus ? (
                            <span className={`text-2xs px-1.5 py-0.5 rounded-sm font-medium border ${
                              shieldStatus.enabled
                                ? 'bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                                : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                            }`}>
                              {shieldStatus.enabled ? '保护中' : shieldStatus.supported ? '未开启' : '环境不支持'}
                            </span>
                          ) : null}
                        </div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 truncate mt-0.5">
                          阻断客户端向 Google 定位接口回传 Wi-Fi/基站，防止 IP 送中
                        </div>
                      </div>
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        onClick={handleTriggerShield}
                        disabled={shieldBusy || (shieldStatus !== null && !shieldStatus.supported)}
                        className={`px-2.5 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-50 shadow-xs border ${
                          shieldStatus?.enabled
                            ? 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                            : 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white border-slate-200 dark:border-slate-700'
                        }`}
                      >
                        <ShieldAlert size={12} className={shieldStatus?.enabled ? 'text-rose-500 dark:text-rose-400' : 'text-emerald-500 dark:text-emerald-400'} />
                        <span>
                          {shieldBusy
                            ? (shieldStatus?.enabled ? '正在关闭...' : '正在开启...')
                            : shieldStatus?.enabled ? '关闭定位熔断' : '开启定位熔断'}
                        </span>
                      </button>

                      {result.is_songzhong && (
                        <>
                          <button
                            onClick={handleRunInject}
                            disabled={injectBusy}
                            className="px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-xs font-medium text-sky-700 dark:text-sky-300 border border-slate-200 dark:border-slate-700/80 transition flex items-center space-x-1.5 cursor-pointer disabled:opacity-50 shadow-xs"
                          >
                            <RefreshCw size={12} className={`text-sky-500 dark:text-sky-400 ${injectBusy ? 'animate-spin' : ''}`} />
                            <span>{injectBusy ? '正在矫正...' : '本土定位矫正'}</span>
                          </button>
                          <a
                            href="https://support.google.com/websearch/workflow/9308722"
                            target="_blank"
                            rel="noreferrer"
                            className="px-2.5 py-1.5 rounded-md bg-slate-100 dark:bg-slate-800/80 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700/80 transition flex items-center space-x-1.5 cursor-pointer"
                            title="打开 Google 官方 IP 纠错表单"
                          >
                            <ExternalLink size={12} className="text-slate-400" />
                            <span>官方申诉</span>
                          </a>
                        </>
                      )}
                    </div>
                  </div>

                  {actionFeedback && (
                    <div className="mt-2.5 text-xs text-slate-700 dark:text-slate-200 bg-slate-100 dark:bg-slate-900/90 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 leading-relaxed">
                      {actionFeedback}
                    </div>
                  )}
                </div>
              </div>

              {/* Dual-Stack & Dual-Interface Diagnosis Card */}
              <div className="bg-slate-50/70 dark:bg-slate-950/40 border border-slate-200 dark:border-slate-800/80 rounded-lg p-4 space-y-3">
                <div className="flex items-center justify-between">
                  <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 flex items-center space-x-1.5">
                    <Network size={14} className="text-sky-500 dark:text-sky-400" />
                    <span>双网卡 / 双栈出口诊断</span>
                  </div>
                  <div className="flex items-center space-x-2">
                    {result.default_stack && (
                      <span className="text-2xs px-2 py-0.5 rounded-sm font-mono font-medium border bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700">
                        优先出口: {result.default_stack.toUpperCase()}
                      </span>
                    )}
                    {result.network_interfaces && (
                      <span className="text-2xs text-slate-500 dark:text-slate-400 font-mono">
                        网卡: {result.network_interfaces}
                      </span>
                    )}
                  </div>
                </div>

                {/* Warning when default stack causes songzhong */}
                {result.default_stack === 'ipv6' && result.ipv6_is_songzhong && (
                  <div className="p-2.5 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 text-xs flex items-start space-x-2">
                    <AlertTriangle size={14} className="shrink-0 mt-0.5 text-rose-500" />
                    <span>
                      系统默认优先走 IPv6 出口，而 IPv6 出口已被 Google 标记送中！即使 IPv4 正常，所有支持双栈的 Google/YouTube 流量均会被重定向至中国区。
                    </span>
                  </div>
                )}
                {result.default_stack === 'ipv4' && result.ipv4_is_songzhong && (
                  <div className="p-2.5 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 text-xs flex items-start space-x-2">
                    <AlertTriangle size={14} className="shrink-0 mt-0.5 text-rose-500" />
                    <span>
                      系统当前默认走 IPv4 出口，且 IPv4 出口已被 Google 标记送中，主要流量受送中影响。
                    </span>
                  </div>
                )}

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
                  {/* IPv4 Card */}
                  <div className="bg-white dark:bg-slate-900/80 p-3 rounded-md border border-slate-200 dark:border-slate-800/60 space-y-2">
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-slate-800 dark:text-slate-200">
                        IPv4 出口通道
                      </span>
                      {result.has_ipv4 ? (
                        <span className={`text-2xs px-1.5 py-0.5 rounded-sm font-medium border ${
                          result.ipv4_is_songzhong
                            ? 'bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                            : 'bg-slate-100 dark:bg-slate-800 text-emerald-600 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                        }`}>
                          {result.ipv4_is_songzhong ? '已送中' : '未送中'}
                        </span>
                      ) : (
                        <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-400 border border-slate-200 dark:border-slate-700">
                          未分配
                        </span>
                      )}
                    </div>
                    <div className="space-y-1 text-xs">
                      <div className="flex justify-between">
                        <span className="text-slate-500 dark:text-slate-400">出口 IP:</span>
                        <span className="font-mono text-slate-700 dark:text-slate-300 select-all truncate max-w-[140px]" title={result.ipv4 || result.public_ip}>
                          {result.ipv4 || result.public_ip || '未知'}
                        </span>
                      </div>
                      <div className="flex justify-between">
                        <span className="text-slate-500 dark:text-slate-400">Google 识别:</span>
                        <span className="font-mono text-slate-700 dark:text-slate-300">
                          {result.ipv4_google_region || '未获取'}
                        </span>
                      </div>
                      <div className="flex justify-between">
                        <span className="text-slate-500 dark:text-slate-400">YouTube 地区:</span>
                        <span className="font-mono text-slate-700 dark:text-slate-300">
                          {/* 不回退到综合 youtube_region：那是另一栈（或综合判定）的结果，混用会造成"表格与结论矛盾" */}
                          {result.ipv4_youtube_region || '未获取'}
                        </span>
                      </div>
                    </div>
                    {result.ipv4_songzhong_reason && (
                      <p className="text-2xs text-slate-500 dark:text-slate-400 pt-1 border-t border-slate-100 dark:border-slate-800 leading-tight">
                        {result.ipv4_songzhong_reason}
                      </p>
                    )}
                  </div>

                  {/* IPv6 Card */}
                  <div className="bg-white dark:bg-slate-900/80 p-3 rounded-md border border-slate-200 dark:border-slate-800/60 space-y-2">
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-slate-800 dark:text-slate-200">
                        IPv6 出口通道
                      </span>
                      {result.has_ipv6 ? (
                        <span className={`text-2xs px-1.5 py-0.5 rounded-sm font-medium border ${
                          result.ipv6_is_songzhong
                            ? 'bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                            : 'bg-slate-100 dark:bg-slate-800 text-emerald-600 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                        }`}>
                          {result.ipv6_is_songzhong ? '已送中' : '未送中'}
                        </span>
                      ) : (
                        <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-400 border border-slate-200 dark:border-slate-700">
                          未分配/不支持
                        </span>
                      )}
                    </div>
                    <div className="space-y-1 text-xs">
                      <div className="flex justify-between">
                        <span className="text-slate-500 dark:text-slate-400">出口 IP:</span>
                        <span className="font-mono text-slate-700 dark:text-slate-300 select-all truncate max-w-[140px]" title={result.ipv6 || '无公网 IPv6'}>
                          {result.ipv6 || '无公网 IPv6'}
                        </span>
                      </div>
                      <div className="flex justify-between">
                        <span className="text-slate-500 dark:text-slate-400">Google 识别:</span>
                        <span className="font-mono text-slate-700 dark:text-slate-300">
                          {result.has_ipv6 ? (result.ipv6_google_region || '未知') : '-'}
                        </span>
                      </div>
                      <div className="flex justify-between">
                        <span className="text-slate-500 dark:text-slate-400">YouTube 地区:</span>
                        <span className="font-mono text-slate-700 dark:text-slate-300">
                          {result.has_ipv6 ? (result.ipv6_youtube_region || '未知') : '-'}
                        </span>
                      </div>
                    </div>
                    {result.ipv6_songzhong_reason && (
                      <p className="text-2xs text-slate-500 dark:text-slate-400 pt-1 border-t border-slate-100 dark:border-slate-800 leading-tight">
                        {result.ipv6_songzhong_reason}
                      </p>
                    )}
                  </div>
                </div>

                {/* 出口协议栈：按协议族阻断出站，不触碰网卡 link 状态 */}
                <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80 space-y-2">
                  <div className="flex items-center justify-between">
                    <span className="text-sm font-semibold text-slate-700 dark:text-slate-300 flex items-center space-x-1.5">
                      <Network size={14} className="text-sky-500 dark:text-sky-400" />
                      <span>出口协议栈</span>
                    </span>
                    <span className="text-2xs text-slate-400 dark:text-slate-500 text-right">
                      按协议族阻断出站，网卡保持 UP，入站不受影响
                    </span>
                  </div>
                  {ipStackLoading && (
                    <p className="text-xs text-slate-500 dark:text-slate-400 flex items-center space-x-1.5">
                      <RotateCw size={11} className="animate-spin" />
                      <span>正在读取主机协议栈出口状态...</span>
                    </p>
                  )}
                  {!ipStackLoading && !ipStack && (
                    <p className="text-xs text-slate-500 dark:text-slate-400">
                      未获取到协议栈出口状态（主机离线或缺少执行通道）
                    </p>
                  )}
                  {!ipStackLoading && ipStack && (
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                      {([
                        { key: 'ipv4' as const, label: 'IPv4', state: ipStack.ipv4 },
                        { key: 'ipv6' as const, label: 'IPv6', state: ipStack.ipv6 },
                      ]).map(({ key, label, state }) => (
                        <div
                          key={key}
                          className="flex items-center gap-2 pl-2.5 pr-1.5 py-1 rounded-md bg-white dark:bg-slate-900/80 border border-slate-200 dark:border-slate-800/60 shadow-xs"
                        >
                          <span
                            className={`inline-block w-1.5 h-1.5 rounded-full ${
                              !state.supported
                                ? 'bg-slate-300 dark:bg-slate-600'
                                : state.enabled
                                  ? 'bg-emerald-500 dark:bg-emerald-400'
                                  : 'bg-rose-500 dark:text-rose-400'
                            }`}
                          />
                          <span className="font-mono text-xs font-medium text-slate-800 dark:text-slate-200">
                            {label}
                          </span>
                          <span
                            className={`text-2xs ${
                              !state.supported
                                ? 'text-slate-400'
                                : state.enabled
                                  ? 'text-emerald-600 dark:text-emerald-400'
                                  : 'text-rose-600 dark:text-rose-400'
                            }`}
                          >
                            {!state.supported ? '不支持' : state.enabled ? '出口正常' : '已禁用'}
                          </span>
                          {state.control_channel && (
                            <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 font-medium">
                              管理通道
                            </span>
                          )}
                          <button
                            onClick={() => handleToggleIPStack(key)}
                            disabled={ipStackBusy !== null || !state.supported}
                            className={`ml-auto px-2 py-0.5 rounded-sm text-2xs font-medium border transition cursor-pointer disabled:opacity-50 ${
                              state.enabled
                                ? 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                                : 'bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border-slate-200 dark:border-slate-700'
                            }`}
                          >
                            {ipStackBusy === key ? '处理中...' : state.enabled ? '禁用' : '启用'}
                          </button>
                        </div>
                      ))}
                    </div>
                  )}
                  {ipStackFeedback && (
                    <div className="text-xs text-slate-700 dark:text-slate-200 bg-slate-100 dark:bg-slate-900/90 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 leading-relaxed">
                      {ipStackFeedback}
                    </div>
                  )}
                </div>
              </div>

              {/* IP Information Grid */}
              <div className="bg-slate-50/70 dark:bg-slate-950/40 border border-slate-200 dark:border-slate-800/80 rounded-lg p-4 space-y-3">
                <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 flex items-center space-x-1.5">
                  <ServerIcon size={14} className="text-sky-500 dark:text-sky-400" />
                  <span>IP 属性与地理归属</span>
                </div>
                <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs">
                  <div className="bg-white dark:bg-slate-900/80 p-2.5 rounded-md border border-slate-200 dark:border-slate-800/60 min-w-0">
                    <span className="text-slate-500 dark:text-slate-400 block text-xs">公网出口 IP</span>
                    <span className="font-mono text-slate-800 dark:text-slate-100 font-medium select-all break-all block" title={result.public_ip}>
                      {result.public_ip || '未知'}
                    </span>
                  </div>
                  <div className="bg-white dark:bg-slate-900/80 p-2.5 rounded-md border border-slate-200 dark:border-slate-800/60 min-w-0">
                    <span className="text-slate-500 dark:text-slate-400 block text-xs">IP 类型</span>
                    <span className="text-slate-800 dark:text-slate-100 font-medium truncate block" title={result.ip_type || '标准网络'}>
                      {result.ip_type || '标准网络'}
                    </span>
                  </div>
                  <div className="bg-white dark:bg-slate-900/80 p-2.5 rounded-md border border-slate-200 dark:border-slate-800/60 min-w-0">
                    <span className="text-slate-500 dark:text-slate-400 block text-xs">归属地</span>
                    <span className="text-slate-800 dark:text-slate-100 font-medium truncate block" title={[result.country, result.city].filter(Boolean).join(' · ') || '未知'}>
                      {/* 此处已有国名文本，国旗对读屏是冗余信息，故 aria-hidden */}
                      <span aria-hidden="true" className="mr-1">
                        {flagOf(result.country_code)}
                      </span>
                      {[result.country, result.city].filter(Boolean).join(' · ') || '未知'}
                    </span>
                  </div>
                  <div className="bg-white dark:bg-slate-900/80 p-2.5 rounded-md border border-slate-200 dark:border-slate-800/60 min-w-0">
                    <span className="text-slate-500 dark:text-slate-400 block text-xs">运营商 / ISP</span>
                    <span className="text-slate-800 dark:text-slate-100 font-medium truncate block" title={result.isp}>
                      {result.isp || '未知'}
                    </span>
                  </div>
                  <div className="bg-white dark:bg-slate-900/80 p-2.5 rounded-md border border-slate-200 dark:border-slate-800/60 min-w-0">
                    <span className="text-slate-500 dark:text-slate-400 block text-xs">自治域 ASN</span>
                    <span className="font-mono text-slate-800 dark:text-slate-100 font-medium truncate block" title={result.asn}>
                      {result.asn || '未知'}
                    </span>
                  </div>
                  <div className="bg-white dark:bg-slate-900/80 p-2.5 rounded-md border border-slate-200 dark:border-slate-800/60 min-w-0">
                    <span className="text-slate-500 dark:text-slate-400 block text-xs">Cloudflare 节点 / WARP</span>
                    <span className="font-mono text-slate-800 dark:text-slate-100 font-medium truncate block" title={`${result.cf_colo || 'None'} / ${result.cf_warp || 'off'}`}>
                      {result.cf_colo || 'None'} / {result.cf_warp || 'off'}
                    </span>
                  </div>
                </div>
              </div>

              {/* Service & Media Unlock Matrix */}
              <div className="bg-slate-50/70 dark:bg-slate-950/40 border border-slate-200 dark:border-slate-800/80 rounded-lg p-4 space-y-3">
                <div className="text-sm font-semibold text-slate-700 dark:text-slate-300 flex items-center space-x-1.5">
                  <Tv size={14} className="text-sky-500 dark:text-sky-400" />
                  <span>流媒体与 AI 服务解锁详情</span>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
                  {/* YouTube Premium */}
                  <div className="bg-white dark:bg-slate-900/80 p-3 rounded-md border border-slate-200 dark:border-slate-800/60 flex items-center justify-between">
                    <div>
                      <span className="font-medium text-slate-800 dark:text-slate-200 block">YouTube Premium</span>
                      <span className="text-xs text-slate-500 dark:text-slate-400">
                        识别地区: {result.youtube_region || '未知'}
                      </span>
                    </div>
                    <div>
                      {result.youtube_premium ? (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700">
                          <CheckCircle2 size={12} className="text-emerald-500 dark:text-emerald-400" />
                          <span>解锁支持</span>
                        </span>
                      ) : (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400 border border-slate-200 dark:border-slate-700">
                          <XCircle size={12} className="text-slate-400 dark:text-slate-500" />
                          <span>不支持</span>
                        </span>
                      )}
                    </div>
                  </div>

                  {/* OpenAI / ChatGPT */}
                  <div className="bg-white dark:bg-slate-900/80 p-3 rounded-md border border-slate-200 dark:border-slate-800/60 flex items-center justify-between">
                    <div className="flex items-center space-x-2">
                      <Bot size={15} className="text-sky-500 dark:text-sky-400" />
                      <div>
                        <span className="font-medium text-slate-800 dark:text-slate-200 block">OpenAI / ChatGPT</span>
                        <span className="text-xs text-slate-500 dark:text-slate-400">API & Web 访问限制</span>
                      </div>
                    </div>
                    <div>
                      {result.openai_status.includes('支持') || result.openai_status.includes('Unlocked') ? (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700">
                          <CheckCircle2 size={12} className="text-emerald-500 dark:text-emerald-400" />
                          <span>原生支持</span>
                        </span>
                      ) : (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700">
                          <HelpCircle size={12} className="text-amber-500 dark:text-amber-400" />
                          <span>{result.openai_status}</span>
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Netflix */}
                  <div className="bg-white dark:bg-slate-900/80 p-3 rounded-md border border-slate-200 dark:border-slate-800/60 flex items-center justify-between">
                    <div>
                      <span className="font-medium text-slate-800 dark:text-slate-200 block">Netflix (网飞)</span>
                      <span className="text-xs text-slate-500 dark:text-slate-400">版权区域解锁判定</span>
                    </div>
                    <div>
                      {result.netflix_status.includes('完整') ? (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700">
                          <CheckCircle2 size={12} className="text-emerald-500 dark:text-emerald-400" />
                          <span>全部片库</span>
                        </span>
                      ) : result.netflix_status.includes('自制') ? (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700">
                          <Zap size={12} className="text-amber-500 dark:text-amber-400" />
                          <span>仅自制剧</span>
                        </span>
                      ) : (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400 border border-slate-200 dark:border-slate-700">
                          <XCircle size={12} className="text-slate-400 dark:text-slate-500" />
                          <span>不支持</span>
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Disney+ */}
                  <div className="bg-white dark:bg-slate-900/80 p-3 rounded-md border border-slate-200 dark:border-slate-800/60 flex items-center justify-between">
                    <div>
                      <span className="font-medium text-slate-800 dark:text-slate-200 block">Disney+ (迪士尼)</span>
                      <span className="text-xs text-slate-500 dark:text-slate-400">区域受限与 IP 审查</span>
                    </div>
                    <div>
                      {result.disney_status.includes('支持') ? (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-slate-700">
                          <CheckCircle2 size={12} className="text-emerald-500 dark:text-emerald-400" />
                          <span>支持解锁</span>
                        </span>
                      ) : (
                        <span className="inline-flex items-center space-x-1.5 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400 border border-slate-200 dark:border-slate-700">
                          <XCircle size={12} className="text-slate-400 dark:text-slate-500" />
                          <span>不支持</span>
                        </span>
                      )}
                    </div>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>

        {/* Footer */}
        <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/90 flex items-center justify-between">
          <div className="text-xs text-slate-500 dark:text-slate-400 font-mono">
            {result ? (
              <span>
                耗时 {result.duration_ms} ms · 检测于{' '}
                {new Date(result.tested_at).toLocaleTimeString()}
              </span>
            ) : (
              <span>等待发起检测</span>
            )}
          </div>
          <div className="flex items-center space-x-2.5">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
            >
              关闭
            </button>
            <button
              type="button"
              onClick={handleRunTest}
              disabled={loading}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
            >
              <RotateCw size={12} className={loading ? 'animate-spin' : ''} />
              <span>{loading ? '正在检测中...' : result ? '重新检测' : '开始检测'}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
