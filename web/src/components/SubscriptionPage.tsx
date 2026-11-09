import React, { useCallback, useEffect, useState } from 'react';
import {
  AlertCircle,
  ArrowDownUp,
  Filter,
  Layers,
  Loader2,
  Plus,
  Radio,
  RefreshCw,
  Server,
  Share2,
} from 'lucide-react';
import {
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

  const [outputFormOpen, setOutputFormOpen] = useState(false);
  const [editingOutput, setEditingOutput] = useState<SubscriptionOutput | null>(null);

  const [previewState, setPreviewState] = useState<{
    title: string;
    loading: boolean;
    source?: SubSourcePreview | null;
    output?: SubOutputPreview | null;
  } | null>(null);

  const [importExportOpen, setImportExportOpen] = useState(false);
  const [importExportTab, setImportExportTab] = useState<'import' | 'export'>('import');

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
      {/* 顶部 Tab 导航与快捷操作栏 */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-1.5 sm:px-3 sm:py-2 shadow-xs flex flex-wrap items-center justify-between gap-2.5">
        {/* 左侧：Tab 标签选择 */}
        <div className="flex items-center space-x-1 overflow-x-auto">
          <button
            onClick={() => handleTabSwitch('nodes')}
            className={`px-3 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'nodes'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Radio size={13} />
            <span>节点管理</span>
            {nodeTotalCount > 0 && (
              <span
                className={`px-1.5 py-0.2 rounded-sm text-2xs tabular-nums font-normal ${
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
            className={`px-3 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'sources'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Server size={13} />
            <span>订阅源</span>
            <span
              className={`px-1.5 py-0.2 rounded-sm text-2xs tabular-nums font-normal ${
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
            className={`px-3 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'rules'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Filter size={13} />
            <span>转换规则</span>
            <span
              className={`px-1.5 py-0.2 rounded-sm text-2xs font-normal ${
                activeTab === 'rules'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              全局
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('profiles')}
            className={`px-3 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'profiles'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Layers size={13} />
            <span>分流规则</span>
            <span
              className={`px-1.5 py-0.2 rounded-sm text-2xs font-normal ${
                activeTab === 'profiles'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              全局
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('outputs')}
            className={`px-3 py-1.5 rounded-md text-xs font-semibold transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'outputs'
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200/80 dark:border-sky-800/80 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800/60'
            }`}
          >
            <Share2 size={13} />
            <span>输出订阅</span>
            <span
              className={`px-1.5 py-0.2 rounded-sm text-2xs tabular-nums font-normal ${
                activeTab === 'outputs'
                  ? 'bg-sky-200/60 dark:bg-sky-900/60 text-sky-800 dark:text-sky-200'
                  : 'bg-slate-100 dark:bg-slate-800 text-slate-500 dark:text-slate-400'
              }`}
            >
              {outputs.length}
            </span>
          </button>
        </div>

        {/* 右侧：操作按钮（导入导出、新建与刷新） */}
        <div className="flex items-center gap-1.5 shrink-0 ml-auto">
          {activeTab === 'sources' && (
            <button
              onClick={() => {
                setEditingSource(null);
                setSourceFormOpen(true);
              }}
              className="px-2.5 py-1.5 rounded-md text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1 cursor-pointer shadow-xs"
            >
              <Plus size={13} />
              <span>添加订阅源</span>
            </button>
          )}

          {activeTab === 'outputs' && (
            <button
              onClick={() => {
                setEditingOutput(null);
                setOutputFormOpen(true);
              }}
              className="px-2.5 py-1.5 rounded-md text-xs font-semibold text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1 cursor-pointer shadow-xs"
            >
              <Plus size={13} />
              <span>新建输出订阅</span>
            </button>
          )}

          <button
            onClick={() => {
              setImportExportTab('import');
              setImportExportOpen(true);
            }}
            title="导入与导出规则配置"
            className="px-2.5 py-1.5 rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 text-xs font-medium transition flex items-center gap-1.5 cursor-pointer shadow-xs"
          >
            <ArrowDownUp size={13} />
            <span>导入 / 导出</span>
          </button>

          <button
            onClick={handleGlobalRefresh}
            title="刷新全部订阅配置与节点"
            className="p-1.5 rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 transition cursor-pointer shadow-xs"
          >
            <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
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

            {/* 3. 全局转换规则 */}
            {activeTab === 'rules' && (
              <div className="flex items-start gap-4 w-full">
                <div className="flex-1 min-w-0">
                  <SubRuleForm
                    key={rules[0]?.id || 'global-sub-rule'}
                    rule={rules[0] || null}
                    isEmbedded
                    onSaved={() => loadData()}
                  />
                </div>
                {/* 右侧：转换处理流水线说明卡片 */}
                <div className="w-72 shrink-0 hidden lg:flex flex-col bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-3 shadow-xs sticky top-3 text-xs space-y-2.5">
                  <div className="flex items-center space-x-1.5 font-semibold text-slate-900 dark:text-slate-100 pb-2 border-b border-slate-100 dark:border-slate-800">
                    <Filter size={14} className="text-sky-500" />
                    <span>转换流水线说明</span>
                  </div>
                  <p className="text-2xs text-slate-500 dark:text-slate-400">
                    外部节点拉取后将按以下标准流水线依次执行清洗、去重与重命名：
                  </p>
                  <div className="space-y-1.5 text-2xs text-slate-700 dark:text-slate-300">
                    <div className="flex items-center gap-1.5 p-1.5 rounded bg-slate-50 dark:bg-slate-950/60 border border-slate-100 dark:border-slate-800">
                      <span className="font-semibold text-sky-600 dark:text-sky-400 tabular-nums">1.</span>
                      <span>协议限定筛选（白名单）</span>
                    </div>
                    <div className="flex items-center gap-1.5 p-1.5 rounded bg-slate-50 dark:bg-slate-950/60 border border-slate-100 dark:border-slate-800">
                      <span className="font-semibold text-sky-600 dark:text-sky-400 tabular-nums">2.</span>
                      <span>排除关键词（占位/引流清理）</span>
                    </div>
                    <div className="flex items-center gap-1.5 p-1.5 rounded bg-slate-50 dark:bg-slate-950/60 border border-slate-100 dark:border-slate-800">
                      <span className="font-semibold text-sky-600 dark:text-sky-400 tabular-nums">3.</span>
                      <span>去重策略（完整链接/主机端口）</span>
                    </div>
                    <div className="flex items-center gap-1.5 p-1.5 rounded bg-slate-50 dark:bg-slate-950/60 border border-slate-100 dark:border-slate-800">
                      <span className="font-semibold text-sky-600 dark:text-sky-400 tabular-nums">4.</span>
                      <span>排序策略（按地区/名称排序）</span>
                    </div>
                    <div className="flex items-center gap-1.5 p-1.5 rounded bg-slate-50 dark:bg-slate-950/60 border border-slate-100 dark:border-slate-800">
                      <span className="font-semibold text-sky-600 dark:text-sky-400 tabular-nums">5.</span>
                      <span>重命名模板（标准化节点名）</span>
                    </div>
                    <div className="flex items-center gap-1.5 p-1.5 rounded bg-slate-50 dark:bg-slate-950/60 border border-slate-100 dark:border-slate-800">
                      <span className="font-semibold text-sky-600 dark:text-sky-400 tabular-nums">6.</span>
                      <span>并入自建 VPS 节点</span>
                    </div>
                  </div>
                </div>
              </div>
            )}

            {/* 4. 全局分流规则 */}
            {activeTab === 'profiles' && (
              <SubProfileForm
                key={profiles[0]?.id || 'global-sub-profile'}
                profile={profiles[0] || null}
                servers={servers}
                isEmbedded
                onSaved={() => loadData()}
              />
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
        <span>* 订阅链接包含鉴权 Token，请妥善保管；如泄露可重置 Token。</span>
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
