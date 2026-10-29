import React, { useState, useEffect, useRef } from 'react';
import { ServerWithStats, XrayServerInfo } from '../types';
import { apiFetch } from '../utils/api';
import { formatNodeName } from '../utils/format';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import {
  X,
  Radio,
  FileCode,
  Activity,
  Copy,
  Check,
  QrCode,
  RefreshCw,
  Play,
  Square,
  RotateCw,
  AlertCircle,
  CheckCircle2,
  Loader2,
  Zap,
  SlidersHorizontal,
} from 'lucide-react';

interface XrayConfigModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSuccess: () => void;
  onShowQR: (link: string, title: string) => void;
  onProbeXray?: (item: ServerWithStats) => void;
  onModifyXray?: (item: ServerWithStats) => void;
  item: ServerWithStats | null;
}

export const XrayConfigModal: React.FC<XrayConfigModalProps> = ({
  isOpen,
  onClose,
  onSuccess,
  onShowQR,
  onProbeXray,
  onModifyXray,
  item,
}) => {
  const [activeTab, setActiveTab] = useState<'inbounds' | 'editor' | 'status'>('inbounds');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [actionLoading, setActionLoading] = useState(false);
  const [info, setInfo] = useState<XrayServerInfo | null>(null);
  const [rawConfigInput, setRawConfigInput] = useState('');
  const [autoRestart, setAutoRestart] = useState(true);
  const [copiedLinkIndex, setCopiedLinkIndex] = useState<number | null>(null);
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; message: string } | null>(
    null
  );

  const fetchConfig = async () => {
    if (!item) return;
    setLoading(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/xray/config`);
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '获取 Xray 配置失败');
      }
      setInfo(data);
      setRawConfigInput(data.raw_config || '');
    } catch (err: any) {
      setFeedback({ type: 'error', message: err.message || '网络连接错误' });
    } finally {
      setLoading(false);
    }
  };

  const openedServerIdRef = useRef<string | null>(null);

  useEffect(() => {
    if (isOpen && item) {
      if (openedServerIdRef.current !== item.server.id) {
        openedServerIdRef.current = item.server.id;
        setActiveTab('inbounds');
        fetchConfig();
      }
    } else {
      openedServerIdRef.current = null;
      setInfo(null);
      setFeedback(null);
    }
  }, [isOpen, item?.server.id]);

  if (!isOpen || !item) return null;

  const handleCopy = (text: string, index: number) => {
    navigator.clipboard.writeText(text);
    setCopiedLinkIndex(index);
    setTimeout(() => {
      setCopiedLinkIndex(null);
    }, 2000);
  };

  const handleFormatJSON = () => {
    try {
      const parsed = JSON.parse(rawConfigInput);
      setRawConfigInput(JSON.stringify(parsed, null, 2));
      setFeedback({ type: 'success', message: 'JSON 格式化成功' });
    } catch (err: any) {
      setFeedback({ type: 'error', message: 'JSON 格式校验错误: ' + err.message });
    }
  };

  const handleSaveConfig = async () => {
    setSaving(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/xray/config`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          config: rawConfigInput,
          auto_restart: autoRestart,
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '保存失败');
      }
      setFeedback({ type: 'success', message: '配置已通过远端校验并成功应用！' });
      if (data.info) {
        setInfo(data.info);
      }
      onSuccess();
    } catch (err: any) {
      setFeedback({ type: 'error', message: err.message || '保存配置失败' });
    } finally {
      setSaving(false);
    }
  };

  const handleServiceAction = async (action: 'start' | 'stop' | 'restart') => {
    setActionLoading(true);
    setFeedback(null);
    try {
      const res = await apiFetch(`/api/v1/servers/${item.server.id}/xray/action`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action }),
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '执行操作失败');
      }
      setFeedback({ type: 'success', message: `操作 [${action}] 执行成功` });
      await fetchConfig();
      onSuccess();
    } catch (err: any) {
      setFeedback({ type: 'error', message: err.message || '操作失败' });
    } finally {
      setActionLoading(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 dark:bg-slate-950/80"
      {...backdropProps}
    >
      <div className="w-full max-w-3xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg shadow-lg overflow-hidden flex flex-col max-h-[90vh]">
        {/* Header */}
        <div className="px-6 py-4 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between shrink-0">
          <div className="flex items-center space-x-3">
            <Radio size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div>
              <div className="flex items-center space-x-2">
                <h3 className="text-base font-bold text-slate-900 dark:text-white tracking-tight">
                  Xray 配置与连接管理
                </h3>
                <span className="text-xs px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-950 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-800">
                  {item.server.name}
                </span>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                主机地址: <span className="font-mono">{item.server.host}</span>
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* Tab Navigation */}
        <div className="px-6 border-b border-slate-200 dark:border-slate-800 flex space-x-6 text-xs font-medium shrink-0 bg-slate-50/70 dark:bg-slate-900/50">
          <button
            onClick={() => { setActiveTab('inbounds'); setFeedback(null); }}
            className={`py-3 border-b-2 flex items-center space-x-2 transition cursor-pointer ${
              activeTab === 'inbounds'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                : 'border-transparent text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
            }`}
          >
            <Radio size={14} />
            <span>节点与连接 ({info?.inbounds?.length || 0})</span>
          </button>

          <button
            onClick={() => { setActiveTab('editor'); setFeedback(null); }}
            className={`py-3 border-b-2 flex items-center space-x-2 transition cursor-pointer ${
              activeTab === 'editor'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                : 'border-transparent text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
            }`}
          >
            <FileCode size={14} />
            <span>配置编辑 (JSON)</span>
          </button>

          <button
            onClick={() => { setActiveTab('status'); setFeedback(null); }}
            className={`py-3 border-b-2 flex items-center space-x-2 transition cursor-pointer ${
              activeTab === 'status'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                : 'border-transparent text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
            }`}
          >
            <Activity size={14} />
            <span>服务状态</span>
          </button>
        </div>

        {/* Feedback Alert */}
        {feedback && (
          <div className="px-6 py-2.5 text-xs flex items-start space-x-2 border-b border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 text-slate-700 dark:text-slate-300">
            {feedback.type === 'success' ? (
              <CheckCircle2 size={15} className="shrink-0 mt-0.5 text-emerald-600 dark:text-emerald-400" />
            ) : (
              <AlertCircle size={15} className="shrink-0 mt-0.5 text-rose-500" />
            )}
            <div className={`whitespace-pre-wrap break-all ${feedback.type === 'success' ? 'text-emerald-700 dark:text-emerald-400 font-medium' : 'text-rose-600 dark:text-rose-400 font-medium'}`}>{feedback.message}</div>
          </div>
        )}

        {/* Modal Body */}
        <div className="p-6 overflow-y-auto flex-1 space-y-4">
          {loading ? (
            <div className="py-20 text-center text-slate-500 text-xs flex flex-col items-center justify-center space-y-2">
              <Loader2 size={20} className="animate-spin text-sky-500 dark:text-sky-400" />
              <span>正在连接远端 VPS 并读取 Xray 配置文件...</span>
            </div>
          ) : !info?.installed && !info?.config_path ? (
            <div className="py-12 bg-slate-50 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg text-center p-6 space-y-3">
              <AlertCircle size={28} className="mx-auto text-amber-500 dark:text-amber-400" />
              <div className="text-sm font-medium text-slate-800 dark:text-slate-200">
                目标服务器未检测到 Xray 服务或配置文件
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 max-w-md mx-auto">
                未在常见路径 (<code className="text-slate-700 dark:text-slate-300">/usr/local/etc/xray/config.json</code>, <code className="text-slate-700 dark:text-slate-300">/etc/xray/config.json</code>) 找到配置，或 Xray 尚未安装。
              </p>
              <div className="pt-2 flex justify-center space-x-3">
                <button
                  onClick={fetchConfig}
                  className="px-3.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 hover:bg-slate-50 dark:hover:bg-slate-800 text-xs text-slate-700 dark:text-slate-300 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                >
                  <RefreshCw size={13} />
                  <span>重新探测</span>
                </button>
              </div>
            </div>
          ) : (
            <>
              {/* Tab 1: Inbounds List */}
              {activeTab === 'inbounds' && (
                <div className="space-y-4">
                  <div className="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400">
                    <div>
                      检测到 <span className="text-slate-900 dark:text-white font-bold">{info.inbounds?.length || 0}</span> 个入站连接通道
                    </div>
                    <div className="flex items-center space-x-2">
                      {onProbeXray && (
                        <button
                          onClick={() => {
                            onClose();
                            onProbeXray(item);
                          }}
                          className="px-2.5 py-1 rounded-sm border border-sky-300 dark:border-sky-800/60 bg-sky-50 dark:bg-sky-950/40 hover:bg-sky-100 dark:hover:bg-sky-900/60 text-sky-700 dark:text-sky-300 transition flex items-center space-x-1 cursor-pointer font-medium"
                          title="测试当前节点代理连通性与本地直连延迟"
                        >
                          <Zap size={12} className="text-sky-500 dark:text-sky-400" />
                          <span>连通性测试</span>
                        </button>
                      )}
                      {onModifyXray && (
                        <button
                          onClick={() => {
                            onClose();
                            onModifyXray(item);
                          }}
                          className="px-2.5 py-1 rounded-sm border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 hover:text-slate-900 dark:hover:text-white transition flex items-center space-x-1 cursor-pointer font-medium shadow-xs"
                          title="快捷热更新端口、SNI 或域名，免重新下载部署"
                        >
                          <SlidersHorizontal size={12} className="text-sky-500 dark:text-sky-400" />
                          <span>修改参数</span>
                        </button>
                      )}
                      <button
                        onClick={fetchConfig}
                        className="px-2.5 py-1 rounded-sm border border-slate-200 dark:border-slate-800 bg-white dark:bg-transparent hover:bg-slate-50 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-300 transition flex items-center space-x-1 cursor-pointer shadow-xs"
                      >
                        <RefreshCw size={12} />
                        <span>刷新配置</span>
                      </button>
                    </div>
                  </div>

                  {(!info.inbounds || info.inbounds.length === 0) ? (
                    <div className="py-10 text-center bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg text-slate-500 dark:text-slate-400 text-xs">
                      配置文件中未解析到标准的代理入站通道 (inbounds)。可在“配置编辑”中查看完整配置。
                    </div>
                  ) : (
                    info.inbounds.map((ib, idx) => (
                      <div
                        key={idx}
                        className="bg-slate-50/60 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-4 space-y-3"
                      >
                        <div className="flex items-center justify-between">
                          <div className="flex items-center space-x-2">
                            <span className="text-xs font-mono font-bold px-2 py-0.5 rounded-sm bg-slate-200 dark:bg-slate-800 text-sky-600 dark:text-sky-400 border border-slate-300 dark:border-slate-700 uppercase">
                              {ib.protocol}
                            </span>
                            {ib.security !== 'none' && (
                              <span className="text-xs px-1.5 py-0.5 rounded-sm bg-slate-200/80 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-300 dark:border-slate-700">
                                {ib.security}
                              </span>
                            )}
                            <span className="text-xs text-slate-800 dark:text-slate-300 font-medium">
                              {ib.tag || `Inbound #${idx + 1}`}
                            </span>
                          </div>

                          <div className="text-xs text-slate-500 dark:text-slate-400">
                            端口: <span className="text-slate-900 dark:text-white font-bold font-mono">{ib.port}</span> / {ib.network}
                          </div>
                        </div>

                        {/* Details grid */}
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs pt-1 border-t border-slate-200 dark:border-slate-900">
                          {ib.sni && (
                            <div>
                              <span className="text-slate-500">SNI / 域名: </span>
                              <span className="font-mono text-slate-700 dark:text-slate-300">{ib.sni}</span>
                            </div>
                          )}
                          {ib.uuid && (
                            <div className="truncate">
                              <span className="text-slate-500">UUID / 密码: </span>
                              <span className="font-mono text-slate-700 dark:text-slate-300" title={ib.uuid}>{ib.uuid}</span>
                            </div>
                          )}
                          {ib.public_key && (
                            <div className="truncate">
                              <span className="text-slate-500">Reality 公钥: </span>
                              <span className="font-mono text-slate-700 dark:text-slate-300" title={ib.public_key}>{ib.public_key}</span>
                            </div>
                          )}
                          {ib.short_id && (
                            <div>
                              <span className="text-slate-500">Short ID: </span>
                              <span className="font-mono text-slate-700 dark:text-slate-300">{ib.short_id}</span>
                            </div>
                          )}
                        </div>

                        {/* Share link box */}
                        {ib.share_link && (
                          <div className="pt-2 border-t border-slate-200 dark:border-slate-900">
                            <div className="flex items-center justify-between mb-1.5">
                              <span className="text-xs font-medium text-slate-500 dark:text-slate-400">客户端连接链接</span>
                              <div className="flex space-x-2">
                                <button
                                  onClick={() => handleCopy(ib.share_link!, idx)}
                                  className="px-2 py-1 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent text-xs transition flex items-center space-x-1 cursor-pointer shadow-xs"
                                >
                                  {copiedLinkIndex === idx ? (
                                    <>
                                      <Check size={12} className="text-emerald-500 dark:text-emerald-400" />
                                      <span className="text-emerald-600 dark:text-emerald-400">已复制</span>
                                    </>
                                  ) : (
                                    <>
                                      <Copy size={12} />
                                      <span>复制链接</span>
                                    </>
                                  )}
                                </button>
                                <button
                                  onClick={() => onShowQR(ib.share_link!, `${formatNodeName(item.server.country_code, item.server.name)} - ${ib.protocol.toUpperCase()}`)}
                                  className="px-2 py-1 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent text-xs transition flex items-center space-x-1 cursor-pointer shadow-xs"
                                >
                                  <QrCode size={12} />
                                  <span>二维码</span>
                                </button>
                              </div>
                            </div>
                            <div className="p-2 rounded-sm bg-slate-100 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 font-mono text-xs text-sky-700 dark:text-sky-400 break-all select-all shadow-inner">
                              {ib.share_link}
                            </div>
                          </div>
                        )}
                      </div>
                    ))
                  )}
                </div>
              )}

              {/* Tab 2: Editor */}
              {activeTab === 'editor' && (
                <div className="space-y-3">
                  <div className="flex items-center justify-between text-xs">
                    <div className="text-slate-500 dark:text-slate-400 flex items-center space-x-1.5 truncate">
                      <span>远端路径:</span>
                      <code className="text-slate-700 dark:text-slate-300 font-mono text-xs bg-slate-100 dark:bg-slate-950 px-2 py-0.5 rounded-sm border border-slate-200 dark:border-slate-800">
                        {info.config_path || '/usr/local/etc/xray/config.json'}
                      </code>
                    </div>

                    <div className="flex items-center space-x-2 shrink-0">
                      <button
                        onClick={handleFormatJSON}
                        className="px-2.5 py-1 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent text-xs transition cursor-pointer shadow-xs"
                      >
                        格式化 JSON
                      </button>
                      <button
                        onClick={fetchConfig}
                        className="px-2.5 py-1 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 border border-slate-200 dark:border-transparent text-xs transition flex items-center space-x-1 cursor-pointer shadow-xs"
                      >
                        <RefreshCw size={11} />
                        <span>刷新配置</span>
                      </button>
                    </div>
                  </div>

                  <div className="relative">
                    <textarea
                      value={rawConfigInput}
                      onChange={(e) => setRawConfigInput(e.target.value)}
                      rows={16}
                      spellCheck={false}
                      className="w-full bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 text-xs font-mono text-slate-900 dark:text-slate-200 focus:outline-none focus:border-sky-500 focus:ring-1 focus:ring-sky-500 leading-relaxed transition shadow-inner"
                      placeholder="{\n  &quot;inbounds&quot;: [...],\n  &quot;outbounds&quot;: [...]\n}"
                    />
                  </div>

                  <div className="flex items-center justify-between pt-2">
                    <label className="flex items-center space-x-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer select-none">
                      <input
                        type="checkbox"
                        checked={autoRestart}
                        onChange={(e) => setAutoRestart(e.target.checked)}
                        className="rounded-sm border-slate-300 dark:border-slate-800 bg-white dark:bg-slate-950 text-sky-500 focus:ring-0"
                      />
                      <span>保存后自动重启 Xray 服务生效</span>
                    </label>

                    <button
                      onClick={handleSaveConfig}
                      disabled={saving}
                      className="px-4 py-2 bg-sky-500 hover:bg-sky-600 disabled:opacity-50 text-white text-xs font-semibold rounded-lg transition flex items-center space-x-1.5 cursor-pointer disabled:cursor-not-allowed shadow-xs"
                    >
                      {saving ? (
                        <>
                          <Loader2 size={13} className="animate-spin" />
                          <span>正在远端测试并保存...</span>
                        </>
                      ) : (
                        <>
                          <Check size={13} />
                          <span>保存并应用</span>
                        </>
                      )}
                    </button>
                  </div>
                </div>
              )}

              {/* Tab 3: Status & Control */}
              {activeTab === 'status' && (
                <div className="space-y-4">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div className="bg-slate-50/60 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-1">
                      <div className="text-xs text-slate-500">服务运行状态</div>
                      <div className="flex items-center space-x-2 pt-0.5">
                        <span
                          className={`w-2 h-2 rounded-full ${
                            info.is_running ? 'bg-emerald-500 dark:bg-emerald-400' : 'bg-rose-500 dark:bg-rose-400'
                          }`}
                        />
                        <span className="text-xs font-bold text-slate-900 dark:text-white">
                          {info.is_running ? 'active (running)' : 'inactive (stopped)'}
                        </span>
                      </div>
                    </div>

                    <div className="bg-slate-50/60 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-1">
                      <div className="text-xs text-slate-500">核心版本号</div>
                      <div className="text-xs font-mono font-medium text-slate-700 dark:text-slate-200 pt-0.5">
                        {info.version || '未知版本'}
                      </div>
                    </div>

                    <div className="bg-slate-50/60 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-1">
                      <div className="text-xs text-slate-500">二进制路径</div>
                      <div className="text-xs font-mono text-slate-600 dark:text-slate-300 truncate pt-0.5">
                        {info.binary_path || '未检测到可执行文件'}
                      </div>
                    </div>

                    <div className="bg-slate-50/60 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-1">
                      <div className="text-xs text-slate-500">配置文件路径</div>
                      <div className="text-xs font-mono text-slate-600 dark:text-slate-300 truncate pt-0.5">
                        {info.config_path || '未定位配置文件'}
                      </div>
                    </div>
                  </div>

                  {/* Actions */}
                  <div className="bg-slate-50/60 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-4 space-y-3">
                    <div className="text-xs font-bold text-slate-900 dark:text-white">远程系统服务控制</div>
                    <div className="flex flex-wrap gap-2.5">
                      <button
                        onClick={() => handleServiceAction('start')}
                        disabled={actionLoading || info.is_running}
                        className="px-3.5 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-40 text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:cursor-not-allowed shadow-xs"
                      >
                        <Play size={13} />
                        <span>启动服务</span>
                      </button>

                      <button
                        onClick={() => handleServiceAction('stop')}
                        disabled={actionLoading || !info.is_running}
                        className="px-3.5 py-1.5 rounded-lg bg-rose-600 hover:bg-rose-700 disabled:opacity-40 text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:cursor-not-allowed shadow-xs"
                      >
                        <Square size={13} />
                        <span>停止服务</span>
                      </button>

                      <button
                        onClick={() => handleServiceAction('restart')}
                        disabled={actionLoading}
                        className="px-3.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 disabled:opacity-40 text-slate-700 dark:text-white text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer disabled:cursor-not-allowed shadow-xs"
                      >
                        <RotateCw size={13} className={actionLoading ? 'animate-spin' : ''} />
                        <span>重启服务</span>
                      </button>
                    </div>
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
};
