import React, { useMemo, useState } from 'react';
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
} from 'lucide-react';
import {
  createSubProfile,
  updateSubProfile,
  validateSubProfile,
} from '../utils/api';
import type { ProxyGroupDef, RuleProviderDef, SubProfile, SubProxyGroupType } from '../types';

/* ============================================================
 * 分流规则表单：高聚合、紧凑型布局
 * 
 * 优化点：
 * 1. 顶部基础信息（方案名 + 备注）行内化，大幅缩减头部版面。
 * 2. 策略组、分流规则、规则集三模块标签页化，彻底消除单页数千像素的无尽滚动。
 * 3. 策略组卡片可折叠/一键全部收起展开，自带快速搜索筛选。
 * 4. 移除策略组中臃肿占地的 18 协议/地区按钮，收敛至按需展开的高级白名单中。
 * 5. 规则集改为单行表格化极简布局，多条规则集一屏尽收眼底。
 * 6. 分流规则编辑区提升为主编辑框，提供快速规则语法快捷插入。
 * ============================================================ */

interface SubProfileFormProps {
  profile: SubProfile | null;
  onClose: () => void;
  onSaved: (closeModal?: boolean) => void;
}

type SectionTab = 'groups' | 'rules' | 'providers';

const GROUP_TYPE_OPTIONS: { value: SubProxyGroupType; label: string }[] = [
  { value: 'select', label: 'select (手动选择)' },
  { value: 'url-test', label: 'url-test (自动测速)' },
  { value: 'fallback', label: 'fallback (故障转移)' },
  { value: 'load-balance', label: 'load-balance (负载均衡)' },
];

const GROUP_TYPE_COLORS: Record<SubProxyGroupType, string> = {
  select: 'bg-sky-50 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border-sky-200 dark:border-slate-700 font-semibold',
  'url-test': 'bg-emerald-50 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-emerald-200 dark:border-slate-700 font-semibold',
  fallback: 'bg-amber-50 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border-amber-200 dark:border-slate-700 font-semibold',
  'load-balance': 'bg-indigo-50 dark:bg-slate-800 text-indigo-700 dark:text-slate-300 border-indigo-200 dark:border-slate-700 font-semibold',
};

const LATENCY_TYPES: SubProxyGroupType[] = ['url-test', 'fallback', 'load-balance'];

const PROTOCOL_OPTIONS = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2', 'tuic'];
const REGION_OPTIONS = ['HK', 'MO', 'TW', 'JP', 'SG', 'KR', 'US', 'GB', 'DE', 'FR', 'CA', 'AU'];

