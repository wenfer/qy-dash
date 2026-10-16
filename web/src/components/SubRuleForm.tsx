import React, { useState } from 'react';
import { Loader2, Save, X } from 'lucide-react';
import { createSubRule, updateSubRule } from '../utils/api';
import type { ConversionRule } from '../types';

interface SubRuleFormProps {
  rule?: ConversionRule | null;
  onClose: () => void;
  onSaved: () => void;
}

const PROTOCOL_OPTIONS = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2'];

const DEDUP_OPTIONS = [
  { value: 'host_port', label: '主机:端口（推荐，消除重复分发）' },
  { value: 'full_link', label: '完整链接（最严格）' },
  { value: 'name', label: '节点名称（可能误杀）' },
];

const SORT_OPTIONS = [
  { value: 'source', label: '按源顺序（保持物流配置）' },
  { value: 'name', label: '按名称' },
  { value: 'region', label: '按地区分组' },
];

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

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const toggleProtocol = (proto: string) => {
    setProtocols((prev) =>
      prev.includes(proto) ? prev.filter((p) => p !== proto) : [...prev, proto]
    );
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
    <div className="fixed inset-0 z-[60] bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-xl w-full max-h-[90vh] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-800">
          <div>
            <h3 className="font-semibold text-slate-100 text-sm">{isEdit ? '编辑转换规则' : '新增转换规则'}</h3>
            <p className="text-[11px] text-slate-400 mt-0.5">规则可被多个输出订阅复用</p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-4 overflow-y-auto flex-1">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-xs text-slate-400 mb-1.5">名称 *</label>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如：香港专线"
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400 mb-1.5">备注</label>
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
              />
            </div>
          </div>

          {/* 过滤 */}
          <div className="space-y-3 pt-1">
            <div className="text-[11px] font-medium text-slate-300">过滤</div>

            <div>
              <label className="block text-xs text-slate-400 mb-1.5">协议白名单</label>
              <div className="flex flex-wrap gap-1.5">
                {PROTOCOL_OPTIONS.map((proto) => (
                  <button
                    key={proto}
                    onClick={() => toggleProtocol(proto)}
                    className={`px-2.5 py-1 rounded-md text-[11px] font-medium border transition cursor-pointer ${
                      protocols.includes(proto)
                        ? 'border-sky-500 bg-sky-500/10 text-sky-400'
                        : 'border-slate-800 bg-slate-950 text-slate-400 hover:border-slate-700'
                    }`}
                  >
                    {proto}
                  </button>
                ))}
              </div>
              <p className="text-[10px] text-slate-500 mt-1">不勾选表示不限协议</p>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs text-slate-400 mb-1.5">包含关键词</label>
                <input
                  value={includeKeywords}
                  onChange={(e) => setIncludeKeywords(e.target.value)}
                  placeholder="香港,日本"
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
                />
                <p className="text-[10px] text-slate-500 mt-1">逗号分隔，命中任一则保留</p>
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1.5">排除关键词</label>
                <input
                  value={excludeKeywords}
                  onChange={(e) => setExcludeKeywords(e.target.value)}
                  placeholder="过期,官网"
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
                />
                <p className="text-[10px] text-slate-500 mt-1">优先级高于包含关键词</p>
              </div>
            </div>

            <label className="flex items-center gap-2 text-xs text-slate-400 cursor-pointer">
              <input
                type="checkbox"
                checked={filterExpired}
                onChange={(e) => setFilterExpired(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 cursor-pointer"
              />
              自动剔除过期 / 引流 / 官网类占位节点
            </label>
          </div>

          {/* 去重 / 重命名 / 排序 */}
          <div className="space-y-3 pt-1 border-t border-slate-800">
            <div className="text-[11px] font-medium text-slate-300">
              去重 / 重命名 / 排序
            </div>

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-xs text-slate-400 mb-1.5">去重策略</label>
                <select
                  value={dedupBy}
                  onChange={(e) => setDedupBy(e.target.value as ConversionRule['dedup_by'])}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
                >
                  {DEDUP_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1.5">排序策略</label>
                <select
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value as ConversionRule['sort_by'])}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
                >
                  {SORT_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div>
              <label className="block text-xs text-slate-400 mb-1.5">重命名模板</label>
              <input
                value={renameTemplate}
                onChange={(e) => setRenameTemplate(e.target.value)}
                placeholder="{region} {name} | {protocol}"
                disabled={keepOriginalName}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm font-mono text-slate-200 outline-none focus:border-sky-500 transition disabled:opacity-50"
              />
              {/* 占位符名单需与后端 internal/subscriber/pipeline.go 的
                  templatePlaceholders 保持一致：后端是唯一事实来源，
                  保存期会按它拒绝无法识别的占位符 */}
              <p className="text-[10px] text-slate-500 mt-1">
                占位符：
                <span className="font-mono text-slate-400">{'{name} {protocol} {host} {port} {source} {index} {region}'}</span>
              </p>
            </div>

            <div>
              <div className="flex items-center justify-between mb-1.5">
                <label className="block text-xs text-slate-400">自定义脚本（可选）</label>
                <span className="text-[10px] text-slate-600">在内置阶段之后执行，拥有最终发言权</span>
              </div>
              <textarea
                value={script}
                onChange={(e) => setScript(e.target.value)}
                rows={8}
                spellCheck={false}
                placeholder={"// 入参 nodes 数组，每项含 name / protocol / host / port /\n// sourceName / tags[] / regionCode / params{}\n// 可用 console.log 输出调试信息（回显到预览）\nfunction convert(nodes) {\n  return nodes.filter(n => n.regionCode === 'HK');\n}"}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition resize-y leading-relaxed"
              />
              <p className="text-[10px] text-slate-500 mt-1">
                必须定义 <span className="font-mono text-slate-400">convert(nodes)</span> 并返回节点数组。
                执行限时 2 秒，超时 / 抛错 / 返回非法时本阶段被跳过并在预览中告警——不会让订阅失效。
              </p>
            </div>

            <div className="grid grid-cols-2 gap-3">
              <label className="flex items-center gap-2 text-xs text-slate-400 cursor-pointer">
                <input
                  type="checkbox"
                  checked={keepOriginalName}
                  onChange={(e) => setKeepOriginalName(e.target.checked)}
                  className="accent-sky-500 w-3.5 h-3.5 cursor-pointer"
                />
                保留原始名称
              </label>
              <div>
                <label className="block text-xs text-slate-400 mb-1.5">节点数上限</label>
                <input
                  type="number"
                  min={0}
                  value={maxNodes}
                  onChange={(e) => setMaxNodes(Math.max(0, Number(e.target.value) || 0))}
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition tabular-nums"
                />
              </div>
            </div>
            <p className="text-[10px] text-slate-500">上限为 0 表示不截断；截断后前端会显式提示数量</p>

            <div>
              <label className="block text-xs text-slate-400 mb-1.5">执行顺序</label>
              <input
                type="number"
                value={sortOrder}
                onChange={(e) => setSortOrder(Number(e.target.value) || 0)}
                className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition tabular-nums"
              />
              <p className="text-[10px] text-slate-500 mt-1">
                一个输出可挂多条规则，按本值升序串行执行（过滤 → 去重 → 重命名 → 排序 → 截断）
              </p>
            </div>

            <label className="flex items-start gap-2 text-xs text-slate-400 cursor-pointer">
              <input
                type="checkbox"
                checked={embedLocalNodes}
                onChange={(e) => setEmbedLocalNodes(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 mt-0.5 cursor-pointer"
              />
              <span>
                并入本系统自建节点
                <span className="block text-[10px] text-slate-500">
                  自建节点的纳入由规则统一控制；输出挂多条规则时，任一勾选即并入
                </span>
              </span>
            </label>
          </div>

          {error && (
            <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/20 rounded-lg px-3 py-2">
              {error}
            </div>
          )}
        </div>

        <div className="px-6 py-3.5 border-t border-slate-800 flex items-center justify-between">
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