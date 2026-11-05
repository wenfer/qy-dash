import React from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Edit3,
  Gauge,
  Link as LinkIcon,
  Server as ServerIcon,
  ShieldAlert,
  Trash2,
} from 'lucide-react';
import type { ProxyGroupDef } from '../../types';
import {
  GROUP_TYPE_COLORS,
  LATENCY_TYPES,
  QUICK_REGION_PRESETS,
  TEST_URL_PRESETS,
} from '../../constants/subPresets';

export interface SubProfileGroupCardProps {
  index: number;
  group: ProxyGroupDef;
  nameError?: string;
  matchedSelfNodes: { id: string; name: string; host: string; flag: string }[];
  selfBuiltRegex?: string;
  isFirst: boolean;
  isLast: boolean;
  onEdit: (index: number) => void;
  onMoveGroup: (index: number, direction: -1 | 1) => void;
  onRemoveGroup: (index: number) => void;
}

export const SubProfileGroupCard: React.FC<SubProfileGroupCardProps> = ({
  index: i,
  group: g,
  nameError,
  matchedSelfNodes,
  selfBuiltRegex,
  isFirst,
  isLast,
  onEdit,
  onMoveGroup,
  onRemoveGroup,
}) => {
  const hasSelfNodes = matchedSelfNodes.length > 0;
  const isGoogle = g.name.toLowerCase().includes('google');
  // 范围模式已随方案持久化，卡片必须以它为准；旧数据没有该字段时才回退到
  // 按 filter/includes 猜，否则用户选了「全部节点」却因为填了排除规则被显示成筛选组。
  const explicitScope = g.scope_mode;
  const isSelfOnlyScope =
    explicitScope === 'self' ||
    (!explicitScope &&
      (Boolean(g.only_self_built) ||
        g.filter === '__SELF_BUILT__' ||
        ['自建节点', '自建专属组', '自建'].includes(g.name?.trim()) ||
        (Boolean(selfBuiltRegex) && g.filter === selfBuiltRegex)));
  const isCompositeScope =
    explicitScope !== 'all' &&
    explicitScope !== 'self' &&
    !isSelfOnlyScope &&
    !g.filter &&
    !g.exclude &&
    Boolean(g.includes && g.includes.length > 0);
  const isAllScope =
    explicitScope === 'all' ||
    (!explicitScope && !isSelfOnlyScope && !g.filter && !g.exclude && !isCompositeScope);
  const matchedRegion = QUICK_REGION_PRESETS.find((r) => r.regex === g.filter);
  const matchedTestPreset = TEST_URL_PRESETS.find(
    (p) => p.url.trim() === (g.url || '').trim()
  );

  return (
    <div
      id={`sub-profile-group-${i}`}
      data-group-name={g.name}
      className={`border rounded-lg bg-white dark:bg-slate-900 transition-colors duration-150 shadow-2xs hover:border-slate-300 dark:hover:border-slate-700 ${
        nameError
          ? 'border-rose-400 dark:border-rose-700'
          : 'border-slate-200/90 dark:border-slate-800/80'
      }`}
    >
      <div className="flex flex-col sm:flex-row sm:items-center justify-between p-3 gap-2.5">
        {/* 左侧主要信息与徽标 */}
        <div
          className="flex flex-wrap items-center gap-2 min-w-0 flex-1 cursor-pointer select-none"
          onClick={() => onEdit(i)}
          title="点击编辑该策略组"
        >
          {/* 序号 */}
          <span className="text-2xs font-mono font-semibold text-slate-400 dark:text-slate-500 tabular-nums shrink-0">
            {i + 1}.
          </span>

          {/* 策略组名称 */}
          <span
            className="font-semibold text-xs text-slate-900 dark:text-white shrink-0 max-w-[180px] sm:max-w-[240px] truncate"
            title={g.name || undefined}
          >
            {g.name || <span className="text-rose-500 italic font-normal">未命名的策略组 (必填)</span>}
          </span>

          {/* 类型徽标 */}
          <span
            className={`text-2xs px-1.5 py-0.5 rounded-sm border shrink-0 whitespace-nowrap font-mono ${
              GROUP_TYPE_COLORS[g.type] || 'bg-slate-100 dark:bg-slate-800'
            }`}
          >
            {g.type}
          </span>

          {/* 前置代理 (dialer-proxy) 徽标 */}
          {g.dialer_proxy && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800 font-medium shrink-0 max-w-[150px] sm:max-w-[180px] truncate"
              title={`前置代理 (dialer-proxy): ${g.dialer_proxy}`}
            >
              <LinkIcon size={10} className="text-sky-600 dark:text-sky-400 shrink-0" />
              <span className="truncate">前置: {g.dialer_proxy}</span>
            </span>
          )}

          {/* 自建节点命中徽标 */}
          {hasSelfNodes && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title={`已包含 ${matchedSelfNodes.length} 个自建节点`}
            >
              <ServerIcon size={10} className="text-slate-500 shrink-0" />
              <span className="whitespace-nowrap">含 {matchedSelfNodes.length} 自建</span>
            </span>
          )}

          {/* Google 防送中纯节点单选徽标 */}
          {isGoogle && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="Google 防送中组：单选落地节点，不包含中间策略组"
            >
              <ShieldAlert size={10} className="text-sky-600 dark:text-sky-400 shrink-0" />
              <span className="whitespace-nowrap">防送中单选</span>
            </span>
          )}

          {/* 过滤送中徽标 */}
          {!isGoogle && g.exclude_songzhong && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="已过滤送中受限节点"
            >
              <ShieldAlert size={10} className="text-amber-600 dark:text-amber-400 shrink-0" />
              <span className="whitespace-nowrap">过滤送中</span>
            </span>
          )}

          {/* 范围说明 */}
          <span
            className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-50 dark:bg-slate-950/60 text-slate-600 dark:text-slate-400 border border-slate-200/80 dark:border-slate-800 shrink-0 max-w-[160px] sm:max-w-[220px] truncate"
            title={
              isCompositeScope
                ? `纯组合策略组 (${g.includes.length} 个显式成员)`
                : isAllScope
                ? '全部节点 (自建 + 外部订阅)'
                : isSelfOnlyScope
                ? '仅限系统自建节点'
                : matchedRegion
                ? `预设地区: ${matchedRegion.flag} ${matchedRegion.label}${g.filter ? ` (${g.filter})` : ''}`
                : g.filter
                ? `包含正则: ${g.filter}${g.exclude ? ` | 排除正则: ${g.exclude}` : ''}`
                : '无动态节点'
            }
          >
            {isCompositeScope
              ? `组合组 (${g.includes.length})`
              : isAllScope
              ? '全部节点'
              : isSelfOnlyScope
              ? '仅自建节点'
              : matchedRegion
              ? `${matchedRegion.flag} ${matchedRegion.label}`
              : g.filter
              ? `筛选: ${g.filter}`
              : '无动态节点'}
          </span>

          {/* 排除正则徽标 */}
          {g.exclude && (
            <span
              className="text-2xs px-1.5 py-0.5 rounded-sm bg-rose-50/70 dark:bg-rose-950/40 text-rose-600 dark:text-rose-400 border border-rose-200/80 dark:border-rose-900/60 shrink-0 max-w-[140px] sm:max-w-[180px] truncate"
              title={`排除正则: ${g.exclude}`}
            >
              排除: {g.exclude}
            </span>
          )}

          {/* 首选固定成员 */}
          {g.includes && g.includes.length > 0 && (
            <span
              className="text-2xs px-1.5 py-0.5 rounded-sm border shrink-0 max-w-[220px] truncate bg-slate-50 dark:bg-slate-950/60 text-slate-600 dark:text-slate-400 border-slate-200/80 dark:border-slate-800"
              title={`包含: ${g.includes.join(', ')}`}
            >
              包含: {g.includes.join(', ')}
            </span>
          )}

          {/* 测速目标 */}
          {LATENCY_TYPES.includes(g.type) && (
            <span
              className="hidden lg:inline-flex items-center space-x-1 text-2xs text-slate-500 dark:text-slate-400 shrink-0"
              title={`测速探针: ${g.url || '默认'} (间隔 ${g.interval ?? 300}s / 容差 ${g.tolerance ?? 50}ms)`}
            >
              <Gauge size={10} className="text-slate-400 shrink-0" />
              <span>{matchedTestPreset ? matchedTestPreset.label.split(' ')[0] : '测速'}</span>
              <span className="font-mono tabular-nums">({g.interval ?? 300}s)</span>
            </span>
          )}
        </div>

        {/* 右侧操作按钮组 */}
        <div className="flex items-center space-x-1.5 shrink-0 self-end sm:self-center">
          {nameError && (
            <span className="text-2xs text-rose-500 font-medium flex items-center space-x-0.5 mr-1">
              <AlertCircle size={11} />
              <span>{nameError}</span>
            </span>
          )}

          <button
            type="button"
            onClick={() => onEdit(i)}
            title="编辑策略组"
            className="px-2.5 py-1 rounded-md text-xs font-semibold text-sky-700 dark:text-sky-300 bg-sky-50 dark:bg-sky-950/60 hover:bg-sky-100 dark:hover:bg-sky-900 border border-sky-200/80 dark:border-sky-800 transition flex items-center space-x-1 cursor-pointer shadow-2xs"
          >
            <Edit3 size={11} />
            <span>编辑</span>
          </button>

          <button
            type="button"
            disabled={isFirst}
            onClick={() => onMoveGroup(i, -1)}
            title="上移此策略组"
            className="p-1 rounded-md text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-30 transition cursor-pointer"
          >
            <ArrowUp size={12} />
          </button>
          <button
            type="button"
            disabled={isLast}
            onClick={() => onMoveGroup(i, 1)}
            title="下移此策略组"
            className="p-1 rounded-md text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-30 transition cursor-pointer"
          >
            <ArrowDown size={12} />
          </button>
          <button
            type="button"
            onClick={() => onRemoveGroup(i)}
            title="删除该策略组"
            className="p-1 rounded-md text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Trash2 size={12} />
          </button>
        </div>
      </div>
    </div>
  );
};
