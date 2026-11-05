import React, { useState, useMemo, useRef, useEffect } from 'react';
import {
  AlertCircle,
  CheckCircle2,
  Code,
  FlaskConical,
  Plus,
  ShieldAlert,
  SlidersHorizontal,
  Tag,
  X,
  XCircle,
} from 'lucide-react';
import {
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
  groupName?: string;
  scopeMode?: 'rule' | 'all' | 'self';
  onlySelfBuilt?: boolean;
  excludeSongzhong?: boolean;
  /** 防送中专属组：过滤送中由渲染期强制开启，UI 上锁定避免「改了却无效」 */
  lockExcludeSongzhong?: boolean;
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
    scope_mode?: 'rule' | 'all' | 'self';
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

export const SubFilterRuleEditor: React.FC<SubFilterRuleEditorProps> = ({
  filter,
  exclude,
  groupName,
  scopeMode: externalScopeMode,
  onlySelfBuilt = false,
  excludeSongzhong = false,
  lockExcludeSongzhong = false,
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

  const includeInputRef = useRef<HTMLInputElement>(null);
  const excludeInputRef = useRef<HTMLInputElement>(null);

  // 节点测试输入
  const [testNodeName, setTestNodeName] = useState('');
  const [showAllNodes, setShowAllNodes] = useState(false);

  // 语法检测
  const filterValidation = useMemo(() => validateRegex(filter), [filter]);
  const excludeValidation = useMemo(() => validateRegex(exclude), [exclude]);

  // 标签提取
  const includeTokens = parsedFilter.tokens;
  const excludeTokens = parsedExclude.tokens;

  // 基础范围模式：'rule' (条件筛选) | 'all' (全部节点) | 'self' (仅自建)
  const [scopeMode, setScopeMode] = useState<'rule' | 'all' | 'self'>(() => {
    if (externalScopeMode) return externalScopeMode;
    if (onlySelfBuilt) return 'self';
    if (filter || exclude) return 'rule';
    return 'all';
  });

  // 外部属性联动同步
  useEffect(() => {
    if (externalScopeMode && externalScopeMode !== scopeMode) {
      setScopeMode(externalScopeMode);
    }
  }, [externalScopeMode]);

  useEffect(() => {
    if (onlySelfBuilt && scopeMode !== 'self') {
      setScopeMode('self');
    }
  }, [onlySelfBuilt]);

  // 注意：不要在这里用 filter/exclude 反推 scopeMode。「全部节点」模式下用户
  // 仍可配置排除规则（面板文案也是这么写的），反推会把已保存的 all 悄悄改成
  // rule，刷新后看起来就是「编辑没生效」。切换模式一律由按钮显式 onChange 驱动。

  // 添加单个或多个包含标签
  const handleAddIncludeTokens = (inputStr: string) => {
    const parts = inputStr
      .split(/[,|，\n\r]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length === 0) {
      setIncludeInput('');
      return;
    }

    const nextTokens = Array.from(new Set([...includeTokens, ...parts]));
    const newFilter = tokensToRegex(nextTokens);
    setScopeMode('rule');
    onChange({ scope_mode: 'rule', filter: newFilter, only_self_built: false });
    setIncludeInput('');
  };

  // 移除包含标签
  const handleRemoveIncludeToken = (tokenToRemove: string) => {
    const nextTokens = includeTokens.filter((t) => t !== tokenToRemove);
    const newFilter = tokensToRegex(nextTokens);
    onChange({ scope_mode: 'rule', filter: newFilter, only_self_built: false });
  };

  // 快捷编辑已有包含标签：将其提出回填到输入框并激活焦点
  const handleEditIncludeToken = (tokenToEdit: string) => {
    if (includeInput.trim()) {
      handleAddIncludeTokens(includeInput);
    }
    handleRemoveIncludeToken(tokenToEdit);
    setIncludeInput(tokenToEdit);
    setTimeout(() => {
      includeInputRef.current?.focus();
      includeInputRef.current?.select();
    }, 0);
  };

  // 包含输入框按键处理：支持逗号、回车自动生成标签，空内容按退格删除末尾标签，Esc 清空
  const handleIncludeKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) {
      return;
    }
    if (e.key === 'Enter' || e.key === ',' || e.key === '，') {
      e.preventDefault();
      if (includeInput.trim()) {
        handleAddIncludeTokens(includeInput);
      }
    } else if (e.key === 'Backspace' && !includeInput && includeTokens.length > 0) {
      e.preventDefault();
      const lastToken = includeTokens[includeTokens.length - 1];
      handleRemoveIncludeToken(lastToken);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      setIncludeInput('');
    }
  };

  // 包含输入框文本变化：若遇到逗号（含中文逗号）或换行，即刻切割转为标签
  const handleIncludeInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const val = e.target.value;
    if (val.includes(',') || val.includes('，') || val.includes('\n')) {
      handleAddIncludeTokens(val);
    } else {
      setIncludeInput(val);
    }
  };

  // 包含输入框失焦：自动将未提交内容转换为标签
  const handleIncludeBlur = () => {
    if (includeInput.trim()) {
      handleAddIncludeTokens(includeInput);
    }
  };

  // 添加单个或多个排除标签
  const handleAddExcludeTokens = (inputStr: string) => {
    const parts = inputStr
      .split(/[,|，\n\r]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length === 0) {
      setExcludeInput('');
      return;
    }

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

  // 快捷编辑已有排除标签：将其提出回填到输入框并激活焦点
  const handleEditExcludeToken = (tokenToEdit: string) => {
    if (excludeInput.trim()) {
      handleAddExcludeTokens(excludeInput);
    }
    handleRemoveExcludeToken(tokenToEdit);
    setExcludeInput(tokenToEdit);
    setTimeout(() => {
      excludeInputRef.current?.focus();
      excludeInputRef.current?.select();
    }, 0);
  };

  // 排除输入框按键处理：支持逗号、回车自动生成标签，空内容按退格删除末尾标签，Esc 清空
  const handleExcludeKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) {
      return;
    }
    if (e.key === 'Enter' || e.key === ',' || e.key === '，') {
      e.preventDefault();
      if (excludeInput.trim()) {
        handleAddExcludeTokens(excludeInput);
      }
    } else if (e.key === 'Backspace' && !excludeInput && excludeTokens.length > 0) {
      e.preventDefault();
      const lastToken = excludeTokens[excludeTokens.length - 1];
      handleRemoveExcludeToken(lastToken);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      setExcludeInput('');
    }
  };

  // 排除输入框文本变化：若遇到逗号（含中文逗号）或换行，即刻切割转为标签
  const handleExcludeInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const val = e.target.value;
    if (val.includes(',') || val.includes('，') || val.includes('\n')) {
      handleAddExcludeTokens(val);
    } else {
      setExcludeInput(val);
    }
  };

  // 排除输入框失焦：自动将未提交内容转换为标签
  const handleExcludeBlur = () => {
    if (excludeInput.trim()) {
      handleAddExcludeTokens(excludeInput);
    }
  };

  // 测试单条节点名称是否命中当前规则
  const evaluateNodeName = (name: string, isSelfNode = false): EvalResult => {
    // 1. 若配置了防送中，且节点名称含有 [送中] 标记
    if (excludeSongzhong && (name.includes('[送中]') || name.includes('送中'))) {
      return {
        matched: false,
        status: 'excluded',
        reason: '命中送中过滤 (包含 [送中] 特征)',
      };
    }

    // 2. 检查排除正则（优先级最高）
    if (exclude && safeRegexMatch(exclude, name)) {
      const hitToken = findMatchingToken(exclude, name);
      return {
        matched: false,
        status: 'excluded',
        reason: hitToken ? `命中排除词: "${hitToken}"` : '命中排除正则',
      };
    }

    // 3. 仅自建模式
    if (scopeMode === 'self') {
      if (isSelfNode) {
        return {
          matched: true,
          status: 'included',
          reason: '仅自建模式，自动包含所有自建节点',
        };
      } else {
        return {
          matched: false,
          status: 'ignored',
          reason: '仅自建模式下，隔离外部节点',
        };
      }
    }

    // 4. 全部节点模式 (未设 filter，全量匹配)
    if (scopeMode === 'all') {
      return {
        matched: true,
        status: 'included',
        reason: '全部节点模式，默认包含所有可用节点',
      };
    }

    // 5. 条件筛选模式 (关键词 / 正则)
    // 关键修正：若未配置包含规则，则未命中任何规则，不应判定为包含！
    if (!filter) {
      return {
        matched: false,
        status: 'ignored',
        reason: '未配置包含规则 (请在上方添加关键词标签或正则)',
      };
    }

    if (safeRegexMatch(filter, name)) {
      const hitToken = findMatchingToken(filter, name);
      return {
        matched: true,
        status: 'included',
        reason: hitToken ? `命中包含规则: "${hitToken}"` : '符合包含规则正则',
      };
    } else {
      return {
        matched: false,
        status: 'ignored',
        reason: '未匹配包含规则关键词',
      };
    }
  };

  // 计算现有自建节点的匹配情况
  const selfNodeStats = useMemo(() => {
    const list = selfBuiltNodes.map((node) => {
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
  }, [selfBuiltNodes, filter, exclude, scopeMode, excludeSongzhong]);

  // 实时测试结果
  const testResult = useMemo(() => {
    if (!testNodeName.trim()) return null;
    return evaluateNodeName(testNodeName.trim(), false);
  }, [testNodeName, filter, exclude, scopeMode, excludeSongzhong]);

  return (
    <div className="p-3.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-3">
      {/* 顶部标题与模式切换 */}
      <div className="flex flex-wrap items-center justify-between gap-2 pb-2.5 border-b border-slate-200/80 dark:border-slate-800/80">
        <div>
          <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
            <Tag size={13} className="text-sky-600 dark:text-sky-400" />
            <span>节点包含与排除规则 (filter / exclude)</span>
          </label>
          <p className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
            设置策略组的节点包含与排除过滤，支持标签筛选或原生正则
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
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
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
            onClick={() => {
              setScopeMode('all');
              onChange({ scope_mode: 'all', filter: '', only_self_built: false });
            }}
            className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1.5 ${
              scopeMode === 'all'
                ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-900 dark:border-slate-100 shadow-2xs font-semibold'
                : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
            }`}
          >
            <span>全部节点 (自建 + 外部订阅)</span>
          </button>

          <button
            type="button"
            onClick={() => {
              setScopeMode('self');
              onChange({ scope_mode: 'self', filter: '', only_self_built: true });
            }}
            className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1.5 ${
              scopeMode === 'self'
                ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-900 dark:border-slate-100 shadow-2xs font-semibold'
                : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
            }`}
            title="完全隔离外部机场节点，仅包含本系统自建 VPS 节点"
          >
            <span>仅限自建节点 (系统全量自建)</span>
          </button>

          <button
            type="button"
            onClick={() => {
              setScopeMode('rule');
              onChange({ scope_mode: 'rule', only_self_built: false });
            }}
            className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1.5 ${
              scopeMode === 'rule'
                ? 'bg-sky-700 text-white dark:bg-sky-500 dark:text-white border-sky-700 dark:border-sky-500 shadow-2xs font-semibold'
                : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
            }`}
          >
            <span>条件筛选模式 (关键词 / 正则)</span>
          </button>
        </div>
      </div>

      {/* 模式状态说明 */}
      {scopeMode === 'self' && (
        <div className="p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-400 space-y-1">
          <div className="font-semibold text-slate-800 dark:text-slate-200">已设定为「仅限自建节点」模式</div>
          <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
            本策略组已完全隔离外部机场订阅，系统全量自建 VPS 节点将直接自动加入。
          </p>
        </div>
      )}

      {scopeMode === 'all' && (
        <div className="p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-400 space-y-1">
          <div className="font-semibold text-slate-800 dark:text-slate-200">已设定为「全部节点」模式</div>
          <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
            本策略组不设包含关键词限制，默认全量接入所有可用节点（自建 + 外部订阅）。下方可继续配置排除规则或送中过滤。如需指定地区或关键词筛选，请切换为「条件筛选模式」。
          </p>
        </div>
      )}

      {/* 第二部分：可视化标签模式 */}
      {mode === 'visual' && scopeMode !== 'self' && (
        <div className="space-y-3 pt-1">
          {/* A. 包含关键词标签编辑器 (仅在条件筛选模式下展示) */}
          {scopeMode === 'rule' && (
          <div className="space-y-1.5 p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
            <div className="flex flex-wrap items-center justify-between gap-1">
              <span className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
                包含关键词标签 (命中任一即加入此组):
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
            <div
              onClick={() => includeInputRef.current?.focus()}
              className="flex flex-wrap items-center gap-1.5 min-h-[30px] p-1 rounded bg-slate-50/50 dark:bg-slate-950/30 border border-dashed border-slate-200 dark:border-slate-800 cursor-text"
            >
              {includeTokens.map((token) => (
                <span
                  key={token}
                  onDoubleClick={(e) => {
                    e.stopPropagation();
                    handleEditIncludeToken(token);
                  }}
                  title="双击快速编辑，点击右侧 × 删除"
                  className="inline-flex items-center space-x-1 px-2 py-0.5 rounded text-xs bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800 hover:border-sky-300 dark:hover:border-sky-700 transition-colors select-none cursor-pointer"
                >
                  <span className="font-mono text-2xs">{token}</span>
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      handleRemoveIncludeToken(token);
                    }}
                    className="hover:text-rose-500 cursor-pointer p-0.5 rounded"
                    title={`移除标签 "${token}"`}
                  >
                    <X size={10} />
                  </button>
                </span>
              ))}

              {includeTokens.length === 0 && (
                <span className="text-2xs text-slate-400 italic px-1 select-none">
                  未配置包含标签（当前无节点命中，请在下方输入关键词添加标签）
                </span>
              )}
            </div>

            {/* 添加标签输入栏 */}
            <div className="space-y-1.5 pt-1">
              <div className="flex items-center space-x-1.5">
                <input
                  ref={includeInputRef}
                  type="text"
                  value={includeInput}
                  onChange={handleIncludeInputChange}
                  onKeyDown={handleIncludeKeyDown}
                  onBlur={handleIncludeBlur}
                  placeholder="输入关键词，按逗号或回车快速转为标签..."
                  className="flex-1 bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700 rounded px-2.5 py-1 text-xs text-slate-800 dark:text-slate-200 outline-none focus:border-sky-500 font-mono"
                />
                <button
                  type="button"
                  disabled={!includeInput.trim()}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => handleAddIncludeTokens(includeInput)}
                  className="px-2.5 py-1 rounded bg-sky-600 hover:bg-sky-700 disabled:opacity-40 text-white text-xs font-medium cursor-pointer transition flex items-center space-x-1 shrink-0"
                >
                  <Plus size={12} />
                  <span>添加</span>
                </button>
              </div>

              {/* 快捷键提示条 */}
              <div className="flex flex-wrap items-center justify-between text-2xs text-slate-500 dark:text-slate-400 px-0.5">
                <div className="flex flex-wrap items-center gap-1">
                  <span>快捷键：输入</span>
                  <kbd className="px-1 py-[1px] rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 font-mono text-slate-700 dark:text-slate-300">逗号 ,</kbd>
                  <span>或</span>
                  <kbd className="px-1 py-[1px] rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 font-mono text-slate-700 dark:text-slate-300">Enter</kbd>
                  <span>转标签 · 空输入按</span>
                  <kbd className="px-1 py-[1px] rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 font-mono text-slate-700 dark:text-slate-300">Backspace</kbd>
                  <span>删除末尾 · 双击标签重编</span>
                </div>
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
          )}

          {/* B. 排除关键词标签编辑器 */}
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
            <div
              onClick={() => excludeInputRef.current?.focus()}
              className="flex flex-wrap items-center gap-1.5 min-h-[30px] p-1 rounded bg-slate-50/50 dark:bg-slate-950/30 border border-dashed border-slate-200 dark:border-slate-800 cursor-text"
            >
              {excludeTokens.map((token) => (
                <span
                  key={token}
                  onDoubleClick={(e) => {
                    e.stopPropagation();
                    handleEditExcludeToken(token);
                  }}
                  title="双击快速编辑，点击右侧 × 删除"
                  className="inline-flex items-center space-x-1 px-2 py-0.5 rounded text-xs bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 border border-rose-200 dark:border-rose-900/60 hover:border-rose-300 dark:hover:border-rose-700 transition-colors select-none cursor-pointer"
                >
                  <span className="font-mono text-2xs">{token}</span>
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      handleRemoveExcludeToken(token);
                    }}
                    className="hover:text-rose-800 dark:hover:text-rose-200 cursor-pointer p-0.5 rounded"
                    title={`移除排除标签 "${token}"`}
                  >
                    <X size={10} />
                  </button>
                </span>
              ))}

              {excludeTokens.length === 0 && (
                <span className="text-2xs text-slate-400 italic px-1 select-none">
                  未配置排除规则（不主动剔除任何节点）
                </span>
              )}
            </div>

            {/* 添加排除标签输入栏 */}
            <div className="space-y-1.5 pt-1">
              <div className="flex items-center space-x-1.5">
                <input
                  ref={excludeInputRef}
                  type="text"
                  value={excludeInput}
                  onChange={handleExcludeInputChange}
                  onKeyDown={handleExcludeKeyDown}
                  onBlur={handleExcludeBlur}
                  placeholder="输入需排除的关键词，按逗号或回车快速转为标签..."
                  className="flex-1 bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700 rounded px-2.5 py-1 text-xs text-slate-800 dark:text-slate-200 outline-none focus:border-rose-500 font-mono"
                />
                <button
                  type="button"
                  disabled={!excludeInput.trim()}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => handleAddExcludeTokens(excludeInput)}
                  className="px-2.5 py-1 rounded bg-rose-600 hover:bg-rose-700 disabled:opacity-40 text-white text-xs font-medium cursor-pointer transition flex items-center space-x-1 shrink-0"
                >
                  <Plus size={12} />
                  <span>排除</span>
                </button>
              </div>

              {/* 快捷键提示条 */}
              <div className="flex flex-wrap items-center justify-between text-2xs text-slate-500 dark:text-slate-400 px-0.5">
                <div className="flex flex-wrap items-center gap-1">
                  <span>快捷键：输入</span>
                  <kbd className="px-1 py-[1px] rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 font-mono text-slate-700 dark:text-slate-300">逗号 ,</kbd>
                  <span>或</span>
                  <kbd className="px-1 py-[1px] rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 font-mono text-slate-700 dark:text-slate-300">Enter</kbd>
                  <span>转标签 · 空输入按</span>
                  <kbd className="px-1 py-[1px] rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 font-mono text-slate-700 dark:text-slate-300">Backspace</kbd>
                  <span>删除末尾 · 双击标签重编</span>
                </div>
              </div>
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
      {mode === 'raw' && scopeMode !== 'self' && (
        <div className="space-y-2.5 pt-1">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            {/* Filter 输入框与防呆校验 */}
            <div className="space-y-1">
              <div className="flex items-center justify-between">
                <label className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
                  包含规则正则 (filter)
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
            checked={lockExcludeSongzhong ? true : Boolean(excludeSongzhong)}
            disabled={lockExcludeSongzhong}
            onChange={(e) => onChange({ exclude_songzhong: e.target.checked })}
            className="rounded-sm border-slate-300 dark:border-slate-700 text-sky-600 focus:ring-sky-500 cursor-pointer h-4 w-4 mt-0.5 disabled:opacity-60 disabled:cursor-not-allowed"
          />
          <div className="space-y-0.5 flex-1">
            <div className="flex items-center space-x-2">
              <span className="font-semibold text-xs text-slate-800 dark:text-slate-200">
                过滤送中受限节点
              </span>
              {lockExcludeSongzhong ? (
                <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-200 dark:border-slate-700 shrink-0">
                  防送中组强制开启
                </span>
              ) : (
                excludeSongzhong && (
                  <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 shrink-0">
                    已排除送中
                  </span>
                )
              )}
            </div>
            <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
              {lockExcludeSongzhong
                ? 'Google 防送中专属组始终过滤送中节点，此开关由策略强制锁定'
                : '自动剔除被 Google / YouTube 识别为中国大陆的受限节点，避免引发风控与服务封锁'}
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
                  包含 {selfNodeStats.included.length}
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

        {/* 节点匹配测试 */}
        <div className="p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-2xs font-semibold text-slate-700 dark:text-slate-300">
              节点匹配测试 (输入或粘贴节点名称即时预览匹配效果):
            </span>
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
                title="清空测试输入"
              >
                <X size={13} />
              </button>
            )}
          </div>

          {/* 实时测试匹配结果展示 */}
          {testResult && (
            <div
              className={`p-2 rounded text-xs flex items-center justify-between border transition bg-white dark:bg-slate-900 ${
                testResult.matched
                  ? 'border-emerald-300 dark:border-emerald-800 text-slate-850 dark:text-slate-100'
                  : testResult.status === 'excluded'
                  ? 'border-rose-300 dark:border-rose-800 text-slate-850 dark:text-slate-100'
                  : 'border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400'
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
                    ? '匹配结果: 包含 (已加入策略组)'
                    : testResult.status === 'excluded'
                    ? '匹配结果: 排除 (命中排除规则)'
                    : '匹配结果: 未命中 (不符合包含条件)'}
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
