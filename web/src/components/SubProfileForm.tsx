import React, { useMemo, useState, useEffect, useRef } from 'react';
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
 * 分流规则表单：可视化、傻瓜化、高自由度重构
 * 
 * 核心升级点：
 * 1. 自建节点可视化雷达：实时发现当前 VPS 自建节点，展示在线状态与地区。
 * 2. 策略组智能预设方案：一键生成全套标准双分流架构、自建故障转移专线等。
 * 3. 告别晦涩的“前置”成员：改为直观的“首选固定成员 / 联动动作”选择器，一键点击添加 DIRECT、REJECT、自建节点或其它组。
 * 4. 告别逼写正则：提供傻瓜化“节点包含范围”预设标签（全部、自建专属、港/日/美/新/台/韩），点一下即生效；高级玩家随时展开自由编写复杂正则。
 * 5. 自建节点实时命中回显：每个策略组即时展示命中了当前系统的哪些 VPS 节点，杜绝盲猜。
 * 6. 常用分流场景快捷添加器：一键添加 OpenAI / 海外流媒体 / Telegram / 大陆直连规则，自动绑定对应策略组。
 * ============================================================ */

interface SubProfileFormProps {
  profile: SubProfile | null;
  onClose: () => void;
  onSaved: (closeModal?: boolean) => void;
  servers?: ServerWithStats[];
}

type SectionTab = 'groups' | 'rules' | 'providers';

const GROUP_TYPE_OPTIONS: { value: SubProxyGroupType; label: string; desc: string }[] = [
  { value: 'select', label: 'select (手动选择)', desc: '客户端手动点选切换节点' },
  { value: 'url-test', label: 'url-test (自动测速)', desc: '自动选择延迟最低的可用节点' },
  { value: 'fallback', label: 'fallback (故障转移)', desc: '按顺序首选第 1 个，故障时自动切备用' },
  { value: 'load-balance', label: 'load-balance (负载均衡)', desc: '多节点轮询分担流量' },
];

const GROUP_TYPE_COLORS: Record<SubProxyGroupType, string> = {
  select: 'bg-sky-50 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border-sky-200 dark:border-slate-700 font-semibold',
  'url-test': 'bg-emerald-50 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-emerald-200 dark:border-slate-700 font-semibold',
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
  type: 'select',
  includes: [],
  filter: '',
  exclude: '',
  protocols: [],
  regions: [],
});

