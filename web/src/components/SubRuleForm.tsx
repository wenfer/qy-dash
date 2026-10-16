import React, { useState } from 'react';
import { ChevronDown, ChevronRight, Code2, Loader2, Save, Sliders, X } from 'lucide-react';
import { createSubRule, updateSubRule } from '../utils/api';
import type { ConversionRule } from '../types';

/* ============================================================
 * 转换规则表单：高聚合、紧凑型布局
 * 
 * 优化点：
 * 1. 名称与备注、包含与排除关键词横向两列聚合，消除垂直大面积留白。
 * 2. 核心开关（并入自建、剔除过期、保留原名）聚合为三联紧凑选项卡。
 * 3. 极少使用的「节点上限、执行顺序」与「自定义 JS 脚本」收敛为按需展开的折叠块。
 * 4. 协议筛选压缩为单行轻量标签，重命名模板提供一键点击占位符。
 * ============================================================ */

interface SubRuleFormProps {
  rule?: ConversionRule | null;
  onClose: () => void;
  onSaved: () => void;
}

const PROTOCOL_OPTIONS = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2'];

const DEDUP_OPTIONS = [
  { value: 'host_port', label: '主机:端口（推荐，消除重复分发）' },
  { value: 'full_link', label: '完整链接（最严格）' },
  { value: 'name', label: '节点名称（可能误杀同名）' },
];

const SORT_OPTIONS = [
  { value: 'source', label: '按源顺序（保持源订阅结构）' },
  { value: 'name', label: '按名称排序' },
  { value: 'region', label: '按地区分组' },
];

const TEMPLATE_TAGS = ['{name}', '{protocol}', '{region}', '{source}', '{index}', '{host}', '{port}'];

