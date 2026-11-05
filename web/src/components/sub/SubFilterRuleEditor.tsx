import React, { useState, useMemo, useEffect } from 'react';
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Code,
  FlaskConical,
  Plus,
  ShieldAlert,
  SlidersHorizontal,
  Tag,
  Trash2,
  X,
  XCircle,
} from 'lucide-react';
import {
  cleanGoRegexForJS,
  escapeRegexToken,
  findMatchingToken,
  regexToTokens,
  safeRegexMatch,
  tokensToRegex,
  validateRegex,
} from '../../utils/regex';

export interface SubFilterRuleEditorProps {
  filter: string;
  exclude: string;
  onlySelfBuilt?: boolean;
  excludeSongzhong?: boolean;
  selfBuiltNodes: {
    id: string;
    name: string;
    host: string;
    flag: string;
    formattedNames: string[];
  }[];
  onChange: (patch: {
    filter?: string;
    exclude?: string;
    only_self_built?: boolean;
    exclude_songzhong?: boolean;
  }) => void;
}

export type EvalStatus = 'included' | 'excluded' | 'ignored';

export interface EvalResult {
  matched: boolean;
  status: EvalStatus;
  reason: string;
}

// 常用地区定义及其对应的关键字集合
const REGION_DEFINITIONS = [
  { code: 'HK', flag: '🇭🇰', label: '香港', keywords: ['香港', 'HK', 'Hong Kong', '🇭🇰'] },
  { code: 'JP', flag: '🇯🇵', label: '日本', keywords: ['日本', 'JP', 'Japan', '🇯🇵'] },
  { code: 'SG', flag: '🇸🇬', label: '新加坡', keywords: ['新加坡', 'SG', 'Singapore', '狮城', '🇸🇬'] },
  { code: 'US', flag: '🇺🇸', label: '美国', keywords: ['美国', 'US', 'United States', '美', '🇺🇸'] },
  { code: 'TW', flag: '🇹🇼', label: '台湾', keywords: ['台湾', 'TW', 'Taiwan', '台', '🇹🇼'] },
  { code: 'KR', flag: '🇰🇷', label: '韩国', keywords: ['韩国', 'KR', 'Korea', '韩', '🇰🇷'] },
  { code: 'GB', flag: '🇬🇧', label: '英国', keywords: ['英国', 'UK', 'United Kingdom', '英', '🇬🇧'] },
  { code: 'DE', flag: '🇩🇪', label: '德国', keywords: ['德国', 'DE', 'Germany', '德', '🇩🇪'] },
];

// 常用属性与线路预设
const LINE_PRESETS = ['IPLC', 'IEPL', 'BGP', 'CN2', '9929', 'CMIN2', '专线', '原生', '住宅'];

// 常用业务场景预设
const SCENE_PRESETS = ['ChatGPT', 'OpenAI', 'Claude', 'Netflix', 'Disney+', 'YouTube', 'TikTok', '4K'];

// 常用倍率预设
const RATIO_PRESETS = ['0.1x', '0.5x', '1x', '低倍率'];

// 常用垃圾节点排除预设
const EXCLUDE_GARBAGE_PRESETS = ['到期', '官网', '重置', '剩余流量', '试用', '故障', '公告', '更新', '0.0x', '返佣', '群'];

