import React, { useState, useEffect, useMemo } from 'react';
import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  Check,
  Gauge,
  Globe,
  Layers,
  Link as LinkIcon,
  Server as ServerIcon,
  ShieldAlert,
  SlidersHorizontal,
  X,
} from 'lucide-react';
import type { ProxyGroupDef, SubProxyGroupType } from '../../types';
import {
  GROUP_TEMPLATES,
  GROUP_TYPE_OPTIONS,
  GroupTemplate,
  LATENCY_TYPES,
  QUICK_REGION_PRESETS,
  TEST_URL_PRESETS,
} from '../../constants/subPresets';
import { useModalBackdrop } from '../../hooks/useModalBackdrop';
import { SubProfileUrlTestPickerModal } from './SubProfileUrlTestPickerModal';
import { safeRegexMatch } from '../../utils/regex';

export interface SubProfileGroupModalProps {
  isOpen: boolean;
  group: ProxyGroupDef | null;
  groupIndex: number | null;
  allGroups: ProxyGroupDef[];
  selfBuiltNodes: {
    id: string;
    name: string;
    host: string;
    flag: string;
    formattedNames: string[];
  }[];
  nameError?: string;
  onClose: () => void;
  onSave: (index: number, updated: ProxyGroupDef) => void;
  onApplyTemplate?: (index: number, template: GroupTemplate) => void;
}

