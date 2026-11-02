import type { SubProxyGroupType, SubscriptionOutput } from '../types';

// ============================================================
// 1. 测速探针预设库 (URL-TEST Presets)
// ============================================================
export interface TestUrlPreset {
  id: string;
  label: string;
  url: string;
  category: 'ai' | 'media' | 'im' | 'common' | 'dev';
  categoryLabel: string;
  desc: string;
  suggestedGroupName?: string;
}

export const TEST_URL_PRESETS: TestUrlPreset[] = [
  // 1. AI 智能服务专测
  {
    id: 'openai-trace',
    label: 'OpenAI / ChatGPT 连通性测活',
    url: 'https://chatgpt.com/cdn-cgi/trace',
    category: 'ai',
    categoryLabel: 'AI 智能服务专测',
    desc: '直接探测 ChatGPT CDN 节点连通性，防止节点被风控或送中',
    suggestedGroupName: 'OpenAI/AI',
  },
  {
    id: 'openai-api',
    label: 'OpenAI 官方 API 接口',
    url: 'https://api.openai.com/dashboard/onboarding',
    category: 'ai',
    categoryLabel: 'AI 智能服务专测',
    desc: '探测 api.openai.com 连通性，适合代码助手与 API 代理',
    suggestedGroupName: 'OpenAI/AI',
  },
  {
    id: 'claude-ai',
    label: 'Claude AI / Anthropic 探针',
    url: 'https://claude.ai/login',
    category: 'ai',
    categoryLabel: 'AI 智能服务专测',
    desc: '探测 Claude Web 登录网关入口',
    suggestedGroupName: 'OpenAI/AI',
  },

  // 2. 海外流媒体专测
  {
    id: 'youtube-generate',
    label: 'YouTube 视频缓冲与调度',
    url: 'https://www.youtube.com/generate_204',
    category: 'media',
    categoryLabel: '海外流媒体专测',
    desc: '测试 YouTube 官方视频调度生成延迟，确保 4K 播放无卡顿',
    suggestedGroupName: '海外流媒体',
  },
  {
    id: 'netflix-title',
    label: 'Netflix 官方影片页测活',
    url: 'https://www.netflix.com/title/80018499',
    category: 'media',
    categoryLabel: '海外流媒体专测',
    desc: '探测 Netflix 影片页连通性与解锁状态',
    suggestedGroupName: '海外流媒体',
  },
  {
    id: 'spotify-public',
    label: 'Spotify 音乐接口',
    url: 'https://spclient.wg.spotify.com/signup/public/v1/account',
    category: 'media',
    categoryLabel: '海外流媒体专测',
    desc: '探测 Spotify 客户端接口响应与流媒体传输',
    suggestedGroupName: '海外流媒体',
  },

  // 3. 社交与即时通信专测
  {
    id: 'telegram-web',
    label: 'Telegram Web 消息网关',
    url: 'https://web.telegram.org',
    category: 'im',
    categoryLabel: '社交与即时通信专测',
    desc: '探测 Telegram 网页与 API 网关延迟，防止收发消息卡顿',
    suggestedGroupName: 'Telegram',
  },

  // 4. 通用全局基准探针
  {
    id: 'gstatic-generate',
    label: '通用基准 (Google Gstatic - 默认)',
    url: 'http://www.gstatic.com/generate_204',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '经典 204 低延迟探针，适合全节点通用延迟排序',
    suggestedGroupName: '自动测速',
  },
  {
    id: 'cloudflare-generate',
    label: '通用基准 (Cloudflare CDN 全球网络)',
    url: 'https://cp.cloudflare.com/generate_204',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试全球 Anycast CDN 网络延迟',
    suggestedGroupName: '自动测速',
  },
  {
    id: 'google-generate',
    label: 'Google 国际搜索',
    url: 'https://www.google.com/generate_204',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试 Google 国际服务主干网延迟',
    suggestedGroupName: 'Google',
  },
  {
    id: 'msft-connect',
    label: 'Microsoft / 必应网络探针',
    url: 'http://www.msftconnecttest.com/connecttest.txt',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试微软云服务连通性',
    suggestedGroupName: 'Microsoft',
  },
  {
    id: 'apple-captive',
    label: 'Apple 国际服务 (Captive)',
    url: 'http://captive.apple.com/hotspot-detect.html',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试 Apple CDN 服务与 iCloud 延迟',
    suggestedGroupName: 'Apple',
  },

  // 5. 开发者服务专测
  {
    id: 'github-web',
    label: 'GitHub 国际代码仓库',
    url: 'https://github.com',
    category: 'dev',
    categoryLabel: '开发者服务专测',
    desc: '测试 GitHub 网页与 git clone 连通性',
    suggestedGroupName: 'GitHub',
  },
];

