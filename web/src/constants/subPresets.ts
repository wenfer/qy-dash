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
  // 1. AI 服务
  {
    id: 'openai-trace',
    label: 'OpenAI / ChatGPT',
    url: 'https://chatgpt.com/cdn-cgi/trace',
    category: 'ai',
    categoryLabel: 'AI 服务',
    desc: '测 ChatGPT，过滤送中与离线',
    suggestedGroupName: 'OpenAI/AI',
  },
  {
    id: 'openai-api',
    label: 'OpenAI API',
    url: 'https://api.openai.com/dashboard/onboarding',
    category: 'ai',
    categoryLabel: 'AI 服务',
    desc: '测 API 连通性，适合代码助手与代理',
    suggestedGroupName: 'OpenAI/AI',
  },
  {
    id: 'claude-ai',
    label: 'Claude',
    url: 'https://claude.ai/login',
    category: 'ai',
    categoryLabel: 'AI 服务',
    desc: '测 Claude 登录页连通性',
    suggestedGroupName: 'OpenAI/AI',
  },

  // 2. 流媒体
  {
    id: 'youtube-generate',
    label: 'YouTube',
    url: 'https://www.youtube.com/generate_204',
    category: 'media',
    categoryLabel: '流媒体',
    desc: '测 YouTube 视频调度延迟',
    suggestedGroupName: '海外流媒体',
  },
  {
    id: 'netflix-title',
    label: 'Netflix',
    url: 'https://www.netflix.com/title/80018499',
    category: 'media',
    categoryLabel: '流媒体',
    desc: '测影片页连通性与解锁状态',
    suggestedGroupName: '海外流媒体',
  },
  {
    id: 'spotify-public',
    label: 'Spotify',
    url: 'https://spclient.wg.spotify.com/signup/public/v1/account',
    category: 'media',
    categoryLabel: '流媒体',
    desc: '测客户端接口响应',
    suggestedGroupName: '海外流媒体',
  },

  // 3. 社交通信
  {
    id: 'telegram-web',
    label: 'Telegram',
    url: 'https://web.telegram.org',
    category: 'im',
    categoryLabel: '社交通信',
    desc: '测网页与 API 网关延迟',
    suggestedGroupName: 'Telegram',
  },

  // 4. 通用基准
  {
    id: 'gstatic-generate',
    label: 'Gstatic 204（默认）',
    url: 'http://www.gstatic.com/generate_204',
    category: 'common',
    categoryLabel: '通用基准',
    desc: '经典 204，适合通用延迟排序',
    suggestedGroupName: '自动测速',
  },
  {
    id: 'cloudflare-generate',
    label: 'Cloudflare 204',
    url: 'https://cp.cloudflare.com/generate_204',
    category: 'common',
    categoryLabel: '通用基准',
    desc: '测 Anycast CDN 延迟',
    suggestedGroupName: '自动测速',
  },
  {
    id: 'google-generate',
    label: 'Google',
    url: 'https://www.google.com/generate_204',
    category: 'common',
    categoryLabel: '通用基准',
    desc: '测 Google 服务延迟',
    suggestedGroupName: 'Google',
  },
  {
    id: 'msft-connect',
    label: 'Microsoft',
    url: 'http://www.msftconnecttest.com/connecttest.txt',
    category: 'common',
    categoryLabel: '通用基准',
    desc: '测微软服务连通性',
    suggestedGroupName: 'Microsoft',
  },
  {
    id: 'apple-captive',
    label: 'Apple',
    url: 'http://captive.apple.com/hotspot-detect.html',
    category: 'common',
    categoryLabel: '通用基准',
    desc: '测 Apple 服务与 iCloud 延迟',
    suggestedGroupName: 'Apple',
  },

  // 5. 开发者服务
  {
    id: 'github-web',
    label: 'GitHub',
    url: 'https://github.com',
    category: 'dev',
    categoryLabel: '开发者服务',
    desc: '测 GitHub 网页与 git clone 连通性',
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
  dialer_proxy?: string;
  desc: string;
  category: 'website' | 'system' | 'region';
}

