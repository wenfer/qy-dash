import React, { useState, useMemo } from 'react';
import { Plus, Search, X } from 'lucide-react';
import type { ProxyGroupDef } from '../../types';
import { SubProfileGroupCard } from './SubProfileGroupCard';
import { safeRegexMatch } from '../../utils/regex';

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
  searchQuery?: string;
  onSearchQueryChange?: (q: string) => void;
  onEditGroup: (index: number) => void;
  onAddGroup: (initial?: Partial<ProxyGroupDef>) => void;
  onMoveGroup: (index: number, direction: -1 | 1) => void;
  onRemoveGroup: (index: number) => void;
}

export const SubProfileGroupsTab: React.FC<SubProfileGroupsTabProps> = ({
  groups,
  selfBuiltRegex,
  selfBuiltNodes,
  groupNameErrors,
  searchQuery: externalSearchQuery,
  onSearchQueryChange,
  onEditGroup,
  onAddGroup,
  onMoveGroup,
  onRemoveGroup,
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
    <div className="space-y-2.5">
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
              className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-300 cursor-pointer"
            >
              <X size={12} />
            </button>
          )}
        </div>
      )}

      {groups.length === 0 && (
        <div className="text-center py-12 bg-slate-50 dark:bg-slate-950/30 border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
          <p className="text-xs text-slate-600 dark:text-slate-400 font-medium">
            未配置策略组。不配置时将默认采用系统内置方案（手动主组 + 自动测速组）。
          </p>
          <button
            onClick={() => onAddGroup()}
            className="mt-3 px-3.5 py-1.5 rounded-md bg-sky-600 text-white text-xs font-semibold hover:bg-sky-500 transition inline-flex items-center space-x-1 cursor-pointer shadow-xs"
          >
            <Plus size={12} />
            <span>添加第一个策略组</span>
          </button>
        </div>
      )}

      {/* 策略组卡片列表 */}
      <div className="space-y-2">
        {filteredGroups.map(({ g, originalIndex: i }) => {
          const matchedSelfNodes = getMatchingSelfNodes(g);
          const nameError = groupNameErrors.get(i);

          return (
            <SubProfileGroupCard
              key={i}
              index={i}
              group={g}
              nameError={nameError}
              matchedSelfNodes={matchedSelfNodes}
              selfBuiltRegex={selfBuiltRegex}
              isFirst={i === 0}
              isLast={i === groups.length - 1}
              onEdit={onEditGroup}
              onMoveGroup={onMoveGroup}
              onRemoveGroup={onRemoveGroup}
            />
          );
        })}
      </div>
    </div>
  );
};
