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

interface SubscriptionPageProps {
  servers?: ServerWithStats[];
  initialTab?: SubTab;
  onTabChange?: (tab: SubTab) => void;
}

export type SubTab = 'nodes' | 'sources' | 'rules' | 'profiles' | 'outputs';

export const SubscriptionPage: React.FC<SubscriptionPageProps> = ({
  servers,
  initialTab = 'nodes',
  onTabChange,
}) => {
  const [activeTab, setActiveTab] = useState<SubTab>(initialTab);
  const [nodeTotalCount, setNodeTotalCount] = useState<number>(0);
  const [selectedSourceFilter, setSelectedSourceFilter] = useState<string>('all');
  const [nodesRefreshTrigger, setNodesRefreshTrigger] = useState<number>(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const [sources, setSources] = useState<SubscriptionSource[]>([]);
  const [rules, setRules] = useState<ConversionRule[]>([]);
  const [outputs, setOutputs] = useState<SubscriptionOutput[]>([]);
  const [profiles, setProfiles] = useState<SubProfile[]>([]);

  // 同步外部 initialTab 变更（如浏览器前进/后退）
  useEffect(() => {
    if (initialTab && initialTab !== activeTab) {
      setActiveTab(initialTab);
    }
  }, [initialTab]);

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

  const handleTabSwitch = (tab: SubTab) => {
    setActiveTab(tab);
    if (onTabChange) {
      onTabChange(tab);
    }
  };

  const handleGlobalRefresh = () => {
    loadData();
    setNodesRefreshTrigger((prev) => prev + 1);
  };

  const handleViewSourceNodes = (sourceId: string) => {
    setSelectedSourceFilter(sourceId);
    handleTabSwitch('nodes');
  };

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
    loadData();
  }, [loadData]);

  const handleRuleDelete = async (rule: ConversionRule) => {
    if (!window.confirm(`确定删除规则「${rule.name}」？此操作不可逆。`)) return;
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
    <div className="space-y-3.5 animate-in fade-in duration-150">
      {/* 顶部标题与操作卡片 */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-4 sm:p-5 shadow-xs">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
          <div className="flex items-center space-x-3">
            <div className="p-2.5 rounded-lg bg-sky-50 dark:bg-sky-950/60 border border-sky-200/60 dark:border-sky-800/60 text-sky-600 dark:text-sky-400 shrink-0">
              <Share2 size={22} />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-xl font-bold text-slate-900 dark:text-white tracking-tight">
                  订阅转换与节点管理
                </h2>
                <span className="text-2xs font-semibold px-2 py-0.5 rounded-full bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80">
                  SubConverter v2
                </span>
              </div>
              <p className="text-xs text-slate-600 dark:text-slate-400 mt-1">
                汇聚多源机场与自建主机，自定义路由分流与策略组，生成 Clash / Sing-box / V2Ray 客户端订阅
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 shrink-0">
            <button
              onClick={() => {
                setImportExportTab('import');
                setImportExportOpen(true);
              }}
              title="导入与导出规则配置"
              className="px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 text-xs font-semibold transition flex items-center gap-1.5 cursor-pointer shadow-xs"
            >
              <ArrowDownUp size={13} />
              <span>导入 / 导出</span>
            </button>
            <button
              onClick={handleGlobalRefresh}
              title="刷新全部订阅配置与节点"
              className="p-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 transition cursor-pointer shadow-xs"
            >
              <RefreshCw size={15} className={loading ? 'animate-spin' : ''} />
            </button>

            {/* 根据当前 Tab 显示快捷新建按纽 */}
            {activeTab === 'sources' && (
              <button
                onClick={() => {
                  setEditingSource(null);
                  setSourceFormOpen(true);
                }}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                <Plus size={13} />
                <span>添加订阅源</span>
              </button>
            )}

            {activeTab === 'rules' && (
              <button
                onClick={() => {
                  setEditingRule(null);
                  setRuleFormOpen(true);
                }}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                <Plus size={13} />
                <span>新增转换规则</span>
              </button>
            )}

            {activeTab === 'profiles' && (
              <button
                onClick={() => {
                  setEditingProfile(null);
                  setProfileFormOpen(true);
                }}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                <Plus size={13} />
                <span>新建分流规则</span>
              </button>
            )}

            {activeTab === 'outputs' && (
              <button
                onClick={() => {
                  setEditingOutput(null);
                  setOutputFormOpen(true);
                }}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                <Plus size={13} />
                <span>新建输出订阅</span>
              </button>
            )}
          </div>
        </div>

        {/* Tab 导航栏 */}
        <div className="flex items-center space-x-1 mt-4 pt-3 border-t border-slate-100 dark:border-slate-800 overflow-x-auto">
          <button
            onClick={() => handleTabSwitch('nodes')}
            className={`px-3.5 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'nodes'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Radio size={13} />
            <span>节点管理</span>
            {nodeTotalCount > 0 && (
              <span
                className={`px-1.5 py-0.2 rounded-full text-2xs tabular-nums font-normal ${
                  activeTab === 'nodes'
                    ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                    : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
                }`}
              >
                {nodeTotalCount}
              </span>
            )}
          </button>

          <button
            onClick={() => handleTabSwitch('sources')}
            className={`px-3.5 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'sources'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Server size={13} />
            <span>订阅源</span>
            <span
              className={`px-1.5 py-0.2 rounded-full text-2xs tabular-nums font-normal ${
                activeTab === 'sources'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              {sources.length}
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('rules')}
            className={`px-3.5 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'rules'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Filter size={13} />
            <span>转换规则</span>
            <span
              className={`px-1.5 py-0.2 rounded-full text-2xs tabular-nums font-normal ${
                activeTab === 'rules'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              {rules.length}
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('profiles')}
            className={`px-3.5 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'profiles'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Layers size={13} />
            <span>分流规则</span>
            <span
              className={`px-1.5 py-0.2 rounded-full text-2xs tabular-nums font-normal ${
                activeTab === 'profiles'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              {profiles.length}
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('outputs')}
            className={`px-3.5 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'outputs'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Share2 size={13} />
            <span>输出订阅</span>
            <span
              className={`px-1.5 py-0.2 rounded-full text-2xs tabular-nums font-normal ${
                activeTab === 'outputs'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              {outputs.length}
            </span>
          </button>
        </div>
      </div>

      {/* 错误提示 */}
      {error && (
        <div className="flex items-start gap-2 text-xs text-rose-600 dark:text-rose-400 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-3 font-medium">
          <AlertCircle size={14} className="mt-0.5 shrink-0 text-rose-500" />
          <span>{error}</span>
        </div>
      )}

      {/* 主体内容 */}
      <div>
        {loading &&
        sources.length === 0 &&
        outputs.length === 0 &&
        rules.length === 0 &&
        profiles.length === 0 ? (
          <div className="flex items-center justify-center gap-2 py-20 text-slate-500 dark:text-slate-400 text-xs bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg">
            <Loader2 size={18} className="animate-spin text-sky-500" />
            <span>加载订阅数据中...</span>
          </div>
        ) : (
          <>
            {/* 1. 全部节点管理 */}
            {activeTab === 'nodes' && (
              <SubNodesManager
                initialSourceFilter={selectedSourceFilter}
                refreshTrigger={nodesRefreshTrigger}
                onNodesLoaded={setNodeTotalCount}
              />
            )}

            {/* 2. 订阅源列表 */}
            {activeTab === 'sources' && (
              <div className="space-y-3">
                {sources.length === 0 && !loading && (
                  <div className="text-center py-16 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg space-y-3">
                    <p className="text-xs text-slate-600 dark:text-slate-400 max-w-md mx-auto">
                      还没有订阅源。添加机场订阅链接后，可在「转换规则」中勾选「并入本系统自建节点」，
                      让自建节点一起进入输出订阅。
                    </p>
                    <button
                      onClick={() => {
                        setEditingSource(null);
                        setSourceFormOpen(true);
                      }}
                      className="px-4 py-2 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition inline-flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    >
                      <Plus size={13} />
                      <span>立即添加订阅源</span>
                    </button>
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
                    onViewNodes={handleViewSourceNodes}
                  />
                ))}
              </div>
            )}

            {/* 3. 转换规则列表 */}
            {activeTab === 'rules' && (
              <div className="space-y-3">
                {rules.length === 0 && !loading && (
                  <div className="text-center py-16 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg space-y-3">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有转换规则。不配置规则时只做合并与前缀剔除。
                    </p>
                    <button
                      onClick={() => {
                        setEditingRule(null);
                        setRuleFormOpen(true);
                      }}
                      className="px-4 py-2 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition inline-flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    >
                      <Plus size={13} />
                      <span>新建转换规则</span>
                    </button>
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
                          <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300 font-medium shrink-0">
                            含自建
                          </span>
                        )}
                        {rule.filter_emoji && (
                          <span className="text-2xs px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 font-medium shrink-0">
                            过滤Emoji
                          </span>
                        )}
                      </div>
                      {rule.description && (
                        <p className="text-xs text-slate-600 dark:text-slate-400 mt-1">{rule.description}</p>
                      )}
                      <div className="flex flex-wrap gap-1.5 mt-2 text-2xs text-slate-600 dark:text-slate-400">
                        {rule.protocols && (
                          <span>
                            协议: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.protocols}</span>
                          </span>
                        )}
                        {rule.include_keywords && (
                          <span>
                            包含: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.include_keywords}</span>
                          </span>
                        )}
                        {rule.exclude_keywords && (
                          <span>
                            排除: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.exclude_keywords}</span>
                          </span>
                        )}
                        {rule.rename_template && (
                          <span>
                            模板: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.rename_template}</span>
                          </span>
                        )}
                        {rule.max_nodes > 0 && (
                          <span>
                            上限: <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">{rule.max_nodes}</span>
                          </span>
                        )}
                      </div>
                    </div>
                    <div className="flex items-center gap-1 shrink-0">
                      <button
                        onClick={() => handleExportSingleRule(rule)}
                        title="复制该规则 JSON"
                        className="text-xs px-2 py-1 rounded-md text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer flex items-center gap-1 font-medium"
                      >
                        {exportedId === rule.id ? (
                          <Check size={11} className="text-emerald-500 dark:text-emerald-400" />
                        ) : (
                          <Download size={11} />
                        )}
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
              </div>
            )}

            {/* 4. 分流规则列表 */}
            {activeTab === 'profiles' && (
              <div className="space-y-3">
                {profiles.length === 0 && !loading && (
                  <div className="text-center py-16 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg space-y-3">
                    <p className="text-xs text-slate-600 dark:text-slate-400 max-w-md mx-auto">
                      还没有分流规则。不配置时使用内置默认规则：一个手动主组 + 一个自动测速组 +
                      一条 MATCH 兜底规则。
                    </p>
                    <p className="text-xs text-slate-500 dark:text-slate-500">
                      需要自定义策略组（如「香港专线」「广告拦截」）或路由分流时再新建。
                    </p>
                    <button
                      onClick={() => {
                        setEditingProfile(null);
                        setProfileFormOpen(true);
                      }}
                      className="px-4 py-2 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition inline-flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    >
                      <Plus size={13} />
                      <span>新建分流规则</span>
                    </button>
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
                          {profile.groups.slice(0, 8).map((g, i) => (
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
                          {profile.groups.length > 8 && (
                            <span className="text-slate-500 dark:text-slate-400 font-medium text-2xs self-center">
                              +{profile.groups.length - 8}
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
                        {exportedId === profile.id ? (
                          <Check size={11} className="text-emerald-500 dark:text-emerald-400" />
                        ) : (
                          <Download size={11} />
                        )}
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
              </div>
            )}

            {/* 5. 输出订阅列表 */}
            {activeTab === 'outputs' && (
              <div className="space-y-3">
                {outputs.length === 0 && !loading && (
                  <div className="text-center py-16 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg space-y-3">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有输出订阅。选择源与规则后即可生成一条可直接导入客户端的订阅链接。
                    </p>
                    <button
                      onClick={() => {
                        setEditingOutput(null);
                        setOutputFormOpen(true);
                      }}
                      className="px-4 py-2 rounded-lg text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition inline-flex items-center space-x-1.5 cursor-pointer shadow-xs"
                    >
                      <Plus size={13} />
                      <span>新建输出订阅</span>
                    </button>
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
              </div>
            )}
          </>
        )}
      </div>

      {/* 底部安全提示 */}
      <div className="py-2 px-1 text-2xs text-slate-500 dark:text-slate-400 flex flex-wrap items-center justify-between gap-2 border-t border-slate-200/60 dark:border-slate-800/60">
        <span>* 订阅链接包含专属访问 Token 鉴权凭据，请妥善保管；若发现泄露可随时在对应卡片中一键重置 Token。</span>
        <span className="font-mono text-slate-400 dark:text-slate-500">SubConverter v2 Engine</span>
      </div>

      {/* 模态表单与预览子弹窗（轻量挂载） */}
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
    </div>
  );
};
