import React, { useState, useMemo } from 'react';
import { Compass, Plus, Search, X } from 'lucide-react';
import type { ProxyGroupDef } from '../../types';
import { SubProfileGroupCard } from './SubProfileGroupCard';
import { safeRegexMatch } from '../../utils/regex';
import type { GroupTemplate } from '../../constants/subPresets';

export interface SubProfileGroupsTabProps {
  groups: ProxyGroupDef[];
  selfBuiltRegex: string;
  selfBuiltNodes: {
    id: string;
    name: string;
    host: string;
    flag: string;
    formattedNames: string[];
  }[];
  groupNameErrors: Map<number, string>;
  expandedGroupIndices: Set<number>;
  showAdvancedInGroup: Set<number>;
  searchQuery?: string;
  onSearchQueryChange?: (q: string) => void;
  onToggleExpand: (index: number) => void;
  onToggleAdvanced: (index: number) => void;
  onAddGroup: (initial?: Partial<ProxyGroupDef>) => void;
  onPatchGroup: (index: number, patch: Partial<ProxyGroupDef>) => void;
  onMoveGroup: (index: number, direction: -1 | 1) => void;
  onRemoveGroup: (index: number) => void;
  onApplyTemplate: (index: number, template: GroupTemplate) => void;
  onOpenUrlTestPicker: (index: number) => void;
}

