import React, { createContext, useContext, useState, useEffect, useCallback } from 'react';

export type Locale = 'zh-CN' | 'zh-TW' | 'en-US' | 'ja-JP';

export const LOCALE_STORAGE_KEY = 'qy_locale';

export const LOCALE_OPTIONS: { code: Locale; label: string }[] = [
  { code: 'zh-CN', label: '简体中文' },
  { code: 'zh-TW', label: '繁體中文' },
  { code: 'en-US', label: 'English' },
  { code: 'ja-JP', label: '日本語' },
];

const messages: Record<Locale, Record<string, string>> = {
  'zh-CN': {
    'app.title': 'QY-DASH',
    'nav.servers': '主机监控',
    'nav.subscriptions': '订阅转换',
    'nav.scripts': '脚本库',
    'nav.automation': '运维自动化',
    'nav.ping': 'Ping 拨测',
    'nav.publicStatus': '状态页',
    'header.wsConnected': '实时监控已连接',
    'header.wsReconnecting': '正在重新连接...',
    'header.portCheck': '端口检测',
    'header.cloudflare': 'Cloudflare DNS',
    'header.notifications': '告警通知',
    'header.plugins': '插件市场',
    'header.systemSettings': '系统设置',
    'header.addHost': '添加主机',
    'header.logout': '退出登录',
    'header.login': '管理员登录',
    'overview.cluster': '集群状态',
    'overview.onlineRate': '{rate}% 在线',
    'overview.bandwidth': '实时带宽',
    'overview.traffic': '当月流量',
    'overview.proxyCore': '代理核心',
    'status.online': '在线',
    'status.offline': '离线',
    'status.publicDisabled': '公开状态页未开启，请先登录控制台。',
    'status.visitorBanner': '公开只读状态页（已隐藏 IP、账单及管理操作）',
    'chart.title': '历史负载与网络趋势',
    'chart.pingTitle': '定时 Ping 拨测走势',
    'chart.cpuMem': 'CPU / 内存',
    'chart.network': '网络带宽',
    'chart.latency': '延迟 / 连接数',
    'chart.lossRate': '丢包率',
    'chart.noData': '暂无足够采样数据（探针每 30 秒记录一次快照）',
    'quota.monthlyTraffic': '月度流量配额',
    'quota.unlimited': '不限流量',
    'quota.resetDay': '每月 {day} 日重置',
    'quota.calendarReset': '自然月 1 日重置',
    'auth.loginTitle': 'QY-DASH 控制台',
    'auth.username': '用户名',
    'auth.password': '访问密码',
    'auth.submit': '登 录',
    'auth.verifying': '正在验证...',
    'auth.totpTitle': '两步验证 (2FA)',
    'auth.totpHint': '请输入验证器 App 中的 6 位动态口令或备用恢复码',
    'auth.totpCode': '6 位动态验证码 / 恢复码',
    'auth.verifyBtn': '验证并登录',
    'auth.back': '返回账号密码',
    'auth.ssoLogin': '使用 {provider} 登录 (SSO)',
  },
  'zh-TW': {
    'app.title': 'QY-DASH',
    'nav.servers': '主機監控',
    'nav.subscriptions': '訂閱轉換',
    'nav.scripts': '腳本庫',
    'nav.automation': '運維自動化',
    'nav.ping': 'Ping 撥測',
    'nav.publicStatus': '公開狀態頁',
    'header.wsConnected': '即時監控已連線',
    'header.wsReconnecting': '正在重新連線...',
    'header.portCheck': '連接埠檢測',
    'header.cloudflare': 'Cloudflare DNS',
    'header.notifications': '告警通知',
    'header.plugins': '外掛市集',
    'header.systemSettings': '系統設定',
    'header.addHost': '新增主機',
    'header.logout': '登出',
    'header.login': '管理員登入',
    'overview.cluster': '叢集狀態',
    'overview.onlineRate': '{rate}% 在線',
    'overview.bandwidth': '即時頻寬',
    'overview.traffic': '本月流量',
    'overview.proxyCore': '代理核心',
    'status.online': '在線',
    'status.offline': '離線',
    'status.publicDisabled': '公開狀態頁尚未開啟，請先登入控制台。',
    'status.visitorBanner': '公開唯讀狀態頁（已隱藏 IP、帳單與管理操作）',
    'chart.title': '歷史負載與網路趨勢',
    'chart.pingTitle': '定時 Ping 撥測走勢',
    'chart.cpuMem': 'CPU / 記憶體',
    'chart.network': '網路頻寬',
    'chart.latency': '延遲 / 連線數',
    'chart.lossRate': '封包遺失率',
    'chart.noData': '暫無足夠取樣資料（探針每 30 秒記錄一次）',
    'quota.monthlyTraffic': '每月流量配額',
    'quota.unlimited': '不限流量',
    'quota.resetDay': '每月 {day} 日重設',
    'quota.calendarReset': '自然月 1 日重設',
    'auth.loginTitle': 'QY-DASH 控制台',
    'auth.username': '使用者名稱',
    'auth.password': '存取密碼',
    'auth.submit': '登 入',
    'auth.verifying': '驗證中...',
    'auth.totpTitle': '雙因素驗證 (2FA)',
    'auth.totpHint': '請輸入驗證器 App 中的 6 位動態驗證碼或復原碼',
    'auth.totpCode': '6 位驗證碼 / 復原碼',
    'auth.verifyBtn': '驗證並登入',
    'auth.back': '返回帳號密碼',
    'auth.ssoLogin': '使用 {provider} 登入 (SSO)',
  },
  'en-US': {
    'app.title': 'QY-DASH',
    'nav.servers': 'Servers',
    'nav.subscriptions': 'Subscriptions',
    'nav.scripts': 'Scripts',
    'nav.automation': 'Automation',
    'nav.ping': 'Ping Monitor',
    'nav.publicStatus': 'Status Page',
    'header.wsConnected': 'Live Stream Connected',
    'header.wsReconnecting': 'Reconnecting...',
    'header.portCheck': 'Port Check',
    'header.cloudflare': 'Cloudflare DNS',
    'header.notifications': 'Alerts',
    'header.plugins': 'Plugins',
    'header.systemSettings': 'Settings',
    'header.addHost': 'Add Host',
    'header.logout': 'Sign Out',
    'header.login': 'Admin Login',
    'overview.cluster': 'Cluster Health',
    'overview.onlineRate': '{rate}% Online',
    'overview.bandwidth': 'Live Bandwidth',
    'overview.traffic': 'Monthly Traffic',
    'overview.proxyCore': 'Proxy Cores',
    'status.online': 'Online',
    'status.offline': 'Offline',
    'status.publicDisabled': 'Public status page is disabled. Please sign in.',
    'status.visitorBanner': 'Public Read-Only Status Page (IPs, billing & controls hidden)',
    'chart.title': 'Historical Load & Network Trends',
    'chart.pingTitle': 'Scheduled Ping Latency & Packet Loss',
    'chart.cpuMem': 'CPU / Memory',
    'chart.network': 'Network Bandwidth',
    'chart.latency': 'Latency / Connections',
    'chart.lossRate': 'Loss',
    'chart.noData': 'Not enough telemetry samples yet (recorded every 30s)',
    'quota.monthlyTraffic': 'Monthly Traffic Quota',
    'quota.unlimited': 'Unlimited',
    'quota.resetDay': 'Resets on day {day}',
    'quota.calendarReset': 'Resets on 1st',
    'auth.loginTitle': 'QY-DASH Console',
    'auth.username': 'Username',
    'auth.password': 'Password',
    'auth.submit': 'Sign In',
    'auth.verifying': 'Verifying...',
    'auth.totpTitle': 'Two-Factor Authentication',
    'auth.totpHint': 'Enter the 6-digit code from your authenticator app or a recovery code',
    'auth.totpCode': '6-digit code / Recovery code',
    'auth.verifyBtn': 'Verify & Sign In',
    'auth.back': 'Back to password login',
    'auth.ssoLogin': 'Sign in with {provider} (SSO)',
  },
  'ja-JP': {
    'app.title': 'QY-DASH',
    'nav.servers': 'サーバー監視',
    'nav.subscriptions': 'サブスクリプション',
    'nav.scripts': 'スクリプト',
    'nav.automation': '自動運用',
    'nav.ping': 'Ping 監視',
    'nav.publicStatus': '公開ステータス',
    'header.wsConnected': 'リアルタイム接続中',
    'header.wsReconnecting': '再接続中...',
    'header.portCheck': 'ポート確認',
    'header.cloudflare': 'Cloudflare DNS',
    'header.notifications': '通知設定',
    'header.plugins': 'プラグイン',
    'header.systemSettings': 'システム設定',
    'header.addHost': 'ホスト追加',
    'header.logout': 'ログアウト',
    'header.login': '管理者ログイン',
    'overview.cluster': 'クラスター状態',
    'overview.onlineRate': '{rate}% オンライン',
    'overview.bandwidth': '帯域幅',
    'overview.traffic': '月間通信量',
    'overview.proxyCore': 'プロキシコア',
    'status.online': 'オンライン',
    'status.offline': 'オフライン',
    'status.publicDisabled': '公開ステータスページは無効です。ログインしてください。',
    'status.visitorBanner': '公開読み取り専用ページ（IP・請求・管理機能は非表示）',
    'chart.title': '負荷・ネットワーク履歴推移',
    'chart.pingTitle': '定期 Ping 遅延・パケットロス推移',
    'chart.cpuMem': 'CPU / メモリ',
    'chart.network': 'ネットワーク帯域',
    'chart.latency': '遅延 / 接続数',
    'chart.lossRate': 'ロス率',
    'chart.noData': '十分なサンプルデータがまだありません（30秒毎に記録）',
    'quota.monthlyTraffic': '月間通信量上限',
    'quota.unlimited': '無制限',
    'quota.resetDay': '毎月 {day} 日リセット',
    'quota.calendarReset': '毎月1日リセット',
    'auth.loginTitle': 'QY-DASH コンソール',
    'auth.username': 'ユーザー名',
    'auth.password': 'パスワード',
    'auth.submit': 'ログイン',
    'auth.verifying': '認証中...',
    'auth.totpTitle': '二要素認証 (2FA)',
    'auth.totpHint': '認証アプリの6桁コードまたはリカバリーコードを入力してください',
    'auth.totpCode': '6桁コード / リカバリーコード',
    'auth.verifyBtn': '認証してログイン',
    'auth.back': 'パスワード入力に戻る',
    'auth.ssoLogin': '{provider} でログイン (SSO)',
  },
};

