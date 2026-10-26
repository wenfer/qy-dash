import React, { useMemo, useState, useEffect } from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronRight,
  Filter,
  Globe,
  Layers,
  Loader2,
  Plus,
  Save,
  Search,
  Trash2,
  X,
  Zap,
  Sparkles,
  Check,
  CheckCircle2,
  Server as ServerIcon,
  HelpCircle,
  Radio,
  Shuffle,
  ShieldCheck,
  Compass,
  SlidersHorizontal,
  RefreshCw,
  Copy,
  Code2,
  Wrench,
  ExternalLink,
  Gauge,
  CheckSquare,
  Info,
} from 'lucide-react';
import {
  createSubProfile,
  updateSubProfile,
  validateSubProfile,
  apiFetch,
} from '../utils/api';
import type {
  ProxyGroupDef,
  RuleProviderDef,
  SubProfile,
  SubProxyGroupType,
  ServerWithStats,
} from '../types';
import { flagWithFallback } from '../utils/geo';

/* ============================================================
 * 分流规则表单：全选框化、防呆设计、网站专属 URL-TEST 测速
 * 
 * 核心升级点：
 * 1. 网站规则优先 URL-TEST：支持为不同网站服务配置专属测速 URL（OpenAI、YouTube、Netflix、Telegram、Google 等），
 *    自动竞争挑选最低延迟可用节点。
 * 2. 全面选框化与防呆设计：
 *    - 策略组名称与常用模板下拉选择，防重名实时检测提醒；
 *    - 首选固定选项与联动组（Includes）纯下拉选择，彻底杜绝拼写错误与自环引用；
 *    - 测速 URL 提供常用网站探针分类下拉选择，自动补全并防格式错误；
 *    - 分流规则表支持单条可视化防呆添加器与实时 Linter 校验，目标策略组不存在时支持一键自动创建。
 * 3. 自建 VPS 节点雷达与命中反馈：全自动识别展示，策略组内即时回显命中数量。
 * ============================================================ */

interface SubProfileFormProps {
  profile: SubProfile | null;
  onClose: () => void;
  onSaved: (closeModal?: boolean) => void;
  servers?: ServerWithStats[];
}

type SectionTab = 'groups' | 'rules' | 'providers';

// ---- 测速探针预设库 ----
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
    label: '🤖 OpenAI / ChatGPT 连通性测活',
    url: 'https://chatgpt.com/cdn-cgi/trace',
    category: 'ai',
    categoryLabel: 'AI 智能服务专测',
    desc: '直接探测 ChatGPT CDN 节点连通性，防止节点被风控或送中',
    suggestedGroupName: '🤖 OpenAI/AI',
  },
  {
    id: 'openai-api',
    label: '🤖 OpenAI 官方 API 接口',
    url: 'https://api.openai.com/dashboard/onboarding',
    category: 'ai',
    categoryLabel: 'AI 智能服务专测',
    desc: '探测 api.openai.com 连通性，适合代码助手与 API 代理',
    suggestedGroupName: '🤖 OpenAI/AI',
  },
  {
    id: 'claude-ai',
    label: '🧠 Claude AI / Anthropic 探针',
    url: 'https://claude.ai/login',
    category: 'ai',
    categoryLabel: 'AI 智能服务专测',
    desc: '探测 Claude Web 登录网关入口',
    suggestedGroupName: '🤖 OpenAI/AI',
  },

  // 2. 海外流媒体专测
  {
    id: 'youtube-generate',
    label: '📺 YouTube 视频缓冲与调度',
    url: 'https://www.youtube.com/generate_204',
    category: 'media',
    categoryLabel: '海外流媒体专测',
    desc: '测试 YouTube 官方视频调度生成延迟，确保 4K 播放无卡顿',
    suggestedGroupName: '📺 海外流媒体',
  },
  {
    id: 'netflix-title',
    label: '🎬 Netflix 官方影片页测活',
    url: 'https://www.netflix.com/title/80018499',
    category: 'media',
    categoryLabel: '海外流媒体专测',
    desc: '探测 Netflix 影片页连通性与解锁状态',
    suggestedGroupName: '📺 海外流媒体',
  },
  {
    id: 'spotify-public',
    label: '🎵 Spotify 音乐接口',
    url: 'https://spclient.wg.spotify.com/signup/public/v1/account',
    category: 'media',
    categoryLabel: '海外流媒体专测',
    desc: '探测 Spotify 客户端接口响应与流媒体传输',
    suggestedGroupName: '📺 海外流媒体',
  },

  // 3. 社交与即时通信专测
  {
    id: 'telegram-web',
    label: '✈️ Telegram Web 消息网关',
    url: 'https://web.telegram.org',
    category: 'im',
    categoryLabel: '社交与即时通信专测',
    desc: '探测 Telegram 网页与 API 网关延迟，防止收发消息与图片转圈',
    suggestedGroupName: '✈️ Telegram',
  },

  // 4. 通用全局基准探针
  {
    id: 'gstatic-generate',
    label: '🌐 通用基准 (Google Gstatic - 默认)',
    url: 'http://www.gstatic.com/generate_204',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '经典 204 低延迟探针，适合全节点通用延迟排序',
    suggestedGroupName: '自动测速',
  },
  {
    id: 'cloudflare-generate',
    label: '☁️ 通用基准 (Cloudflare CDN 全球网络)',
    url: 'https://cp.cloudflare.com/generate_204',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试全球 Anycast CDN 网络延迟',
    suggestedGroupName: '自动测速',
  },
  {
    id: 'google-generate',
    label: '🔍 Google 国际搜索',
    url: 'https://www.google.com/generate_204',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试 Google 国际服务主干网延迟',
    suggestedGroupName: 'Google',
  },
  {
    id: 'github-web',
    label: '🐙 GitHub 国际代码仓库',
    url: 'https://github.com',
    category: 'dev',
    categoryLabel: '开发者服务专测',
    desc: '测试 GitHub 网页与 git clone 连通性',
    suggestedGroupName: 'GitHub',
  },
  {
    id: 'msft-connect',
    label: '🪟 Microsoft / 必应网络探针',
    url: 'http://www.msftconnecttest.com/connecttest.txt',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试微软云服务连通性',
    suggestedGroupName: 'Microsoft',
  },
  {
    id: 'apple-captive',
    label: '🍎 Apple 国际服务 (Captive)',
    url: 'http://captive.apple.com/hotspot-detect.html',
    category: 'common',
    categoryLabel: '通用全局基准探针',
    desc: '测试 Apple CDN 服务与 iCloud 延迟',
    suggestedGroupName: 'Apple',
  },
];

// ---- 常用策略组模板（防呆一键装配） ----
export interface GroupTemplate {
  name: string;
  type: SubProxyGroupType;
  url?: string;
  filter?: string;
  includes?: string[];
  interval?: number;
  tolerance?: number;
  desc: string;
  category: 'website' | 'system' | 'region';
}

export const GROUP_TEMPLATES: GroupTemplate[] = [
  {
    name: '🤖 OpenAI/AI',
    type: 'url-test',
    url: 'https://chatgpt.com/cdn-cgi/trace',
    filter: '(?i)美|US|United States|日本|JP|Singapore|SG|狮城',
    interval: 300,
    tolerance: 50,
    desc: '【网站专测】针对 ChatGPT 测活，自动优选美/日/新等支持 AI 的节点',
    category: 'website',
  },
  {
    name: '📺 海外流媒体',
    type: 'url-test',
    url: 'https://www.youtube.com/generate_204',
    filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
    interval: 300,
    tolerance: 50,
    desc: '【网站专测】针对 YouTube 测速，自动优选最高速流媒体节点',
    category: 'website',
  },
  {
    name: '🎬 Netflix 专线',
    type: 'url-test',
    url: 'https://www.netflix.com/title/80018499',
    filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
    interval: 300,
    tolerance: 50,
    desc: '【网站专测】针对 Netflix 影片页测活，优选海外解锁节点',
    category: 'website',
  },
  {
    name: '✈️ Telegram',
    type: 'url-test',
    url: 'https://web.telegram.org',
    filter: '(?i)新加坡|SG|香港|HK|日本|JP|美|US',
    interval: 300,
    tolerance: 50,
    desc: '【网站专测】针对 Telegram 网页网关测速，优选低延迟节点',
    category: 'website',
  },
  {
    name: '🔍 Google 国际',
    type: 'url-test',
    url: 'https://www.google.com/generate_204',
    filter: '',
    interval: 300,
    tolerance: 50,
    desc: '全节点针对 Google 搜索测速',
    category: 'website',
  },
  {
    name: '🐙 GitHub 专线',
    type: 'url-test',
    url: 'https://github.com',
    filter: '(?i)美|US|香港|HK|日本|JP',
    interval: 300,
    tolerance: 50,
    desc: '专门针对 GitHub 测速，加速代码克隆',
    category: 'website',
  },
  {
    name: '🚀 自建专属组',
    type: 'select',
    filter: '__SELF_BUILT__',
    desc: '纯自建 VPS 节点专线',
    category: 'system',
  },
  {
    name: '⚡ 自建优先(切备用)',
    type: 'fallback',
    url: 'http://www.gstatic.com/generate_204',
    includes: ['自建专属组', '自动测速', 'DIRECT'],
    interval: 180,
    tolerance: 100,
    desc: '首选自建节点，故障自动切换至机场自动测速',
    category: 'system',
  },
  {
    name: '📶 全节点测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '',
    interval: 300,
    tolerance: 50,
    desc: '所有节点按通用延迟自动竞争优选',
    category: 'system',
  },
  {
    name: '🇭🇰 香港自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)香港|HK|Hong Kong|🇭🇰',
    interval: 300,
    tolerance: 50,
    desc: '仅香港节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '🇯🇵 日本自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)日本|JP|Japan|🇯🇵',
    interval: 300,
    tolerance: 50,
    desc: '仅日本节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '🇺🇸 美国自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)美国|US|United States|美|🇺🇸',
    interval: 300,
    tolerance: 50,
    desc: '仅美国节点按延迟自动优选',
    category: 'region',
  },
  {
    name: '🇸🇬 狮城自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    filter: '(?i)新加坡|SG|Singapore|狮城|🇸🇬',
    interval: 300,
    tolerance: 50,
    desc: '仅新加坡节点按延迟自动优选',
    category: 'region',
  },
];

// ---- 远端规则集模板（防呆一键导入） ----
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