export const SubFilterRuleEditor: React.FC<SubFilterRuleEditorProps> = ({
  filter,
  exclude,
  onlySelfBuilt = false,
  excludeSongzhong = false,
  selfBuiltNodes,
  onChange,
}) => {
  // 检查初始是否为复杂正则（如果包含高阶语法，默认进入原生模式以便不破坏语法）
  const parsedFilter = useMemo(() => regexToTokens(filter), [filter]);
  const parsedExclude = useMemo(() => regexToTokens(exclude), [exclude]);
  const isInitiallyComplex = parsedFilter.isComplex || parsedExclude.isComplex;

  const [mode, setMode] = useState<'visual' | 'raw'>(isInitiallyComplex ? 'raw' : 'visual');
  const [includeInput, setIncludeInput] = useState('');
  const [excludeInput, setExcludeInput] = useState('');

  // 测试台自定义测样输入
  const [testNodeName, setTestNodeName] = useState('🇭🇰 香港 01 | [IPLC] 专线 500M [VLESS]');
  const [showAllNodes, setShowAllNodes] = useState(false);

  // 语法检测
  const filterValidation = useMemo(() => validateRegex(filter), [filter]);
  const excludeValidation = useMemo(() => validateRegex(exclude), [exclude]);

  // 标签提取
  const includeTokens = parsedFilter.tokens;
  const excludeTokens = parsedExclude.tokens;

  // 范围判定
  const isSelfOnlyScope = Boolean(onlySelfBuilt);
  const isAllScope = !isSelfOnlyScope && !filter && !exclude;
  const isRuleScope = !isSelfOnlyScope && !isAllScope;

  // 检查某个地区预设是否已在标签中全部或部分激活
  const isRegionActive = (reg: typeof REGION_DEFINITIONS[number]) => {
    return reg.keywords.some((kw) => includeTokens.includes(kw));
  };

  // 切换地区选择
  const toggleRegion = (reg: typeof REGION_DEFINITIONS[number]) => {
    const active = isRegionActive(reg);
    let nextTokens: string[];
    if (active) {
      // 移除该地区的所有关键字
      nextTokens = includeTokens.filter((t) => !reg.keywords.includes(t));
    } else {
      // 添加该地区常用关键字
      const toAdd = reg.keywords.filter((k) => !includeTokens.includes(k));
      nextTokens = [...includeTokens, ...toAdd];
    }
    const newFilter = tokensToRegex(nextTokens);
    onChange({ filter: newFilter, only_self_built: false });
  };

  // 添加单个或多个包含标签
  const handleAddIncludeTokens = (inputStr: string) => {
    const parts = inputStr
      .split(/[,|，\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length === 0) return;

    const nextTokens = Array.from(new Set([...includeTokens, ...parts]));
    const newFilter = tokensToRegex(nextTokens);
    onChange({ filter: newFilter, only_self_built: false });
    setIncludeInput('');
  };

  // 移除包含标签
  const handleRemoveIncludeToken = (tokenToRemove: string) => {
    const nextTokens = includeTokens.filter((t) => t !== tokenToRemove);
    const newFilter = tokensToRegex(nextTokens);
    onChange({ filter: newFilter, only_self_built: false });
  };

  // 添加单个或多个排除标签
  const handleAddExcludeTokens = (inputStr: string) => {
    const parts = inputStr
      .split(/[,|，\s]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length === 0) return;

    const nextTokens = Array.from(new Set([...excludeTokens, ...parts]));
    const newExclude = tokensToRegex(nextTokens);
    onChange({ exclude: newExclude });
    setExcludeInput('');
  };

  // 移除排除标签
  const handleRemoveExcludeToken = (tokenToRemove: string) => {
    const nextTokens = excludeTokens.filter((t) => t !== tokenToRemove);
    const newExclude = tokensToRegex(nextTokens);
    onChange({ exclude: newExclude });
  };

  // 切换排除预设
  const toggleExcludePreset = (preset: string) => {
    if (excludeTokens.includes(preset)) {
      handleRemoveExcludeToken(preset);
    } else {
      handleAddExcludeTokens(preset);
    }
  };

  // 测试单条节点名称是否命中当前规则
  const evaluateNodeName = (name: string, isSelfNode = false): EvalResult => {
    // 1. 若配置了防送中，且节点名称含有 [送中] 标记
    if (excludeSongzhong && (name.includes('[送中]') || name.includes('送中'))) {
      return {
        matched: false,
        status: 'excluded',
        reason: '命中送中受限过滤 (包含 [送中] 特征)',
      };
    }

    // 2. 检查排除正则（优先级最高）
    if (exclude && safeRegexMatch(exclude, name)) {
      const hitToken = findMatchingToken(exclude, name);
      return {
        matched: false,
        status: 'excluded',
        reason: hitToken ? `命中排除词: "${hitToken}"` : '命中底层排除正则',
      };
    }

    // 3. 仅自建模式
    if (isSelfOnlyScope) {
      if (isSelfNode) {
        return {
          matched: true,
          status: 'included',
          reason: '自建专属模式，系统全量纳入',
        };
      } else {
        return {
          matched: false,
          status: 'ignored',
          reason: '仅自建模式下，隔离外部节点',
        };
      }
    }

    // 4. 包含规则检查
    if (filter) {
      if (safeRegexMatch(filter, name)) {
        const hitToken = findMatchingToken(filter, name);
        return {
          matched: true,
          status: 'included',
          reason: hitToken ? `命中包含规则: "${hitToken}"` : '符合底层纳入正则',
        };
      } else {
        return {
          matched: false,
          status: 'ignored',
          reason: '未匹配包含正则关键词',
        };
      }
    }

    // 5. 无正则时匹配全部
    return {
      matched: true,
      status: 'included',
      reason: '全量模式，默认纳入全部可用节点',
    };
  };

  // 计算现有自建节点的匹配情况
  const selfNodeStats = useMemo(() => {
    const list = selfBuiltNodes.map((node) => {
      // 遍历 formattedNames 测试
      const candidateNames = node.formattedNames?.length > 0 ? node.formattedNames : [node.name];
      let bestResult: EvalResult = {
        matched: false,
        status: 'ignored',
        reason: '未匹配',
      };

      for (const cName of candidateNames) {
        const res = evaluateNodeName(cName, true);
        if (res.status === 'excluded') {
          bestResult = res;
          break;
        }
        if (res.matched) {
          bestResult = res;
          break;
        }
        bestResult = res;
      }

      return {
        ...node,
        evalResult: bestResult,
      };
    });

    const included = list.filter((n) => n.evalResult.matched);
    const excluded = list.filter((n) => n.evalResult.status === 'excluded');
    const ignored = list.filter((n) => n.evalResult.status === 'ignored');

    return { list, included, excluded, ignored };
  }, [selfBuiltNodes, filter, exclude, onlySelfBuilt, excludeSongzhong]);

  // 测样框实时测试结果
  const testResult = useMemo(() => {
    if (!testNodeName.trim()) return null;
    return evaluateNodeName(testNodeName.trim(), false);
  }, [testNodeName, filter, exclude, onlySelfBuilt, excludeSongzhong]);

  return (
    <div className="p-3.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-3">
      {/* 顶部标题与模式切换 */}
      <div className="flex flex-wrap items-center justify-between gap-2 pb-2.5 border-b border-slate-200/80 dark:border-slate-800/80">
        <div>
          <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
            <Tag size={13} className="text-sky-600 dark:text-sky-400" />
            <span>节点纳入与排除规则 (filter / exclude)</span>
          </label>
          <p className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
            可视化快捷圈选多地区与属性，过滤垃圾广告节点，实时防呆校验
          </p>
        </div>

        {/* 模式切换药丸 */}
        <div className="flex items-center p-0.5 rounded-md bg-slate-200/70 dark:bg-slate-800/70 text-xs">
          <button
            type="button"
            onClick={() => setMode('visual')}
            className={`px-2.5 py-1 rounded text-2xs font-medium transition cursor-pointer flex items-center space-x-1 ${
              mode === 'visual'
                ? 'bg-white dark:bg-slate-900 text-slate-900 dark:text-white shadow-2xs font-semibold'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
            }`}
          >
            <SlidersHorizontal size={11} />
            <span>可视化标签模式</span>
          </button>
          <button
            type="button"
            onClick={() => setMode('raw')}
            className={`px-2.5 py-1 rounded text-2xs font-medium transition cursor-pointer flex items-center space-x-1 ${
              mode === 'raw'
                ? 'bg-white dark:bg-slate-900 text-slate-900 dark:text-white shadow-2xs font-semibold'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
            }`}
          >
            <Code size={11} />
            <span>高级原生正则</span>
          </button>
        </div>
      </div>

      {/* 第一部分：目标范围快速单选 */}
      <div className="space-y-1.5">
        <div className="text-2xs font-medium text-slate-500 dark:text-slate-400">基础范围设定:</div>
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => onChange({ filter: '', exclude: '', only_self_built: false })}
            className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1.5 ${
              isAllScope
                ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-900 dark:border-slate-100 shadow-2xs'
                : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
            }`}
          >
            <span>全部节点 (自建 + 外部订阅)</span>
          </button>

          <button
            type="button"
            onClick={() => onChange({ filter: '', exclude: '', only_self_built: true })}
            className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1.5 ${
              isSelfOnlyScope
                ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-900 dark:border-slate-100 shadow-2xs'
                : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
            }`}
            title="完全隔离外部机场节点，仅圈选本系统自建 VPS 节点"
          >
            <span>仅限自建节点 (系统全量自建)</span>
          </button>

          <button
            type="button"
            onClick={() => onChange({ only_self_built: false })}
            className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1.5 ${
              isRuleScope
                ? 'bg-sky-700 text-white dark:bg-sky-500 dark:text-white border-sky-700 dark:border-sky-500 shadow-2xs'
                : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
            }`}
          >
            <span>条件筛选模式 (地区 / 属性 / 正则)</span>
          </button>
        </div>
      </div>

      {/* 第二部分：可视化标签模式 */}
      {mode === 'visual' && !isSelfOnlyScope && (
        <div className="space-y-3 pt-1">
          {/* A. 快捷常用地区多选 */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
                快捷多选常用地区:
              </span>
              <span className="text-2xs text-slate-400">支持点击多选组合</span>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {REGION_DEFINITIONS.map((reg) => {
                const active = isRegionActive(reg);
                return (
                  <button
                    key={reg.code}
                    type="button"
                    onClick={() => toggleRegion(reg)}
                    className={`px-2 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1 ${
                      active
                        ? 'bg-sky-50 dark:bg-sky-950/60 border-sky-300 dark:border-sky-700 text-sky-700 dark:text-sky-300 font-semibold'
                        : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
                    }`}
                  >
                    <span>{reg.flag}</span>
                    <span>{reg.label}</span>
                    {active && <Check size={11} className="text-sky-600 dark:text-sky-400 ml-0.5" />}
                  </button>
                );
              })}
            </div>
          </div>

          {/* B. 包含关键词标签编辑器 */}
          <div className="space-y-1.5 p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
            <div className="flex flex-wrap items-center justify-between gap-1">
              <span className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
                包含关键词标签 (命中任一即纳入此组):
              </span>
              {includeTokens.length > 0 && (
                <button
                  type="button"
                  onClick={() => onChange({ filter: '', only_self_built: false })}
                  className="text-2xs text-rose-500 hover:underline cursor-pointer"
                >
                  清空包含标签
                </button>
              )}
            </div>

            {/* 标签列表 */}
            <div className="flex flex-wrap items-center gap-1.5 min-h-[28px]">
              {includeTokens.map((token) => (
                <span
                  key={token}
                  className="inline-flex items-center space-x-1 px-2 py-0.5 rounded text-xs bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800"
                >
                  <span className="font-mono text-2xs">{token}</span>
                  <button
                    type="button"
                    onClick={() => handleRemoveIncludeToken(token)}
                    className="hover:text-rose-500 cursor-pointer p-0.5"
                    title={`移除标签 "${token}"`}
                  >
                    <X size={10} />
                  </button>
                </span>
              ))}

              {includeTokens.length === 0 && (
                <span className="text-2xs text-slate-400 italic">
                  未配置包含标签（默认匹配全部可用节点）
                </span>
              )}
            </div>

            {/* 添加标签输入栏 */}
            <div className="flex items-center space-x-1.5 pt-1">
              <input
                type="text"
                value={includeInput}
                onChange={(e) => setIncludeInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    handleAddIncludeTokens(includeInput);
                  }
                }}
                placeholder="输入关键词后按回车，多个以空格或逗号分隔..."
                className="flex-1 bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700 rounded px-2 py-1 text-xs text-slate-800 dark:text-slate-200 outline-none focus:border-sky-500"
              />
              <button
                type="button"
                disabled={!includeInput.trim()}
                onClick={() => handleAddIncludeTokens(includeInput)}
                className="px-2.5 py-1 rounded bg-sky-600 hover:bg-sky-700 disabled:opacity-40 text-white text-xs font-medium cursor-pointer transition flex items-center space-x-1 shrink-0"
              >
                <Plus size={12} />
                <span>添加</span>
              </button>
            </div>

            {/* 常用预设快捷添加芯片 */}
            <div className="pt-1.5 space-y-1">
              <div className="flex flex-wrap items-center gap-1 text-2xs text-slate-500 dark:text-slate-400">
                <span className="shrink-0">常用线路:</span>
                {LINE_PRESETS.map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => handleAddIncludeTokens(p)}
                    className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 hover:bg-sky-50 dark:hover:bg-sky-950/40 text-slate-600 dark:text-slate-400 hover:text-sky-600 border border-slate-200/80 dark:border-slate-700 cursor-pointer transition font-mono"
                  >
                    +{p}
                  </button>
                ))}
              </div>

              <div className="flex flex-wrap items-center gap-1 text-2xs text-slate-500 dark:text-slate-400">
                <span className="shrink-0">业务场景:</span>
                {SCENE_PRESETS.map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => handleAddIncludeTokens(p)}
                    className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 hover:bg-sky-50 dark:hover:bg-sky-950/40 text-slate-600 dark:text-slate-400 hover:text-sky-600 border border-slate-200/80 dark:border-slate-700 cursor-pointer transition font-mono"
                  >
                    +{p}
                  </button>
                ))}
                {RATIO_PRESETS.map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => handleAddIncludeTokens(p)}
                    className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 hover:bg-sky-50 dark:hover:bg-sky-950/40 text-slate-600 dark:text-slate-400 hover:text-sky-600 border border-slate-200/80 dark:border-slate-700 cursor-pointer transition font-mono"
                  >
                    +{p}
                  </button>
                ))}
              </div>
            </div>

            {/* 生成的底层正则实时预览 */}
            {filter && (
              <div className="pt-1.5 border-t border-slate-100 dark:border-slate-800/80 flex items-center space-x-1.5 text-2xs">
                <span className="text-slate-400 shrink-0">实时生成正则:</span>
                <code
                  className="font-mono text-slate-600 dark:text-slate-400 truncate bg-slate-100 dark:bg-slate-800 px-1 py-0.5 rounded max-w-full"
                  title={filter}
                >
                  {filter}
                </code>
              </div>
            )}
          </div>

          {/* C. 排除关键词标签编辑器 */}
          <div className="space-y-1.5 p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
            <div className="flex flex-wrap items-center justify-between gap-1">
              <span className="text-2xs font-semibold text-rose-700 dark:text-rose-400 flex items-center space-x-1">
                <ShieldAlert size={12} />
                <span>排除关键词标签 (命中任一即直接剔除，优先级高于包含):</span>
              </span>
              {excludeTokens.length > 0 && (
                <button
                  type="button"
                  onClick={() => onChange({ exclude: '' })}
                  className="text-2xs text-rose-500 hover:underline cursor-pointer"
                >
                  清空排除标签
                </button>
              )}
            </div>

            {/* 排除标签列表 */}
            <div className="flex flex-wrap items-center gap-1.5 min-h-[28px]">
              {excludeTokens.map((token) => (
                <span
                  key={token}
                  className="inline-flex items-center space-x-1 px-2 py-0.5 rounded text-xs bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 border border-rose-200 dark:border-rose-900/60"
                >
                  <span className="font-mono text-2xs">{token}</span>
                  <button
                    type="button"
                    onClick={() => handleRemoveExcludeToken(token)}
                    className="hover:text-rose-800 dark:hover:text-rose-200 cursor-pointer p-0.5"
                    title={`移除排除标签 "${token}"`}
                  >
                    <X size={10} />
                  </button>
                </span>
              ))}

              {excludeTokens.length === 0 && (
                <span className="text-2xs text-slate-400 italic">
                  未配置排除规则（不主动剔除任何节点）
                </span>
              )}
            </div>

            {/* 添加排除标签输入栏 */}
            <div className="flex items-center space-x-1.5 pt-1">
              <input
                type="text"
                value={excludeInput}
                onChange={(e) => setExcludeInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    handleAddExcludeTokens(excludeInput);
                  }
                }}
                placeholder="输入需排除的关键词后按回车，如 到期、官网..."
                className="flex-1 bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700 rounded px-2 py-1 text-xs text-slate-800 dark:text-slate-200 outline-none focus:border-rose-500"
              />
              <button
                type="button"
                disabled={!excludeInput.trim()}
                onClick={() => handleAddExcludeTokens(excludeInput)}
                className="px-2.5 py-1 rounded bg-rose-600 hover:bg-rose-700 disabled:opacity-40 text-white text-xs font-medium cursor-pointer transition flex items-center space-x-1 shrink-0"
              >
                <Plus size={12} />
                <span>排除</span>
              </button>
            </div>

            {/* 常见垃圾/失效特征快捷排除预设 */}
            <div className="pt-1.5 flex flex-wrap items-center gap-1 text-2xs text-slate-500 dark:text-slate-400">
              <span className="shrink-0 text-slate-600 dark:text-slate-400 font-medium">常用垃圾节点过滤:</span>
              {EXCLUDE_GARBAGE_PRESETS.map((p) => {
                const active = excludeTokens.includes(p);
                return (
                  <button
                    key={p}
                    type="button"
                    onClick={() => toggleExcludePreset(p)}
                    className={`px-1.5 py-0.5 rounded border transition cursor-pointer font-mono ${
                      active
                        ? 'bg-rose-100 dark:bg-rose-950/80 border-rose-300 dark:border-rose-800 text-rose-700 dark:text-rose-300 font-semibold'
                        : 'bg-slate-100 dark:bg-slate-800 hover:bg-rose-50 dark:hover:bg-rose-950/40 text-slate-600 dark:text-slate-400 hover:text-rose-600 border-slate-200/80 dark:border-slate-700'
                    }`}
                  >
                    {active ? `✓ ${p}` : `+${p}`}
                  </button>
                );
              })}
            </div>

            {/* 生成的排除正则实时预览 */}
            {exclude && (
              <div className="pt-1.5 border-t border-slate-100 dark:border-slate-800/80 flex items-center space-x-1.5 text-2xs">
                <span className="text-slate-400 shrink-0">实时排除正则:</span>
                <code
                  className="font-mono text-rose-600 dark:text-rose-400 truncate bg-slate-100 dark:bg-slate-800 px-1 py-0.5 rounded max-w-full"
                  title={exclude}
                >
                  {exclude}
                </code>
              </div>
            )}
          </div>
        </div>
      )}

      {/* 第三部分：高级原生正则模式 */}
      {mode === 'raw' && !isSelfOnlyScope && (
        <div className="space-y-2.5 pt-1">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            {/* Filter 输入框与防呆校验 */}
            <div className="space-y-1">
              <div className="flex items-center justify-between">
                <label className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
                  底层纳入正则 (filter)
                </label>
                {filter && (
                  <span
                    className={`text-2xs flex items-center space-x-0.5 font-medium ${
                      filterValidation.valid ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-500'
                    }`}
                  >
                    {filterValidation.valid ? (
                      <>
                        <CheckCircle2 size={11} />
                        <span>语法正确</span>
                      </>
                    ) : (
                      <>
                        <AlertCircle size={11} />
                        <span>语法异常</span>
                      </>
                    )}
                  </span>
                )}
              </div>
              <input
                value={filter || ''}
                onChange={(e) => onChange({ filter: e.target.value, only_self_built: false })}
                placeholder="留空匹配全部，如 (?i)HK|香港|IPLC"
                className={`w-full bg-white dark:bg-slate-900 border rounded-sm px-2.5 py-1.5 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none transition ${
                  filterValidation.valid
                    ? 'border-slate-200 dark:border-slate-800 focus:border-sky-500'
                    : 'border-rose-400 dark:border-rose-700 bg-rose-50/20'
                }`}
              />
              {!filterValidation.valid && (
                <div className="text-2xs text-rose-600 dark:text-rose-400 flex items-start space-x-1 p-1.5 rounded bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900/60">
                  <AlertCircle size={12} className="shrink-0 mt-0.5" />
                  <span>正则语法错误: {filterValidation.error}</span>
                </div>
              )}
            </div>

            {/* Exclude 输入框与防呆校验 */}
            <div className="space-y-1">
              <div className="flex items-center justify-between">
                <label className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
                  底层排除正则 (exclude)
                </label>
                {exclude && (
                  <span
                    className={`text-2xs flex items-center space-x-0.5 font-medium ${
                      excludeValidation.valid ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-500'
                    }`}
                  >
                    {excludeValidation.valid ? (
                      <>
                        <CheckCircle2 size={11} />
                        <span>语法正确</span>
                      </>
                    ) : (
                      <>
                        <AlertCircle size={11} />
                        <span>语法异常</span>
                      </>
                    )}
                  </span>
                )}
              </div>
              <input
                value={exclude || ''}
                onChange={(e) => onChange({ exclude: e.target.value })}
                placeholder="匹配正则的节点将被剔除，如 (?i)到期|官网"
                className={`w-full bg-white dark:bg-slate-900 border rounded-sm px-2.5 py-1.5 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none transition ${
                  excludeValidation.valid
                    ? 'border-slate-200 dark:border-slate-800 focus:border-rose-500'
                    : 'border-rose-400 dark:border-rose-700 bg-rose-50/20'
                }`}
              />
              {!excludeValidation.valid && (
                <div className="text-2xs text-rose-600 dark:text-rose-400 flex items-start space-x-1 p-1.5 rounded bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900/60">
                  <AlertCircle size={12} className="shrink-0 mt-0.5" />
                  <span>正则语法错误: {excludeValidation.error}</span>
                </div>
              )}
            </div>
          </div>

          {/* 正则速查便签 */}
          <div className="flex flex-wrap items-center gap-2 text-2xs text-slate-500 dark:text-slate-400 px-1">
            <span className="font-semibold text-slate-600 dark:text-slate-300">语法提示:</span>
            <span><code className="font-mono bg-slate-100 dark:bg-slate-800 px-1 py-0.5 rounded">(?i)</code> 忽略大小写</span>
            <span><code className="font-mono bg-slate-100 dark:bg-slate-800 px-1 py-0.5 rounded">A|B</code> 或逻辑</span>
            <span><code className="font-mono bg-slate-100 dark:bg-slate-800 px-1 py-0.5 rounded">.*</code> 匹配任意内容</span>
          </div>
        </div>
      )}

      {/* 第四部分：过滤送中节点联动 */}
      <div className="flex items-center justify-between p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 transition">
        <label className="flex items-start space-x-2.5 cursor-pointer select-none flex-1">
          <input
            type="checkbox"
            checked={Boolean(excludeSongzhong)}
            onChange={(e) => onChange({ exclude_songzhong: e.target.checked })}
            className="rounded-sm border-slate-300 dark:border-slate-700 text-sky-600 focus:ring-sky-500 cursor-pointer h-4 w-4 mt-0.5"
          />
          <div className="space-y-0.5 flex-1">
            <div className="flex items-center space-x-2">
              <span className="font-semibold text-xs text-slate-800 dark:text-slate-200">
                过滤送中受限节点
              </span>
              {excludeSongzhong && (
                <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 shrink-0">
                  已排除送中
                </span>
              )}
            </div>
            <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
              自动剔除被 Google / YouTube 识别为中国大陆的受限节点，避免引发风控与服务封锁
            </p>
          </div>
        </label>
      </div>

      {/* 第五部分：防呆实时匹配验证沙盒 (Live Test & Sandbox Preview) */}
      <div className="space-y-2.5 pt-1">
        {/* 自建节点实时匹配状态反馈 */}
        <div className="p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-1.5">
            <div className="flex items-center space-x-1.5 text-xs font-semibold text-slate-800 dark:text-slate-200">
              <FlaskConical size={13} className="text-sky-600 dark:text-sky-400" />
              <span>当前自建节点匹配沙盒:</span>
              <span className="text-slate-500 dark:text-slate-400 text-2xs font-normal">
                (系统自建共 {selfBuiltNodes.length} 个:
                <span className="text-emerald-600 dark:text-emerald-400 font-semibold mx-1">
                  纳入 {selfNodeStats.included.length}
                </span>
                /
                <span className="text-rose-500 font-semibold mx-1">
                  排除 {selfNodeStats.excluded.length}
                </span>
                / 未命中 {selfNodeStats.ignored.length})
              </span>
            </div>

            {selfNodeStats.list.length > 4 && (
              <button
                type="button"
                onClick={() => setShowAllNodes(!showAllNodes)}
                className="text-2xs text-sky-600 dark:text-sky-400 hover:underline cursor-pointer font-medium"
              >
                {showAllNodes ? '收起列表 ▲' : `展开全部 (${selfNodeStats.list.length}) ▼`}
              </button>
            )}
          </div>

          {selfNodeStats.list.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5">
              {(showAllNodes ? selfNodeStats.list : selfNodeStats.list.slice(0, 4)).map((sn) => {
                const isInc = sn.evalResult.matched;
                const isExc = sn.evalResult.status === 'excluded';
                return (
                  <span
                    key={sn.id}
                    className={`inline-flex items-center space-x-1 px-2 py-0.5 rounded text-2xs border transition ${
                      isInc
                        ? 'bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 border-emerald-200 dark:border-emerald-800'
                        : isExc
                        ? 'bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-900/60'
                        : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                    }`}
                    title={`${sn.name} | ${sn.evalResult.reason}`}
                  >
                    <span>{sn.flag}</span>
                    <span className="font-medium max-w-[140px] truncate">{sn.name}</span>
                    {isInc ? (
                      <CheckCircle2 size={11} className="text-emerald-600 dark:text-emerald-400 shrink-0" />
                    ) : isExc ? (
                      <XCircle size={11} className="text-rose-500 shrink-0" />
                    ) : (
                      <span className="w-1.5 h-1.5 rounded-full bg-slate-300 dark:bg-slate-600 shrink-0 inline-block" />
                    )}
                  </span>
                );
              })}
            </div>
          ) : (
            <div className="text-2xs text-slate-400 italic">
              当前系统内暂无自建节点，规则将主要对外部机场订阅节点生效
            </div>
          )}
        </div>

        {/* 交互式测样台 */}
        <div className="p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
              交互式测样台 (输入或粘贴任意节点名称进行匹配测试):
            </span>
            <div className="flex items-center space-x-1">
              <span className="text-2xs text-slate-400">快速填入示例:</span>
              <button
                type="button"
                onClick={() => setTestNodeName('🇭🇰 香港 01 | [IPLC] 专线 500M [VLESS]')}
                className="text-2xs text-sky-600 hover:underline cursor-pointer"
              >
                香港IPLC
              </button>
              <span className="text-slate-300">·</span>
              <button
                type="button"
                onClick={() => setTestNodeName('🇯🇵 日本 02 | 官网: vpn.com (剩余流量: 20GB)')}
                className="text-2xs text-sky-600 hover:underline cursor-pointer"
              >
                日本广告
              </button>
              <span className="text-slate-300">·</span>
              <button
                type="button"
                onClick={() => setTestNodeName('🇺🇸 美国 01 | BGP 原生 [送中]')}
                className="text-2xs text-sky-600 hover:underline cursor-pointer"
              >
                美国送中
              </button>
            </div>
          </div>

          <div className="flex items-center space-x-2">
            <input
              type="text"
              value={testNodeName}
              onChange={(e) => setTestNodeName(e.target.value)}
              placeholder="输入待测试的节点名称..."
              className="flex-1 bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700 rounded px-2.5 py-1 text-xs text-slate-800 dark:text-slate-200 font-mono outline-none focus:border-sky-500"
            />
            {testNodeName && (
              <button
                type="button"
                onClick={() => setTestNodeName('')}
                className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 p-1 cursor-pointer"
                title="清空测样输入"
              >
                <X size={13} />
              </button>
            )}
          </div>

          {/* 实时裁决结果展示 */}
          {testResult && (
            <div
              className={`p-2 rounded text-xs flex items-center justify-between border transition ${
                testResult.matched
                  ? 'bg-emerald-50/80 dark:bg-emerald-950/40 border-emerald-200 dark:border-emerald-800/80 text-emerald-800 dark:text-emerald-300'
                  : testResult.status === 'excluded'
                  ? 'bg-rose-50/80 dark:bg-rose-950/40 border-rose-200 dark:border-rose-900/60 text-rose-800 dark:text-rose-300'
                  : 'bg-slate-100/80 dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400'
              }`}
            >
              <div className="flex items-center space-x-1.5 min-w-0 flex-1">
                {testResult.matched ? (
                  <CheckCircle2 size={14} className="text-emerald-600 dark:text-emerald-400 shrink-0" />
                ) : testResult.status === 'excluded' ? (
                  <XCircle size={14} className="text-rose-600 dark:text-rose-400 shrink-0" />
                ) : (
                  <AlertCircle size={14} className="text-slate-400 shrink-0" />
                )}
                <span className="font-semibold shrink-0">
                  {testResult.matched
                    ? '裁决: 成功纳入此策略组'
                    : testResult.status === 'excluded'
                    ? '裁决: 已被明确排除'
                    : '裁决: 未纳入 (不符合包含条件)'}
                </span>
                <span className="text-2xs truncate opacity-85">({testResult.reason})</span>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
