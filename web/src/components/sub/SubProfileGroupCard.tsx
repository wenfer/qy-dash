import React, { useState } from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Edit3,
  Gauge,
  GripVertical,
  Link as LinkIcon,
  Server as ServerIcon,
  ShieldAlert,
  Trash2,
  WifiOff,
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
  isDragging?: boolean;
  isDragOver?: boolean;
  onEdit: (index: number) => void;
  onMoveGroup: (index: number, direction: -1 | 1) => void;
  onRemoveGroup: (index: number) => void;
  onDragStart?: (index: number, e: React.DragEvent) => void;
  onDragOver?: (index: number, e: React.DragEvent) => void;
  onDragLeave?: (index: number) => void;
  onDrop?: (index: number, e: React.DragEvent) => void;
  onDragEnd?: () => void;
}

export const SubProfileGroupCard: React.FC<SubProfileGroupCardProps> = ({
  index: i,
  group: g,
  nameError,
  matchedSelfNodes,
  selfBuiltRegex,
  isFirst,
  isLast,
  isDragging = false,
  isDragOver = false,
  onEdit,
  onMoveGroup,
  onRemoveGroup,
  onDragStart,
  onDragOver,
  onDragLeave,
  onDrop,
  onDragEnd,
}) => {
  const [isDraggable, setIsDraggable] = useState(false);
  const hasSelfNodes = matchedSelfNodes.length > 0;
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
  const isAllScope =
    explicitScope === 'all' ||
    (!explicitScope && !isSelfOnlyScope && !g.filter && !g.exclude);
  const matchedRegion = QUICK_REGION_PRESETS.find((r) => r.regex === g.filter);
  const matchedTestPreset = TEST_URL_PRESETS.find(
    (p) => p.url.trim() === (g.url || '').trim()
  );

  return (
    <div
      id={`sub-profile-group-${i}`}
      data-group-name={g.name}
      draggable={isDraggable}
      onDragStart={(e) => {
        e.dataTransfer.setData('text/plain', String(i));
        e.dataTransfer.effectAllowed = 'move';
        onDragStart?.(i, e);
      }}
      onDragEnd={() => {
        setIsDraggable(false);
        onDragEnd?.();
      }}
      onDragOver={(e) => {
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        onDragOver?.(i, e);
      }}
      onDragLeave={() => {
        onDragLeave?.(i);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setIsDraggable(false);
        onDrop?.(i, e);
      }}
      className={`border rounded-lg bg-white/70 dark:bg-white/10 transition-colors duration-150 shadow-2xs hover:border-slate-300 dark:hover:border-slate-700 ${
        isDragging
          ? 'opacity-40 scale-[0.99] border-dashed border-accent/25 bg-accent/10'
          : isDragOver
          ? 'border-t-2 border-t-accent ring-2 ring-accent bg-white/50 dark:bg-white/[0.05]'
          : nameError
          ? 'border-bad'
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
          {/* 拖拽抓手 */}
          <div
            className="p-1 -ml-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-grab active:cursor-grabbing rounded hover:bg-slate-100 dark:hover:bg-slate-800 transition shrink-0 select-none"
            title="按住拖拽调整策略组先后顺序"
            onClick={(e) => e.stopPropagation()}
            onMouseDown={() => setIsDraggable(true)}
            onMouseUp={() => setIsDraggable(false)}
            onTouchStart={() => setIsDraggable(true)}
            onTouchEnd={() => setIsDraggable(false)}
          >
            <GripVertical size={13} />
          </div>

          {/* 序号 */}
          <span className="text-xs font-mono font-semibold text-slate-400 dark:text-slate-500 tabular-nums shrink-0">
            {i + 1}.
          </span>

          {/* 策略组名称 */}
          <span
            className="font-semibold text-xs text-slate-900 dark:text-white shrink-0 max-w-[180px] sm:max-w-[240px] truncate"
            title={g.name || undefined}
          >
            {g.name || <span className="text-bad italic font-normal">未命名的策略组 (必填)</span>}
          </span>

          {/* 类型徽标 */}
          <span
            className={`text-2xs px-1.5 py-0.5 rounded-sm border shrink-0 whitespace-nowrap font-mono ${
              GROUP_TYPE_COLORS[g.type] || 'bg-white/55 dark:bg-white/[0.08]'
            }`}
          >
            {g.type}
          </span>

          {/* 前置代理 (dialer-proxy) 徽标 */}
          {g.dialer_proxy && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-accent/10 text-accent border border-accent/25 font-medium shrink-0 max-w-[150px] sm:max-w-[180px] truncate"
              title={`前置代理 (dialer-proxy): ${g.dialer_proxy}`}
            >
              <LinkIcon size={10} className="text-accent shrink-0" />
              <span className="truncate">前置: {g.dialer_proxy}</span>
            </span>
          )}

          {/* 自建节点命中徽标 */}
          {hasSelfNodes && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title={`已包含 ${matchedSelfNodes.length} 个自建节点`}
            >
              <ServerIcon size={10} className="text-slate-500 shrink-0" />
              <span className="whitespace-nowrap">含 {matchedSelfNodes.length} 自建</span>
            </span>
          )}

          {/* 过滤送中徽标 */}
          {g.exclude_songzhong && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] text-warn border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="已过滤送中节点"
            >
              <ShieldAlert size={10} className="text-warn shrink-0" />
              <span className="whitespace-nowrap">过滤送中</span>
            </span>
          )}

          {/* 过滤不可用节点徽标 */}
          {g.exclude_invalid && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="已过滤测活离线或不可用节点"
            >
              <WifiOff size={10} className="text-slate-500 shrink-0" />
              <span className="whitespace-nowrap">过滤不可用</span>
            </span>
          )}

          {/* 包含需前置节点徽标 */}
          {g.include_fronting && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-white/55 dark:bg-white/[0.08] text-accent border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="已包含需要前置代理（dialer-proxy / detour）的节点"
            >
              <LinkIcon size={10} className="text-accent shrink-0" />
              <span className="whitespace-nowrap">包含需前置</span>
            </span>
          )}

          {/* 范围说明 */}
          <span
            className="text-2xs px-1.5 py-0.5 rounded-sm bg-white/50 dark:bg-white/[0.05] text-slate-600 dark:text-slate-400 border border-slate-200/80 dark:border-slate-800 shrink-0 max-w-[160px] sm:max-w-[220px] truncate"
            title={
              isAllScope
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
            {isAllScope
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
              className="text-2xs px-1.5 py-0.5 rounded-sm bg-bad/10 text-bad border border-bad/25 shrink-0 max-w-[140px] sm:max-w-[180px] truncate"
              title={`排除正则: ${g.exclude}`}
            >
              排除: {g.exclude}
            </span>
          )}

          {/* 测速目标 */}
          {LATENCY_TYPES.includes(g.type) && (
            <span
              className="hidden lg:inline-flex items-center space-x-1 text-2xs text-slate-500 dark:text-slate-400 shrink-0"
              title={`测速地址: ${g.url || '默认'} (间隔 ${g.interval ?? 300}s / 容差 ${g.tolerance ?? 50}ms)`}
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
            <span className="text-2xs text-bad font-medium flex items-center space-x-0.5 mr-1">
              <AlertCircle size={11} />
              <span>{nameError}</span>
            </span>
          )}

          <button
            type="button"
            onClick={() => onEdit(i)}
            title="编辑策略组"
            className="px-2.5 py-1 rounded-md text-xs font-semibold text-accent bg-accent/10 hover:bg-accent/15 dark:hover:bg-accent/15 border border-accent/25 transition flex items-center space-x-1 cursor-pointer shadow-2xs"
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
            className="p-1 rounded-md text-slate-400 hover:text-bad hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Trash2 size={12} />
          </button>
        </div>
      </div>
    </div>
  );
};
