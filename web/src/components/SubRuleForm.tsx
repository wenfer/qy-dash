import React, { useState } from 'react';
import { ChevronDown, ChevronRight, Code2, Loader2, Save, Sliders, X } from 'lucide-react';
import { createSubRule, updateSubRule } from '../utils/api';
import type { ConversionRule } from '../types';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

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
  onClose?: () => void;
  onSaved: () => void;
  isEmbedded?: boolean;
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

const DEDUP_OPTIONS = [
  { value: 'full_link', label: '完整链接（推荐，仅剔除完全重复项，保留同主机多节点）' },
  { value: 'host_port', label: '主机:端口（剔除同机节点，多节点共享域名/CDN时慎用）' },
  { value: 'name', label: '节点名称（剔除同名节点）' },
];

const SORT_OPTIONS = [
  { value: 'region', label: '地区分组 + 组内权重降序（推荐）' },
  { value: 'source', label: '按源顺序（保持源订阅结构）' },
  { value: 'name', label: '按名称排序' },
];

const TEMPLATE_TAGS = ['{name}', '{protocol}', '{region}', '{source}', '{index}', '{host}', '{port}'];

export const SubRuleForm: React.FC<SubRuleFormProps> = ({ rule, onClose, onSaved, isEmbedded = false }) => {
  const isEdit = !!rule;
  const [name, setName] = useState(rule?.name || (isEmbedded ? '全局节点转换规则' : ''));
  const [description, setDescription] = useState(rule?.description || (isEmbedded ? '全局节点清洗、去重、重命名与排序规则' : ''));
  const [excludeKeywords, setExcludeKeywords] = useState(rule?.exclude_keywords || '');
  const [protocols, setProtocols] = useState<string[]>(
    (rule?.protocols || '').split(',').map((p) => p.trim()).filter(Boolean)
  );
  const [filterExpired, setFilterExpired] = useState(rule?.filter_expired ?? true);
  const [filterEmoji, setFilterEmoji] = useState(rule?.filter_emoji ?? false);
  const [dedupBy, setDedupBy] = useState<ConversionRule['dedup_by']>(rule?.dedup_by || 'full_link');
  const [renameTemplate, setRenameTemplate] = useState(rule?.rename_template || '');
  const [script, setScript] = useState(rule?.script || '');
  const [keepOriginalName, setKeepOriginalName] = useState(rule?.keep_original_name ?? false);
  const [sortBy, setSortBy] = useState<ConversionRule['sort_by']>(rule?.sort_by || 'region');
  const [maxNodes, setMaxNodes] = useState(rule?.max_nodes ?? 0);
  const [sortOrder, setSortOrder] = useState(rule?.sort_order ?? 0);
  const [embedLocalNodes, setEmbedLocalNodes] = useState(rule?.embed_local_nodes ?? true);

  // 折叠状态控制
  const [showAdvanced, setShowAdvanced] = useState(maxNodes > 0 || sortOrder > 0);
  const [showScript, setShowScript] = useState(!!script.trim());

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [successToast, setSuccessToast] = useState(false);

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
        include_keywords: '',
        exclude_keywords: excludeKeywords,
        protocols: protocols.join(','),
        filter_expired: filterExpired,
        filter_invalid: true,
        filter_emoji: filterEmoji,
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
      if (isEmbedded) {
        setSuccessToast(true);
        setTimeout(() => setSuccessToast(false), 2500);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose || (() => {}));

  const formCard = (
    <div className={isEmbedded ? "bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg w-full flex flex-col overflow-hidden shadow-xs" : "bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-xl w-full max-h-[92vh] flex flex-col overflow-hidden shadow-lg"}>
      {/* 标题栏 */}
      <div className="flex items-center justify-between px-5 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/90">
        <div>
          <div className="flex items-center space-x-2">
            <h3 className="text-base font-bold text-slate-900 dark:text-slate-100">
              {isEmbedded ? '全局节点转换规则' : isEdit ? '编辑转换规则' : '新增转换规则'}
            </h3>
            {isEmbedded && (
              <span className="text-2xs font-semibold px-2 py-0.5 rounded-full bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80">
                系统全局生效
              </span>
            )}
          </div>
          {isEmbedded && (
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              自动应用于所有输出订阅（节点清洗、去重、重命名与排序，并默认并入自建节点），无需逐个输出订阅繁琐配置。
            </p>
          )}
        </div>
        {!isEmbedded && onClose && (
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        )}
      </div>

        {/* 表单内容区 */}
        <div className="p-4 sm:p-5 space-y-3.5 overflow-y-auto flex-1 text-xs">
          {/* 1. 基础信息：两列聚合 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <div>
              <label className="block text-xs text-slate-700 dark:text-slate-300 mb-1 font-semibold">名称 *</label>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如：优质节点精简"
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-700 dark:text-slate-300 mb-1 font-semibold">备注</label>
              <input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="可选描述"
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
              />
            </div>
          </div>

          {/* 2. 节点过滤：排除关键词与协议筛选 */}
          <div className="bg-slate-50/80 dark:bg-slate-950/40 border border-slate-200 dark:border-slate-800/80 rounded-lg p-3 space-y-2.5">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
                排除关键词
                <span className="text-slate-500 font-normal ml-1">(可选，命中即剔除占位/引流节点)</span>
              </label>
              <input
                value={excludeKeywords}
                onChange={(e) => setExcludeKeywords(e.target.value)}
                placeholder="留空不排除（如：官网,体验,游戏,剩余流量）"
                className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition"
              />
              <div className="flex flex-wrap items-center gap-1 pt-1 text-2xs">
                <span className="text-slate-400">快速填入:</span>
                {['过期', '官网', '剩余流量', '流量耗尽', '游戏', '体验', '重置日', '通知群'].map((kw) => (
                  <button
                    key={kw}
                    type="button"
                    onClick={() => {
                      const cur = excludeKeywords.split(/[,，]/).map((s) => s.trim()).filter(Boolean);
                      if (!cur.includes(kw)) {
                        setExcludeKeywords([...cur, kw].join(','));
                      }
                    }}
                    className="px-1.5 py-0.5 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 transition cursor-pointer"
                  >
                    + {kw}
                  </button>
                ))}
              </div>
            </div>

            {/* 协议筛选：紧凑单行 */}
            <div className="flex flex-wrap items-center gap-2 pt-1 border-t border-slate-200 dark:border-slate-800/50">
              <span className="text-2xs text-slate-600 dark:text-slate-400 font-medium shrink-0">协议限定:</span>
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
                          ? 'border-sky-500 dark:border-sky-400 bg-white dark:bg-slate-800 text-sky-600 dark:text-sky-400 font-semibold shadow-xs'
                          : 'border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                      }`}
                    >
                      {proto}
                    </button>
                  );
                })}
              </div>
              <span className="text-2xs text-slate-500 ml-auto hidden sm:inline">
                {protocols.length === 0 ? '不勾选表示包含全部协议' : `已限定 ${protocols.length} 种协议`}
              </span>
            </div>
          </div>

          {/* 3. 去重与排序策略 */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">去重策略</label>
              <select
                value={dedupBy}
                onChange={(e) => setDedupBy(e.target.value as ConversionRule['dedup_by'])}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition cursor-pointer"
              >
                {DEDUP_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">排序策略</label>
              <select
                value={sortBy}
                onChange={(e) => setSortBy(e.target.value as ConversionRule['sort_by'])}
                className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition cursor-pointer"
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
          <div className="bg-slate-50/80 dark:bg-slate-950/40 border border-slate-200 dark:border-slate-800/80 rounded-lg p-3 space-y-1.5">
            <div className="flex items-center justify-between">
              <label className="text-xs font-semibold text-slate-700 dark:text-slate-300">
                重命名模板
              </label>
              {keepOriginalName && (
                <span className="text-2xs text-amber-600 dark:text-amber-400 font-medium">已开启保留原名（模板已停用）</span>
              )}
            </div>
            <input
              value={renameTemplate}
              onChange={(e) => setRenameTemplate(e.target.value)}
              placeholder="{region} {name} | {protocol}"
              disabled={keepOriginalName}
              className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition disabled:opacity-40"
            />
            <div className="flex flex-wrap items-center gap-1 pt-0.5">
              <span className="text-2xs text-slate-500 mr-1">点击插入占位符:</span>
              {TEMPLATE_TAGS.map((tag) => (
                <button
                  key={tag}
                  type="button"
                  disabled={keepOriginalName}
                  onClick={() => insertPlaceholder(tag)}
                  className="px-1.5 py-0.5 rounded-sm bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800/80 text-2xs font-mono text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-300 hover:border-slate-300 dark:hover:border-slate-700 disabled:opacity-30 transition cursor-pointer shadow-xs"
                >
                  {tag}
                </button>
              ))}
            </div>
          </div>

          {/* 5. 核心开关聚合栏 */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 bg-slate-50/80 dark:bg-slate-950/60 p-2.5 rounded-lg border border-slate-200 dark:border-slate-800/80">
            <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={embedLocalNodes}
                onChange={(e) => setEmbedLocalNodes(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded-sm"
              />
              <span>并入自建节点</span>
            </label>

            <label
              title="自动过滤官网、到期、公告群等占位节点（保护集群等正常节点）"
              className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none"
            >
              <input
                type="checkbox"
                checked={filterExpired}
                onChange={(e) => setFilterExpired(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded-sm"
              />
              <span>剔除过期引流</span>
            </label>

            <label className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={keepOriginalName}
                onChange={(e) => setKeepOriginalName(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded-sm"
              />
              <span>保留节点原名</span>
            </label>

            <label
              title="清除节点名称中的 Emoji 表情与国旗图标"
              className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer select-none"
            >
              <input
                type="checkbox"
                checked={filterEmoji}
                onChange={(e) => setFilterEmoji(e.target.checked)}
                className="accent-sky-500 w-3.5 h-3.5 rounded-sm"
              />
              <span>过滤 Emoji 表情</span>
            </label>
          </div>

          {/* 6. 按需展开：高级设置 (节点数上限与执行顺序) */}
          <div className="border border-slate-200 dark:border-slate-800/60 rounded-lg overflow-hidden">
            <button
              type="button"
              onClick={() => setShowAdvanced(!showAdvanced)}
              className="w-full flex items-center justify-between px-3 py-2 bg-slate-50 dark:bg-slate-950/40 hover:bg-slate-100 dark:hover:bg-slate-950/70 text-slate-700 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 text-xs transition cursor-pointer"
            >
              <div className="flex items-center gap-1.5 font-medium">
                <Sliders size={13} className="text-slate-500" />
                <span>高级控制 (节点数上限与串联执行顺序)</span>
                {(maxNodes > 0 || sortOrder > 0) && (
                  <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium">
                    已设参数
                  </span>
                )}
              </div>
              {showAdvanced ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            </button>

            {showAdvanced && (
              <div className="p-3 bg-slate-50/60 dark:bg-slate-950/60 border-t border-slate-200 dark:border-slate-800/60 grid grid-cols-2 gap-3 text-xs">
                <div>
                  <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                    节点数量上限
                    <span className="text-slate-500 font-normal ml-1">(0 为不截断)</span>
                  </label>
                  <input
                    type="number"
                    min={0}
                    value={maxNodes}
                    onChange={(e) => setMaxNodes(Math.max(0, Number(e.target.value) || 0))}
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                  />
                </div>
                <div>
                  <label className="block text-2xs font-semibold text-slate-700 dark:text-slate-400 mb-1">
                    执行顺序编号
                    <span className="text-slate-500 font-normal ml-1">(多规则时按此升序串联)</span>
                  </label>
                  <input
                    type="number"
                    value={sortOrder}
                    onChange={(e) => setSortOrder(Number(e.target.value) || 0)}
                    className="w-full bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 tabular-nums"
                  />
                </div>
              </div>
            )}
          </div>

          {/* 7. 按需展开：自定义 JavaScript 脚本 */}
          <div className="border border-slate-200 dark:border-slate-800/60 rounded-lg overflow-hidden">
            <button
              type="button"
              onClick={() => setShowScript(!showScript)}
              className="w-full flex items-center justify-between px-3 py-2 bg-slate-50 dark:bg-slate-950/40 hover:bg-slate-100 dark:hover:bg-slate-950/70 text-slate-700 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 text-xs transition cursor-pointer"
            >
              <div className="flex items-center gap-1.5 font-medium">
                <Code2 size={13} className="text-slate-500" />
                <span>自定义 JavaScript 脚本 (进阶)</span>
                {script.trim() && (
                  <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-200 dark:border-slate-700 font-semibold">
                    已编写脚本
                  </span>
                )}
              </div>
              {showScript ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            </button>

            {showScript && (
              <div className="p-3 bg-slate-50/60 dark:bg-slate-950/60 border-t border-slate-200 dark:border-slate-800/60 space-y-1.5">
                <textarea
                  value={script}
                  onChange={(e) => setScript(e.target.value)}
                  rows={6}
                  spellCheck={false}
                  placeholder={`// 入参 nodes 数组，每项含 name / protocol / host / port / regionCode\nfunction convert(nodes) {\n  return nodes.filter(n => n.regionCode === 'HK');\n}`}
                  className="w-full bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-2.5 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 resize-y leading-relaxed shadow-xs"
                />
                <p className="text-2xs text-slate-600 dark:text-slate-400">
                  必须声明 <span className="font-mono text-slate-800 dark:text-slate-300">convert(nodes)</span> 函数并返回节点数组（限时 2 秒）。
                </p>
              </div>
            )}
          </div>

          {error && (
            <div className="text-xs text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 font-medium">
              {error}
            </div>
          )}
        </div>

        {/* 底部按钮栏 */}
        <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-slate-50/80 dark:bg-slate-900/90">
          <div>
            {successToast && (
              <span className="text-xs text-emerald-600 dark:text-emerald-400 font-semibold flex items-center space-x-1">
                <span>✓ 全局转换规则已保存并即刻生效</span>
              </span>
            )}
          </div>
          <div className="flex items-center space-x-2">
            {!isEmbedded && onClose && (
              <button
                type="button"
                onClick={onClose}
                className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
              >
                取消
              </button>
            )}
            <button
              type="button"
              onClick={handleSubmit}
              disabled={saving}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
            >
              {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
              <span>{saving ? '保存中...' : isEmbedded ? '保存全局转换规则' : '保存'}</span>
            </button>
          </div>
        </div>
      </div>
  );

  if (isEmbedded) {
    return formCard;
  }

  return (
    <div
      className="fixed inset-0 z-[60] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-3 sm:p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      {formCard}
    </div>
  );
};
