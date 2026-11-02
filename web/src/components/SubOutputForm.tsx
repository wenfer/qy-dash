import React, { useMemo, useState } from 'react';
import { AlertCircle, Check, Loader2, X, Zap } from 'lucide-react';
import { createSubOutput, updateSubOutput } from '../utils/api';
import { FORMAT_OPTIONS } from '../constants/subPresets';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import type {
  ConversionRule,
  SubProfile,
  SubscriptionOutput,
  SubscriptionSource,
  ServerWithStats,
} from '../types';

export interface SubOutputFormProps {
  output: SubscriptionOutput | null;
  sources: SubscriptionSource[];
  rules: ConversionRule[];
  profiles: SubProfile[];
  servers?: ServerWithStats[];
  onClose: () => void;
  onSaved: () => void;
}

export const SubOutputForm: React.FC<SubOutputFormProps> = ({
  output,
  sources,
  rules,
  profiles,
  servers,
  onClose,
  onSaved,
}) => {
  const isEdit = !!output;
  const [name, setName] = useState(output?.name || '');
  const [format, setFormat] = useState<SubscriptionOutput['format']>(
    output?.format || 'clash_meta'
  );
  const [sourceIds, setSourceIds] = useState<string[]>(output?.source_ids || []);
  const [ruleIds, setRuleIds] = useState<string[]>(output?.rule_ids || []);
  const [profileId, setProfileId] = useState(output?.profile_id || '');
  const [stripPrefix, setStripPrefix] = useState(output?.strip_prefix || '');
  const [stripEmoji, setStripEmoji] = useState(output?.strip_emoji ?? false);
  const [cacheTtl, setCacheTtl] = useState(output?.cache_ttl_sec ?? 300);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const selfBuiltNodes = useMemo(() => {
    return (servers || []).flatMap((s) => {
      const pNodes = s.nodes && s.nodes.length > 0 ? s.nodes : s.node ? [s.node] : [];
      return pNodes.filter((n) => n && n.share_link);
    });
  }, [servers]);

  const hasEmbedRule = useMemo(() => {
    return rules.some((r) => ruleIds.includes(r.id) && r.embed_local_nodes);
  }, [rules, ruleIds]);

  const toggleSource = (id: string) => {
    setSourceIds((prev) => (prev.includes(id) ? prev.filter((s) => s !== id) : [...prev, id]));
  };

  const toggleRule = (id: string) => {
    setRuleIds((prev) => (prev.includes(id) ? prev.filter((r) => r !== id) : [...prev, id]));
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写订阅名称');
      return;
    }
    setSaving(true);
    setError('');
    try {
      const payload = {
        name: name.trim(),
        format,
        source_ids: sourceIds,
        rule_ids: ruleIds,
        profile_id: profileId,
        strip_prefix: stripPrefix.trim(),
        strip_emoji: stripEmoji,
        cache_ttl_sec: cacheTtl,
      };
      if (isEdit && output) {
        await updateSubOutput(output.id, payload);
      } else {
        await createSubOutput(payload);
      }
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  return (
    <div
      className="fixed inset-0 z-[60] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-lg w-full max-h-[90vh] flex flex-col overflow-hidden shadow-lg">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/80">
          <div>
            <h3 className="text-lg font-bold text-slate-900 dark:text-white">
              {isEdit ? '编辑输出订阅' : '新建输出订阅'}
            </h3>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-4 overflow-y-auto flex-1">
          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">名称 *</label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="例如：我的全量订阅"
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition shadow-xs"
            />
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">目标格式</label>
            <select
              value={format}
              onChange={(e) => setFormat(e.target.value as SubscriptionOutput['format'])}
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition shadow-xs cursor-pointer"
            >
              {FORMAT_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
            <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              这是默认格式；客户端仍可通过 /clash、/singbox、/shoes 或 ?format= 覆盖
            </p>
          </div>

          {/* 本系统自建节点并入状态卡片 */}
          <div className="p-3 rounded-lg border border-sky-200 dark:border-sky-800/80 bg-sky-50/70 dark:bg-sky-950/40 space-y-1.5 text-xs">
            <div className="flex items-center justify-between">
              <div className="flex items-center space-x-1.5 font-semibold text-sky-900 dark:text-sky-300">
                <Zap size={14} className="text-sky-600 dark:text-sky-400" />
                <span>本系统自建节点 ({selfBuiltNodes.length} 个运行就绪)</span>
              </div>
              <span
                className={`inline-flex items-center space-x-1 text-2xs font-medium px-2 py-0.5 rounded-sm ${
                  hasEmbedRule
                    ? 'bg-emerald-100 dark:bg-emerald-950/60 text-emerald-800 dark:text-emerald-300'
                    : 'bg-amber-100 dark:bg-amber-950/60 text-amber-800 dark:text-amber-300'
                }`}
              >
                {hasEmbedRule ? (
                  <>
                    <Check size={11} className="shrink-0" />
                    <span>已通过转换规则自动并入</span>
                  </>
                ) : (
                  <>
                    <AlertCircle size={11} className="shrink-0" />
                    <span>需关联含「含自建」规则</span>
                  </>
                )}
              </span>
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400 leading-relaxed">
              {selfBuiltNodes.length > 0
                ? '自建节点由 QY-Xray 统一纳管。只要下方勾选了带有「含自建」的转换规则，所有自建节点就会自动进入该订阅及对应策略组中。'
                : '当前系统暂未部署或运行 Xray 节点。'}
            </p>
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">引用外部机场源</label>
            {sources.length === 0 ? (
              <div className="p-2.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/30 text-xs text-slate-600 dark:text-slate-400">
                未配置外部机场源（若勾选了含自建规则，此输出订阅将作为纯自建 VPS 节点专线使用）。
              </div>
            ) : (
              <div className="space-y-1.5 max-h-40 overflow-y-auto bg-slate-50/60 dark:bg-slate-950/40 p-2.5 rounded-lg border border-slate-200 dark:border-slate-800/80">
                {sources.map((s) => (
                  <label
                    key={s.id}
                    className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer hover:text-slate-900 dark:hover:text-slate-100"
                  >
                    <input
                      type="checkbox"
                      checked={sourceIds.includes(s.id)}
                      onChange={() => toggleSource(s.id)}
                      className="accent-sky-500 w-3.5 h-3.5 cursor-pointer rounded-sm"
                    />
                    <span className="truncate">{s.name}</span>
                    <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">
                      {s.node_count > 0 ? `${s.node_count} 节点` : '未拉取'}
                    </span>
                  </label>
                ))}
              </div>
            )}
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
              转换规则
              <span className="text-slate-500 dark:text-slate-400 font-normal ml-1">可多选，按执行顺序串行生效</span>
            </label>
            {rules.length === 0 ? (
              <p className="text-xs text-amber-600 dark:text-amber-400">
                还没有转换规则。不挂规则时仅做合并与前缀剔除，也不会并入自建节点。
              </p>
            ) : (
              <div className="space-y-1.5 max-h-40 overflow-y-auto bg-slate-50/60 dark:bg-slate-950/40 p-2.5 rounded-lg border border-slate-200 dark:border-slate-800/80">
                {rules.map((r) => (
                  <label
                    key={r.id}
                    className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer hover:text-slate-900 dark:hover:text-slate-100"
                  >
                    <input
                      type="checkbox"
                      checked={ruleIds.includes(r.id)}
                      onChange={() => toggleRule(r.id)}
                      className="accent-sky-500 w-3.5 h-3.5 cursor-pointer rounded-sm"
                    />
                    <span className="truncate">{r.name}</span>
                    <span className="text-2xs text-slate-500 dark:text-slate-400 shrink-0">顺序 {r.sort_order}</span>
                    {r.embed_local_nodes && (
                      <span className="text-2xs text-sky-600 dark:text-sky-400 font-medium shrink-0">含自建</span>
                    )}
                  </label>
                ))}
              </div>
            )}
            <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              规则按各自「执行顺序」升序串联：过滤 → 去重 → 重命名 → 排序 → 截断
            </p>
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
              分流规则
              <span className="text-slate-500 dark:text-slate-400 font-normal ml-1">决定策略组与路由规则怎么生成</span>
            </label>
            <div className="space-y-1.5 bg-slate-50/60 dark:bg-slate-950/40 p-2.5 rounded-lg border border-slate-200 dark:border-slate-800/80">
              <label className="flex items-start gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer hover:text-slate-900 dark:hover:text-slate-100">
                <input
                  type="radio"
                  name="profile"
                  checked={profileId === ''}
                  onChange={() => setProfileId('')}
                  className="accent-sky-500 w-3.5 h-3.5 mt-0.5 cursor-pointer"
                />
                <span>
                  内置默认规则
                  <span className="block text-2xs text-slate-500 dark:text-slate-400">
                    一个手动主组 + 一个自动测速组 + 一条 MATCH 兜底
                  </span>
                </span>
              </label>
              {profiles.map((p) => (
                <label
                  key={p.id}
                  className="flex items-start gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer hover:text-slate-900 dark:hover:text-slate-100"
                >
                  <input
                    type="radio"
                    name="profile"
                    checked={profileId === p.id}
                    onChange={() => setProfileId(p.id)}
                    className="accent-sky-500 w-3.5 h-3.5 mt-0.5 cursor-pointer"
                  />
                  <span className="min-w-0">
                    <span className="truncate block font-medium">{p.name}</span>
                    <span className="block text-2xs text-slate-500 dark:text-slate-400">
                      {p.groups?.length || 0} 组 · {p.rules?.length || 0} 规则
                      {p.rule_providers?.length ? ` · ${p.rule_providers.length} 规则集` : ''}
                    </span>
                  </span>
                </label>
              ))}
            </div>
            {profiles.length === 0 && (
              <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
                可在「分流规则」页签自定义策略组与路由分流
              </p>
            )}
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">名称前缀剔除</label>
            <input
              value={stripPrefix}
              onChange={(e) => setStripPrefix(e.target.value)}
              placeholder="【精品】"
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition shadow-xs"
            />
            <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">用于消除机场在节点名前拼接的广告位</p>
          </div>

          <div className="flex items-center justify-between p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40">
            <div>
              <label htmlFor="output-strip-emoji" className="block text-xs font-semibold text-slate-700 dark:text-slate-300 cursor-pointer">
                过滤 Emoji 表情
              </label>
              <p className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5">
                自动清除节点名称中的 Emoji 表情与国旗图标
              </p>
            </div>
            <input
              id="output-strip-emoji"
              type="checkbox"
              checked={stripEmoji}
              onChange={(e) => setStripEmoji(e.target.checked)}
              className="accent-sky-500 w-4 h-4 rounded-sm cursor-pointer"
            />
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">缓存时长（秒）</label>
            <input
              type="number"
              min={0}
              value={cacheTtl}
              onChange={(e) => setCacheTtl(Math.max(0, Number(e.target.value) || 0))}
              className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 transition tabular-nums shadow-xs"
            />
            <p className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              缓存用于承接客户端高频拉取，0 表示按服务端默认 300 秒
            </p>
          </div>

          {error && (
            <div className="text-xs text-rose-600 dark:text-rose-400 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 font-medium">
              {error}
            </div>
          )}
        </div>

        <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-slate-50/80 dark:bg-slate-950/60">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            取消
          </button>
          <button
            onClick={handleSubmit}
            disabled={saving}
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
          >
            {saving && <Loader2 size={12} className="animate-spin" />}
            <span>{saving ? '保存中...' : '保存'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};
