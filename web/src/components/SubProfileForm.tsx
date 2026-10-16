import React, { useState } from 'react';
import { AlertCircle, Loader2, Plus, Save, Trash2, X } from 'lucide-react';
import {
  createSubProfile,
  updateSubProfile,
  validateSubProfile,
} from '../utils/api';
import type { ProxyGroupDef, RuleProviderDef, SubProfile, SubProxyGroupType } from '../types';

/* ============================================================
 * 分流规则表单：策略组构建器 + 路由分流 + 规则集
 *
 * 设计取舍：
 *   - 策略组用**逐组编辑**而不是一个大 JSON 文本框：组有七八个字段，
 *     手写 JSON 既容易错又没法做字段级提示。
 *   - 校验按钮走 /validate 试算接口（不入库），让用户在保存前就看到
 *     「规则目标不存在」这类会让客户端拒绝整份配置的问题。
 *   - 保存成功后的 warnings 必须展示：那是「配置能存但效果可能不符预期」
 *     的提示（如定义了组但没有规则），用户此刻最需要看到。
 * ============================================================ */

interface SubProfileFormProps {
  profile: SubProfile | null;
  onClose: () => void;
  onSaved: (closeModal?: boolean) => void;
}

const GROUP_TYPE_OPTIONS: { value: SubProxyGroupType; label: string }[] = [
  { value: 'select', label: 'select — 手动选择' },
  { value: 'url-test', label: 'url-test — 自动测速选最快' },
  { value: 'fallback', label: 'fallback — 按序故障转移' },
  { value: 'load-balance', label: 'load-balance — 负载均衡' },
];

const LATENCY_TYPES: SubProxyGroupType[] = ['url-test', 'fallback', 'load-balance'];

const PROTOCOL_OPTIONS = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2', 'tuic'];
const REGION_OPTIONS = ['HK', 'MO', 'TW', 'JP', 'SG', 'KR', 'US', 'GB', 'DE', 'FR', 'CA', 'AU'];

const emptyGroup = (): ProxyGroupDef => ({
  name: '',
  type: 'select',
  includes: [],
  protocols: [],
  regions: [],
});

const emptyProvider = (): RuleProviderDef => ({
  name: '',
  type: 'http',
  behavior: 'classical',
  format: 'yaml',
  url: '',
  lazy: true,
});

