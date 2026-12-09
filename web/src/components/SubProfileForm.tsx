import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Compass,
  Filter,
  Globe,
  Layers,
  Loader2,
  Plus,
  Save,
  Search,
  ShieldCheck,
  Sliders,
  X,
} from 'lucide-react';
import {
  createSubProfile,
  getSubProfiles,
  updateSubProfile,
  validateSubProfile,
  apiFetch,
} from '../utils/api';
import { flagWithFallback } from '../utils/geo';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { confirmAction } from '../utils/feedback';
import type {
  ConversionRule,
  NodePipelineConfig,
  ProxyGroupDef,
  RuleProviderDef,
  SubProfile,
  ServerWithStats,
} from '../types';
import {
  TEST_URL_PRESETS,
  type TestUrlPreset,
  type GroupTemplate,
  GROUP_TYPE_COLORS,
} from '../constants/subPresets';
import { SubProfileGroupsTab } from './sub/SubProfileGroupsTab';
import { SubProfileRulesTab } from './sub/SubProfileRulesTab';
import { SubProfileProvidersTab } from './sub/SubProfileProvidersTab';
import { SubProfilePipelineTab } from './sub/SubProfilePipelineTab';
import { SubProfileGroupModal } from './sub/SubProfileGroupModal';

interface SubProfileFormProps {
  profile: SubProfile | null;
  defaultRule?: ConversionRule | null;
  onClose?: () => void;
  onSaved: (closeModal?: boolean) => void;
  servers?: ServerWithStats[];
  isEmbedded?: boolean;
}

type SectionTab = 'pipeline' | 'groups' | 'rules' | 'providers';

function defaultNodePipeline(
  profile?: SubProfile | null,
  fallbackRule?: ConversionRule | null
): NodePipelineConfig {
  if (profile?.node_pipeline) {
    return {
      include_keywords: profile.node_pipeline.include_keywords || '',
      exclude_keywords: profile.node_pipeline.exclude_keywords || '',
      protocols: profile.node_pipeline.protocols || '',
      filter_expired: profile.node_pipeline.filter_expired ?? true,
      filter_invalid: profile.node_pipeline.filter_invalid ?? true,
      filter_emoji: profile.node_pipeline.filter_emoji ?? true,
      dedup_by: profile.node_pipeline.dedup_by || 'full_link',
      rename_template: profile.node_pipeline.rename_template || '',
      keep_original_name: profile.node_pipeline.keep_original_name ?? false,
      sort_by: profile.node_pipeline.sort_by || 'region',
      max_nodes: profile.node_pipeline.max_nodes ?? 0,
      embed_local_nodes: profile.node_pipeline.embed_local_nodes ?? true,
      dialer_proxy: profile.node_pipeline.dialer_proxy || '',
    };
  }
  if (fallbackRule) {
    return {
      include_keywords: fallbackRule.include_keywords || '',
      exclude_keywords: fallbackRule.exclude_keywords || '',
      protocols: fallbackRule.protocols || '',
      filter_expired: fallbackRule.filter_expired ?? true,
      filter_invalid: fallbackRule.filter_invalid ?? true,
      filter_emoji: fallbackRule.filter_emoji ?? true,
      dedup_by: fallbackRule.dedup_by || 'full_link',
      rename_template: fallbackRule.rename_template || '',
      keep_original_name: fallbackRule.keep_original_name ?? false,
      sort_by: fallbackRule.sort_by || 'region',
      max_nodes: fallbackRule.max_nodes ?? 0,
      embed_local_nodes: fallbackRule.embed_local_nodes ?? true,
      dialer_proxy: fallbackRule.dialer_proxy || '',
    };
  }
  return {
    include_keywords: '',
    exclude_keywords: '',
    protocols: '',
    filter_expired: true,
    filter_invalid: true,
    filter_emoji: true,
    dedup_by: 'full_link',
    rename_template: '',
    keep_original_name: false,
    sort_by: 'region',
    max_nodes: 0,
    embed_local_nodes: true,
    dialer_proxy: '',
  };
}