export const SubRuleForm: React.FC<SubRuleFormProps> = ({ rule, onClose, onSaved }) => {
  const isEdit = !!rule;
  const [name, setName] = useState(rule?.name || '');
  const [description, setDescription] = useState(rule?.description || '');
  const [includeKeywords, setIncludeKeywords] = useState(rule?.include_keywords || '');
  const [excludeKeywords, setExcludeKeywords] = useState(rule?.exclude_keywords || '');
  const [protocols, setProtocols] = useState<string[]>(
    (rule?.protocols || '').split(',').map((p) => p.trim()).filter(Boolean)
  );
  const [filterExpired, setFilterExpired] = useState(rule?.filter_expired ?? true);
  const [dedupBy, setDedupBy] = useState<ConversionRule['dedup_by']>(rule?.dedup_by || 'host_port');
  const [renameTemplate, setRenameTemplate] = useState(rule?.rename_template || '');
  const [script, setScript] = useState(rule?.script || '');
  const [keepOriginalName, setKeepOriginalName] = useState(rule?.keep_original_name ?? false);
  const [sortBy, setSortBy] = useState<ConversionRule['sort_by']>(rule?.sort_by || 'source');
  const [maxNodes, setMaxNodes] = useState(rule?.max_nodes ?? 0);
  const [sortOrder, setSortOrder] = useState(rule?.sort_order ?? 0);
  const [embedLocalNodes, setEmbedLocalNodes] = useState(rule?.embed_local_nodes ?? false);

  // 折叠状态控制
  const [showAdvanced, setShowAdvanced] = useState(maxNodes > 0 || sortOrder > 0);
  const [showScript, setShowScript] = useState(!!script.trim());

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const toggleProtocol = (proto: string) => {
    setProtocols((prev) =>
      prev.includes(proto) ? prev.filter((p) => p !== proto) : [...prev, proto]
    );
  };

  const insertPlaceholder = (ph: string) => {
    setRenameTemplate((prev) => (prev ? `${prev} ${ph}` : ph));
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写规则名称');
      return;
    }
    setSaving(true);
    setError('');
    try {
      const payload = {
        name: name.trim(),
        description: description.trim(),
        include_keywords: includeKeywords,
        exclude_keywords: excludeKeywords,
        protocols: protocols.join(','),
        filter_expired: filterExpired,
        dedup_by: dedupBy,
        rename_template: renameTemplate.trim(),
        script: script.trim(),
        keep_original_name: keepOriginalName,
        sort_by: sortBy,
        max_nodes: maxNodes,
        sort_order: sortOrder,
        embed_local_nodes: embedLocalNodes,
      };
      if (isEdit && rule) {
        await updateSubRule(rule.id, payload);
      } else {
        await createSubRule(payload);
      }
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 z-[60] bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-xl w-full max-h-[92vh] flex flex-col overflow-hidden shadow-2xl">
        {/* 标题栏 */}
        <div className="flex items-center justify-between px-5 py-3 border-b border-slate-800 bg-slate-900/90">
          <div>
            <h3 className="font-semibold text-slate-100 text-sm">
              {isEdit ? '编辑转换规则' : '新增转换规则'}
            </h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              节点过滤、重命名与排序规则（可复用于多个输出订阅）
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* 表单内容区 */}
        <div className="p-4 sm:p-5 space-y-3.5 overflow-y-auto flex-1 text-xs">
          {/* 1. 基础信息：两列聚合 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1 font-medium">名称 *</label>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如：优质节点精简"
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-100 outline-none focus:border-sky-500 transition"
              />
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1 font-medium">备注</label>
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="可选描述"
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-100 outline-none focus:border-sky-500 transition"
              />
            </div>
          </div>

          {/* 2. 节点过滤：关键词与协议筛选 */}
          <div className="bg-slate-950/40 border border-slate-800/80 rounded-lg p-3 space-y-2.5">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">
                  包含关键词
                  <span className="text-slate-500 ml-1">(逗号分隔，命中其一保留)</span>
                </label>
                <input
                  value={includeKeywords}
                  onChange={(e) => setIncludeKeywords(e.target.value)}
                  placeholder="香港,日本,美国"
                  className="w-full bg-slate-900 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-100 outline-none focus:border-sky-500 transition"
                />
              </div>
              <div>
                <label className="block text-[11px] text-slate-400 mb-1">
                  排除关键词
                  <span className="text-slate-500 ml-1">(优先于包含，命中即剔除)</span>
                </label>
                <input
                  value={excludeKeywords}
                  onChange={(e) => setExcludeKeywords(e.target.value)}
                  placeholder="过期,官网,剩余,流量"
                  className="w-full bg-slate-900 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-100 outline-none focus:border-sky-500 transition"
                />
              </div>
            </div>

            {/* 协议筛选：紧凑单行 */}
            <div className="flex flex-wrap items-center gap-2 pt-1 border-t border-slate-800/50">
              <span className="text-[10px] text-slate-500 shrink-0">协议限定:</span>
              <div className="flex flex-wrap gap-1">
                {PROTOCOL_OPTIONS.map((proto) => {
                  const on = protocols.includes(proto);
                  return (
                    <button
                      key={proto}
                      type="button"
                      onClick={() => toggleProtocol(proto)}
                      className={`px-2 py-0.5 rounded text-[10px] font-mono border transition cursor-pointer ${
                        on
                          ? 'border-sky-500/40 bg-sky-500/20 text-sky-300 font-medium'
                          : 'border-slate-800 bg-slate-900 text-slate-400 hover:text-slate-200'
                      }`}
                    >
                      {proto}
                    </button>
                  );
                })}
              </div>
              <span className="text-[10px] text-slate-500 ml-auto hidden sm:inline">
                {protocols.length === 0 ? '不勾选表示包含全部协议' : `已限定 ${protocols.length} 种协议`}
              </span>
            </div>
          </div>

          {/* 3. 去重与排序策略 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1 font-medium">去重策略</label>
              <select
                value={dedupBy}
                onChange={(e) => setDedupBy(e.target.value as ConversionRule['dedup_by'])}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-100 outline-none focus:border-sky-500 transition"
              >
                {DEDUP_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1 font-medium">排序策略</label>
              <select
                value={sortBy}
                onChange={(e) => setSortBy(e.target.value as ConversionRule['sort_by'])}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-100 outline-none focus:border-sky-500 transition"
              >
                {SORT_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
          </div>

          {/* 4. 重命名模板 */}
          <div className="bg-slate-950/40 border border-slate-800/80 rounded-lg p-3 space-y-1.5">
            <div className="flex items-center justify-between">
              <label className="text-[11px] text-slate-400 font-medium">
                重命名模板
              </label>
              {keepOriginalName && (
                <span className="text-[10px] text-amber-400">已开启保留原名（模板已停用）</span>
              )}
            </div>
            <input
              value={renameTemplate}
              onChange={(e) => setRenameTemplate(e.target.value)}
              placeholder="{region} {name} | {protocol}"
              disabled={keepOriginalName}
              className="w-full bg-slate-900 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-100 outline-none focus:border-sky-500 transition disabled:opacity-40"
            />
            <div className="flex flex-wrap items-center gap-1 pt-0.5">
              <span className="text-[10px] text-slate-500 mr-1">点击插入占位符:</span>
              {TEMPLATE_TAGS.map((tag) => (
                <button
                  key={tag}
                  type="button"
                  disabled={keepOriginalName}
                  onClick={() => insertPlaceholder(tag)}
                  className="px-1.5 py-0.5 rounded bg-slate-900 border border-slate-800/80 text-[10px] font-mono text-slate-400 hover:text-sky-300 hover:border-slate-700 disabled:opacity-30 transition cursor-pointer"
                >
                  {tag}
                </button>
              ))}
            </div>
          </div>

          {/* 5. 核心开关三联聚合栏 */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 bg-slate-950/60 p-2.5 rounded-lg border border-slate-800/80">
            <label className="flex items-center gap-2 text-[11px] text-slate-300 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={embedLocalNodes}
                onChange={(e) => setEmbedLocalNodes(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded"
              />
              <span>并入本系统自建节点</span>
            </label>

            <label className="flex items-center gap-2 text-[11px] text-slate-300 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={filterExpired}
                onChange={(e) => setFilterExpired(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded"
              />
              <span>剔除过期/引流节点</span>
            </label>

            <label className="flex items-center gap-2 text-[11px] text-slate-300 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={keepOriginalName}
                onChange={(e) => setKeepOriginalName(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded"
              />
              <span>保留节点原始名称</span>
            </label>
          </div>

          {/* 6. 按需展开：高级设置 (节点数上限与执行顺序) */}
          <div className="border border-slate-800/60 rounded-lg overflow-hidden">
            <button
              type="button"
              onClick={() => setShowAdvanced(!showAdvanced)}
              className="w-full flex items-center justify-between px-3 py-2 bg-slate-950/40 hover:bg-slate-950/70 text-slate-400 hover:text-slate-200 text-xs transition cursor-pointer"
            >
              <div className="flex items-center gap-1.5">
                <Sliders size={13} className="text-slate-500" />
                <span>高级控制 (节点数上限与串联执行顺序)</span>
                {(maxNodes > 0 || sortOrder > 0) && (
                  <span className="text-[10px] px-1.5 py-0.2 rounded bg-sky-500/10 text-sky-400 border border-sky-500/20">
                    已设参数
                  </span>
                )}
              </div>
              {showAdvanced ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            </button>

            {showAdvanced && (
              <div className="p-3 bg-slate-950/60 border-t border-slate-800/60 grid grid-cols-2 gap-3 text-xs">
                <div>
                  <label className="block text-[10px] text-slate-400 mb-1">
                    节点数量上限
                    <span className="text-slate-500 ml-1">(0 为不截断)</span>
                  </label>
                  <input
                    type="number"
                    min={0}
                    value={maxNodes}
                    onChange={(e) => setMaxNodes(Math.max(0, Number(e.target.value) || 0))}
                    className="w-full bg-slate-900 border border-slate-800 rounded px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                  />
                </div>
                <div>
                  <label className="block text-[10px] text-slate-400 mb-1">
                    执行顺序编号
                    <span className="text-slate-500 ml-1">(多规则时按此升序串联)</span>
                  </label>
                  <input
                    type="number"
                    value={sortOrder}
                    onChange={(e) => setSortOrder(Number(e.target.value) || 0)}
                    className="w-full bg-slate-900 border border-slate-800 rounded px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                  />
                </div>
              </div>
            )}
          </div>

          {/* 7. 按需展开：自定义 JavaScript 脚本 */}
          <div className="border border-slate-800/60 rounded-lg overflow-hidden">
            <button
              type="button"
              onClick={() => setShowScript(!showScript)}
              className="w-full flex items-center justify-between px-3 py-2 bg-slate-950/40 hover:bg-slate-950/70 text-slate-400 hover:text-slate-200 text-xs transition cursor-pointer"
            >
              <div className="flex items-center gap-1.5">
                <Code2 size={13} className="text-slate-500" />
                <span>自定义 JavaScript 脚本 (进阶)</span>
                {script.trim() && (
                  <span className="text-[10px] px-1.5 py-0.2 rounded bg-emerald-500/10 text-emerald-400 border border-emerald-500/20">
                    已编写脚本
                  </span>
                )}
              </div>
              {showScript ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            </button>

            {showScript && (
              <div className="p-3 bg-slate-950/60 border-t border-slate-800/60 space-y-1.5">
                <textarea
                  value={script}
                  onChange={(e) => setScript(e.target.value)}
                  rows={6}
                  spellCheck={false}
                  placeholder={`// 入参 nodes 数组，每项含 name / protocol / host / port / regionCode\nfunction convert(nodes) {\n  return nodes.filter(n => n.regionCode === 'HK');\n}`}
                  className="w-full bg-slate-900 border border-slate-800 rounded-lg p-2.5 text-xs font-mono text-slate-100 outline-none focus:border-sky-500 resize-y leading-relaxed"
                />
                <p className="text-[10px] text-slate-500">
                  必须声明 <span className="font-mono text-slate-300">convert(nodes)</span> 函数并返回节点数组（限时 2 秒）。
                </p>
              </div>
            )}
          </div>

          {error && (
            <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/20 rounded-lg px-3 py-2">
              {error}
            </div>
          )}
        </div>

        {/* 底部按钮栏 */}
        <div className="px-5 py-3 border-t border-slate-800 flex items-center justify-between bg-slate-900/90">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-300 hover:text-white bg-slate-800 hover:bg-slate-700 transition cursor-pointer"
          >
            取消
          </button>
          <button
            onClick={handleSubmit}
            disabled={saving}
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
          >
            {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
            <span>{saving ? '保存中...' : '保存'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};