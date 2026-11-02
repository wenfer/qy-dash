import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  Filter,
  Globe,
  Layers,
  Loader2,
  Plus,
  Save,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-react';
import {
  createSubProfile,
  updateSubProfile,
  validateSubProfile,
  apiFetch,
} from '../utils/api';
import { flagWithFallback } from '../utils/geo';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import type {
  ProxyGroupDef,
  RuleProviderDef,
  SubProfile,
  ServerWithStats,
} from '../types';
import {
  TEST_URL_PRESETS,
  type TestUrlPreset,
  type GroupTemplate,
} from '../constants/subPresets';
import { SubProfileGroupsTab } from './sub/SubProfileGroupsTab';
import { SubProfileRulesTab } from './sub/SubProfileRulesTab';
import { SubProfileProvidersTab } from './sub/SubProfileProvidersTab';
import { SubProfileUrlTestPickerModal } from './sub/SubProfileUrlTestPickerModal';

interface SubProfileFormProps {
  profile: SubProfile | null;
  onClose: () => void;
  onSaved: (closeModal?: boolean) => void;
  servers?: ServerWithStats[];
}

type SectionTab = 'groups' | 'rules' | 'providers';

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

const defaultGroups = (): ProxyGroupDef[] => [
  {
    name: '节点选择',
    type: 'select',
    includes: ['自动测速', '自建节点', 'DIRECT'],
    filter: '',
    exclude: '',
    protocols: [],
    regions: [],
  },
  {
    name: '自建节点',
    type: 'select',
    only_self_built: true,
    includes: [],
    filter: '',
    exclude: '',
    protocols: [],
    regions: [],
  },
  {
    name: '自动测速',
    type: 'url-test',
    url: 'http://www.gstatic.com/generate_204',
    includes: [],
    filter: '',
    exclude: '',
    protocols: [],
    regions: [],
    interval: 300,
    tolerance: 50,
  },
];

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
  const nameInputRef = useRef<HTMLInputElement>(null);
  const [activeTab, setActiveTab] = useState<SectionTab>('groups');
  const [groupSearchQuery, setGroupSearchQuery] = useState('');

  const [name, setName] = useState(profile?.name || '');
  const [description, setDescription] = useState(profile?.description || '');
  const [groups, setGroups] = useState<ProxyGroupDef[]>(() => {
    const raw = profile?.groups?.length ? profile.groups : defaultGroups();
    return raw.map((g) => ({
      ...g,
      includes: (g.includes || []).map((inc) =>
        inc === '直连' ? 'DIRECT' : inc === '拒绝' || inc === '拦截' ? 'REJECT' : inc
      ),
    }));
  });
  const [providers, setProviders] = useState<RuleProviderDef[]>(profile?.rule_providers || []);
  const [rulesText, setRulesText] = useState(() => {
    const raw = profile?.rules || [];
    return raw
      .map((r) => {
        const parts = r.split(',');
        if (parts.length >= 2) {
          const lastIdx = parts.length - 1;
          const target = parts[lastIdx].trim();
          if (target === '直连') {
            parts[lastIdx] = 'DIRECT';
            return parts.join(',');
          } else if (target === '拒绝' || target === '拦截') {
            parts[lastIdx] = 'REJECT';
            return parts.join(',');
          }
        }
        return r;
      })
      .join('\n');
  });

  // 自建节点探测与列表
  const [showAllSelfNodes, setShowAllSelfNodes] = useState(false);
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
    return loadedServers.flatMap((s) => {
      const proxyNodes = s.nodes && s.nodes.length > 0 ? s.nodes : s.node ? [s.node] : [];
      const cc = (s.server.country_code || '').toUpperCase();
      return proxyNodes
        .filter((n) => n && n.share_link)
        .map((n) => {
          const protoSuffix =
            n.protocol === 'vless_reality'
              ? '[VLESS-REALITY]'
              : n.protocol === 'hysteria2'
              ? '[HYSTERIA2]'
              : n.protocol
              ? `[${n.protocol.toUpperCase()}]`
              : '';

          let linkName = '';
          if (n.share_link && n.share_link.includes('#')) {
            try {
              linkName = decodeURIComponent(n.share_link.split('#')[1].replace(/\+/g, ' ')).trim();
            } catch {
              linkName = n.share_link.split('#')[1].replace(/\+/g, ' ').trim();
            }
          }
          const standardPrefixName = cc ? `${cc}-${s.server.name}` : s.server.name;
          const backendNodeName =
            linkName ||
            (protoSuffix && !standardPrefixName.includes(protoSuffix)
              ? `${standardPrefixName} ${protoSuffix}`
              : standardPrefixName);
          const bracketName = `[${cc || 'XX'}] ${s.server.name}${protoSuffix ? ' ' + protoSuffix : ''}`;

          return {
            id: `${s.server.id}-${n.id || n.protocol}`,
            name: backendNodeName,
            host: s.server.host,
            countryCode: cc,
            flag: flagWithFallback(cc),
            port: n.listen_port,
            protocol: n.protocol,
            isRunning: n.is_running,
            formattedNames: [
              backendNodeName,
              bracketName,
              standardPrefixName,
              s.server.name,
              s.server.host,
            ],
          };
        });
    });
  }, [loadedServers]);

  // 生成精确匹配所有自建节点的组合正则
  const selfBuiltRegex = useMemo(() => {
    if (selfBuiltNodes.length === 0) return '(?i)自建|vless|hysteria2|hy2';
    const escapedNames = selfBuiltNodes
      .map((n) => n.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
      .concat(selfBuiltNodes.map((n) => n.host.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')))
      .filter(Boolean);
    return `(?i)(${escapedNames.join('|')}|自建|VLESS|HYSTERIA2|HY2)`;
  }, [selfBuiltNodes]);

  // 策略组展开与高级设置状态
  const [expandedGroupIndices, setExpandedGroupIndices] = useState<Set<number>>(() => {
    if (!profile?.groups?.length || profile.groups.length <= 3) {
      return new Set([0, 1, 2]);
    }
    return new Set([0]);
  });
  const [showAdvancedInGroup, setShowAdvancedInGroup] = useState<Set<number>>(new Set());

  // URL-TEST 探针库选择弹窗状态
  const [pickerGroupIndex, setPickerGroupIndex] = useState<number | null>(null);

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

  // ---- 策略组管理动作 ----
  const patchGroup = (index: number, patch: Partial<ProxyGroupDef>) => {
    setGroups((prev) => prev.map((g, i) => (i === index ? { ...g, ...patch } : g)));
  };

  const addGroup = (initial?: Partial<ProxyGroupDef>) => {
    setGroups((prev) => [...prev, { ...emptyGroup(), ...initial }]);
    setExpandedGroupIndices((prev) => new Set([...prev, groups.length]));
  };

  const removeGroup = (index: number) => {
    setGroups((prev) => prev.filter((_, i) => i !== index));
    setExpandedGroupIndices((prev) => {
      const next = new Set<number>();
      prev.forEach((i) => {
        if (i < index) next.add(i);
        else if (i > index) next.add(i - 1);
      });
      return next;
    });
  };

  const moveGroup = (index: number, direction: -1 | 1) => {
    const target = index + direction;
    if (target < 0 || target >= groups.length) return;
    setGroups((prev) => {
      const next = [...prev];
      const tmp = next[index];
      next[index] = next[target];
      next[target] = tmp;
      return next;
    });
  };

  const applyTemplateToGroup = (index: number, tmpl: GroupTemplate) => {
    const isSelfBuilt =
      tmpl.only_self_built ||
      tmpl.name === '自建节点' ||
      tmpl.name === '自建专属组' ||
      tmpl.filter === '__SELF_BUILT__';
    patchGroup(index, {
      name: tmpl.name,
      type: tmpl.type,
      only_self_built: isSelfBuilt,
      url: tmpl.url || 'http://www.gstatic.com/generate_204',
      filter: isSelfBuilt ? '' : (tmpl.filter || ''),
      includes: tmpl.includes || [],
      exclude_songzhong: tmpl.exclude_songzhong ?? false,
      exclude_invalid: tmpl.exclude_invalid ?? false,
      interval: tmpl.interval || 300,
      tolerance: tmpl.tolerance || 50,
    });
  };

  // ---- 远端规则集管理 ----
  const patchProvider = (index: number, patch: Partial<RuleProviderDef>) => {
    setProviders((prev) => prev.map((p, i) => (i === index ? { ...p, ...patch } : p)));
  };

  // ---- 一键智能方案 ----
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
        includes: ['自动测速', '自建节点', 'Google', 'OpenAI/AI', '海外流媒体', 'Telegram', 'DIRECT'],
        filter: '',
      },
      {
        name: '自建节点',
        type: 'select',
        only_self_built: true,
        includes: [],
        filter: '',
      },
      {
        name: 'Google',
        type: 'select',
        includes: [],
        filter: '',
        exclude_songzhong: true,
        exclude_invalid: true,
      },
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
      'DOMAIN-SUFFIX,google.com,Google',
      'DOMAIN-SUFFIX,google.com.hk,Google',
      'DOMAIN-KEYWORD,google,Google',
      'DOMAIN-KEYWORD,gmail,Google',
      'DOMAIN-SUFFIX,openai.com,OpenAI/AI',
      'DOMAIN-SUFFIX,chatgpt.com,OpenAI/AI',
      'DOMAIN-SUFFIX,anthropic.com,OpenAI/AI',
      'DOMAIN-SUFFIX,claude.ai,OpenAI/AI',
      'DOMAIN-KEYWORD,openai,OpenAI/AI',
      'DOMAIN-SUFFIX,youtube.com,海外流媒体',
      'DOMAIN-SUFFIX,googlevideo.com,海外流媒体',
      'DOMAIN-SUFFIX,netflix.com,海外流媒体',
      'DOMAIN-SUFFIX,nflxvideo.net,海外流媒体',
      'DOMAIN-SUFFIX,spotify.com,海外流媒体',
      'DOMAIN-SUFFIX,t.me,Telegram',
      'DOMAIN-SUFFIX,telegram.org,Telegram',
      'IP-CIDR,91.108.4.0/22,Telegram,no-resolve',
      'IP-CIDR,149.154.160.0/20,Telegram,no-resolve',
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
        only_self_built: true,
        includes: [],
        filter: '',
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

  // 一键配齐网站专属 URL-TEST 架构
  const handleAutoSetupWebsiteUrlTest = () => {
    const existingGroupNames = new Set(groups.map((g) => g.name.trim()));
    const groupsToAdd: ProxyGroupDef[] = [];

    if (!existingGroupNames.has('OpenAI/AI') && !existingGroupNames.has('OpenAI')) {
      groupsToAdd.push({
        name: 'OpenAI/AI',
        type: 'url-test',
        url: 'https://chatgpt.com/cdn-cgi/trace',
        includes: ['自建节点'],
        filter: '(?i)美|US|United States|日本|JP|Singapore|SG|狮城',
        exclude_songzhong: true,
        exclude_invalid: true,
        interval: 300,
        tolerance: 50,
      });
    }

    if (!existingGroupNames.has('海外流媒体') && !existingGroupNames.has('流媒体')) {
      groupsToAdd.push({
        name: '海外流媒体',
        type: 'url-test',
        url: 'https://www.youtube.com/generate_204',
        includes: [],
        filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
        exclude_songzhong: true,
        exclude_invalid: true,
        interval: 300,
        tolerance: 50,
      });
    }

    if (!existingGroupNames.has('Telegram')) {
      groupsToAdd.push({
        name: 'Telegram',
        type: 'url-test',
        url: 'https://web.telegram.org',
        includes: [],
        filter: '(?i)新加坡|SG|香港|HK|日本|JP|美|US',
        interval: 300,
        tolerance: 50,
      });
    }

    if (!existingGroupNames.has('Google') && !existingGroupNames.has('Google 国际')) {
      groupsToAdd.push({
        name: 'Google',
        type: 'select',
        includes: [],
        filter: '',
        exclude_songzhong: true,
        exclude_invalid: true,
      });
    }

    if (groupsToAdd.length > 0) {
      setGroups((prev) => [...prev, ...groupsToAdd]);
    }

    const googleTarget = existingGroupNames.has('Google 国际') ? 'Google 国际' : 'Google';
    const aiTarget = existingGroupNames.has('OpenAI') ? 'OpenAI' : 'OpenAI/AI';
    const mediaTarget = existingGroupNames.has('流媒体') ? '流媒体' : '海外流媒体';
    const tgTarget = 'Telegram';

    const rulesToAppend = [
      `DOMAIN-SUFFIX,google.com,${googleTarget}`,
      `DOMAIN-SUFFIX,google.com.hk,${googleTarget}`,
      `DOMAIN-KEYWORD,google,${googleTarget}`,
      `DOMAIN-KEYWORD,gmail,${googleTarget}`,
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

    setRulesText((prev) => (prev ? `${prev}\n${rulesToAppend.join('\n')}` : rulesToAppend.join('\n')));
  };

  // 快捷创建规则中缺失的目标策略组
  const handleAutoCreateMissingGroup = (targetName: string) => {
    let matchedPreset: TestUrlPreset | undefined;
    const lower = targetName.toLowerCase();
    if (lower.includes('google')) {
      addGroup({
        name: targetName,
        type: 'select',
        includes: [],
        filter: '',
        exclude_songzhong: true,
        exclude_invalid: true,
      });
      return;
    }

    if (lower.includes('openai') || lower.includes('chatgpt') || lower.includes('ai')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'openai-trace');
    } else if (lower.includes('youtube') || lower.includes('netflix') || lower.includes('流媒体')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'youtube-generate');
    } else if (lower.includes('telegram') || lower.includes('tg')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'telegram-web');
    } else if (lower.includes('github')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'github-web');
    }

    addGroup({
      name: targetName,
      type: 'url-test',
      url: matchedPreset ? matchedPreset.url : 'http://www.gstatic.com/generate_204',
      includes: [],
      filter: '',
      interval: 300,
      tolerance: 50,
    });
  };

  // ---- 提交与校验 Payload ----
  const parsedRules = useMemo(() => {
    return rulesText
      .split('\n')
      .map((r) => r.trim())
      .filter(Boolean);
  }, [rulesText]);

  const buildPayload = () => ({
    name: name.trim(),
    description: description.trim(),
    groups: groups.map((g) => {
      const isGoogle = g.name.toLowerCase().includes('google');
      return {
        ...g,
        name: g.name.trim(),
        type: isGoogle ? 'select' : g.type,
        includes: isGoogle
          ? []
          : (g.includes || [])
              .map((s) => s.trim())
              .filter(Boolean)
              .map((s) => (s === '直连' ? 'DIRECT' : s === '拒绝' || s === '拦截' ? 'REJECT' : s)),
        exclude_songzhong: isGoogle ? true : g.exclude_songzhong,
        exclude_invalid: isGoogle ? true : g.exclude_invalid,
        protocols: (g.protocols || []).filter(Boolean),
        regions: (g.regions || []).filter(Boolean),
      };
    }),
    rules: parsedRules.map((r) => {
      const parts = r.split(',');
      if (parts.length >= 2) {
        const lastIdx = parts.length - 1;
        const target = parts[lastIdx].trim();
        if (target === '直连') {
          parts[lastIdx] = 'DIRECT';
          return parts.join(',');
        } else if (target === '拒绝' || target === '拦截') {
          parts[lastIdx] = 'REJECT';
          return parts.join(',');
        }
      }
      return r;
    }),
    rule_providers: providers.map((p) => ({ ...p, name: p.name.trim() })),
  });

  // ---- 智能定位报错项与聚焦 ----
  const focusErrorItem = (errorMessage: string, localGroupErrors?: Map<number, string>) => {
    if (!errorMessage) return;

    // 1. 方案名称错误（空名称或后端返回方案名称错误）
    if (
      !name.trim() ||
      errorMessage.includes('方案名称') ||
      errorMessage.includes('请填写方案名称') ||
      errorMessage.includes('分流规则名称')
    ) {
      setTimeout(() => {
        nameInputRef.current?.focus();
        nameInputRef.current?.select();
        nameInputRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      }, 50);
      return;
    }

    // 2. 分流规则错误（单条规则为空、语法错误、未定义目标策略组、未定义规则集等）
    const ruleMatch = errorMessage.match(/第\s*(\d+)\s*条(?:分流)?规则/);
    if (
      ruleMatch ||
      errorMessage.includes('分流规则') ||
      errorMessage.includes('规则「') ||
      errorMessage.includes('规则语法错误')
    ) {
      const ruleNum = ruleMatch ? parseInt(ruleMatch[1], 10) : 1;
      setActiveTab('rules');
      setTimeout(() => {
        const textarea = document.getElementById('sub-profile-rules-textarea') as HTMLTextAreaElement | null;
        if (!textarea) return;

        textarea.scrollIntoView({ behavior: 'smooth', block: 'center' });
        textarea.focus();

        const lines = rulesText.split('\n');
        let nonBlankCount = 0;
        let targetLineIdx = 0;
        for (let i = 0; i < lines.length; i++) {
          if (lines[i].trim() !== '') {
            nonBlankCount++;
            if (nonBlankCount === ruleNum) {
              targetLineIdx = i;
              break;
            }
          }
        }

        let startOffset = 0;
        for (let i = 0; i < targetLineIdx; i++) {
          startOffset += lines[i].length + 1;
        }
        const endOffset = startOffset + lines[targetLineIdx].length;

        try {
          textarea.setSelectionRange(startOffset, endOffset);
        } catch {}

        const lineHeight = 20;
        textarea.scrollTop = Math.max(0, targetLineIdx * lineHeight - textarea.clientHeight / 2);
      }, 80);
      return;
    }

    // 3. 远端规则集错误
    const providerIndexMatch = errorMessage.match(/第\s*(\d+)\s*个规则集/);
    const providerNameMatch = errorMessage.match(/规则集(?:名)?[「"']([^」"']+)「?/);
    if (providerIndexMatch || providerNameMatch || errorMessage.includes('规则集')) {
      let targetProviderIndex = 0;
      if (providerIndexMatch) {
        targetProviderIndex = Math.max(0, parseInt(providerIndexMatch[1], 10) - 1);
      } else if (providerNameMatch) {
        const pName = providerNameMatch[1].trim();
        const found = providers.findIndex((p) => p.name.trim() === pName);
        if (found !== -1) targetProviderIndex = found;
      }

      if (targetProviderIndex >= providers.length && providers.length > 0) {
        targetProviderIndex = providers.length - 1;
      }

      setActiveTab('providers');
      setTimeout(() => {
        const cardEl = document.getElementById(`sub-profile-provider-${targetProviderIndex}`);
        cardEl?.scrollIntoView({ behavior: 'smooth', block: 'center' });

        const isUrlErr = errorMessage.includes('URL') || errorMessage.includes('url');
        const inputId = isUrlErr
          ? `sub-profile-provider-${targetProviderIndex}-url`
          : `sub-profile-provider-${targetProviderIndex}-name`;
        const inputEl = document.getElementById(inputId) as HTMLInputElement | null;
        inputEl?.focus();
        inputEl?.select();
      }, 80);
      return;
    }

    // 4. 策略组错误（本地防呆、重复名、内置策略冲突、非法类型、成环、未定义包含等）
    let targetGroupIndex = -1;
    if (localGroupErrors && localGroupErrors.size > 0) {
      targetGroupIndex = Array.from(localGroupErrors.keys())[0];
    } else {
      const groupIndexMatch = errorMessage.match(/第\s*(\d+)\s*个策略组/);
      if (groupIndexMatch) {
        targetGroupIndex = Math.max(0, parseInt(groupIndexMatch[1], 10) - 1);
      } else {
        const groupNameMatch = errorMessage.match(/(?:策略组|链式代理组)(?:名)?[「"']([^」"']+)「?/);
        if (groupNameMatch) {
          const gName = groupNameMatch[1].trim();
          const found = groups.findIndex((g) => g.name.trim() === gName);
          if (found !== -1) targetGroupIndex = found;
        } else if (errorMessage.includes('策略组引用成环')) {
          const cycleMatch = errorMessage.match(/[：:]\s*([^\s->]+)/);
          if (cycleMatch) {
            const cycleName = cycleMatch[1].trim();
            const found = groups.findIndex((g) => g.name.trim() === cycleName);
            if (found !== -1) targetGroupIndex = found;
          }
        }

        // 兜底：如果还没匹配到，检查是否有任一组名直接出现在错误文本中
        if (targetGroupIndex === -1 && (errorMessage.includes('策略组') || errorMessage.includes('策略'))) {
          const found = groups.findIndex((g) => g.name && errorMessage.includes(g.name));
          if (found !== -1) targetGroupIndex = found;
          else if (groups.length > 0) targetGroupIndex = 0;
        }
      }
    }

    if (targetGroupIndex >= 0 && targetGroupIndex < groups.length) {
      setGroupSearchQuery('');
      setActiveTab('groups');
      setExpandedGroupIndices((prev) => new Set(prev).add(targetGroupIndex));

      const isFilterErr = errorMessage.includes('filter 正则') || errorMessage.includes('filter');
      const isExcludeErr = errorMessage.includes('exclude 正则') || errorMessage.includes('exclude');
      if (isFilterErr || isExcludeErr) {
        setShowAdvancedInGroup((prev) => new Set(prev).add(targetGroupIndex));
      }

      setTimeout(() => {
        const cardEl = document.getElementById(`sub-profile-group-${targetGroupIndex}`);
        cardEl?.scrollIntoView({ behavior: 'smooth', block: 'center' });

        let inputId = `sub-profile-group-${targetGroupIndex}-name`;
        if (isFilterErr) inputId = `sub-profile-group-${targetGroupIndex}-filter`;
        else if (isExcludeErr) inputId = `sub-profile-group-${targetGroupIndex}-exclude`;

        const inputEl = document.getElementById(inputId) as HTMLInputElement | null;
        inputEl?.focus();
        inputEl?.select();
      }, 80);
    }
  };

  const handleValidate = async () => {
    setValidating(true);
    setError('');
    setSavedWithWarnings(false);
    try {
      const res = await validateSubProfile(buildPayload());
      setWarnings(res.warnings || []);
      if (res.error) {
        setError(res.error);
        focusErrorItem(res.error);
      } else {
        setError('');
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : '校验失败';
      setError(msg);
      focusErrorItem(msg);
    } finally {
      setValidating(false);
    }
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写方案名称');
      focusErrorItem('请填写方案名称');
      return;
    }
    if (groupNameErrors.size > 0) {
      setError('存在策略组名称重复或空白，请修正后提交');
      focusErrorItem('存在策略组名称重复或空白，请修正后提交', groupNameErrors);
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
      const msg = e instanceof Error ? e.message : '保存失败';
      setError(msg);
      focusErrorItem(msg, groupNameErrors);
    } finally {
      setSaving(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  return (
    <div
      className="fixed inset-0 z-[60] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-4xl w-full h-[90vh] max-h-[90vh] flex flex-col overflow-hidden shadow-lg">
        {/* 顶部标题与基础信息 */}
        <div className="px-5 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/50 flex flex-wrap items-center justify-between gap-3 shrink-0">
          <div className="flex items-center space-x-3 min-w-0 flex-1">
            <Layers size={18} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div className="flex flex-wrap items-center gap-2 min-w-0 flex-1">
              <input
                ref={nameInputRef}
                id="sub-profile-name-input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="方案名称（例如：全功能分流方案）*"
                className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-3 py-1.5 text-xs font-semibold text-slate-900 dark:text-white outline-none focus:border-sky-500 w-56 sm:w-64"
              />
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="方案备注（可选）"
                className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-3 py-1.5 text-xs text-slate-700 dark:text-slate-300 outline-none focus:border-sky-500 flex-1 min-w-[140px]"
              />
            </div>
          </div>

          <div className="flex items-center space-x-2">
            <button
              onClick={() => onClose()}
              className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* 自建节点概览横幅与一键助手（紧凑单行，自适应展开，不挤占主版面） */}
        <div className="px-5 py-2 bg-slate-50/90 dark:bg-slate-950/70 border-b border-slate-200 dark:border-slate-800 shrink-0 space-y-2">
          <div className="flex items-center justify-between gap-3 min-w-0">
            <div className="flex items-center gap-2 min-w-0 flex-1 overflow-hidden">
              <span className="text-xs font-semibold text-slate-700 dark:text-slate-300 shrink-0">
                自建节点:
              </span>
              {selfBuiltNodes.length > 0 ? (
                <div className="flex items-center gap-1.5 min-w-0 overflow-hidden">
                  <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-semibold shrink-0">
                    {selfBuiltNodes.length} 个运行就绪
                  </span>
                  <div className="hidden sm:flex items-center gap-1 overflow-hidden">
                    {selfBuiltNodes.slice(0, 3).map((n) => (
                      <span
                        key={n.id}
                        className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm text-2xs bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 shrink-0 truncate max-w-[130px]"
                        title={`主机: ${n.host} · 端口: ${n.port || '-'} · 状态: ${n.isRunning ? '运行中' : '未运行'}`}
                      >
                        <span className="select-none">{n.flag}</span>
                        <span className="truncate">{n.name}</span>
                      </span>
                    ))}
                  </div>
                  {selfBuiltNodes.length > 3 && (
                    <button
                      type="button"
                      onClick={() => setShowAllSelfNodes(!showAllSelfNodes)}
                      className="text-2xs text-sky-600 dark:text-sky-400 hover:text-sky-700 dark:hover:text-sky-300 font-medium px-1.5 py-0.5 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer shrink-0"
                    >
                      {showAllSelfNodes ? '收起节点清单 ▲' : `+${selfBuiltNodes.length - 3} 个更多 ▼`}
                    </button>
                  )}
                </div>
              ) : (
                <span className="text-slate-400 dark:text-slate-500 text-xs truncate">
                  暂无运行中的自建节点（部署后将自动识别）
                </span>
              )}
            </div>

            {/* 一键快捷方案助手 */}
            <div className="flex items-center space-x-1.5 shrink-0">
              <span className="text-xs text-slate-500 dark:text-slate-400 hidden lg:inline">
                一键预设:
              </span>
              <button
                type="button"
                onClick={loadStandardPreset}
                className="px-2.5 py-1 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium text-xs transition cursor-pointer flex items-center space-x-1"
                title="一键装载全套标准分流：OpenAI/流媒体/TG 专属测速组 + 各地区组 + 完整分流规则"
              >
                <Sparkles size={11} className="text-sky-500" />
                <span>双分流预设</span>
              </button>
              <button
                type="button"
                onClick={loadFallbackPreset}
                className="px-2.5 py-1 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium text-xs transition cursor-pointer flex items-center space-x-1"
                title="一键生成自建 VPS 为主力、机场备用的故障转移方案"
              >
                <ShieldCheck size={11} className="text-slate-500" />
                <span>自建优先</span>
              </button>
            </div>
          </div>

          {/* 展开的全部自建节点清单抽屉（带高度上限与内滚动，不撑爆主版面） */}
          {showAllSelfNodes && selfBuiltNodes.length > 0 && (
            <div className="p-2 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md max-h-28 overflow-y-auto flex flex-wrap gap-1.5 animate-in fade-in duration-150">
              {selfBuiltNodes.map((n) => (
                <span
                  key={n.id}
                  className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-sm text-2xs bg-slate-50 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
                  title={`主机: ${n.host} · 端口: ${n.port || '-'} · 状态: ${n.isRunning ? '运行中' : '未运行'}`}
                >
                  <span>{n.flag}</span>
                  <span className="font-medium">{n.name}</span>
                  <span className="text-2xs text-slate-400">({n.host})</span>
                </span>
              ))}
            </div>
          )}
        </div>

        {/* Tab 导航栏 */}
        <div className="flex items-center justify-between px-5 border-b border-slate-200 dark:border-slate-800 bg-slate-100/60 dark:bg-slate-950/40 shrink-0">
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
                className="text-xs text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white px-2 py-1 rounded-md bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 transition cursor-pointer"
              >
                {expandedGroupIndices.size === groups.length ? '全部折叠' : '全部展开'}
              </button>
              <button
                onClick={() => addGroup()}
                className="text-xs px-2.5 py-1 rounded-md bg-sky-600 hover:bg-sky-500 text-white transition flex items-center space-x-1 cursor-pointer font-medium"
              >
                <Plus size={12} />
                <span>添加策略组</span>
              </button>
            </div>
          )}

          {activeTab === 'providers' && (
            <button
              onClick={() => setProviders((prev) => [...prev, emptyProvider()])}
              className="text-xs px-2.5 py-1 rounded-md bg-sky-600 hover:bg-sky-500 text-white transition flex items-center space-x-1 cursor-pointer my-1.5 font-medium"
            >
              <Plus size={12} />
              <span>添加规则集</span>
            </button>
          )}
        </div>

        {/* 主体滚动区 */}
        <div className="p-4 sm:p-5 overflow-y-auto flex-1 min-h-0 space-y-3.5">
          {activeTab === 'groups' && (
            <SubProfileGroupsTab
              groups={groups}
              selfBuiltRegex={selfBuiltRegex}
              selfBuiltNodes={selfBuiltNodes}
              groupNameErrors={groupNameErrors}
              expandedGroupIndices={expandedGroupIndices}
              showAdvancedInGroup={showAdvancedInGroup}
              searchQuery={groupSearchQuery}
              onSearchQueryChange={setGroupSearchQuery}
              onToggleExpand={(idx) => {
                setExpandedGroupIndices((prev) => {
                  const next = new Set(prev);
                  if (next.has(idx)) next.delete(idx);
                  else next.add(idx);
                  return next;
                });
              }}
              onToggleAdvanced={(idx) => {
                setShowAdvancedInGroup((prev) => {
                  const next = new Set(prev);
                  if (next.has(idx)) next.delete(idx);
                  else next.add(idx);
                  return next;
                });
              }}
              onAddGroup={addGroup}
              onPatchGroup={patchGroup}
              onMoveGroup={moveGroup}
              onRemoveGroup={removeGroup}
              onApplyTemplate={applyTemplateToGroup}
              onOpenUrlTestPicker={(idx) => setPickerGroupIndex(idx)}
            />
          )}

          {activeTab === 'rules' && (
            <SubProfileRulesTab
              rulesText={rulesText}
              onChangeRulesText={setRulesText}
              groups={groups}
              onAutoSetupWebsiteUrlTest={handleAutoSetupWebsiteUrlTest}
              onAutoCreateMissingGroup={handleAutoCreateMissingGroup}
            />
          )}

          {activeTab === 'providers' && (
            <SubProfileProvidersTab
              providers={providers}
              onAddProvider={(p) => setProviders((prev) => [...prev, p || emptyProvider()])}
              onPatchProvider={patchProvider}
              onRemoveProvider={(idx) => setProviders((prev) => prev.filter((_, i) => i !== idx))}
            />
          )}

          {/* 校验告警展示 */}
          {savedWithWarnings && (
            <div className="text-xs text-slate-700 dark:text-slate-300 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-3 py-2 font-medium flex items-center space-x-1.5">
              <AlertTriangle size={14} className="text-amber-500 shrink-0" />
              <span>方案已保存，但检测到以下提示（请确认是否符合预期）：</span>
            </div>
          )}

          {warnings.length > 0 && (
            <div className="space-y-1">
              <div className="text-xs font-semibold text-slate-700 dark:text-slate-400">
                校验提示（{warnings.length}）
              </div>
              <div className="max-h-28 overflow-y-auto space-y-1 rounded-md border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 px-3 py-2">
                {warnings.map((w, idx) => (
                  <div
                    key={idx}
                    className="text-xs text-slate-700 dark:text-slate-300 break-all font-medium flex items-start space-x-1"
                  >
                    <span className="text-amber-500 font-bold shrink-0">•</span>
                    <span>{w}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* 悬浮报错气泡提示 (Floating Toast Bubble) */}
        {error && (
          <div
            className="absolute bottom-16 left-4 right-4 sm:left-auto sm:right-6 sm:max-w-lg z-40 bg-slate-900/95 dark:bg-slate-800/95 text-white border border-rose-500/80 rounded-lg p-3 shadow-2xl backdrop-blur-xs flex items-start justify-between gap-3 animate-in fade-in slide-in-from-bottom-2 duration-150"
            role="alert"
          >
            <div
              className="flex items-start space-x-2.5 min-w-0 flex-1 cursor-pointer select-none"
              onClick={() => focusErrorItem(error, groupNameErrors)}
              title="点击定位到报错项"
            >
              <AlertCircle size={16} className="text-rose-400 shrink-0 mt-0.5" />
              <div className="min-w-0 flex-1">
                <div className="text-xs font-semibold text-rose-300 mb-0.5 flex items-center space-x-1.5">
                  <span>保存 / 校验发现问题</span>
                </div>
                <div className="text-xs text-slate-200 leading-relaxed break-all font-mono">
                  {error}
                </div>
              </div>
            </div>

            <div className="flex items-center space-x-1.5 shrink-0 self-center">
              <button
                type="button"
                onClick={() => focusErrorItem(error, groupNameErrors)}
                className="px-2.5 py-1 rounded bg-rose-600 hover:bg-rose-500 text-white text-xs font-semibold transition cursor-pointer flex items-center space-x-1 shadow-xs"
                title="自动跳转并聚焦到报错项"
              >
                <span>定位</span>
                <span className="text-2xs">→</span>
              </button>
              <button
                type="button"
                onClick={() => setError('')}
                className="p-1 rounded text-slate-400 hover:text-white hover:bg-slate-700/60 transition cursor-pointer"
                title="关闭提示"
              >
                <X size={15} />
              </button>
            </div>
          </div>
        )}

        {/* 底部按钮栏 */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-slate-50/80 dark:bg-slate-900/90 shrink-0">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer"
          >
            {savedWithWarnings ? '关闭' : '取消'}
          </button>
          <div className="flex items-center space-x-2">
            <button
              onClick={handleValidate}
              disabled={validating || saving}
              className="px-3.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
            >
              {validating ? <Loader2 size={12} className="animate-spin text-sky-500" /> : null}
              <span>校验方案</span>
            </button>
            <button
              onClick={handleSubmit}
              disabled={saving || validating}
              className="px-4 py-1.5 rounded-md text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
            >
              {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
              <span>{saving ? '保存中...' : '保存方案'}</span>
            </button>
            {savedWithWarnings && (
              <button
                onClick={onClose}
                className="px-4 py-1.5 rounded-md text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 transition cursor-pointer"
              >
                已保存，关闭
              </button>
            )}
          </div>
        </div>

        {/* URL-TEST 探针库选择弹窗 */}
        <SubProfileUrlTestPickerModal
          isOpen={pickerGroupIndex !== null}
          onClose={() => setPickerGroupIndex(null)}
          currentUrl={pickerGroupIndex !== null ? groups[pickerGroupIndex]?.url : ''}
          onSelect={(preset) => {
            if (pickerGroupIndex !== null) {
              patchGroup(pickerGroupIndex, { url: preset.url });
            }
          }}
        />
      </div>
    </div>
  );
};