// ============================================================
// 2. 常用策略组模板 (Group Templates)
// ============================================================
export interface GroupTemplate {
  name: string;
  type: SubProxyGroupType;
  url?: string;
  filter?: string;
  only_self_built?: boolean;
  includes?: string[];
  exclude_songzhong?: boolean;
  exclude_invalid?: boolean;
  interval?: number;
  tolerance?: number;
  desc: string;
  category: 'website' | 'system' | 'region';
}

export const GROUP_TEMPLATES: GroupTemplate[] = [
  {
    name: 'OpenAI/AI',
    type: 'url-test',
    url: 'https://chatgpt.com/cdn-cgi/trace',
    includes: ['自建节点'],
    filter: '(?i)美|US|United States|USA|日本|JP|Japan|东京|大阪|新加坡|SG|Singapore|狮城|台湾|TW|Taiwan|台北|韩国|KR|Korea|首尔|英国|UK|GB|伦敦|德国|DE|法兰克福|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|🇺🇸|🇯🇵|🇸🇬|🇹🇼|🇰🇷|🇬🇧|🇩🇪',
    exclude_songzhong: true,
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '网站专测：针对 ChatGPT 测活，自动过滤送中与离线，优选美/日/新等支持 AI 的存活节点',
    category: 'website',
  },
  {
    name: '海外流媒体',
    type: 'url-test',
    url: 'https://www.youtube.com/generate_204',
    includes: ['自建节点'],
    filter: '(?i)香港|HK|Hong Kong|台湾|TW|Taiwan|日本|JP|Japan|美|US|USA|United States|新加坡|SG|Singapore|狮城|韩国|KR|Korea|首尔|广港|深港|沪港|京港|莞港|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|东京|大阪|台北|洛杉矶|硅谷|港|台|日|韩|美|新|🇭🇰|🇹🇼|🇯🇵|🇺🇸|🇸🇬|🇰🇷|🇬🇧',
    exclude_songzhong: true,
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '网站专测：针对 YouTube 测速，自动过滤送中与离线，优选最高速流媒体节点',
    category: 'website',
  },
  {
    name: 'Netflix 专线',
    type: 'url-test',
    url: 'https://www.netflix.com/title/80018499',
    includes: ['自建节点'],
    filter: '(?i)香港|HK|Hong Kong|台湾|TW|Taiwan|日本|JP|Japan|美|US|USA|United States|新加坡|SG|Singapore|狮城|韩国|KR|Korea|首尔|广港|深港|沪港|京港|莞港|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|东京|大阪|台北|洛杉矶|硅谷|港|台|日|韩|美|新|🇭🇰|🇹🇼|🇯🇵|🇺🇸|🇸🇬|🇰🇷|🇬🇧',
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '网站专测：针对 Netflix 影片页测活，自动过滤离线故障节点',
    category: 'website',
  },
  {
    name: 'Telegram',
    type: 'url-test',
    url: 'https://web.telegram.org',
    includes: ['自建节点'],
    filter: '(?i)新加坡|SG|Singapore|狮城|香港|HK|Hong Kong|日本|JP|Japan|美|US|USA|United States|台湾|TW|Taiwan|韩国|KR|Korea|德国|DE|英国|UK|荷兰|NL|广港|深港|沪港|沪日|深美|广新|深新|沪台|东京|大阪|首尔|洛杉矶|🇸🇬|🇭🇰|🇯🇵|🇺🇸|🇹🇼|🇰🇷|🇩🇪|🇬🇧',
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '网站专测：针对 Telegram 网页网关测速，优选低延迟存活节点',
    category: 'website',
  },
  {
    name: 'Google',
    type: 'select',
    includes: [],
    filter: '',
    exclude_songzhong: true,
    exclude_invalid: true,
    desc: '全量物理节点强制单选列表，无需选择节点组，自动排除送中与离线',
    category: 'website',
  },
  {
    name: 'Google 国际',
    type: 'select',
    includes: [],
    filter: '',
    exclude_songzhong: true,
    exclude_invalid: true,
    desc: '全量物理节点强制单选列表，无需选择节点组，自动排除送中与离线',
    category: 'website',
  },
  {
    name: 'GitHub 专线',
    type: 'url-test',
    url: 'https://github.com',
    filter: '(?i)美|US|United States|香港|HK|Hong Kong|日本|JP|Japan|广港|深港|沪港|沪日|深美|🇭🇰|🇯🇵|🇺🇸',
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '专门针对 GitHub 测速，自动过滤离线故障节点',
    category: 'website',
  },
  {
    name: '自建节点',
    type: 'select',
    only_self_built: true,
    filter: '',
    desc: '系统内全部自建节点汇集组（自动匹配全部 VPS 节点）',
    category: 'system',
  },
  {
    name: '自建专属组',
    type: 'select',
    only_self_built: true,
    filter: '',
    desc: '纯自建 VPS 节点专线',
    category: 'system',
  },
  {
    name: '自建优先(故障转移)',
    type: 'fallback',
    url: 'http://www.gstatic.com/generate_204',
    includes: ['自建节点', '自动测速', 'DIRECT'],
    interval: 180,
    tolerance: 100,
    desc: '首选自建节点，故障自动切换至机场自动测速',
    category: 'system',
  },
  {
    name: '链式代理',
    type: 'relay',
    includes: [],
    filter: '',
    desc: '按节点列表顺序链式中继传输流量（入口 → 中间 → 出口落地）',
    category: 'system',
  },
  {
    name: '全节点测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '',
    interval: 300,
    tolerance: 50,
    desc: '所有节点按通用延迟自动竞争优选',
    category: 'system',
  },
  {
    name: '香港自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)香港|HK|Hong Kong|HongKong|广港|深港|沪港|京港|莞港|中港|港|🇭🇰',
    interval: 300,
    tolerance: 50,
    desc: '仅香港节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '日本自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)日本|JP|Japan|东京|大阪|名古屋|沪日|京日|鲁日|深日|广日|中日|日|🇯🇵',
    interval: 300,
    tolerance: 50,
    desc: '仅日本节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '美国自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)美国|US|USA|United States|America|洛杉矶|硅谷|圣何塞|西雅图|纽约|芝加哥|达拉斯|凤凰城|深美|沪美|京美|中美|美|🇺🇸',
    interval: 300,
    tolerance: 50,
    desc: '仅美国节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '狮城自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)新加坡|SG|Singapore|狮城|星加坡|广新|深新|沪新|中新|新|🇸🇬',
    interval: 300,
    tolerance: 50,
    desc: '仅新加坡节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '台湾自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)台湾|Taiwan|台北|台中|高雄|新北|彰化|桃园|沪台|深台|广台|中台|台|🇹🇼|(^|[^A-Za-z])(TW|TWN|TPE|ROC)([^A-Za-z]|$)',
    interval: 300,
    tolerance: 50,
    desc: '仅台湾节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '韩国自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)韩国|Korea|KR|首尔|釜山|中韩|鲁韩|京韩|韩|🇰🇷',
    interval: 300,
    tolerance: 50,
    desc: '仅韩国节点按延迟自动优选',
    category: 'region',
  },
];

