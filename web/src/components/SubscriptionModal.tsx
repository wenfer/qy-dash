import React, { useCallback, useEffect, useState, useMemo } from 'react';
import {
  AlertCircle,
  ArrowDownUp,
  Check,
  Download,
  Filter,
  Layers,
  Loader2,
  Plus,
  RefreshCw,
  Server,
  Share2,
  Trash2,
  Upload,
  X,
  Zap,
} from 'lucide-react';
import {
  createSubOutput,
  deleteSubProfile,
  deleteSubRule,
  getSubOutputs,
  getSubProfiles,
  getSubRules,
  getSubSources,
  previewSubOutput,
  previewSubSource,
  updateSubOutput,
} from '../utils/api';
import type {
  ConversionRule,
  SubOutputPreview,
  SubProfile,
  SubscriptionOutput,
  SubscriptionSource,
  SubSourcePreview,
  ServerWithStats,
} from '../types';
import { SubSourceCard } from './SubSourceCard';
import { SubSourceForm } from './SubSourceForm';
import { SubRuleForm } from './SubRuleForm';
import { SubOutputCard } from './SubOutputCard';
import { SubProfileForm } from './SubProfileForm';
import { SubPreviewModal } from './SubPreviewModal';
import { SubImportExportModal } from './SubImportExportModal';

interface SubscriptionModalProps {
  isOpen: boolean;
  onClose: () => void;
  servers?: ServerWithStats[];
}

type Tab = 'sources' | 'rules' | 'profiles' | 'outputs';

const FORMAT_OPTIONS = [
  { value: 'v2ray', label: 'v2ray (Base64) — v2rayN / Shadowrocket / Nekoray' },
  { value: 'clash_meta', label: 'Clash.Meta (Mihomo) — 支持 REALITY / Hysteria2' },
  { value: 'clash', label: 'Clash 经典版 — 不支持 REALITY 节点' },
  { value: 'singbox', label: 'sing-box' },
  { value: 'shoes', label: 'Shoes (Rust 内核)' },
];