const emptyGroup = (): ProxyGroupDef => ({
  name: '',
  type: 'url-test',
  includes: [],
  filter: '',
  exclude: '',
  protocols: [],
  regions: [],
  exclude_invalid: true,
  url: 'http://www.gstatic.com/generate_204',
  interval: 300,
  tolerance: 50,
});

const defaultGroups = (): ProxyGroupDef[] => [
  {
    name: '节点选择',
    type: 'select',
    includes: [],
    filter: '',
    exclude: '',
    protocols: [],
    regions: [],
    exclude_invalid: true,
  },
  {
    name: '前置节点',
    type: 'select',
    includes: [],
    filter: '',
    exclude: '',
    protocols: [],
    regions: [],
    exclude_invalid: true,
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
    exclude_invalid: true,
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
  defaultRule = null,
  onClose,
  onSaved,
  servers,
  isEmbedded = false,
}) => {
  const nameInputRef = useRef<HTMLInputElement>(null);
  const [activeTab, setActiveTab] = useState<SectionTab>('groups');
  const [groupSearchQuery, setGroupSearchQuery] = useState('');

  const [name, setName] = useState(profile?.name || (isEmbedded ? '全局分流规则' : ''));
  const [description, setDescription] = useState(profile?.description || (isEmbedded ? '全局策略组与路由规则配置' : ''));
  const [pipeline, setPipeline] = useState<NodePipelineConfig>(() =>
    defaultNodePipeline(profile, defaultRule)
  );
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

  // 同步外部 profile 属性更新（防初次挂载时 profile 尚未加载导致的空数据或重复创建）
  useEffect(() => {
    if (profile) {
      if (profile.name) setName(profile.name);
      if (profile.description) setDescription(profile.description);
      if (profile.groups && profile.groups.length > 0) {
        setGroups(
          profile.groups.map((g) => ({
            ...g,
            includes: (g.includes || []).map((inc) =>
              inc === '直连' ? 'DIRECT' : inc === '拒绝' || inc === '拦截' ? 'REJECT' : inc
            ),
          }))
        );
      }
      if (profile.rule_providers) {
        setProviders(profile.rule_providers);
      }
      if (profile.rules) {
        setRulesText(
          profile.rules
            .map((r) => {
              const parts = r.split(',');
              if (parts.length >= 2) {
                const lastIdx = parts.length - 1;
                const target = parts[lastIdx].trim();
                if (target === '直连') parts[lastIdx] = 'DIRECT';
                else if (target === '拒绝' || target === '拦截') parts[lastIdx] = 'REJECT';
                return parts.join(',');
              }
              return r;
            })
            .join('\n')
        );
      }
    }
    setPipeline(defaultNodePipeline(profile, defaultRule));
  }, [profile?.id, profile?.updated_at, defaultRule?.id, defaultRule?.updated_at]);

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

  // 正在弹窗编辑的策略组索引 (null 表示无弹窗)
  const [editingGroupIndex, setEditingGroupIndex] = useState<number | null>(null);

  // 右侧策略快速定位浮动导航状态
  const [activeNavIndex, setActiveNavIndex] = useState<number | null>(null);
  const [navFilter, setNavFilter] = useState('');

  const handleNavToGroup = (index: number) => {
    if (activeTab !== 'groups') {
      setActiveTab('groups');
    }

    setActiveNavIndex(index);

    setTimeout(() => {
      const el = document.getElementById(`sub-profile-group-${index}`);
      const scrollContainer = document.getElementById('sub-profile-main-scroll');
      if (el && scrollContainer) {
        const elRect = el.getBoundingClientRect();
        const containerRect = scrollContainer.getBoundingClientRect();
        const offset = elRect.top - containerRect.top + scrollContainer.scrollTop - 12;
        scrollContainer.scrollTo({ top: offset, behavior: 'smooth' });

        el.classList.add('ring-2', 'ring-accent', 'ring-offset-1');
        setTimeout(() => {
          el.classList.remove('ring-2', 'ring-accent', 'ring-offset-1');
        }, 1500);
      }
    }, 60);
  };

  const [saving, setSaving] = useState(false);
  const [validating, setValidating] = useState(false);
  const [error, setError] = useState('');
  const [warnings, setWarnings] = useState<string[]>([]);
  const [savedWithWarnings, setSavedWithWarnings] = useState(false);
  const [successToast, setSuccessToast] = useState(false);

  // 报错提示 5 秒自动消失
  useEffect(() => {
    if (!error) return;
    const timer = setTimeout(() => {
      setError('');
    }, 5000);
    return () => clearTimeout(timer);
  }, [error]);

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
    setGroups((prev) => [{ ...emptyGroup(), ...initial }, ...prev]);
    setEditingGroupIndex(0);
    setTimeout(() => {
      const container = document.getElementById('sub-profile-main-scroll');
      if (container) {
        container.scrollTo({ top: 0, behavior: 'smooth' });
      }
    }, 10);
  };

  const removeGroup = (index: number) => {
    const next = groups.filter((_, i) => i !== index);
    setGroups(next);
    if (editingGroupIndex === index) {
      setEditingGroupIndex(null);
    } else if (editingGroupIndex !== null && editingGroupIndex > index) {
      setEditingGroupIndex(editingGroupIndex - 1);
    }
  };

  const moveGroup = (index: number, direction: -1 | 1) => {
    const target = index + direction;
    if (target < 0 || target >= groups.length) return;
    const next = [...groups];
    const tmp = next[index];
    next[index] = next[target];
    next[target] = tmp;
    setGroups(next);
    if (editingGroupIndex === index) {
      setEditingGroupIndex(target);
    } else if (editingGroupIndex === target) {
      setEditingGroupIndex(index);
    }
  };

  const handleReorderGroups = (sourceIndex: number, targetIndex: number) => {
    if (sourceIndex === targetIndex || sourceIndex < 0 || targetIndex < 0) return;
    if (sourceIndex >= groups.length || targetIndex >= groups.length) return;

    const next = [...groups];
    const [moved] = next.splice(sourceIndex, 1);
    next.splice(targetIndex, 0, moved);
    setGroups(next);

    if (editingGroupIndex === sourceIndex) {
      setEditingGroupIndex(targetIndex);
    } else if (editingGroupIndex !== null) {
      if (sourceIndex < editingGroupIndex && targetIndex >= editingGroupIndex) {
        setEditingGroupIndex(editingGroupIndex - 1);
      } else if (sourceIndex > editingGroupIndex && targetIndex <= editingGroupIndex) {
        setEditingGroupIndex(editingGroupIndex + 1);
      }
    }

    if (profile?.id || isEmbedded) {
      void submitProfile(next);
    }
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
      include_fronting: tmpl.include_fronting ?? false,
      interval: tmpl.interval || 300,
      tolerance: tmpl.tolerance || 50,
    });
  };

  // ---- 远端规则集管理 ----
  const patchProvider = (index: number, patch: Partial<RuleProviderDef>) => {
    setProviders((prev) => prev.map((p, i) => (i === index ? { ...p, ...patch } : p)));
  };

  // ---- 默认分流规则 ----
  const loadStandardPreset = async () => {
    if (groups.length > 1) {
      const confirmed = await confirmAction({
        title: '套用默认分流规则',
        message: '现有策略组和规则会被覆盖。',
        confirmLabel: '套用',
      });
      if (!confirmed) return;
    }

    const newGroups: ProxyGroupDef[] = [
      {
        name: '节点选择',
        type: 'select',
        includes: [],
        filter: '',
        exclude_invalid: true,
      },
      {
        name: '前置节点',
        type: 'select',
        includes: [],
        filter: '',
        exclude_invalid: true,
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
        includes: [],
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
        includes: [],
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
        includes: [],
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
        exclude_invalid: true,
        interval: 300,
        tolerance: 50,
      },
      {
        name: '香港节点',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '(?i)香港|HK|Hong Kong|🇭🇰',
        exclude_invalid: true,
        interval: 300,
        tolerance: 50,
      },
      {
        name: '日本节点',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '(?i)日本|JP|Japan|🇯🇵',
        exclude_invalid: true,
        interval: 300,
        tolerance: 50,
      },
      {
        name: '美国节点',
        type: 'url-test',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
        filter: '(?i)美国|US|United States|美|🇺🇸',
        exclude_invalid: true,
        interval: 300,
        tolerance: 50,
      },
    ];

    const standardRules = [
      'RULE-SET,applications,DIRECT',
      // GFW 阻断检测与出口 IP 探测直连规则 (防止代理节点接管出口 IP 导致测活误判)
      'DOMAIN,api.ip.sb,DIRECT',
      'DOMAIN-SUFFIX,ip.sb,DIRECT',
      'DOMAIN,ipinfo.io,DIRECT',
      'DOMAIN,ipwho.is,DIRECT',
      'DOMAIN-SUFFIX,ipwho.is,DIRECT',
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
    if (!name) setName('常用服务自动分流');
  };

  const loadFallbackPreset = async () => {
    if (groups.length > 1) {
      const confirmed = await confirmAction({
        title: '套用故障转移规则',
        message: '现有策略组和规则会被覆盖。',
        confirmLabel: '套用',
      });
      if (!confirmed) return;
    }

    const newGroups: ProxyGroupDef[] = [
      {
        name: '主力出网 (自建优先)',
        type: 'fallback',
        url: 'http://www.gstatic.com/generate_204',
        includes: [],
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
    if (!name) setName('自建优先 (故障转移)');
  };

  // 快捷创建规则中缺失的目标策略组
  const handleAutoCreateMissingGroup = (targetName: string) => {
    let matchedPreset: TestUrlPreset | undefined;
    const lower = targetName.toLowerCase();
    if (lower.includes('google')) {
      matchedPreset = TEST_URL_PRESETS.find((p) => p.id === 'google-generate');
    } else if (lower.includes('openai') || lower.includes('chatgpt') || lower.includes('ai')) {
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

  // groupsOverride 供「策略组弹窗保存」使用：setGroups 是异步的，弹窗提交的
  // draft 必须直接参与本次 payload，否则会拿着上一份 groups 发请求。
  const buildPayload = (groupsOverride?: ProxyGroupDef[]) => ({
    name: name.trim(),
    description: description.trim(),
    node_pipeline: {
      ...pipeline,
      include_keywords: (pipeline.include_keywords || '').trim(),
      exclude_keywords: (pipeline.exclude_keywords || '').trim(),
      protocols: (pipeline.protocols || '').trim(),
      rename_template: (pipeline.rename_template || '').trim(),
      dialer_proxy: (pipeline.dialer_proxy || '').trim(),
      filter_emoji: true,
    },
    groups: (groupsOverride ?? groups).map((g) => ({
      // 这里只做格式归一，不改写用户的编辑值。
      ...g,
      name: g.name.trim(),
      includes: (g.includes || [])
        .map((s) => s.trim())
        .filter(Boolean)
        .map((s) => (s === '直连' ? 'DIRECT' : s === '拒绝' || s === '拦截' ? 'REJECT' : s)),
      protocols: (g.protocols || []).filter(Boolean),
      regions: (g.regions || []).filter(Boolean),
    })),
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
      const msg = e instanceof Error ? e.message : '校验失败';
      setError(msg);
    } finally {
      setValidating(false);
    }
  };

  // 返回是否真的落库成功：策略组弹窗要据此决定能不能关闭，
  // 否则「保存策略组配置」会在请求失败时也关掉，用户以为保存了。
  const submitProfile = async (groupsOverride?: ProxyGroupDef[]): Promise<boolean> => {
    const activeGroups = groupsOverride ?? groups;
    const finalName = name.trim() || profile?.name || '全局分流规则';
    if (!finalName) {
      setError('请填写方案名称');
      return false;
    }
    if (name !== finalName) {
      setName(finalName);
    }
    const counts: Record<string, number> = {};
    for (const g of activeGroups) {
      const tName = g.name.trim();
      if (!tName) {
        setError('存在策略组名称为空，请补充后保存');
        return false;
      }
      counts[tName] = (counts[tName] || 0) + 1;
      if (counts[tName] > 1) {
        setError(`策略组名称「${tName}」重复，请修改以免冲突`);
        return false;
      }
    }

    // 校验分流规则是否包含完全重复项
    const seenExactRules = new Map<string, number>();
    const lines = rulesText.split('\n');
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i].trim();
      if (!line || line.startsWith('#') || line.startsWith('//')) continue;
      const parts = line.split(',').map((p) => p.trim());
      if (parts.length < 2) continue;
      const type = parts[0].toUpperCase();
      const payload = type !== 'MATCH' && parts.length >= 3 ? parts[1].toLowerCase() : '';
      const target = type === 'MATCH' ? parts[1] : parts.length >= 3 ? parts[2] : parts[1];
      const normTarget = target === '直连' ? 'DIRECT' : target === '拒绝' || target === '拦截' ? 'REJECT' : target;
      const key = `${type}|${payload}|${normTarget.toUpperCase()}`;
      if (seenExactRules.has(key)) {
        const prevLine = seenExactRules.get(key)!;
        setError(`第 ${i + 1} 行分流规则「${line}」与第 ${prevLine} 行完全重复，请清理后再保存`);
        return false;
      }
      seenExactRules.set(key, i + 1);
    }

    setSaving(true);
    setError('');
    setSavedWithWarnings(false);
    try {
      let targetProfileId = profile?.id;
      if (!targetProfileId && isEmbedded) {
        try {
          const onlineProfiles = await getSubProfiles();
          if (Array.isArray(onlineProfiles) && onlineProfiles.length > 0) {
            targetProfileId = onlineProfiles[0].id;
          }
        } catch {
          // ignore
        }
      }

      const res = targetProfileId
        ? await updateSubProfile(targetProfileId, buildPayload(groupsOverride))
        : await createSubProfile(buildPayload(groupsOverride));
      if (res.warnings && res.warnings.length > 0) {
        setWarnings(res.warnings);
        setSavedWithWarnings(true);
        onSaved(false);
      } else {
        onSaved(true);
      }
      if (isEmbedded) {
        setSuccessToast(true);
        setTimeout(() => setSuccessToast(false), 2500);
      }
      return true;
    } catch (e) {
      const msg = e instanceof Error ? e.message : '保存失败';
      setError(msg);
      return false;
    } finally {
      setSaving(false);
    }
  };

  const handleSubmit = () => {
    void submitProfile();
  };

  const backdropProps = useModalBackdrop(onClose || (() => {}), !isEmbedded);

  const formCard = (
    <div className={isEmbedded ? "glass-modal rounded-xl w-full h-[780px] max-h-[85vh] flex flex-col overflow-hidden relative" : "glass-modal rounded-xl max-w-4xl w-full h-[90vh] max-h-[90vh] flex flex-col overflow-hidden relative"}>
      {/* 顶部标题与快捷预设栏 */}
      <div className={`border-b glass-chrome flex flex-wrap items-center justify-between gap-2 shrink-0 ${isEmbedded ? 'px-4 py-2' : 'px-5 py-3'}`}>
        <div className="flex items-center space-x-2 min-w-0">
          <Layers size={16} className="text-accent shrink-0" />
          {!isEmbedded ? (
            <div className="flex flex-wrap items-center gap-2 min-w-0 flex-1">
              <input
                ref={nameInputRef}
                id="sub-profile-name-input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="方案名称（例如：基础分流方案）*"
                className="glass-input rounded-md px-3 py-1.5 text-xs font-semibold text-slate-900 dark:text-white outline-none focus:border-accent w-56 sm:w-64"
              />
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="方案备注（可选）"
                className="glass-input rounded-md px-3 py-1.5 text-xs text-slate-700 dark:text-slate-300 outline-none focus:border-accent flex-1 min-w-[140px]"
              />
            </div>
          ) : (
            <div className="flex items-center space-x-2">
              <span className="text-xs font-semibold text-slate-900 dark:text-slate-100">
                订阅方案
              </span>
            </div>
          )}
        </div>

        {/* 快捷方案预设 */}
        <div className="flex items-center space-x-1.5 shrink-0">
          <span className="text-2xs text-slate-500 dark:text-slate-400 dark:text-slate-500 hidden md:inline">
            快速预设:
          </span>
          <button
            type="button"
            onClick={loadStandardPreset}
            className="px-2 py-0.5 rounded-md glass-btn text-slate-700 dark:text-slate-300 font-medium text-xs cursor-pointer flex items-center space-x-1"
            title="载入标准分流方案（常用服务与地区测速组）"
          >
            <Layers size={11} className="text-accent" />
            <span>双分流预设</span>
          </button>
          <button
            type="button"
            onClick={loadFallbackPreset}
            className="px-2 py-0.5 rounded-md glass-btn text-slate-700 dark:text-slate-300 font-medium text-xs cursor-pointer flex items-center space-x-1"
            title="生成自建优先、机场备用的故障转移方案"
          >
            <ShieldCheck size={11} className="text-slate-500" />
            <span>自建优先</span>
          </button>
          {!isEmbedded && onClose && (
            <button
              type="button"
              onClick={() => onClose()}
              className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1 rounded-md hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer ml-1"
            >
              <X size={16} />
            </button>
          )}
        </div>
      </div>

        {/* Tab 导航栏 */}
        <div className="flex items-center justify-between px-5 border-b glass-chrome shrink-0">
          <div className="flex space-x-1 pt-1.5 overflow-x-auto">
            <button
              onClick={() => setActiveTab('pipeline')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
                activeTab === 'pipeline'
                  ? 'border-accent text-accent font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Sliders size={13} />
              <span>节点清洗</span>
            </button>
            <button
              onClick={() => setActiveTab('groups')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
                activeTab === 'groups'
                  ? 'border-accent text-accent font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Layers size={13} />
              <span>策略组 ({groups.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('rules')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
                activeTab === 'rules'
                  ? 'border-accent text-accent font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Filter size={13} />
              <span>分流规则 ({parsedRules.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('providers')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
                activeTab === 'providers'
                  ? 'border-accent text-accent font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Globe size={13} />
              <span>规则集 ({providers.length})</span>
            </button>
          </div>

          {activeTab === 'providers' && (
            <button
              onClick={() => setProviders((prev) => [emptyProvider(), ...prev])}
              className="text-xs px-2.5 py-1 rounded-md bg-accent hover:bg-accent/85 text-white transition flex items-center space-x-1 cursor-pointer my-1.5 font-medium"
            >
              <Plus size={12} />
              <span>添加规则集</span>
            </button>
          )}
        </div>

        {/* 主体滚动区 */}
        <div id="sub-profile-main-scroll" className="p-4 sm:p-5 overflow-y-auto flex-1 min-h-0 space-y-3.5">
          {activeTab === 'pipeline' && (
            <SubProfilePipelineTab pipeline={pipeline} onChange={setPipeline} />
          )}

          {activeTab === 'groups' && (
            <SubProfileGroupsTab
              groups={groups}
              selfBuiltRegex={selfBuiltRegex}
              selfBuiltNodes={selfBuiltNodes}
              groupNameErrors={groupNameErrors}
              searchQuery={groupSearchQuery}
              onSearchQueryChange={setGroupSearchQuery}
              onEditGroup={(idx) => setEditingGroupIndex(idx)}
              onAddGroup={addGroup}
              onMoveGroup={moveGroup}
              onReorderGroups={handleReorderGroups}
              onRemoveGroup={removeGroup}
            />
          )}

          {activeTab === 'rules' && (
            <SubProfileRulesTab
              rulesText={rulesText}
              onChangeRulesText={setRulesText}
              groups={groups}
              onAutoCreateMissingGroup={handleAutoCreateMissingGroup}
            />
          )}

          {activeTab === 'providers' && (
            <SubProfileProvidersTab
              providers={providers}
              onAddProvider={(p) => setProviders((prev) => [p || emptyProvider(), ...prev])}
              onPatchProvider={patchProvider}
              onRemoveProvider={(idx) => setProviders((prev) => prev.filter((_, i) => i !== idx))}
            />
          )}

          {/* 校验告警展示 */}
          {savedWithWarnings && (
            <div className="text-xs text-slate-700 dark:text-slate-300 bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-3 py-2 font-medium flex items-center space-x-1.5">
              <AlertTriangle size={14} className="text-warn shrink-0" />
              <span>方案已保存，但检测到以下提示（请确认是否符合预期）：</span>
            </div>
          )}

          {warnings.length > 0 && (
            <div className="space-y-1">
              <div className="text-xs font-semibold text-slate-700 dark:text-slate-400">
                校验提示（{warnings.length}）
              </div>
              <div className="max-h-28 overflow-y-auto space-y-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white/50 dark:bg-white/[0.05] px-3 py-2">
                {warnings.map((w, idx) => (
                  <div
                    key={idx}
                    className="text-xs text-slate-700 dark:text-slate-300 break-all font-medium flex items-start space-x-1"
                  >
                    <span className="text-warn font-bold shrink-0">•</span>
                    <span>{w}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* 悬浮报错气泡提示 (Floating Toast Bubble - 2秒自动消失，无定位超链接) */}
        {error && (
          <div
            className="absolute bottom-16 left-4 right-4 sm:left-auto sm:right-6 sm:max-w-lg z-40 bg-slate-900 dark:bg-slate-800 text-white border border-bad rounded-lg p-3 shadow-lg flex items-start justify-between gap-3 animate-in fade-in slide-in-from-bottom-2 duration-150 pointer-events-auto"
            role="alert"
          >
            <div className="flex items-start space-x-2.5 min-w-0 flex-1">
              <AlertCircle size={16} className="text-bad shrink-0 mt-0.5" />
              <div className="min-w-0 flex-1">
                <div className="text-xs font-semibold text-bad mb-0.5">
                  保存 / 校验发现问题
                </div>
                <div className="text-xs text-slate-200 leading-relaxed break-all font-mono">
                  {error}
                </div>
              </div>
            </div>

            <button
              type="button"
              onClick={() => setError('')}
              className="p-1 rounded text-slate-400 hover:text-white hover:bg-slate-700/60 transition cursor-pointer shrink-0"
              title="关闭提示"
            >
              <X size={15} />
            </button>
          </div>
        )}

        {/* 底部按钮栏 */}
        <div className="px-5 py-3 border-t glass-chrome flex items-center justify-between shrink-0">
          <div>
            {successToast && (
              <span className="text-xs text-ok font-semibold flex items-center space-x-1.5">
                <CheckCircle2 size={13} className="shrink-0" />
                <span>订阅方案已保存并即刻生效</span>
              </span>
            )}
            {!isEmbedded && onClose && (
              <button
                type="button"
                onClick={onClose}
                className="px-3.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white glass-btn cursor-pointer"
              >
                {savedWithWarnings ? '关闭' : '取消'}
              </button>
            )}
          </div>
          <div className="flex items-center space-x-2">
            <button
              type="button"
              onClick={handleValidate}
              disabled={validating || saving}
              className="px-3.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white glass-btn disabled:opacity-50 flex items-center space-x-1.5 cursor-pointer"
            >
              {validating ? <Loader2 size={12} className="animate-spin text-accent" /> : null}
              <span>校验规则</span>
            </button>
            <button
              type="button"
              onClick={handleSubmit}
              disabled={saving || validating}
              className="px-4 py-1.5 rounded-md text-xs font-medium text-white bg-accent hover:bg-accent/85 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
            >
              {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
              <span>{saving ? '保存中...' : '保存'}</span>
            </button>
            {!isEmbedded && onClose && savedWithWarnings && (
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-1.5 rounded-md text-xs font-medium text-white bg-accent hover:bg-accent/85 transition cursor-pointer"
              >
                已保存，关闭
              </button>
            )}
          </div>
        </div>

        {/* 策略组配置弹窗 */}
        <SubProfileGroupModal
          isOpen={editingGroupIndex !== null}
          group={editingGroupIndex !== null && groups[editingGroupIndex] ? groups[editingGroupIndex] : null}
          groupIndex={editingGroupIndex}
          allGroups={groups}
          selfBuiltNodes={selfBuiltNodes}
          nameError={editingGroupIndex !== null ? groupNameErrors.get(editingGroupIndex) : undefined}
          saveError={error}
          onClose={() => setEditingGroupIndex(null)}
          onSave={async (idx, updated) => {
            const nextGroups = groups.map((g, i) => (i === idx ? updated : g));
            setGroups(nextGroups);
            const ok = await submitProfile(nextGroups);
            if (ok) {
              setEditingGroupIndex(null);
            }
            return ok;
          }}
          onApplyTemplate={applyTemplateToGroup}
        />
      </div>
  );

  // 右侧策略快速定位浮动导航条
  const strategyNavRail = (
    <div className="glass-modal rounded-lg p-3 shadow-xs flex flex-col h-[780px] max-h-[85vh] text-xs space-y-2.5">
      {/* 头部标题与统计 */}
      <div className="flex items-center justify-between pb-2 border-b border-slate-100 dark:border-slate-800/80 shrink-0">
        <div className="flex items-center space-x-1.5 font-semibold text-slate-900 dark:text-slate-100">
          <Compass size={14} className="text-accent" />
          <span>策略快速导航</span>
        </div>
        <span className="text-2xs font-semibold px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] text-slate-600 dark:text-slate-400 tabular-nums">
          {groups.length} 组
        </span>
      </div>

      {/* 快捷定位提示 */}
      <div className="text-slate-500 dark:text-slate-400 text-2xs shrink-0">
        点击条目快速滚动定位
      </div>

      {/* 快速检索过滤输入框 */}
      {groups.length > 4 && (
        <div className="relative shrink-0">
          <Search size={11} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400" />
          <input
            value={navFilter}
            onChange={(e) => setNavFilter(e.target.value)}
            placeholder="定位策略名称..."
            className="w-full glass-input rounded-md pl-7 pr-2 py-1 text-2xs outline-none focus:border-accent"
          />
          {navFilter && (
            <button
              onClick={() => setNavFilter('')}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 cursor-pointer"
            >
              <X size={10} />
            </button>
          )}
        </div>
      )}

      {/* 策略目录定位列表 */}
      <div className="overflow-y-auto space-y-1 pr-0.5 flex-1 min-h-0 text-xs">
        {groups.map((g, idx) => {
          if (
            navFilter.trim() &&
            !g.name.toLowerCase().includes(navFilter.toLowerCase().trim())
          ) {
            return null;
          }
          const isSelected = activeNavIndex === idx;

          return (
            <button
              key={idx}
              type="button"
              onClick={() => handleNavToGroup(idx)}
              className={`w-full text-left px-2.5 py-1.5 rounded-md transition flex items-center justify-between gap-1.5 cursor-pointer text-xs ${
                isSelected
                  ? 'bg-accent/10 border border-accent/25 text-accent font-semibold shadow-2xs'
                  : 'hover:bg-white/50 dark:hover:bg-white/10 text-slate-700 dark:text-slate-300 border border-transparent'
              }`}
            >
              <div className="flex items-center gap-1.5 min-w-0">
                <span className="text-2xs text-slate-500 dark:text-slate-400 tabular-nums shrink-0">
                  {idx + 1}.
                </span>
                <span className="truncate min-w-0" title={g.name}>
                  {g.name || '未命名策略'}
                </span>
              </div>

              <span
                className={`text-2xs px-1 py-0.5 rounded font-mono shrink-0 ${
                  GROUP_TYPE_COLORS[g.type] || 'bg-white/55 dark:bg-white/[0.08]'
                }`}
              >
                {g.type}
              </span>
            </button>
          );
        })}
      </div>

      {/* 底部架构模式统计小条 */}
      <div className="pt-2 border-t border-slate-100 dark:border-slate-800/80 text-2xs text-slate-500 dark:text-slate-400 flex items-center justify-between shrink-0">
        <span>测速: {groups.filter((g) => g.type === 'url-test').length}</span>
        <span>单选: {groups.filter((g) => g.type === 'select').length}</span>
        <span>故障: {groups.filter((g) => g.type === 'fallback').length}</span>
        <span>负载: {groups.filter((g) => g.type === 'load-balance').length}</span>
      </div>
    </div>
  );

  if (isEmbedded) {
    return (
      <div className="flex items-start gap-4 w-full">
        <div className="flex-1 min-w-0">
          {formCard}
        </div>
        <div className="w-72 shrink-0 hidden lg:block sticky top-20">
          {strategyNavRail}
        </div>
      </div>
    );
  }

  return (
    <div
      className="fixed inset-0 z-[60] glass-backdrop flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      {formCard}
    </div>
  );
};