const GROUP_TYPE_OPTIONS: { value: SubProxyGroupType; label: string; desc: string }[] = [
  { value: 'url-test', label: 'url-test (自动测速 - 推荐网站专线)', desc: '定时发起针对性测速，自动选择延迟最低的可用节点' },
  { value: 'select', label: 'select (手动选择)', desc: '客户端手动点选切换节点' },
  { value: 'fallback', label: 'fallback (故障转移)', desc: '按顺序首选第 1 个，故障时自动切备用' },
  { value: 'load-balance', label: 'load-balance (负载均衡)', desc: '多节点轮询分担流量' },
];

const GROUP_TYPE_COLORS: Record<SubProxyGroupType, string> = {
  'url-test': 'bg-emerald-50 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-emerald-200 dark:border-slate-700 font-semibold',
  select: 'bg-sky-50 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border-sky-200 dark:border-slate-700 font-semibold',
  fallback: 'bg-amber-50 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border-amber-200 dark:border-slate-700 font-semibold',
  'load-balance': 'bg-indigo-50 dark:bg-slate-800 text-indigo-700 dark:text-slate-300 border-indigo-200 dark:border-slate-700 font-semibold',
};

const LATENCY_TYPES: SubProxyGroupType[] = ['url-test', 'fallback', 'load-balance'];

const QUICK_REGION_PRESETS = [
  { code: 'HK', flag: '🇭🇰', label: '香港', regex: '(?i)香港|HK|Hong Kong|🇭🇰' },
  { code: 'JP', flag: '🇯🇵', label: '日本', regex: '(?i)日本|JP|Japan|🇯🇵' },
  { code: 'US', flag: '🇺🇸', label: '美国', regex: '(?i)美国|US|United States|美|🇺🇸' },
  { code: 'SG', flag: '🇸🇬', label: '新加坡', regex: '(?i)新加坡|SG|Singapore|狮城|🇸🇬' },
  { code: 'TW', flag: '🇹🇼', label: '台湾', regex: '(?i)台湾|TW|Taiwan|台|🇹🇼' },
  { code: 'KR', flag: '🇰🇷', label: '韩国', regex: '(?i)韩国|KR|Korea|韩|🇰🇷' },
];

const emptyGroup = (): ProxyGroupDef => ({
  name: '',
  type: 'url-test',
  includes: [],
  filter: '',
  exclude: '',
  protocols: [],
  regions: [],
  url: 'http://www.gstatic.com/generate_204',
  interval: 300,
  tolerance: 50,
});

const emptyProvider = (): RuleProviderDef => ({
  name: '',
  type: 'http',
  behavior: 'classical',
  format: 'yaml',
  url: '',
  lazy: true,
  interval: 86400,
});