export const SubscriptionModal: React.FC<SubscriptionModalProps> = ({ isOpen, onClose, servers }) => {
  const [activeTab, setActiveTab] = useState<Tab>('sources');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const [sources, setSources] = useState<SubscriptionSource[]>([]);
  const [rules, setRules] = useState<ConversionRule[]>([]);
  const [outputs, setOutputs] = useState<SubscriptionOutput[]>([]);
  const [profiles, setProfiles] = useState<SubProfile[]>([]);

  const [sourceFormOpen, setSourceFormOpen] = useState(false);
  const [editingSource, setEditingSource] = useState<SubscriptionSource | null>(null);

  const [ruleFormOpen, setRuleFormOpen] = useState(false);
  const [editingRule, setEditingRule] = useState<ConversionRule | null>(null);
  const [deletingRuleId, setDeletingRuleId] = useState<string | null>(null);

  const [outputFormOpen, setOutputFormOpen] = useState(false);
  const [editingOutput, setEditingOutput] = useState<SubscriptionOutput | null>(null);

  const [profileFormOpen, setProfileFormOpen] = useState(false);
  const [editingProfile, setEditingProfile] = useState<SubProfile | null>(null);
  const [deletingProfileId, setDeletingProfileId] = useState<string | null>(null);

  const [previewState, setPreviewState] = useState<{
    title: string;
    loading: boolean;
    source?: SubSourcePreview | null;
    output?: SubOutputPreview | null;
  } | null>(null);

  const [importExportOpen, setImportExportOpen] = useState(false);
  const [importExportTab, setImportExportTab] = useState<'import' | 'export'>('import');
  const [exportScope, setExportScope] = useState<'all' | 'rules' | 'profiles'>('all');
  const [exportedId, setExportedId] = useState<string | null>(null);

  const handleExportSingleRule = async (rule: ConversionRule) => {
    try {
      const cleanRule = { ...rule };
      delete (cleanRule as any).id;
      delete (cleanRule as any).created_at;
      delete (cleanRule as any).updated_at;
      await navigator.clipboard.writeText(JSON.stringify(cleanRule, null, 2));
      setExportedId(rule.id);
      setTimeout(() => setExportedId(null), 2000);
    } catch {
      // fallback
    }
  };

  const handleExportSingleProfile = async (profile: SubProfile) => {
    try {
      const cleanProf = { ...profile };
      delete (cleanProf as any).id;
      delete (cleanProf as any).created_at;
      delete (cleanProf as any).updated_at;
      await navigator.clipboard.writeText(JSON.stringify(cleanProf, null, 2));
      setExportedId(profile.id);
      setTimeout(() => setExportedId(null), 2000);
    } catch {
      // fallback
    }
  };

  const loadData = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const [s, r, o, p] = await Promise.all([
        getSubSources(),
        getSubRules(),
        getSubOutputs(),
        getSubProfiles(),
      ]);
      // 三层防护：接口可能返回 null（后端空列表序列化问题），
      // 也可能返回 undefined（异常响应）。任一为 null 时后续遍历会崩，
      // 且崩在渲染阶段——整个弹窗白屏，连错误提示都看不到。
      setSources(Array.isArray(s) ? s : []);
      setRules(Array.isArray(r) ? r : []);
      setOutputs(Array.isArray(o) ? o : []);
      setProfiles(Array.isArray(p) ? p : []);
    } catch (e) {
      setError(e instanceof Error ? e.message : '加载订阅配置失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (isOpen) {
      setActiveTab('sources');
      loadData();
    } else {
      // 关闭时清理子表单状态
      setSourceFormOpen(false);
      setEditingSource(null);
      setRuleFormOpen(false);
      setEditingRule(null);
      setOutputFormOpen(false);
      setEditingOutput(null);
      setProfileFormOpen(false);
      setEditingProfile(null);
      setPreviewState(null);
      setError('');
    }
  }, [isOpen, loadData]);

  if (!isOpen) return null;

  const handleSourcePreview = async (source: SubscriptionSource) => {
    setPreviewState({ title: `预览订阅源 · ${source.name}`, loading: true, source: null });
    try {
      const result = await previewSubSource(source.id);
      setPreviewState({ title: `预览订阅源 · ${source.name}`, loading: false, source: result });
    } catch (e) {
      setPreviewState({
        title: `预览订阅源 · ${source.name}`,
        loading: false,
        source: {
          ok: false,
          format_detected: '',
          node_count: 0,
          elapsed_ms: 0,
          protocol_breakdown: {},
          samples: [],
          error: e instanceof Error ? e.message : '预览失败',
        },
      });
    }
  };

  const handleRuleDelete = async (rule: ConversionRule) => {
    if (!window.confirm(`确定删除转换规则「${rule.name}」？引用它的输出订阅将不再套用该规则。`))
      return;
    setDeletingRuleId(rule.id);
    setError('');
    try {
      await deleteSubRule(rule.id);
      await loadData();
    } catch (e) {
      setError(e instanceof Error ? e.message : '删除规则失败');
    } finally {
      setDeletingRuleId(null);
    }
  };

  const handleOutputPreview = async (output: SubscriptionOutput) => {
    setPreviewState({ title: `预览输出订阅 · ${output.name}`, loading: true, output: null });
    try {
      const result = await previewSubOutput(output.id);
      setPreviewState({ title: `预览输出订阅 · ${output.name}`, loading: false, output: result });
    } catch (e) {
      setPreviewState({
        title: `预览输出订阅 · ${output.name}`,
        loading: false,
        output: {
          ok: false,
          format: output.format,
          node_count: 0,
          elapsed_ms: 0,
          protocol_breakdown: {},
          nodes: [],
          error: e instanceof Error ? e.message : '预览失败',
        },
      });
    }
  };

  return (
    <>
      <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 dark:bg-slate-950/80 animate-in fade-in duration-150">
        <div className="bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl max-w-3xl w-full max-h-[92vh] flex flex-col overflow-hidden shadow-xl">
          {/* 头部 */}
          <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/90">
            <div className="flex items-center space-x-3">
              <Share2 size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
              <div>
                <h3 className="font-semibold text-slate-900 dark:text-slate-100 text-sm">订阅转换</h3>
              </div>
            </div>
            <div className="flex items-center gap-1.5">
              <button
                onClick={() => {
                  setImportExportTab('import');
                  setImportExportOpen(true);
                }}
                title="导入与导出规则"
                className="px-2.5 py-1.5 rounded-lg text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition flex items-center gap-1.5 text-xs cursor-pointer"
              >
                <ArrowDownUp size={14} />
                <span className="hidden sm:inline font-medium">导入/导出</span>
              </button>
              <button
                onClick={loadData}
                title="刷新列表"
                className="p-1.5 rounded-lg text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
              >
                <RefreshCw size={16} className={loading ? 'animate-spin' : ''} />
              </button>
              <button
                onClick={onClose}
                className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
              >
                <X size={18} />
              </button>
            </div>
          </div>

          {/* Tab 栏 */}
          <div className="flex border-b border-slate-200 dark:border-slate-800 bg-slate-100/70 dark:bg-slate-950/40 px-6 pt-2">
            <button
              onClick={() => setActiveTab('sources')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'sources'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Server size={13} />
              <span>订阅源 ({sources.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('rules')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'rules'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Filter size={13} />
              <span>转换规则 ({rules.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('profiles')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'profiles'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Layers size={13} />
              <span>分流规则 ({profiles.length})</span>
            </button>
            <button
              onClick={() => setActiveTab('outputs')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'outputs'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Share2 size={13} />
              <span>输出订阅 ({outputs.length})</span>
            </button>
          </div>

          {/* 主体 */}
          <div className="p-6 overflow-y-auto space-y-3 flex-1 bg-slate-50 dark:bg-slate-950/30">
            {error && (
              <div className="flex items-start gap-1.5 text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-500/10 border border-rose-200 dark:border-rose-500/20 rounded-lg px-3 py-2">
                <AlertCircle size={13} className="mt-0.5 shrink-0 text-rose-500 dark:text-rose-400" />
                <span>{error}</span>
              </div>
            )}

            {loading &&
            sources.length === 0 &&
            outputs.length === 0 &&
            rules.length === 0 &&
            profiles.length === 0 && (
              <div className="flex items-center justify-center gap-2 py-10 text-slate-500 dark:text-slate-400 text-xs">
                <Loader2 size={16} className="animate-spin text-sky-500" />
                加载中...
              </div>
            )}

            {/* --- 订阅源 --- */}
            {activeTab === 'sources' && (
              <>
                {sources.length === 0 && !loading && (
                  <div className="text-center py-10 space-y-3">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有订阅源。添加机场订阅链接后，可在「转换规则」中勾选「并入本系统自建节点」，
                      让自建节点一起进入输出订阅。
                    </p>
                  </div>
                )}
                {sources.map((source) => (
                  <SubSourceCard
                    key={source.id}
                    source={source}
                    onEdit={(s) => {
                      setEditingSource(s);
                      setSourceFormOpen(true);
                    }}
                    onChanged={loadData}
                    onPreview={handleSourcePreview}
                  />
                ))}
              </>
            )}

            {/* --- 转换规则 --- */}
            {activeTab === 'rules' && (
              <>
                {rules.length === 0 && !loading && (
                  <div className="text-center py-10">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有转换规则。不配置规则时只做合并与前缀剔除。
                    </p>
                  </div>
                )}
                {rules.map((rule) => (
                  <div
                    key={rule.id}
                    className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-4 flex items-start justify-between gap-3 shadow-sm"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
                          {rule.name}
                        </span>
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                          {rule.dedup_by}
                        </span>
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 font-medium shrink-0">
                          顺序 {rule.sort_order}
                        </span>
                        {rule.embed_local_nodes && (
                          <span className="text-[10px] px-1.5 py-0.5 rounded bg-sky-50 dark:bg-sky-500/10 border border-sky-200 dark:border-sky-500/30 text-sky-700 dark:text-sky-300 font-medium shrink-0">
                            含自建
                          </span>
                        )}
                      </div>
                      {rule.description && (
                        <p className="text-[11px] text-slate-600 dark:text-slate-400 mt-1">{rule.description}</p>
                      )}
                      <div className="flex flex-wrap gap-1.5 mt-2 text-[10px] text-slate-600 dark:text-slate-400">
                        {rule.protocols && <span>协议: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.protocols}</span></span>}
                        {rule.include_keywords && (
                          <span>包含: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.include_keywords}</span></span>
                        )}
                        {rule.exclude_keywords && (
                          <span>排除: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.exclude_keywords}</span></span>
                        )}
                        {rule.rename_template && (
                          <span>模板: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.rename_template}</span></span>
                        )}
                        {rule.max_nodes > 0 && (
                          <span>上限: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.max_nodes}</span></span>
                        )}
                      </div>
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        onClick={() => handleExportSingleRule(rule)}
                        title="复制该规则 JSON"
                        className="text-[11px] px-2 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer flex items-center gap-1 font-medium"
                      >
                        {exportedId === rule.id ? <Check size={11} className="text-emerald-500 dark:text-emerald-400" /> : <Download size={11} />}
                        <span>{exportedId === rule.id ? '已复制' : '导出'}</span>
                      </button>
                      <button
                        onClick={() => {
                          setEditingRule(rule);
                          setRuleFormOpen(true);
                        }}
                        className="text-[11px] px-2.5 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer font-medium"
                      >
                        编辑
                      </button>
                      <button
                        onClick={() => handleRuleDelete(rule)}
                        disabled={deletingRuleId === rule.id}
                        title="删除规则"
                        className="p-1.5 rounded-md text-slate-400 hover:text-rose-500 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
                      >
                        {deletingRuleId === rule.id ? (
                          <Loader2 size={13} className="animate-spin" />
                        ) : (
                          <Trash2 size={13} />
                        )}
                      </button>
                    </div>
                  </div>
                ))}
              </>
            )}

            {/* --- 分流规则 --- */}
            {activeTab === 'profiles' && (
              <>
                {profiles.length === 0 && !loading && (
                  <div className="text-center py-10 space-y-2">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有分流规则。不配置时使用内置默认规则：一个手动主组 + 一个自动测速组 +
                      一条 MATCH 兜底规则。
                    </p>
                    <p className="text-[11px] text-slate-500 dark:text-slate-500">
                      需要自定义策略组（如「香港专线」「广告拦截」）或路由分流时再新建。
                    </p>
                  </div>
                )}
                {profiles.map((profile) => (
                  <div
                    key={profile.id}
                    className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-4 flex items-start justify-between gap-3 shadow-sm"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
                          {profile.name}
                        </span>
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                          {profile.groups?.length || 0} 组
                        </span>
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                          {profile.rules?.length || 0} 规则
                        </span>
                        {profile.rule_providers?.length > 0 && (
                          <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 font-medium shrink-0">
                            {profile.rule_providers.length} 规则集
                          </span>
                        )}
                      </div>
                      {profile.description && (
                        <p className="text-[11px] text-slate-600 dark:text-slate-400 mt-1">{profile.description}</p>
                      )}
                      {profile.groups && profile.groups.length > 0 && (
                        <div className="flex flex-wrap gap-1.5 mt-2 text-[10px]">
                          {profile.groups.slice(0, 6).map((g, i) => (
                            <span
                              key={i}
                              className="inline-flex items-center gap-1 font-mono text-slate-800 dark:text-slate-200 font-medium bg-slate-100 dark:bg-slate-800/70 px-1.5 py-0.5 rounded border border-slate-200 dark:border-slate-700 text-[10px] shadow-xs"
                            >
                              <span>{g.name}</span>
                              <span className="text-sky-600 dark:text-sky-400 font-semibold text-[9px]">
                                ({g.type})
                              </span>
                            </span>
                          ))}
                          {profile.groups.length > 6 && (
                            <span className="text-slate-500 dark:text-slate-400 font-medium text-[10px] self-center">
                              +{profile.groups.length - 6}
                            </span>
                          )}
                        </div>
                      )}
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        onClick={() => handleExportSingleProfile(profile)}
                        title="复制该分流规则 JSON"
                        className="text-[11px] px-2 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer flex items-center gap-1 font-medium"
                      >
                        {exportedId === profile.id ? <Check size={11} className="text-emerald-500 dark:text-emerald-400" /> : <Download size={11} />}
                        <span>{exportedId === profile.id ? '已复制' : '导出'}</span>
                      </button>
                      <button
                        onClick={() => {
                          setEditingProfile(profile);
                          setProfileFormOpen(true);
                        }}
                        className="text-[11px] px-2.5 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer font-medium"
                      >
                        编辑
                      </button>
                      <button
                        onClick={async () => {
                          if (
                            !window.confirm(
                              `确定删除分流规则「${profile.name}」？引用它的输出订阅将改回内置默认规则。`
                            )
                          )
                            return;
                          setDeletingProfileId(profile.id);
                          setError('');
                          try {
                            await deleteSubProfile(profile.id);
                            await loadData();
                          } catch (e) {
                            setError(e instanceof Error ? e.message : '删除分流规则失败');
                          } finally {
                            setDeletingProfileId(null);
                          }
                        }}
                        disabled={deletingProfileId === profile.id}
                        title="删除分流规则"
                        className="p-1.5 rounded-md text-slate-400 hover:text-rose-500 hover:bg-slate-100 dark:hover:bg-slate-800 transition disabled:opacity-50 cursor-pointer"
                      >
                        {deletingProfileId === profile.id ? (
                          <Loader2 size={13} className="animate-spin" />
                        ) : (
                          <Trash2 size={13} />
                        )}
                      </button>
                    </div>
                  </div>
                ))}
              </>
            )}

            {/* --- 输出订阅 --- */}
            {activeTab === 'outputs' && (
              <>
                {outputs.length === 0 && !loading && (
                  <div className="text-center py-10">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有输出订阅。选择源与规则后即可生成一条订阅链接。
                    </p>
                  </div>
                )}
                {outputs.map((output) => (
                  <SubOutputCard
                    key={output.id}
                    output={output}
                    profiles={profiles}
                    onEdit={(o) => {
                      setEditingOutput(o);
                      setOutputFormOpen(true);
                    }}
                    onChanged={loadData}
                    onPreview={handleOutputPreview}
                  />
                ))}
              </>
            )}
          </div>

          {/* 底部操作栏 */}
          <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/90 flex items-center justify-between">
            <p className="text-[11px] text-slate-600 dark:text-slate-400">
              订阅链接含凭据，请勿公开分享；发现泄漏可重置 Token
            </p>
            <div className="flex items-center gap-2">
              <button
                onClick={onClose}
                className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-sm"
              >
                关闭
              </button>
              {activeTab === 'sources' && (
                <button
                  onClick={() => {
                    setEditingSource(null);
                    setSourceFormOpen(true);
                  }}
                  className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                >
                  <Plus size={12} />
                  <span>添加订阅源</span>
                </button>
              )}
              {activeTab === 'rules' && (
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => {
                      setImportExportTab('import');
                      setImportExportOpen(true);
                    }}
                    className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                  >
                    <Upload size={12} />
                    <span>导入规则</span>
                  </button>
                  <button
                    onClick={() => {
                      setEditingRule(null);
                      setRuleFormOpen(true);
                    }}
                    className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                  >
                    <Plus size={12} />
                    <span>新增规则</span>
                  </button>
                </div>
              )}
              {activeTab === 'profiles' && (
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => {
                      setImportExportTab('import');
                      setImportExportOpen(true);
                    }}
                    className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                  >
                    <Upload size={12} />
                    <span>导入规则</span>
                  </button>
                  <button
                    onClick={() => {
                      setEditingProfile(null);
                      setProfileFormOpen(true);
                    }}
                    className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                  >
                    <Plus size={12} />
                    <span>新建分流规则</span>
                  </button>
                </div>
              )}
              {activeTab === 'outputs' && (
                <button
                  onClick={() => {
                    setEditingOutput(null);
                    setOutputFormOpen(true);
                  }}
                  className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
                >
                  <Plus size={12} />
                  <span>新建订阅</span>
                </button>
              )}
            </div>
          </div>
        </div>
      </div>

      {/* 子表单与预览 */}
      {sourceFormOpen && (
        <SubSourceForm
          source={editingSource}
          onClose={() => setSourceFormOpen(false)}
          onSaved={() => {
            setSourceFormOpen(false);
            loadData();
          }}
        />
      )}

      {ruleFormOpen && (
        <SubRuleForm
          rule={editingRule}
          onClose={() => setRuleFormOpen(false)}
          onSaved={() => {
            setRuleFormOpen(false);
            loadData();
          }}
        />
      )}

      {outputFormOpen && (
        <SubOutputForm
          output={editingOutput}
          sources={sources}
          rules={rules}
          profiles={profiles}
          servers={servers}
          onClose={() => setOutputFormOpen(false)}
          onSaved={() => {
            setOutputFormOpen(false);
            loadData();
          }}
        />
      )}

      {profileFormOpen && (
        <SubProfileForm
          profile={editingProfile}
          servers={servers}
          onClose={() => setProfileFormOpen(false)}
          onSaved={(closeModal = true) => {
            if (closeModal) {
              setProfileFormOpen(false);
            }
            loadData();
          }}
        />
      )}

      {previewState && (
        <SubPreviewModal
          isOpen
          title={previewState.title}
          sourcePreview={previewState.source}
          outputPreview={previewState.output}
          loading={previewState.loading}
          onClose={() => setPreviewState(null)}
        />
      )}

      {importExportOpen && (
        <SubImportExportModal
          isOpen
          onClose={() => setImportExportOpen(false)}
          onImportSuccess={() => loadData()}
          rules={rules}
          profiles={profiles}
          initialTab={importExportTab}
          initialExportScope={exportScope}
        />
      )}
    </>
  );
};