export const SubProfileGroupsTab: React.FC<SubProfileGroupsTabProps> = ({
  groups,
  selfBuiltRegex,
  selfBuiltNodes,
  groupNameErrors,
  expandedGroupIndices,
  showAdvancedInGroup,
  searchQuery: externalSearchQuery,
  onSearchQueryChange,
  onToggleExpand,
  onToggleAdvanced,
  onAddGroup,
  onPatchGroup,
  onMoveGroup,
  onRemoveGroup,
  onApplyTemplate,
  onOpenUrlTestPicker,
}) => {
  const [internalSearchQuery, setInternalSearchQuery] = useState('');
  const searchQuery = externalSearchQuery !== undefined ? externalSearchQuery : internalSearchQuery;
  const setSearchQuery = onSearchQueryChange || setInternalSearchQuery;

  // 检查某策略组当前命中了哪些自建节点
  const getMatchingSelfNodes = (g: ProxyGroupDef) => {
    const isSelfGroup =
      g.only_self_built ||
      g.filter === '__SELF_BUILT__' ||
      ['自建节点', '自建专属组', '自建'].includes(g.name?.trim());
    if (isSelfGroup) {
      return selfBuiltNodes;
    }
    return selfBuiltNodes.filter((sn) => {
      // 1. 直接显式包含
      if (g.includes && g.includes.some((inc) => sn.formattedNames.includes(inc))) {
        return true;
      }
      // 2. 命中 filter 正则且未被 exclude 排除
      if (g.filter) {
        try {
          const matched = sn.formattedNames.some((name) => safeRegexMatch(g.filter, name));
          if (!matched) return false;
          if (g.exclude) {
            if (sn.formattedNames.some((name) => safeRegexMatch(g.exclude, name))) return false;
          }
          return true;
        } catch {
          return false;
        }
      }
      // 3. filter 与 exclude 皆为空时，全量节点组自动包含所有自建节点
      if (!g.filter && !g.exclude) {
        return true;
      }
      return false;
    });
  };

  const filteredGroups = useMemo(() => {
    if (!searchQuery.trim()) {
      return groups.map((g, i) => ({ g, originalIndex: i }));
    }
    const q = searchQuery.toLowerCase().trim();
    return groups
      .map((g, i) => ({ g, originalIndex: i }))
      .filter(({ g }) => {
        return (
          g.name.toLowerCase().includes(q) ||
          (g.url && g.url.toLowerCase().includes(q)) ||
          (g.filter && g.filter.toLowerCase().includes(q)) ||
          (g.includes && g.includes.some((inc) => inc.toLowerCase().includes(q)))
        );
      });
  }, [groups, searchQuery]);

  return (
    <div className="space-y-3">
      {/* 快速快捷生成栏 */}
      <div className="p-2.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex items-center space-x-1.5 text-slate-600 dark:text-slate-400">
          <Compass size={13} className="text-slate-500" />
          <span className="font-semibold text-slate-800 dark:text-slate-200">
            快捷追加策略组 (优先 URL-TEST 测速):
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: 'Google',
                type: 'select',
                includes: [],
                filter: '',
                exclude_songzhong: true,
                exclude_invalid: true,
              })
            }
            className="px-2 py-0.5 rounded-md bg-sky-50 dark:bg-sky-950/40 hover:bg-sky-100 dark:hover:bg-sky-900 border border-sky-300 dark:border-sky-800 text-sky-800 dark:text-sky-300 text-xs font-semibold transition cursor-pointer"
            title="添加 Google 防送中专属纯节点单选组（强制单选，不嵌套任何节点组）"
          >
            + Google 专属单选组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: 'OpenAI/AI',
                type: 'url-test',
                url: 'https://chatgpt.com/cdn-cgi/trace',
                includes: ['自建节点'],
                filter: '(?i)美|US|United States|USA|日本|JP|Japan|东京|大阪|新加坡|SG|Singapore|狮城|台湾|TW|Taiwan|台北|韩国|KR|Korea|首尔|英国|UK|GB|伦敦|德国|DE|法兰克福|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|🇺🇸|🇯🇵|🇸🇬|🇹🇼|🇰🇷|🇬🇧|🇩🇪',
                exclude_songzhong: true,
                exclude_invalid: true,
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + OpenAI 测速组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '海外流媒体',
                type: 'url-test',
                url: 'https://www.youtube.com/generate_204',
                includes: ['自建节点'],
                filter: '(?i)香港|HK|Hong Kong|台湾|TW|Taiwan|日本|JP|Japan|美|US|USA|United States|新加坡|SG|Singapore|狮城|韩国|KR|Korea|首尔|广港|深港|沪港|京港|莞港|沪日|京日|深美|沪美|中美|广新|深新|沪台|深台|东京|大阪|台北|洛杉矶|硅谷|港|台|日|韩|美|新|🇭🇰|🇹🇼|🇯🇵|🇺🇸|🇸🇬|🇰🇷|🇬🇧',
                exclude_songzhong: true,
                exclude_invalid: true,
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 流媒体测速组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: 'Telegram',
                type: 'url-test',
                url: 'https://web.telegram.org',
                includes: ['自建节点'],
                filter: '(?i)新加坡|SG|Singapore|狮城|香港|HK|Hong Kong|日本|JP|Japan|美|US|USA|United States|台湾|TW|Taiwan|韩国|KR|Korea|德国|DE|英国|UK|荷兰|NL|广港|深港|沪港|沪日|深美|广新|深新|沪台|东京|大阪|首尔|洛杉矶|🇸🇬|🇭🇰|🇯🇵|🇺🇸|🇹🇼|🇰🇷|🇩🇪|🇬🇧',
                exclude_invalid: true,
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + Telegram 测速组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '自建节点',
                type: 'select',
                only_self_built: true,
                includes: [],
                filter: '',
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
            title="添加汇集系统内所有自建 VPS 节点的独立分组"
          >
            + 自建节点组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '自建优先(故障转移)',
                type: 'fallback',
                url: 'http://www.gstatic.com/generate_204',
                includes: ['自建节点', '自动测速', 'DIRECT'],
                filter: '',
                interval: 180,
                tolerance: 100,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 故障转移组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '链式代理',
                type: 'relay',
                includes: [],
                filter: '',
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
            title="添加链式代理组，按顺序依次串联中继节点"
          >
            + 链式代理组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '全节点测速',
                type: 'url-test',
                url: 'http://www.gstatic.com/generate_204',
                includes: [],
                filter: '',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 全节点测速
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '香港节点',
                type: 'url-test',
                url: 'http://www.gstatic.com/generate_204',
                includes: [],
                filter: '(?i)香港|HK|Hong Kong|HongKong|广港|深港|沪港|京港|莞港|中港|港|🇭🇰',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 香港组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '日本节点',
                type: 'url-test',
                url: 'http://www.gstatic.com/generate_204',
                includes: [],
                filter: '(?i)日本|JP|Japan|东京|大阪|名古屋|沪日|京日|鲁日|深日|广日|中日|日|🇯🇵',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 日本组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '美国节点',
                type: 'url-test',
                url: 'http://www.gstatic.com/generate_204',
                includes: [],
                filter: '(?i)美国|US|USA|United States|America|洛杉矶|硅谷|圣何塞|西雅图|纽约|芝加哥|达拉斯|凤凰城|深美|沪美|京美|中美|美|🇺🇸',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 美国组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '台湾节点',
                type: 'url-test',
                url: 'http://www.gstatic.com/generate_204',
                includes: [],
                filter: '(?i)台湾|Taiwan|台北|台中|高雄|新北|彰化|桃园|沪台|深台|广台|中台|台|🇹🇼|(^|[^A-Za-z])(TW|TWN|TPE|ROC)([^A-Za-z]|$)',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 台湾组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '韩国节点',
                type: 'url-test',
                url: 'http://www.gstatic.com/generate_204',
                includes: [],
                filter: '(?i)韩国|Korea|KR|首尔|釜山|中韩|鲁韩|京韩|韩|🇰🇷',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition cursor-pointer"
          >
            + 韩国组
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
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="快速搜索策略组名称、测速 URL 或成员地区..."
            className="w-full bg-white dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-md pl-8 pr-3 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition"
          />
          {searchQuery && (
            <button
              onClick={() => setSearchQuery('')}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-300"
            >
              <X size={12} />
            </button>
          )}
        </div>
      )}

      {groups.length === 0 && (
        <div className="text-center py-10 bg-slate-50 dark:bg-slate-950/30 border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
          <p className="text-xs text-slate-600 dark:text-slate-400 font-medium">
            未配置策略组。不配置时将默认采用系统内置方案（手动主组 + 自动测速组）。
          </p>
          <button
            onClick={() => onAddGroup()}
            className="mt-3 px-3.5 py-1.5 rounded-md bg-sky-600 text-white text-xs font-medium hover:bg-sky-500 transition inline-flex items-center space-x-1"
          >
            <Plus size={12} />
            <span>添加第一组</span>
          </button>
        </div>
      )}

      {/* 策略组卡片列表 */}
      {filteredGroups.map(({ g, originalIndex: i }) => {
        const isExpanded = expandedGroupIndices.has(i);
        const isAdvancedOpen = showAdvancedInGroup.has(i);
        const matchedSelfNodes = getMatchingSelfNodes(g);
        const nameError = groupNameErrors.get(i);

        return (
          <SubProfileGroupCard
            key={i}
            index={i}
            group={g}
            isExpanded={isExpanded}
            isAdvancedOpen={isAdvancedOpen}
            nameError={nameError}
            matchedSelfNodes={matchedSelfNodes}
            selfBuiltRegex={selfBuiltRegex}
            allGroups={groups}
            selfBuiltNodes={selfBuiltNodes}
            isFirst={i === 0}
            isLast={i === groups.length - 1}
            onToggleExpand={onToggleExpand}
            onToggleAdvanced={onToggleAdvanced}
            onPatchGroup={onPatchGroup}
            onMoveGroup={onMoveGroup}
            onRemoveGroup={onRemoveGroup}
            onApplyTemplate={onApplyTemplate}
            onOpenUrlTestPicker={onOpenUrlTestPicker}
          />
        );
      })}
    </div>
  );
};
