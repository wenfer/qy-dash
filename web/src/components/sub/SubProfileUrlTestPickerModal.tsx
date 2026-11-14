import React, { useState, useMemo } from 'react';
import { X, Search, Globe, Check, ArrowRight } from 'lucide-react';
import { TEST_URL_PRESETS, type TestUrlPreset } from '../../constants/subPresets';
import { useModalBackdrop } from '../../hooks/useModalBackdrop';

export interface SubProfileUrlTestPickerModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSelect: (preset: TestUrlPreset) => void;
  currentUrl?: string;
}

export const SubProfileUrlTestPickerModal: React.FC<SubProfileUrlTestPickerModalProps> = ({
  isOpen,
  onClose,
  onSelect,
  currentUrl = '',
}) => {
  const [search, setSearch] = useState('');
  const [selectedCategory, setSelectedCategory] = useState<string>('all');

  const categories = useMemo(() => [
    { key: 'all', label: '全部探针' },
    { key: 'ai', label: 'AI 服务' },
    { key: 'media', label: '流媒体' },
    { key: 'im', label: '社交/通信' },
    { key: 'common', label: '通用基准' },
    { key: 'dev', label: '开发者服务' },
  ], []);

  const filteredPresets = useMemo(() => {
    return TEST_URL_PRESETS.filter((p) => {
      const matchCat = selectedCategory === 'all' || p.category === selectedCategory;
      const q = search.trim().toLowerCase();
      const matchQuery =
        !q ||
        p.label.toLowerCase().includes(q) ||
        p.url.toLowerCase().includes(q) ||
        p.desc.toLowerCase().includes(q);
      return matchCat && matchQuery;
    });
  }, [selectedCategory, search]);

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen) return null;

  return (
    <div
      className="fixed inset-0 z-[80] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-750 rounded-lg max-w-2xl w-full max-h-[85vh] flex flex-col overflow-hidden shadow-lg dark:shadow-[0_4px_20px_rgba(0,0,0,0.5)]">
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-slate-750 bg-slate-50/70 dark:bg-slate-950/60">
          <div className="flex items-center space-x-2">
            <Globe size={16} className="text-sky-500" />
            <h3 className="text-base font-semibold text-slate-900 dark:text-slate-100">
              选择 URL-TEST 测速与测活探针
            </h3>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={16} />
          </button>
        </div>

        {/* Toolbar */}
        <div className="p-4 border-b border-slate-200 dark:border-slate-800 space-y-3 bg-white dark:bg-slate-900">
          <div className="relative">
            <Search size={14} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索探针名称、域名、场景描述..."
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-md pl-9 pr-3 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
            />
          </div>

          <div className="flex flex-wrap gap-1.5 text-xs">
            {categories.map((c) => (
              <button
                key={c.key}
                type="button"
                onClick={() => setSelectedCategory(c.key)}
                className={`px-2.5 py-1 rounded-md text-xs font-medium transition cursor-pointer ${
                  selectedCategory === c.key
                    ? 'bg-sky-600 text-white shadow-xs'
                    : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                }`}
              >
                {c.label}
              </button>
            ))}
          </div>
        </div>

        {/* Preset List */}
        <div className="p-4 overflow-y-auto space-y-2 flex-1">
          {filteredPresets.map((preset) => {
            const isCurrent = currentUrl.trim() === preset.url.trim();
            return (
              <div
                key={preset.id}
                onClick={() => {
                  onSelect(preset);
                  onClose();
                }}
                className={`p-3 rounded-lg border transition-colors duration-150 cursor-pointer flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 ${
                  isCurrent
                    ? 'border-sky-400 dark:border-sky-600 bg-sky-50/40 dark:bg-sky-950/30'
                    : 'border-slate-200 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-950/20 hover:border-slate-300 dark:hover:border-slate-700'
                }`}
              >
                <div className="space-y-1 min-w-0 flex-1">
                  <div className="flex items-center space-x-2">
                    <span className="font-semibold text-xs text-slate-900 dark:text-slate-100">
                      {preset.label}
                    </span>
                    <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 font-medium">
                      {preset.categoryLabel}
                    </span>
                    {isCurrent && (
                      <span className="inline-flex items-center space-x-0.5 text-2xs text-sky-600 dark:text-sky-400 font-medium">
                        <Check size={11} />
                        <span>当前使用</span>
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                    {preset.desc}
                  </p>
                  <p className="text-2xs font-mono text-slate-400 dark:text-slate-500 truncate">
                    {preset.url}
                  </p>
                </div>

                <div className="shrink-0 flex items-center justify-end">
                  <button
                    type="button"
                    className="px-2.5 py-1 rounded-md text-xs font-medium text-sky-600 dark:text-sky-400 hover:bg-sky-50 dark:hover:bg-sky-950/50 flex items-center space-x-1 transition"
                  >
                    <span>应用</span>
                    <ArrowRight size={12} />
                  </button>
                </div>
              </div>
            );
          })}
        </div>

        {/* Footer */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 flex justify-end">
          <button
            type="button"
            onClick={onClose}
            className="px-3 py-1.5 rounded-md text-xs font-medium text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
