import React, { useState } from 'react';
import {
  AlertCircle,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ChevronDown,
  ChevronRight,
  Gauge,
  Server as ServerIcon,
  ShieldAlert,
  SlidersHorizontal,
  Trash2,
  X,
} from 'lucide-react';
import type { ProxyGroupDef, SubProxyGroupType } from '../../types';
import {
  GROUP_TEMPLATES,
  GROUP_TYPE_COLORS,
  GROUP_TYPE_OPTIONS,
  GroupTemplate,
  LATENCY_TYPES,
  QUICK_REGION_PRESETS,
  TEST_URL_PRESETS,
} from '../../constants/subPresets';

export interface SubProfileGroupCardProps {
  index: number;
  group: ProxyGroupDef;
  isExpanded: boolean;
  isAdvancedOpen: boolean;
  nameError?: string;
  matchedSelfNodes: { id: string; name: string; host: string; flag: string }[];
  selfBuiltRegex: string;
  allGroups: ProxyGroupDef[];
  selfBuiltNodes: { id: string; name: string; host: string; flag: string; formattedNames: string[] }[];
  isFirst: boolean;
  isLast: boolean;
  onToggleExpand: (index: number) => void;
  onToggleAdvanced: (index: number) => void;
  onPatchGroup: (index: number, patch: Partial<ProxyGroupDef>) => void;
  onMoveGroup: (index: number, direction: -1 | 1) => void;
  onRemoveGroup: (index: number) => void;
  onApplyTemplate: (index: number, template: GroupTemplate) => void;
  onOpenUrlTestPicker?: (index: number) => void;
}