/* ============================================================
 * 输出订阅表单（内联在主 Modal 中，避免多层嵌套弹窗）
 * ============================================================ */

interface SubOutputFormProps {
  output: SubscriptionOutput | null;
  sources: SubscriptionSource[];
  rules: ConversionRule[];
  profiles: SubProfile[];
  servers?: ServerWithStats[];
  onClose: () => void;
  onSaved: () => void;
}

const SubOutputForm: React.FC<SubOutputFormProps> = ({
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
  const [cacheTtl, setCacheTtl] = useState(output?.cache_ttl_sec ?? 300);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const selfBuiltNodes = useMemo(() => {
    return (servers || []).filter((s) => s.node && s.node.share_link);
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

  return (
    <div className="fixed inset-0 z-[60] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl max-w-lg w-full max-h-[90vh] flex flex-col overflow-hidden shadow-xl">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/80">
          <div>
            <h3 className="font-semibold text-slate-900 dark:text-white text-sm">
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
            <p className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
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
                className={`inline-flex items-center space-x-1 text-[10px] font-medium px-2 py-0.5 rounded ${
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
            <p className="text-[11px] text-slate-600 dark:text-slate-400 leading-relaxed">
              {selfBuiltNodes.length > 0
                ? '自建节点由 QY-Xray 统一纳管。只要下方勾选了带有「含自建」的转换规则，所有自建节点就会自动进入该订阅及对应策略组中。'
                : '当前系统暂未部署或运行 Xray 节点。'}
            </p>
          </div>

          <div>
            <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">引用外部机场源</label>
            {sources.length === 0 ? (
              <div className="p-2.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/30 text-[11px] text-slate-600 dark:text-slate-400">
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
                      className="accent-sky-500 w-3.5 h-3.5 cursor-pointer rounded"
                    />
                    <span className="truncate">{s.name}</span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 shrink-0">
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
              <p className="text-[11px] text-amber-600 dark:text-amber-400">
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
                      className="accent-sky-500 w-3.5 h-3.5 cursor-pointer rounded"
                    />
                    <span className="truncate">{r.name}</span>
                    <span className="text-[10px] text-slate-500 dark:text-slate-400 shrink-0">顺序 {r.sort_order}</span>
                    {r.embed_local_nodes && (
                      <span className="text-[10px] text-sky-600 dark:text-sky-400 font-medium shrink-0">含自建</span>
                    )}
                  </label>
                ))}
              </div>
            )}
            <p className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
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
                  <span className="block text-[10px] text-slate-500 dark:text-slate-400">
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
                    <span className="block text-[10px] text-slate-500 dark:text-slate-400">
                      {p.groups?.length || 0} 组 · {p.rules?.length || 0} 规则
                      {p.rule_providers?.length ? ` · ${p.rule_providers.length} 规则集` : ''}
                    </span>
                  </span>
                </label>
              ))}
            </div>
            {profiles.length === 0 && (
              <p className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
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
            <p className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">用于消除机场在节点名前拼接的广告位</p>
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
            <p className="text-[10px] text-slate-500 dark:text-slate-400 mt-1">
              缓存用于承接客户端高频拉取，0 表示按服务端默认 300 秒
            </p>
          </div>

          {error && (
            <div className="text-xs text-rose-700 dark:text-rose-400 bg-rose-50 dark:bg-rose-500/10 border border-rose-200 dark:border-rose-500/20 rounded-lg px-3 py-2">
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
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
          >
            {saving && <Loader2 size={12} className="animate-spin" />}
            <span>{saving ? '保存中...' : '保存'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};