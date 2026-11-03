import React, { useState, useEffect } from 'react';
import {
  Bell,
  X,
  Send,
  Webhook,
  Sliders,
  CheckCircle2,
  AlertCircle,
  Loader2,
  Eye,
  EyeOff,
  Check,
  ExternalLink,
} from 'lucide-react';
import { NotificationConfig, NotificationTestResult } from '../types';
import { apiFetch } from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface NotificationModalProps {
  isOpen: boolean;
  onClose: () => void;
}

type TabType = 'telegram' | 'webhook' | 'events';

export const NotificationModal: React.FC<NotificationModalProps> = ({ isOpen, onClose }) => {
  const [activeTab, setActiveTab] = useState<TabType>('telegram');

  // Form states
  const [tgEnabled, setTgEnabled] = useState(false);
  const [tgBotToken, setTgBotToken] = useState('');
  const [tgChatId, setTgChatId] = useState('');
  const [tgApiHost, setTgApiHost] = useState('');
  const [showTgToken, setShowTgToken] = useState(false);

  const [webhookEnabled, setWebhookEnabled] = useState(false);
  const [webhookUrl, setWebhookUrl] = useState('');
  const [webhookSecret, setWebhookSecret] = useState('');
  const [showWebhookSecret, setShowWebhookSecret] = useState(false);

  const [notifyOffline, setNotifyOffline] = useState(true);
  const [notifyOnline, setNotifyOnline] = useState(true);
  const [notifyExpiry, setNotifyExpiry] = useState(true);

  // Status & testing states
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testingChannel, setTestingChannel] = useState<'telegram' | 'webhook' | null>(null);
  const [testResult, setTestResult] = useState<{
    channel: 'telegram' | 'webhook';
    success: boolean;
    error?: string;
  } | null>(null);
  const [saveStatus, setSaveStatus] = useState<{
    type: 'success' | 'error';
    text: string;
  } | null>(null);

  // Load configuration from backend
  const loadConfig = async () => {
    setLoading(true);
    setSaveStatus(null);
    setTestResult(null);
    try {
      const res = await apiFetch('/api/v1/notifications');
      if (res.ok) {
        const data: NotificationConfig = await res.json();
        setTgEnabled(data.telegram_enabled ?? false);
        setTgBotToken(data.telegram_bot_token || '');
        setTgChatId(data.telegram_chat_id || '');
        setTgApiHost(data.telegram_api_host || '');

        setWebhookEnabled(data.webhook_enabled ?? false);
        setWebhookUrl(data.webhook_url || '');
        setWebhookSecret(data.webhook_secret || '');

        setNotifyOffline(data.notify_on_server_offline ?? true);
        setNotifyOnline(data.notify_on_server_online ?? true);
        setNotifyExpiry(data.notify_on_server_expiry ?? true);
      }
    } catch {
      setSaveStatus({ type: 'error', text: '无法加载当前通知配置' });
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (isOpen) {
      void loadConfig();
    }
  }, [isOpen]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen) return null;

  // Build current draft config object
  const getCurrentDraftConfig = (): NotificationConfig => ({
    telegram_enabled: tgEnabled,
    telegram_bot_token: tgBotToken.trim(),
    telegram_chat_id: tgChatId.trim(),
    telegram_api_host: tgApiHost.trim(),
    webhook_enabled: webhookEnabled,
    webhook_url: webhookUrl.trim(),
    webhook_secret: webhookSecret.trim(),
    notify_on_server_offline: notifyOffline,
    notify_on_server_online: notifyOnline,
    notify_on_server_expiry: notifyExpiry,
  });

  // Handle Save
  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setSaveStatus(null);

    const cfg = getCurrentDraftConfig();

    try {
      const res = await apiFetch('/api/v1/notifications', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(cfg),
      });
      const data = await res.json();
      if (!res.ok) {
        throw new Error(data.error || '保存通知配置失败');
      }
      setSaveStatus({ type: 'success', text: '通知配置已安全保存并生效' });
      setTimeout(() => setSaveStatus(null), 3000);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      setSaveStatus({ type: 'error', text: msg });
    } finally {
      setSaving(false);
    }
  };

  // Handle Test Channel
  const handleTestChannel = async (channel: 'telegram' | 'webhook') => {
    setTestingChannel(channel);
    setTestResult(null);

    const cfg = getCurrentDraftConfig();

    try {
      const res = await apiFetch('/api/v1/notifications/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          channel,
          config: cfg,
        }),
      });

      const data: NotificationTestResult = await res.json();
      if (!res.ok) {
        throw new Error((data as unknown as { error?: string })?.error || '测试请求触发失败');
      }

      if (channel === 'telegram') {
        if (data.telegram?.success) {
          setTestResult({ channel: 'telegram', success: true });
        } else {
          setTestResult({
            channel: 'telegram',
            success: false,
            error: data.telegram?.error || '发送失败，请检查 Bot Token 与 Chat ID',
          });
        }
      } else if (channel === 'webhook') {
        if (data.webhook?.success) {
          setTestResult({ channel: 'webhook', success: true });
        } else {
          setTestResult({
            channel: 'webhook',
            success: false,
            error: data.webhook?.error || 'Webhook 请求失败，请检查目标地址是否可达',
          });
        }
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      setTestResult({ channel, success: false, error: msg });
    } finally {
      setTestingChannel(null);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 overflow-y-auto bg-slate-900/60 backdrop-blur-xs flex items-center justify-center p-3 sm:p-4"
      {...backdropProps}
    >
      <div
        className="relative bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl shadow-2xl w-full max-w-xl overflow-hidden transition-all my-8"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Modal Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-850/50">
          <div className="flex items-center space-x-3">
            <div className="w-8 h-8 rounded-lg bg-sky-50 dark:bg-sky-500/10 border border-sky-200 dark:border-sky-500/20 flex items-center justify-center text-sky-600 dark:text-sky-400">
              <Bell size={18} />
            </div>
            <div>
              <h2 className="text-base font-semibold text-slate-900 dark:text-white">告警通知配置</h2>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                实时接收服务器离线、恢复与到期续费通知
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition"
          >
            <X size={18} />
          </button>
        </div>

        {/* Tab Switcher */}
        <div className="flex border-b border-slate-200 dark:border-slate-800 bg-slate-100/60 dark:bg-slate-950/40 px-6 pt-2 gap-2">
          <button
            type="button"
            onClick={() => {
              setActiveTab('telegram');
              setTestResult(null);
            }}
            className={`px-3.5 py-2 text-xs font-semibold rounded-t-lg transition flex items-center space-x-1.5 border-b-2 cursor-pointer ${
              activeTab === 'telegram'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 bg-white dark:bg-slate-900 shadow-2xs'
                : 'border-transparent text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
            }`}
          >
            <Send size={13} />
            <span>Telegram 机器人</span>
          </button>

          <button
            type="button"
            onClick={() => {
              setActiveTab('webhook');
              setTestResult(null);
            }}
            className={`px-3.5 py-2 text-xs font-semibold rounded-t-lg transition flex items-center space-x-1.5 border-b-2 cursor-pointer ${
              activeTab === 'webhook'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 bg-white dark:bg-slate-900 shadow-2xs'
                : 'border-transparent text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
            }`}
          >
            <Webhook size={13} />
            <span>Webhook 推送</span>
          </button>

          <button
            type="button"
            onClick={() => {
              setActiveTab('events');
              setTestResult(null);
            }}
            className={`px-3.5 py-2 text-xs font-semibold rounded-t-lg transition flex items-center space-x-1.5 border-b-2 cursor-pointer ${
              activeTab === 'events'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 bg-white dark:bg-slate-900 shadow-2xs'
                : 'border-transparent text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
            }`}
          >
            <Sliders size={13} />
            <span>事件订阅</span>
          </button>
        </div>

        {/* Modal Form */}
        <form onSubmit={handleSave}>
          <div className="p-6 max-h-[65vh] overflow-y-auto space-y-5">
            {loading ? (
              <div className="py-12 flex flex-col items-center justify-center space-y-3">
                <Loader2 size={24} className="animate-spin text-sky-600 dark:text-sky-400" />
                <span className="text-xs text-slate-500">正在载入通知设置...</span>
              </div>
            ) : (
              <>
                {/* Tab 1: Telegram */}
                {activeTab === 'telegram' && (
                  <div className="space-y-4">
                    {/* Enable Toggle */}
                    <div className="flex items-center justify-between p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-850/40">
                      <div>
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          启用 Telegram 告警推送
                        </div>
                        <div className="text-2xs text-slate-500 mt-0.5">
                          通过 Telegram Bot 实时接收节点失联、恢复与到期告警消息
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer">
                        <input
                          type="checkbox"
                          checked={tgEnabled}
                          onChange={(e) => setTgEnabled(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all dark:border-slate-600 peer-checked:bg-sky-600"></div>
                      </label>
                    </div>

                    {/* Bot Token */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        Bot Token <span className="text-rose-500">*</span>
                      </label>
                      <div className="relative">
                        <input
                          type={showTgToken ? 'text' : 'password'}
                          value={tgBotToken}
                          onChange={(e) => setTgBotToken(e.target.value)}
                          placeholder="例如: 123456789:ABCdefGhIJKlmNoPQRsTUVwxyZ"
                          className="w-full pl-3 pr-10 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                        />
                        <button
                          type="button"
                          onClick={() => setShowTgToken(!showTgToken)}
                          className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                        >
                          {showTgToken ? <EyeOff size={14} /> : <Eye size={14} />}
                        </button>
                      </div>
                      <p className="text-2xs text-slate-500">
                        可向 Telegram 官方{' '}
                        <a
                          href="https://t.me/BotFather"
                          target="_blank"
                          rel="noreferrer"
                          className="text-sky-600 dark:text-sky-400 inline-flex items-center space-x-0.5 hover:underline"
                        >
                          <span>@BotFather</span>
                          <ExternalLink size={10} />
                        </a>{' '}
                        发送 <code className="font-mono text-slate-600 dark:text-slate-400">/newbot</code> 免费创建机器人获取。
                      </p>
                    </div>

                    {/* Chat ID */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        Chat ID <span className="text-rose-500">*</span>
                      </label>
                      <input
                        type="text"
                        value={tgChatId}
                        onChange={(e) => setTgChatId(e.target.value)}
                        placeholder="例如: 123456789 或群组 ID -100123456789"
                        className="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                      <p className="text-2xs text-slate-500">
                        个人接收可向{' '}
                        <a
                          href="https://t.me/userinfobot"
                          target="_blank"
                          rel="noreferrer"
                          className="text-sky-600 dark:text-sky-400 inline-flex items-center space-x-0.5 hover:underline"
                        >
                          <span>@userinfobot</span>
                          <ExternalLink size={10} />
                        </a>{' '}
                        获取；群组或频道接收请先将机器人加入群组，Chat ID 通常为以 -100 开头的长负数。
                      </p>
                    </div>

                    {/* Custom Telegram API Host (Optional for reverse proxies) */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        自定义 API 地址 <span className="text-2xs font-normal text-slate-400">(可选)</span>
                      </label>
                      <input
                        type="text"
                        value={tgApiHost}
                        onChange={(e) => setTgApiHost(e.target.value)}
                        placeholder="默认: https://api.telegram.org"
                        className="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                      <p className="text-2xs text-slate-500">
                        如国内控制端无法直连 Telegram，可配置反代端点（如自建 Cloudflare Worker 反向代理）。
                      </p>
                    </div>

                    {/* Test Button & Inline Status */}
                    <div className="pt-2 flex flex-col gap-2">
                      <button
                        type="button"
                        onClick={() => handleTestChannel('telegram')}
                        disabled={testingChannel !== null}
                        className="self-start px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-semibold text-slate-800 dark:text-slate-200 transition inline-flex items-center space-x-1.5 disabled:opacity-50 cursor-pointer"
                      >
                        {testingChannel === 'telegram' ? (
                          <>
                            <Loader2 size={13} className="animate-spin" />
                            <span>正在发送测试消息...</span>
                          </>
                        ) : (
                          <>
                            <Send size={13} />
                            <span>发送 Telegram 测试通知</span>
                          </>
                        )}
                      </button>

                      {testResult && testResult.channel === 'telegram' && (
                        <div
                          className={`p-3 rounded-lg text-xs border flex items-start space-x-2 ${
                            testResult.success
                              ? 'bg-emerald-50 dark:bg-emerald-500/10 border-emerald-200 dark:border-emerald-500/20 text-emerald-800 dark:text-emerald-300'
                              : 'bg-rose-50 dark:bg-rose-500/10 border-rose-200 dark:border-rose-500/20 text-rose-800 dark:text-rose-300'
                          }`}
                        >
                          {testResult.success ? (
                            <CheckCircle2 size={15} className="text-emerald-600 shrink-0 mt-0.5" />
                          ) : (
                            <AlertCircle size={15} className="text-rose-600 shrink-0 mt-0.5" />
                          )}
                          <div className="leading-relaxed">
                            {testResult.success
                              ? '测试消息已成功推送至 Telegram，请打开客户端查收！'
                              : `测试推送失败: ${testResult.error}`}
                          </div>
                        </div>
                      )}
                    </div>
                  </div>
                )}

                {/* Tab 2: Webhook */}
                {activeTab === 'webhook' && (
                  <div className="space-y-4">
                    {/* Enable Toggle */}
                    <div className="flex items-center justify-between p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-850/40">
                      <div>
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          启用 Webhook 推送
                        </div>
                        <div className="text-2xs text-slate-500 mt-0.5">
                          通过 HTTP POST JSON 实时将告警推送到外部接口、Server酱、飞书、企业微信或自定义中继
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer">
                        <input
                          type="checkbox"
                          checked={webhookEnabled}
                          onChange={(e) => setWebhookEnabled(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all dark:border-slate-600 peer-checked:bg-sky-600"></div>
                      </label>
                    </div>

                    {/* Webhook URL */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        Webhook 端点 URL <span className="text-rose-500">*</span>
                      </label>
                      <input
                        type="url"
                        value={webhookUrl}
                        onChange={(e) => setWebhookUrl(e.target.value)}
                        placeholder="例如: https://your-domain.com/api/webhook"
                        className="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                      <p className="text-2xs text-slate-500">
                        系统将发起标准 <code className="font-mono">POST</code> 请求，请求头附带 <code className="font-mono">Content-Type: application/json</code>。
                      </p>
                    </div>

                    {/* Webhook Secret */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        签名密钥 Token <span className="text-2xs font-normal text-slate-400">(可选)</span>
                      </label>
                      <div className="relative">
                        <input
                          type={showWebhookSecret ? 'text' : 'password'}
                          value={webhookSecret}
                          onChange={(e) => setWebhookSecret(e.target.value)}
                          placeholder="可选的安全校验 Token"
                          className="w-full pl-3 pr-10 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                        />
                        <button
                          type="button"
                          onClick={() => setShowWebhookSecret(!showWebhookSecret)}
                          className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                        >
                          {showWebhookSecret ? <EyeOff size={14} /> : <Eye size={14} />}
                        </button>
                      </div>
                      <p className="text-2xs text-slate-500">
                        配置后将随请求头 <code className="font-mono">X-Webhook-Secret</code> 及 JSON 载荷中的 <code className="font-mono">secret</code> 字段同步发送。
                      </p>
                    </div>

                    {/* Payload Compatibility Note */}
                    <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 text-2xs text-slate-600 dark:text-slate-400 space-y-1">
                      <div className="font-semibold text-slate-700 dark:text-slate-300">📌 通用格式兼容说明:</div>
                      <p>
                        载荷包含标准字段: <code className="font-mono">event</code>, <code className="font-mono">title</code>, <code className="font-mono">message</code>, <code className="font-mono">server_name</code>, <code className="font-mono">server_host</code>。同时内置 <code className="font-mono">content</code>（适配 Discord）与 <code className="font-mono">text</code>（适配 Slack），无需中间件即可直接对接各类群聊机器人。
                      </p>
                    </div>

                    {/* Test Button & Inline Status */}
                    <div className="pt-2 flex flex-col gap-2">
                      <button
                        type="button"
                        onClick={() => handleTestChannel('webhook')}
                        disabled={testingChannel !== null}
                        className="self-start px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-semibold text-slate-800 dark:text-slate-200 transition inline-flex items-center space-x-1.5 disabled:opacity-50 cursor-pointer"
                      >
                        {testingChannel === 'webhook' ? (
                          <>
                            <Loader2 size={13} className="animate-spin" />
                            <span>正在发起 Webhook 请求...</span>
                          </>
                        ) : (
                          <>
                            <Webhook size={13} />
                            <span>发送 Webhook 测试请求</span>
                          </>
                        )}
                      </button>

                      {testResult && testResult.channel === 'webhook' && (
                        <div
                          className={`p-3 rounded-lg text-xs border flex items-start space-x-2 ${
                            testResult.success
                              ? 'bg-emerald-50 dark:bg-emerald-500/10 border-emerald-200 dark:border-emerald-500/20 text-emerald-800 dark:text-emerald-300'
                              : 'bg-rose-50 dark:bg-rose-500/10 border-rose-200 dark:border-rose-500/20 text-rose-800 dark:text-rose-300'
                          }`}
                        >
                          {testResult.success ? (
                            <CheckCircle2 size={15} className="text-emerald-600 shrink-0 mt-0.5" />
                          ) : (
                            <AlertCircle size={15} className="text-rose-600 shrink-0 mt-0.5" />
                          )}
                          <div className="leading-relaxed">
                            {testResult.success
                              ? 'Webhook 测试请求已成功触发并收到 2xx 响应！'
                              : `Webhook 测试失败: ${testResult.error}`}
                          </div>
                        </div>
                      )}
                    </div>
                  </div>
                )}

                {/* Tab 3: Event Subscriptions */}
                {activeTab === 'events' && (
                  <div className="space-y-3">
                    <div className="text-xs text-slate-500 mb-2">
                      勾选需要向已启用渠道（Telegram / Webhook）推送的告警事件类型：
                    </div>

                    {/* Event: Server Offline */}
                    <div className="flex items-center justify-between p-3.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-850/40">
                      <div className="pr-4">
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                          <span className="w-2 h-2 rounded-full bg-rose-500" />
                          <span>服务器离线失联报警</span>
                        </div>
                        <div className="text-2xs text-slate-500 mt-1 leading-relaxed">
                          被控端连续心跳中断超过 15 秒脱机时立即发出告警。内置防抖机制，避免因网络瞬断反复轰炸。
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer shrink-0">
                        <input
                          type="checkbox"
                          checked={notifyOffline}
                          onChange={(e) => setNotifyOffline(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all dark:border-slate-600 peer-checked:bg-sky-600"></div>
                      </label>
                    </div>

                    {/* Event: Server Online */}
                    <div className="flex items-center justify-between p-3.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-850/40">
                      <div className="pr-4">
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                          <span className="w-2 h-2 rounded-full bg-emerald-500" />
                          <span>服务器恢复上线提醒</span>
                        </div>
                        <div className="text-2xs text-slate-500 mt-1 leading-relaxed">
                          原先处于离线状态的主机重新恢复网络连接并成功上报心跳时，发送恢复通知。
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer shrink-0">
                        <input
                          type="checkbox"
                          checked={notifyOnline}
                          onChange={(e) => setNotifyOnline(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all dark:border-slate-600 peer-checked:bg-sky-600"></div>
                      </label>
                    </div>

                    {/* Event: Server Expiry */}
                    <div className="flex items-center justify-between p-3.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-850/40">
                      <div className="pr-4">
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                          <span className="w-2 h-2 rounded-full bg-amber-500" />
                          <span>VPS 账单到期续费提醒</span>
                        </div>
                        <div className="text-2xs text-slate-500 mt-1 leading-relaxed">
                          后台每日自动巡检，在主机到期前 7 天、3 天、1 天以及当天通过通知渠道推送预警，防范 VPS 忘缴欠费被销毁。
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer shrink-0">
                        <input
                          type="checkbox"
                          checked={notifyExpiry}
                          onChange={(e) => setNotifyExpiry(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all dark:border-slate-600 peer-checked:bg-sky-600"></div>
                      </label>
                    </div>
                  </div>
                )}
              </>
            )}

            {/* Global Save Status Alert */}
            {saveStatus && (
              <div
                className={`p-3 rounded-lg text-xs border flex items-center space-x-2 ${
                  saveStatus.type === 'success'
                    ? 'bg-emerald-50 dark:bg-emerald-500/10 border-emerald-200 dark:border-emerald-500/20 text-emerald-800 dark:text-emerald-300'
                    : 'bg-rose-50 dark:bg-rose-500/10 border-rose-200 dark:border-rose-500/20 text-rose-800 dark:text-rose-300'
                }`}
              >
                {saveStatus.type === 'success' ? (
                  <CheckCircle2 size={15} className="text-emerald-600 shrink-0" />
                ) : (
                  <AlertCircle size={15} className="text-rose-600 shrink-0" />
                )}
                <span>{saveStatus.text}</span>
              </div>
            )}
          </div>

          {/* Modal Footer */}
          <div className="flex items-center justify-end space-x-3 px-6 py-4 border-t border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-850/50">
            <button
              type="button"
              onClick={onClose}
              className="px-4 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-semibold text-slate-700 dark:text-slate-300 transition cursor-pointer"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={saving || loading}
              className="px-4 py-2 rounded-lg bg-sky-600 hover:bg-sky-500 dark:bg-sky-500 dark:hover:bg-sky-400 text-white text-xs font-semibold transition flex items-center space-x-1.5 shadow-xs disabled:opacity-50 cursor-pointer"
            >
              {saving ? (
                <>
                  <Loader2 size={13} className="animate-spin" />
                  <span>正在保存...</span>
                </>
              ) : (
                <>
                  <Check size={14} />
                  <span>保存通知设置</span>
                </>
              )}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