export const GROUP_TEMPLATES: GroupTemplate[] = [
  {
    name: '前置节点',
    type: 'select',
    includes: ['DIRECT'],
    filter: '',
    desc: '前置跳板代理（支持选择 DIRECT 或自定义前置节点）',
    category: 'system',
  },
  {
    name: 'OpenAI/AI',
    type: 'url-test',
    url: 'https://chatgpt.com/cdn-cgi/trace',
    includes: [],
    filter: '(?i)美|US|United States|USA|日本|JP|Japan|东京|大阪|新加坡|SG|Singapore|狮城|台湾|TW|Taiwan|台北|韩国|KR|Korea|首尔|英国|UK|GB|伦敦|德国|DE|法兰克福|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|🇺🇸|🇯🇵|🇸🇬|🇹🇼|🇰🇷|🇬🇧|🇩🇪',
    exclude_songzhong: true,
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '测 ChatGPT，过滤送中与离线节点',
    category: 'website',
  },
  {
    name: '海外流媒体',
    type: 'url-test',
    url: 'https://www.youtube.com/generate_204',
    includes: [],
    filter: '(?i)香港|HK|Hong Kong|台湾|TW|Taiwan|日本|JP|Japan|美|US|USA|United States|新加坡|SG|Singapore|狮城|韩国|KR|Korea|首尔|广港|深港|沪港|京港|莞港|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|东京|大阪|台北|洛杉矶|硅谷|港|台|日|韩|美|新|🇭🇰|🇹🇼|🇯🇵|🇺🇸|🇸🇬|🇰🇷|🇬🇧',
    exclude_songzhong: true,
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '测 YouTube，过滤送中与离线节点',
    category: 'website',
  },
  {
    name: 'Netflix 专线',
    type: 'url-test',
    url: 'https://www.netflix.com/title/80018499',
    includes: [],
    filter: '(?i)香港|HK|Hong Kong|台湾|TW|Taiwan|日本|JP|Japan|美|US|USA|United States|新加坡|SG|Singapore|狮城|韩国|KR|Korea|首尔|广港|深港|沪港|京港|莞港|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|东京|大阪|台北|洛杉矶|硅谷|港|台|日|韩|美|新|🇭🇰|🇹🇼|🇯🇵|🇺🇸|🇸🇬|🇰🇷|🇬🇧',
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '测 Netflix 影片页，过滤离线节点',
    category: 'website',
  },
  {
    name: 'Telegram',
    type: 'url-test',
    url: 'https://web.telegram.org',
    includes: [],
    filter: '(?i)新加坡|SG|Singapore|狮城|香港|HK|Hong Kong|日本|JP|Japan|美|US|USA|United States|台湾|TW|Taiwan|韩国|KR|Korea|德国|DE|英国|UK|荷兰|NL|广港|深港|沪港|沪日|深美|广新|深新|沪台|东京|大阪|首尔|洛杉矶|🇸🇬|🇭🇰|🇯🇵|🇺🇸|🇹🇼|🇰🇷|🇩🇪|🇬🇧',
    exclude_invalid: true,
    interval: 300,
    tolerance: 50,
    desc: '测 Telegram 网关，优选低延迟节点',
    category: 'website',
  },
  {
    name: 'Google',
    type: 'select',
    includes: [],
    filter: '',
    exclude_songzhong: true,
    exclude_invalid: true,
    desc: '手动单选节点，排除送中与离线',
    category: 'website',
  },
  {
    name: 'Google 国际',
    type: 'select',
    includes: [],
    filter: '',
    exclude_songzhong: true,
    exclude_invalid: true,
    desc: '手动单选节点，排除送中与离线',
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
    desc: '测 GitHub，过滤离线节点',
    category: 'website',
  },
  {
    name: '自建节点',
    type: 'select',
    only_self_built: true,
    filter: '',
    desc: '全部自建节点汇集',
    category: 'system',
  },
  {
    name: '自建专属组',
    type: 'select',
    only_self_built: true,
    filter: '',
    desc: '仅自建节点',
    category: 'system',
  },
  {
    name: '自建优先(故障转移)',
    type: 'fallback',
    url: 'http://www.gstatic.com/generate_204',
    includes: ['自建节点', '自动测速', 'DIRECT'],
    interval: 180,
    tolerance: 100,
    desc: '首选自建节点，故障时切到自动测速组',
    category: 'system',
  },
  {
    name: '链式中继代理',
    type: 'select',
    includes: [],
    filter: '',
    dialer_proxy: '',
    desc: '前置跳板 ➔ 落地节点',
    category: 'system',
  },
  {
    name: '全节点测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '',
    interval: 300,
    tolerance: 50,
    desc: '全部节点按延迟自动优选',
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
    desc: '大陆常见域名，用于直连',
  },
  {
    label: 'LoyalSoldier - 常用广告拦截 (geosite:category-ads-all)',
    name: 'advertising',
    type: 'http' as const,
    behavior: 'domain' as const,
    format: 'text' as const,
    url: 'https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/reject.txt',
    desc: '拦截常见广告与隐私追踪',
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
    desc: '过滤中文互联网广告',
  },
];

// ============================================================
// 4. 选项与显示定义 (Options, Colors, Labels)
// ============================================================
export const GROUP_TYPE_OPTIONS: { value: SubProxyGroupType; label: string; desc: string }[] = [
  { value: 'url-test', label: 'url-test（自动测速）', desc: '定时测速，选延迟最低的节点' },
  { value: 'select', label: 'select（手动选择）', desc: '手动点选切换节点' },
  { value: 'fallback', label: 'fallback（故障转移）', desc: '按序用第一个，故障时切换' },
  { value: 'load-balance', label: 'load-balance（负载均衡）', desc: '多节点轮询分担流量' },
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
  { value: 'v2ray', label: 'v2ray (Base64 通用)' },
  { value: 'clash_meta', label: 'Clash.Meta (Mihomo)' },
  { value: 'clash', label: 'Clash 经典版' },
  { value: 'singbox', label: 'sing-box' },
  { value: 'shoes', label: 'Shoes 内核' },
];