const emptyGroup = (): ProxyGroupDef => ({
  name: '',
  type: 'select',
  includes: [],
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

export const SubProfileForm: React.FC<SubProfileFormProps> = ({ profile, onClose, onSaved }) => {
  const isEdit = !!profile;
  const [activeTab, setActiveTab] = useState<SectionTab>('groups');

  const [name, setName] = useState(profile?.name || '');
  const [description, setDescription] = useState(profile?.description || '');
  const [groups, setGroups] = useState<ProxyGroupDef[]>(
    profile?.groups?.length ? profile.groups : [emptyGroup()]
  );
  const [providers, setProviders] = useState<RuleProviderDef[]>(profile?.rule_providers || []);

  // 策略组交互状态：展开项集合、搜索关键字
  const [expandedGroupIndices, setExpandedGroupIndices] = useState<Set<number>>(() => {
    // 默认如果组较少则全部展开，超过 3 个组默认折叠以保持整洁紧凑
    if (!profile?.groups?.length || profile.groups.length <= 3) {
      return new Set([0, 1, 2]);
    }
    return new Set([0]); // 只展开第一个
  });
  const [showAdvancedInGroup, setShowAdvancedInGroup] = useState<Set<number>>(new Set());
  const [groupSearchQuery, setGroupSearchQuery] = useState('');

  const [saving, setSaving] = useState(false);
  const [validating, setValidating] = useState(false);
  const [error, setError] = useState('');
  const [warnings, setWarnings] = useState<string[]>([]);
  const [savedWithWarnings, setSavedWithWarnings] = useState(false);

  // ---- 策略组编辑 ----

  const patchGroup = (index: number, patch: Partial<ProxyGroupDef>) => {
    setGroups((prev) => prev.map((g, i) => (i === index ? { ...g, ...patch } : g)));
  };

  const addGroup = () => {
    setGroups((prev) => {
      const nextIndex = prev.length;
      setExpandedGroupIndices((exp) => new Set([...exp, nextIndex]));
      return [...prev, emptyGroup()];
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

  const expandAllGroups = () => {
    setExpandedGroupIndices(new Set(groups.map((_, i) => i)));
  };

  const collapseAllGroups = () => {
    setExpandedGroupIndices(new Set());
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
      setWarnings(res.warnings);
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
      const res = isEdit && profile
        ? await updateSubProfile(profile.id, buildPayload())
        : await createSubProfile(buildPayload());
      if (res.warnings && res.warnings.length > 0) {
        setWarnings(res.warnings);
        setSavedWithWarnings(true);
        onSaved(false);
        return;
      }
      onSaved(true);
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  // 过滤当前搜索匹配的策略组
  const filteredGroups = useMemo(() => {
    if (!groupSearchQuery.trim()) return groups.map((g, i) => ({ g, originalIndex: i }));
    const q = groupSearchQuery.toLowerCase();
    return groups
      .map((g, i) => ({ g, originalIndex: i }))
      .filter(
        ({ g }) =>
          g.name.toLowerCase().includes(q) ||
          (g.filter && g.filter.toLowerCase().includes(q)) ||
          (g.includes && g.includes.some((inc) => inc.toLowerCase().includes(q)))
      );
  }, [groups, groupSearchQuery]);

  return (
    <div className="fixed inset-0 z-[60] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl max-w-4xl w-full max-h-[92vh] flex flex-col overflow-hidden shadow-2xl">
        {/* 顶部标题栏 */}
        <div className="flex items-center justify-between px-5 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/90">
          <div className="flex items-center gap-2.5">
            <Layers size={18} className="text-sky-500 dark:text-sky-400 shrink-0" />
            <div>
              <h3 className="font-semibold text-slate-900 dark:text-slate-100 text-sm">
                {isEdit ? '编辑分流规则' : '新建分流规则'}
              </h3>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* 紧凑型基本信息栏（方案名称 + 备注行内聚合） */}
        <div className="px-5 py-2.5 bg-slate-100/70 dark:bg-slate-950/70 border-b border-slate-200 dark:border-slate-800 grid grid-cols-1 sm:grid-cols-3 gap-2.5 text-xs">
          <div className="sm:col-span-2 flex items-center gap-2">
            <span className="text-slate-700 dark:text-slate-400 shrink-0 font-semibold">名称 *</span>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="例如：香港专线优先 + 广告拦截"
              className="flex-1 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
            />
          </div>
          <div className="flex items-center gap-2">
            <span className="text-slate-700 dark:text-slate-400 shrink-0 font-semibold">备注</span>
            <input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="可选描述"
              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
            />
          </div>
        </div>

        {/* 模块聚合导航页签 */}
        <div className="flex items-center justify-between px-5 border-b border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-950/40">
          <div className="flex space-x-1 pt-1.5">
            <button
              onClick={() => setActiveTab('groups')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center gap-1.5 cursor-pointer ${
                activeTab === 'groups'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Layers size={13} />
              <span>策略组 ({groups.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('rules')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center gap-1.5 cursor-pointer ${
                activeTab === 'rules'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Filter size={13} />
              <span>分流规则 ({parsedRules.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('providers')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center gap-1.5 cursor-pointer ${
                activeTab === 'providers'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Globe size={13} />
              <span>规则集 ({providers.length})</span>
            </button>
          </div>

          {activeTab === 'groups' && (
            <div className="flex items-center gap-2 py-1.5">
              <span className="text-[11px] text-slate-600 dark:text-slate-400 hidden sm:inline">
                共 {groups.length} 个策略组
              </span>
              <button
                onClick={
                  expandedGroupIndices.size === groups.length
                    ? collapseAllGroups
                    : expandAllGroups
                }
                className="text-[11px] text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white px-2 py-1 rounded bg-slate-100 dark:bg-slate-800/80 hover:bg-slate-200 dark:hover:bg-slate-800 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
              >
                {expandedGroupIndices.size === groups.length ? '全部折叠' : '全部展开'}
              </button>
              <button
                onClick={addGroup}
                className="text-[11px] px-2.5 py-1 rounded bg-sky-500 hover:bg-sky-600 text-white transition flex items-center gap-1 cursor-pointer shadow-sm font-medium"
              >
                <Plus size={12} />
                添加策略组
              </button>
            </div>
          )}

          {activeTab === 'providers' && (
            <button
              onClick={() => setProviders((prev) => [...prev, emptyProvider()])}
              className="text-[11px] px-2.5 py-1 rounded bg-sky-500 hover:bg-sky-600 text-white transition flex items-center gap-1 cursor-pointer my-1.5 shadow-sm font-medium"
            >
              <Plus size={12} />
              添加规则集
            </button>
          )}
        </div>

        {/* 主体滚动区 */}
        <div className="p-4 sm:p-5 overflow-y-auto flex-1 space-y-3">
          {/* ==================== 1. 策略组视图 ==================== */}
          {activeTab === 'groups' && (
            <div className="space-y-2.5">
              {/* 快速搜索栏（针对 10~30 个策略组时极度高效） */}
              {groups.length > 3 && (
                <div className="relative">
                  <Search
                    size={13}
                    className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400"
                  />
                  <input
                    value={groupSearchQuery}
                    onChange={(e) => setGroupSearchQuery(e.target.value)}
                    placeholder="快速搜索策略组名称、正则或前置成员..."
                    className="w-full bg-white dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg pl-8 pr-3 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition"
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
                  <p className="text-xs text-amber-700 dark:text-amber-400/90 font-medium">
                    未配置策略组。不配置时将默认采用系统内置方案（手动主组 + 自动测速组）。
                  </p>
                  <button
                    onClick={addGroup}
                    className="mt-3 px-3 py-1.5 rounded-lg bg-sky-500 text-white text-xs font-medium hover:bg-sky-600 transition inline-flex items-center gap-1 shadow-sm"
                  >
                    <Plus size={12} /> 立即添加第一组
                  </button>
                </div>
              )}

              {filteredGroups.map(({ g, originalIndex: i }) => {
                const isExpanded = expandedGroupIndices.has(i);
                const isAdvancedOpen = showAdvancedInGroup.has(i);
                const hasAdvancedFilters =
                  (g.protocols && g.protocols.length > 0) ||
                  (g.regions && g.regions.length > 0);

                return (
                  <div
                    key={i}
                    className={`border rounded-lg transition-colors ${
                      isExpanded
                        ? 'bg-white dark:bg-slate-950/60 border-slate-300 dark:border-slate-700/80 shadow-sm'
                        : 'bg-slate-50/70 dark:bg-slate-950/30 border-slate-200 dark:border-slate-800/80 hover:border-slate-300 dark:hover:border-slate-700/60'
                    }`}
                  >
                    {/* 卡片头部（折叠状态极度紧凑，仅 ~36px 高） */}
                    <div className="flex items-center justify-between px-3 py-2 gap-2 select-none">
                      <div
                        className="flex items-center gap-2 min-w-0 flex-1 cursor-pointer"
                        onClick={() => toggleGroupExpand(i)}
                      >
                        <span className="text-slate-500 hover:text-slate-700 dark:hover:text-slate-300">
                          {isExpanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                        </span>

                        <span className="text-[10px] font-mono text-slate-500 w-5">
                          #{i + 1}
                        </span>

                        <span
                          className={`text-[10px] px-1.5 py-0.5 rounded font-mono border shrink-0 ${
                            GROUP_TYPE_COLORS[g.type]
                          }`}
                        >
                          {g.type}
                        </span>

                        <span className="text-xs font-semibold text-slate-900 dark:text-slate-100 truncate">
                          {g.name || <span className="text-slate-400 italic">未命名组</span>}
                        </span>

                        {/* 摘要 Pills */}
                        <div className="hidden sm:flex items-center gap-1.5 text-[10px] text-slate-600 dark:text-slate-400 overflow-hidden">
                          {g.filter && (
                            <span className="bg-slate-100 dark:bg-slate-800/60 px-1.5 py-0.5 rounded border border-slate-200 dark:border-slate-700/50 truncate max-w-[160px] font-mono">
                              正则: {g.filter}
                            </span>
                          )}
                          {g.includes && g.includes.length > 0 && (
                            <span className="bg-slate-100 dark:bg-slate-800/60 px-1.5 py-0.5 rounded border border-slate-200 dark:border-slate-700/50 truncate max-w-[140px] font-mono">
                              前置: {g.includes.join(',')}
                            </span>
                          )}
                          {hasAdvancedFilters && (
                            <span className="bg-sky-50 dark:bg-sky-500/10 text-sky-700 dark:text-sky-400 px-1.5 py-0.5 rounded border border-sky-200 dark:border-sky-500/20 font-medium">
                              已设过滤
                            </span>
                          )}
                        </div>
                      </div>

                      {/* 顺序与操作按钮 */}
                      <div className="flex items-center gap-1 shrink-0">
                        <button
                          onClick={() => moveGroup(i, -1)}
                          disabled={i === 0}
                          title="上移（决定客户端排序）"
                          className="p-1 rounded text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-20 cursor-pointer"
                        >
                          <ArrowUp size={12} />
                        </button>
                        <button
                          onClick={() => moveGroup(i, 1)}
                          disabled={i === groups.length - 1}
                          title="下移"
                          className="p-1 rounded text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-20 cursor-pointer"
                        >
                          <ArrowDown size={12} />
                        </button>
                        <button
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
                      <div className="px-3 pb-3 pt-2 border-t border-slate-200 dark:border-slate-800/60 space-y-2.5 text-xs bg-slate-50/40 dark:bg-transparent">
                        {/* 第一行：组名 + 类型 + 显式前置成员 */}
                        <div className="grid grid-cols-1 sm:grid-cols-12 gap-2">
                          <div className="sm:col-span-4">
                            <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                              组名 *
                            </label>
                            <input
                              value={g.name}
                              onChange={(e) => patchGroup(i, { name: e.target.value })}
                              placeholder="例如：节点选择"
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition shadow-xs"
                            />
                          </div>
                          <div className="sm:col-span-3">
                            <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                              类型
                            </label>
                            <select
                              value={g.type}
                              onChange={(e) =>
                                patchGroup(i, { type: e.target.value as SubProxyGroupType })
                              }
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2 py-1 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition shadow-xs"
                            >
                              {GROUP_TYPE_OPTIONS.map((opt) => (
                                <option key={opt.value} value={opt.value} className="bg-white dark:bg-slate-900 text-slate-900 dark:text-slate-100">
                                  {opt.label}
                                </option>
                              ))}
                            </select>
                          </div>
                          <div className="sm:col-span-5">
                            <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                              显式前置成员
                              <span className="text-slate-500 font-normal ml-1">
                                (排在筛选出的节点之前，如 DIRECT, 延迟优先)
                              </span>
                            </label>
                            <input
                              value={(g.includes || []).join(', ')}
                              onChange={(e) =>
                                patchGroup(i, {
                                  includes: e.target.value
                                    .split(',')
                                    .map((s) => s.trim())
                                    .filter(Boolean),
                                })
                              }
                              placeholder="自动选择, DIRECT, 香港节点"
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition shadow-xs"
                            />
                          </div>
                        </div>

                        {/* 第二行：纳入正则 + 排除正则 */}
                        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                          <div>
                            <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                              纳入匹配正则
                              <span className="text-slate-500 font-normal ml-1">(符合条件的节点并入此组)</span>
                            </label>
                            <input
                              value={g.filter || ''}
                              onChange={(e) => patchGroup(i, { filter: e.target.value })}
                              placeholder="(?i)香港|HK|Hong Kong"
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition shadow-xs"
                            />
                          </div>
                          <div>
                            <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                              排除匹配正则
                              <span className="text-slate-500 font-normal ml-1">(满足条件的节点被过滤)</span>
                            </label>
                            <input
                              value={g.exclude || ''}
                              onChange={(e) => patchGroup(i, { exclude: e.target.value })}
                              placeholder="(?i)剩余|到期|官网"
                              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition shadow-xs"
                            />
                          </div>
                        </div>

                        {/* 测速组专用参数（紧凑单行） */}
                        {LATENCY_TYPES.includes(g.type) && (
                          <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 pt-1 border-t border-slate-200 dark:border-slate-800/40">
                            <div className="sm:col-span-6">
                              <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                                测速 URL
                              </label>
                              <input
                                value={g.url || ''}
                                onChange={(e) => patchGroup(i, { url: e.target.value })}
                                placeholder="留空使用客户端默认 (https://cp.cloudflare.com/...)"
                                className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 shadow-xs"
                              />
                            </div>
                            <div className="sm:col-span-3">
                              <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                                间隔 (秒)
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
                            <div className="sm:col-span-3">
                              <label className="block text-[10px] font-semibold text-slate-700 dark:text-slate-400 mb-1">
                                容差 (ms)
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

                        {/* 按需展开的高级白名单过滤（默认收敛，避免 18 个冗余按钮占据全屏） */}
                        <div className="pt-1">
                          <button
                            type="button"
                            onClick={() =>
                              setShowAdvancedInGroup((prev) => {
                                const next = new Set(prev);
                                if (next.has(i)) next.delete(i);
                                else next.add(i);
                                return next;
                              })
                            }
                            className="text-[10px] font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 inline-flex items-center gap-1 cursor-pointer"
                          >
                            <span>高级过滤 (协议与国家地区白名单)</span>
                            {isAdvancedOpen ? <ChevronDown size={11} /> : <ChevronRight size={11} />}
                          </button>

                          {isAdvancedOpen && (
                            <div className="mt-2 p-2.5 bg-slate-100/70 dark:bg-slate-900/60 rounded border border-slate-200 dark:border-slate-800/80 space-y-2">
                              <div>
                                <span className="block text-[10px] font-medium text-slate-600 dark:text-slate-500 mb-1">
                                  协议限定 (留空表示不限)
                                </span>
                                <div className="flex flex-wrap gap-1">
                                  {PROTOCOL_OPTIONS.map((p) => {
                                    const on = (g.protocols || []).includes(p);
                                    return (
                                      <button
                                        key={p}
                                        type="button"
                                        onClick={() =>
                                          patchGroup(i, {
                                            protocols: on
                                              ? (g.protocols || []).filter((x) => x !== p)
                                              : [...(g.protocols || []), p],
                                          })
                                        }
                                        className={`text-[10px] px-2 py-0.5 rounded border transition cursor-pointer ${
                                          on
                                            ? 'bg-sky-50 dark:bg-sky-500/20 border-sky-300 dark:border-sky-500/40 text-sky-700 dark:text-sky-300 font-semibold shadow-xs'
                                            : 'bg-white dark:bg-slate-950 border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                                        }`}
                                      >
                                        {p}
                                      </button>
                                    );
                                  })}
                                </div>
                              </div>
                              <div>
                                <span className="block text-[10px] font-medium text-slate-600 dark:text-slate-500 mb-1">
                                  地区限定 (留空表示不限)
                                </span>
                                <div className="flex flex-wrap gap-1">
                                  {REGION_OPTIONS.map((r) => {
                                    const on = (g.regions || []).includes(r);
                                    return (
                                      <button
                                        key={r}
                                        type="button"
                                        onClick={() =>
                                          patchGroup(i, {
                                            regions: on
                                              ? (g.regions || []).filter((x) => x !== r)
                                              : [...(g.regions || []), r],
                                          })
                                        }
                                        className={`text-[10px] px-1.5 py-0.5 rounded border transition cursor-pointer ${
                                          on
                                            ? 'bg-sky-50 dark:bg-sky-500/20 border-sky-300 dark:border-sky-500/40 text-sky-700 dark:text-sky-300 font-semibold shadow-xs'
                                            : 'bg-white dark:bg-slate-950 border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                                        }`}
                                      >
                                        {r}
                                      </button>
                                    );
                                  })}
                                </div>
                              </div>
                            </div>
                          )}
                        </div>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* ==================== 2. 分流规则视图 ==================== */}
          {activeTab === 'rules' && (
            <div className="space-y-2 flex flex-col h-full min-h-[460px]">
              {/* 顶部语法辅助与快捷插入条 */}
              <div className="flex flex-wrap items-center justify-between gap-2 bg-slate-100/80 dark:bg-slate-950/70 p-2.5 rounded-lg border border-slate-200 dark:border-slate-800 text-xs">
                <div className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
                  <span className="font-semibold text-slate-900 dark:text-slate-200">
                    规则清单 ({parsedRules.length} 行)
                  </span>
                  <span className="text-[10px] text-slate-500 font-normal">自上而下首次命中即生效</span>
                </div>

                <div className="flex flex-wrap items-center gap-1 text-[11px]">
                  <span className="text-slate-500 mr-1 text-[10px]">快捷插入:</span>
                  <button
                    type="button"
                    onClick={() => insertRuleSnippet('DOMAIN,dash.yijie.de,选择代理')}
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-50 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
                  >
                    + DOMAIN
                  </button>
                  <button
                    type="button"
                    onClick={() => insertRuleSnippet('DOMAIN-SUFFIX,google.com,选择代理')}
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-50 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
                  >
                    + DOMAIN-SUFFIX
                  </button>
                  <button
                    type="button"
                    onClick={() => insertRuleSnippet('GEOSITE,CN,DIRECT')}
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-50 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
                  >
                    + GEOSITE
                  </button>
                  <button
                    type="button"
                    onClick={() => insertRuleSnippet('GEOIP,CN,DIRECT,no-resolve')}
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-50 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
                  >
                    + GEOIP
                  </button>
                  <button
                    type="button"
                    onClick={() => insertRuleSnippet('RULE-SET,ADBlock,广告拦截')}
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-50 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
                  >
                    + RULE-SET
                  </button>
                  <button
                    type="button"
                    onClick={() => insertRuleSnippet('MATCH,Final')}
                    className="px-2 py-0.5 rounded bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white hover:bg-slate-50 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent font-medium transition cursor-pointer shadow-xs"
                  >
                    + MATCH
                  </button>
                </div>
              </div>

              {/* 沉浸式大规则编辑框 */}
              <div className="flex-1 relative flex flex-col">
                <textarea
                  value={rulesText}
                  onChange={(e) => setRulesText(e.target.value)}
                  spellCheck={false}
                  placeholder={`AND,((DST-PORT,443),(NETWORK,UDP)),REJECT\nDOMAIN,dash.yijie.de,选择代理\nDOMAIN-SUFFIX,google.com,Google\nGEOSITE,CN,DIRECT\nGEOIP,CN,DIRECT\nMATCH,Final`}
                  className="w-full flex-1 min-h-[420px] bg-white dark:bg-slate-950/90 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 focus:ring-1 focus:ring-sky-500 transition resize-y leading-relaxed shadow-inner"
                />
              </div>

              <div className="text-[10px] text-slate-600 dark:text-slate-500 flex items-center justify-between px-1">
                <span>标准格式：类型,载荷,目标组（目标必须与策略组名称或 DIRECT / REJECT 一致）</span>
                <span>MATCH 为兜底规则，格式为 MATCH,目标组</span>
              </div>
            </div>
          )}

          {/* ==================== 3. 规则集视图 ==================== */}
          {activeTab === 'providers' && (
            <div className="space-y-2.5">
              {providers.length === 0 && (
                <div className="text-center py-10 bg-slate-50 dark:bg-slate-950/30 border border-dashed border-slate-300 dark:border-slate-800 rounded-lg">
                  <p className="text-xs text-slate-600 dark:text-slate-500">
                    暂未添加规则集。规则集用于在分流规则中使用 RULE-SET 引用远端订阅规则。
                  </p>
                  <button
                    onClick={() => setProviders([emptyProvider()])}
                    className="mt-3 px-3 py-1.5 rounded-lg bg-sky-500 text-white text-xs font-medium hover:bg-sky-600 transition inline-flex items-center gap-1 shadow-sm"
                  >
                    <Plus size={12} /> 添加规则集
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
                            placeholder="规则集标识（RULE-SET 引用名）"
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

                        <div className="sm:col-span-3 flex items-center gap-1.5 text-xs text-slate-700 dark:text-slate-400 font-medium">
                          <label className="flex items-center gap-1.5 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={p.lazy ?? true}
                              onChange={(e) => patchProvider(i, { lazy: e.target.checked })}
                              className="accent-sky-500 w-3.5 h-3.5"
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

                      {/* URL 行 */}
                      <div>
                        <input
                          value={p.url || ''}
                          onChange={(e) => patchProvider(i, { url: e.target.value })}
                          placeholder="规则集远端 URL 地址 (如 https://example.com/rules.yaml)"
                          className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500"
                        />
                      </div>
                    </div>
                  ))}
                  <p className="text-[10px] text-slate-600 dark:text-slate-500 px-1">
                    提示：建议保持 lazy 勾选。未启用 lazy 时客户端启动会强制同步拉取远端 URL。
                  </p>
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
              <div className="text-[11px] font-semibold text-slate-700 dark:text-slate-400">校验提示（{warnings.length}）</div>
              <div className="max-h-28 overflow-y-auto space-y-1 rounded-lg border border-amber-200 dark:border-slate-800 bg-amber-50/50 dark:bg-slate-950 px-3 py-2">
                {warnings.map((w, i) => (
                  <div key={i} className="text-[11px] text-amber-800 dark:text-amber-300/90 break-all font-medium">
                    • {w}
                  </div>
                ))}
              </div>
            </div>
          )}

          {error && (
            <div className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-500/10 border border-rose-200 dark:border-rose-500/20 rounded-lg px-3 py-2 flex items-center gap-2 font-medium">
              <AlertCircle size={14} className="text-rose-600 dark:text-rose-400 shrink-0" />
              <span>{error}</span>
            </div>
          )}
        </div>

        {/* 底部按钮栏 */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-slate-50/80 dark:bg-slate-900/90">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-sm"
          >
            {savedWithWarnings ? '关闭' : '取消'}
          </button>
          <div className="flex items-center gap-2">
            <button
              onClick={handleValidate}
              disabled={validating || saving}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent disabled:opacity-50 transition flex items-center gap-1.5 cursor-pointer shadow-sm"
            >
              {validating ? <Loader2 size={12} className="animate-spin text-sky-500" /> : null}
              <span>校验方案</span>
            </button>
            <button
              onClick={handleSubmit}
              disabled={saving || validating}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
            >
              {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
              <span>{saving ? '保存中...' : '保存'}</span>
            </button>
            {savedWithWarnings && (
              <button
                onClick={onClose}
                className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition cursor-pointer shadow-sm"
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
