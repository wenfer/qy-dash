import React, { useCallback, useEffect, useState } from 'react';
import {
  AlertCircle,
  ArrowDownUp,
  Bot,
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
  getSubNodes,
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
import { SubAIAgentTab } from './sub/SubAIAgentTab';
import { PluginErrorBoundary } from '../plugins/PluginErrorBoundary';

interface SubscriptionPageProps {
  servers?: ServerWithStats[];
  initialTab?: SubTab;
  onTabChange?: (tab: SubTab) => void;
}

export type SubTab = 'outputs' | 'sources' | 'rules' | 'profiles' | 'nodes' | 'agent';

export const SubscriptionPage: React.FC<SubscriptionPageProps> = ({
  servers,
  initialTab = 'outputs',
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
      const [s, r, o, p, n] = await Promise.all([
        getSubSources(),
        getSubRules(),
        getSubOutputs(),
        getSubProfiles(),
        getSubNodes().catch(() => null),
      ]);
      setSources(Array.isArray(s) ? s : []);
      setRules(Array.isArray(r) ? r : []);
      setOutputs(Array.isArray(o) ? o : []);
      setProfiles(Array.isArray(p) ? p : []);
      if (n && typeof n.total === 'number') {
        setNodeTotalCount(n.total);
      }
      setNodesRefreshTrigger((prev) => prev + 1);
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
    <div className="space-y-3">
      {/* 顶部 Tab 导航与快捷操作栏（常驻吸顶） */}
      <div className="sticky top-0 z-20 bg-white/95 dark:bg-slate-900/95 backdrop-blur-sm border border-slate-200/90 dark:border-slate-800 rounded-lg p-2 sm:px-3 sm:py-2 flex flex-wrap items-center justify-between gap-3 shadow-xs">
        {/* 左侧：Tab 标签选择 */}
        <div className="flex items-center space-x-1 overflow-x-auto bg-slate-100 dark:bg-slate-950 p-0.5 rounded-md border border-slate-200 dark:border-slate-800">
          <button
            onClick={() => handleTabSwitch('outputs')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'outputs'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Share2 size={13} />
            <span>输出订阅</span>
            <span
              className={`px-1.5 py-0.5 rounded text-2xs tabular-nums font-mono ${
                activeTab === 'outputs'
                  ? 'text-slate-600 dark:text-slate-300'
                  : 'text-slate-400 dark:text-slate-500'
              }`}
            >
              {outputs.length}
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('sources')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'sources'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Server size={13} />
            <span>订阅源</span>
            <span
              className={`px-1.5 py-0.5 rounded text-2xs tabular-nums font-mono ${
                activeTab === 'sources'
                  ? 'text-slate-600 dark:text-slate-300'
                  : 'text-slate-400 dark:text-slate-500'
              }`}
            >
              {sources.length}
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('rules')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'rules'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Filter size={13} />
            <span>转换规则</span>
            <span
              className={`px-1.5 py-0.5 rounded text-2xs font-mono ${
                activeTab === 'rules'
                  ? 'text-slate-600 dark:text-slate-300'
                  : 'text-slate-400 dark:text-slate-500'
              }`}
            >
              全局
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('profiles')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'profiles'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Layers size={13} />
            <span>分流规则</span>
            <span
              className={`px-1.5 py-0.5 rounded text-2xs font-mono ${
                activeTab === 'profiles'
                  ? 'text-slate-600 dark:text-slate-300'
                  : 'text-slate-400 dark:text-slate-500'
              }`}
            >
              全局
            </span>
          </button>

          <button
            onClick={() => handleTabSwitch('nodes')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'nodes'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Radio size={13} />
            <span>节点管理</span>
            {nodeTotalCount > 0 && (
              <span
                className={`px-1.5 py-0.5 rounded text-2xs tabular-nums font-mono ${
                  activeTab === 'nodes'
                    ? 'text-slate-600 dark:text-slate-300'
                    : 'text-slate-400 dark:text-slate-500'
                }`}
              >
                {nodeTotalCount}
              </span>
            )}
          </button>

          <button
            onClick={() => handleTabSwitch('agent')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'agent'
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Bot size={13} className="text-sky-500" />
            <span>AI 助手</span>
            <span className="px-1.5 py-0.2 rounded text-3xs font-semibold bg-sky-100 dark:bg-sky-950/80 text-sky-600 dark:text-sky-400">
              Agent
            </span>
          </button>
        </div>

        {/* 右侧：操作按钮（导入导出、新建与刷新） */}
        <div className="flex items-center gap-2 shrink-0 ml-auto">
          {activeTab === 'sources' && (
            <button
              onClick={() => {
                setEditingSource(null);
                setSourceFormOpen(true);
              }}
              className="px-3 py-1.5 rounded-md text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
              className="px-3 py-1.5 rounded-md text-xs font-medium text-white bg-sky-600 hover:bg-sky-500 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
            className="px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 text-xs font-medium transition flex items-center gap-1.5 cursor-pointer shadow-xs"
          >
            <ArrowDownUp size={13} />
            <span>导入 / 导出</span>
          </button>

          <button
            onClick={handleGlobalRefresh}
            title="刷新全部订阅配置与节点"
            className="p-1.5 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 transition cursor-pointer shadow-xs"
          >
            <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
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
            {/* 1. 输出订阅列表 */}
            {activeTab === 'outputs' && (
              <div className="space-y-3">
                {outputs.length === 0 && !loading && (
                  <div className="text-center py-16 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg space-y-3">
                    <p className="text-xs text-slate-600 dark:text-slate-400">
                      还没有输出订阅。选择源与规则后即可生成客户端订阅链接。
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

            {/* 2. 订阅源列表 */}
            {activeTab === 'sources' && (
              <div className="space-y-2.5">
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
                    <span>处理顺序</span>
                  </div>
                  <p className="text-2xs text-slate-500 dark:text-slate-400">
                    外部节点按以下顺序处理：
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

            {/* 5. 全部节点管理 */}
            {activeTab === 'nodes' && (
              <SubNodesManager
                initialSourceFilter={selectedSourceFilter}
                refreshTrigger={nodesRefreshTrigger}
                onNodesLoaded={setNodeTotalCount}
              />
            )}

            {/* 6. 订阅转换 AI 助手 */}
            {activeTab === 'agent' && (
              <PluginErrorBoundary pluginId="subscriber" componentName="AI 助手">
                <SubAIAgentTab
                  onSwitchTab={handleTabSwitch}
                  onRefreshData={handleGlobalRefresh}
                />
              </PluginErrorBoundary>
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