// ============================================================
// 3. 远端规则集模板 (Preset Rule Providers)
// ============================================================
export const PRESET_PROVIDERS = [
  {
    label: 'LoyalSoldier - 大陆域名直连 (geosite:cn)',
    name: 'china_domains',
    type: 'http' as const,
    behavior: 'domain' as const,
    format: 'text' as const,
    url: 'https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/direct.txt',
    desc: '精准收录大陆常见域名，用于直连',
  },
  {
    label: 'LoyalSoldier - 常用广告拦截 (geosite:category-ads-all)',
    name: 'advertising',
    type: 'http' as const,
    behavior: 'domain' as const,
    format: 'text' as const,
    url: 'https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/reject.txt',
    desc: '高效拦截常见广告与隐私追踪域名',
  },
  {
    label: 'LoyalSoldier - GFWList 代理列表',
    name: 'gfw_list',
    type: 'http' as const,
    behavior: 'domain' as const,
    format: 'text' as const,
    url: 'https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/gfw.txt',
    desc: 'GFW 封锁域名精选集',
  },
  {
    label: 'ACL4SSR - 国内直连规则 (精简版)',
    name: 'acl_china',
    type: 'http' as const,
    behavior: 'classical' as const,
    format: 'yaml' as const,
    url: 'https://raw.githubusercontent.com/ACL4SSR/ACL4SSR/master/Clash/ChinaDomain.list',
    desc: 'ACL4SSR 整理的国内直连域名列表',
  },
  {
    label: 'Anti-AD - 广告域名综合黑名单',
    name: 'anti_ad',
    type: 'http' as const,
    behavior: 'domain' as const,
    format: 'yaml' as const,
    url: 'https://raw.githubusercontent.com/privacy-protection-tools/anti-AD/master/anti-ad-clash.yaml',
    desc: '全面过滤中文互联网广告',
  },
];

