import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  FileCode2,
  Plus,
  Search,
  Play,
  Edit2,
  Trash2,
  Download,
  Upload,
  RefreshCw,
  Rss,
  History,
  Check,
  X,
  Loader2,
  Copy,
  Link2,
  AlertTriangle,
  CheckCircle2,
  Pencil,
  FileUp,
  Clock,
  Terminal,
} from 'lucide-react';
import {
  ServerWithStats,
  ShellScript,
  ScriptSubscription,
  ScriptExecution,
} from '../types';
import {
  listScripts,
  createScript,
  updateScript,
  renameScript,
  deleteScript,
  importScripts,
  downloadScriptFile,
  exportScriptsBundle,
  listScriptExecutions,
  listScriptSubscriptions,
  createScriptSubscription,
  updateScriptSubscription,
  deleteScriptSubscription,
  syncScriptSubscription,
  syncAllScriptSubscriptions,
} from '../utils/api';
import { RunScriptModal } from './RunScriptModal';
import { useModalBackdrop } from '../hooks/useModalBackdrop';
import { formatRelativeTime } from '../utils/format';

type ScriptTab = 'scripts' | 'subscriptions' | 'executions';

interface ScriptLibraryPageProps {
  servers: ServerWithStats[];
}

const SOURCE_BADGE: Record<string, { label: string; cls: string }> = {
  manual: {
    label: '自建',
    cls: 'text-slate-600 dark:text-slate-300 border-slate-200 dark:border-slate-700 bg-white/55 dark:bg-white/[0.06]',
  },
  import: {
    label: '导入',
    cls: 'text-accent border-accent/25 bg-accent/10',
  },
  subscription: {
    label: '订阅',
    cls: 'text-ok border-ok/25 bg-ok/10',
  },
};

