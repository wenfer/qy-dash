import React, { useState } from 'react';
import { ChevronDown, ChevronRight, Sliders } from 'lucide-react';
import type { NodePipelineConfig } from '../../types';
import { TagInput } from '../TagInput';

interface SubProfilePipelineTabProps {
  pipeline: NodePipelineConfig;
  onChange: (next: NodePipelineConfig) => void;
}

const PROTOCOL_OPTIONS = [
  'vless',
  'vmess',
  'trojan',
  'ss',
  'shadowsocks',
  'socks5',
  'http',
  'hysteria2',
  'tuic',
  'anytls',
];

const DEDUP_OPTIONS: Array<{ value: NodePipelineConfig['dedup_by']; label: string }> = [
  { value: 'full_link', label: '完整分享链接（推荐）' },
  { value: 'host_port', label: '主机与端口' },
  { value: 'name', label: '节点名称' },
];

const SORT_OPTIONS: Array<{ value: NodePipelineConfig['sort_by']; label: string }> = [
  { value: 'region', label: '按国家地区常用顺序（推荐）' },
  { value: 'source', label: '保持订阅源原始顺序' },
  { value: 'name', label: '按节点名称 (A-Z)' },
];

const TEMPLATE_TAGS = ['{name}', '{protocol}', '{region}', '{source}', '{index}', '{host}', '{port}'];

