import React, { useState, useMemo } from 'react';
import { Compass, Plus, Search, X } from 'lucide-react';
import type { ProxyGroupDef } from '../../types';
import { SubProfileGroupCard } from './SubProfileGroupCard';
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
  onToggleExpand,
  onToggleAdvanced,
  onAddGroup,
  onPatchGroup,
  onMoveGroup,
  onRemoveGroup,
  onApplyTemplate,
  onOpenUrlTestPicker,
}) => {
  const [searchQuery, setSearchQuery] = useState('');

  // 检查某策略组当前命中了哪些自建节点
  const getMatchingSelfNodes = (g: ProxyGroupDef) => {
    return selfBuiltNodes.filter((sn) => {
      // 1. 直接显式包含
      if (g.includes && g.includes.some((inc) => sn.formattedNames.includes(inc))) {
        return true;
      }
      // 2. 命中 filter 正则且未被 exclude 排除
      if (g.filter) {
        try {
          const reg = new RegExp(g.filter, 'i');
          const matched = sn.formattedNames.some((name) => reg.test(name));
          if (!matched) return false;
          if (g.exclude) {
            const exReg = new RegExp(g.exclude, 'i');
            if (sn.formattedNames.some((name) => exReg.test(name))) return false;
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
                name: 'OpenAI/AI',
                type: 'url-test',
                url: 'https://chatgpt.com/cdn-cgi/trace',
                includes: ['自建专属组'],
                filter: '(?i)美|US|United States|日本|JP|Singapore|SG|狮城',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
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
                includes: [],
                filter: '(?i)香港|HK|日本|JP|美|US|新加坡|SG|台湾|TW',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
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
                includes: [],
                filter: '(?i)新加坡|SG|香港|HK|日本|JP|美|US',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
          >
            + Telegram 测速组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '自建专属组',
                type: 'select',
                includes: [],
                filter: selfBuiltRegex,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
          >
            + 自建专属组
          </button>
          <button
            type="button"
            onClick={() =>
              onAddGroup({
                name: '自建优先(故障转移)',
                type: 'fallback',
                url: 'http://www.gstatic.com/generate_204',
                includes: ['自建专属组', '自动测速', 'DIRECT'],
                filter: '',
                interval: 180,
                tolerance: 100,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
          >
            + 故障转移组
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
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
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
                filter: '(?i)香港|HK|Hong Kong|🇭🇰',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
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
                filter: '(?i)日本|JP|Japan|🇯🇵',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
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
                filter: '(?i)美国|US|United States|美|🇺🇸',
                interval: 300,
                tolerance: 50,
              })
            }
            className="px-2 py-0.5 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 text-[11px] font-medium transition cursor-pointer"
          >
            + 美国组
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