// ============================================================
// 4. 选项与显示定义 (Options, Colors, Labels)
// ============================================================
export const GROUP_TYPE_OPTIONS: { value: SubProxyGroupType; label: string; desc: string }[] = [
  { value: 'url-test', label: 'url-test (自动测速 - 推荐网站专线)', desc: '定时发起针对性测速，自动选择延迟最低的可用节点' },
  { value: 'select', label: 'select (手动选择)', desc: '客户端手动点选切换节点' },
  { value: 'fallback', label: 'fallback (故障转移)', desc: '按顺序首选第 1 个，故障时自动切备用' },
  { value: 'load-balance', label: 'load-balance (负载均衡)', desc: '多节点轮询分担流量' },
  { value: 'relay', label: 'relay (链式中继)', desc: '按节点列表顺序链式中继传输流量（入口 → 中间 → 出口）' },
];

export const GROUP_TYPE_COLORS: Record<SubProxyGroupType, string> = {
  'url-test': 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 font-medium',
  select: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 font-medium',
  fallback: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 font-medium',
  'load-balance': 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 font-medium',
  relay: 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 font-medium',
};

export const LATENCY_TYPES: SubProxyGroupType[] = ['url-test', 'fallback', 'load-balance'];

export const QUICK_REGION_PRESETS = [
  { code: 'HK', flag: '🇭🇰', label: '香港', regex: '(?i)香港|HK|Hong Kong|🇭🇰' },
  { code: 'JP', flag: '🇯🇵', label: '日本', regex: '(?i)日本|JP|Japan|🇯🇵' },
  { code: 'US', flag: '🇺🇸', label: '美国', regex: '(?i)美国|US|United States|美|🇺🇸' },
  { code: 'SG', flag: '🇸🇬', label: '新加坡', regex: '(?i)新加坡|SG|Singapore|狮城|🇸🇬' },
  { code: 'TW', flag: '🇹🇼', label: '台湾', regex: '(?i)台湾|TW|Taiwan|台|🇹🇼' },
  { code: 'KR', flag: '🇰🇷', label: '韩国', regex: '(?i)韩国|KR|Korea|韩|🇰🇷' },
];

export const FORMAT_OPTIONS: { value: SubscriptionOutput['format']; label: string }[] = [
  { value: 'v2ray', label: 'v2ray (Base64) — v2rayN / Shadowrocket / Nekoray' },
  { value: 'clash_meta', label: 'Clash.Meta (Mihomo) — 支持 REALITY / Hysteria2' },
  { value: 'clash', label: 'Clash 经典版 — 不支持 REALITY 节点' },
  { value: 'singbox', label: 'sing-box' },
  { value: 'shoes', label: 'Shoes (Rust 内核)' },
];

export const RULE_TYPE_OPTIONS = [
  { value: 'DOMAIN-SUFFIX', label: 'DOMAIN-SUFFIX (域名后缀匹配)' },
  { value: 'DOMAIN-KEYWORD', label: 'DOMAIN-KEYWORD (域名关键字匹配)' },
  { value: 'DOMAIN', label: 'DOMAIN (完整域名精确匹配)' },
  { value: 'IP-CIDR', label: 'IP-CIDR (IP 网段)' },
  { value: 'GEOIP', label: 'GEOIP (国家地理 IP)' },
  { value: 'GEOSITE', label: 'GEOSITE (预置域名集)' },
  { value: 'RULE-SET', label: 'RULE-SET (远端规则集)' },
  { value: 'MATCH', label: 'MATCH (全局兜底兜底规则)' },
];
