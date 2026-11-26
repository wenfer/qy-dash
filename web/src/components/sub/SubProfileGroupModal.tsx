import React, { useState, useEffect, useMemo } from 'react';
import {
  AlertCircle,
  Check,
  Gauge,
  Layers,
  Link as LinkIcon,
  X,
} from 'lucide-react';
import type { ProxyGroupDef, SubProxyGroupType } from '../../types';
import {
  GROUP_TEMPLATES,
  GROUP_TYPE_OPTIONS,
  GroupTemplate,
  LATENCY_TYPES,
  TEST_URL_PRESETS,
} from '../../constants/subPresets';
import { useModalBackdrop } from '../../hooks/useModalBackdrop';
import { SubProfileUrlTestPickerModal } from './SubProfileUrlTestPickerModal';
import { SubFilterRuleEditor } from './SubFilterRuleEditor';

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
  /** 整体方案保存失败的原因，需显示在弹窗内（主表单被遮住，用户看不到） */
  saveError?: string;
  onClose: () => void;
  /** 返回是否真的落库成功，失败时弹窗保持打开以便用户修正 */
  onSave: (index: number, updated: ProxyGroupDef) => Promise<boolean>;
  onApplyTemplate?: (index: number, template: GroupTemplate) => void;
}

export const SubProfileGroupModal: React.FC<SubProfileGroupModalProps> = ({
  isOpen,
  group,
  groupIndex,
  allGroups,
  selfBuiltNodes,
  nameError: externalNameError,
  saveError,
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

  const [isUrlPickerOpen, setIsUrlPickerOpen] = useState(false);
  const [localNameError, setLocalNameError] = useState('');
  const [isCustomDialerProxy, setIsCustomDialerProxy] = useState(false);
  const [saving, setSaving] = useState(false);

  // 每次打开或切换编辑对象时重置表单状态
  useEffect(() => {
    if (group) {
      setDraft({ ...group });
      setLocalNameError('');
      setIsCustomDialerProxy(false);
    }
  }, [group, isOpen]);

  const patchDraft = (patch: Partial<ProxyGroupDef>) => {
    setDraft((prev) => ({ ...prev, ...patch }));
    if (patch.name !== undefined && patch.name.trim()) {
      setLocalNameError('');
    }
  };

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
      include_fronting: tmpl.include_fronting ?? false,
      interval: tmpl.interval || 300,
      tolerance: tmpl.tolerance || 50,
    }));
    setLocalNameError('');
  };

  const toggleIncludeMember = (memberName: string) => {
    setDraft((prev) => {
      const current = prev.includes || [];
      const exists = current.includes(memberName);
      const next = exists
        ? current.filter((item) => item !== memberName)
        : [...current, memberName];
      // 首次勾选下级策略组时，若当前为「全部节点」模式，自动切到「条件筛选」避免把全量底层节点混入
      const shouldSwitchToRule = !exists && current.length === 0 && prev.scope_mode === 'all';
      return {
        ...prev,
        includes: next,
        ...(shouldSwitchToRule ? { scope_mode: 'rule', filter: '', only_self_built: false } : {}),
      };
    });
  };

  // 保存即落库：此前这里只把 draft 写回父组件的本地 state，用户以为已经保存，
  // 刷新页面后改动全丢。现在直接提交整份方案，成功后才关闭弹窗。
  const handleConfirm = async () => {
    if (!draft.name.trim()) {
      setLocalNameError('策略组名称不能为空');
      return;
    }
    if (groupIndex === null || saving) return;
    setSaving(true);
    try {
      const saved: ProxyGroupDef = { ...draft, includes: draft.includes || [] };
      const ok = await onSave(groupIndex, saved);
      if (ok) onClose();
    } finally {
      setSaving(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen || !group || groupIndex === null) return null;

  const currentNameError = localNameError || externalNameError;

  return (
    <>
      <div
        className="fixed inset-0 z-[70] glass-backdrop flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150"
        {...backdropProps}
      >
        <div className="glass-modal rounded-xl max-w-2xl w-full max-h-[90vh] flex flex-col overflow-hidden animate-in zoom-in-95 duration-150">
          {/* Header */}
          <div className="flex items-center justify-between px-5 py-3 border-b glass-chrome shrink-0">
            <div className="flex items-center space-x-2 min-w-0">
              <Layers size={16} className="text-accent shrink-0" />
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
                className="text-2xs px-2 py-1 rounded-md glass-input text-slate-700 dark:text-slate-300 outline-none cursor-pointer font-medium"
              >
                <option value="">载入模板</option>
                <optgroup label="系统">
                  {GROUP_TEMPLATES.filter((t) => t.category === 'system').map((t) => (
                    <option key={t.name} value={t.name}>
                      {t.name} ({t.type})
                    </option>
                  ))}
                </optgroup>
                <optgroup label="常用">
                  {GROUP_TEMPLATES.filter((t) => t.category === 'website').map((t) => (
                    <option key={t.name} value={t.name}>
                      {t.name} ({t.type})
                    </option>
                  ))}
                </optgroup>
                <optgroup label="地区">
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
                className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1 rounded-md hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>
          </div>

          {/* Modal Body */}
          <div className="p-4 sm:p-5 space-y-3.5 overflow-y-auto flex-1 text-xs">
            {/* 过期 relay 废弃警告与一键修复 */}
            {draft.type === 'relay' && (
              <div className="px-3 py-2 rounded-md glass-section text-xs text-slate-800 dark:text-slate-200 flex items-center justify-between gap-2">
                <div className="flex items-center space-x-2 min-w-0">
                  <span className="px-1.5 py-0.5 rounded-xs bg-warn/15 text-warn text-2xs font-semibold shrink-0">
                    内核已废弃
                  </span>
                  <span>
                    Clash / Mihomo 已移除 relay，请改用 <strong>select</strong> 或 <strong>url-test</strong>。
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => patchDraft({ type: 'select' })}
                  className="px-2.5 py-1 rounded-md glass-btn text-slate-800 dark:text-slate-200 text-2xs font-medium cursor-pointer shrink-0"
                >
                  转为 select
                </button>
              </div>
            )}

            {/* 第一行：策略组名称、类型与前置代理（单行三列响应式网格） */}
            <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-start">
              <div className="sm:col-span-5 space-y-1">
                <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                  策略组名称 *
                </label>
                <input
                  id={`sub-profile-group-modal-name`}
                  value={draft.name}
                  onChange={(e) => patchDraft({ name: e.target.value })}
                  placeholder="如：OpenAI、海外流媒体"
                  className={`w-full glass-input rounded-md px-2.5 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-accent font-medium ${
                    currentNameError
                      ? 'border-bad focus:border-bad'
                      : ''
                  }`}
                />
                {currentNameError && (
                  <p className="text-2xs text-bad flex items-center space-x-1 font-medium">
                    <AlertCircle size={11} />
                    <span>{currentNameError}</span>
                  </p>
                )}
              </div>

              <div className="sm:col-span-3 space-y-1">
                <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-300">
                  类型
                </label>
                <select
                  value={draft.type}
                  onChange={(e) =>
                    patchDraft({ type: e.target.value as SubProxyGroupType })
                  }
                  className="w-full glass-input rounded-md px-2 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-accent transition cursor-pointer font-medium"
                >
                  {GROUP_TYPE_OPTIONS.map((opt) => (
                    <option
                      key={opt.value}
                      value={opt.value}
                    >
                      {opt.label}
                    </option>
                  ))}
                  {draft.type === 'relay' && (
                    <option value="relay" disabled className="text-warn font-medium">
                      relay (内核已废弃)
                    </option>
                  )}
                </select>
              </div>

              {/* 前置代理 (dialer-proxy) 内联化，告别独立占满一整行的大容器 */}
              <div className="sm:col-span-4 space-y-1">
                <div className="flex items-center justify-between">
                  <label className="text-2xs font-semibold text-slate-700 dark:text-slate-300 flex items-center space-x-1">
                    <LinkIcon size={11} className="text-accent" />
                    <span>前置代理</span>
                  </label>
                  {draft.dialer_proxy && (
                    <button
                      type="button"
                      onClick={() => {
                        patchDraft({ dialer_proxy: '' });
                        setIsCustomDialerProxy(false);
                      }}
                      className="text-2xs text-slate-500 dark:text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-pointer"
                    >
                      清空
                    </button>
                  )}
                </div>

                {isCustomDialerProxy ? (
                  <div className="flex items-center space-x-1.5">
                    <input
                      type="text"
                      value={draft.dialer_proxy || ''}
                      onChange={(e) => patchDraft({ dialer_proxy: e.target.value.trim() })}
                      placeholder="前置节点或组名"
                      className="w-full glass-input rounded-md px-2 py-1.5 text-xs text-slate-900 dark:text-white font-mono outline-none focus:border-accent"
                      autoFocus
                    />
                    <button
                      type="button"
                      onClick={() => setIsCustomDialerProxy(false)}
                      className="shrink-0 px-2 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white/55 dark:bg-white/[0.08] text-2xs text-slate-600 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-700 cursor-pointer"
                    >
                      选择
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
                    className="w-full glass-input rounded-md px-2 py-1.5 text-xs text-slate-900 dark:text-white outline-none focus:border-accent transition cursor-pointer"
                  >
                    <option value="">直连（无前置）</option>
                    {candidateGroups.length > 0 && (
                      <optgroup label="策略组">
                        {candidateGroups.map((g) => (
                          <option key={g.name} value={g.name}>
                            组：{g.name}（{g.type}）
                          </option>
                        ))}
                      </optgroup>
                    )}
                    {selfBuiltNodes.length > 0 && (
                      <optgroup label="自建节点">
                        {selfBuiltNodes.map((node) => (
                          <option key={node.id} value={node.name}>
                            {node.flag ? `${node.flag} ` : ''}自建：{node.name}
                          </option>
                        ))}
                      </optgroup>
                    )}
                    {Boolean(draft.dialer_proxy && !isKnownDialerProxy) && (
                      <optgroup label="当前值">
                        <option value={draft.dialer_proxy}>
                          当前：{draft.dialer_proxy}
                        </option>
                      </optgroup>
                    )}
                    <option value="__CUSTOM__">自定义输入…</option>
                  </select>
                )}
              </div>
            </div>

            {/* 第二部分：纳入其他策略组 / 内置策略（组合调度） */}
            <div className="p-2.5 rounded-lg glass-section space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <label className="text-2xs font-semibold text-slate-800 dark:text-slate-200">
                  引用其他策略组 / 内置策略
                </label>
                <span className="text-2xs text-slate-500 dark:text-slate-400">
                  {(draft.includes?.length || 0) > 0
                    ? `已选 ${draft.includes!.length} 项`
                    : '可选；勾选后可直接按组切换'}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {candidateGroups.map((g) => {
                  const active = (draft.includes || []).includes(g.name);
                  return (
                    <button
                      key={g.name}
                      type="button"
                      onClick={() => toggleIncludeMember(g.name)}
                      className={`px-2 py-1 rounded-md text-2xs font-medium border transition cursor-pointer ${
                        active
                          ? 'border-accent/40 bg-accent/10 text-accent font-semibold shadow-2xs'
                          : 'glass-chip text-slate-600 dark:text-slate-300 hover:border-slate-300 dark:hover:border-slate-600'
                      }`}
                    >
                      {g.name}
                    </button>
                  );
                })}
                {draft.type !== 'relay' && (
                  <>
                    {(['DIRECT', 'REJECT'] as const).map((builtin) => {
                      const active = (draft.includes || []).includes(builtin);
                      return (
                        <button
                          key={builtin}
                          type="button"
                          onClick={() => toggleIncludeMember(builtin)}
                          className={`px-2 py-1 rounded-md text-2xs font-medium border transition cursor-pointer ${
                            active
                              ? 'border-accent/40 bg-accent/10 text-accent font-semibold shadow-2xs'
                              : 'glass-chip text-slate-500 dark:text-slate-400 hover:border-slate-300 dark:hover:border-slate-600'
                          }`}
                        >
                          {builtin}
                        </button>
                      );
                    })}
                  </>
                )}
              </div>
              <p className="text-2xs text-slate-500 dark:text-slate-400 leading-relaxed">
                若只需按勾选的策略组进行切换（不混入底层单节点），保持下方为「条件筛选」且不填节点筛选条件即可。
              </p>
            </div>

            {/* 第三部分：节点筛选与包含范围（防呆规则编辑器） */}
            <SubFilterRuleEditor
              filter={draft.filter || ''}
              exclude={draft.exclude || ''}
              groupName={draft.name}
              scopeMode={draft.scope_mode}
              onlySelfBuilt={Boolean(draft.only_self_built)}
              excludeSongzhong={Boolean(draft.exclude_songzhong)}
              excludeInvalid={Boolean(draft.exclude_invalid)}
              includeFronting={Boolean(draft.include_fronting)}
              selfBuiltNodes={selfBuiltNodes}
              onChange={(patch) => patchDraft(patch)}
            />

            {/* 第四部分：测速组专用参数 */}
            {LATENCY_TYPES.includes(draft.type) && (
              <div className="p-2.5 rounded-lg glass-section space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-1.5">
                  <label className="text-2xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                    <Gauge size={12} className="text-slate-500" />
                    <span>测速设置</span>
                  </label>

                  <div className="flex items-center space-x-1.5">
                    <button
                      type="button"
                      onClick={() => setIsUrlPickerOpen(true)}
                      className="text-2xs px-2 py-0.5 rounded-sm bg-accent/10 border border-accent/25 text-accent font-medium hover:bg-accent/15 transition cursor-pointer"
                    >
                      探针库
                    </button>
                    {/* 测速 URL 预设下拉选择框 */}
                    <select
                      value={matchedTestPreset ? matchedTestPreset.url : 'custom'}
                      onChange={(e) => {
                        if (e.target.value !== 'custom') {
                          patchDraft({ url: e.target.value });
                        }
                      }}
                      className="text-2xs px-2 py-0.5 rounded-md glass-input text-slate-800 dark:text-slate-200 font-medium outline-none cursor-pointer max-w-[180px]"
                    >
                      <option value="custom">选择预设地址…</option>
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

                <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center">
                  <div className="sm:col-span-7 space-y-0.5">
                    <input
                      value={draft.url || ''}
                      onChange={(e) => patchDraft({ url: e.target.value })}
                      placeholder="http://www.gstatic.com/generate_204"
                      className={`w-full glass-input rounded px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-accent ${
                        draft.url && !draft.url.startsWith('http://') && !draft.url.startsWith('https://')
                          ? 'border-bad focus:border-bad'
                          : ''
                      }`}
                    />
                  </div>

                  <div className="sm:col-span-2 flex items-center space-x-1">
                    <span className="text-2xs text-slate-500 shrink-0">间隔:</span>
                    <input
                      type="number"
                      min={10}
                      value={draft.interval ?? 300}
                      onChange={(e) =>
                        patchDraft({
                          interval: Math.max(10, Number(e.target.value) || 10),
                        })
                      }
                      className="w-full glass-input rounded px-1.5 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent tabular-nums"
                    />
                    <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">s</span>
                  </div>

                  <div className="sm:col-span-3 flex items-center space-x-1">
                    <span className="text-2xs text-slate-500 shrink-0">容差:</span>
                    <input
                      type="number"
                      min={0}
                      value={draft.tolerance ?? 50}
                      onChange={(e) =>
                        patchDraft({
                          tolerance: Math.max(0, Number(e.target.value) || 0),
                        })
                      }
                      className="w-full glass-input rounded px-1.5 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent tabular-nums"
                    />
                    <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">ms</span>
                  </div>
                </div>

                {matchedTestPreset && (
                  <div className="px-2 py-1 rounded glass-section text-2xs text-slate-600 dark:text-slate-400 flex items-center space-x-1.5">
                    <span className="font-medium text-slate-700 dark:text-slate-300">目标:</span>
                    <span>{matchedTestPreset.desc}</span>
                  </div>
                )}
              </div>
            )}
          </div>

          {saveError && (
            <div className="px-5 py-2 border-t glass-chrome text-2xs text-bad flex items-start space-x-1.5 shrink-0">
              <AlertCircle size={12} className="shrink-0 mt-0.5 text-bad" />
              <span>{saveError}</span>
            </div>
          )}

          {/* Modal Footer */}
          <div className="px-5 py-3 border-t glass-chrome flex items-center justify-between shrink-0">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white glass-btn cursor-pointer"
            >
              取消
            </button>
            <button
              type="button"
              onClick={handleConfirm}
              disabled={saving}
              className="px-4 py-1.5 rounded-md text-xs font-semibold text-white bg-accent hover:bg-accent/85 transition flex items-center space-x-1.5 cursor-pointer shadow-xs disabled:opacity-50 disabled:cursor-wait"
            >
              <Check size={13} />
              <span>{saving ? '保存中…' : '保存'}</span>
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