export const SubProfilePipelineTab: React.FC<SubProfilePipelineTabProps> = ({
  pipeline,
  onChange,
}) => {
  const protocols = (pipeline.protocols || '')
    .split(',')
    .map((p) => p.trim())
    .filter(Boolean);

  const [showAdvanced, setShowAdvanced] = useState(
    (pipeline.max_nodes ?? 0) > 0 || Boolean(pipeline.dialer_proxy)
  );

  const patch = (partial: Partial<NodePipelineConfig>) => {
    onChange({ ...pipeline, ...partial });
  };

  const toggleProtocol = (proto: string) => {
    const next = protocols.includes(proto)
      ? protocols.filter((p) => p !== proto)
      : [...protocols, proto];
    patch({ protocols: next.join(',') });
  };

  const insertPlaceholder = (ph: string) => {
    const cur = pipeline.rename_template || '';
    patch({ rename_template: cur ? `${cur} ${ph}` : ph });
  };

  return (
    <div className="space-y-3.5 text-xs">
      {/* 1. 节点过滤：包含/排除关键词与协议筛选 */}
      <div className="glass-section rounded-lg p-3 space-y-2.5">
        <div>
          <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
            包含关键词 <span className="text-slate-500 font-normal">(白名单，留空不限)</span>
          </label>
          <TagInput
            value={pipeline.include_keywords || ''}
            onChange={(_, joined) => patch({ include_keywords: joined })}
            placeholder="例如 Fast、Key、USAI，回车添加"
          />
        </div>

        <div>
          <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
            排除关键词 <span className="text-slate-500 font-normal">(黑名单，回车添加)</span>
          </label>
          <TagInput
            value={pipeline.exclude_keywords || ''}
            onChange={(_, joined) => patch({ exclude_keywords: joined })}
            placeholder="输入关键词并按回车添加"
          />
        </div>

        <div className="flex flex-wrap items-center gap-2 pt-1 border-t border-slate-200 dark:border-slate-800/50">
          <span className="text-2xs text-slate-600 dark:text-slate-400 font-medium shrink-0">
            协议限定:
          </span>
          <div className="flex flex-wrap gap-1">
            {PROTOCOL_OPTIONS.map((proto) => {
              const on = protocols.includes(proto);
              return (
                <button
                  key={proto}
                  type="button"
                  onClick={() => toggleProtocol(proto)}
                  className={`px-2 py-0.5 rounded-sm text-2xs font-medium border transition cursor-pointer ${
                    on
                      ? 'border-accent/25 bg-white/70 dark:bg-white/10 text-accent font-semibold shadow-xs'
                      : 'border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                  }`}
                >
                  {proto}
                </button>
              );
            })}
          </div>
          <span className="text-2xs text-slate-500 ml-auto hidden sm:inline">
            {protocols.length === 0 ? '包含全部协议' : `已限定 ${protocols.length} 种协议`}
          </span>
        </div>
      </div>

      {/* 2. 去重与排序策略 */}
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 max-w-2xl">
        <div>
          <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
            去重策略
          </label>
          <select
            value={pipeline.dedup_by || 'full_link'}
            onChange={(e) => patch({ dedup_by: e.target.value as NodePipelineConfig['dedup_by'] })}
            className="w-full glass-input rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-accent cursor-pointer"
          >
            {DEDUP_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
            排序策略
          </label>
          <select
            value={pipeline.sort_by || 'region'}
            onChange={(e) => patch({ sort_by: e.target.value as NodePipelineConfig['sort_by'] })}
            className="w-full glass-input rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-accent cursor-pointer"
          >
            {SORT_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* 3. 重命名模板 */}
      <div className="glass-section rounded-lg p-3 space-y-1.5">
        <div className="flex items-center justify-between">
          <label className="text-xs font-semibold text-slate-700 dark:text-slate-300">
            重命名模板
          </label>
          {pipeline.keep_original_name && (
            <span className="text-2xs text-warn font-medium">已开启保留原名</span>
          )}
        </div>
        <input
          value={pipeline.rename_template || ''}
          onChange={(e) => patch({ rename_template: e.target.value })}
          placeholder="{region} {name} | {protocol}"
          disabled={pipeline.keep_original_name}
          className="w-full max-w-2xl glass-input rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-accent transition disabled:opacity-40"
        />
        <div className="flex flex-wrap items-center gap-1 pt-0.5">
          <span className="text-2xs text-slate-500 mr-1">占位符:</span>
          {TEMPLATE_TAGS.map((tag) => (
            <button
              key={tag}
              type="button"
              disabled={pipeline.keep_original_name}
              onClick={() => insertPlaceholder(tag)}
              className="px-1.5 py-0.5 rounded-sm bg-white/70 dark:bg-white/10 border border-slate-200 dark:border-slate-800/80 text-xs font-mono text-slate-600 dark:text-slate-400 hover:text-accent hover:border-slate-300 dark:hover:border-slate-700 disabled:opacity-30 transition cursor-pointer shadow-xs"
            >
              {tag}
            </button>
          ))}
        </div>
      </div>

      {/* 4. 核心开关 */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 glass-section p-2.5 rounded-lg">
        <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none">
          <input
            type="checkbox"
            checked={pipeline.embed_local_nodes}
            onChange={(e) => patch({ embed_local_nodes: e.target.checked })}
            className="accent-accent w-3.5 h-3.5 rounded-sm"
          />
          <span>并入自建节点</span>
        </label>

        <label
          title="自动过滤官网、到期、公告群等占位节点"
          className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none"
        >
          <input
            type="checkbox"
            checked={pipeline.filter_expired}
            onChange={(e) => patch({ filter_expired: e.target.checked })}
            className="accent-accent w-3.5 h-3.5 rounded-sm"
          />
          <span>剔除过期引流</span>
        </label>

        <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none">
          <input
            type="checkbox"
            checked={pipeline.keep_original_name}
            onChange={(e) => patch({ keep_original_name: e.target.checked })}
            className="accent-accent w-3.5 h-3.5 rounded-sm"
          />
          <span>保留节点原名</span>
        </label>

        <label
          title="自动剔除离线、关键字段缺失或无效凭据节点"
          className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none"
        >
          <input
            type="checkbox"
            checked={pipeline.filter_invalid}
            onChange={(e) => patch({ filter_invalid: e.target.checked })}
            className="accent-accent w-3.5 h-3.5 rounded-sm"
          />
          <span>过滤无效节点</span>
        </label>
      </div>

      {/* 5. 高级控制 */}
      <div className="glass-section rounded-lg overflow-hidden">
        <button
          type="button"
          onClick={() => setShowAdvanced(!showAdvanced)}
          className="w-full flex items-center justify-between px-3 py-2 bg-transparent hover:bg-white/40 dark:hover:bg-white/[0.04] text-slate-700 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 text-xs transition cursor-pointer"
        >
          <div className="flex items-center gap-1.5 font-medium">
            <Sliders size={13} className="text-slate-500" />
            <span>高级控制</span>
          </div>
          {showAdvanced ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
        </button>

        {showAdvanced && (
          <div className="p-3 border-t border-slate-200/70 dark:border-white/10 grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
            <div>
              <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                节点数量上限 <span className="text-slate-500 font-normal">(0 为不截断)</span>
              </label>
              <input
                type="number"
                min={0}
                value={pipeline.max_nodes ?? 0}
                onChange={(e) => patch({ max_nodes: Math.max(0, Number(e.target.value) || 0) })}
                className="w-full glass-input rounded-sm px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-accent tabular-nums"
              />
            </div>
            <div>
              <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                附加前置代理 (dialer-proxy)
              </label>
              <input
                type="text"
                value={pipeline.dialer_proxy || ''}
                onChange={(e) => patch({ dialer_proxy: e.target.value })}
                placeholder="例如：香港前置中转"
                className="w-full glass-input rounded-sm px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-200 font-mono outline-none focus:border-accent"
              />
            </div>
          </div>
        )}
      </div>
    </div>
  );
};