export const SubProfileForm: React.FC<SubProfileFormProps> = ({
  profile,
  onClose,
  onSaved,
  servers,
}) => {
  const isEdit = !!profile;
  const [activeTab, setActiveTab] = useState<SectionTab>('groups');

  const [name, setName] = useState(profile?.name || '');
  const [description, setDescription] = useState(profile?.description || '');
  const [groups, setGroups] = useState<ProxyGroupDef[]>(
    profile?.groups?.length ? profile.groups : [emptyGroup()]
  );
  const [providers, setProviders] = useState<RuleProviderDef[]>(profile?.rule_providers || []);

  // 自建节点探测与列表
  const [loadedServers, setLoadedServers] = useState<ServerWithStats[]>(servers || []);
  useEffect(() => {
    if (!servers || servers.length === 0) {
      apiFetch('/api/v1/servers')
        .then((r) => r.json())
        .then((data) => {
          if (Array.isArray(data)) setLoadedServers(data);
        })
        .catch(() => {});
    } else {
      setLoadedServers(servers);
    }
  }, [servers]);

  const selfBuiltNodes = useMemo(() => {
    return loadedServers
      .filter((s) => s.node && s.node.share_link)
      .map((s) => {
        const cc = (s.server.country_code || '').toUpperCase();
        return {
          id: s.server.id,
          name: s.server.name,
          host: s.server.host,
          countryCode: cc,
          flag: flagWithFallback(cc),
          port: s.node?.listen_port,
          isRunning: s.node?.is_running,
          formattedNames: [
            `[${cc || 'XX'}] ${s.server.name}`,
            s.server.name,
            s.server.host,
          ],
        };
      });
  }, [loadedServers]);

  // 生成精确匹配所有自建节点的组合正则
  const selfBuiltRegex = useMemo(() => {
    if (selfBuiltNodes.length === 0) return '(?i)自建|vless';
    const escapedNames = selfBuiltNodes
      .map((n) => n.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
      .concat(selfBuiltNodes.map((n) => n.host.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')))
      .filter(Boolean);
    return `(?i)(${escapedNames.join('|')}|自建|VLESS)`;
  }, [selfBuiltNodes]);

  // 策略组展开项与搜索状态
  const [expandedGroupIndices, setExpandedGroupIndices] = useState<Set<number>>(() => {
    if (!profile?.groups?.length || profile.groups.length <= 3) {
      return new Set([0, 1, 2]);
    }
    return new Set([0]);
  });
  const [showAdvancedInGroup, setShowAdvancedInGroup] = useState<Set<number>>(new Set());
  const [groupSearchQuery, setGroupSearchQuery] = useState('');

  const [saving, setSaving] = useState(false);
  const [validating, setValidating] = useState(false);
  const [error, setError] = useState('');
  const [warnings, setWarnings] = useState<string[]>([]);
  const [savedWithWarnings, setSavedWithWarnings] = useState(false);

  // 防呆校验：策略组名称重复与空白实时检测
  const groupNameErrors = useMemo(() => {
    const counts: Record<string, number> = {};
    const errMap = new Map<number, string>();

    groups.forEach((g) => {
      const tName = g.name.trim();
      if (tName) counts[tName] = (counts[tName] || 0) + 1;
    });

    groups.forEach((g, idx) => {
      const tName = g.name.trim();
      if (!tName) {
        errMap.set(idx, '策略组名称不能为空');
      } else if (counts[tName] > 1) {
        errMap.set(idx, `名称「${tName}」重复，请修改以免冲突`);
      }
    });

    return errMap;
  }, [groups]);

  // ---- 策略组管理 ----

  const patchGroup = (index: number, patch: Partial<ProxyGroupDef>) => {
    setGroups((prev) => prev.map((g, i) => (i === index ? { ...g, ...patch } : g)));
  };

  const addGroup = (groupData?: Partial<ProxyGroupDef>) => {
    setGroups((prev) => {
      const nextIndex = prev.length;
      setExpandedGroupIndices((exp) => new Set([...exp, nextIndex]));
      return [...prev, { ...emptyGroup(), ...groupData }];
    });
  };

  const removeGroup = (index: number) => {
    setGroups((prev) => prev.filter((_, i) => i !== index));
    setExpandedGroupIndices((exp) => {
      const next = new Set<number>();
      exp.forEach((idx) => {
        if (idx < index) next.add(idx);
        else if (idx > index) next.add(idx - 1);
      });
      return next;
    });
  };

  const moveGroup = (index: number, dir: -1 | 1) => {
    setGroups((prev) => {
      const next = [...prev];
      const target = index + dir;
      if (target < 0 || target >= next.length) return prev;
      [next[index], next[target]] = [next[target], next[index]];
      return next;
    });
    setExpandedGroupIndices((exp) => {
      const target = index + dir;
      const next = new Set(exp);
      const curExp = next.has(index);
      const tgtExp = next.has(target);
      if (curExp) next.add(target);
      else next.delete(target);
      if (tgtExp) next.add(index);
      else next.delete(index);
      return next;
    });
  };

  const toggleGroupExpand = (index: number) => {
    setExpandedGroupIndices((prev) => {
      const next = new Set(prev);
      if (next.has(index)) next.delete(index);
      else next.add(index);
      return next;
    });
  };

  // 应用策略组模板
  const applyTemplateToGroup = (index: number, tmpl: GroupTemplate) => {
    patchGroup(index, {
      name: tmpl.name,
      type: tmpl.type,
      url: tmpl.url || 'http://www.gstatic.com/generate_204',
      filter: tmpl.filter === '__SELF_BUILT__' ? selfBuiltRegex : tmpl.filter || '',
      includes: tmpl.includes || [],
      interval: tmpl.interval ?? 300,
      tolerance: tmpl.tolerance ?? 50,
    });
  };

  // 检测某策略组命中了哪些当前自建节点
  const getMatchingSelfNodes = (group: ProxyGroupDef) => {
    return selfBuiltNodes.filter((sn) => {
      if (
        group.includes &&
        group.includes.some(
          (inc) =>
            sn.formattedNames.includes(inc) ||
            inc.toLowerCase() === sn.name.toLowerCase() ||
            inc.toLowerCase() === sn.host.toLowerCase()
        )
      ) {
        return true;
      }
      if (group.exclude) {
        try {
          const rawRe = group.exclude.replace(/^\(\?i\)/i, '');
          const re = new RegExp(rawRe, 'i');
          if (sn.formattedNames.some((n) => re.test(n)) || re.test(sn.name)) {
            return false;
          }
        } catch {}
      }
      if (group.filter) {
        try {
          const rawRe = group.filter.replace(/^\(\?i\)/i, '');
          const re = new RegExp(rawRe, 'i');
          const matched =
            sn.formattedNames.some((n) => re.test(n)) ||
            re.test(sn.countryCode) ||
            re.test(sn.name);
          if (!matched) return false;
        } catch {
          return false;
        }
      }
      if (group.regions && group.regions.length > 0) {
        if (!sn.countryCode || !group.regions.includes(sn.countryCode.toUpperCase())) {
          return false;
        }
      }
      return true;
    });
  };

  // ---- 智能架构预设一键生成（重点：网站专线默认 url-test 并单独配置 URL） ----

  const loadStandardPreset = () => {
    if (
      groups.length > 1 &&
      !window.confirm('一键生成标准分流方案将重置当前的策略组与规则列表，是否继续？')
    ) {
      return;
    }

    const newGroups: ProxyGroupDef[] = [
      {
        name: '节点选择',
        type: 'select',
        includes: ['自动测速', '自建节点', '🤖 OpenAI/AI', '📺 海外流媒体', '✈️ Telegram', 'DIRECT'],
        filter: '',
      },
      {
        name: '自建节点',
        type: 'select',
        includes: [],
        filter: selfBuiltRegex,
      },
      {
        name: '🤖 OpenAI/AI',
        type: 'url-test',
        url: 'https://chatgpt.com/cdn-cgi/trace',
        includes: ['自建节点'],
        filter: '(?i)美|US|United States|日本|JP|Singapore|SG|狮城',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '📺 海外流媒体',
        type: 'url-test',
        url: 'https://www.youtube.com/generate_204',
        includes: [],
        filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '✈️ Telegram',
        type: 'url-test',
        url: 'https://web.telegram.org',
        includes: [],
        filter: '(?i)新加坡|SG|香港|HK|日本|JP|美|US',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '自动测速',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '香港节点',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '(?i)香港|HK|Hong Kong|🇭🇰',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '日本节点',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '(?i)日本|JP|Japan|🇯🇵',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '美国节点',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '(?i)美国|US|United States|美|🇺🇸',
        interval: 300,
        tolerance: 50,
      },
    ];

    const standardRules = [
      'RULE-SET,applications,DIRECT',
      'DOMAIN-SUFFIX,openai.com,🤖 OpenAI/AI',
      'DOMAIN-SUFFIX,chatgpt.com,🤖 OpenAI/AI',
      'DOMAIN-SUFFIX,anthropic.com,🤖 OpenAI/AI',
      'DOMAIN-SUFFIX,claude.ai,🤖 OpenAI/AI',
      'DOMAIN-KEYWORD,openai,🤖 OpenAI/AI',
      'DOMAIN-SUFFIX,youtube.com,📺 海外流媒体',
      'DOMAIN-SUFFIX,googlevideo.com,📺 海外流媒体',
      'DOMAIN-SUFFIX,netflix.com,📺 海外流媒体',
      'DOMAIN-SUFFIX,nflxvideo.net,📺 海外流媒体',
      'DOMAIN-SUFFIX,spotify.com,📺 海外流媒体',
      'DOMAIN-SUFFIX,t.me,✈️ Telegram',
      'DOMAIN-SUFFIX,telegram.org,✈️ Telegram',
      'IP-CIDR,91.108.4.0/22,✈️ Telegram,no-resolve',
      'IP-CIDR,149.154.160.0/20,✈️ Telegram,no-resolve',
      'DOMAIN-SUFFIX,cn,DIRECT',
      'GEOIP,CN,DIRECT',
      'MATCH,节点选择',
    ];

    setGroups(newGroups);
    setRulesText(standardRules.join('\n'));
    setExpandedGroupIndices(new Set([0, 1, 2]));
    if (!name) setName('网站专属 URL-TEST 智能双分流');
  };

  const loadFallbackPreset = () => {
    if (
      groups.length > 1 &&
      !window.confirm('一键生成故障转移专线将替换当前的策略组与规则列表，是否继续？')
    ) {
      return;
    }

    const newGroups: ProxyGroupDef[] = [
      {
        name: '主力出网 (自建优先)',
        type: 'fallback',
        url: 'http://www.gstatic.com/generate_204',
        includes: ['自建节点', '自动测速', 'DIRECT'],
        filter: '',
        interval: 180,
        tolerance: 100,
      },
      {
        name: '自建节点',
        type: 'select',
        includes: [],
        filter: selfBuiltRegex,
      },
      {
        name: '自动测速',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '',
        interval: 300,
        tolerance: 50,
      },
    ];

    const fallbackRules = [
      'DOMAIN-SUFFIX,cn,DIRECT',
      'GEOIP,CN,DIRECT',
      'MATCH,主力出网 (自建优先)',
    ];

    setGroups(newGroups);
    setRulesText(fallbackRules.join('\n'));
    setExpandedGroupIndices(new Set([0]));
    if (!name) setName('自建 VPS 故障转移专线');
  };

  // ---- 规则编辑与防呆 Linter ----

  const [rulesText, setRulesText] = useState((profile?.rules || []).join('\n'));
  const parsedRules = useMemo(() => {
    return rulesText
      .split('\n')
      .map((r) => r.trim())
      .filter(Boolean);
  }, [rulesText]);

  const insertRuleSnippet = (snippet: string) => {
    setRulesText((prev) => (prev ? `${prev}\n${snippet}` : snippet));
  };

  // 规则防呆实时检测器（Linter）：检查每行规则的目标策略组是否存在
  const ruleLinterIssues = useMemo(() => {
    const validTargets = new Set(groups.map((g) => g.name.trim()).filter(Boolean));
    validTargets.add('DIRECT');
    validTargets.add('REJECT');

    const issues: {
      lineNumber: number;
      lineText: string;
      target: string;
      isMissing: boolean;
    }[] = [];

    const lines = rulesText.split('\n');
    lines.forEach((rawLine, idx) => {
      const line = rawLine.trim();
      if (!line || line.startsWith('#') || line.startsWith('//')) return;

      const parts = line.split(',').map((p) => p.trim());
      if (parts.length >= 2) {
        let target = '';
        if (parts[0].toUpperCase() === 'MATCH') {
          target = parts[1];
        } else if (parts.length >= 3) {
          target = parts[2];
        } else {
          target = parts[1];
        }

        if (target && !validTargets.has(target)) {
          issues.push({
            lineNumber: idx + 1,
            lineText: line,
            target,
            isMissing: true,
          });
        }
      }
    });

    return issues;
  }, [rulesText, groups]);

  // 快捷创建规则中缺失的目标策略组（自动配置 url-test 与专属 URL）
  const handleAutoCreateMissingGroup = (targetName: string) => {
    let matchedPreset: TestUrlPreset | undefined;
    const lower = targetName.toLowerCase();
    if (lower.includes('openai') || lower.includes('chatgpt') || lower.includes('ai')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'openai-trace');
    } else if (lower.includes('youtube') || lower.includes('netflix') || lower.includes('流媒体')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'youtube-generate');
    } else if (lower.includes('telegram') || lower.includes('tg')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'telegram-web');
    } else if (lower.includes('google')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'google-generate');
    } else if (lower.includes('github')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'github-web');
    }

    addGroup({
      name: targetName,
      type: 'url-test',
      url: matchedPreset ? matchedPreset.url : 'http://www.gstatic.com/generate_204',
      filter: '',
      interval: 300,
      tolerance: 50,
    });
  };

  // 单条防呆规则添加器状态
  const [newRuleType, setNewRuleType] = useState('DOMAIN-SUFFIX');
  const [newRulePayload, setNewRulePayload] = useState('');
  const [newRuleTarget, setNewRuleTarget] = useState('DIRECT');

  useEffect(() => {
    if (groups.length > 0 && !groups.some((g) => g.name === newRuleTarget) && newRuleTarget !== 'DIRECT' && newRuleTarget !== 'REJECT') {
      setNewRuleTarget(groups[0].name || 'DIRECT');
    }
  }, [groups]);

  const handleAddSingleRule = () => {
    if (newRuleType !== 'MATCH' && !newRulePayload.trim()) {
      return;
    }
    const ruleLine = newRuleType === 'MATCH'
      ? `MATCH,${newRuleTarget}`
      : `${newRuleType},${newRulePayload.trim()},${newRuleTarget}`;
    insertRuleSnippet(ruleLine);
    setNewRulePayload('');
  };

  // 快捷添加场景规则
  const [selectedQuickTarget, setSelectedQuickTarget] = useState<string>('节点选择');
  useEffect(() => {
    if (groups.length > 0 && !groups.some((g) => g.name === selectedQuickTarget)) {
      setSelectedQuickTarget(groups[0].name || '节点选择');
    }
  }, [groups]);

  const handleAddSceneRules = (sceneRules: string[]) => {
    insertRuleSnippet(sceneRules.join('\n'));
  };

  // 一键配齐各网站专属 URL-TEST 策略组与对应分流规则
  const handleAutoSetupWebsiteUrlTest = () => {
    const existingGroupNames = new Set(groups.map((g) => g.name.trim()));
    const groupsToAdd: ProxyGroupDef[] = [];

    // 1. OpenAI 专属测速组
    if (!existingGroupNames.has('🤖 OpenAI/AI') && !existingGroupNames.has('OpenAI')) {
      groupsToAdd.push({
        name: '🤖 OpenAI/AI',
        type: 'url-test',
        url: 'https://chatgpt.com/cdn-cgi/trace',
        includes: ['自建专属组'],
        filter: '(?i)美|US|United States|日本|JP|Singapore|SG|狮城',
        interval: 300,
        tolerance: 50,
      });
    }

    // 2. 海外流媒体专属测速组
    if (!existingGroupNames.has('📺 海外流媒体') && !existingGroupNames.has('流媒体')) {
      groupsToAdd.push({
        name: '📺 海外流媒体',
        type: 'url-test',
        url: 'https://www.youtube.com/generate_204',
        includes: [],
        filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
        interval: 300,
        tolerance: 50,
      });
    }

    // 3. Telegram 专属测速组
    if (!existingGroupNames.has('✈️ Telegram') && !existingGroupNames.has('Telegram')) {
      groupsToAdd.push({
        name: '✈️ Telegram',
        type: 'url-test',
        url: 'https://web.telegram.org',
        includes: [],
        filter: '(?i)新加坡|SG|香港|HK|日本|JP|美|US',
        interval: 300,
        tolerance: 50,
      });
    }

    if (groupsToAdd.length > 0) {
      setGroups((prev) => [...prev, ...groupsToAdd]);
    }

    const aiTarget = existingGroupNames.has('OpenAI') ? 'OpenAI' : '🤖 OpenAI/AI';
    const mediaTarget = existingGroupNames.has('流媒体') ? '流媒体' : '📺 海外流媒体';
    const tgTarget = existingGroupNames.has('Telegram') ? 'Telegram' : '✈️ Telegram';

    const rulesToAppend = [
      `DOMAIN-SUFFIX,openai.com,${aiTarget}`,
      `DOMAIN-SUFFIX,chatgpt.com,${aiTarget}`,
      `DOMAIN-SUFFIX,anthropic.com,${aiTarget}`,
      `DOMAIN-SUFFIX,claude.ai,${aiTarget}`,
      `DOMAIN-KEYWORD,openai,${aiTarget}`,
      `DOMAIN-SUFFIX,youtube.com,${mediaTarget}`,
      `DOMAIN-SUFFIX,googlevideo.com,${mediaTarget}`,
      `DOMAIN-SUFFIX,netflix.com,${mediaTarget}`,
      `DOMAIN-SUFFIX,spotify.com,${mediaTarget}`,
      `DOMAIN-SUFFIX,t.me,${tgTarget}`,
      `DOMAIN-SUFFIX,telegram.org,${tgTarget}`,
      `IP-CIDR,91.108.4.0/22,${tgTarget},no-resolve`,
      `IP-CIDR,149.154.160.0/20,${tgTarget},no-resolve`,
    ];

    insertRuleSnippet(rulesToAppend.join('\n'));
  };

  // ---- 远端规则集编辑 ----

  const patchProvider = (index: number, patch: Partial<RuleProviderDef>) => {
    setProviders((prev) => prev.map((p, i) => (i === index ? { ...p, ...patch } : p)));
  };

  // ---- 提交 Payload ----

  const buildPayload = () => ({
    name: name.trim(),
    description: description.trim(),
    groups: groups.map((g) => ({
      ...g,
      name: g.name.trim(),
      includes: (g.includes || []).map((s) => s.trim()).filter(Boolean),
      protocols: (g.protocols || []).filter(Boolean),
      regions: (g.regions || []).filter(Boolean),
    })),
    rules: parsedRules,
    rule_providers: providers.map((p) => ({ ...p, name: p.name.trim() })),
  });

  const handleValidate = async () => {
    setValidating(true);
    setError('');
    setSavedWithWarnings(false);
    try {
      const res = await validateSubProfile(buildPayload());
      setWarnings(res.warnings || []);
      if (res.error) {
        setError(res.error);
      } else {
        setError('');
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '校验失败');
    } finally {
      setValidating(false);
    }
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写方案名称');
      return;
    }
    if (groupNameErrors.size > 0) {
      setError('存在策略组名称重复或空白，请修正后提交');
      return;
    }

    setSaving(true);
    setError('');
    setSavedWithWarnings(false);
    try {
      const res =
        isEdit && profile
          ? await updateSubProfile(profile.id, buildPayload())
          : await createSubProfile(buildPayload());
      if (res.warnings && res.warnings.length > 0) {
        setWarnings(res.warnings);
        setSavedWithWarnings(true);
        onSaved(false);
      } else {
        onSaved(true);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  // 过滤后的策略组列表（用于搜索）
  const filteredGroups = useMemo(() => {
    if (!groupSearchQuery.trim()) {
      return groups.map((g, i) => ({ g, originalIndex: i }));
    }
    const q = groupSearchQuery.toLowerCase().trim();
    return groups
      .map((g, i) => ({ g, originalIndex: i }))
      .filter(
        ({ g }) =>
          g.name.toLowerCase().includes(q) ||
          g.type.toLowerCase().includes(q) ||
          (g.filter || '').toLowerCase().includes(q) ||
          (g.url || '').toLowerCase().includes(q) ||
          (g.includes || []).some((inc) => inc.toLowerCase().includes(q))
      );
  }, [groups, groupSearchQuery]);

  return (
    <div className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl max-w-4xl w-full max-h-[94vh] flex flex-col overflow-hidden shadow-2xl">
        {/* 顶部标题与基础信息 */}
        <div className="px-5 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/50 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center space-x-3 min-w-0 flex-1">
            <Layers size={18} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div className="flex flex-wrap items-center gap-2 min-w-0 flex-1">
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="方案名称（例如：我的全功能智能分流）*"
                className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-lg px-3 py-1.5 text-xs font-semibold text-slate-900 dark:text-white outline-none focus:border-sky-500 w-56 sm:w-64 shadow-xs"
              />
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="方案备注（可选）"
                className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700/80 rounded-lg px-2.5 py-1.5 text-xs text-slate-600 dark:text-slate-300 outline-none focus:border-sky-500 flex-1 min-w-[140px] shadow-xs"
              />
            </div>
          </div>

          <div className="flex items-center space-x-2 shrink-0">
            <button
              onClick={onClose}
              className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* 智能预设与自建节点雷达导航条 */}
        <div className="px-5 py-2.5 border-b border-slate-200 dark:border-slate-800/80 bg-sky-50/60 dark:bg-slate-950/60 flex flex-wrap items-center justify-between gap-2.5 text-xs">
          <div className="flex items-center space-x-2 min-w-0">
            <ServerIcon size={14} className="text-sky-600 dark:text-sky-400 shrink-0" />
            <span className="font-semibold text-slate-800 dark:text-slate-200 shrink-0">
              当前系统自建节点 ({selfBuiltNodes.length}):
            </span>
            {selfBuiltNodes.length > 0 ? (
              <div className="flex items-center space-x-1.5 overflow-x-auto py-0.5">
                {selfBuiltNodes.map((n) => (
                  <span
                    key={n.id}
                    className="inline-flex items-center space-x-1 px-2 py-0.5 rounded text-[11px] font-mono bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-200 shadow-xs"
                    title={`${n.name} (${n.host}:${n.port}) - VLESS-Reality`}
                  >
                    <span>{n.flag}</span>
                    <span className="font-medium">{n.name}</span>
                    <span className="text-[9px] px-1 py-0.1 rounded bg-sky-50 dark:bg-sky-950/50 text-sky-600 dark:text-sky-400 font-sans">
                      自建
                    </span>
                  </span>
                ))}
              </div>
            ) : (
              <span className="text-slate-500 dark:text-slate-400 text-[11px]">
                暂无运行中的 Xray 节点（部署节点后将全自动识别展示）
              </span>
            )}
          </div>

          {/* 一键快捷方案助手 */}
          <div className="flex items-center space-x-1.5 shrink-0">
            <span className="text-[11px] text-slate-500 dark:text-slate-400 hidden md:inline">
              一键生成方案:
            </span>
            <button
              type="button"
              onClick={loadStandardPreset}
              className="px-2.5 py-1 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-sky-700 dark:text-sky-300 font-medium text-[11px] transition cursor-pointer shadow-xs flex items-center space-x-1"
              title="一键装载全套标准分流：OpenAI/流媒体/TG 专属测速组 + 各地区组 + 完整分流规则"
            >
              <Sparkles size={11} className="text-sky-500" />
              <span>网站专属 URL-TEST 双分流架构</span>
            </button>
            <button
              type="button"
              onClick={loadFallbackPreset}
              className="px-2.5 py-1 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium text-[11px] transition cursor-pointer shadow-xs flex items-center space-x-1"
              title="一键生成自建 VPS 为主力、机场备用的故障转移方案"
            >
              <ShieldCheck size={11} className="text-emerald-500" />
              <span>自建优先专线</span>
            </button>
          </div>
        </div>

        {/* Tab 导航栏 */}
        <div className="flex items-center justify-between px-5 border-b border-slate-200 dark:border-slate-800 bg-slate-100/60 dark:bg-slate-950/40">
          <div className="flex space-x-1 pt-1.5">
            <button
              onClick={() => setActiveTab('groups')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'groups'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Layers size={13} />
              <span>策略组架构 ({groups.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('rules')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'rules'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Filter size={13} />
              <span>分流规则表 ({parsedRules.length})</span>
              {ruleLinterIssues.length > 0 && (
                <span className="px-1.5 py-0.2 rounded-full text-[10px] bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300 font-bold">
                  {ruleLinterIssues.length}
                </span>
              )}
            </button>
            <button
              onClick={() => setActiveTab('providers')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'providers'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Globe size={13} />
              <span>远端规则集 ({providers.length})</span>
            </button>
          </div>

          {activeTab === 'groups' && (
            <div className="flex items-center space-x-2 py-1.5">
              <button
                onClick={
                  expandedGroupIndices.size === groups.length
                    ? () => setExpandedGroupIndices(new Set())
                    : () => setExpandedGroupIndices(new Set(groups.map((_, i) => i)))
                }
                className="text-[11px] text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white px-2 py-1 rounded bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 transition cursor-pointer shadow-xs"
              >
                {expandedGroupIndices.size === groups.length ? '全部折叠' : '全部展开'}
              </button>
              <button
                onClick={() => addGroup()}
                className="text-[11px] px-2.5 py-1 rounded-lg bg-sky-600 hover:bg-sky-500 text-white transition flex items-center space-x-1 cursor-pointer shadow-sm font-medium"
              >
                <Plus size={12} />
                <span>添加策略组</span>
              </button>
            </div>
          )}

          {activeTab === 'providers' && (
            <button
              onClick={() => setProviders((prev) => [...prev, emptyProvider()])}
              className="text-[11px] px-2.5 py-1 rounded-lg bg-sky-600 hover:bg-sky-500 text-white transition flex items-center space-x-1 cursor-pointer my-1.5 shadow-sm font-medium"
            >
              <Plus size={12} />
              <span>添加规则集</span>
            </button>
          )}
        </div>

        {/* 主体滚动区 */}
        <div className="p-4 sm:p-5 overflow-y-auto flex-1 space-y-3.5">
          {/* ==================== 1. 策略组视图 ==================== */}
          {activeTab === 'groups' && (
            <div className="space-y-3">
              {/* 快速快捷生成栏 */}
              <div className="p-2.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex items-center space-x-1.5 text-slate-600 dark:text-slate-400">
                  <Compass size={13} className="text-sky-500" />
                  <span className="font-semibold text-slate-800 dark:text-slate-200">
                    一键追加常用策略组 (默认优先 URL-TEST 测速):
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '🤖 OpenAI/AI',
                        type: 'url-test',
                        url: 'https://chatgpt.com/cdn-cgi/trace',
                        includes: ['自建专属组'],
                        filter: '(?i)美|US|United States|日本|JP|Singapore|SG|狮城',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-sky-700 dark:text-sky-300 text-[11px] font-medium transition cursor-pointer shadow-xs flex items-center space-x-1"
                  >
                    <span>+ 🤖 OpenAI 测速组</span>
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '📺 海外流媒体',
                        type: 'url-test',
                        url: 'https://www.youtube.com/generate_204',
                        includes: [],
                        filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs flex items-center space-x-1"
                  >
                    <span>+ 📺 流媒体测速组</span>
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '✈️ Telegram',
                        type: 'url-test',
                        url: 'https://web.telegram.org',
                        includes: [],
                        filter: '(?i)新加坡|SG|香港|HK|日本|JP|美|US',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs flex items-center space-x-1"
                  >
                    <span>+ ✈️ Telegram 测速组</span>
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '自建专属组',
                        type: 'select',
                        includes: [],
                        filter: selfBuiltRegex,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs"
                  >
                    + 🚀 自建专属组
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '故障转移',
                        type: 'fallback',
                        url: 'http://www.gstatic.com/generate_204',
                        includes: ['自建专属组', '自动测速', 'DIRECT'],
                        filter: '',
                        interval: 180,
                        tolerance: 100,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs"
                  >
                    + ⚡ 自建优先(切备用)
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '自动测速',
                        type: 'url-test',
                        url: 'http://www.gstatic.com/generate_204',
                        includes: [],
                        filter: '',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs"
                  >
                    + 📶 全节点测速
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '香港节点',
                        type: 'url-test',
                        url: 'http://www.gstatic.com/generate_204',
                        includes: [],
                        filter: '(?i)香港|HK|Hong Kong|🇭🇰',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs"
                  >
                    + 🇭🇰 香港组
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '日本节点',
                        type: 'url-test',
                        url: 'http://www.gstatic.com/generate_204',
                        includes: [],
                        filter: '(?i)日本|JP|Japan|🇯🇵',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs"
                  >
                    + 🇯🇵 日本组
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '美国节点',
                        type: 'url-test',
                        url: 'http://www.gstatic.com/generate_204',
                        includes: [],
                        filter: '(?i)美国|US|United States|美|🇺🇸',
                        interval: 300,
                        tolerance: 50,
                      })
                    }
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer shadow-xs"
                  >
                    + 🇺🇸 美国组
                  </button>
                </div>
              </div>

              {/* 快速搜索栏 */}
              {groups.length > 3 && (
                <div className="relative">
                  <Search
                    size={13}
                    className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400"
                  />
                  <input
                    value={groupSearchQuery}
                    onChange={(e) => setGroupSearchQuery(e.target.value)}
                    placeholder="快速搜索策略组名称、测速 URL 或成员地区..."
                    className="w-full bg-white dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg pl-8 pr-3 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition shadow-xs"
                  />
                  {groupSearchQuery && (
                    <button
                      onClick={() => setGroupSearchQuery('')}
                      className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-300"
                    >
                      <X size={12} />
                    </button>
                  )}
                </div>
              )}

              {groups.length === 0 && (
                <div className="text-center py-10 bg-slate-50 dark:bg-slate-950/30 border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
                  <p className="text-xs text-amber-700 dark:text-amber-400 font-medium">
                    未配置策略组。不配置时将默认采用系统内置方案（手动主组 + 自动测速组）。
                  </p>
                  <button
                    onClick={() => addGroup()}
                    className="mt-3 px-3.5 py-1.5 rounded-lg bg-sky-600 text-white text-xs font-medium hover:bg-sky-500 transition inline-flex items-center space-x-1 shadow-sm"
                  >
                    <Plus size={12} />
                    <span>立即添加第一组</span>
                  </button>
                </div>
              )}

              {/* 策略组卡片列表 */}
              {filteredGroups.map(({ g, originalIndex: i }) => {
                const isExpanded = expandedGroupIndices.has(i);
                const isAdvancedOpen = showAdvancedInGroup.has(i);
                const matchedSelfNodes = getMatchingSelfNodes(g);
                const hasSelfNodes = matchedSelfNodes.length > 0;
                const nameError = groupNameErrors.get(i);

                // 判断当前 scope 属于哪种预设标签
                const isAllScope = !g.filter && !g.exclude;
                const isSelfOnlyScope = g.filter === selfBuiltRegex;
                const matchedRegion = QUICK_REGION_PRESETS.find((r) => r.regex === g.filter);

                // 查找测速 URL 是否匹配某预设
                const matchedTestPreset = TEST_URL_PRESETS.find(
                  (p) => p.url.trim() === (g.url || '').trim()
                );

                return (
                  <div
                    key={i}
                    className={`border rounded-xl transition-all ${
                      nameError
                        ? 'border-rose-400 dark:border-rose-700/80 bg-rose-50/20 dark:bg-rose-950/10'
                        : isExpanded
                        ? 'bg-white dark:bg-slate-900 border-slate-300 dark:border-slate-700 shadow-sm'
                        : 'bg-slate-50/70 dark:bg-slate-950/30 border-slate-200 dark:border-slate-800/80 hover:border-slate-300 dark:hover:border-slate-700/60'
                    }`}
                  >
                    {/* 卡片头部（折叠摘要） */}
                    <div className="flex items-center justify-between px-3.5 py-2.5 gap-2 select-none">
                      <div
                        className="flex items-center space-x-2.5 min-w-0 flex-1 cursor-pointer"
                        onClick={() => toggleGroupExpand(i)}
                      >
                        <span className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 transition">
                          {isExpanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                        </span>
                        <div className="font-semibold text-xs text-slate-900 dark:text-white truncate">
                          {g.name || <span className="text-rose-500 italic font-normal">未命名的策略组 (必填)</span>}
                        </div>
                        <span
                          className={`text-[10px] px-2 py-0.5 rounded border ${
                            GROUP_TYPE_COLORS[g.type]
                          }`}
                        >
                          {g.type}
                        </span>

                        {/* 自建节点命中徽标 */}
                        {hasSelfNodes && (
                          <span
                            className="inline-flex items-center space-x-1 text-[10px] px-1.5 py-0.5 rounded bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800 font-medium"
                            title={`已包含 ${matchedSelfNodes.length} 个自建节点`}
                          >
                            <ServerIcon size={10} />
                            <span>含 {matchedSelfNodes.length} 自建节点</span>
                          </span>
                        )}

                        {/* 测速目标徽标（折叠时展示） */}
                        {!isExpanded && LATENCY_TYPES.includes(g.type) && (
                          <span className="hidden md:inline-flex items-center space-x-1 text-[10px] px-1.5 py-0.5 rounded bg-emerald-50 dark:bg-emerald-950/40 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800/60">
                            <Gauge size={10} />
                            <span>{matchedTestPreset ? matchedTestPreset.label.split(' ')[1] : '专属测速'}</span>
                          </span>
                        )}

                        {/* 摘要指示器 */}
                        {!isExpanded && (
                          <div className="hidden sm:flex items-center space-x-1.5 text-[11px] text-slate-500 dark:text-slate-400 truncate">
                            <span>•</span>
                            <span>
                              {isAllScope
                                ? '全部节点'
                                : isSelfOnlyScope
                                ? '仅自建节点'
                                : matchedRegion
                                ? `${matchedRegion.flag} ${matchedRegion.label}`
                                : g.filter
                                ? `筛选: ${g.filter}`
                                : '无节点'}
                            </span>
                            {g.includes && g.includes.length > 0 && (
                              <>
                                <span>•</span>
                                <span>首选: {g.includes.join(', ')}</span>
                              </>
                            )}
                          </div>
                        )}
                      </div>

                      <div className="flex items-center space-x-1 shrink-0">
                        <button
                          type="button"
                          disabled={i === 0}
                          onClick={() => moveGroup(i, -1)}
                          title="上移此策略组"
                          className="p-1 rounded text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-30 transition cursor-pointer"
                        >
                          <ArrowUp size={12} />
                        </button>
                        <button
                          type="button"
                          disabled={i === groups.length - 1}
                          onClick={() => moveGroup(i, 1)}
                          title="下移此策略组"
                          className="p-1 rounded text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-30 transition cursor-pointer"
                        >
                          <ArrowDown size={12} />
                        </button>
                        <button
                          type="button"
                          onClick={() => removeGroup(i)}
                          title="删除该策略组"
                          className="p-1 rounded text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>

                    {/* 卡片展开编辑区 */}
                    {isExpanded && (
                      <div className="px-4 pb-4 pt-2 border-t border-slate-200 dark:border-slate-800/80 space-y-3.5 text-xs bg-slate-50/40 dark:bg-transparent">
                        {/* 第一行：策略组名称、防呆模板选择与类型 */}
                        <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
                          <div className="sm:col-span-6 space-y-1">
                            <div className="flex items-center justify-between">
                              <label className="block text-[11px] font-semibold text-slate-800 dark:text-slate-300">
                                策略组名称 *
                              </label>
                              {/* 模板快捷选择器（防呆） */}
                              <select
                                value=""
                                onChange={(e) => {
                                  const tmpl = GROUP_TEMPLATES.find((t) => t.name === e.target.value);
                                  if (tmpl) applyTemplateToGroup(i, tmpl);
                                }}
                                className="text-[10px] px-2 py-0.5 rounded bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-sky-700 dark:text-sky-300 outline-none cursor-pointer"
                              >
                                <option value="">➕ 从常用模板一键配置此组...</option>
                                <optgroup label="网站专属 URL-TEST 测速组 (推荐)">
                                  {GROUP_TEMPLATES.filter((t) => t.category === 'website').map((t) => (
                                    <option key={t.name} value={t.name}>
                                      {t.name} ({t.type})
                                    </option>
                                  ))}
                                </optgroup>
                                <optgroup label="核心与故障转移组">
                                  {GROUP_TEMPLATES.filter((t) => t.category === 'system').map((t) => (
                                    <option key={t.name} value={t.name}>
                                      {t.name} ({t.type})
                                    </option>
                                  ))}
                                </optgroup>
                                <optgroup label="地区测速组">
                                  {GROUP_TEMPLATES.filter((t) => t.category === 'region').map((t) => (
                                    <option key={t.name} value={t.name}>
                                      {t.name} ({t.type})
                                    </option>
                                  ))}
                                </optgroup>
                              </select>
                            </div>

                            <input
                              value={g.name}
                              onChange={(e) => patchGroup(i, { name: e.target.value })}
                              placeholder="例如：🤖 OpenAI/AI / 📺 海外流媒体 / 香港节点"
                              className={`w-full bg-white dark:bg-slate-900 border rounded-lg px-3 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition shadow-xs font-medium ${
                                nameError
                                  ? 'border-rose-400 dark:border-rose-600 focus:border-rose-500'
                                  : 'border-slate-200 dark:border-slate-800'
                              }`}
                            />
                            {nameError && (
                              <p className="text-[10px] text-rose-600 dark:text-rose-400 flex items-center space-x-1 font-medium">
                                <AlertCircle size={11} />
                                <span>{nameError}</span>
                              </p>
                            )}
                          </div>

                          <div className="sm:col-span-6 space-y-1">
                            <label className="block text-[11px] font-semibold text-slate-800 dark:text-slate-300">
                              策略组模式 (Type)
                            </label>
                            <select
                              value={g.type}
                              onChange={(e) =>
                                patchGroup(i, { type: e.target.value as SubProxyGroupType })
                              }
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition shadow-xs cursor-pointer font-medium"
                            >
                              {GROUP_TYPE_OPTIONS.map((opt) => (
                                <option
                                  key={opt.value}
                                  value={opt.value}
                                  className="bg-white dark:bg-slate-900 text-slate-900 dark:text-white"
                                >
                                  {opt.label} — {opt.desc}
                                </option>
                              ))}
                            </select>
                            <p className="text-[10px] text-slate-500 dark:text-slate-400">
                              {g.type === 'url-test' && '后台定时对所有节点发起测速，客户端自动选择延迟最低的节点'}
                              {g.type === 'select' && '客户端手动在节点列表中选择使用哪个节点'}
                              {g.type === 'fallback' && '首选第 1 个节点，超时或断开时顺延使用下一个可用节点'}
                              {g.type === 'load-balance' && '多个节点随机轮询分流，均摊网络带宽'}
                            </p>
                          </div>
                        </div>

                        {/* 第二部分：首选固定成员与联动组（全选框防呆化） */}
                        <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800/80 bg-slate-50/70 dark:bg-slate-950/40 space-y-2">
                          <div className="flex flex-wrap items-center justify-between gap-1.5">
                            <label className="text-[11px] font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                              <span>首选固定选项与联动组 (排在普通筛选节点之前)</span>
                              <span className="text-[10px] text-slate-500 font-normal">
                                （例如将 DIRECT、其它策略组、或特定自建节点置顶）
                              </span>
                            </label>

                            {/* 防呆下拉选择器 */}
                            <select
                              value=""
                              onChange={(e) => {
                                const val = e.target.value;
                                if (val && !(g.includes || []).includes(val)) {
                                  patchGroup(i, { includes: [...(g.includes || []), val] });
                                }
                              }}
                              className="text-[11px] px-2.5 py-1 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-sky-700 dark:text-sky-300 outline-none cursor-pointer font-medium shadow-xs"
                            >
                              <option value="">➕ 从可选列表添加项 (防呆选择)...</option>
                              <optgroup label="核心动作">
                                <option value="DIRECT" disabled={(g.includes || []).includes('DIRECT')}>
                                  DIRECT (直连出网)
                                </option>
                                <option value="REJECT" disabled={(g.includes || []).includes('REJECT')}>
                                  REJECT (拒绝/广告拦截)
                                </option>
                              </optgroup>
                              <optgroup label="其它可用策略组 (防止自环)">
                                {groups
                                  .filter((otherG, idx) => idx !== i && otherG.name.trim())
                                  .map((otherG) => (
                                    <option
                                      key={otherG.name}
                                      value={otherG.name}
                                      disabled={(g.includes || []).includes(otherG.name)}
                                    >
                                      策略组: {otherG.name} ({otherG.type})
                                    </option>
                                  ))}
                              </optgroup>
                              {selfBuiltNodes.length > 0 && (
                                <optgroup label="系统 VPS 自建节点">
                                  {selfBuiltNodes.map((sn) => {
                                    const sName = sn.formattedNames[0];
                                    return (
                                      <option
                                        key={sn.id}
                                        value={sName}
                                        disabled={(g.includes || []).includes(sName)}
                                      >
                                        {sn.flag} 自建: {sn.name} ({sn.host})
                                      </option>
                                    );
                                  })}
                                </optgroup>
                              )}
                            </select>
                          </div>

                          {/* 已选成员标签列表 */}
                          <div className="flex flex-wrap items-center gap-1.5 min-h-[30px] p-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
                            {(g.includes || []).length === 0 ? (
                              <span className="text-[11px] text-slate-400 dark:text-slate-500 italic pl-1">
                                无固定置顶成员（全部节点按下方范围自动筛选）
                              </span>
                            ) : (
                              g.includes.map((inc, incIdx) => (
                                <span
                                  key={incIdx}
                                  className="inline-flex items-center space-x-1 px-2 py-0.5 rounded text-xs font-mono font-medium bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700 shadow-xs"
                                >
                                  <span>{inc}</span>
                                  <button
                                    type="button"
                                    onClick={() => {
                                      const nextInc = [...(g.includes || [])];
                                      nextInc.splice(incIdx, 1);
                                      patchGroup(i, { includes: nextInc });
                                    }}
                                    className="text-slate-400 hover:text-rose-500 p-0.5 cursor-pointer"
                                  >
                                    <X size={11} />
                                  </button>
                                </span>
                              ))
                            )}
                            {(g.includes || []).length > 0 && (
                              <button
                                type="button"
                                onClick={() => patchGroup(i, { includes: [] })}
                                className="text-[10px] text-slate-400 hover:text-rose-500 ml-auto px-1 cursor-pointer"
                              >
                                清空
                              </button>
                            )}
                          </div>
                        </div>

                        {/* 第三部分：节点筛选与包含范围 */}
                        <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800/80 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
                          <div className="flex flex-wrap items-center justify-between gap-1.5">
                            <label className="text-[11px] font-semibold text-slate-800 dark:text-slate-200">
                              节点包含范围 (筛选哪些节点进入此组)
                            </label>

                            <button
                              type="button"
                              onClick={() => {
                                setShowAdvancedInGroup((prev) => {
                                  const next = new Set(prev);
                                  if (next.has(i)) next.delete(i);
                                  else next.add(i);
                                  return next;
                                });
                              }}
                              className="text-[10px] text-sky-600 dark:text-sky-400 hover:underline flex items-center space-x-1 cursor-pointer font-medium"
                            >
                              <SlidersHorizontal size={11} />
                              <span>{isAdvancedOpen ? '收起高级正则' : '展开高级正则 / 排除规则'}</span>
                            </button>
                          </div>

                          {/* 傻瓜化范围单选标签组 */}
                          <div className="flex flex-wrap items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => patchGroup(i, { filter: '', exclude: '' })}
                              className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer shadow-xs flex items-center space-x-1 ${
                                isAllScope
                                  ? 'bg-sky-600 text-white border-sky-600 shadow-sm'
                                  : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
                              }`}
                            >
                              <span>🌐 全部节点 (自建 + 机场)</span>
                            </button>

                            <button
                              type="button"
                              onClick={() => patchGroup(i, { filter: selfBuiltRegex, exclude: '' })}
                              className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer shadow-xs flex items-center space-x-1 ${
                                isSelfOnlyScope
                                  ? 'bg-sky-600 text-white border-sky-600 shadow-sm'
                                  : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
                              }`}
                            >
                              <span>🚀 仅我的自建节点</span>
                            </button>

                            {QUICK_REGION_PRESETS.map((rp) => {
                              const isSelected = g.filter === rp.regex;
                              return (
                                <button
                                  key={rp.code}
                                  type="button"
                                  onClick={() =>
                                    patchGroup(i, {
                                      filter: rp.regex,
                                      exclude: g.exclude || '',
                                    })
                                  }
                                  className={`px-2 py-1 rounded-md text-xs font-medium border transition cursor-pointer shadow-xs flex items-center space-x-1 ${
                                    isSelected
                                      ? 'bg-sky-600 text-white border-sky-600 shadow-sm'
                                      : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
                                  }`}
                                >
                                  <span>{rp.flag}</span>
                                  <span>{rp.label}</span>
                                </button>
                              );
                            })}
                          </div>

                          {/* 当前节点命中实时反馈条 */}
                          <div className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 text-[11px]">
                            <div className="flex items-center space-x-2">
                              <span className="font-semibold text-slate-700 dark:text-slate-300">
                                实时自建节点匹配状态:
                              </span>
                              {hasSelfNodes ? (
                                <div className="flex items-center space-x-1.5">
                                  {matchedSelfNodes.map((sn) => (
                                    <span
                                      key={sn.id}
                                      className="inline-flex items-center space-x-1 px-1.5 py-0.2 rounded bg-emerald-50 dark:bg-emerald-950/40 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800/60 font-mono text-[10px]"
                                    >
                                      <span>{sn.flag}</span>
                                      <span>{sn.name}</span>
                                    </span>
                                  ))}
                                  <span className="text-emerald-600 dark:text-emerald-400 font-semibold text-[10px]">
                                    (已成功命中 {matchedSelfNodes.length} 个)
                                  </span>
                                </div>
                              ) : (
                                <span className="text-slate-400 dark:text-slate-500 italic">
                                  （当前条件未圈选自建节点，将仅匹配外部订阅节点）
                                </span>
                              )}
                            </div>

                            <span className="text-[10px] text-slate-400">
                              提示：外部机场节点将在订阅拉取时自动按相同规则筛选
                            </span>
                          </div>

                          {/* 高级自定义正则（按需展开） */}
                          {isAdvancedOpen && (
                            <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80 space-y-2">
                              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                                <div>
                                  <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                                    底层纳入正则 (Filter Regex)
                                  </label>
                                  <input
                                    value={g.filter || ''}
                                    onChange={(e) => patchGroup(i, { filter: e.target.value })}
                                    placeholder="留空即匹配全量；或手写复杂正则如 (?i)HK|香港|Premium"
                                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 shadow-xs"
                                  />
                                </div>
                                <div>
                                  <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                                    底层排除正则 (Exclude Regex)
                                  </label>
                                  <input
                                    value={g.exclude || ''}
                                    onChange={(e) => patchGroup(i, { exclude: e.target.value })}
                                    placeholder="满足此正则的节点将被无条件过滤，如 (?i)到期|官网|流量"
                                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 shadow-xs"
                                  />
                                </div>
                              </div>
                            </div>
                          )}
                        </div>

                        {/* 第四部分：测速组专用参数（重点：网站规则专属测速 URL 配置与选择框） */}
                        {LATENCY_TYPES.includes(g.type) && (
                          <div className="p-3 rounded-lg border border-emerald-200 dark:border-emerald-900/50 bg-emerald-50/30 dark:bg-emerald-950/20 space-y-2.5">
                            <div className="flex flex-wrap items-center justify-between gap-1.5">
                              <label className="text-[11px] font-semibold text-emerald-950 dark:text-emerald-300 flex items-center space-x-1.5">
                                <Gauge size={13} className="text-emerald-600 dark:text-emerald-400" />
                                <span>网站专属测速配置 (按目标配置专属探针，挑选解锁/最优节点)</span>
                              </label>

                              {/* 专属测速 URL 预设下拉选择框（防呆核心） */}
                              <select
                                value={matchedTestPreset ? matchedTestPreset.url : 'custom'}
                                onChange={(e) => {
                                  if (e.target.value !== 'custom') {
                                    patchGroup(i, { url: e.target.value });
                                  }
                                }}
                                className="text-[11px] px-2.5 py-1 rounded bg-white dark:bg-slate-900 border border-emerald-300 dark:border-emerald-700 text-emerald-800 dark:text-emerald-300 font-medium outline-none cursor-pointer shadow-xs"
                              >
                                <option value="custom">✏️ 选择针对性测速目标 (快速填充专属 URL)...</option>
                                <optgroup label="AI 智能服务专测 (测活/防风控)">
                                  {TEST_URL_PRESETS.filter((p) => p.category === 'ai').map((p) => (
                                    <option key={p.id} value={p.url}>
                                      {p.label}
                                    </option>
                                  ))}
                                </optgroup>
                                <optgroup label="海外流媒体专测 (测速/解锁)">
                                  {TEST_URL_PRESETS.filter((p) => p.category === 'media').map((p) => (
                                    <option key={p.id} value={p.url}>
                                      {p.label}
                                    </option>
                                  ))}
                                </optgroup>
                                <optgroup label="社交与即时通信专测">
                                  {TEST_URL_PRESETS.filter((p) => p.category === 'im').map((p) => (
                                    <option key={p.id} value={p.url}>
                                      {p.label}
                                    </option>
                                  ))}
                                </optgroup>
                                <optgroup label="通用全局基准探针">
                                  {TEST_URL_PRESETS.filter((p) => p.category === 'common' || p.category === 'dev').map((p) => (
                                    <option key={p.id} value={p.url}>
                                      {p.label}
                                    </option>
                                  ))}
                                </optgroup>
                              </select>
                            </div>

                            <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-end">
                              <div className="sm:col-span-7 space-y-1">
                                <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-300">
                                  测速 URL 探针地址 (独立测速 URL)
                                </label>
                                <input
                                  value={g.url || ''}
                                  onChange={(e) => patchGroup(i, { url: e.target.value })}
                                  placeholder="http://www.gstatic.com/generate_204"
                                  className={`w-full bg-white dark:bg-slate-900 border rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-emerald-500 shadow-xs ${
                                    g.url && !g.url.startsWith('http://') && !g.url.startsWith('https://')
                                      ? 'border-rose-400 focus:border-rose-500'
                                      : 'border-slate-200 dark:border-slate-800'
                                  }`}
                                />
                                {g.url && !g.url.startsWith('http://') && !g.url.startsWith('https://') && (
                                  <p className="text-[10px] text-rose-500 font-medium">
                                    ⚠️ 测速 URL 必须以 http:// 或 https:// 开头
                                  </p>
                                )}
                              </div>

                              <div className="sm:col-span-2 space-y-1">
                                <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-300">
                                  测速间隔 (秒)
                                </label>
                                <input
                                  type="number"
                                  min={10}
                                  value={g.interval ?? 300}
                                  onChange={(e) =>
                                    patchGroup(i, {
                                      interval: Math.max(10, Number(e.target.value) || 10),
                                    })
                                  }
                                  className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-emerald-500 tabular-nums shadow-xs"
                                />
                              </div>

                              <div className="sm:col-span-3 space-y-1">
                                <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-300">
                                  延迟容差 (ms)
                                </label>
                                <input
                                  type="number"
                                  min={0}
                                  value={g.tolerance ?? 50}
                                  onChange={(e) =>
                                    patchGroup(i, {
                                      tolerance: Math.max(0, Number(e.target.value) || 0),
                                    })
                                  }
                                  className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-emerald-500 tabular-nums shadow-xs"
                                />
                              </div>
                            </div>

                            {/* 探针说明提示 */}
                            {matchedTestPreset && (
                              <div className="p-2 rounded bg-white dark:bg-slate-900 border border-emerald-200/60 dark:border-emerald-900/40 text-[11px] text-emerald-800 dark:text-emerald-300 flex items-center space-x-1.5">
                                <Sparkles size={12} className="text-emerald-500 shrink-0" />
                                <span>{matchedTestPreset.desc}</span>
                              </div>
                            )}
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* ==================== 2. 分流规则视图 ==================== */}
          {activeTab === 'rules' && (
            <div className="space-y-3.5">
              {/* 常用分流场景快捷追加工具栏 */}
              <div className="p-3.5 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center space-x-1.5 text-xs text-slate-800 dark:text-slate-200">
                    <Sparkles size={14} className="text-sky-500" />
                    <span className="font-bold">网站专属规则快捷配置 (防呆选择)</span>
                  </div>

                  <div className="flex items-center space-x-2 text-xs">
                    <button
                      type="button"
                      onClick={handleAutoSetupWebsiteUrlTest}
                      className="px-2.5 py-1 rounded bg-sky-600 hover:bg-sky-500 text-white font-medium text-[11px] transition cursor-pointer shadow-xs flex items-center space-x-1"
                      title="自动创建 OpenAI/流媒体/TG 的 URL-TEST 策略组并配置好对应的分流规则"
                    >
                      <Sparkles size={12} />
                      <span>✨ 一键配齐各网站专属 URL-TEST 测速组与规则</span>
                    </button>

                    <div className="flex items-center space-x-1 text-xs">
                      <span className="text-slate-500 dark:text-slate-400 text-[11px]">目标策略组:</span>
                      <select
                        value={selectedQuickTarget}
                        onChange={(e) => setSelectedQuickTarget(e.target.value)}
                        className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-2 py-0.5 text-xs font-semibold text-sky-700 dark:text-sky-400 outline-none focus:border-sky-500 cursor-pointer shadow-xs"
                      >
                        {groups
                          .filter((g) => g.name.trim())
                          .map((g) => (
                            <option key={g.name} value={g.name}>
                              {g.name} ({g.type})
                            </option>
                          ))}
                        <option value="DIRECT">DIRECT (直连)</option>
                        <option value="REJECT">REJECT (拒绝/拦截)</option>
                      </select>
                    </div>
                  </div>
                </div>

                {/* 场景按钮栅格 */}
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
                  <button
                    type="button"
                    onClick={() =>
                      handleAddSceneRules([
                        `DOMAIN-SUFFIX,openai.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,chatgpt.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,anthropic.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,claude.ai,${selectedQuickTarget}`,
                        `DOMAIN-KEYWORD,openai,${selectedQuickTarget}`,
                      ])
                    }
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1">
                      <span>🤖</span>
                      <span>AI (ChatGPT / Claude)</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: {selectedQuickTarget}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() =>
                      handleAddSceneRules([
                        `DOMAIN-SUFFIX,youtube.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,googlevideo.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,netflix.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,nflxvideo.net,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,spotify.com,${selectedQuickTarget}`,
                      ])
                    }
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1">
                      <span>📺</span>
                      <span>海外流媒体 (YouTube/NF)</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: {selectedQuickTarget}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() =>
                      handleAddSceneRules([
                        `DOMAIN-SUFFIX,t.me,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,telegram.org,${selectedQuickTarget}`,
                        `IP-CIDR,91.108.4.0/22,${selectedQuickTarget},no-resolve`,
                        `IP-CIDR,149.154.160.0/20,${selectedQuickTarget},no-resolve`,
                      ])
                    }
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1">
                      <span>✈️</span>
                      <span>Telegram 消息</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: {selectedQuickTarget}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() =>
                      handleAddSceneRules([
                        `DOMAIN-SUFFIX,cn,DIRECT`,
                        `GEOIP,CN,DIRECT`,
                      ])
                    }
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-emerald-700 dark:text-emerald-400 flex items-center space-x-1">
                      <span>🇨🇳</span>
                      <span>大陆流量直连 (必选)</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: DIRECT 直连
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() =>
                      handleAddSceneRules([
                        `DOMAIN-KEYWORD,adservice,REJECT`,
                        `DOMAIN-SUFFIX,doubleclick.net,REJECT`,
                        `DOMAIN-SUFFIX,google-analytics.com,REJECT`,
                      ])
                    }
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-rose-700 dark:text-rose-400 flex items-center space-x-1">
                      <span>🛡️</span>
                      <span>广告过滤拦截</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: REJECT 拒绝
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() =>
                      handleAddSceneRules([
                        `DOMAIN-SUFFIX,apple.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,icloud.com,${selectedQuickTarget}`,
                        `DOMAIN-SUFFIX,cdn-apple.com,DIRECT`,
                      ])
                    }
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1">
                      <span>🍎</span>
                      <span>Apple 国际服务</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: {selectedQuickTarget}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() => handleAddSceneRules([`MATCH,${selectedQuickTarget}`])}
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between"
                  >
                    <span className="font-semibold text-sky-700 dark:text-sky-400 flex items-center space-x-1">
                      <span>🎯</span>
                      <span>最终兜底规则 (MATCH)</span>
                    </span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
                      → 流向: {selectedQuickTarget}
                    </span>
                  </button>

                  <button
                    type="button"
                    onClick={() => setRulesText('')}
                    className="p-2 rounded-lg bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer shadow-xs flex flex-col justify-between text-slate-400 hover:text-rose-500"
                  >
                    <span className="font-medium flex items-center space-x-1">
                      <span>🧹</span>
                      <span>清空所有规则</span>
                    </span>
                    <span className="text-[10px] text-slate-400 mt-1">重新编写</span>
                  </button>
                </div>
              </div>

              {/* 单条规则可视化防呆添加器 */}
              <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950/50 space-y-2">
                <div className="flex items-center space-x-1.5 text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                  <Plus size={13} className="text-sky-500" />
                  <span>单条规则可视化添加 (防呆选择器，避免拼写错误)</span>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center">
                  <div className="sm:col-span-3">
                    <select
                      value={newRuleType}
                      onChange={(e) => setNewRuleType(e.target.value)}
                      className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 font-medium cursor-pointer"
                    >
                      <option value="DOMAIN-SUFFIX">DOMAIN-SUFFIX (域名后缀)</option>
                      <option value="DOMAIN-KEYWORD">DOMAIN-KEYWORD (域名关键词)</option>
                      <option value="DOMAIN">DOMAIN (完全匹配)</option>
                      <option value="IP-CIDR">IP-CIDR (IP网段)</option>
                      <option value="GEOIP">GEOIP (地理IP)</option>
                      <option value="GEOSITE">GEOSITE (预设域名集合)</option>
                      <option value="RULE-SET">RULE-SET (远端规则集)</option>
                      <option value="MATCH">MATCH (最终兜底)</option>
                    </select>
                  </div>

                  <div className="sm:col-span-4">
                    <input
                      value={newRulePayload}
                      onChange={(e) => setNewRulePayload(e.target.value)}
                      disabled={newRuleType === 'MATCH'}
                      placeholder={
                        newRuleType === 'MATCH'
                          ? 'MATCH 无需填写载荷'
                          : newRuleType === 'GEOIP'
                          ? '例如: CN / US'
                          : newRuleType === 'IP-CIDR'
                          ? '例如: 149.154.160.0/20'
                          : '例如: openai.com'
                      }
                      className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 disabled:opacity-40 font-mono"
                    />
                  </div>

                  <div className="sm:col-span-3">
                    <select
                      value={newRuleTarget}
                      onChange={(e) => setNewRuleTarget(e.target.value)}
                      className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 font-medium cursor-pointer"
                    >
                      <optgroup label="内置核心动作">
                        <option value="DIRECT">DIRECT (直连)</option>
                        <option value="REJECT">REJECT (拦截)</option>
                      </optgroup>
                      <optgroup label="现有策略组">
                        {groups
                          .filter((g) => g.name.trim())
                          .map((g) => (
                            <option key={g.name} value={g.name}>
                              {g.name}
                            </option>
                          ))}
                      </optgroup>
                    </select>
                  </div>

                  <div className="sm:col-span-2">
                    <button
                      type="button"
                      onClick={handleAddSingleRule}
                      className="w-full px-3 py-1.5 rounded bg-sky-600 hover:bg-sky-500 text-white font-medium text-xs transition cursor-pointer shadow-xs flex items-center justify-center space-x-1"
                    >
                      <Plus size={12} />
                      <span>添加到表</span>
                    </button>
                  </div>
                </div>
              </div>

              {/* 实时防呆检测告警条（Linter） */}
              {ruleLinterIssues.length > 0 && (
                <div className="p-3 rounded-lg border border-amber-300 dark:border-amber-700/80 bg-amber-50 dark:bg-amber-950/30 space-y-2">
                  <div className="flex items-center space-x-1.5 text-xs font-semibold text-amber-900 dark:text-amber-200">
                    <AlertCircle size={14} className="text-amber-600 dark:text-amber-400 shrink-0" />
                    <span>检测到 {ruleLinterIssues.length} 处分流规则目标在策略组中不存在（客户端订阅解析将报错）：</span>
                  </div>
                  <div className="space-y-1.5 max-h-36 overflow-y-auto">
                    {ruleLinterIssues.map((issue, idx) => (
                      <div
                        key={idx}
                        className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1 rounded bg-white dark:bg-slate-900 border border-amber-200 dark:border-amber-800/80 text-xs"
                      >
                        <span className="font-mono text-slate-700 dark:text-slate-300">
                          第 {issue.lineNumber} 行: <span className="font-semibold text-rose-600 dark:text-rose-400">{issue.lineText}</span>
                        </span>
                        <button
                          type="button"
                          onClick={() => handleAutoCreateMissingGroup(issue.target)}
                          className="px-2 py-0.5 rounded bg-amber-100 dark:bg-amber-900/60 hover:bg-amber-200 dark:hover:bg-amber-800/80 text-amber-900 dark:text-amber-200 text-[11px] font-medium transition cursor-pointer flex items-center space-x-1"
                        >
                          <Plus size={11} />
                          <span>一键创建「{issue.target}」专属测速组</span>
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* 沉浸式自由规则代码编辑器 */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs px-1">
                  <div className="flex items-center space-x-2">
                    <Code2 size={13} className="text-sky-500" />
                    <span className="font-bold text-slate-800 dark:text-slate-200">
                      分流规则代码区 (按顺序自上而下匹配生效)
                    </span>
                    <span className="text-[11px] text-slate-500 font-mono">
                      (共 {parsedRules.length} 行)
                    </span>
                  </div>

                  {/* 语法快捷插入按钮 */}
                  <div className="flex flex-wrap items-center gap-1 text-[10px] font-mono">
                    <span className="text-slate-400 font-sans">插入语法:</span>
                    {[
                      'DOMAIN-SUFFIX',
                      'DOMAIN-KEYWORD',
                      'IP-CIDR',
                      'GEOIP',
                      'GEOSITE',
                      'RULE-SET',
                      'MATCH',
                    ].map((syntax) => (
                      <button
                        key={syntax}
                        type="button"
                        onClick={() =>
                          insertRuleSnippet(
                            syntax === 'MATCH'
                              ? `MATCH,${selectedQuickTarget}`
                              : `${syntax},example.com,${selectedQuickTarget}`
                          )
                        }
                        className="px-1.5 py-0.2 rounded bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-300 transition cursor-pointer"
                      >
                        {syntax}
                      </button>
                    ))}
                  </div>
                </div>

                <textarea
                  value={rulesText}
                  onChange={(e) => setRulesText(e.target.value)}
                  spellCheck={false}
                  placeholder={`DOMAIN-SUFFIX,openai.com,🤖 OpenAI/AI\nDOMAIN-SUFFIX,youtube.com,📺 海外流媒体\nDOMAIN-SUFFIX,cn,DIRECT\nGEOIP,CN,DIRECT\nMATCH,节点选择`}
                  className="w-full min-h-[360px] bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 focus:ring-1 focus:ring-sky-500 transition resize-y leading-relaxed shadow-xs"
                />

                <div className="text-[10px] text-slate-500 dark:text-slate-400 flex items-center justify-between px-1">
                  <span>
                    标准格式：类型,载荷,目标策略组（目标必须与上面策略组名称或 DIRECT / REJECT 一致）
                  </span>
                  <span>MATCH 为最后兜底规则，格式为 MATCH,目标策略组</span>
                </div>
              </div>
            </div>
          )}

          {/* ==================== 3. 远端规则集视图 ==================== */}
          {activeTab === 'providers' && (
            <div className="space-y-3">
              {/* 规则集防呆模板载入工具栏 */}
              <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex items-center space-x-1.5 text-slate-700 dark:text-slate-300 font-semibold">
                  <Globe size={14} className="text-sky-500" />
                  <span>常用远端规则集一键载入 (防手输链接错误):</span>
                </div>

                <select
                  value=""
                  onChange={(e) => {
                    const preset = PRESET_PROVIDERS.find((p) => p.name === e.target.value);
                    if (preset) {
                      setProviders((prev) => [
                        ...prev,
                        {
                          name: preset.name,
                          type: preset.type,
                          behavior: preset.behavior,
                          format: preset.format,
                          url: preset.url,
                          lazy: true,
                          interval: 86400,
                        },
                      ]);
                    }
                  }}
                  className="px-2.5 py-1 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-sky-700 dark:text-sky-300 font-medium outline-none cursor-pointer shadow-xs"
                >
                  <option value="">➕ 从常用规则集模板一键载入...</option>
                  {PRESET_PROVIDERS.map((p) => (
                    <option key={p.name} value={p.name}>
                      {p.label}
                    </option>
                  ))}
                </select>
              </div>

              {providers.length === 0 && (
                <div className="text-center py-10 bg-slate-50 dark:bg-slate-950/30 border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
                  <p className="text-xs text-slate-600 dark:text-slate-400">
                    暂未添加规则集。规则集用于在分流规则中使用 RULE-SET 引用外部庞大的去广告或代理规则集。
                  </p>
                  <button
                    onClick={() => setProviders([emptyProvider()])}
                    className="mt-3 px-3 py-1.5 rounded-lg bg-sky-600 text-white text-xs font-medium hover:bg-sky-500 transition inline-flex items-center space-x-1 shadow-sm"
                  >
                    <Plus size={12} />
                    <span>添加空白规则集</span>
                  </button>
                </div>
              )}

              {providers.length > 0 && (
                <div className="space-y-2">
                  {providers.map((p, i) => (
                    <div
                      key={i}
                      className="bg-white dark:bg-slate-950/50 border border-slate-200 dark:border-slate-800 rounded-lg p-3 space-y-2.5 shadow-sm"
                    >
                      <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center">
                        <div className="sm:col-span-4">
                          <input
                            value={p.name}
                            onChange={(e) => patchProvider(i, { name: e.target.value })}
                            placeholder="规则集名称（RULE-SET 引用名）"
                            className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 font-medium"
                          />
                        </div>

                        <div className="sm:col-span-2">
                          <select
                            value={p.behavior || 'classical'}
                            onChange={(e) =>
                              patchProvider(i, {
                                behavior: e.target.value as RuleProviderDef['behavior'],
                              })
                            }
                            className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500"
                          >
                            <option value="classical">classical</option>
                            <option value="domain">domain</option>
                            <option value="ipcidr">ipcidr</option>
                          </select>
                        </div>

                        <div className="sm:col-span-2">
                          <select
                            value={p.format || 'yaml'}
                            onChange={(e) =>
                              patchProvider(i, {
                                format: e.target.value as RuleProviderDef['format'],
                              })
                            }
                            className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500"
                          >
                            <option value="yaml">yaml</option>
                            <option value="text">text</option>
                            <option value="mrs">mrs</option>
                          </select>
                        </div>

                        <div className="sm:col-span-2 flex items-center">
                          <label className="flex items-center space-x-1.5 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={p.lazy ?? true}
                              onChange={(e) => patchProvider(i, { lazy: e.target.checked })}
                              className="accent-sky-500 rounded"
                            />
                            <span>懒加载 (lazy)</span>
                          </label>
                        </div>

                        <div className="sm:col-span-2 flex justify-end">
                          <button
                            type="button"
                            onClick={() => setProviders((prev) => prev.filter((_, idx) => idx !== i))}
                            className="p-1 rounded text-slate-400 hover:text-rose-500 transition cursor-pointer"
                          >
                            <Trash2 size={13} />
                          </button>
                        </div>
                      </div>

                      <div className="grid grid-cols-1 sm:grid-cols-12 gap-2">
                        <div className="sm:col-span-9">
                          <input
                            value={p.url || ''}
                            onChange={(e) => patchProvider(i, { url: e.target.value })}
                            placeholder="规则集远端下载地址 (https://...)"
                            className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500"
                          />
                        </div>
                        <div className="sm:col-span-3">
                          <input
                            type="number"
                            min={0}
                            value={p.interval ?? 86400}
                            onChange={(e) =>
                              patchProvider(i, {
                                interval: Math.max(0, Number(e.target.value) || 0),
                              })
                            }
                            placeholder="更新间隔（秒）"
                            className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                          />
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* 校验告警展示 */}
          {savedWithWarnings && (
            <div className="text-xs text-amber-800 dark:text-amber-300 bg-amber-50 dark:bg-slate-900 border border-amber-200 dark:border-slate-800 rounded-lg px-3 py-2 font-medium">
              方案已保存，但检测到以下提示（请确认是否符合预期）：
            </div>
          )}

          {warnings.length > 0 && (
            <div className="space-y-1">
              <div className="text-[11px] font-semibold text-slate-700 dark:text-slate-400">
                校验提示（{warnings.length}）
              </div>
              <div className="max-h-28 overflow-y-auto space-y-1 rounded-lg border border-amber-200 dark:border-slate-800 bg-amber-50/50 dark:bg-slate-950 px-3 py-2">
                {warnings.map((w, idx) => (
                  <div
                    key={idx}
                    className="text-[11px] text-amber-800 dark:text-amber-300/90 break-all font-medium"
                  >
                    • {w}
                  </div>
                ))}
              </div>
            </div>
          )}

          {error && (
            <div className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-500/10 border border-rose-200 dark:border-rose-500/20 rounded-lg px-3 py-2 flex items-center space-x-2 font-medium">
              <AlertCircle size={14} className="text-rose-600 dark:text-rose-400 shrink-0" />
              <span>{error}</span>
            </div>
          )}
        </div>

        {/* 底部按钮栏 */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-slate-50/80 dark:bg-slate-900/90">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            {savedWithWarnings ? '关闭' : '取消'}
          </button>
          <div className="flex items-center space-x-2">
            <button
              onClick={handleValidate}
              disabled={validating || saving}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
            >
              {validating ? <Loader2 size={12} className="animate-spin text-sky-500" /> : null}
              <span>校验方案</span>
            </button>
            <button
              onClick={handleSubmit}
              disabled={saving || validating}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
            >
              {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
              <span>{saving ? '保存中...' : '保存方案'}</span>
            </button>
            {savedWithWarnings && (
              <button
                onClick={onClose}
                className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 transition cursor-pointer shadow-sm"
              >
                已保存，关闭
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
