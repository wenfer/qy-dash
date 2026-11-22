import React, { useState, useEffect, useCallback, useId } from 'react';
import {
  Boxes,
  Package,
  Download,
  Settings,
  RefreshCw,
  Search,
  CheckCircle2,
  XCircle,
  AlertTriangle,
  FolderSync,
  Upload,
  Globe,
  Database,
  Trash2,
  Power,
  ChevronRight,
  ExternalLink,
  Cpu,
  HardDrive,
  Clock,
  X,
  FileCode,
  Plus,
} from 'lucide-react';
import { requestJson, requestPostJson, requestDelete, apiFetch } from '../utils/api';
import { formatBytes } from '../utils/format';
import { loadPlugin, unloadPlugin } from '../plugins/loader';
import { PluginItem, MarketPluginItem, MarketResponse, MirrorConfig, PluginRepositoryItem } from '../plugins/types';

interface PluginMarketModalProps {
  isOpen: boolean;
  onClose: () => void;
  onPluginsChanged?: () => void;
}

type TabType = 'installed' | 'market' | 'repos' | 'manual' | 'mirror';

export const PluginMarketModal: React.FC<PluginMarketModalProps> = ({
  isOpen,
  onClose,
  onPluginsChanged,
}) => {
  const [activeTab, setActiveTab] = useState<TabType>('installed');

  // Installed plugins state
  const [installedPlugins, setInstalledPlugins] = useState<PluginItem[]>([]);
  const [loadingInstalled, setLoadingInstalled] = useState(false);
  const [actionInProgress, setActionInProgress] = useState<string | null>(null);

  // Market plugins state
  const [marketPlugins, setMarketPlugins] = useState<MarketPluginItem[]>([]);
  const [loadingMarket, setLoadingMarket] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedTag, setSelectedTag] = useState<string>('all');
  const [catalogVersion, setCatalogVersion] = useState<string>('');

  // Repositories state
  const [repositories, setRepositories] = useState<PluginRepositoryItem[]>([]);
  const [loadingRepos, setLoadingRepos] = useState(false);
  const [selectedRepo, setSelectedRepo] = useState<string>('all');
  const [showAddRepo, setShowAddRepo] = useState(false);
  const [newRepoName, setNewRepoName] = useState('');
  const [newRepoUrl, setNewRepoUrl] = useState('');
  const [testingRepo, setTestingRepo] = useState(false);
  const [testResult, setTestResult] = useState<{
    success: boolean;
    error?: string;
    normalized_url?: string;
    catalog_version?: number;
    plugin_count?: number;
    plugins?: any[];
  } | null>(null);
  const [submittingRepo, setSubmittingRepo] = useState(false);

  // Manual install state
  const [manualMode, setManualMode] = useState<'zip' | 'git' | 'symlink'>('zip');
  const [zipFile, setZipFile] = useState<File | null>(null);
  const [zipSha256, setZipSha256] = useState('');
  const [gitUrl, setGitUrl] = useState('');
  const [gitVersion, setGitVersion] = useState('');
  const [symlinkPath, setSymlinkPath] = useState('');
  const [autoEnable, setAutoEnable] = useState(true);
  const [installing, setInstalling] = useState(false);

  // Mirror settings state
  const [mirrorConfig, setMirrorConfig] = useState<MirrorConfig>({
    mirror_url: 'https://ghproxy.net/',
    enabled: true,
  });
  const [loadingMirror, setLoadingMirror] = useState(false);
  const [savingMirror, setSavingMirror] = useState(false);

  // Storage inspector state
  const [inspectingPlugin, setInspectingPlugin] = useState<string | null>(null);
  const [storageEntries, setStorageEntries] = useState<
    Array<{ key: string; value: string; size_bytes: number }>
  >([]);
  const [loadingStorage, setLoadingStorage] = useState(false);

  // Feedback message
  const [feedback, setFeedback] = useState<{ text: string; isError?: boolean } | null>(null);

  const showFeedback = (text: string, isError = false) => {
    setFeedback({ text, isError });
    setTimeout(() => {
      setFeedback(null);
    }, 4000);
  };

  // 1. Fetch Installed Plugins
  const fetchInstalledPlugins = useCallback(async () => {
    setLoadingInstalled(true);
    try {
      const data = await requestJson<PluginItem[]>('/api/v1/plugins', undefined, '获取已安装插件失败');
      setInstalledPlugins(Array.isArray(data) ? data : []);
    } catch (err: any) {
      console.error('[PluginMarketModal] fetchInstalledPlugins err:', err);
    } finally {
      setLoadingInstalled(false);
    }
  }, []);

  // 2. Fetch Market Plugins
  const fetchMarketPlugins = useCallback(async (refresh = false) => {
    setLoadingMarket(true);
    try {
      const params = new URLSearchParams();
      if (refresh) {
        params.set('refresh', 'true');
        params.set('_t', String(Date.now()));
      }
      if (searchQuery.trim()) params.set('q', searchQuery.trim());
      if (selectedTag && selectedTag !== 'all') params.set('tag', selectedTag);
      if (selectedRepo && selectedRepo !== 'all') params.set('repo', selectedRepo);

      const qs = params.toString();
      const url = `/api/v1/plugins/market${qs ? `?${qs}` : ''}`;
      const data = await requestJson<MarketResponse>(url, undefined, '获取插件市场目录失败');
      if (data && Array.isArray(data.plugins)) {
        setMarketPlugins(data.plugins);
        if (data.catalog_version) setCatalogVersion(data.catalog_version);
        if (data.repositories && Array.isArray(data.repositories)) {
          setRepositories(data.repositories);
        }
      }
    } catch (err: any) {
      console.error('[PluginMarketModal] fetchMarketPlugins err:', err);
    } finally {
      setLoadingMarket(false);
    }
  }, [searchQuery, selectedTag, selectedRepo]);

  // 3. Fetch Repositories
  const fetchRepositories = useCallback(async () => {
    setLoadingRepos(true);
    try {
      const data = await requestJson<{ repositories: PluginRepositoryItem[] }>(
        '/api/v1/plugins/market/repositories',
        undefined,
        '获取插件源列表失败'
      );
      if (data && Array.isArray(data.repositories)) {
        setRepositories(data.repositories);
      }
    } catch (err: any) {
      console.error('[PluginMarketModal] fetchRepositories err:', err);
    } finally {
      setLoadingRepos(false);
    }
  }, []);

  // 4. Fetch Mirror Settings
  const fetchMirrorSettings = useCallback(async () => {
    setLoadingMirror(true);
    try {
      const data = await requestJson<MirrorConfig>(
        '/api/v1/plugins/market/mirror',
        undefined,
        '获取镜像配置失败'
      );
      if (data) {
        setMirrorConfig({
          mirror_url: data.mirror_url || 'https://ghproxy.net/',
          enabled: !!data.enabled,
        });
      }
    } catch (err: any) {
      console.error('[PluginMarketModal] fetchMirrorSettings err:', err);
    } finally {
      setLoadingMirror(false);
    }
  }, []);

  // Refresh upon modal open or tab change
  useEffect(() => {
    if (!isOpen) return;
    if (activeTab === 'installed') {
      fetchInstalledPlugins();
    } else if (activeTab === 'market') {
      fetchMarketPlugins();
    } else if (activeTab === 'repos') {
      fetchRepositories();
    } else if (activeTab === 'mirror') {
      fetchMirrorSettings();
    }
  }, [isOpen, activeTab, fetchInstalledPlugins, fetchMarketPlugins, fetchRepositories, fetchMirrorSettings]);

  // Handle Toggle Repository (Enable / Disable)
  const handleToggleRepo = async (repo: PluginRepositoryItem) => {
    try {
      const nextState = !repo.enabled;
      await requestPostJson(`/api/v1/plugins/market/repositories/${repo.id}/toggle`, {
        enabled: nextState,
      });
      showFeedback(`插件源 "${repo.name}" 已${nextState ? '启用' : '停用'}`);
      await fetchRepositories();
      if (activeTab === 'market') {
        await fetchMarketPlugins(true);
      }
    } catch (err: any) {
      showFeedback(`切换插件源状态失败: ${err.message}`, true);
    }
  };

  // Handle Delete Repository
  const handleDeleteRepo = async (repo: PluginRepositoryItem) => {
    if (repo.is_default || repo.id === 'official') {
      alert('官方默认插件源不可删除');
      return;
    }
    if (!window.confirm(`确定要删除插件源 "${repo.name}" 吗？该源下的未安装插件将不再显示。`)) {
      return;
    }
    try {
      await requestDelete(`/api/v1/plugins/market/repositories/${repo.id}`);
      showFeedback(`插件源 "${repo.name}" 已删除`);
      await fetchRepositories();
      if (selectedRepo === repo.id) {
        setSelectedRepo('all');
      }
      if (activeTab === 'market') {
        await fetchMarketPlugins(true);
      }
    } catch (err: any) {
      showFeedback(`删除插件源失败: ${err.message}`, true);
    }
  };

  // Handle Test New Repository
  const handleTestNewRepo = async () => {
    if (!newRepoUrl.trim()) {
      showFeedback('请输入插件仓库地址', true);
      return;
    }
    setTestingRepo(true);
    setTestResult(null);
    try {
      const res = await requestPostJson<any>('/api/v1/plugins/market/repositories/test', {
        url: newRepoUrl.trim(),
      });
      setTestResult(res);
      if (res.success) {
        showFeedback(`连通性测试通过！收录 ${res.plugin_count ?? 0} 个插件`);
      } else {
        showFeedback(`测试失败: ${res.error || '无法读取 index.json'}`, true);
      }
    } catch (err: any) {
      setTestResult({ success: false, error: err.message });
      showFeedback(`测试失败: ${err.message}`, true);
    } finally {
      setTestingRepo(false);
    }
  };

  // Handle Add Repository
  const handleAddRepo = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newRepoName.trim() || !newRepoUrl.trim()) {
      showFeedback('请填写插件源名称和地址', true);
      return;
    }
    setSubmittingRepo(true);
    try {
      await requestPostJson('/api/v1/plugins/market/repositories', {
        name: newRepoName.trim(),
        url: newRepoUrl.trim(),
        enabled: true,
        test_first: false,
      });
      showFeedback(`成功添加插件源 "${newRepoName}"！`);
      setNewRepoName('');
      setNewRepoUrl('');
      setTestResult(null);
      setShowAddRepo(false);
      await fetchRepositories();
      await fetchMarketPlugins(true);
    } catch (err: any) {
      showFeedback(`添加插件源失败: ${err.message}`, true);
    } finally {
      setSubmittingRepo(false);
    }
  };

  // Handle Toggle Plugin (Enable / Disable)
  const handleTogglePlugin = async (plugin: PluginItem) => {
    const isCurrentlyEnabled = plugin.status === 'ENABLED';
    const action = isCurrentlyEnabled ? 'disable' : 'enable';
    setActionInProgress(plugin.id);

    try {
      if (isCurrentlyEnabled) {
        // Disabling: hot unmount frontend extension points first
        unloadPlugin(plugin.id);
        await requestPostJson(`/api/v1/plugins/${plugin.id}/disable`);
        showFeedback(`插件 ${plugin.name} 已安全停止并卸载扩展`);
      } else {
        // Enabling
        await requestPostJson(`/api/v1/plugins/${plugin.id}/enable`);
        await loadPlugin({ ...plugin, status: 'ENABLED' });
        showFeedback(`插件 ${plugin.name} 已启动并挂载扩展`);
      }
      await fetchInstalledPlugins();
      onPluginsChanged?.();
    } catch (err: any) {
      showFeedback(`操作失败: ${err.message}`, true);
    } finally {
      setActionInProgress(null);
    }
  };

  // Handle Uninstall Plugin
  const handleUninstallPlugin = async (plugin: PluginItem) => {
    if (!window.confirm(`确定卸载插件 "${plugin.name}" (${plugin.id})？其数据和扩展将一并删除。`)) {
      return;
    }

    setActionInProgress(plugin.id);
    try {
      unloadPlugin(plugin.id);
      await requestDelete(`/api/v1/plugins/${plugin.id}`);
      showFeedback(`插件 ${plugin.name} 已卸载`);
      await fetchInstalledPlugins();
      onPluginsChanged?.();
    } catch (err: any) {
      showFeedback(`卸载失败: ${err.message}`, true);
    } finally {
      setActionInProgress(null);
    }
  };

  // Handle Market Install / Update
  const handleMarketInstall = async (plugin: MarketPluginItem) => {
    setActionInProgress(plugin.id);
    try {
      const res = await requestPostJson<{ success: boolean; plugin?: PluginItem }>(
        '/api/v1/plugins/install',
        {
          source_type: 'market',
          plugin_id: plugin.id,
          version: plugin.version,
          enable: true,
        }
      );

      if (res.plugin) {
        await loadPlugin(res.plugin);
      }
      showFeedback(`插件 ${plugin.name} 安装成功并已自动启用`);
      await fetchMarketPlugins();
      onPluginsChanged?.();
    } catch (err: any) {
      showFeedback(`安装失败: ${err.message}`, true);
    } finally {
      setActionInProgress(null);
    }
  };

  // Handle Manual Installation
  const handleManualInstall = async (e: React.FormEvent) => {
    e.preventDefault();
    setInstalling(true);

    try {
      let installedPlugin: PluginItem | undefined;

      if (manualMode === 'zip') {
        if (!zipFile) {
          showFeedback('请选择要上传的 .zip 插件文件', true);
          setInstalling(false);
          return;
        }

        const formData = new FormData();
        formData.append('file', zipFile);
        if (autoEnable) formData.append('enable', 'true');
        if (zipSha256.trim()) formData.append('sha256', zipSha256.trim());

        const res = await apiFetch('/api/v1/plugins/install', {
          method: 'POST',
          body: formData,
        });

        if (!res.ok) {
          const err = await res.json().catch(() => ({}));
          throw new Error(err.error || 'Zip 插件上传安装失败');
        }
        const data = await res.json();
        installedPlugin = data.plugin;
      } else if (manualMode === 'git') {
        if (!gitUrl.trim()) {
          showFeedback('请输入 GitHub 仓库链接', true);
          setInstalling(false);
          return;
        }

        const res = await requestPostJson<{ success: boolean; plugin?: PluginItem }>(
          '/api/v1/plugins/install',
          {
            source_type: 'url',
            url: gitUrl.trim(),
            version: gitVersion.trim() || undefined,
            enable: autoEnable,
          }
        );
        installedPlugin = res.plugin;
      } else if (manualMode === 'symlink') {
        if (!symlinkPath.trim()) {
          showFeedback('请输入本地插件开发目录路径', true);
          setInstalling(false);
          return;
        }

        const res = await requestPostJson<{ success: boolean; plugin?: PluginItem }>(
          '/api/v1/plugins/install',
          {
            source_type: 'symlink',
            source_path: symlinkPath.trim(),
            enable: autoEnable,
          }
        );
        installedPlugin = res.plugin;
      }

      if (installedPlugin && autoEnable) {
        await loadPlugin(installedPlugin);
      }

      showFeedback('插件安装成功！');
      setZipFile(null);
      setZipSha256('');
      setGitUrl('');
      setSymlinkPath('');
      setActiveTab('installed');
      await fetchInstalledPlugins();
      onPluginsChanged?.();
    } catch (err: any) {
      showFeedback(`安装失败: ${err.message}`, true);
    } finally {
      setInstalling(false);
    }
  };

  // Handle Save Mirror Settings
  const handleSaveMirror = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingMirror(true);
    try {
      await requestPostJson('/api/v1/plugins/market/mirror', mirrorConfig);
      showFeedback('GitHub 加速镜像配置已更新');
    } catch (err: any) {
      showFeedback(`保存失败: ${err.message}`, true);
    } finally {
      setSavingMirror(false);
    }
  };

  // Handle Inspect Storage
  const handleOpenStorage = async (pluginId: string) => {
    setInspectingPlugin(pluginId);
    setLoadingStorage(true);
    try {
      const data = await requestJson<{ plugin_id: string; entries: any[] }>(
        `/api/v1/plugins/${pluginId}/storage`,
        undefined,
        '获取隔离存储失败'
      );
      setStorageEntries(Array.isArray(data.entries) ? data.entries : []);
    } catch (err: any) {
      console.error('[PluginMarketModal] handleOpenStorage err:', err);
    } finally {
      setLoadingStorage(false);
    }
  };

  const autoEnableCheckboxId = useId();

  if (!isOpen) return null;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-4">
      {/* Backdrop */}
      <div
        className="fixed inset-0 bg-slate-950/60 dark:bg-slate-950/85 transition-opacity duration-150"
        onClick={onClose}
      />

      {/* Modal Dialog */}
      <div
        className="relative w-full max-w-4xl bg-white dark:bg-slate-900 rounded-lg shadow-xl dark:shadow-2xl border border-slate-200 dark:border-slate-800 overflow-hidden z-10 duration-150 flex flex-col max-h-[90vh]"
        role="dialog"
        aria-modal="true"
      >
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-slate-100 dark:border-slate-800 flex items-center justify-between gap-3 bg-slate-50/50 dark:bg-slate-950/50">
          <div className="flex items-center space-x-2.5">
            <Boxes size={18} className="text-sky-500 shrink-0" />
            <div>
              <div className="flex items-center space-x-2">
                <h2 className="text-base font-semibold text-slate-900 dark:text-white tracking-tight">
                  插件中心与扩展市场
                </h2>
                <span className="text-2xs font-mono text-slate-400 bg-slate-100 dark:bg-slate-800 px-1.5 py-0.5 rounded">
                  ESM Hot-Plug
                </span>
              </div>
              <p className="text-2xs text-slate-500 dark:text-slate-400">
                插件独立进程运行，支持 ESM 扩展、SQLite 存储与多来源安装
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
            aria-label="关闭窗口"
          >
            <X size={16} />
          </button>
        </div>

        {/* Global Feedback Banner */}
        {feedback && (
          <div className="px-4 py-2 text-xs flex items-center justify-between bg-slate-50 dark:bg-slate-950 text-slate-700 dark:text-slate-200 border-b border-slate-200 dark:border-slate-800">
            <span className="flex items-center space-x-2">
              <span
                className={`font-semibold ${
                  feedback.isError
                    ? 'text-rose-600 dark:text-rose-400'
                    : 'text-emerald-700 dark:text-emerald-400'
                }`}
              >
                {feedback.isError ? '操作失败' : '已完成'}
              </span>
              <span>{feedback.text}</span>
            </span>
            <button
              onClick={() => setFeedback(null)}
              className="text-xs text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200 cursor-pointer"
            >
              关闭
            </button>
          </div>
        )}

        {/* Navigation Tabs Bar */}
        <div className="px-5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between gap-2 overflow-x-auto bg-white dark:bg-slate-900">
          <nav className="flex space-x-1 sm:space-x-3 py-2">
            <button
              onClick={() => {
                setActiveTab('installed');
                setInspectingPlugin(null);
              }}
              className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                activeTab === 'installed'
                  ? 'bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 font-semibold border border-sky-200/60 dark:border-sky-800/60'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <Package size={14} />
              <span>已安装插件</span>
              <span className="text-2xs bg-slate-200 dark:bg-slate-800 text-slate-700 dark:text-slate-300 px-1.5 py-0.2 rounded-sm font-mono">
                {installedPlugins.length}
              </span>
            </button>

            <button
              onClick={() => {
                setActiveTab('market');
                setInspectingPlugin(null);
              }}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                activeTab === 'market'
                  ? 'bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 font-semibold border border-sky-200/60 dark:border-sky-800/60'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <Download size={14} />
              <span>插件市场</span>
            </button>

            <button
              onClick={() => {
                setActiveTab('repos');
                setInspectingPlugin(null);
              }}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                activeTab === 'repos'
                  ? 'bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 font-semibold border border-sky-200/60 dark:border-sky-800/60'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <Globe size={14} />
              <span>插件源设置</span>
              {repositories.length > 0 && (
                <span className="text-2xs bg-slate-200 dark:bg-slate-800 text-slate-700 dark:text-slate-300 px-1.5 py-0.2 rounded-sm font-mono">
                  {repositories.length}
                </span>
              )}
            </button>

            <button
              onClick={() => {
                setActiveTab('manual');
                setInspectingPlugin(null);
              }}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                activeTab === 'manual'
                  ? 'bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 font-semibold border border-sky-200/60 dark:border-sky-800/60'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <Upload size={14} />
              <span>手动安装</span>
            </button>

            <button
              onClick={() => {
                setActiveTab('mirror');
                setInspectingPlugin(null);
              }}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer whitespace-nowrap ${
                activeTab === 'mirror'
                  ? 'bg-sky-50 dark:bg-sky-950/50 text-sky-700 dark:text-sky-300 font-semibold border border-sky-200/60 dark:border-sky-800/60'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <Settings size={14} />
              <span>镜像加速设置</span>
            </button>
          </nav>

          {activeTab === 'installed' && (
            <button
              onClick={fetchInstalledPlugins}
              disabled={loadingInstalled}
              className="p-1.5 text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 transition rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
              title="刷新已安装列表"
            >
              <RefreshCw size={13} className={loadingInstalled ? 'animate-spin' : ''} />
            </button>
          )}

          {activeTab === 'market' && (
            <button
              onClick={() => fetchMarketPlugins(true)}
              disabled={loadingMarket}
              className="p-1.5 text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 transition rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
              title="强制拉取最新市场索引"
            >
              <RefreshCw size={13} className={loadingMarket ? 'animate-spin' : ''} />
            </button>
          )}

          {activeTab === 'repos' && (
            <button
              onClick={() => fetchRepositories()}
              disabled={loadingRepos}
              className="p-1.5 text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 transition rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
              title="刷新插件源列表"
            >
              <RefreshCw size={13} className={loadingRepos ? 'animate-spin' : ''} />
            </button>
          )}
        </div>

        {/* Modal Main Viewport */}
        <div className="p-5 overflow-y-auto flex-1">
          {/* TAB 1: INSTALLED PLUGINS */}
          {activeTab === 'installed' && !inspectingPlugin && (
            <div className="space-y-4">
              {loadingInstalled && installedPlugins.length === 0 ? (
                <div className="py-12 text-center text-xs text-slate-400">
                  <RefreshCw size={20} className="animate-spin mx-auto mb-2 text-sky-500" />
                  <span>正在读取已安装插件...</span>
                </div>
              ) : installedPlugins.length === 0 ? (
                <div className="py-12 text-center border-2 border-dashed border-slate-200 dark:border-slate-800 rounded-md">
                  <Package size={32} className="mx-auto text-slate-400 mb-2" />
                  <p className="text-sm font-semibold text-slate-700 dark:text-slate-300">
                    暂未安装任何插件
                  </p>
                  <p className="text-xs text-slate-400 mt-1 max-w-sm mx-auto">
                    可前往插件市场安装扩展，或通过 Zip / Git 部署。
                  </p>
                  <button
                    onClick={() => setActiveTab('market')}
                    className="mt-4 px-3 py-1.5 bg-sky-600 hover:bg-sky-500 text-white rounded-md text-xs font-medium transition cursor-pointer shadow-xs"
                  >
                    前往插件市场
                  </button>
                </div>
              ) : (
                <div className="grid grid-cols-1 gap-3">
                  {installedPlugins.map((plugin) => {
                    const isEnabled = plugin.status === 'ENABLED';
                    const isCrashed = plugin.status === 'CRASHED';
                    const isProcessing = actionInProgress === plugin.id;
                    const proc = plugin.process;

                    return (
                      <div
                        key={plugin.id}
                        className="p-4 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition flex flex-col justify-between gap-3"
                      >
                        <div className="flex flex-col sm:flex-row sm:items-start justify-between gap-3">
                          <div className="flex items-start space-x-3">
                            <div className="w-10 h-10 rounded-md bg-slate-100 dark:bg-slate-800 border border-slate-200/60 dark:border-slate-700 flex items-center justify-center text-slate-700 dark:text-slate-300 shrink-0">
                              <Package size={20} />
                            </div>
                            <div>
                              <div className="flex items-center space-x-2">
                                <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                                  {plugin.name}
                                </h3>
                                <span className="text-2xs font-mono text-slate-500 dark:text-slate-400">
                                  v{plugin.version}
                                </span>
                                <span
                                  className="px-1.5 py-0.5 rounded-sm text-2xs font-medium flex items-center space-x-1 border border-slate-200 dark:border-slate-700 bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300"
                                >
                                  {isEnabled ? (
                                    <>
                                      <CheckCircle2 size={11} className="text-emerald-500" />
                                      <span>已启用</span>
                                    </>
                                  ) : isCrashed ? (
                                    <>
                                      <AlertTriangle size={11} className="text-rose-500" />
                                      <span>子进程异常</span>
                                    </>
                                  ) : (
                                    <>
                                      <XCircle size={11} className="text-slate-400" />
                                      <span>已停用</span>
                                    </>
                                  )}
                                </span>
                              </div>
                              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 line-clamp-2">
                                {plugin.description || '无描述信息'}
                              </p>
                              {plugin.author && (
                                <p className="text-2xs text-slate-400 dark:text-slate-500 mt-0.5">
                                  作者: {plugin.author}
                                </p>
                              )}
                            </div>
                          </div>

                          {/* Quick Actions Deck */}
                          <div className="flex items-center space-x-2 self-end sm:self-start shrink-0">
                            <button
                              onClick={() => handleTogglePlugin(plugin)}
                              disabled={isProcessing}
                              className={`px-3 py-1.5 rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-xs disabled:opacity-50 ${
                                isEnabled
                                  ? 'bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700'
                                  : 'bg-sky-600 hover:bg-sky-500 text-white'
                              }`}
                            >
                              <Power size={13} />
                              <span>{isEnabled ? '停用' : '启用'}</span>
                            </button>

                            <button
                              onClick={() => handleOpenStorage(plugin.id)}
                              className="px-2.5 py-1.5 rounded-md text-xs font-medium border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200 transition flex items-center space-x-1 cursor-pointer shadow-xs"
                              title="查看插件专属 SQLite 隔离 KV 存储"
                            >
                              <Database size={13} className="text-sky-500" />
                              <span className="hidden sm:inline">隔离数据</span>
                            </button>

                            <button
                              onClick={() => handleUninstallPlugin(plugin)}
                              disabled={isProcessing}
                              className="p-1.5 rounded-md text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 border border-transparent hover:border-rose-200 dark:hover:border-rose-900/40 transition cursor-pointer disabled:opacity-50"
                              title="卸载插件"
                            >
                              <Trash2 size={14} />
                            </button>
                          </div>
                        </div>

                        {/* Live Process Metrics & Extension Slots Bar */}
                        <div className="pt-2 border-t border-slate-100 dark:border-slate-800/80 flex flex-wrap items-center justify-between gap-2 text-2xs text-slate-500 dark:text-slate-400">
                          {proc && proc.running ? (
                            <div className="flex flex-wrap items-center gap-3 font-mono">
                              <span className="flex items-center space-x-1 text-slate-600 dark:text-slate-300">
                                <Cpu size={12} className="text-sky-500" />
                                <span>PID: {proc.pid}</span>
                              </span>
                              <span className="flex items-center space-x-1 text-slate-600 dark:text-slate-300">
                                <HardDrive size={12} className="text-emerald-500" />
                                <span>内存: {formatBytes(proc.memory_rss_bytes)}</span>
                              </span>
                              <span className="flex items-center space-x-1 text-slate-600 dark:text-slate-300">
                                <span>CPU: {proc.cpu_percent.toFixed(1)}%</span>
                              </span>
                              <span className="flex items-center space-x-1 text-slate-600 dark:text-slate-300">
                                <Clock size={12} className="text-amber-500" />
                                <span>运行: {proc.uptime_seconds}s</span>
                              </span>
                            </div>
                          ) : (
                            <div className="text-2xs text-slate-400">子进程未启动</div>
                          )}

                          <div className="flex items-center space-x-2 text-2xs font-mono">
                            {plugin.install_type && (
                              <span className="bg-slate-100 dark:bg-slate-800 px-1.5 py-0.5 rounded">
                                源: {plugin.install_type}
                              </span>
                            )}
                            {plugin.manifest?.frontend?.esm && (
                              <span className="text-slate-600 dark:text-slate-300 bg-slate-100 dark:bg-slate-800 px-1.5 py-0.5 rounded-sm border border-slate-200 dark:border-slate-700">
                                ESM UI
                              </span>
                            )}
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* STORAGE INSPECTOR SUB-VIEW */}
          {activeTab === 'installed' && inspectingPlugin && (
            <div className="space-y-4">
              <div className="flex items-center justify-between pb-3 border-b border-slate-200 dark:border-slate-800">
                <div className="flex items-center space-x-2">
                  <Database size={16} className="text-sky-500" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    隔离存储记录: <span className="font-mono text-sky-500">{inspectingPlugin}</span>
                  </h3>
                  <span className="text-2xs font-mono text-slate-400 bg-slate-100 dark:bg-slate-800 px-1.5 py-0.5 rounded">
                    {storageEntries.length} 条记录
                  </span>
                </div>
                <button
                  onClick={() => setInspectingPlugin(null)}
                  className="px-2.5 py-1 text-xs rounded border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 cursor-pointer"
                >
                  返回已安装列表
                </button>
              </div>

              {loadingStorage ? (
                <div className="py-8 text-center text-xs text-slate-400">
                  <RefreshCw size={16} className="animate-spin mx-auto mb-2 text-sky-500" />
                  <span>正在查询 SQLite 隔离存储...</span>
                </div>
              ) : storageEntries.length === 0 ? (
                <div className="py-8 text-center text-xs text-slate-400 border border-dashed border-slate-200 dark:border-slate-800 rounded-lg">
                  当前插件在 SQLite 中暂无持久化 KV 键值数据
                </div>
              ) : (
                <div className="border border-slate-200 dark:border-slate-800 rounded-md overflow-hidden">
                  <table className="w-full text-left text-xs">
                    <thead className="bg-slate-50 dark:bg-slate-950 border-b border-slate-200 dark:border-slate-800 text-slate-500 font-mono text-2xs">
                      <tr>
                        <th className="px-4 py-2">键名 (Key)</th>
                        <th className="px-4 py-2">大小</th>
                        <th className="px-4 py-2">存储值 (Value)</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-100 dark:divide-slate-800/60 font-mono">
                      {storageEntries.map((entry) => (
                        <tr key={entry.key} className="hover:bg-slate-50/50 dark:hover:bg-slate-800/50">
                          <td className="px-4 py-2.5 font-semibold text-slate-900 dark:text-white whitespace-nowrap">
                            {entry.key}
                          </td>
                          <td className="px-4 py-2.5 text-slate-400 whitespace-nowrap">
                            {formatBytes(entry.size_bytes)}
                          </td>
                          <td className="px-4 py-2.5 text-slate-600 dark:text-slate-300 max-w-md truncate">
                            {entry.value}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {/* TAB 2: MARKETPLACE CATALOG */}
          {activeTab === 'market' && (
            <div className="space-y-4">
              {/* Search & Tag Filter Bar */}
              <div className="flex flex-col sm:flex-row gap-2.5 items-stretch sm:items-center justify-between">
                <div className="relative flex-1">
                  <Search size={14} className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
                  <input
                    type="text"
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="搜索插件名称、描述或标签..."
                    className="w-full pl-9 pr-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                  />
                </div>

                {/* Repository Filter Selector */}
                <div className="flex items-center space-x-1.5 shrink-0">
                  <select
                    value={selectedRepo}
                    onChange={(e) => setSelectedRepo(e.target.value)}
                    className="text-xs px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 text-slate-700 dark:text-slate-200 focus:ring-1 focus:ring-sky-500 focus:outline-hidden cursor-pointer"
                    title="按插件源筛选"
                  >
                    <option value="all">全部插件源 ({marketPlugins.length})</option>
                    {repositories.map((r) => (
                      <option key={r.id} value={r.id}>
                        {r.name} {r.is_default ? '(官方)' : ''}
                      </option>
                    ))}
                  </select>
                </div>

                {/* Filter Tags */}
                <div className="flex items-center space-x-1.5 overflow-x-auto pb-1 sm:pb-0">
                  {['all', 'telemetry', 'proxy', 'routing', 'ui', 'security'].map((tag) => (
                    <button
                      key={tag}
                      onClick={() => setSelectedTag(tag)}
                      className={`px-2.5 py-1 rounded-md text-2xs font-medium cursor-pointer transition whitespace-nowrap ${
                        selectedTag === tag
                          ? 'bg-sky-600 text-white font-semibold'
                          : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white'
                      }`}
                    >
                      {tag === 'all' ? '全部' : tag}
                    </button>
                  ))}
                </div>
              </div>

              {/* Market Plugin Cards */}
              {loadingMarket && marketPlugins.length === 0 ? (
                <div className="py-12 text-center text-xs text-slate-400">
                  <RefreshCw size={20} className="animate-spin mx-auto mb-2 text-sky-500" />
                  <span>正在解析官方插件市场索引 (index.json)...</span>
                </div>
              ) : marketPlugins.length === 0 ? (
                <div className="py-12 text-center border-2 border-dashed border-slate-200 dark:border-slate-800 rounded-md">
                  <Package size={32} className="mx-auto text-slate-400 mb-2" />
                  <p className="text-sm font-semibold text-slate-700 dark:text-slate-300">
                    未找到匹配的插件
                  </p>
                  <p className="text-xs text-slate-400 mt-1">
                    请调整搜索条件，或前往镜像加速设置检查 GitHub 网络连接。
                  </p>
                </div>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  {marketPlugins.map((item) => {
                    const isProcessing = actionInProgress === item.id;
                    return (
                      <div
                        key={item.id}
                        className="p-4 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 shadow-xs hover:border-slate-300 dark:hover:border-slate-700 transition flex flex-col justify-between"
                      >
                        <div>
                          <div className="flex items-start justify-between gap-2">
                            <div>
                              <div className="flex items-center space-x-2 flex-wrap gap-y-1">
                                <h4 className="text-sm font-semibold text-slate-900 dark:text-white">
                                  {item.name}
                                </h4>
                                <span className="text-2xs font-mono text-slate-500">
                                  v{item.version}
                                </span>
                                {item.repo_name && (
                                  <span
                                    className={`px-1.5 py-0.5 rounded-sm text-2xs font-medium border ${
                                      item.repo_id === 'official' || item.repo_name.includes('官方')
                                        ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border-sky-200 dark:border-sky-800'
                                        : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border-slate-200 dark:border-slate-700'
                                    }`}
                                  >
                                    {item.repo_name}
                                  </span>
                                )}
                              </div>
                              <span className="text-2xs text-slate-400">
                                开发者: {item.author}
                              </span>
                            </div>
                            {item.installed && (
                              <span className="text-2xs font-medium px-1.5 py-0.5 rounded-sm bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-400 border border-slate-200 dark:border-slate-700">
                                已安装 {item.installed_version ? `(v${item.installed_version})` : ''}
                              </span>
                            )}
                          </div>

                          <p className="text-xs text-slate-600 dark:text-slate-300 mt-2 line-clamp-2">
                            {item.description}
                          </p>

                          {/* Tags */}
                          {item.tags && item.tags.length > 0 && (
                            <div className="flex flex-wrap gap-1 mt-2.5">
                              {item.tags.map((t) => (
                                <span
                                  key={t}
                                  className="text-2xs bg-slate-100 dark:bg-slate-800 text-slate-500 px-1.5 py-0.5 rounded font-mono"
                                >
                                  #{t}
                                </span>
                              ))}
                            </div>
                          )}
                        </div>

                        {/* Action Bar */}
                        <div className="mt-4 pt-3 border-t border-slate-100 dark:border-slate-800 flex items-center justify-between">
                          {item.homepage || item.repository ? (
                            <a
                              href={item.homepage || item.repository}
                              target="_blank"
                              rel="noreferrer"
                              className="text-2xs text-slate-400 hover:text-sky-500 flex items-center space-x-1"
                            >
                              <span>查看代码</span>
                              <ExternalLink size={10} />
                            </a>
                          ) : (
                            <span />
                          )}

                          {item.installed ? (
                            item.update_available ? (
                              <button
                                onClick={() => handleMarketInstall(item)}
                                disabled={isProcessing}
                                className="px-3 py-1 bg-sky-600 hover:bg-sky-500 text-white rounded-md text-xs font-medium transition cursor-pointer shadow-xs disabled:opacity-50"
                              >
                                {isProcessing ? '更新中...' : '更新至最新版本'}
                              </button>
                            ) : (
                              <button
                                onClick={() => handleMarketInstall(item)}
                                disabled={isProcessing}
                                className="px-2.5 py-1 text-2xs rounded border border-slate-200 dark:border-slate-800 text-slate-500 hover:text-slate-700 dark:hover:text-slate-300 cursor-pointer"
                              >
                                {isProcessing ? '重装中...' : '重新安装'}
                              </button>
                            )
                          ) : (
                            <button
                              onClick={() => handleMarketInstall(item)}
                              disabled={isProcessing}
                              className="px-3 py-1.5 bg-sky-600 hover:bg-sky-500 text-white rounded-md text-xs font-medium transition flex items-center space-x-1.5 cursor-pointer shadow-xs disabled:opacity-50"
                            >
                              <Download size={13} />
                              <span>{isProcessing ? '下载安装中...' : '一键安装'}</span>
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {catalogVersion && (
                <div className="text-2xs text-slate-400 text-right font-mono">
                  市场目录版本: {catalogVersion}
                </div>
              )}
            </div>
          )}

          {/* TAB: PLUGIN REPOSITORIES */}
          {activeTab === 'repos' && (
            <div className="space-y-4 max-w-4xl mx-auto">
              {/* Header Description Banner */}
              <div className="p-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/60 text-xs text-slate-700 dark:text-slate-300 flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3">
                <div>
                  <div className="flex items-center space-x-2 font-semibold text-sky-700 dark:text-sky-300 mb-1">
                    <Globe size={16} />
                    <span>插件仓库源设置 (Plugin Repositories)</span>
                  </div>
                  <p className="text-slate-600 dark:text-slate-400 leading-relaxed text-2xs sm:text-xs">
                    默认接入官方源 <span className="font-mono text-slate-800 dark:text-slate-200 font-semibold">wenfer/qy-plugins</span>，也可添加第三方仓库。系统会自动汇总所有已启用的源。
                  </p>
                </div>
                <button
                  onClick={() => setShowAddRepo((prev) => !prev)}
                  className="px-3 py-1.5 bg-sky-600 hover:bg-sky-500 text-white rounded-lg text-xs font-semibold transition shrink-0 flex items-center space-x-1.5 cursor-pointer shadow-xs"
                >
                  <Plus size={14} />
                  <span>添加第三方源</span>
                </button>
              </div>

              {/* Add Repository Inline Form */}
              {showAddRepo && (
                <div className="p-4 rounded-lg border border-sky-200 dark:border-sky-800/60 bg-sky-50/50 dark:bg-sky-950/30 space-y-3 animate-in fade-in duration-200">
                  <div className="flex items-center justify-between pb-2 border-b border-sky-100 dark:border-sky-900/50">
                    <h4 className="text-xs font-semibold text-slate-900 dark:text-white flex items-center space-x-1.5">
                      <Plus size={14} className="text-sky-500" />
                      <span>添加新的第三方插件仓库</span>
                    </h4>
                    <button
                      onClick={() => {
                        setShowAddRepo(false);
                        setTestResult(null);
                      }}
                      className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                    >
                      <X size={14} />
                    </button>
                  </div>

                  <form onSubmit={handleAddRepo} className="space-y-3">
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                      <div>
                        <label className="block text-2xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                          插件源名称 *
                        </label>
                        <input
                          type="text"
                          value={newRepoName}
                          onChange={(e) => setNewRepoName(e.target.value)}
                          placeholder="例如: 社区精选插件源"
                          required
                          className="w-full px-3 py-1.5 text-xs rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                        />
                      </div>
                      <div>
                        <label className="block text-2xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                          仓库地址 (支持 GitHub 仓库或 index.json) *
                        </label>
                        <input
                          type="text"
                          value={newRepoUrl}
                          onChange={(e) => setNewRepoUrl(e.target.value)}
                          placeholder="https://github.com/owner/repo 或 raw 链接"
                          required
                          className="w-full px-3 py-1.5 text-xs font-mono rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                        />
                      </div>
                    </div>

                    {testResult && (
                      <div className="p-2.5 rounded-sm text-xs flex items-start space-x-2 border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 text-slate-700 dark:text-slate-300">
                        {testResult.success ? (
                          <CheckCircle2 size={16} className="text-emerald-500 shrink-0 mt-0.5" />
                        ) : (
                          <AlertTriangle size={16} className="text-rose-500 shrink-0 mt-0.5" />
                        )}
                        <div className="space-y-0.5">
                          <div
                            className={`font-semibold ${
                              testResult.success
                                ? 'text-emerald-700 dark:text-emerald-400'
                                : 'text-rose-600 dark:text-rose-400'
                            }`}
                          >
                            {testResult.success ? '连通性测试通过' : '连通性测试失败'}
                          </div>
                          {testResult.success ? (
                            <div className="text-2xs text-slate-600 dark:text-slate-400">
                              规范版本: v{testResult.catalog_version} · 收录插件数: {testResult.plugin_count ?? 0} 个
                            </div>
                          ) : (
                            <div className="text-2xs text-slate-600 dark:text-slate-400 break-all">
                              {testResult.error}
                            </div>
                          )}
                        </div>
                      </div>
                    )}

                    <div className="flex items-center justify-end space-x-2 pt-1">
                      <button
                        type="button"
                        onClick={handleTestNewRepo}
                        disabled={testingRepo || !newRepoUrl.trim()}
                        className="px-3 py-1.5 text-xs rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 transition disabled:opacity-50 flex items-center space-x-1.5 cursor-pointer"
                      >
                        {testingRepo && <RefreshCw size={12} className="animate-spin" />}
                        <span>测试连通性</span>
                      </button>
                      <button
                        type="submit"
                        disabled={submittingRepo || !newRepoName.trim() || !newRepoUrl.trim()}
                        className="px-4 py-1.5 bg-sky-600 hover:bg-sky-500 text-white rounded-md text-xs font-semibold transition disabled:opacity-50 cursor-pointer shadow-xs"
                      >
                        {submittingRepo ? '添加中...' : '确认添加'}
                      </button>
                    </div>
                  </form>
                </div>
              )}

              {/* Repositories List */}
              {loadingRepos && repositories.length === 0 ? (
                <div className="py-12 text-center text-xs text-slate-400">
                  <RefreshCw size={20} className="animate-spin mx-auto mb-2 text-sky-500" />
                  <span>正在读取插件源...</span>
                </div>
              ) : (
                <div className="space-y-3">
                  {repositories.map((repo) => (
                    <div
                      key={repo.id}
                      className="p-4 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 shadow-xs flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 hover:border-slate-300 dark:hover:border-slate-700 transition"
                    >
                      <div className="space-y-1.5 min-w-0 flex-1">
                        <div className="flex items-center space-x-2 flex-wrap gap-y-1">
                          <h4 className="text-sm font-semibold text-slate-900 dark:text-white">
                            {repo.name}
                          </h4>
                          {repo.is_default ? (
                            <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800">
                              官方默认源
                            </span>
                          ) : (
                            <span className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700">
                              第三方扩展源
                            </span>
                          )}
                          {repo.enabled ? (
                            <span className="px-1.5 py-0.5 rounded text-2xs font-medium bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-800">
                              已启用
                            </span>
                          ) : (
                            <span className="px-1.5 py-0.5 rounded text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-500 border border-slate-200 dark:border-slate-700">
                              已停用
                            </span>
                          )}
                        </div>

                        <div className="text-2xs font-mono text-slate-500 dark:text-slate-400 truncate max-w-xl">
                          {repo.url}
                        </div>

                        <div className="flex items-center space-x-4 text-2xs text-slate-400 dark:text-slate-500 pt-0.5">
                          <span>收录插件: {repo.plugin_count ?? 0} 个</span>
                          {repo.updated_at && (
                            <span>最后同步: {new Date(repo.updated_at).toLocaleString()}</span>
                          )}
                          {repo.last_error && (
                            <span className="text-rose-500 flex items-center space-x-1" title={repo.last_error}>
                              <AlertTriangle size={11} />
                              <span>同步异常</span>
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="flex items-center space-x-2 self-end sm:self-center shrink-0">
                        <button
                          onClick={() => handleToggleRepo(repo)}
                          className={`px-3 py-1.5 rounded-md text-xs font-medium transition cursor-pointer shadow-xs ${
                            repo.enabled
                              ? 'bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-slate-700'
                              : 'bg-sky-600 hover:bg-sky-500 text-white'
                          }`}
                        >
                          {repo.enabled ? '停用' : '启用'}
                        </button>

                        {!repo.is_default && (
                          <button
                            onClick={() => handleDeleteRepo(repo)}
                            className="p-1.5 rounded-md text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 border border-transparent hover:border-rose-200 dark:hover:border-rose-900/40 transition cursor-pointer"
                            title="删除该插件源"
                          >
                            <Trash2 size={14} />
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* TAB 3: MANUAL INSTALL */}
          {activeTab === 'manual' && (
            <div className="max-w-2xl mx-auto space-y-5">
              {/* Method Switcher */}
              <div className="grid grid-cols-3 gap-2 bg-slate-100 dark:bg-slate-950 p-1 rounded-lg border border-slate-200 dark:border-slate-800 text-xs font-medium">
                <button
                  type="button"
                  onClick={() => setManualMode('zip')}
                  className={`py-1.5 rounded-md transition cursor-pointer flex items-center justify-center space-x-1.5 ${
                    manualMode === 'zip'
                      ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold'
                      : 'text-slate-500 hover:text-slate-900 dark:hover:text-white'
                  }`}
                >
                  <Upload size={13} />
                  <span>本地 Zip 压缩包</span>
                </button>
                <button
                  type="button"
                  onClick={() => setManualMode('git')}
                  className={`py-1.5 rounded-md transition cursor-pointer flex items-center justify-center space-x-1.5 ${
                    manualMode === 'git'
                      ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold'
                      : 'text-slate-500 hover:text-slate-900 dark:hover:text-white'
                  }`}
                >
                  <Globe size={13} />
                  <span>GitHub 仓库链接</span>
                </button>
                <button
                  type="button"
                  onClick={() => setManualMode('symlink')}
                  className={`py-1.5 rounded-md transition cursor-pointer flex items-center justify-center space-x-1.5 ${
                    manualMode === 'symlink'
                      ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-white shadow-xs font-semibold'
                      : 'text-slate-500 hover:text-slate-900 dark:hover:text-white'
                  }`}
                >
                  <FolderSync size={13} />
                  <span>本地 Dev 软链调试</span>
                </button>
              </div>

              {/* Install Form */}
              <form onSubmit={handleManualInstall} className="space-y-4">
                {manualMode === 'zip' && (
                  <div className="space-y-3">
                    <label className="block text-xs font-medium text-slate-700 dark:text-slate-300">
                      选择离线 Release Zip 包
                    </label>
                    <div className="border-2 border-dashed border-slate-300 dark:border-slate-700 rounded-md p-6 text-center hover:border-sky-500 transition cursor-pointer relative bg-slate-50/50 dark:bg-slate-950/50">
                      <input
                        type="file"
                        accept=".zip"
                        onChange={(e) => {
                          if (e.target.files && e.target.files[0]) {
                            setZipFile(e.target.files[0]);
                          }
                        }}
                        className="absolute inset-0 opacity-0 cursor-pointer w-full h-full"
                      />
                      <FileCode size={28} className="mx-auto text-slate-400 mb-2" />
                      {zipFile ? (
                        <div>
                          <div className="text-xs font-semibold text-sky-600 dark:text-sky-400">
                            {zipFile.name}
                          </div>
                          <div className="text-2xs text-slate-400 font-mono mt-0.5">
                            {formatBytes(zipFile.size)}
                          </div>
                        </div>
                      ) : (
                        <div>
                          <p className="text-xs font-medium text-slate-700 dark:text-slate-300">
                            点击或拖拽 Zip 压缩包至此处
                          </p>
                          <p className="text-2xs text-slate-400 mt-1">
                            压缩包根目录需包含 plugin.json 清单文件
                          </p>
                        </div>
                      )}
                    </div>

                    <div>
                      <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">
                        SHA-256 完整性校验和 (可选)
                      </label>
                      <input
                        type="text"
                        value={zipSha256}
                        onChange={(e) => setZipSha256(e.target.value)}
                        placeholder="留空则跳过校验，输入 64 位十六进制哈希将严格比对"
                        className="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 font-mono text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                    </div>
                  </div>
                )}

                {manualMode === 'git' && (
                  <div className="space-y-3">
                    <div>
                      <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                        GitHub 仓库链接
                      </label>
                      <input
                        type="url"
                        value={gitUrl}
                        onChange={(e) => setGitUrl(e.target.value)}
                        placeholder="https://github.com/wenfer/qy-plugins"
                        required
                        className="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                    </div>

                    <div>
                      <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                        指定版本 Tag (可选)
                      </label>
                      <input
                        type="text"
                        value={gitVersion}
                        onChange={(e) => setGitVersion(e.target.value)}
                        placeholder="例如 v1.0.0，留空则自动拉取 latest release"
                        className="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                    </div>
                  </div>
                )}

                {manualMode === 'symlink' && (
                  <div className="space-y-3">
                    <div>
                      <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                        服务器本地绝对路径 (Symlink)
                      </label>
                      <input
                        type="text"
                        value={symlinkPath}
                        onChange={(e) => setSymlinkPath(e.target.value)}
                        placeholder="/var/lib/qy-dash/dev/my-plugin"
                        required
                        className="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 font-mono text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                      />
                    </div>
                    <p className="text-2xs text-slate-400">
                      软链模式便于本地快速开发与调试，插件文件修改后刷新即可生效，无需重新打包安装。
                    </p>
                  </div>
                )}

                {/* Auto Enable Toggle */}
                <div className="flex items-center space-x-2 pt-1">
                  <input
                    type="checkbox"
                    id={autoEnableCheckboxId}
                    checked={autoEnable}
                    onChange={(e) => setAutoEnable(e.target.checked)}
                    className="rounded border-slate-300 text-sky-600 focus:ring-sky-500 cursor-pointer"
                  />
                  <label
                    htmlFor={autoEnableCheckboxId}
                    className="text-xs text-slate-700 dark:text-slate-300 cursor-pointer"
                  >
                    安装完成后自动启动子进程并挂载前端扩展
                  </label>
                </div>

                <div className="pt-3">
                  <button
                    type="submit"
                    disabled={installing}
                    className="w-full py-2 bg-sky-600 hover:bg-sky-500 text-white rounded-lg text-xs font-semibold transition cursor-pointer shadow-xs disabled:opacity-50 flex items-center justify-center space-x-2"
                  >
                    {installing ? (
                      <>
                        <RefreshCw size={14} className="animate-spin" />
                        <span>正在校验并安装插件...</span>
                      </>
                    ) : (
                      <>
                        <CheckCircle2 size={14} />
                        <span>确认执行安装</span>
                      </>
                    )}
                  </button>
                </div>
              </form>
            </div>
          )}

          {/* TAB 4: MIRROR ACCELERATION */}
          {activeTab === 'mirror' && (
            <div className="max-w-xl mx-auto space-y-5">
              <div className="p-4 rounded-md border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/50 text-xs text-slate-700 dark:text-slate-300">
                <div className="flex items-center space-x-2 font-semibold text-sky-700 dark:text-sky-300 mb-1">
                  <Globe size={16} />
                  <span>GitHub 镜像加速服务</span>
                </div>
                为中国大陆网络配置 GitHub 下载加速镜像（默认 ghproxy.net）。镜像超时会自动回退到官方源。
              </div>

              {loadingMirror ? (
                <div className="py-8 text-center text-xs text-slate-400">
                  <RefreshCw size={16} className="animate-spin mx-auto mb-2 text-sky-500" />
                  <span>正在加载镜像配置...</span>
                </div>
              ) : (
                <form onSubmit={handleSaveMirror} className="space-y-4">
                  <div className="flex items-center justify-between p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900">
                    <div>
                      <div className="text-xs font-semibold text-slate-900 dark:text-white">
                        启用 GitHub 下载加速
                      </div>
                      <div className="text-2xs text-slate-500 dark:text-slate-400">
                        开启后，所有从市场拉取 Release Zip 的流量将优先走加速节点
                      </div>
                    </div>
                    <input
                      type="checkbox"
                      checked={mirrorConfig.enabled}
                      onChange={(e) =>
                        setMirrorConfig((prev) => ({ ...prev, enabled: e.target.checked }))
                      }
                      className="w-4 h-4 rounded border-slate-300 text-sky-600 focus:ring-sky-500 cursor-pointer"
                    />
                  </div>

                  <div>
                    <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
                      加速镜像前缀 URL
                    </label>
                    <input
                      type="url"
                      value={mirrorConfig.mirror_url}
                      onChange={(e) =>
                        setMirrorConfig((prev) => ({ ...prev, mirror_url: e.target.value }))
                      }
                      placeholder="https://ghproxy.net/"
                      required
                      className="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 font-mono text-slate-900 dark:text-white placeholder-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
                    />
                    <p className="text-2xs text-slate-400 mt-1">
                      常用镜像：https://ghproxy.net/ 或自定义反向代理服务
                    </p>
                  </div>

                  <div className="pt-2">
                    <button
                      type="submit"
                      disabled={savingMirror}
                      className="px-4 py-1.5 bg-sky-600 hover:bg-sky-500 text-white rounded-lg text-xs font-semibold transition cursor-pointer shadow-xs disabled:opacity-50"
                    >
                      {savingMirror ? '保存中...' : '保存镜像配置'}
                    </button>
                  </div>
                </form>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-5 py-3 border-t border-slate-100 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-950/50 flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400">
          <div className="flex items-center space-x-2">
            <span className="w-1.5 h-1.5 rounded-full bg-emerald-500" />
            <span>Plugin Supervisor: Fork/Exec UDS IPC</span>
          </div>
          <button
            onClick={onClose}
            className="px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 text-xs font-medium transition cursor-pointer shadow-xs"
          >
            完成
          </button>
        </div>
      </div>
    </div>
  );
};
