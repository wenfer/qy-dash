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
      includes: [],
      exclude_songzhong: tmpl.exclude_songzhong ?? false,
      exclude_invalid: tmpl.exclude_invalid ?? false,
      interval: tmpl.interval || 300,
      tolerance: tmpl.tolerance || 50,
    }));
    setLocalNameError('');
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
      const saved: ProxyGroupDef = { ...draft, includes: [] };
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
        className="fixed inset-0 z-[70] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150"
        {...backdropProps}
      >
        <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full max-h-[90vh] flex flex-col overflow-hidden shadow-xl dark:shadow-2xl animate-in zoom-in-95 duration-150">
          {/* Header */}
          <div className="flex items-center justify-between px-5 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-950/60 shrink-0">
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
                    Clash / Mihomo 已移除 relay，请改用 <strong>select</strong> 或 <strong>url-test</strong>。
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
                  名称 *
                </label>
                <input
                  id={`sub-profile-group-modal-name`}
                  value={draft.name}
                  onChange={(e) => patchDraft({ name: e.target.value })}
                  placeholder="如：OpenAI、海外流媒体、链式代理"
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
                  类型
                </label>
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
                <p className="text-2xs text-slate-500 dark:text-slate-400">
                  {draft.type === 'url-test'
                    ? '定时测速，自动选延迟最低的节点'
                    : draft.type === 'select'
                    ? '手动点选切换节点'
                    : draft.type === 'fallback'
                    ? '按顺序用第一个，故障时依次切换'
                    : draft.type === 'relay'
                    ? '已废弃，请转为 select'
                    : '多节点轮询分担流量'}
                </p>
              </div>
            </div>

            {/* 链式跳板 / 前置代理 (dialer-proxy) */}
            <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                  <LinkIcon size={13} className="text-sky-500" />
                  <span>前置代理</span>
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
                    清空
                  </button>
                )}
              </div>

              {isCustomDialerProxy ? (
                <div className="flex items-center space-x-2">
                  <input
                    type="text"
                    value={draft.dialer_proxy || ''}
                    onChange={(e) => patchDraft({ dialer_proxy: e.target.value.trim() })}
                    placeholder="输入前置节点或组名"
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-3 py-1.5 text-xs text-slate-900 dark:text-white font-mono outline-none focus:border-sky-500 transition"
                    autoFocus
                  />
                  <button
                    type="button"
                    onClick={() => setIsCustomDialerProxy(false)}
                    className="shrink-0 px-2.5 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-slate-100 dark:bg-slate-800 text-2xs text-slate-600 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-700 transition cursor-pointer"
                  >
                    返回选择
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
                  <option value="">直连（不用前置）</option>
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

            {/* 第二部分：节点筛选与包含范围（防呆规则编辑器） */}
            <SubFilterRuleEditor
              filter={draft.filter || ''}
              exclude={draft.exclude || ''}
              groupName={draft.name}
              scopeMode={draft.scope_mode}
              onlySelfBuilt={Boolean(draft.only_self_built)}
              excludeSongzhong={Boolean(draft.exclude_songzhong)}
              selfBuiltNodes={selfBuiltNodes}
              onChange={(patch) => patchDraft(patch)}
            />

            {/* 第四部分：测速组专用参数 */}
            {LATENCY_TYPES.includes(draft.type) && (
              <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-1.5">
                  <label className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
                    <Gauge size={13} className="text-slate-500" />
                    <span>测速设置</span>
                  </label>

                  <div className="flex items-center space-x-1.5">
                    <button
                      type="button"
                      onClick={() => setIsUrlPickerOpen(true)}
                      className="text-2xs px-2 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/50 border border-sky-200 dark:border-sky-800 text-sky-700 dark:text-sky-300 font-medium hover:bg-sky-100 transition cursor-pointer"
                    >
                      浏览测速地址…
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
                      测速地址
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
                    <span className="font-medium text-slate-700 dark:text-slate-300">测试目标：</span>
                    <span>{matchedTestPreset.desc}</span>
                  </div>
                )}
              </div>
            )}
          </div>

          {saveError && (
            <div className="px-5 py-2 border-t border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 text-2xs text-rose-600 dark:text-rose-400 flex items-start space-x-1.5 shrink-0">
              <AlertCircle size={12} className="shrink-0 mt-0.5 text-rose-500" />
              <span>{saveError}</span>
            </div>
          )}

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
              disabled={saving}
              className="px-4 py-1.5 rounded-md text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs disabled:opacity-50 disabled:cursor-wait"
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