const emptyProvider = (): RuleProviderDef => ({
  name: '',
  type: 'http',
  behavior: 'classical',
  format: 'yaml',
  url: '',
  lazy: true,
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

  // 生成一个可以精确匹配所有自建节点的组合正则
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

  // 检测某策略组命中了哪些当前自建节点
  const getMatchingSelfNodes = (group: ProxyGroupDef) => {
    return selfBuiltNodes.filter((sn) => {
      // 1. 若被显式列在固定成员中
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
      // 2. 排除正则优先
      if (group.exclude) {
        try {
          const rawRe = group.exclude.replace(/^\(\?i\)/i, '');
          const re = new RegExp(rawRe, 'i');
          if (sn.formattedNames.some((n) => re.test(n)) || re.test(sn.name)) {
            return false;
          }
        } catch {
          // 忽略格式错误正则
        }
      }
      // 3. 筛选正则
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
      // 4. 地区白名单
      if (group.regions && group.regions.length > 0) {
        if (!sn.countryCode || !group.regions.includes(sn.countryCode.toUpperCase())) {
          return false;
        }
      }
      return true;
    });
  };

  // ---- 智能架构预设一键生成 ----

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
        includes: ['自动测速', '自建节点', 'DIRECT'],
        filter: '',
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
        includes: [],
        filter: '',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '香港节点',
        type: 'url-test',
        includes: [],
        filter: '(?i)香港|HK|Hong Kong|🇭🇰',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '日本节点',
        type: 'url-test',
        includes: [],
        filter: '(?i)日本|JP|Japan|🇯🇵',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '美国节点',
        type: 'url-test',
        includes: [],
        filter: '(?i)美国|US|United States|美|🇺🇸',
        interval: 300,
        tolerance: 50,
      },
      {
        name: '狮城节点',
        type: 'url-test',
        includes: [],
        filter: '(?i)新加坡|SG|Singapore|狮城|🇸🇬',
        interval: 300,
        tolerance: 50,
      },
    ];

    const standardRules = [
      'RULE-SET,applications,DIRECT',
      'DOMAIN-SUFFIX,openai.com,节点选择',
      'DOMAIN-SUFFIX,chatgpt.com,节点选择',
      'DOMAIN-SUFFIX,anthropic.com,节点选择',
      'DOMAIN-SUFFIX,youtube.com,节点选择',
      'DOMAIN-SUFFIX,netflix.com,节点选择',
      'DOMAIN-SUFFIX,telegram.org,节点选择',
      'DOMAIN-SUFFIX,cn,DIRECT',
      'GEOIP,CN,DIRECT',
      'MATCH,节点选择',
    ];

    setGroups(newGroups);
    setRulesText(standardRules.join('\n'));
    setExpandedGroupIndices(new Set([0, 1]));
    if (!name) setName('标准双端分流方案');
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

  // ---- 规则编辑 ----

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

  // 快捷添加场景规则
  const [selectedQuickTarget, setSelectedQuickTarget] = useState<string>('节点选择');
  useEffect(() => {
    if (groups.length > 0 && !groups.some((g) => g.name === selectedQuickTarget)) {
      setSelectedQuickTarget(groups[0].name || '节点选择');
    }
  }, [groups]);

  const handleAddSceneRules = (sceneRules: string[]) => {
    const newContent = sceneRules.join('\n');
    insertRuleSnippet(newContent);
  };

  // ---- 规则集编辑 ----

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
                placeholder="方案名称（例如：我的自建全功能分流）*"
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
                暂无部署的 Xray 节点（部署节点后将全自动识别展示）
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
              title="一键装载全套标准分流：自建节点 + 自动测速 + 香港/日本/美国各地区组 + 完整分流规则"
            >
              <Sparkles size={11} className="text-sky-500" />
              <span>标准双分流架构</span>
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
              <div className="relative group">
                <button
                  onClick={() => addGroup()}
                  className="text-[11px] px-2.5 py-1 rounded-lg bg-sky-600 hover:bg-sky-500 text-white transition flex items-center space-x-1 cursor-pointer shadow-sm font-medium"
                >
                  <Plus size={12} />
                  <span>添加策略组</span>
                </button>
              </div>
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
                    一键追加常用策略组:
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() =>
                      addGroup({
                        name: '自建节点',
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
                        includes: ['自建节点', '自动测速'],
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
                    placeholder="快速搜索策略组名称、成员或匹配地区..."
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

                // 判断当前 scope 属于哪种预设标签
                const isAllScope = !g.filter && !g.exclude;
                const isSelfOnlyScope = g.filter === selfBuiltRegex;
                const matchedRegion = QUICK_REGION_PRESETS.find((r) => r.regex === g.filter);

                return (
                  <div
                    key={i}
                    className={`border rounded-xl transition-all ${
                      isExpanded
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
                          {g.name || <span className="text-slate-400 italic font-normal">未命名的策略组</span>}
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
                        {/* 第一行：策略组名称与类型 */}
                        <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
                          <div className="sm:col-span-6 space-y-1">
                            <label className="block text-[11px] font-semibold text-slate-800 dark:text-slate-300">
                              策略组名称 *
                            </label>
                            <input
                              value={g.name}
                              onChange={(e) => patchGroup(i, { name: e.target.value })}
                              placeholder="例如：节点选择 / 自建节点 / 香港节点"
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition shadow-xs font-medium"
                            />
                            {/* 常用名称候选标签 */}
                            <div className="flex flex-wrap items-center gap-1 pt-0.5">
                              <span className="text-[10px] text-slate-400">快速填入:</span>
                              {[
                                '节点选择',
                                '自建节点',
                                '自动测速',
                                '故障转移',
                                '香港节点',
                                '日本节点',
                                '美国节点',
                                '狮城节点',
                                '台湾节点',
                                '海外流媒体',
                                'OpenAI/AI',
                              ].map((quickName) => (
                                <button
                                  key={quickName}
                                  type="button"
                                  onClick={() => patchGroup(i, { name: quickName })}
                                  className="text-[10px] px-1.5 py-0.2 rounded bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700/80 text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-300 hover:border-slate-300 transition cursor-pointer"
                                >
                                  {quickName}
                                </button>
                              ))}
                            </div>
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
                              {g.type === 'select' && '手动在节点列表中选择使用哪个节点'}
                              {g.type === 'url-test' && '后台定时对所有节点发起测速，自动选择延迟最低的节点'}
                              {g.type === 'fallback' && '主用第一个节点，超时或断开时自动顺延使用下一个可用节点'}
                              {g.type === 'load-balance' && '多个节点随机轮询分流，均摊网络带宽'}
                            </p>
                          </div>
                        </div>

                        {/* 第二部分：首选固定成员与联动组（告别晦涩的“前置成员”） */}
                        <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800/80 bg-slate-50/70 dark:bg-slate-950/40 space-y-2">
                          <div className="flex items-center justify-between">
                            <label className="text-[11px] font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                              <span>首选固定选项与联动组 (排在普通筛选节点之前)</span>
                              <span className="text-[10px] text-slate-500 font-normal">
                                （例如将 DIRECT、其它策略组、或特定自建节点排在最前）
                              </span>
                            </label>
                          </div>

                          {/* 已选成员标签列表 */}
                          <div className="flex flex-wrap items-center gap-1.5 min-h-[28px] p-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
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
                          </div>

                          {/* 常用成员一键追加点击池 */}
                          <div className="flex flex-wrap items-center gap-1.5 pt-1 text-[11px]">
                            <span className="text-slate-500 dark:text-slate-400 text-[10px] font-medium">
                              + 快速添加选项:
                            </span>

                            {/* 系统动作 */}
                            <button
                              type="button"
                              onClick={() => {
                                if (!(g.includes || []).includes('DIRECT')) {
                                  patchGroup(i, { includes: [...(g.includes || []), 'DIRECT'] });
                                }
                              }}
                              className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-emerald-700 dark:text-emerald-400 font-medium transition cursor-pointer shadow-xs"
                            >
                              + DIRECT 直连
                            </button>
                            <button
                              type="button"
                              onClick={() => {
                                if (!(g.includes || []).includes('REJECT')) {
                                  patchGroup(i, { includes: [...(g.includes || []), 'REJECT'] });
                                }
                              }}
                              className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-rose-700 dark:text-rose-400 font-medium transition cursor-pointer shadow-xs"
                            >
                              + REJECT 拒绝
                            </button>

                            {/* 其他已创建的策略组 */}
                            {groups
                              .filter((otherG, otherIdx) => otherIdx !== i && otherG.name.trim())
                              .map((otherG) => (
                                <button
                                  key={otherG.name}
                                  type="button"
                                  onClick={() => {
                                    if (!(g.includes || []).includes(otherG.name)) {
                                      patchGroup(i, {
                                        includes: [...(g.includes || []), otherG.name],
                                      });
                                    }
                                  }}
                                  className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-sky-700 dark:text-sky-400 font-medium transition cursor-pointer shadow-xs"
                                >
                                  + 策略组: {otherG.name}
                                </button>
                              ))}

                            {/* 我的自建节点直接一键置顶 */}
                            {selfBuiltNodes.map((sn) => {
                              const sName = sn.formattedNames[0];
                              const isAlreadyIn = (g.includes || []).includes(sName);
                              return (
                                <button
                                  key={sn.id}
                                  type="button"
                                  disabled={isAlreadyIn}
                                  onClick={() => {
                                    if (!isAlreadyIn) {
                                      patchGroup(i, {
                                        includes: [...(g.includes || []), sName],
                                      });
                                    }
                                  }}
                                  className="px-2 py-0.5 rounded bg-sky-50 dark:bg-sky-950/50 hover:bg-sky-100 dark:hover:bg-sky-900/60 border border-sky-200 dark:border-sky-800/80 text-sky-800 dark:text-sky-300 font-medium disabled:opacity-40 transition cursor-pointer shadow-xs"
                                  title={`将自建节点 ${sName} 显式固定在当前策略组第一位`}
                                >
                                  + {sn.flag} 自建: {sn.name}
                                </button>
                              );
                            })}
                          </div>
                        </div>

                        {/* 第三部分：节点筛选与包含范围（傻瓜化预设 + 高度自由定制） */}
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
                              <span>{isAdvancedOpen ? '收起高级正则' : '展开高级正则 / 协议白名单'}</span>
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

                          {/* 高级自定义正则（按需展开，保留 100% 自由度） */}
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

                        {/* 测速组专用参数 */}
                        {LATENCY_TYPES.includes(g.type) && (
                          <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 pt-2 border-t border-slate-200 dark:border-slate-800/60">
                            <div className="sm:col-span-6 space-y-1">
                              <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400">
                                测速 URL
                              </label>
                              <input
                                value={g.url || ''}
                                onChange={(e) => patchGroup(i, { url: e.target.value })}
                                placeholder="留空使用客户端默认 (http://www.gstatic.com/generate_204)"
                                className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 shadow-xs"
                              />
                            </div>
                            <div className="sm:col-span-3 space-y-1">
                              <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400">
                                测速间隔 (秒)
                              </label>
                              <input
                                type="number"
                                min={0}
                                value={g.interval ?? 300}
                                onChange={(e) =>
                                  patchGroup(i, {
                                    interval: Math.max(0, Number(e.target.value) || 0),
                                  })
                                }
                                className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums shadow-xs"
                              />
                            </div>
                            <div className="sm:col-span-3 space-y-1">
                              <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400">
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
                                className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums shadow-xs"
                              />
                            </div>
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
                    <span className="font-bold">常用分流规则一键配置 (傻瓜化点选)</span>
                  </div>

                  <div className="flex items-center space-x-2 text-xs">
                    <span className="text-slate-500 dark:text-slate-400 text-[11px]">
                      选定规则流向的目标策略组:
                    </span>
                    <select
                      value={selectedQuickTarget}
                      onChange={(e) => setSelectedQuickTarget(e.target.value)}
                      className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-2.5 py-1 text-xs font-semibold text-sky-700 dark:text-sky-400 outline-none focus:border-sky-500 cursor-pointer shadow-xs"
                    >
                      {groups
                        .filter((g) => g.name.trim())
                        .map((g) => (
                          <option key={g.name} value={g.name}>
                            策略组: {g.name}
                          </option>
                        ))}
                      <option value="DIRECT">直连 (DIRECT)</option>
                      <option value="REJECT">拒绝 (REJECT)</option>
                    </select>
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
                  placeholder={`AND,((DST-PORT,443),(NETWORK,UDP)),REJECT\nDOMAIN-SUFFIX,google.com,节点选择\nDOMAIN-KEYWORD,openai,节点选择\nGEOIP,CN,DIRECT\nMATCH,节点选择`}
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

          {/* ==================== 3. 规则集视图 ==================== */}
          {activeTab === 'providers' && (
            <div className="space-y-3">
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
                    <span>添加规则集</span>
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

                        <div className="sm:col-span-3 flex items-center space-x-1.5 text-xs text-slate-700 dark:text-slate-400 font-medium">
                          <label className="flex items-center space-x-1.5 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={p.lazy ?? true}
                              onChange={(e) => patchProvider(i, { lazy: e.target.checked })}
                              className="accent-sky-500 w-3.5 h-3.5 rounded"
                            />
                            <span>懒加载 (lazy)</span>
                          </label>
                        </div>

                        <div className="sm:col-span-1 flex justify-end">
                          <button
                            onClick={() =>
                              setProviders((prev) => prev.filter((_, j) => j !== i))
                            }
                            title="删除此规则集"
                            className="p-1 rounded text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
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