export const ScriptLibraryPage: React.FC<ScriptLibraryPageProps> = ({ servers }) => {
  const [activeTab, setActiveTab] = useState<ScriptTab>('scripts');
  const [scripts, setScripts] = useState<ShellScript[]>([]);
  const [subscriptions, setSubscriptions] = useState<ScriptSubscription[]>([]);
  const [executions, setExecutions] = useState<ScriptExecution[]>([]);
  const [loading, setLoading] = useState(false);
  const [toast, setToast] = useState<{ text: string; isError?: boolean } | null>(null);

  // Filters
  const [searchQuery, setSearchQuery] = useState('');
  const [sourceFilter, setSourceFilter] = useState<string>('all');

  // Inline rename state
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState('');
  const [renameBusy, setRenameBusy] = useState(false);

  // Create / Edit Script Modal
  const [editorOpen, setEditorOpen] = useState(false);
  const [editingScript, setEditingScript] = useState<ShellScript | null>(null);
  const [formName, setFormName] = useState('');
  const [formDesc, setFormDesc] = useState('');
  const [formTags, setFormTags] = useState('');
  const [formContent, setFormContent] = useState('');
  const [savingScript, setSavingScript] = useState(false);

  // Import Modal
  const [importOpen, setImportOpen] = useState(false);
  const [importMode, setImportMode] = useState<'file' | 'url' | 'bundle'>('file');
  const [importURL, setImportURL] = useState('');
  const [importName, setImportName] = useState('');
  const [importTags, setImportTags] = useState('');
  const [importDesc, setImportDesc] = useState('');
  const [importContent, setImportContent] = useState('');
  const [importBundleText, setImportBundleText] = useState('');
  const [importing, setImporting] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const bundleInputRef = useRef<HTMLInputElement | null>(null);

  // Subscription Form Modal
  const [subModalOpen, setSubModalOpen] = useState(false);
  const [editingSub, setEditingSub] = useState<ScriptSubscription | null>(null);
  const [subName, setSubName] = useState('');
  const [subURL, setSubURL] = useState('');
  const [subEnabled, setSubEnabled] = useState(true);
  const [subAutoUpdate, setSubAutoUpdate] = useState(true);
  const [subInterval, setSubInterval] = useState(360);
  const [savingSub, setSavingSub] = useState(false);
  const [syncingSubId, setSyncingSubId] = useState<string | null>(null);
  const [syncingAll, setSyncingAll] = useState(false);
  const [deletingSub, setDeletingSub] = useState<ScriptSubscription | null>(null);
  const [deletingSubPending, setDeletingSubPending] = useState(false);

  // Run Script Modal
  const [runModalOpen, setRunModalOpen] = useState(false);
  const [runningScript, setRunningScript] = useState<ShellScript | null>(null);

  // Execution Log Detail Modal
  const [selectedExec, setSelectedExec] = useState<ScriptExecution | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const showToast = (text: string, isError = false) => {
    setToast({ text, isError });
    setTimeout(() => {
      setToast((prev) => (prev?.text === text ? null : prev));
    }, 3200);
  };

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [scList, subList, execList] = await Promise.all([
        listScripts(),
        listScriptSubscriptions(),
        listScriptExecutions({ limit: 50 }),
      ]);
      setScripts(scList);
      setSubscriptions(subList);
      setExecutions(execList);
    } catch (err: any) {
      showToast(err?.message || '加载脚本库失败', true);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const subNameMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const s of subscriptions) {
      map[s.id] = s.name;
    }
    return map;
  }, [subscriptions]);

  const filteredScripts = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return scripts.filter((sc) => {
      if (sourceFilter === 'manual' || sourceFilter === 'import' || sourceFilter === 'subscription') {
        if (sc.source_type !== sourceFilter) return false;
      } else if (sourceFilter.startsWith('sub:')) {
        if (sc.subscription_id !== sourceFilter.slice(4)) return false;
      }
      if (!q) return true;
      return (
        sc.name.toLowerCase().includes(q) ||
        sc.description.toLowerCase().includes(q) ||
        sc.tags.toLowerCase().includes(q) ||
        sc.content.toLowerCase().includes(q)
      );
    });
  }, [scripts, searchQuery, sourceFilter]);

  /* ---- Handlers: Script CRUD & Rename ---- */
  const openCreateModal = () => {
    setEditingScript(null);
    setFormName('');
    setFormDesc('');
    setFormTags('');
    setFormContent('#!/usr/bin/env bash\nset -euo pipefail\n\n');
    setEditorOpen(true);
  };

  const openEditModal = (sc: ShellScript) => {
    setEditingScript(sc);
    setFormName(sc.name);
    setFormDesc(sc.description);
    setFormTags(sc.tags);
    setFormContent(sc.content);
    setEditorOpen(true);
  };

  const handleSaveScript = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!formName.trim() || !formContent.trim()) {
      showToast('请填写脚本名称和脚本内容', true);
      return;
    }
    setSavingScript(true);
    try {
      if (editingScript) {
        const updated = await updateScript(editingScript.id, {
          name: formName.trim(),
          description: formDesc.trim(),
          tags: formTags.trim(),
          content: formContent,
        });
        setScripts((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
        showToast(`已更新脚本「${updated.name}」`);
      } else {
        const created = await createScript({
          name: formName.trim(),
          description: formDesc.trim(),
          tags: formTags.trim(),
          content: formContent,
        });
        setScripts((prev) => [created, ...prev]);
        showToast(`已创建脚本「${created.name}」`);
      }
      setEditorOpen(false);
    } catch (err: any) {
      showToast(err?.message || '保存脚本失败', true);
    } finally {
      setSavingScript(false);
    }
  };

  const startInlineRename = (sc: ShellScript) => {
    setRenamingId(sc.id);
    setRenameValue(sc.name);
  };

  const submitInlineRename = async (id: string) => {
    const trimmed = renameValue.trim();
    if (!trimmed) {
      showToast('脚本名称不能为空', true);
      return;
    }
    setRenameBusy(true);
    try {
      const updated = await renameScript(id, trimmed);
      setScripts((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
      setRenamingId(null);
      showToast(`已重命名为「${updated.name}」`);
    } catch (err: any) {
      showToast(err?.message || '重命名失败', true);
    } finally {
      setRenameBusy(false);
    }
  };

  const handleDeleteScript = async (sc: ShellScript) => {
    if (!window.confirm(`确定删除脚本「${sc.name}」？此操作不可撤销。`)) return;
    try {
      await deleteScript(sc.id);
      setScripts((prev) => prev.filter((item) => item.id !== sc.id));
      showToast(`已删除脚本「${sc.name}」`);
    } catch (err: any) {
      showToast(err?.message || '删除脚本失败', true);
    }
  };

  const handleDownload = async (sc: ShellScript) => {
    try {
      await downloadScriptFile(sc);
    } catch (err: any) {
      showToast(err?.message || '下载脚本失败', true);
    }
  };

  const handleCopyContent = (sc: ShellScript) => {
    navigator.clipboard.writeText(sc.content);
    setCopiedId(sc.id);
    setTimeout(() => setCopiedId(null), 1600);
  };

  /* ---- Handlers: Import & Export ---- */
  const handleLocalFilePicked = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    setImportContent(text);
    if (!importName.trim()) {
      setImportName(file.name.replace(/\.(sh|bash|zsh|txt)$/i, ''));
    }
    e.target.value = '';
  };

  const handleBundleFilePicked = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    setImportBundleText(text);
    e.target.value = '';
  };

  const handleImportSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setImporting(true);
    try {
      if (importMode === 'url') {
        if (!importURL.trim()) {
          throw new Error('请输入脚本链接 URL');
        }
        const res = await importScripts({
          mode: 'url',
          url: importURL.trim(),
          name: importName.trim(),
          description: importDesc.trim(),
          tags: importTags.trim(),
        });
        setScripts((prev) => [...res.scripts, ...prev]);
        showToast(`成功从链接导入 ${res.imported} 个脚本`);
      } else if (importMode === 'file') {
        if (!importContent.trim()) {
          throw new Error('请选择文件或粘贴脚本内容');
        }
        const res = await importScripts({
          mode: 'file',
          name: importName.trim() || 'imported-script',
          description: importDesc.trim(),
          tags: importTags.trim(),
          content: importContent,
        });
        setScripts((prev) => [...res.scripts, ...prev]);
        showToast(`成功导入脚本「${res.scripts[0]?.name}」`);
      } else {
        const parsed = JSON.parse(importBundleText);
        const items = Array.isArray(parsed) ? parsed : parsed?.scripts;
        if (!Array.isArray(items) || items.length === 0) {
          throw new Error('JSON 格式无效：需要包含 scripts 数组或脚本对象数组');
        }
        const res = await importScripts({ mode: 'bundle', scripts: items });
        setScripts((prev) => [...res.scripts, ...prev]);
        showToast(`成功批量导入 ${res.imported} 个脚本`);
      }
      setImportOpen(false);
      setImportURL('');
      setImportName('');
      setImportDesc('');
      setImportTags('');
      setImportContent('');
      setImportBundleText('');
    } catch (err: any) {
      showToast(err?.message || '导入失败', true);
    } finally {
      setImporting(false);
    }
  };

  /* ---- Handlers: Subscriptions ---- */
  const openCreateSubModal = () => {
    setEditingSub(null);
    setSubName('');
    setSubURL('');
    setSubEnabled(true);
    setSubAutoUpdate(true);
    setSubInterval(360);
    setSubModalOpen(true);
  };

  const openEditSubModal = (sub: ScriptSubscription) => {
    setEditingSub(sub);
    setSubName(sub.name);
    setSubURL(sub.url);
    setSubEnabled(sub.enabled);
    setSubAutoUpdate(sub.auto_update);
    setSubInterval(sub.update_interval_min || 360);
    setSubModalOpen(true);
  };

  const handleSaveSub = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!subName.trim() || !subURL.trim()) {
      showToast('请填写订阅名称与订阅链接', true);
      return;
    }
    setSavingSub(true);
    try {
      if (editingSub) {
        const updated = await updateScriptSubscription(editingSub.id, {
          name: subName.trim(),
          url: subURL.trim(),
          enabled: subEnabled,
          auto_update: subAutoUpdate,
          update_interval_min: subInterval,
        });
        setSubscriptions((prev) => prev.map((s) => (s.id === updated.id ? updated : s)));
        showToast(`已更新脚本订阅「${updated.name}」`);
      } else {
        const res = await createScriptSubscription({
          name: subName.trim(),
          url: subURL.trim(),
          enabled: subEnabled,
          auto_update: subAutoUpdate,
          update_interval_min: subInterval,
          sync_now: true,
        });
        await loadAll();
        if (res.sync_error) {
          showToast(`订阅已创建，但首次同步失败: ${res.sync_error}`, true);
        } else {
          showToast(`订阅「${res.subscription.name}」创建并同步完成`);
        }
      }
      setSubModalOpen(false);
    } catch (err: any) {
      showToast(err?.message || '保存订阅失败', true);
    } finally {
      setSavingSub(false);
    }
  };

  const handleSyncOne = async (sub: ScriptSubscription) => {
    setSyncingSubId(sub.id);
    try {
      const res = await syncScriptSubscription(sub.id);
      await loadAll();
      showToast(
        res.subscription.last_status === 'unchanged'
          ? `「${sub.name}」内容无变化`
          : `「${sub.name}」同步成功，共 ${res.script_count} 个脚本`
      );
    } catch (err: any) {
      await loadAll();
      showToast(err?.message || '同步失败', true);
    } finally {
      setSyncingSubId(null);
    }
  };

  const handleSyncAll = async () => {
    setSyncingAll(true);
    try {
      const res = await syncAllScriptSubscriptions();
      await loadAll();
      showToast(`同步完成：成功 ${res.synced} 个，失败 ${res.failed} 个`, res.failed > 0);
    } catch (err: any) {
      showToast(err?.message || '全部同步失败', true);
    } finally {
      setSyncingAll(false);
    }
  };

  const handleDeleteSub = (sub: ScriptSubscription) => {
    setDeletingSub(sub);
  };

  const confirmDeleteSub = async (deleteScripts: boolean) => {
    if (!deletingSub) return;
    const target = deletingSub;
    setDeletingSubPending(true);
    try {
      await deleteScriptSubscription(target.id, deleteScripts);
      setDeletingSub(null);
      await loadAll();
      showToast(`已删除脚本订阅「${target.name}」`);
    } catch (err: any) {
      showToast(err?.message || '删除订阅失败', true);
    } finally {
      setDeletingSubPending(false);
    }
  };

  const editorBackdrop = useModalBackdrop(() => setEditorOpen(false), editorOpen);
  const importBackdrop = useModalBackdrop(() => setImportOpen(false), importOpen);
  const subBackdrop = useModalBackdrop(() => setSubModalOpen(false), subModalOpen);
  const execBackdrop = useModalBackdrop(() => setSelectedExec(null), Boolean(selectedExec));
  const deleteSubBackdrop = useModalBackdrop(
    () => {
      if (!deletingSubPending) setDeletingSub(null);
    },
    Boolean(deletingSub)
  );

  return (
    <div className="space-y-3">
      {/* Toast Notification */}
      {toast && (
        <div
          className={`px-3.5 py-2 rounded-lg border text-xs font-medium flex items-center justify-between gap-2 ${
            toast.isError
              ? 'bg-bad/10 border-bad/25 text-bad'
              : 'bg-ok/10 border-ok/25 text-ok'
          }`}
        >
          <div className="flex items-center gap-2">
            {toast.isError ? <AlertTriangle size={14} /> : <CheckCircle2 size={14} />}
            <span>{toast.text}</span>
          </div>
          <button type="button" onClick={() => setToast(null)} className="opacity-70 hover:opacity-100 cursor-pointer">
            <X size={13} />
          </button>
        </div>
      )}

      {/* Top Navigation & Action Bar */}
      <div className="glass-panel rounded-lg p-2 sm:px-3 sm:py-2 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center space-x-1 overflow-x-auto bg-white/55 dark:bg-white/[0.06] p-0.5 rounded-md border border-slate-200 dark:border-slate-800">
          <button
            type="button"
            onClick={() => setActiveTab('scripts')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'scripts'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <FileCode2 size={13} />
            <span>脚本列表</span>
            <span className="text-2xs font-mono text-slate-400">({scripts.length})</span>
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('subscriptions')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'subscriptions'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Rss size={13} />
            <span>订阅链接</span>
            <span className="text-2xs font-mono text-slate-400">({subscriptions.length})</span>
          </button>
          <button
            type="button"
            onClick={() => setActiveTab('executions')}
            className={`px-3 py-1.5 rounded text-xs transition flex items-center space-x-1.5 whitespace-nowrap cursor-pointer ${
              activeTab === 'executions'
                ? 'bg-white/85 dark:bg-white/15 text-slate-900 dark:text-white shadow-xs font-semibold border border-slate-200/60 dark:border-slate-700/80'
                : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <History size={13} />
            <span>执行记录</span>
            <span className="text-2xs font-mono text-slate-400">({executions.length})</span>
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={loadAll}
            disabled={loading}
            className="glass-btn px-2.5 py-1.5 rounded-md text-xs text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white flex items-center gap-1.5 cursor-pointer"
          >
            <RefreshCw size={13} className={loading ? 'animate-spin text-accent' : ''} />
            <span>刷新</span>
          </button>

          {activeTab === 'scripts' && (
            <>
              <button
                type="button"
                onClick={() => setImportOpen(true)}
                className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1.5 cursor-pointer"
              >
                <Upload size={13} className="text-accent" />
                <span>导入脚本</span>
              </button>
              {scripts.length > 0 && (
                <button
                  type="button"
                  onClick={() => exportScriptsBundle().catch((e) => showToast(e.message, true))}
                  className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1.5 cursor-pointer"
                  title="导出全部脚本为 JSON 备份包"
                >
                  <Download size={13} />
                  <span>导出备份</span>
                </button>
              )}
              <button
                type="button"
                onClick={openCreateModal}
                className="px-3 py-1.5 rounded-md bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer"
              >
                <Plus size={13} />
                <span>新建脚本</span>
              </button>
            </>
          )}

          {activeTab === 'subscriptions' && (
            <>
              {subscriptions.length > 0 && (
                <button
                  type="button"
                  disabled={syncingAll}
                  onClick={handleSyncAll}
                  className="glass-btn px-2.5 py-1.5 rounded-md text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
                >
                  <RefreshCw size={13} className={syncingAll ? 'animate-spin text-accent' : 'text-accent'} />
                  <span>全部立即更新</span>
                </button>
              )}
              <button
                type="button"
                onClick={openCreateSubModal}
                className="px-3 py-1.5 rounded-md bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer"
              >
                <Plus size={13} />
                <span>添加订阅链接</span>
              </button>
            </>
          )}
        </div>
      </div>

      {/* TAB 1: 脚本列表 */}
      {activeTab === 'scripts' && (
        <div className="space-y-3">
          {/* Search & Filter */}
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={sourceFilter}
                onChange={(e) => setSourceFilter(e.target.value)}
                className="px-2.5 py-1.5 glass-input rounded-md text-xs text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                <option value="all">全部来源 ({scripts.length})</option>
                <option value="manual">手动自建</option>
                <option value="import">本地/链接导入</option>
                <option value="subscription">订阅自动同步</option>
                {subscriptions.map((sub) => (
                  <option key={sub.id} value={`sub:${sub.id}`}>
                    订阅：{sub.name}
                  </option>
                ))}
              </select>
            </div>

            <div className="relative w-full sm:w-64">
              <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索脚本名称、标签或内容..."
                className="w-full pl-8 pr-7 py-1.5 glass-input rounded-md text-xs text-slate-900 dark:text-white"
              />
              {searchQuery && (
                <button
                  type="button"
                  onClick={() => setSearchQuery('')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 cursor-pointer"
                >
                  <X size={12} />
                </button>
              )}
            </div>
          </div>

          {filteredScripts.length === 0 ? (
            <div className="glass-modal rounded-lg p-10 text-center space-y-3">
              <FileCode2 size={28} className="mx-auto text-slate-400" />
              <div className="text-sm font-semibold text-slate-800 dark:text-slate-200">
                {scripts.length === 0 ? '脚本库暂无 Shell 脚本' : '未找到匹配的脚本'}
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 max-w-md mx-auto">
                您可以手动编写常用运维脚本、从本地 `.sh` 文件或远程 URL 导入，或添加自动更新的脚本订阅链接。
              </p>
              <div className="flex items-center justify-center gap-2 pt-1">
                <button
                  type="button"
                  onClick={openCreateModal}
                  className="px-3.5 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer"
                >
                  <Plus size={13} />
                  <span>新建脚本</span>
                </button>
                <button
                  type="button"
                  onClick={() => setImportOpen(true)}
                  className="glass-btn px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1.5 cursor-pointer"
                >
                  <Upload size={13} />
                  <span>导入脚本</span>
                </button>
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
              {filteredScripts.map((sc) => {
                const badge = SOURCE_BADGE[sc.source_type] || SOURCE_BADGE.manual;
                const lineCount = sc.content ? sc.content.split('\n').length : 0;
                const isRenaming = renamingId === sc.id;

                return (
                  <div
                    key={sc.id}
                    className="glass-panel rounded-lg p-4 flex flex-col justify-between gap-3"
                  >
                    <div className="space-y-2 min-w-0">
                      {/* Title + Inline Rename */}
                      <div className="flex items-start justify-between gap-2">
                        {isRenaming ? (
                          <div className="flex items-center gap-1.5 flex-1 min-w-0">
                            <input
                              type="text"
                              value={renameValue}
                              onChange={(e) => setRenameValue(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') submitInlineRename(sc.id);
                                if (e.key === 'Escape') setRenamingId(null);
                              }}
                              autoFocus
                              className="flex-1 min-w-0 px-2 py-1 glass-input rounded text-xs font-semibold text-slate-900 dark:text-white"
                            />
                            <button
                              type="button"
                              disabled={renameBusy}
                              onClick={() => submitInlineRename(sc.id)}
                              className="p-1 rounded bg-ok/15 text-ok hover:bg-ok/25 cursor-pointer"
                              title="确认重命名"
                            >
                              <Check size={13} />
                            </button>
                            <button
                              type="button"
                              onClick={() => setRenamingId(null)}
                              className="p-1 rounded bg-slate-200/70 dark:bg-slate-800 text-slate-500 cursor-pointer"
                              title="取消"
                            >
                              <X size={13} />
                            </button>
                          </div>
                        ) : (
                          <div className="flex items-center gap-1.5 min-w-0 flex-1">
                            <h4
                              className="text-sm font-semibold text-slate-900 dark:text-white truncate"
                              title={sc.name}
                            >
                              {sc.name}
                            </h4>
                            <button
                              type="button"
                              onClick={() => startInlineRename(sc)}
                              className="p-1 rounded text-slate-400 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition shrink-0 cursor-pointer"
                              title="重命名脚本"
                            >
                              <Pencil size={12} />
                            </button>
                          </div>
                        )}

                        <span className={`text-2xs px-1.5 py-0.5 rounded-sm border shrink-0 font-medium ${badge.cls}`}>
                          {sc.source_type === 'subscription' && sc.subscription_id && subNameMap[sc.subscription_id]
                            ? `订阅 · ${subNameMap[sc.subscription_id]}`
                            : badge.label}
                        </span>
                      </div>

                      {sc.description && (
                        <p className="text-xs text-slate-600 dark:text-slate-300 line-clamp-2 leading-relaxed">
                          {sc.description}
                        </p>
                      )}

                      {sc.tags && (
                        <div className="flex flex-wrap gap-1">
                          {sc.tags
                            .split(/[,，]/)
                            .map((t) => t.trim())
                            .filter(Boolean)
                            .map((tag) => (
                              <span
                                key={tag}
                                className="text-2xs px-1.5 py-0.5 rounded bg-white/55 dark:bg-white/[0.06] border border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-300"
                              >
                                {tag}
                              </span>
                            ))}
                        </div>
                      )}

                      {/* Code Preview */}
                      <pre className="p-2.5 rounded-md bg-slate-950/90 text-slate-300 font-mono text-2xs overflow-hidden max-h-24 leading-relaxed border border-slate-800/80">
                        {sc.content.split('\n').slice(0, 5).join('\n')}
                      </pre>

                      <div className="flex items-center justify-between text-2xs text-slate-500 dark:text-slate-400 font-mono">
                        <span>{lineCount} 行 · {sc.content.length} B</span>
                        <span>更新于 {formatRelativeTime(sc.updated_at)}</span>
                      </div>
                    </div>

                    {/* Action Bar */}
                    <div className="pt-2 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between gap-2">
                      <button
                        type="button"
                        onClick={() => {
                          setRunningScript(sc);
                          setRunModalOpen(true);
                        }}
                        className="px-3 py-1.5 rounded-md bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer"
                      >
                        <Play size={12} />
                        <span>在节点运行</span>
                      </button>

                      <div className="flex items-center gap-1">
                        <button
                          type="button"
                          onClick={() => handleCopyContent(sc)}
                          className="p-1.5 rounded-md text-slate-500 dark:text-slate-300 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="复制脚本内容"
                        >
                          {copiedId === sc.id ? <Check size={14} className="text-ok" /> : <Copy size={14} />}
                        </button>
                        <button
                          type="button"
                          onClick={() => handleDownload(sc)}
                          className="p-1.5 rounded-md text-slate-500 dark:text-slate-300 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="下载为 .sh 文件"
                        >
                          <Download size={14} />
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditModal(sc)}
                          className="p-1.5 rounded-md text-slate-500 dark:text-slate-300 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="编辑脚本"
                        >
                          <Edit2 size={14} />
                        </button>
                        <button
                          type="button"
                          onClick={() => handleDeleteScript(sc)}
                          className="p-1.5 rounded-md text-slate-500 dark:text-slate-300 hover:text-bad hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                          title="删除脚本"
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* TAB 2: 订阅链接 */}
      {activeTab === 'subscriptions' && (
        <div className="space-y-3">
          {subscriptions.length === 0 ? (
            <div className="glass-modal rounded-lg p-10 text-center space-y-3">
              <Rss size={28} className="mx-auto text-slate-400" />
              <div className="text-sm font-semibold text-slate-800 dark:text-slate-200">
                暂无脚本订阅链接
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 max-w-md mx-auto">
                添加 Raw .sh、GitHub 仓库目录或 JSON 清单链接，按周期自动同步脚本。
              </p>
              <button
                type="button"
                onClick={openCreateSubModal}
                className="px-3.5 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold inline-flex items-center gap-1.5 cursor-pointer"
              >
                <Plus size={13} />
                <span>添加订阅链接</span>
              </button>
            </div>
          ) : (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
              {subscriptions.map((sub) => {
                const isSyncing = syncingSubId === sub.id;
                return (
                  <div key={sub.id} className="glass-panel rounded-lg p-4 space-y-3">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0 space-y-1">
                        <div className="flex items-center gap-2 flex-wrap">
                          <h4 className="text-sm font-semibold text-slate-900 dark:text-white truncate">
                            {sub.name}
                          </h4>
                          <span
                            className={`text-2xs px-1.5 py-0.5 rounded-sm border font-medium ${
                              !sub.enabled
                                ? 'text-slate-400 border-slate-200 dark:border-slate-700'
                                : sub.last_status === 'error'
                                ? 'text-bad border-bad/25 bg-bad/10'
                                : sub.last_status === 'ok' || sub.last_status === 'unchanged'
                                ? 'text-ok border-ok/25 bg-ok/10'
                                : 'text-slate-500 border-slate-200 dark:border-slate-700'
                            }`}
                          >
                            {!sub.enabled
                              ? '已停用'
                              : sub.last_status === 'ok'
                              ? '同步成功'
                              : sub.last_status === 'unchanged'
                              ? '已是最新'
                              : sub.last_status === 'error'
                              ? '同步异常'
                              : '待同步'}
                          </span>
                          {sub.auto_update && sub.enabled && (
                            <span className="text-2xs px-1.5 py-0.5 rounded-sm border border-accent/25 bg-accent/10 text-accent font-medium">
                              每 {sub.update_interval_min >= 60 ? `${(sub.update_interval_min / 60).toFixed(sub.update_interval_min % 60 === 0 ? 0 : 1)} 小时` : `${sub.update_interval_min} 分钟`}自动更新
                            </span>
                          )}
                        </div>
                        <div className="text-2xs font-mono text-slate-500 dark:text-slate-400 break-all flex items-center gap-1">
                          <Link2 size={11} className="shrink-0" />
                          <span>{sub.url}</span>
                        </div>
                      </div>

                      <span className="text-xs font-mono font-semibold text-slate-700 dark:text-slate-200 shrink-0">
                        {sub.script_count} 个脚本
                      </span>
                    </div>

                    {sub.last_error && (
                      <div className="px-2.5 py-1.5 rounded bg-bad/10 border border-bad/25 text-2xs text-bad break-all">
                        {sub.last_error}
                      </div>
                    )}

                    <div className="pt-2 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between gap-2 text-2xs text-slate-500 dark:text-slate-400">
                      <span className="flex items-center gap-1">
                        <Clock size={11} />
                        <span>上次同步: {formatRelativeTime(sub.last_sync_at)}</span>
                      </span>

                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => {
                            setSourceFilter(`sub:${sub.id}`);
                            setActiveTab('scripts');
                          }}
                          className="px-2 py-1 rounded bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-200 cursor-pointer"
                        >
                          查看脚本
                        </button>
                        <button
                          type="button"
                          disabled={isSyncing}
                          onClick={() => handleSyncOne(sub)}
                          className="px-2.5 py-1 rounded bg-accent/10 hover:bg-accent/20 border border-accent/25 text-accent font-medium flex items-center gap-1 cursor-pointer disabled:opacity-50"
                        >
                          <RefreshCw size={11} className={isSyncing ? 'animate-spin' : ''} />
                          <span>{isSyncing ? '同步中' : '立即更新'}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditSubModal(sub)}
                          className="p-1.5 rounded text-slate-500 hover:text-accent hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
                          title="编辑订阅"
                        >
                          <Edit2 size={13} />
                        </button>
                        <button
                          type="button"
                          onClick={() => handleDeleteSub(sub)}
                          className="p-1.5 rounded text-slate-500 hover:text-bad hover:bg-slate-100 dark:hover:bg-slate-800 cursor-pointer"
                          title="删除订阅"
                        >
                          <Trash2 size={13} />
                        </button>
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* TAB 3: 执行记录 */}
      {activeTab === 'executions' && (
        <div className="glass-panel rounded-lg overflow-hidden">
          {executions.length === 0 ? (
            <div className="p-10 text-center space-y-2">
              <Terminal size={28} className="mx-auto text-slate-400" />
              <div className="text-sm font-semibold text-slate-800 dark:text-slate-200">暂无执行记录</div>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                在指定 VPS 节点运行脚本后，输出结果与状态将保留在此处。
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-slate-200 dark:border-slate-800 text-slate-500 dark:text-slate-400">
                  <tr>
                    <th className="py-2.5 px-4 font-medium">脚本名称</th>
                    <th className="py-2.5 px-4 font-medium">目标节点</th>
                    <th className="py-2.5 px-4 font-medium">通道</th>
                    <th className="py-2.5 px-4 font-medium">状态</th>
                    <th className="py-2.5 px-4 font-medium">耗时</th>
                    <th className="py-2.5 px-4 font-medium">时间</th>
                    <th className="py-2.5 px-4 font-medium text-right">输出</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200/70 dark:divide-slate-800/70">
                  {executions.map((ex) => (
                    <tr key={ex.id} className="hover:bg-white/40 dark:hover:bg-white/[0.03]">
                      <td className="py-2.5 px-4 font-medium text-slate-900 dark:text-white">
                        {ex.script_name}
                        {ex.args && (
                          <span className="ml-1.5 text-2xs font-mono text-slate-400">({ex.args})</span>
                        )}
                      </td>
                      <td className="py-2.5 px-4 text-slate-700 dark:text-slate-300">{ex.server_name}</td>
                      <td className="py-2.5 px-4 font-mono text-2xs text-slate-500 uppercase">{ex.channel}</td>
                      <td className="py-2.5 px-4">
                        <span
                          className={`inline-flex items-center gap-1 text-2xs font-medium ${
                            ex.status === 'success' ? 'text-ok' : 'text-bad'
                          }`}
                        >
                          {ex.status === 'success' ? <CheckCircle2 size={12} /> : <AlertTriangle size={12} />}
                          <span>{ex.status === 'success' ? '成功 (0)' : `失败 (${ex.exit_code})`}</span>
                        </span>
                      </td>
                      <td className="py-2.5 px-4 font-mono text-2xs text-slate-500">{ex.duration_ms}ms</td>
                      <td className="py-2.5 px-4 text-2xs text-slate-500">{formatRelativeTime(ex.created_at, '从未')}</td>
                      <td className="py-2.5 px-4 text-right">
                        <button
                          type="button"
                          onClick={() => setSelectedExec(ex)}
                          className="px-2.5 py-1 rounded bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-slate-700 text-2xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer"
                        >
                          查看输出
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {/* Modal 1: Create / Edit Script */}
      {editorOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          {...editorBackdrop}
        >
          <form
            onSubmit={handleSaveScript}
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-2xl glass-modal rounded-xl overflow-hidden flex flex-col max-h-[90vh]"
          >
            <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                {editingScript ? `编辑脚本 · ${editingScript.name}` : '新建 Shell 脚本'}
              </h3>
              <button
                type="button"
                onClick={() => setEditorOpen(false)}
                className="p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>

            <div className="p-5 overflow-y-auto space-y-3.5">
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="text-xs font-medium text-slate-700 dark:text-slate-300">脚本名称 *</label>
                  <input
                    type="text"
                    required
                    value={formName}
                    onChange={(e) => setFormName(e.target.value)}
                    placeholder="例如: 开启 BBR 拥塞控制"
                    className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-xs font-medium text-slate-700 dark:text-slate-300">标签 (逗号分隔)</label>
                  <input
                    type="text"
                    value={formTags}
                    onChange={(e) => setFormTags(e.target.value)}
                    placeholder="例如: 网络, 优化"
                    className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">备注说明 (可选)</label>
                <input
                  type="text"
                  value={formDesc}
                  onChange={(e) => setFormDesc(e.target.value)}
                  placeholder="简要说明脚本用途或注意事项"
                  className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                />
              </div>

              <div className="space-y-1">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">Shell 脚本内容 *</label>
                <textarea
                  required
                  rows={12}
                  value={formContent}
                  onChange={(e) => setFormContent(e.target.value)}
                  placeholder="#!/usr/bin/env bash&#10;echo 'Hello QY-DASH'"
                  className="w-full p-3 rounded-lg bg-slate-950 text-slate-100 border border-slate-800 font-mono text-xs leading-relaxed focus:outline-none focus:border-accent"
                />
              </div>
            </div>

            <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={() => setEditorOpen(false)}
                className="px-3.5 py-1.5 rounded-lg glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={savingScript}
                className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                {savingScript && <Loader2 size={12} className="animate-spin" />}
                <span>保存脚本</span>
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Modal 2: Import Scripts */}
      {importOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          {...importBackdrop}
        >
          <form
            onSubmit={handleImportSubmit}
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-xl glass-modal rounded-xl overflow-hidden flex flex-col max-h-[90vh]"
          >
            <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">导入脚本</h3>
              <button
                type="button"
                onClick={() => setImportOpen(false)}
                className="p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>

            <div className="p-5 overflow-y-auto space-y-4">
              <div className="flex items-center gap-1 bg-white/55 dark:bg-white/[0.06] p-1 rounded-lg border border-slate-200 dark:border-slate-800 text-xs">
                {(
                  [
                    ['file', '上传 .sh 文件'],
                    ['url', '从 URL 导入'],
                    ['bundle', '批量导入 JSON'],
                  ] as const
                ).map(([m, label]) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setImportMode(m)}
                    className={`flex-1 py-1.5 rounded-md font-medium transition cursor-pointer ${
                      importMode === m
                        ? 'bg-white/90 dark:bg-white/15 text-slate-900 dark:text-white shadow-xs'
                        : 'text-slate-500 dark:text-slate-400'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>

              {importMode === 'url' && (
                <div className="space-y-3">
                  <div className="space-y-1">
                    <label className="text-xs font-medium text-slate-700 dark:text-slate-300">脚本 URL *</label>
                    <input
                      type="url"
                      required
                      value={importURL}
                      onChange={(e) => setImportURL(e.target.value)}
                      placeholder="https://raw.githubusercontent.com/.../script.sh"
                      className="w-full px-3 py-1.5 glass-input rounded-lg text-xs font-mono text-slate-900 dark:text-white"
                    />
                    <p className="text-2xs text-slate-500 dark:text-slate-400">
                      支持 Raw 链接及 GitHub 文件链接（自动转换为 raw 下载）；如需持续同步更新，推荐使用「订阅链接」功能。
                    </p>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div className="space-y-1">
                      <label className="text-xs font-medium text-slate-700 dark:text-slate-300">
                        自定义名称 (留空自动提取文件名)
                      </label>
                      <input
                        type="text"
                        value={importName}
                        onChange={(e) => setImportName(e.target.value)}
                        className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className="text-xs font-medium text-slate-700 dark:text-slate-300">标签 (可选)</label>
                      <input
                        type="text"
                        value={importTags}
                        onChange={(e) => setImportTags(e.target.value)}
                        className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                      />
                    </div>
                  </div>
                </div>
              )}

              {importMode === 'file' && (
                <div className="space-y-3">
                  <div className="flex items-center justify-between">
                    <span className="text-xs font-medium text-slate-700 dark:text-slate-300">选择本地脚本文件</span>
                    <button
                      type="button"
                      onClick={() => fileInputRef.current?.click()}
                      className="px-2.5 py-1 rounded-md glass-btn text-xs font-medium text-accent flex items-center gap-1.5 cursor-pointer"
                    >
                      <FileUp size={13} />
                      <span>选择 .sh 文件</span>
                    </button>
                    <input
                      ref={fileInputRef}
                      type="file"
                      accept=".sh,.bash,.zsh,.txt"
                      onChange={handleLocalFilePicked}
                      className="hidden"
                    />
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div className="space-y-1">
                      <label className="text-xs font-medium text-slate-700 dark:text-slate-300">脚本名称</label>
                      <input
                        type="text"
                        value={importName}
                        onChange={(e) => setImportName(e.target.value)}
                        placeholder="自动读取文件名"
                        className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                      />
                    </div>
                    <div className="space-y-1">
                      <label className="text-xs font-medium text-slate-700 dark:text-slate-300">标签 (可选)</label>
                      <input
                        type="text"
                        value={importTags}
                        onChange={(e) => setImportTags(e.target.value)}
                        className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                      />
                    </div>
                  </div>
                  <textarea
                    rows={8}
                    value={importContent}
                    onChange={(e) => setImportContent(e.target.value)}
                    placeholder="选择文件后将在此预览内容，或直接粘贴脚本..."
                    className="w-full p-2.5 rounded-lg bg-slate-950 text-slate-100 border border-slate-800 font-mono text-xs leading-relaxed"
                  />
                </div>
              )}

              {importMode === 'bundle' && (
                <div className="space-y-3">
                  <div className="flex items-center justify-between">
                    <span className="text-xs font-medium text-slate-700 dark:text-slate-300">
                      导入导出的 JSON 备份包
                    </span>
                    <button
                      type="button"
                      onClick={() => bundleInputRef.current?.click()}
                      className="px-2.5 py-1 rounded-md glass-btn text-xs font-medium text-accent flex items-center gap-1.5 cursor-pointer"
                    >
                      <FileUp size={13} />
                      <span>选择 JSON 文件</span>
                    </button>
                    <input
                      ref={bundleInputRef}
                      type="file"
                      accept=".json"
                      onChange={handleBundleFilePicked}
                      className="hidden"
                    />
                  </div>
                  <textarea
                    rows={9}
                    value={importBundleText}
                    onChange={(e) => setImportBundleText(e.target.value)}
                    placeholder='{"scripts": [{"name": "example", "content": "#!/bin/sh\necho ok"}]}'
                    className="w-full p-2.5 rounded-lg bg-slate-950 text-slate-100 border border-slate-800 font-mono text-xs leading-relaxed"
                  />
                </div>
              )}
            </div>

            <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={() => setImportOpen(false)}
                className="px-3.5 py-1.5 rounded-lg glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={importing}
                className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                {importing && <Loader2 size={12} className="animate-spin" />}
                <span>开始导入</span>
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Modal 3: Create / Edit Subscription */}
      {subModalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          {...subBackdrop}
        >
          <form
            onSubmit={handleSaveSub}
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-lg glass-modal rounded-xl overflow-hidden flex flex-col"
          >
            <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                {editingSub ? `编辑订阅 · ${editingSub.name}` : '添加脚本订阅链接'}
              </h3>
              <button
                type="button"
                onClick={() => setSubModalOpen(false)}
                className="p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>

            <div className="p-5 space-y-3.5">
              <div className="space-y-1">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">订阅名称 *</label>
                <input
                  type="text"
                  required
                  value={subName}
                  onChange={(e) => setSubName(e.target.value)}
                  placeholder="例如: 常用运维工具集"
                  className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                />
              </div>

              <div className="space-y-1">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">订阅链接 URL *</label>
                <input
                  type="url"
                  required
                  value={subURL}
                  onChange={(e) => setSubURL(e.target.value)}
                  placeholder="https://github.com/user/repo/tree/main/scripts 或 Raw/JSON URL"
                  className="w-full px-3 py-1.5 glass-input rounded-lg text-xs font-mono text-slate-900 dark:text-white"
                />
                <p className="text-2xs text-slate-500 dark:text-slate-400">
                  支持 Raw .sh、GitHub 目录或 JSON 清单；更新时保留自定义重命名。
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                <div className="space-y-1">
                  <label className="text-xs font-medium text-slate-700 dark:text-slate-300">自动更新周期</label>
                  <select
                    value={subInterval}
                    onChange={(e) => setSubInterval(Number(e.target.value))}
                    className="w-full px-3 py-1.5 glass-input rounded-lg text-xs text-slate-900 dark:text-white"
                  >
                    <option value={15}>每 15 分钟</option>
                    <option value={60}>每 1 小时</option>
                    <option value={360}>每 6 小时 (默认)</option>
                    <option value={720}>每 12 小时</option>
                    <option value={1440}>每 24 小时</option>
                  </select>
                </div>

                <div className="flex flex-col justify-end gap-2 pb-1">
                  <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={subEnabled}
                      onChange={(e) => setSubEnabled(e.target.checked)}
                      className="rounded border-slate-300 dark:border-slate-700 text-accent"
                    />
                    <span>启用订阅</span>
                  </label>
                  <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={subAutoUpdate}
                      onChange={(e) => setSubAutoUpdate(e.target.checked)}
                      className="rounded border-slate-300 dark:border-slate-700 text-accent"
                    />
                    <span>开启后台定时自动更新</span>
                  </label>
                </div>
              </div>
            </div>

            <div className="px-5 py-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={() => setSubModalOpen(false)}
                className="px-3.5 py-1.5 rounded-lg glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={savingSub}
                className="px-4 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                {savingSub && <Loader2 size={12} className="animate-spin" />}
                <span>{editingSub ? '保存修改' : '添加并同步'}</span>
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Modal 4: Execution Output Viewer */}
      {selectedExec && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          {...execBackdrop}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-3xl glass-modal rounded-xl overflow-hidden flex flex-col max-h-[88vh]"
          >
            <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <div className="min-w-0">
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white truncate">
                  {selectedExec.script_name} @ {selectedExec.server_name}
                </h3>
                <p className="text-2xs text-slate-500 font-mono mt-0.5">
                  通道: {selectedExec.channel.toUpperCase()} · Exit {selectedExec.exit_code} · {selectedExec.duration_ms}ms ·{' '}
                  {new Date(selectedExec.created_at).toLocaleString()}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setSelectedExec(null)}
                className="p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
              >
                <X size={16} />
              </button>
            </div>
            <div className="p-4 overflow-y-auto bg-slate-950">
              <pre className="text-xs font-mono text-slate-200 whitespace-pre-wrap break-all leading-relaxed">
                {selectedExec.output?.trim() ? selectedExec.output : '(无标准输出)'}
              </pre>
            </div>
          </div>
        </div>
      )}

      {/* Modal 5: Delete Script Subscription Confirm */}
      {deletingSub && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 glass-backdrop"
          {...deleteSubBackdrop}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-md glass-modal rounded-xl p-5 space-y-4"
            role="dialog"
            aria-modal="true"
          >
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-center gap-2">
                <AlertTriangle size={18} className="text-warn shrink-0" />
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                  删除脚本订阅「{deletingSub.name}」
                </h3>
              </div>
              <button
                type="button"
                disabled={deletingSubPending}
                onClick={() => setDeletingSub(null)}
                className="p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer"
                aria-label="取消删除"
              >
                <X size={16} />
              </button>
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
              请选择是否一并删除该订阅已同步到本地的脚本文件：
            </p>
            <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
              <button
                type="button"
                disabled={deletingSubPending}
                onClick={() => setDeletingSub(null)}
                className="px-3 py-1.5 rounded-lg glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 cursor-pointer disabled:opacity-50"
              >
                取消
              </button>
              <button
                type="button"
                disabled={deletingSubPending}
                onClick={() => confirmDeleteSub(false)}
                className="px-3 py-1.5 rounded-lg glass-btn text-xs font-semibold text-slate-800 dark:text-slate-100 border border-slate-300 dark:border-slate-700 cursor-pointer disabled:opacity-50"
              >
                仅删除订阅（保留脚本）
              </button>
              <button
                type="button"
                disabled={deletingSubPending}
                onClick={() => confirmDeleteSub(true)}
                className="px-3 py-1.5 rounded-lg bg-bad hover:bg-bad/85 text-white text-xs font-semibold flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
              >
                {deletingSubPending && <Loader2 size={12} className="animate-spin" />}
                <span>连同删除关联脚本</span>
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Modal 6: Run Script on Target VPS */}
      <RunScriptModal
        isOpen={runModalOpen}
        onClose={() => setRunModalOpen(false)}
        servers={servers}
        initialScript={runningScript}
        scripts={scripts}
        onExecuted={(exec) => {
          setExecutions((prev) => [exec, ...prev]);
        }}
      />
    </div>
  );
};
