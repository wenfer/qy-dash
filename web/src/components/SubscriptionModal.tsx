import React, { useCallback, useEffect, useState } from 'react';
import {
  AlertCircle,
  ArrowDownUp,
  Check,
  Download,
  Filter,
  Layers,
  Loader2,
  Plus,
  Radio,
  RefreshCw,
  Server,
  Share2,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import {
  deleteSubProfile,
  deleteSubRule,
  getSubOutputs,
  getSubProfiles,
  getSubRules,
  getSubSources,
  previewSubOutput,
  previewSubSource,
} from '../utils/api';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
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
import { SubOutputForm } from './SubOutputForm';
import { SubProfileForm } from './SubProfileForm';
import { SubPreviewModal } from './SubPreviewModal';
import { SubImportExportModal } from './SubImportExportModal';
import { SubNodesManager } from './SubNodesManager';

interface SubscriptionModalProps {
  isOpen: boolean;
  onClose: () => void;
  servers?: ServerWithStats[];
  initialTab?: Tab;
}

type Tab = 'nodes' | 'sources' | 'rules' | 'profiles' | 'outputs';

export const SubscriptionModal: React.FC<SubscriptionModalProps> = ({ isOpen, onClose, servers, initialTab }) => {
  const [activeTab, setActiveTab] = useState<Tab>(initialTab || 'nodes');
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
      if (initialTab) {
        setActiveTab(initialTab);
      }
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

  const backdropProps = useModalBackdrop(onClose);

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
      <div
        className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 dark:bg-slate-950/80 animate-in fade-in duration-150"
        {...backdropProps}
      >
        <div className={`bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg ${activeTab === 'nodes' ? 'max-w-5xl' : 'max-w-3xl'} w-full max-h-[92vh] flex flex-col overflow-hidden shadow-lg transition-[max-width] duration-150`}>
          {/* 头部 */}
          <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900/90">
            <div className="flex items-center space-x-3">
              <Share2 size={20} className="text-sky-500 dark:text-sky-400 shrink-0" />
              <div>
                <h3 className="text-base font-bold text-slate-900 dark:text-slate-100">订阅转换</h3>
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
              onClick={() => setActiveTab('nodes')}
              className={`px-3.5 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
                activeTab === 'nodes'
                  ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                  : 'border-transparent text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <Radio size={13} />
              <span>节点管理</span>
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
              <div className="flex items-start gap-1.5 text-xs text-rose-600 dark:text-rose-400 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 font-medium">
                <AlertCircle size={13} className="mt-0.5 shrink-0 text-rose-500" />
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

            {/* --- 全部节点管理 --- */}
            {activeTab === 'nodes' && <SubNodesManager />}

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
                    className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-4 flex items-start justify-between gap-3 shadow-xs"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
                          {rule.name}
                        </span>
                        <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                          {rule.dedup_by}
                        </span>
                        <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 font-medium shrink-0">
                          顺序 {rule.sort_order}
                        </span>
                        {rule.embed_local_nodes && (
                          <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-500/10 border border-sky-200 dark:border-sky-500/30 text-sky-700 dark:text-sky-300 font-medium shrink-0">
                            含自建
                          </span>
                        )}
                      </div>
                      {rule.description && (
                        <p className="text-xs text-slate-600 dark:text-slate-400 mt-1">{rule.description}</p>
                      )}
                      <div className="flex flex-wrap gap-1.5 mt-2 text-2xs text-slate-600 dark:text-slate-400">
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
                        className="text-xs px-2 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer flex items-center gap-1 font-medium"
                      >
                        {exportedId === rule.id ? <Check size={11} className="text-emerald-500 dark:text-emerald-400" /> : <Download size={11} />}
                        <span>{exportedId === rule.id ? '已复制' : '导出'}</span>
                      </button>
                      <button
                        onClick={() => {
                          setEditingRule(rule);
                          setRuleFormOpen(true);
                        }}
                        className="text-xs px-2.5 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer font-medium"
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
                    <p className="text-xs text-slate-500 dark:text-slate-500">
                      需要自定义策略组（如「香港专线」「广告拦截」）或路由分流时再新建。
                    </p>
                  </div>
                )}
                {profiles.map((profile) => (
                  <div
                    key={profile.id}
                    className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-4 flex items-start justify-between gap-3 shadow-xs"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
                          {profile.name}
                        </span>
                        <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                          {profile.groups?.length || 0} 组
                        </span>
                        <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                          {profile.rules?.length || 0} 规则
                        </span>
                        {profile.rule_providers?.length > 0 && (
                          <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 font-medium shrink-0">
                            {profile.rule_providers.length} 规则集
                          </span>
                        )}
                      </div>
                      {profile.description && (
                        <p className="text-xs text-slate-600 dark:text-slate-400 mt-1">{profile.description}</p>
                      )}
                      {profile.groups && profile.groups.length > 0 && (
                        <div className="flex flex-wrap gap-1.5 mt-2 text-2xs">
                          {profile.groups.slice(0, 6).map((g, i) => (
                            <span
                              key={i}
                              className="inline-flex items-center gap-1 font-mono text-slate-800 dark:text-slate-200 font-medium bg-slate-100 dark:bg-slate-800/70 px-1.5 py-0.5 rounded-sm border border-slate-200 dark:border-slate-700 text-2xs shadow-xs"
                            >
                              <span>{g.name}</span>
                              <span className="text-sky-600 dark:text-sky-400 font-semibold text-2xs">
                                ({g.type})
                              </span>
                            </span>
                          ))}
                          {profile.groups.length > 6 && (
                            <span className="text-slate-500 dark:text-slate-400 font-medium text-2xs self-center">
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
                        className="text-xs px-2 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer flex items-center gap-1 font-medium"
                      >
                        {exportedId === profile.id ? <Check size={11} className="text-emerald-500 dark:text-emerald-400" /> : <Download size={11} />}
                        <span>{exportedId === profile.id ? '已复制' : '导出'}</span>
                      </button>
                      <button
                        onClick={() => {
                          setEditingProfile(profile);
                          setProfileFormOpen(true);
                        }}
                        className="text-xs px-2.5 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer font-medium"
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
                    sources={sources}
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
            <p className="text-xs text-slate-600 dark:text-slate-400">
              订阅链接含凭据，请勿公开分享；发现泄漏可重置 Token
            </p>
            <div className="flex items-center gap-2">
              <button
                onClick={onClose}
                className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
              >
                关闭
              </button>
              {activeTab === 'sources' && (
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => setActiveTab('nodes')}
                    className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    title="切换至节点管理查看所有底层节点与延迟"
                  >
                    <Radio size={12} className="text-sky-600 dark:text-sky-400" />
                    <span>查看全部节点</span>
                  </button>
                  <button
                    onClick={() => {
                      setEditingSource(null);
                      setSourceFormOpen(true);
                    }}
                    className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                  >
                    <Plus size={12} />
                    <span>添加订阅源</span>
                  </button>
                </div>
              )}
              {activeTab === 'rules' && (
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => {
                      setImportExportTab('import');
                      setImportExportOpen(true);
                    }}
                    className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                  >
                    <Upload size={12} />
                    <span>导入规则</span>
                  </button>
                  <button
                    onClick={() => {
                      setEditingRule(null);
                      setRuleFormOpen(true);
                    }}
                    className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
                    className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
                  >
                    <Upload size={12} />
                    <span>导入规则</span>
                  </button>
                  <button
                    onClick={() => {
                      setEditingProfile(null);
                      setProfileFormOpen(true);
                    }}
                    className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
                  className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
        />
      )}
    </>
  );
};