export const SubProfileGroupModal: React.FC<SubProfileGroupModalProps> = ({
  isOpen,
  group,
  groupIndex,
  allGroups,
  selfBuiltNodes,
  nameError: externalNameError,
  onClose,
  onSave,
}) => {
  const [draft, setDraft] = useState<ProxyGroupDef>(
    group || {
      name: '',
      type: 'select',
      includes: [],
      filter: '',
    }
  );

  const [isAdvancedOpen, setIsAdvancedOpen] = useState(false);
  const [showAllMatched, setShowAllMatched] = useState(false);
  const [isUrlPickerOpen, setIsUrlPickerOpen] = useState(false);
  const [localNameError, setLocalNameError] = useState('');
  const [isCustomDialerProxy, setIsCustomDialerProxy] = useState(false);

  // 每次打开或切换编辑对象时重置表单状态
  useEffect(() => {
    if (group) {
      setDraft({ ...group });
      setLocalNameError('');
      setIsAdvancedOpen(Boolean(group.filter || group.exclude));
      setIsCustomDialerProxy(false);
    }
  }, [group, isOpen]);

  const patchDraft = (patch: Partial<ProxyGroupDef>) => {
    setDraft((prev) => ({ ...prev, ...patch }));
    if (patch.name !== undefined && patch.name.trim()) {
      setLocalNameError('');
    }
  };

  const isGoogle = draft.name.toLowerCase().includes('google');
  const isSelfOnlyScope =
    Boolean(draft.only_self_built) ||
    draft.filter === '__SELF_BUILT__' ||
    ['自建节点', '自建专属组', '自建'].includes(draft.name?.trim());
  const isAllScope = !isSelfOnlyScope && !draft.filter && !draft.exclude;
  const matchedRegion = QUICK_REGION_PRESETS.find((r) => r.regex === draft.filter);
  const matchedTestPreset = TEST_URL_PRESETS.find(
    (p) => p.url.trim() === (draft.url || '').trim()
  );

  // 可作为前置代理的候选策略组（排除自身避免循环引用）
  const candidateGroups = useMemo(() => {
    return allGroups.filter((g) => g.name && g.name.trim() !== draft.name?.trim());
  }, [allGroups, draft.name]);

  // 判断当前的前置代理是否为已知的组或自建节点
  const isKnownDialerProxy = useMemo(() => {
    if (!draft.dialer_proxy) return true;
    const inGroups = candidateGroups.some((g) => g.name === draft.dialer_proxy);
    const inNodes = selfBuiltNodes.some((n) => n.name === draft.dialer_proxy);
    return inGroups || inNodes;
  }, [draft.dialer_proxy, candidateGroups, selfBuiltNodes]);

  // 匹配的自建节点计算
  const matchedSelfNodes = useMemo(() => {
    if (isSelfOnlyScope) return selfBuiltNodes;
    return selfBuiltNodes.filter((sn) => {
      if (draft.includes && draft.includes.some((inc) => sn.formattedNames.includes(inc))) {
        return true;
      }
      if (draft.filter) {
        const matched = sn.formattedNames.some((name) => safeRegexMatch(draft.filter, name));
        if (!matched) return false;
        if (draft.exclude) {
          if (sn.formattedNames.some((name) => safeRegexMatch(draft.exclude, name))) return false;
        }
        return true;
      }
      if (!draft.filter && !draft.exclude) return true;
      return false;
    });
  }, [draft, selfBuiltNodes, isSelfOnlyScope]);

  const hasSelfNodes = matchedSelfNodes.length > 0;

  const handleApplyTemplate = (tmpl: GroupTemplate) => {
    const isSelfBuilt =
      tmpl.only_self_built ||
      tmpl.name === '自建节点' ||
      tmpl.name === '自建专属组' ||
      tmpl.filter === '__SELF_BUILT__';

    setDraft((prev) => ({
      ...prev,
      name: tmpl.name,
      type: tmpl.type,
      only_self_built: isSelfBuilt,
      url: tmpl.url || 'http://www.gstatic.com/generate_204',
      filter: isSelfBuilt ? '' : (tmpl.filter || ''),
      includes: tmpl.includes || [],
      exclude_songzhong: tmpl.exclude_songzhong ?? false,
      exclude_invalid: tmpl.exclude_invalid ?? false,
      interval: tmpl.interval || 300,
      tolerance: tmpl.tolerance || 50,
    }));
    setLocalNameError('');
  };

  const handleConfirm = () => {
    if (!draft.name.trim()) {
      setLocalNameError('策略组名称不能为空');
      return;
    }
    if (groupIndex !== null) {
      onSave(groupIndex, draft);
    }
    onClose();
  };

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !group || groupIndex === null) return null;

  const currentNameError = localNameError || externalNameError;

  return (
    <>
      <div
        className="fixed inset-0 z-[70] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150"
        {...backdropProps}
      >
        <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full max-h-[90vh] flex flex-col overflow-hidden shadow-lg animate-in zoom-in-95 duration-150">
          {/* Header */}
          <div className="flex items-center justify-between px-5 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-950/50 shrink-0">
            <div className="flex items-center space-x-2 min-w-0">
              <Layers size={16} className="text-sky-500 shrink-0" />
              <div className="min-w-0">
                <h3 className="text-xs sm:text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
                  编辑策略组 · {draft.name || '未命名'}
                </h3>
              </div>
            </div>

            <div className="flex items-center space-x-2 shrink-0">
              {/* 载入预设模板 */}
              <select
                value=""
                onChange={(e) => {
                  const tmpl = GROUP_TEMPLATES.find((t) => t.name === e.target.value);
                  if (tmpl) handleApplyTemplate(tmpl);
                }}
                className="text-2xs px-2 py-1 rounded-md bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 outline-none cursor-pointer font-medium"
              >
                <option value="">载入预设模板...</option>
                <optgroup label="核心与系统策略组">
                  {GROUP_TEMPLATES.filter((t) => t.category === 'system').map((t) => (
                    <option key={t.name} value={t.name}>
                      {t.name} ({t.type})
                    </option>
                  ))}
                </optgroup>
                <optgroup label="常用测速组">
                  {GROUP_TEMPLATES.filter((t) => t.category === 'website').map((t) => (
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

              <button
                type="button"
                onClick={onClose}
                className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1 rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>
          </div>

          {/* Modal Body */}
          <div className="p-4 sm:p-5 space-y-3.5 overflow-y-auto flex-1 text-xs">
            {/* 过期 relay 废弃警告与一键修复 */}
            {draft.type === 'relay' && (
              <div className="px-3 py-2 rounded-md bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-800 dark:text-slate-200 flex items-center justify-between gap-2">
                <div className="flex items-center space-x-2 min-w-0">
                  <span className="px-1.5 py-0.5 rounded-xs bg-slate-200 dark:bg-slate-800 text-amber-700 dark:text-amber-400 text-2xs font-semibold shrink-0">
                    内核已废弃
                  </span>
                  <span>
                    Clash / Mihomo 已废弃 relay 策略组，请切换为 <strong>select</strong> 或 <strong>url-test</strong>。
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => patchDraft({ type: 'select' })}
                  className="px-2.5 py-1 rounded-md bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-200 text-2xs font-medium cursor-pointer shrink-0 transition"
                >
                  转为 select
                </button>
              </div>
            )}

            {/* 第一行：策略组名称与类型 */}
            <div className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-start">
              <div className="sm:col-span-7 space-y-1">
                <label className="block text-xs font-semibold text-slate-800 dark:text-slate-300">
                  策略组名称 *
                </label>
                <input
                  id={`sub-profile-group-modal-name`}
                  value={draft.name}
                  onChange={(e) => patchDraft({ name: e.target.value })}
                  placeholder="例如：OpenAI/AI / 海外流媒体 / 链式代理"
                  className={`w-full bg-white dark:bg-slate-900 border rounded-md px-3 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition font-medium ${
                    currentNameError
                      ? 'border-rose-400 dark:border-rose-600 focus:border-rose-500'
                      : 'border-slate-200 dark:border-slate-700'
                  }`}
                />
                {currentNameError && (
                  <p className="text-2xs text-rose-600 dark:text-rose-400 flex items-center space-x-1 font-medium">
                    <AlertCircle size={11} />
                    <span>{currentNameError}</span>
                  </p>
                )}
              </div>

              <div className="sm:col-span-5 space-y-1">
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
                    value={draft.type}
                    onChange={(e) =>
                      patchDraft({ type: e.target.value as SubProxyGroupType })
                    }
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-2.5 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition cursor-pointer font-medium"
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
                    {draft.type === 'relay' && (
                      <option value="relay" disabled className="text-amber-600 font-medium">
                        relay (新版内核已废弃)
                      </option>
                    )}
                  </select>
                )}
                <p className="text-2xs text-slate-500 dark:text-slate-400">
                  {isGoogle
                    ? 'Google 专属组强制单选模式，防止测速漂移导致送中'
                    : draft.type === 'url-test'
                    ? '后台定时测速，自动选择延迟最低的可用节点'
                    : draft.type === 'select'
                    ? '客户端手动点选切换节点'
                    : draft.type === 'fallback'
                    ? '按顺序首选第 1 个节点，故障时顺延自动切换'
                    : draft.type === 'relay'
                    ? 'relay 类型已废弃，建议立即转为 select'
                    : '多节点轮询随机分摊流量'}
                </p>
              </div>
            </div>

            {/* 链式跳板 / 前置代理 (dialer-proxy) */}
            <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                  <LinkIcon size={13} className="text-sky-500" />
                  <span>前置代理 (dialer-proxy)</span>
                </label>
                {draft.dialer_proxy && (
                  <button
                    type="button"
                    onClick={() => {
                      patchDraft({ dialer_proxy: '' });
                      setIsCustomDialerProxy(false);
                    }}
                    className="text-2xs text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 transition cursor-pointer"
                  >
                    清空前置
                  </button>
                )}
              </div>

              {isCustomDialerProxy ? (
                <div className="flex items-center space-x-2">
                  <input
                    type="text"
                    value={draft.dialer_proxy || ''}
                    onChange={(e) => patchDraft({ dialer_proxy: e.target.value.trim() })}
                    placeholder="输入自定义前置节点或策略组名称"
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-3 py-1.5 text-xs text-slate-900 dark:text-white font-mono outline-none focus:border-sky-500 transition"
                    autoFocus
                  />
                  <button
                    type="button"
                    onClick={() => setIsCustomDialerProxy(false)}
                    className="shrink-0 px-2.5 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-slate-100 dark:bg-slate-800 text-2xs text-slate-600 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-700 transition cursor-pointer"
                  >
                    返回下拉选择
                  </button>
                </div>
              ) : (
                <select
                  value={draft.dialer_proxy || ''}
                  onChange={(e) => {
                    const val = e.target.value;
                    if (val === '__CUSTOM__') {
                      setIsCustomDialerProxy(true);
                    } else {
                      patchDraft({ dialer_proxy: val });
                    }
                  }}
                  className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-3 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-sky-500 transition cursor-pointer"
                >
                  <option value="">直连出海（不使用前置代理）</option>
                  {candidateGroups.length > 0 && (
                    <optgroup label="策略组 (Proxy Group)">
                      {candidateGroups.map((g) => (
                        <option key={g.name} value={g.name}>
                          组: {g.name} ({g.type})
                        </option>
                      ))}
                    </optgroup>
                  )}
                  {selfBuiltNodes.length > 0 && (
                    <optgroup label="自建节点 (Self-Built Node)">
                      {selfBuiltNodes.map((node) => (
                        <option key={node.id} value={node.name}>
                          {node.flag ? `${node.flag} ` : ''}自建: {node.name}
                        </option>
                      ))}
                    </optgroup>
                  )}
                  {Boolean(draft.dialer_proxy && !isKnownDialerProxy) && (
                    <optgroup label="当前已设值">
                      <option value={draft.dialer_proxy}>
                        当前: {draft.dialer_proxy}
                      </option>
                    </optgroup>
                  )}
                  <option value="__CUSTOM__">✏️ 自定义输入代理名...</option>
                </select>
              )}
            </div>

            {/* 第二部分：固定成员 / 链式链路节点 */}
            {isGoogle ? (
              <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-950 text-slate-700 dark:text-slate-300 text-xs flex items-center justify-between gap-2">
                <div className="flex items-center space-x-2">
                  <ShieldAlert size={14} className="text-slate-500 dark:text-slate-400 shrink-0" />
                  <span>Google 防送中组：仅限单选物理节点，不支持嵌套策略组。</span>
                </div>
                {(draft.includes || []).length > 0 && (
                  <button
                    type="button"
                    onClick={() => patchDraft({ includes: [] })}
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
                    <span>首选固定置顶成员与联动组</span>
                    <span className="text-2xs text-slate-500 font-normal">
                      （将 DIRECT、其它策略组、或自建节点置顶，并支持调整先后顺序）
                    </span>
                  </label>

                  {/* 成员下拉添加 */}
                  <select
                    value=""
                    onChange={(e) => {
                      const val = e.target.value;
                      if (val && !(draft.includes || []).includes(val)) {
                        patchDraft({ includes: [...(draft.includes || []), val] });
                      }
                    }}
                    className="text-xs px-2.5 py-1 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 outline-none cursor-pointer font-medium max-w-xs"
                  >
                    <option value="">
                      + 添加固定成员/策略组...
                    </option>
                    <optgroup label="核心出网动作">
                      <option value="DIRECT" disabled={(draft.includes || []).includes('DIRECT')}>
                        DIRECT (直连出网)
                      </option>
                      <option value="REJECT" disabled={(draft.includes || []).includes('REJECT')}>
                        REJECT (拒绝/广告拦截)
                      </option>
                    </optgroup>
                    <optgroup label="其它可用策略组">
                      {allGroups
                        .filter((otherG, idx) => idx !== groupIndex && otherG.name.trim())
                        .map((otherG) => (
                          <option
                            key={otherG.name}
                            value={otherG.name}
                            disabled={(draft.includes || []).includes(otherG.name)}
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
                              disabled={(draft.includes || []).includes(sName)}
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
                <div className="flex flex-wrap items-center gap-1.5 min-h-[32px] p-2 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
                  {(draft.includes || []).length === 0 ? (
                    <span className="text-xs text-slate-400 dark:text-slate-500 italic pl-1">
                      无固定置顶成员（全部节点按下方范围自动筛选）
                    </span>
                  ) : (
                    draft.includes.map((inc, incIdx) => (
                      <span
                        key={incIdx}
                        className="inline-flex items-center space-x-1 px-2 py-0.5 rounded-sm text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 border border-slate-200 dark:border-slate-700"
                      >
                        <span>{inc === 'DIRECT' || inc === '直连' ? 'DIRECT (直连)' : inc}</span>
                        {incIdx > 0 && (
                          <button
                            type="button"
                            onClick={() => {
                              const nextInc = [...(draft.includes || [])];
                              const tmp = nextInc[incIdx - 1];
                              nextInc[incIdx - 1] = nextInc[incIdx];
                              nextInc[incIdx] = tmp;
                              patchDraft({ includes: nextInc });
                            }}
                            title="上移"
                            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-0.5 cursor-pointer"
                          >
                            <ArrowLeft size={10} />
                          </button>
                        )}
                        {incIdx < (draft.includes || []).length - 1 && (
                          <button
                            type="button"
                            onClick={() => {
                              const nextInc = [...(draft.includes || [])];
                              const tmp = nextInc[incIdx + 1];
                              nextInc[incIdx + 1] = nextInc[incIdx];
                              nextInc[incIdx] = tmp;
                              patchDraft({ includes: nextInc });
                            }}
                            title="下移"
                            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-0.5 cursor-pointer"
                          >
                            <ArrowRight size={10} />
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => {
                            const nextInc = [...(draft.includes || [])];
                            nextInc.splice(incIdx, 1);
                            patchDraft({ includes: nextInc });
                          }}
                          className="text-slate-400 hover:text-rose-500 p-0.5 cursor-pointer"
                        >
                          <X size={11} />
                        </button>
                      </span>
                    ))
                  )}
                  {(draft.includes || []).length > 0 && (
                    <button
                      type="button"
                      onClick={() => patchDraft({ includes: [] })}
                      className="text-2xs text-slate-400 hover:text-rose-500 ml-auto px-1 cursor-pointer font-medium"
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
                  onClick={() => setIsAdvancedOpen(!isAdvancedOpen)}
                  className="text-2xs text-sky-600 dark:text-sky-400 hover:underline flex items-center space-x-1 cursor-pointer font-medium"
                >
                  <SlidersHorizontal size={11} />
                  <span>{isAdvancedOpen ? '收起高级正则' : '高级正则 / 排除规则'}</span>
                </button>
              </div>

              {/* 范围快捷单选按钮组 */}
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => patchDraft({ filter: '', exclude: '', only_self_built: false })}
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
                  onClick={() => patchDraft({ filter: '', exclude: '', only_self_built: true })}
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
                  const isSelected = !isSelfOnlyScope && draft.filter === rp.regex;
                  return (
                    <button
                      key={rp.code}
                      type="button"
                      onClick={() =>
                        patchDraft({
                          filter: rp.regex,
                          exclude: draft.exclude || '',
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

              {/* 当前自建节点匹配状态反馈条 */}
              <div className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-slate-700 dark:text-slate-300 shrink-0">
                    {isSelfOnlyScope ? '自建专属模式:' : '实时自建节点匹配:'}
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
                          className="text-2xs text-sky-600 dark:text-sky-400 hover:text-sky-700 font-medium px-1 py-0.5 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer shrink-0"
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
                    : '外部订阅节点拉取时自动按相同规则筛选'}
                </span>
              </div>

              {/* 过滤送中节点选项 */}
              <div className="flex items-center justify-between p-2.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 transition">
                <label className="flex items-start space-x-2.5 cursor-pointer select-none flex-1">
                  <input
                    type="checkbox"
                    checked={Boolean(draft.exclude_songzhong)}
                    onChange={(e) => patchDraft({ exclude_songzhong: e.target.checked })}
                    className="rounded-sm border-slate-300 dark:border-slate-700 text-sky-600 focus:ring-sky-500 cursor-pointer h-4 w-4 mt-0.5"
                  />
                  <div className="space-y-0.5 flex-1">
                    <div className="flex items-center space-x-2">
                      <span className="font-semibold text-xs text-slate-800 dark:text-slate-200">
                        过滤送中节点
                      </span>
                      {draft.exclude_songzhong && (
                        <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 shrink-0">
                          已排除送中
                        </span>
                      )}
                    </div>
                    <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
                      自动剔除被 Google / YouTube 识别为中国大陆的受限节点，避免引发风控封锁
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
                        底层纳入正则 (filter)
                      </label>
                      <input
                        value={draft.filter || ''}
                        onChange={(e) => patchDraft({ filter: e.target.value, only_self_built: false })}
                        placeholder="留空匹配全部，或输入正则如 (?i)HK|香港"
                        className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500"
                      />
                    </div>
                    <div>
                      <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                        底层排除正则 (exclude)
                      </label>
                      <input
                        value={draft.exclude || ''}
                        onChange={(e) => patchDraft({ exclude: e.target.value })}
                        placeholder="匹配正则的节点将被排除，如 (?i)到期|官网"
                        className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500"
                      />
                    </div>
                  </div>
                </div>
              )}
            </div>

            {/* 第四部分：测速组专用参数 */}
            {LATENCY_TYPES.includes(draft.type) && (
              <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-1.5">
                  <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                    <Gauge size={13} className="text-slate-500" />
                    <span>测速探针配置</span>
                  </label>

                  <div className="flex items-center space-x-1.5">
                    <button
                      type="button"
                      onClick={() => setIsUrlPickerOpen(true)}
                      className="text-2xs px-2 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/50 border border-sky-200 dark:border-sky-800 text-sky-700 dark:text-sky-300 font-medium hover:bg-sky-100 transition cursor-pointer"
                    >
                      浏览探针库...
                    </button>
                    {/* 测速 URL 预设下拉选择框 */}
                    <select
                      value={matchedTestPreset ? matchedTestPreset.url : 'custom'}
                      onChange={(e) => {
                        if (e.target.value !== 'custom') {
                          patchDraft({ url: e.target.value });
                        }
                      }}
                      className="text-xs px-2.5 py-1 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-200 font-medium outline-none cursor-pointer max-w-xs"
                    >
                      <option value="custom">快捷选择预设探针...</option>
                      <optgroup label="AI 服务">
                        {TEST_URL_PRESETS.filter((p) => p.category === 'ai').map((p) => (
                          <option key={p.id} value={p.url}>
                            {p.label}
                          </option>
                        ))}
                      </optgroup>
                      <optgroup label="流媒体">
                        {TEST_URL_PRESETS.filter((p) => p.category === 'media').map((p) => (
                          <option key={p.id} value={p.url}>
                            {p.label}
                          </option>
                        ))}
                      </optgroup>
                      <optgroup label="社交通信">
                        {TEST_URL_PRESETS.filter((p) => p.category === 'im').map((p) => (
                          <option key={p.id} value={p.url}>
                            {p.label}
                          </option>
                        ))}
                      </optgroup>
                      <optgroup label="通用基准">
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
                      value={draft.url || ''}
                      onChange={(e) => patchDraft({ url: e.target.value })}
                      placeholder="http://www.gstatic.com/generate_204"
                      className={`w-full bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 ${
                        draft.url && !draft.url.startsWith('http://') && !draft.url.startsWith('https://')
                          ? 'border-rose-400 focus:border-rose-500'
                          : 'border-slate-200 dark:border-slate-800'
                      }`}
                    />
                  </div>

                  <div className="sm:col-span-2 space-y-1">
                    <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                      间隔 (秒)
                    </label>
                    <input
                      type="number"
                      min={10}
                      value={draft.interval ?? 300}
                      onChange={(e) =>
                        patchDraft({
                          interval: Math.max(10, Number(e.target.value) || 10),
                        })
                      }
                      className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                    />
                  </div>

                  <div className="sm:col-span-3 space-y-1">
                    <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                      容差 (ms)
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={draft.tolerance ?? 50}
                      onChange={(e) =>
                        patchDraft({
                          tolerance: Math.max(0, Number(e.target.value) || 0),
                        })
                      }
                      className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                    />
                  </div>
                </div>

                {matchedTestPreset && (
                  <div className="p-2 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-400 flex items-center space-x-1.5">
                    <span className="font-medium text-slate-700 dark:text-slate-300">探针目标:</span>
                    <span>{matchedTestPreset.desc}</span>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Modal Footer */}
          <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-950/50 flex items-center justify-between shrink-0">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 transition cursor-pointer"
            >
              取消
            </button>
            <button
              type="button"
              onClick={handleConfirm}
              className="px-4 py-1.5 rounded-md text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
            >
              <Check size={13} />
              <span>保存策略组配置</span>
            </button>
          </div>
        </div>
      </div>

      {/* URL 探针库子弹窗 */}
      <SubProfileUrlTestPickerModal
        isOpen={isUrlPickerOpen}
        onClose={() => setIsUrlPickerOpen(false)}
        currentUrl={draft.url}
        onSelect={(preset) => {
          patchDraft({ url: preset.url });
          setIsUrlPickerOpen(false);
        }}
      />
    </>
  );
};