function detectDefaultLocale(): Locale {
  if (typeof window === 'undefined') return 'zh-CN';
  const saved = localStorage.getItem(LOCALE_STORAGE_KEY) as Locale | null;
  if (saved && messages[saved]) return saved;
  const nav = (navigator.language || '').toLowerCase();
  if (nav.startsWith('zh-tw') || nav.startsWith('zh-hk') || nav.startsWith('zh-hant')) return 'zh-TW';
  if (nav.startsWith('ja')) return 'ja-JP';
  if (nav.startsWith('en')) return 'en-US';
  return 'zh-CN';
}

interface I18nContextValue {
  locale: Locale;
  setLocale: (loc: Locale) => void;
  t: (key: string, params?: Record<string, string | number>) => string;
}

const I18nContext = createContext<I18nContextValue>({
  locale: 'zh-CN',
  setLocale: () => {},
  t: (k) => k,
});

export const I18nProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [locale, setLocaleState] = useState<Locale>(detectDefaultLocale);

  const setLocale = useCallback((loc: Locale) => {
    setLocaleState(loc);
    try {
      localStorage.setItem(LOCALE_STORAGE_KEY, loc);
    } catch {}
  }, []);

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  const t = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      let str = messages[locale]?.[key] ?? messages['zh-CN'][key] ?? key;
      if (params) {
        for (const [k, v] of Object.entries(params)) {
          str = str.split(`{${k}}`).join(String(v));
        }
      }
      return str;
    },
    [locale]
  );

  return <I18nContext.Provider value={{ locale, setLocale, t }}>{children}</I18nContext.Provider>;
};

export const useI18n = () => useContext(I18nContext);
