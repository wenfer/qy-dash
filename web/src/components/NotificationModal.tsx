import React, { useState, useEffect, useRef } from 'react';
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
  embedded?: boolean;
}

type TabType = 'telegram' | 'webhook' | 'events';

export const NotificationModal: React.FC<NotificationModalProps> = ({
  isOpen,
  onClose,
  embedded = false,
}) => {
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
  const [notifyResource, setNotifyResource] = useState(false);
  const [cpuThreshold, setCpuThreshold] = useState(90);
  const [memThreshold, setMemThreshold] = useState(90);
  const [diskThreshold, setDiskThreshold] = useState(90);
  const [loadThreshold, setLoadThreshold] = useState(0);
  const [durationSec, setDurationSec] = useState(60);
  const [cooldownMin, setCooldownMin] = useState(30);
  const [notifyQuota, setNotifyQuota] = useState(true);
  const [quotaWarnPct, setQuotaWarnPct] = useState(80);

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
  const closeTimerRef = useRef<number | null>(null);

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
        setNotifyResource(data.notify_on_resource_alert ?? false);
        setCpuThreshold(data.cpu_alert_threshold ?? 90);
        setMemThreshold(data.mem_alert_threshold ?? 90);
        setDiskThreshold(data.disk_alert_threshold ?? 90);
        setLoadThreshold(data.load_alert_threshold ?? 0);
        setDurationSec(data.resource_alert_duration_sec ?? 60);
        setCooldownMin(data.resource_alert_cooldown_min ?? 30);
        setNotifyQuota(data.notify_on_traffic_quota ?? true);
        setQuotaWarnPct(data.traffic_quota_threshold_pct ?? 80);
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
    return () => {
      if (closeTimerRef.current !== null) {
        window.clearTimeout(closeTimerRef.current);
        closeTimerRef.current = null;
      }
    };
  }, [isOpen]);

  const backdropProps = useModalBackdrop(onClose, isOpen);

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
    notify_on_resource_alert: notifyResource,
    cpu_alert_threshold: Number(cpuThreshold) || 0,
    mem_alert_threshold: Number(memThreshold) || 0,
    disk_alert_threshold: Number(diskThreshold) || 0,
    load_alert_threshold: Number(loadThreshold) || 0,
    resource_alert_duration_sec: Number(durationSec) || 60,
    resource_alert_cooldown_min: Number(cooldownMin) || 30,
    notify_on_traffic_quota: notifyQuota,
    traffic_quota_threshold_pct: Number(quotaWarnPct) || 80,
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
      setSaveStatus({ type: 'success', text: '通知配置已保存并生效' });
      if (!embedded) {
        if (closeTimerRef.current !== null) {
          window.clearTimeout(closeTimerRef.current);
        }
        closeTimerRef.current = window.setTimeout(() => {
          closeTimerRef.current = null;
          onClose();
        }, 1000);
      }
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

  const innerBody = (
    <>
      {/* Tab Switcher */}
      <div className={`flex border-b glass-chrome gap-2 ${embedded ? 'pb-0 mb-4' : 'px-6 pt-2'}`}>
          <button
            type="button"
            onClick={() => {
              setActiveTab('telegram');
              setTestResult(null);
            }}
            className={`px-3.5 py-2 text-xs font-semibold rounded-t-lg transition flex items-center space-x-1.5 border-b-2 cursor-pointer ${
              activeTab === 'telegram'
                ? 'border-accent text-accent bg-white/60 dark:bg-white/[0.08]'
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
                ? 'border-accent text-accent bg-white/60 dark:bg-white/[0.08]'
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
                ? 'border-accent text-accent bg-white/60 dark:bg-white/[0.08]'
                : 'border-transparent text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
            }`}
          >
            <Sliders size={13} />
            <span>事件订阅</span>
          </button>
        </div>

        {/* Modal Form */}
        <form onSubmit={handleSave}>
          <div className={embedded ? 'space-y-4' : 'p-6 max-h-[65vh] overflow-y-auto space-y-5'}>
            {loading ? (
              <div className="py-12 flex flex-col items-center justify-center space-y-3">
                <Loader2 size={24} className="animate-spin text-accent" />
                <span className="text-xs text-slate-500">正在载入通知设置...</span>
              </div>
            ) : (
              <>
                {/* Tab 1: Telegram */}
                {activeTab === 'telegram' && (
                  <div className="space-y-4">
                    {/* Enable Toggle */}
                    <div className="flex items-center justify-between p-3 rounded-lg glass-section">
                      <div>
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          启用 Telegram 告警推送
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer">
                        <input
                          type="checkbox"
                          checked={tgEnabled}
                          onChange={(e) => setTgEnabled(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                      </label>
                    </div>

                    {/* Bot Token */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        Bot Token <span className="text-bad">*</span>
                      </label>
                      <div className="relative">
                        <input
                          type={showTgToken ? 'text' : 'password'}
                          value={tgBotToken}
                          onChange={(e) => setTgBotToken(e.target.value)}
                          placeholder="例如: 123456789:ABCdefGhIJKlmNoPQRsTUVwxyZ"
                          className="w-full pl-3 pr-10 py-2 rounded-lg glass-input text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:border-accent"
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
                          className="text-accent inline-flex items-center space-x-0.5 hover:underline"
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
                        Chat ID <span className="text-bad">*</span>
                      </label>
                      <input
                        type="text"
                        value={tgChatId}
                        onChange={(e) => setTgChatId(e.target.value)}
                        placeholder="例如: 123456789 或群组 ID -100123456789"
                        className="w-full px-3 py-2 rounded-lg glass-input text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:border-accent"
                      />
                      <p className="text-2xs text-slate-500">
                        向{' '}
                        <a
                          href="https://t.me/userinfobot"
                          target="_blank"
                          rel="noreferrer"
                          className="text-accent inline-flex items-center space-x-0.5 hover:underline"
                        >
                          <span>@userinfobot</span>
                          <ExternalLink size={10} />
                        </a>{' '}
                        获取个人 ID；群组 ID 通常以 -100 开头。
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
                        className="w-full px-3 py-2 rounded-lg glass-input text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:border-accent"
                      />
                      <p className="text-2xs text-slate-500">
                        无法直连 Telegram 时可填写自建反代端点。
                      </p>
                    </div>

                    {/* Test Button & Inline Status */}
                    <div className="pt-2 flex flex-col gap-2">
                      <button
                        type="button"
                        onClick={() => handleTestChannel('telegram')}
                        disabled={testingChannel !== null}
                        className="self-start px-3 py-1.5 rounded-lg glass-btn text-xs font-semibold text-slate-800 dark:text-slate-200 inline-flex items-center space-x-1.5 disabled:opacity-50 cursor-pointer"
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
                          className={`p-3 rounded-md text-xs border flex items-start space-x-2 glass-section text-slate-800 dark:text-slate-200 ${
                            testResult.success
                              ? 'border-ok/40'
                              : 'border-bad/40'
                          }`}
                        >
                          {testResult.success ? (
                            <CheckCircle2 size={15} className="text-ok shrink-0 mt-0.5" />
                          ) : (
                            <AlertCircle size={15} className="text-bad shrink-0 mt-0.5" />
                          )}
                          <div className="leading-relaxed">
                            {testResult.success
                              ? '测试消息已成功送达 Telegram，请查看会话。'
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
                    <div className="flex items-center justify-between p-3 rounded-lg glass-section">
                      <div>
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          启用 Webhook 推送
                        </div>
                        <div className="text-2xs text-slate-500 mt-0.5">
                          HTTP POST JSON 推送至飞书、企业微信、Server酱等端点
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer">
                        <input
                          type="checkbox"
                          checked={webhookEnabled}
                          onChange={(e) => setWebhookEnabled(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                      </label>
                    </div>

                    {/* Webhook URL */}
                    <div className="space-y-1.5">
                      <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300">
                        Webhook 端点 URL <span className="text-bad">*</span>
                      </label>
                      <input
                        type="url"
                        value={webhookUrl}
                        onChange={(e) => setWebhookUrl(e.target.value)}
                        placeholder="例如: https://your-domain.com/api/webhook"
                        className="w-full px-3 py-2 rounded-lg glass-input text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:border-accent"
                      />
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
                          className="w-full pl-3 pr-10 py-2 rounded-lg glass-input text-xs text-slate-900 dark:text-white placeholder-slate-400 font-mono focus:outline-hidden focus:border-accent"
                        />
                        <button
                          type="button"
                          onClick={() => setShowWebhookSecret(!showWebhookSecret)}
                          className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                        >
                          {showWebhookSecret ? <EyeOff size={14} /> : <Eye size={14} />}
                        </button>
                      </div>
                    </div>

                    {/* Payload Compatibility Note */}
                    <div className="p-3 rounded-lg glass-section text-2xs text-slate-600 dark:text-slate-400 space-y-1">
                      <div className="font-semibold text-slate-700 dark:text-slate-300">请求字段:</div>
                      <p>
                        <code className="font-mono">event</code>、<code className="font-mono">title</code>、<code className="font-mono">message</code>、<code className="font-mono">server_name</code>、<code className="font-mono">server_host</code>，另含 <code className="font-mono">content</code>（Discord）与 <code className="font-mono">text</code>（Slack）。
                      </p>
                    </div>

                    {/* Test Button & Inline Status */}
                    <div className="pt-2 flex flex-col gap-2">
                      <button
                        type="button"
                        onClick={() => handleTestChannel('webhook')}
                        disabled={testingChannel !== null}
                        className="self-start px-3 py-1.5 rounded-lg glass-btn text-xs font-semibold text-slate-800 dark:text-slate-200 inline-flex items-center space-x-1.5 disabled:opacity-50 cursor-pointer"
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
                          className={`p-3 rounded-md text-xs border flex items-start space-x-2 bg-white/50 dark:bg-white/[0.05] text-slate-800 dark:text-slate-200 ${
                            testResult.success
                              ? 'border-ok/40'
                              : 'border-bad/40'
                          }`}
                        >
                          {testResult.success ? (
                            <CheckCircle2 size={15} className="text-ok shrink-0 mt-0.5" />
                          ) : (
                            <AlertCircle size={15} className="text-bad shrink-0 mt-0.5" />
                          )}
                          <div className="leading-relaxed">
                            {testResult.success
                              ? 'Webhook 测试请求已触发并收到 2xx 成功响应。'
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
                    <div className="flex items-center justify-between p-3.5 rounded-lg glass-section">
                      <div className="pr-4">
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          服务器离线失联报警
                        </div>
                        <div className="text-2xs text-slate-500 mt-1 leading-relaxed">
                          心跳中断超过 15 秒即告警。内置防抖，避免网络抖动时反复推送。
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer shrink-0">
                        <input
                          type="checkbox"
                          checked={notifyOffline}
                          onChange={(e) => setNotifyOffline(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                      </label>
                    </div>

                    {/* Event: Server Online */}
                    <div className="flex items-center justify-between p-3.5 rounded-lg glass-section">
                      <div className="pr-4">
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          服务器恢复上线提醒
                        </div>
                        <div className="text-2xs text-slate-500 mt-1 leading-relaxed">
                          离线主机恢复并重新上报心跳时，发送恢复通知。
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer shrink-0">
                        <input
                          type="checkbox"
                          checked={notifyOnline}
                          onChange={(e) => setNotifyOnline(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                      </label>
                    </div>

                    {/* Event: Server Expiry */}
                    <div className="flex items-center justify-between p-3.5 rounded-lg glass-section">
                      <div className="pr-4">
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                          VPS 账单到期续费提醒
                        </div>
                        <div className="text-2xs text-slate-500 mt-1 leading-relaxed">
                          每日检查，在到期前 7 天、3 天、1 天及当天提醒，避免欠费被销毁。
                        </div>
                      </div>
                      <label className="relative inline-flex items-center cursor-pointer shrink-0">
                        <input
                          type="checkbox"
                          checked={notifyExpiry}
                          onChange={(e) => setNotifyExpiry(e.target.checked)}
                          className="sr-only peer"
                        />
                        <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                      </label>
                    </div>

                    {/* Event: Resource Thresholds */}
                    <div className="p-3.5 rounded-lg glass-section space-y-3">
                      <div className="flex items-center justify-between">
                        <div className="pr-4">
                          <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                            资源负载超阈值告警 (CPU / 内存 / 磁盘 / Load)
                          </div>
                          <div className="text-2xs text-slate-500 mt-0.5">
                            持续超标达到设定秒数后触发告警，回落 5% 后自动发送恢复通知（0 表示关闭该项）
                          </div>
                        </div>
                        <label className="relative inline-flex items-center cursor-pointer shrink-0">
                          <input
                            type="checkbox"
                            checked={notifyResource}
                            onChange={(e) => setNotifyResource(e.target.checked)}
                            className="sr-only peer"
                          />
                          <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                        </label>
                      </div>
                      {notifyResource && (
                        <div className="grid grid-cols-2 sm:grid-cols-3 gap-2.5 text-2xs">
                          <div>
                            <label className="block text-slate-500 mb-1">CPU 阈值 (%)</label>
                            <input type="number" min={0} max={100} value={cpuThreshold} onChange={(e) => setCpuThreshold(Number(e.target.value))} className="w-full glass-input rounded px-2 py-1 font-mono text-xs" />
                          </div>
                          <div>
                            <label className="block text-slate-500 mb-1">内存阈值 (%)</label>
                            <input type="number" min={0} max={100} value={memThreshold} onChange={(e) => setMemThreshold(Number(e.target.value))} className="w-full glass-input rounded px-2 py-1 font-mono text-xs" />
                          </div>
                          <div>
                            <label className="block text-slate-500 mb-1">磁盘阈值 (%)</label>
                            <input type="number" min={0} max={100} value={diskThreshold} onChange={(e) => setDiskThreshold(Number(e.target.value))} className="w-full glass-input rounded px-2 py-1 font-mono text-xs" />
                          </div>
                          <div>
                            <label className="block text-slate-500 mb-1">Load1 阈值 (0关闭)</label>
                            <input type="number" min={0} step="0.5" value={loadThreshold} onChange={(e) => setLoadThreshold(Number(e.target.value))} className="w-full glass-input rounded px-2 py-1 font-mono text-xs" />
                          </div>
                          <div>
                            <label className="block text-slate-500 mb-1">持续时间 (秒)</label>
                            <input type="number" min={10} value={durationSec} onChange={(e) => setDurationSec(Number(e.target.value))} className="w-full glass-input rounded px-2 py-1 font-mono text-xs" />
                          </div>
                          <div>
                            <label className="block text-slate-500 mb-1">静默冷却 (分钟)</label>
                            <input type="number" min={1} value={cooldownMin} onChange={(e) => setCooldownMin(Number(e.target.value))} className="w-full glass-input rounded px-2 py-1 font-mono text-xs" />
                          </div>
                        </div>
                      )}
                    </div>

                    {/* Event: Monthly Traffic Quota */}
                    <div className="p-3.5 rounded-lg glass-section space-y-2.5">
                      <div className="flex items-center justify-between">
                        <div className="pr-4">
                          <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                            月度流量配额预警与超限告警
                          </div>
                          <div className="text-2xs text-slate-500 mt-0.5">
                            为节点设置月流量上限后，达到预警百分比与 100% 耗尽时自动推送提醒
                          </div>
                        </div>
                        <label className="relative inline-flex items-center cursor-pointer shrink-0">
                          <input
                            type="checkbox"
                            checked={notifyQuota}
                            onChange={(e) => setNotifyQuota(e.target.checked)}
                            className="sr-only peer"
                          />
                          <div className="w-9 h-5 bg-slate-300 peer-focus:outline-hidden rounded-full peer dark:bg-slate-700 peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-transform after:duration-150 dark:border-slate-600 peer-checked:bg-accent"></div>
                        </label>
                      </div>
                      {notifyQuota && (
                        <div className="flex items-center gap-2 text-2xs">
                          <span className="text-slate-500">提前预警阈值 (%):</span>
                          <input type="number" min={10} max={99} value={quotaWarnPct} onChange={(e) => setQuotaWarnPct(Number(e.target.value))} className="w-20 glass-input rounded px-2 py-1 font-mono text-xs" />
                        </div>
                      )}
                    </div>
                  </div>
                )}
              </>
            )}

            {/* Global Save Status Alert */}
            {saveStatus && (
              <div
                className={`p-3 rounded-md text-xs border flex items-center space-x-2 glass-section text-slate-800 dark:text-slate-200 ${
                  saveStatus.type === 'success'
                    ? 'border-ok/40'
                    : 'border-bad/40'
                }`}
              >
                {saveStatus.type === 'success' ? (
                  <CheckCircle2 size={15} className="text-ok shrink-0" />
                ) : (
                  <AlertCircle size={15} className="text-bad shrink-0" />
                )}
                <span>{saveStatus.text}</span>
              </div>
            )}
          </div>

          {/* Modal Footer */}
          <div className={`flex items-center justify-end space-x-3 ${embedded ? 'pt-4 mt-4 border-t border-slate-200/70 dark:border-white/10' : 'px-6 py-4 border-t glass-chrome'}`}>
            {!embedded && (
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-lg glass-btn text-xs font-semibold text-slate-700 dark:text-slate-300 cursor-pointer"
              >
                取消
              </button>
            )}
            <button
              type="submit"
              disabled={saving || loading}
              className="px-4 py-2 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold transition flex items-center space-x-1.5 shadow-xs disabled:opacity-50 cursor-pointer"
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
    </>
  );

  if (embedded) return innerBody;

  return (
    <div
      className="fixed inset-0 z-50 overflow-y-auto glass-backdrop flex items-center justify-center p-3 sm:p-4"
      {...backdropProps}
    >
      <div
        className="relative glass-modal rounded-xl w-full max-w-xl overflow-hidden my-8"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between px-6 py-4 border-b glass-chrome">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-white flex items-center space-x-2">
              <Bell size={20} className="text-accent" />
              <span>告警通知配置</span>
            </h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              实时接收服务器离线、恢复与到期续费通知
            </p>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>
        {innerBody}
      </div>
    </div>
  );
};
