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
  onReorderGroups: (sourceIndex: number, targetIndex: number) => void;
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
  onReorderGroups,
  onRemoveGroup,
}) => {
  const [internalSearchQuery, setInternalSearchQuery] = useState('');
  const searchQuery = externalSearchQuery !== undefined ? externalSearchQuery : internalSearchQuery;
  const setSearchQuery = onSearchQueryChange || setInternalSearchQuery;

  // 拖拽排序状态
  const [draggingIndex, setDraggingIndex] = useState<number | null>(null);
  const [dragOverIndex, setDragOverIndex] = useState<number | null>(null);

  const handleDragStart = (idx: number, e: React.DragEvent) => {
    setDraggingIndex(idx);
    e.dataTransfer.setData('text/plain', String(idx));
    e.dataTransfer.effectAllowed = 'move';
  };

  const handleDragOver = (idx: number, e: React.DragEvent) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    setDragOverIndex((prev) => (prev !== idx ? idx : prev));
  };

  const handleDragLeave = (idx: number) => {
    setDragOverIndex((prev) => (prev === idx ? null : prev));
  };

  const handleDragEnd = () => {
    setDraggingIndex(null);
    setDragOverIndex(null);
  };

  const handleDrop = (targetIdx: number, e: React.DragEvent) => {
    e.preventDefault();
    const sourceStr = e.dataTransfer.getData('text/plain');
    const sourceIdx = sourceStr !== '' ? parseInt(sourceStr, 10) : draggingIndex;
    setDraggingIndex(null);
    setDragOverIndex(null);

    if (sourceIdx === null || sourceIdx === undefined || isNaN(sourceIdx)) return;
    if (sourceIdx === targetIdx) return;

    onReorderGroups(sourceIdx, targetIdx);
  };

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
      // 2. exclude 具有最高优先级排除
      if (g.exclude) {
        if (sn.formattedNames.some((name) => safeRegexMatch(g.exclude, name))) {
          return false;
        }
      }
      // 3. 既无筛选条件又有显式成员，视为纯组合策略组，不隐式全选底层节点
      if (!g.filter && !g.exclude && g.includes && g.includes.length > 0) {
        return false;
      }
      // 4. 检查 filter 正则（若未设置 filter 且无显式 includes 则默认匹配全部）
      if (g.filter) {
        return sn.formattedNames.some((name) => safeRegexMatch(g.filter, name));
      }
      return true;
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
      {/* 快速搜索与主操作栏 */}
      <div className="flex items-center justify-between gap-2">
        <div className="relative flex-1">
          <Search
            size={13}
            className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400"
          />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="快速搜索策略组名称、测速 URL 或成员地区..."
            className="w-full bg-white/75 dark:bg-white/[0.07]/60 border border-slate-200 dark:border-slate-800 rounded-md pl-8 pr-3 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent transition"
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
        <button
          type="button"
          onClick={() => onAddGroup()}
          className="px-2.5 py-1.5 rounded-md bg-accent hover:bg-accent/85 text-white text-xs font-semibold transition flex items-center space-x-1 shrink-0 cursor-pointer shadow-xs"
          title="添加新策略组"
        >
          <Plus size={13} />
          <span>添加策略组</span>
        </button>
      </div>

      {groups.length === 0 && (
        <div className="text-center py-12 bg-white/50 dark:bg-white/[0.05] border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
          <p className="text-xs text-slate-600 dark:text-slate-400 font-medium">
            未配置策略组，将采用内置方案（主组 + 自动测速）。
          </p>
          <button
            onClick={() => onAddGroup()}
            className="mt-3 px-3.5 py-1.5 rounded-md bg-accent text-white text-xs font-semibold hover:bg-accent/85 transition inline-flex items-center space-x-1 cursor-pointer shadow-xs"
          >
            <Plus size={12} />
            <span>添加第一个策略组</span>
          </button>
        </div>
      )}

      {/* 提示与拖拽说明 */}
      {groups.length > 1 && (
        <div className="flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400 dark:text-slate-500 px-0.5">
          <span>按住卡片左侧抓手可直接拖拽调整先后顺序，排序后自动保存。</span>
        </div>
      )}

      {/* 策略组卡片列表 */}
      <div className="space-y-2">
        {filteredGroups.map(({ g, originalIndex: i }) => {
          const matchedSelfNodes = getMatchingSelfNodes(g);
          const nameError = groupNameErrors.get(i);

          return (
            <SubProfileGroupCard
              key={g.name || i}
              index={i}
              group={g}
              nameError={nameError}
              matchedSelfNodes={matchedSelfNodes}
              selfBuiltRegex={selfBuiltRegex}
              isFirst={i === 0}
              isLast={i === groups.length - 1}
              isDragging={draggingIndex === i}
              isDragOver={dragOverIndex === i && draggingIndex !== i}
              onEdit={onEditGroup}
              onMoveGroup={onMoveGroup}
              onRemoveGroup={onRemoveGroup}
              onDragStart={handleDragStart}
              onDragOver={handleDragOver}
              onDragLeave={handleDragLeave}
              onDrop={handleDrop}
              onDragEnd={handleDragEnd}
            />
          );
        })}
      </div>
    </div>
  );
};
