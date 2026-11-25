import React from 'react';
import { Globe, Plus, Trash2 } from 'lucide-react';
import type { RuleProviderDef } from '../../types';
import { PRESET_PROVIDERS } from '../../constants/subPresets';

export interface SubProfileProvidersTabProps {
  providers: RuleProviderDef[];
  onAddProvider: (provider?: RuleProviderDef) => void;
  onPatchProvider: (index: number, patch: Partial<RuleProviderDef>) => void;
  onRemoveProvider: (index: number) => void;
}

export const SubProfileProvidersTab: React.FC<SubProfileProvidersTabProps> = ({
  providers,
  onAddProvider,
  onPatchProvider,
  onRemoveProvider,
}) => {
  return (
    <div className="space-y-3">
      {/* 规则集防呆模板载入工具栏 */}
      <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex items-center space-x-1.5 text-slate-700 dark:text-slate-300 font-semibold">
          <Globe size={14} className="text-slate-500" />
          <span>常用远端规则集载入:</span>
        </div>

        <select
          value=""
          onChange={(e) => {
            const preset = PRESET_PROVIDERS.find((p) => p.name === e.target.value);
            if (preset) {
              onAddProvider({
                name: preset.name,
                type: preset.type,
                behavior: preset.behavior,
                format: preset.format,
                url: preset.url,
                lazy: true,
                interval: 86400,
              });
            }
          }}
          className="px-2.5 py-1 rounded-md bg-white/70 dark:bg-white/10 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium outline-none cursor-pointer"
        >
          <option value="">载入规则集模板...</option>
          {PRESET_PROVIDERS.map((p) => (
            <option key={p.name} value={p.name}>
              {p.label}
            </option>
          ))}
        </select>
      </div>

      {providers.length === 0 && (
        <div className="text-center py-10 bg-white/50 dark:bg-white/[0.05] border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
          <p className="text-xs text-slate-600 dark:text-slate-400">
            暂未添加规则集。规则集用于在分流规则中使用 RULE-SET 引用外部去广告或代理规则集。
          </p>
          <button
            onClick={() => onAddProvider()}
            className="mt-3 px-3 py-1.5 rounded-md bg-accent text-white text-xs font-medium hover:bg-accent/85 transition inline-flex items-center space-x-1"
          >
            <Plus size={12} />
            <span>添加空白规则集</span>
          </button>
        </div>
      )}

      {providers.length > 0 && (
        <div className="space-y-2">
          {providers.map((p, i) => (
            <div
              key={i}
              id={`sub-profile-provider-${i}`}
              className="bg-white/75 dark:bg-white/[0.07]/50 border border-slate-200 dark:border-slate-800 rounded-lg p-3 space-y-2.5"
            >
              <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center">
                <div className="sm:col-span-4">
                  <input
                    id={`sub-profile-provider-${i}-name`}
                    value={p.name}
                    onChange={(e) => onPatchProvider(i, { name: e.target.value })}
                    placeholder="规则集名称（RULE-SET 引用名）"
                    className="w-full bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-2.5 py-1 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-accent font-medium"
                  />
                </div>

                <div className="sm:col-span-2">
                  <select
                    value={p.behavior || 'classical'}
                    onChange={(e) =>
                      onPatchProvider(i, {
                        behavior: e.target.value as RuleProviderDef['behavior'],
                      })
                    }
                    className="w-full bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent"
                  >
                    <option value="classical">classical</option>
                    <option value="domain">domain</option>
                    <option value="ipcidr">ipcidr</option>
                  </select>
                </div>

                <div className="sm:col-span-2">
                  <select
                    value={p.format || 'yaml'}
                    onChange={(e) =>
                      onPatchProvider(i, {
                        format: e.target.value as RuleProviderDef['format'],
                      })
                    }
                    className="w-full bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent"
                  >
                    <option value="yaml">yaml</option>
                    <option value="text">text</option>
                    <option value="mrs">mrs</option>
                  </select>
                </div>

                <div className="sm:col-span-2 flex items-center">
                  <label className="flex items-center space-x-1.5 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={p.lazy ?? true}
                      onChange={(e) => onPatchProvider(i, { lazy: e.target.checked })}
                      className="accent-sky-500 rounded-sm"
                    />
                    <span>懒加载 (lazy)</span>
                  </label>
                </div>

                <div className="sm:col-span-2 flex justify-end">
                  <button
                    type="button"
                    onClick={() => onRemoveProvider(i)}
                    className="p-1 rounded-sm text-slate-400 hover:text-bad transition cursor-pointer"
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-12 gap-2">
                <div className="sm:col-span-9">
                  <input
                    id={`sub-profile-provider-${i}-url`}
                    value={p.url || ''}
                    onChange={(e) => onPatchProvider(i, { url: e.target.value })}
                    placeholder="规则集远端下载地址 (https://...)"
                    className="w-full bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-2.5 py-1 text-xs font-mono text-slate-900 dark:text-slate-200 outline-none focus:border-accent"
                  />
                </div>
                <div className="sm:col-span-3">
                  <input
                    type="number"
                    min={0}
                    value={p.interval ?? 86400}
                    onChange={(e) =>
                      onPatchProvider(i, {
                        interval: Math.max(0, Number(e.target.value) || 0),
                      })
                    }
                    placeholder="更新间隔（秒）"
                    className="w-full bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent"
                  />
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