export const SubProfileGroupCard: React.FC<SubProfileGroupCardProps> = ({
  index: i,
  group: g,
  isExpanded,
  isAdvancedOpen,
  nameError,
  matchedSelfNodes,
  selfBuiltRegex,
  allGroups,
  selfBuiltNodes,
  isFirst,
  isLast,
  onToggleExpand,
  onToggleAdvanced,
  onPatchGroup,
  onMoveGroup,
  onRemoveGroup,
  onApplyTemplate,
  onOpenUrlTestPicker,
}) => {
  const [showAllMatched, setShowAllMatched] = useState(false);
  const hasSelfNodes = matchedSelfNodes.length > 0;
  const isGoogle = g.name.toLowerCase().includes('google');
  const isSelfOnlyScope =
    !!g.only_self_built ||
    g.filter === '__SELF_BUILT__' ||
    ['自建节点', '自建专属组', '自建'].includes(g.name?.trim()) ||
    (!!selfBuiltRegex && g.filter === selfBuiltRegex);
  const isAllScope = !isSelfOnlyScope && !g.filter && !g.exclude;
  const matchedRegion = QUICK_REGION_PRESETS.find((r) => r.regex === g.filter);
  const matchedTestPreset = TEST_URL_PRESETS.find(
    (p) => p.url.trim() === (g.url || '').trim()
  );

  return (
    <div
      id={`sub-profile-group-${i}`}
      data-group-name={g.name}
      className={`border rounded-lg transition-colors duration-150 ${
        nameError
          ? 'border-rose-300 dark:border-rose-800 bg-white dark:bg-slate-900'
          : isExpanded
          ? 'bg-white dark:bg-slate-900 border-sky-500 dark:border-sky-400 shadow-xs'
          : 'bg-white dark:bg-slate-950/30 border-slate-200/90 dark:border-slate-800/80 hover:border-slate-300 dark:hover:border-slate-700'
      }`}
    >
      {/* 卡片头部（折叠摘要） */}
      <div className="flex items-center justify-between px-3.5 py-2.5 gap-2 select-none min-h-[42px]">
        <div
          className="flex items-center space-x-2 min-w-0 flex-1 cursor-pointer overflow-hidden"
          onClick={() => onToggleExpand(i)}
        >
          <span className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 transition shrink-0">
            {isExpanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
          </span>
          <div
            className="font-semibold text-xs text-slate-900 dark:text-white shrink-0 max-w-[140px] sm:max-w-[200px] truncate"
            title={g.name || undefined}
          >
            {g.name || <span className="text-rose-500 italic font-normal">未命名的策略组 (必填)</span>}
          </div>
          <span
            className={`text-2xs px-1.5 py-0.5 rounded-sm border shrink-0 whitespace-nowrap font-mono ${
              GROUP_TYPE_COLORS[g.type]
            }`}
          >
            {g.type}
          </span>

          {/* 自建节点命中徽标 */}
          {hasSelfNodes && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title={`已包含 ${matchedSelfNodes.length} 个自建节点`}
            >
              <ServerIcon size={10} className="text-slate-500 shrink-0" />
              <span className="whitespace-nowrap">含 {matchedSelfNodes.length} 自建节点</span>
            </span>
          )}

          {/* Google 专属防送中纯节点单选徽标 */}
          {isGoogle && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="Google 防送中专属组：按规范强制单选底层物理节点列表，不包含任何中间节点组"
            >
              <ShieldAlert size={10} className="text-sky-600 dark:text-sky-400 shrink-0" />
              <span className="whitespace-nowrap">防送中纯节点单选</span>
            </span>
          )}

          {/* 过滤送中徽标 */}
          {!isGoogle && g.exclude_songzhong && (
            <span
              className="inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 font-medium shrink-0 whitespace-nowrap"
              title="已启用送中过滤：排除被 Google / YouTube 识别为中国大陆的受限节点"
            >
              <ShieldAlert size={10} className="text-amber-600 dark:text-amber-400 shrink-0" />
              <span className="whitespace-nowrap">过滤送中</span>
            </span>
          )}

          {/* 测速目标徽标（折叠时展示） */}
          {!isExpanded && LATENCY_TYPES.includes(g.type) && (
            <span
              className="hidden md:inline-flex items-center space-x-1 text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shrink-0 whitespace-nowrap"
              title={`测速预设: ${matchedTestPreset?.label || '专属测速'}`}
            >
              <Gauge size={10} className="text-slate-500 shrink-0" />
              <span className="whitespace-nowrap">{matchedTestPreset ? matchedTestPreset.label.split(' ')[0] : '专属测速'}</span>
            </span>
          )}

          {/* 摘要指示器 */}
          {!isExpanded && (
            <div className="hidden sm:flex items-center space-x-1.5 text-xs text-slate-500 dark:text-slate-400 min-w-0 flex-1 overflow-hidden">
              <span className="shrink-0">•</span>
              <span className="shrink-0 whitespace-nowrap">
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
                  <span className="shrink-0">•</span>
                  <span
                    className="truncate whitespace-nowrap min-w-0"
                    title={g.type === 'relay' ? `链路: ${g.includes.join(' → ')}` : `首选: ${g.includes.join(', ')}`}
                  >
                    {g.type === 'relay' ? `链路: ${g.includes.join(' → ')}` : `首选: ${g.includes.join(', ')}`}
                  </span>
                </>
              )}
            </div>
          )}
        </div>

        <div className="flex items-center space-x-1 shrink-0">
          <button
            type="button"
            disabled={isFirst}
            onClick={() => onMoveGroup(i, -1)}
            title="上移此策略组"
            className="p-1 rounded-sm text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-30 transition cursor-pointer"
          >
            <ArrowUp size={12} />
          </button>
          <button
            type="button"
            disabled={isLast}
            onClick={() => onMoveGroup(i, 1)}
            title="下移此策略组"
            className="p-1 rounded-sm text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-30 transition cursor-pointer"
          >
            <ArrowDown size={12} />
          </button>
          <button
            type="button"
            onClick={() => onRemoveGroup(i)}
            title="删除该策略组"
            className="p-1 rounded-sm text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <Trash2 size={12} />
          </button>
        </div>
      </div>

      {/* 卡片展开编辑区 */}
      {isExpanded && (
        <div className="px-4 pb-4 pt-2 border-t border-slate-200 dark:border-slate-800/80 space-y-3 text-xs bg-slate-50/40 dark:bg-transparent">
          {/* 过期 relay 警告与一键修复 */}
          {g.type === 'relay' && (
            <div className="px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-700 dark:text-slate-300 flex items-center justify-between gap-2 shadow-xs">
              <div className="flex items-center space-x-2 min-w-0">
                <AlertCircle size={14} className="text-amber-500 shrink-0" />
                <span>
                  <strong className="text-slate-900 dark:text-slate-100">relay 警告：</strong>
                  类型已被现代内核废弃移除。系统已自动通过 dialer-proxy 链式兜底，建议切换为 <strong>select</strong>。
                </span>
              </div>
              <button
                type="button"
                onClick={() => onPatchGroup(i, { type: 'select' })}
                className="px-2.5 py-1 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-200 text-2xs font-medium cursor-pointer shrink-0 transition shadow-2xs"
              >
                转为 select
              </button>
            </div>
          )}

          {/* 第一行：策略组名称、防呆模板选择与类型 */}
          <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-start">
            <div className="sm:col-span-8 space-y-1">
              <div className="flex items-center justify-between">
                <label className="block text-xs font-semibold text-slate-800 dark:text-slate-300">
                  策略组名称 *
                </label>
                {/* 模板快捷选择器 */}
                <select
                  value=""
                  onChange={(e) => {
                    const tmpl = GROUP_TEMPLATES.find((t) => t.name === e.target.value);
                    if (tmpl) onApplyTemplate(i, tmpl);
                  }}
                  className="text-2xs px-2 py-0.5 rounded-sm bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 outline-none cursor-pointer"
                >
                  <option value="">载入预设模板...</option>
                  <optgroup label="网站专属 URL-TEST 测速组">
                    {GROUP_TEMPLATES.filter((t) => t.category === 'website').map((t) => (
                      <option key={t.name} value={t.name}>
                        {t.name} ({t.type})
                      </option>
                    ))}
                  </optgroup>
                  <optgroup label="核心与故障转移组">
                    {GROUP_TEMPLATES.filter((t) => t.category === 'system').map((t) => (
                      <option key={t.name} value={t.name}>
                        {t.name} ({t.type})
                      </option>
                    ))}
                  </optgroup>
                  <optgroup label="地区测速组">
                    {GROUP_TEMPLATES.filter((t) => t.category === 'region').map((t) => (
                      <option key={t.name} value={t.name}>
                        {t.name} ({t.type})
                      </option>
                    ))}
                  </optgroup>
                </select>
              </div>

              <input
                id={`sub-profile-group-${i}-name`}
                value={g.name}
                onChange={(e) => onPatchGroup(i, { name: e.target.value })}
                placeholder="例如：OpenAI/AI / 海外流媒体 / 香港节点"
                className={`w-full bg-white dark:bg-slate-900 border rounded-md px-3 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition font-medium ${
                  nameError
                    ? 'border-rose-400 dark:border-rose-600 focus:border-rose-500'
                    : 'border-slate-200 dark:border-slate-800'
                }`}
              />
              {nameError && (
                <p className="text-2xs text-rose-600 dark:text-rose-400 flex items-center space-x-1 font-medium">
                  <AlertCircle size={11} />
                  <span>{nameError}</span>
                </p>
              )}
            </div>

            <div className="sm:col-span-4 space-y-1">
              <label className="block text-xs font-semibold text-slate-800 dark:text-slate-300">
                策略组模式 (Type)
              </label>
              {isGoogle ? (
                <div className="w-full bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 rounded-md px-2.5 py-1.5 text-xs text-slate-700 dark:text-slate-300 font-medium flex items-center justify-between">
                  <span>手动单选 (select)</span>
                  <span className="text-2xs text-sky-600 dark:text-sky-400 font-medium">防送中锁定</span>
                </div>
              ) : (
                <select
                  value={g.type}
                  onChange={(e) =>
                    onPatchGroup(i, { type: e.target.value as SubProxyGroupType })
                  }
                  className="w-full max-w-xs bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2.5 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition cursor-pointer font-medium"
                >
                  {GROUP_TYPE_OPTIONS.map((opt) => (
                    <option
                      key={opt.value}
                      value={opt.value}
                      className="bg-white dark:bg-slate-900 text-slate-900 dark:text-white"
                    >
                      {opt.label}
                    </option>
                  ))}
                  {g.type === 'relay' && (
                    <option value="relay" disabled className="text-amber-600 font-medium">
                      relay (已废弃内核不支持)
                    </option>
                  )}
                </select>
              )}
              <p className="text-2xs text-slate-500 dark:text-slate-400">
                {isGoogle
                  ? 'Google 专属组强制单选模式，由用户手动指定具体的物理落地节点，防止测速漂移导致送中'
                  : g.type === 'url-test'
                  ? '后台定时对所有节点发起测速，客户端自动选择延迟最低的节点'
                  : g.type === 'select'
                  ? '客户端手动在节点列表中选择使用哪个节点'
                  : g.type === 'fallback'
                  ? '首选第 1 个节点，超时或断开时顺延使用下一个可用节点'
                  : g.type === 'relay'
                  ? '内核已废弃 relay 类型，建议切换为 select'
                  : '多个节点随机轮询分流，均摊网络带宽'}
              </p>
            </div>
          </div>

          {/* 第二部分：首选固定成员与联动组 */}
          {isGoogle ? (
            <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-900 text-slate-700 dark:text-slate-300 text-xs flex items-center justify-between gap-2">
              <div className="flex items-center space-x-2">
                <ShieldAlert size={14} className="text-slate-500 dark:text-slate-400 shrink-0" />
                <span>Google 网站专属防送中组：按规范强制单选物理节点，无需选择任何节点组，已自动禁用中间策略组嵌套。</span>
              </div>
              {(g.includes || []).length > 0 && (
                <button
                  type="button"
                  onClick={() => onPatchGroup(i, { includes: [] })}
                  className="px-2 py-0.5 rounded-sm bg-slate-200 hover:bg-slate-300 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-800 dark:text-slate-200 border border-slate-300 dark:border-slate-700 text-xs shrink-0 font-medium cursor-pointer transition"
                >
                  清除历史包含组
                </button>
              )}
            </div>
          ) : (
            <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                  <span>
                    {g.type === 'relay'
                      ? '中继链路成员 (按从前到后链式中继: 入口 → 中转 → 出口)'
                      : '首选固定选项与联动组 (排在普通筛选节点之前)'}
                  </span>
                  <span className="text-2xs text-slate-500 font-normal">
                    {g.type === 'relay'
                      ? '（流量按顺序穿过节点，自动生成 dialer-proxy 链式代理，不可含 DIRECT/REJECT）'
                      : '（例如将 DIRECT、其它策略组、或特定自建节点置顶）'}
                  </span>
                </label>

                {/* 防呆下拉选择器 */}
                <select
                  value=""
                  onChange={(e) => {
                    const val = e.target.value;
                    if (val && !(g.includes || []).includes(val)) {
                      onPatchGroup(i, { includes: [...(g.includes || []), val] });
                    }
                  }}
                  className="text-xs px-2.5 py-1 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 outline-none cursor-pointer font-medium max-w-xs"
                >
                  <option value="">
                    {g.type === 'relay' ? '+ 添加中继链路节点/策略组...' : '+ 从列表添加置顶项...'}
                  </option>
                  {g.type !== 'relay' && (
                    <optgroup label="核心动作">
                      <option value="DIRECT" disabled={(g.includes || []).includes('DIRECT')}>
                        DIRECT (直连出网)
                      </option>
                      <option value="REJECT" disabled={(g.includes || []).includes('REJECT')}>
                        REJECT (拒绝/广告拦截)
                      </option>
                    </optgroup>
                  )}
                  <optgroup label="其它可用策略组">
                    {allGroups
                      .filter((otherG, idx) => idx !== i && otherG.name.trim())
                      .map((otherG) => (
                        <option
                          key={otherG.name}
                          value={otherG.name}
                          disabled={(g.includes || []).includes(otherG.name)}
                        >
                          策略组: {otherG.name} ({otherG.type})
                        </option>
                      ))}
                  </optgroup>
                  {selfBuiltNodes.length > 0 && (
                    <optgroup label="系统自建节点">
                      {selfBuiltNodes.map((sn) => {
                        const sName = sn.formattedNames[0];
                        return (
                          <option
                            key={sn.id}
                            value={sName}
                            disabled={(g.includes || []).includes(sName)}
                          >
                            {sn.flag} 自建: {sn.name} ({sn.host})
                          </option>
                        );
                      })}
                    </optgroup>
                  )}
                </select>
              </div>

              {/* 已选成员标签列表 */}
              <div className="flex flex-wrap items-center gap-1.5 min-h-[30px] p-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
                {(g.includes || []).length === 0 ? (
                  <span className="text-xs text-slate-400 dark:text-slate-500 italic pl-1">
                    {g.type === 'relay'
                      ? '暂未指定中继成员（请从上方添加链式中继的节点或策略组）'
                      : '无固定置顶成员（全部节点按下方范围自动筛选）'}
                  </span>
                ) : (
                  g.includes.map((inc, incIdx) => (
                    <span
                      key={incIdx}
                      className="inline-flex items-center space-x-1 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700"
                    >
                      {g.type === 'relay' && (
                        <span className="text-2xs font-mono text-sky-600 dark:text-sky-400 font-bold mr-0.5">
                          {incIdx === 0
                            ? '1.入口'
                            : incIdx === (g.includes || []).length - 1
                            ? `${incIdx + 1}.落地`
                            : `${incIdx + 1}.中转`}
                        </span>
                      )}
                      <span>{inc === 'DIRECT' || inc === '直连' ? 'DIRECT (直连)' : inc}</span>
                      {g.type === 'relay' && incIdx > 0 && (
                        <button
                          type="button"
                          onClick={() => {
                            const nextInc = [...(g.includes || [])];
                            const tmp = nextInc[incIdx - 1];
                            nextInc[incIdx - 1] = nextInc[incIdx];
                            nextInc[incIdx] = tmp;
                            onPatchGroup(i, { includes: nextInc });
                          }}
                          title="前移（向前调整链路次序）"
                          className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-0.5 cursor-pointer"
                        >
                          <ArrowLeft size={10} />
                        </button>
                      )}
                      {g.type === 'relay' && incIdx < (g.includes || []).length - 1 && (
                        <button
                          type="button"
                          onClick={() => {
                            const nextInc = [...(g.includes || [])];
                            const tmp = nextInc[incIdx + 1];
                            nextInc[incIdx + 1] = nextInc[incIdx];
                            nextInc[incIdx] = tmp;
                            onPatchGroup(i, { includes: nextInc });
                          }}
                          title="后移（向后调整链路次序）"
                          className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-0.5 cursor-pointer"
                        >
                          <ArrowRight size={10} />
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => {
                          const nextInc = [...(g.includes || [])];
                          nextInc.splice(incIdx, 1);
                          onPatchGroup(i, { includes: nextInc });
                        }}
                        className="text-slate-400 hover:text-rose-500 p-0.5 cursor-pointer"
                      >
                        <X size={11} />
                      </button>
                    </span>
                  ))
                )}
                {(g.includes || []).length > 0 && (
                  <button
                    type="button"
                    onClick={() => onPatchGroup(i, { includes: [] })}
                    className="text-2xs text-slate-400 hover:text-rose-500 ml-auto px-1 cursor-pointer"
                  >
                    清空
                  </button>
                )}
              </div>
            </div>
          )}

          {/* 第三部分：节点筛选与包含范围 */}
          <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
            <div className="flex flex-wrap items-center justify-between gap-1.5">
              <label className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                节点包含范围 (筛选进入此组的节点)
              </label>

              <button
                type="button"
                onClick={() => onToggleAdvanced(i)}
                className="text-2xs text-sky-600 dark:text-sky-400 hover:underline flex items-center space-x-1 cursor-pointer font-medium"
              >
                <SlidersHorizontal size={11} />
                <span>{isAdvancedOpen ? '收起高级正则' : '高级正则 / 排除规则'}</span>
              </button>
            </div>

            {/* 范围单选标签组 */}
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                onClick={() => onPatchGroup(i, { filter: '', exclude: '', only_self_built: false })}
                className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1 ${
                  isAllScope
                    ? 'bg-slate-800 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-800 dark:border-slate-100'
                    : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
                }`}
              >
                <span>全部节点 (自建 + 机场)</span>
              </button>

              <button
                type="button"
                onClick={() => onPatchGroup(i, { filter: '', exclude: '', only_self_built: true })}
                className={`px-2.5 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1 ${
                  isSelfOnlyScope
                    ? 'bg-slate-800 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-800 dark:border-slate-100'
                    : 'bg-white dark:bg-slate-800 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:border-slate-300'
                }`}
                title="自动汇集系统内所有自建 VPS 节点，排除外部机场节点"
              >
                <span>仅自建节点 (系统全量自建)</span>
              </button>

              {QUICK_REGION_PRESETS.map((rp) => {
                const isSelected = !isSelfOnlyScope && g.filter === rp.regex;
                return (
                  <button
                    key={rp.code}
                    type="button"
                    onClick={() =>
                      onPatchGroup(i, {
                        filter: rp.regex,
                        exclude: g.exclude || '',
                        only_self_built: false,
                      })
                    }
                    className={`px-2 py-1 rounded-md text-xs font-medium border transition cursor-pointer flex items-center space-x-1 ${
                      isSelected
                        ? 'bg-slate-800 text-white dark:bg-slate-100 dark:text-slate-900 border-slate-800 dark:border-slate-100'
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
            <div className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-semibold text-slate-700 dark:text-slate-300 shrink-0">
                  {isSelfOnlyScope ? '自建专属模式 (汇集系统内全部自建节点):' : '实时自建节点匹配状态:'}
                </span>
                {hasSelfNodes ? (
                  <div className="flex flex-wrap items-center gap-1.5">
                    {(showAllMatched ? matchedSelfNodes : matchedSelfNodes.slice(0, 3)).map((sn) => (
                      <span
                        key={sn.id}
                        className="inline-flex items-center space-x-1 px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700 text-2xs shrink-0 whitespace-nowrap"
                      >
                        <span>{sn.flag}</span>
                        <span>{sn.name}</span>
                      </span>
                    ))}
                    {matchedSelfNodes.length > 3 && (
                      <button
                        type="button"
                        onClick={() => setShowAllMatched(!showAllMatched)}
                        className="text-2xs text-sky-600 dark:text-sky-400 hover:text-sky-700 dark:hover:text-sky-300 font-medium px-1 py-0.5 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer shrink-0"
                      >
                        {showAllMatched ? '收起 ▲' : `+${matchedSelfNodes.length - 3} 个更多 ▼`}
                      </button>
                    )}
                    <span className="text-slate-600 dark:text-slate-400 font-semibold text-2xs shrink-0">
                      ({isSelfOnlyScope ? `全量纳入 ${matchedSelfNodes.length} 个自建` : `已命中 ${matchedSelfNodes.length} 个`})
                    </span>
                  </div>
                ) : (
                  <span className="text-slate-400 dark:text-slate-500 italic">
                    {isSelfOnlyScope ? '（当前系统内暂无自建节点）' : '（当前条件未圈选自建节点，将仅匹配外部订阅节点）'}
                  </span>
                )}
              </div>

              <span className="text-2xs text-slate-400">
                {isSelfOnlyScope
                  ? '注意：仅自建模式下将隔离外部机场节点'
                  : '提示：外部机场节点将在订阅拉取时自动按相同规则筛选'}
              </span>
            </div>

            {/* 过滤送中节点选项 */}
            <div className="flex items-center justify-between p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 transition">
              <label className="flex items-start space-x-2.5 cursor-pointer select-none flex-1">
                <input
                  type="checkbox"
                  checked={!!g.exclude_songzhong}
                  onChange={(e) => onPatchGroup(i, { exclude_songzhong: e.target.checked })}
                  className="rounded-sm border-slate-300 dark:border-slate-700 text-sky-600 focus:ring-sky-500 cursor-pointer h-4 w-4 mt-0.5"
                />
                <div className="space-y-0.5 flex-1">
                  <div className="flex items-center space-x-2">
                    <span className="font-semibold text-xs text-slate-800 dark:text-slate-200">
                      过滤送中节点
                    </span>
                    {g.exclude_songzhong && (
                      <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 shrink-0">
                        已排除送中
                      </span>
                    )}
                  </div>
                  <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
                    自动剔除被 Google / YouTube 识别为中国大陆的节点，专门用于 Google 国际搜索、YouTube Premium、OpenAI/ChatGPT 等防封控规则组
                  </p>
                </div>
              </label>
            </div>

            {/* 高级自定义正则 */}
            {isAdvancedOpen && (
              <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80 space-y-2">
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <div>
                    <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                      底层纳入正则
                    </label>
                    <input
                      id={`sub-profile-group-${i}-filter`}
                      value={g.filter || ''}
                      onChange={(e) => onPatchGroup(i, { filter: e.target.value, only_self_built: false })}
                      placeholder="留空匹配全量；或输入正则如 (?i)HK|香港|Premium"
                      className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500"
                    />
                  </div>
                  <div>
                    <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                      底层排除正则
                    </label>
                    <input
                      id={`sub-profile-group-${i}-exclude`}
                      value={g.exclude || ''}
                      onChange={(e) => onPatchGroup(i, { exclude: e.target.value })}
                      placeholder="满足此正则的节点将被过滤，如 (?i)到期|官网|流量"
                      className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500"
                    />
                  </div>
                </div>
              </div>
            )}
          </div>

          {/* 第四部分：测速组专用参数 */}
          {LATENCY_TYPES.includes(g.type) && (
            <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                  <Gauge size={13} className="text-slate-500" />
                  <span>针对性测速探针配置 (按目标配置专属探针，优选可用节点)</span>
                </label>

                <div className="flex items-center space-x-1.5">
                  {onOpenUrlTestPicker && (
                    <button
                      type="button"
                      onClick={() => onOpenUrlTestPicker(i)}
                      className="text-2xs px-2 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/50 border border-sky-200 dark:border-sky-800 text-sky-700 dark:text-sky-300 font-medium hover:bg-sky-100 transition cursor-pointer"
                    >
                      浏览探针库...
                    </button>
                  )}
                  {/* 专属测速 URL 预设下拉选择框 */}
                  <select
                    value={matchedTestPreset ? matchedTestPreset.url : 'custom'}
                    onChange={(e) => {
                      if (e.target.value !== 'custom') {
                        onPatchGroup(i, { url: e.target.value });
                      }
                    }}
                    className="text-xs px-2.5 py-1 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-200 font-medium outline-none cursor-pointer max-w-xs"
                  >
                    <option value="custom">选择针对性测速目标...</option>
                    <optgroup label="AI 智能服务专测 (测活/防风控)">
                      {TEST_URL_PRESETS.filter((p) => p.category === 'ai').map((p) => (
                        <option key={p.id} value={p.url}>
                          {p.label}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="海外流媒体专测 (测速/解锁)">
                      {TEST_URL_PRESETS.filter((p) => p.category === 'media').map((p) => (
                        <option key={p.id} value={p.url}>
                          {p.label}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="社交与即时通信专测">
                      {TEST_URL_PRESETS.filter((p) => p.category === 'im').map((p) => (
                        <option key={p.id} value={p.url}>
                          {p.label}
                        </option>
                      ))}
                    </optgroup>
                    <optgroup label="通用全局基准探针">
                      {TEST_URL_PRESETS.filter((p) => p.category === 'common' || p.category === 'dev').map((p) => (
                        <option key={p.id} value={p.url}>
                          {p.label}
                        </option>
                      ))}
                    </optgroup>
                  </select>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-end">
                <div className="sm:col-span-7 space-y-1">
                  <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                    测速 URL 探针地址
                  </label>
                  <input
                    value={g.url || ''}
                    onChange={(e) => onPatchGroup(i, { url: e.target.value })}
                    placeholder="http://www.gstatic.com/generate_204"
                    className={`w-full bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 ${
                      g.url && !g.url.startsWith('http://') && !g.url.startsWith('https://')
                        ? 'border-rose-400 focus:border-rose-500'
                        : 'border-slate-200 dark:border-slate-800'
                    }`}
                  />
                  {g.url && !g.url.startsWith('http://') && !g.url.startsWith('https://') && (
                    <p className="text-2xs text-rose-500 font-medium">
                      测速 URL 必须以 http:// 或 https:// 开头
                    </p>
                  )}
                </div>

                <div className="sm:col-span-2 space-y-1">
                  <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                    测速间隔 (秒)
                  </label>
                  <input
                    type="number"
                    min={10}
                    value={g.interval ?? 300}
                    onChange={(e) =>
                      onPatchGroup(i, {
                        interval: Math.max(10, Number(e.target.value) || 10),
                      })
                    }
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                  />
                </div>

                <div className="sm:col-span-3 space-y-1">
                  <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                    延迟容差 (ms)
                  </label>
                  <input
                    type="number"
                    min={0}
                    value={g.tolerance ?? 50}
                    onChange={(e) =>
                      onPatchGroup(i, {
                        tolerance: Math.max(0, Number(e.target.value) || 0),
                      })
                    }
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                  />
                </div>
              </div>

              {/* 探针说明提示 */}
              {matchedTestPreset && (
                <div className="p-2 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-400 flex items-center space-x-1.5">
                  <span className="font-medium text-slate-700 dark:text-slate-300">探针目标:</span>
                  <span>{matchedTestPreset.desc}</span>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