export const SubProfileForm: React.FC<SubProfileFormProps> = ({ profile, onClose, onSaved }) => {
  const isEdit = !!profile;
  const [name, setName] = useState(profile?.name || '');
  const [description, setDescription] = useState(profile?.description || '');
  const [groups, setGroups] = useState<ProxyGroupDef[]>(
    profile?.groups?.length ? profile.groups : [emptyGroup()]
  );
  const [providers, setProviders] = useState<RuleProviderDef[]>(profile?.rule_providers || []);

  const [saving, setSaving] = useState(false);
  const [validating, setValidating] = useState(false);
  const [error, setError] = useState('');
  const [warnings, setWarnings] = useState<string[]>([]);
  const [savedWithWarnings, setSavedWithWarnings] = useState(false);

  // ---- 策略组编辑 ----

  const patchGroup = (index: number, patch: Partial<ProxyGroupDef>) => {
    setGroups((prev) => prev.map((g, i) => (i === index ? { ...g, ...patch } : g)));
  };

  const addGroup = () => setGroups((prev) => [...prev, emptyGroup()]);

  const removeGroup = (index: number) => {
    setGroups((prev) => prev.filter((_, i) => i !== index));
  };

  const moveGroup = (index: number, dir: -1 | 1) => {
    setGroups((prev) => {
      const next = [...prev];
      const target = index + dir;
      if (target < 0 || target >= next.length) return prev;
      [next[index], next[target]] = [next[target], next[index]];
      return next;
    });
  };

  // ---- 规则编辑 ----

  const [rulesText, setRulesText] = useState((profile?.rules || []).join('\n'));
  const parsedRules = rulesText
    .split('\n')
    .map((r) => r.trim())
    .filter(Boolean);

  // ---- 规则集编辑 ----

  const patchProvider = (index: number, patch: Partial<RuleProviderDef>) => {
    setProviders((prev) => prev.map((p, i) => (i === index ? { ...p, ...patch } : p)));
  };

  // ---- 提交 ----

  const buildPayload = () => ({
    name: name.trim(),
    description: description.trim(),
    groups: groups.map((g) => ({
      ...g,
      name: g.name.trim(),
      includes: (g.includes || []).map((s) => s.trim()).filter(Boolean),
      protocols: (g.protocols || []).filter(Boolean),
      regions: (g.regions || []).filter(Boolean),
    })),
    rules: parsedRules,
    rule_providers: providers.map((p) => ({ ...p, name: p.name.trim() })),
  });

  const handleValidate = async () => {
    setValidating(true);
    setError('');
    setSavedWithWarnings(false);
    try {
      const res = await validateSubProfile(buildPayload());
      setWarnings(res.warnings);
      if (res.error) {
        setError(res.error);
      } else {
        setError('');
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '校验失败');
    } finally {
      setValidating(false);
    }
  };

  const handleSubmit = async () => {
    if (!name.trim()) {
      setError('请填写方案名称');
      return;
    }
    setSaving(true);
    setError('');
    setSavedWithWarnings(false);
    try {
      const res = isEdit && profile
        ? await updateSubProfile(profile.id, buildPayload())
        : await createSubProfile(buildPayload());
      // 保存成功也可能带告警（如「定义了组但没有规则」）——此时不该静默关闭，应展示告警供用户确认
      if (res.warnings && res.warnings.length > 0) {
        setWarnings(res.warnings);
        setSavedWithWarnings(true);
        onSaved(false); // 刷新上层数据，但保持当前弹窗打开
        return;
      }
      onSaved(true);
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 z-[60] bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-3xl w-full max-h-[92vh] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-800">
          <div>
            <h3 className="font-semibold text-slate-100 text-sm">
              {isEdit ? '编辑分流规则' : '新建分流规则'}
            </h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              定义策略组与路由规则，决定订阅在客户端中的节点分组与流量分流
            </p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-5 overflow-y-auto flex-1">
          <div>
            <label className="block text-xs text-slate-400 mb-1.5">方案名称 *</label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="例如：香港优先 + 广告拦截"
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
            />
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1.5">备注</label>
            <input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="可选"
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-sm text-slate-200 outline-none focus:border-sky-500 transition"
            />
          </div>

          {/* ---- 策略组构建器 ---- */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="text-xs font-medium text-slate-300">
                策略组（{groups.length}）
              </div>
              <button
                onClick={addGroup}
                className="text-[11px] px-2.5 py-1 rounded-md text-sky-400 hover:bg-sky-500/10 transition flex items-center gap-1 cursor-pointer"
              >
                <Plus size={12} />
                添加组
              </button>
            </div>

            {groups.length === 0 && (
              <p className="text-[11px] text-amber-400/90">
                没有定义任何策略组。空方案会退回内置默认方案（一个手动主组 + 一个自动测速组）。
              </p>
            )}

            {groups.map((g, i) => (
              <div
                key={i}
                className="bg-slate-950/40 border border-slate-800 rounded-lg p-4 space-y-3"
              >
                <div className="flex items-center justify-between">
                  <span className="text-[10px] text-slate-500">组 {i + 1}</span>
                  <div className="flex items-center gap-1">
                    <button
                      onClick={() => moveGroup(i, -1)}
                      disabled={i === 0}
                      title="上移（顺序决定客户端里的默认选中项）"
                      className="text-[10px] px-1.5 py-0.5 rounded text-slate-400 hover:text-slate-200 hover:bg-slate-800 disabled:opacity-30 cursor-pointer"
                    >
                      ↑
                    </button>
                    <button
                      onClick={() => moveGroup(i, 1)}
                      disabled={i === groups.length - 1}
                      title="下移"
                      className="text-[10px] px-1.5 py-0.5 rounded text-slate-400 hover:text-slate-200 hover:bg-slate-800 disabled:opacity-30 cursor-pointer"
                    >
                      ↓
                    </button>
                    <button
                      onClick={() => removeGroup(i)}
                      title="删除该组"
                      className="p-1 rounded text-slate-400 hover:text-rose-400 hover:bg-slate-800 transition cursor-pointer"
                    >
                      <Trash2 size={12} />
                    </button>
                  </div>
                </div>

                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">组名 *</label>
                    <input
                      value={g.name}
                      onChange={(e) => patchGroup(i, { name: e.target.value })}
                      placeholder="节点选择"
                      className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">类型</label>
                    <select
                      value={g.type}
                      onChange={(e) => patchGroup(i, { type: e.target.value as SubProxyGroupType })}
                      className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition"
                    >
                      {GROUP_TYPE_OPTIONS.map((opt) => (
                        <option key={opt.value} value={opt.value}>
                          {opt.label}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                <div>
                  <label className="block text-[11px] text-slate-400 mb-1">
                    显式成员
                    <span className="text-slate-500 ml-1">其它组名或 DIRECT / REJECT，排在筛选出的节点之前</span>
                  </label>
                  <input
                    value={(g.includes || []).join(', ')}
                    onChange={(e) =>
                      patchGroup(i, {
                        includes: e.target.value.split(',').map((s) => s.trim()).filter(Boolean),
                      })
                    }
                    placeholder="自动选择, DIRECT"
                    className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition"
                  />
                </div>

                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">纳入正则</label>
                    <input
                      value={g.filter || ''}
                      onChange={(e) => patchGroup(i, { filter: e.target.value })}
                      placeholder="香港|HK"
                      className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">排除正则</label>
                    <input
                      value={g.exclude || ''}
                      onChange={(e) => patchGroup(i, { exclude: e.target.value })}
                      placeholder="剩余|到期"
                      className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition"
                    />
                  </div>
                </div>

                <div>
                  <label className="block text-[11px] text-slate-400 mb-1">
                    协议 / 地区白名单
                    <span className="text-slate-500 ml-1">都不填表示选中全部节点</span>
                  </label>
                  <div className="flex flex-wrap gap-1.5">
                    {PROTOCOL_OPTIONS.map((p) => {
                      const on = (g.protocols || []).includes(p);
                      return (
                        <button
                          key={p}
                          onClick={() =>
                            patchGroup(i, {
                              protocols: on
                                ? (g.protocols || []).filter((x) => x !== p)
                                : [...(g.protocols || []), p],
                            })
                          }
                          className={`text-[10px] px-2 py-0.5 rounded border transition cursor-pointer ${
                            on
                              ? 'bg-sky-500/15 border-sky-500/40 text-sky-300'
                              : 'bg-slate-950 border-slate-800 text-slate-500 hover:text-slate-300'
                          }`}
                        >
                          {p}
                        </button>
                      );
                    })}
                  </div>
                  <div className="flex flex-wrap gap-1.5 mt-1.5">
                    {REGION_OPTIONS.map((r) => {
                      const on = (g.regions || []).includes(r);
                      return (
                        <button
                          key={r}
                          onClick={() =>
                            patchGroup(i, {
                              regions: on
                                ? (g.regions || []).filter((x) => x !== r)
                                : [...(g.regions || []), r],
                            })
                          }
                          className={`text-[10px] px-2 py-0.5 rounded border transition cursor-pointer ${
                            on
                              ? 'bg-sky-500/15 border-sky-500/40 text-sky-300'
                              : 'bg-slate-950 border-slate-800 text-slate-500 hover:text-slate-300'
                          }`}
                        >
                          {r}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {LATENCY_TYPES.includes(g.type) && (
                  <div className="grid grid-cols-3 gap-3">
                    <div className="col-span-1">
                      <label className="block text-[11px] text-slate-400 mb-1">测速地址</label>
                      <input
                        value={g.url || ''}
                        onChange={(e) => patchGroup(i, { url: e.target.value })}
                        placeholder="留空用默认"
                        className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition"
                      />
                    </div>
                    <div>
                      <label className="block text-[11px] text-slate-400 mb-1">间隔(秒)</label>
                      <input
                        type="number"
                        min={0}
                        value={g.interval ?? 300}
                        onChange={(e) => patchGroup(i, { interval: Math.max(0, Number(e.target.value) || 0) })}
                        className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition tabular-nums"
                      />
                    </div>
                    <div>
                      <label className="block text-[11px] text-slate-400 mb-1">容差(ms)</label>
                      <input
                        type="number"
                        min={0}
                        value={g.tolerance ?? 50}
                        onChange={(e) => patchGroup(i, { tolerance: Math.max(0, Number(e.target.value) || 0) })}
                        className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition tabular-nums"
                      />
                    </div>
                  </div>
                )}
              </div>
            ))}
          </div>

          {/* ---- 分流规则 ---- */}
          <div>
            <label className="block text-xs text-slate-400 mb-1.5">
              分流规则
              <span className="text-slate-500 ml-1">每行一条，自上而下首次命中即生效</span>
            </label>
            <textarea
              value={rulesText}
              onChange={(e) => setRulesText(e.target.value)}
              rows={6}
              spellCheck={false}
              placeholder={'DOMAIN-SUFFIX,google.com,节点选择\nGEOIP,CN,DIRECT\nMATCH,节点选择'}
              className="w-full bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition resize-y leading-relaxed"
            />
            <p className="text-[10px] text-slate-500 mt-1">
              格式 <span className="font-mono">类型,载荷,目标组</span>；MATCH 是兜底规则，只能有载荷为空的
              <span className="font-mono"> 类型,目标 </span>两段。目标必须是上面定义的组或 DIRECT / REJECT。
            </p>
          </div>

          {/* ---- 规则集 ---- */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="text-xs font-medium text-slate-300">
                规则集（{providers.length}）
                <span className="text-slate-500 font-normal ml-1">供 RULE-SET 规则引用</span>
              </div>
              <button
                onClick={() => setProviders((prev) => [...prev, emptyProvider()])}
                className="text-[11px] px-2.5 py-1 rounded-md text-sky-400 hover:bg-sky-500/10 transition flex items-center gap-1 cursor-pointer"
              >
                <Plus size={12} />
                添加规则集
              </button>
            </div>

            {providers.map((p, i) => (
              <div key={i} className="bg-slate-950/40 border border-slate-800 rounded-lg p-3 space-y-2">
                <div className="flex items-center gap-2">
                  <input
                    value={p.name}
                    onChange={(e) => patchProvider(i, { name: e.target.value })}
                    placeholder="规则集名（RULE-SET 引用它）"
                    className="flex-1 bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition"
                  />
                  <button
                    onClick={() => setProviders((prev) => prev.filter((_, j) => j !== i))}
                    title="删除"
                    className="p-1 rounded text-slate-400 hover:text-rose-400 hover:bg-slate-800 transition cursor-pointer"
                  >
                    <Trash2 size={12} />
                  </button>
                </div>
                <div className="grid grid-cols-3 gap-2">
                  <select
                    value={p.behavior || 'classical'}
                    onChange={(e) => patchProvider(i, { behavior: e.target.value as RuleProviderDef['behavior'] })}
                    className="bg-slate-950 border border-slate-800 rounded-lg px-2 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition"
                  >
                    <option value="classical">classical</option>
                    <option value="domain">domain</option>
                    <option value="ipcidr">ipcidr</option>
                  </select>
                  <select
                    value={p.format || 'yaml'}
                    onChange={(e) => patchProvider(i, { format: e.target.value as RuleProviderDef['format'] })}
                    className="bg-slate-950 border border-slate-800 rounded-lg px-2 py-1.5 text-xs text-slate-200 outline-none focus:border-sky-500 transition"
                  >
                    <option value="yaml">yaml</option>
                    <option value="text">text</option>
                    <option value="mrs">mrs</option>
                  </select>
                  <label className="flex items-center gap-1.5 text-[11px] text-slate-400 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={p.lazy ?? true}
                      onChange={(e) => patchProvider(i, { lazy: e.target.checked })}
                      className="accent-sky-500 w-3.5 h-3.5 cursor-pointer"
                    />
                    lazy
                  </label>
                </div>
                <input
                  value={p.url || ''}
                  onChange={(e) => patchProvider(i, { url: e.target.value })}
                  placeholder="https://example.com/ruleset.yaml"
                  className="w-full bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5 text-xs font-mono text-slate-200 outline-none focus:border-sky-500 transition"
                />
              </div>
            ))}
            {providers.length > 0 && (
              <p className="text-[10px] text-slate-500">
                lazy 保持开启：关闭后客户端启动时会同步拉取，URL 不可达且本地无缓存时整个客户端起不来。
              </p>
            )}
          </div>

          {/* ---- 校验结果 / 保存提示 ---- */}
          {savedWithWarnings && (
            <div className="text-xs text-amber-300 bg-slate-950 border border-slate-800 rounded-lg px-3 py-2">
              方案已保存，但检测到以下提示（请确认是否符合预期）：
            </div>
          )}

          {warnings.length > 0 && (
            <div className="space-y-1">
              <div className="text-[11px] text-slate-400">提示（{warnings.length}）</div>
              <div className="max-h-32 overflow-y-auto space-y-1 rounded-lg border border-slate-800 bg-slate-950 px-3 py-2">
                {warnings.map((w, i) => (
                  <div key={i} className="text-[11px] text-amber-300/90 break-all">
                    • {w}
                  </div>
                ))}
              </div>
            </div>
          )}

          {error && (
            <div className="text-xs text-rose-300 bg-slate-950 border border-slate-800 rounded-lg px-3 py-2 flex items-center gap-2">
              <AlertCircle size={14} className="text-rose-400 shrink-0" />
              <span>{error}</span>
            </div>
          )}
        </div>

        <div className="px-6 py-3.5 border-t border-slate-800 flex items-center justify-between">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-300 hover:text-white bg-slate-800 hover:bg-slate-700 transition cursor-pointer"
          >
            {savedWithWarnings ? '关闭' : '取消'}
          </button>
          <div className="flex items-center gap-2">
            <button
              onClick={handleValidate}
              disabled={validating || saving}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-300 hover:text-white bg-slate-800 hover:bg-slate-700 disabled:opacity-50 transition flex items-center gap-1.5 cursor-pointer"
            >
              {validating ? <Loader2 size={12} className="animate-spin" /> : null}
              <span>校验</span>
            </button>
            <button
              onClick={handleSubmit}
              disabled={saving || validating}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer"
            >
              {saving ? <Loader2 size={12} className="animate-spin" /> : <Save size={12} />}
              <span>{saving ? '保存中...' : '保存'}</span>
            </button>
            {savedWithWarnings && (
              <button
                onClick={onClose}
                className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 transition cursor-pointer"
              >
                已保存，关闭
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
