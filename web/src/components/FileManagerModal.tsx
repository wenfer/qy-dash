import React, { useState, useEffect, useCallback, useRef } from 'react';
import {
  X,
  Folder,
  File as FileIcon,
  Link2,
  RefreshCw,
  Upload,
  Download,
  EyeOff,
  Eye,
  CornerLeftUp,
  ArrowUpCircle,
  FilePlus,
  FolderPlus,
  Pencil,
  Trash2,
  ArrowLeft,
  Save,
} from 'lucide-react';
import { FileEntry, ServerWithStats } from '../types';
import {
  ApiError,
  buildFileDownloadURL,
  createFileDownloadTicket,
  createServerDirectory,
  createServerFile,
  deleteServerFile,
  listServerFiles,
  readServerFileContent,
  renameServerFile,
  saveServerFileContent,
  uploadServerFile,
  UploadTaskHandle,
} from '../utils/api';
import { formatBytes, isServerOnline } from '../utils/format';
import { confirmAction, showToast } from '../utils/feedback';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface FileManagerModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  onUpgradeAgent?: (item: ServerWithStats) => void;
}

interface ActiveUploadState {
  name: string;
  loaded: number;
  total: number;
  handle: UploadTaskHandle;
}

interface EditorState {
  path: string;
  name: string;
  originalContent: string;
  content: string;
  saving: boolean;
}

function joinRemotePath(dir: string, name: string): string {
  if (!dir || dir === '/') return `/${name}`;
  if (dir.includes('\\') && !dir.includes('/')) {
    return `${dir.replace(/\\+$/, '')}\\${name}`;
  }
  return `${dir.replace(/\/+$/, '')}/${name}`;
}

function parentRemotePath(dir: string): string {
  if (!dir || dir === '/') return '/';
  if (dir.includes('\\') && !dir.includes('/')) {
    const trimmed = dir.replace(/\\+$/, '');
    const idx = trimmed.lastIndexOf('\\');
    if (idx <= 2) return trimmed.slice(0, 3);
    return trimmed.slice(0, idx);
  }
  const cleaned = dir.replace(/\/+$/, '');
  const idx = cleaned.lastIndexOf('/');
  if (idx <= 0) return '/';
  return cleaned.slice(0, idx);
}

function splitBreadcrumbs(dir: string): Array<{ label: string; path: string }> {
  if (!dir || dir === '/') return [{ label: '/', path: '/' }];
  if (dir.includes('\\') && !dir.includes('/')) {
    const parts = dir.split('\\').filter(Boolean);
    const acc: Array<{ label: string; path: string }> = [];
    parts.forEach((p, idx) => {
      const path = idx === 0 ? `${p}\\` : `${acc[idx - 1].path.replace(/\\+$/, '')}\\${p}`;
      acc.push({ label: p, path });
    });
    return acc;
  }
  const segments = dir.split('/').filter(Boolean);
  const crumbs: Array<{ label: string; path: string }> = [{ label: '/', path: '/' }];
  let cur = '';
  for (const seg of segments) {
    cur += `/${seg}`;
    crumbs.push({ label: seg, path: cur });
  }
  return crumbs;
}

function formatModTime(unixSec: number): string {
  if (!unixSec) return '-';
  const d = new Date(unixSec * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export const FileManagerModal: React.FC<FileManagerModalProps> = ({
  isOpen,
  onClose,
  item,
  onUpgradeAgent,
}) => {
  const [currentPath, setCurrentPath] = useState('');
  const [editingPath, setEditingPath] = useState(false);
  const [pathInput, setPathInput] = useState('');
  const [showHidden, setShowHidden] = useState(false);
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [truncated, setTruncated] = useState(false);
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [needsUpgrade, setNeedsUpgrade] = useState(false);
  const [uploadState, setUploadState] = useState<ActiveUploadState | null>(null);
  const [createMode, setCreateMode] = useState<'file' | 'dir' | null>(null);
  const [createName, setCreateName] = useState('');
  const [creating, setCreating] = useState(false);
  const [renamingName, setRenamingName] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState('');
  const [renaming, setRenaming] = useState(false);
  const [deletingName, setDeletingName] = useState<string | null>(null);
  const [editorState, setEditorState] = useState<EditorState | null>(null);
  const [openingEditor, setOpeningEditor] = useState<string | null>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const uploadRef = useRef<ActiveUploadState | null>(null);
  uploadRef.current = uploadState;
  const editorRef = useRef<EditorState | null>(null);
  editorRef.current = editorState;

  const confirmDiscardEditor = useCallback(async (): Promise<boolean> => {
    const ed = editorRef.current;
    if (!ed || ed.content === ed.originalContent) return true;
    return confirmAction({
      title: '放弃修改',
      message: `确定放弃对 "${ed.name}" 的未保存修改？`,
      confirmLabel: '放弃',
      cancelLabel: '取消',
      destructive: true,
    });
  }, []);

  const requestClose = useCallback(async () => {
    if (!(await confirmDiscardEditor())) return;
    onClose();
  }, [confirmDiscardEditor, onClose]);

  const backdropProps = useModalBackdrop(requestClose, isOpen);

  const server = item?.server;
  const online = server ? isServerOnline(server) : false;
  const noTunnel = Boolean(server?.stealth_report && server?.stealth_no_tunnel);

  const loadDirectory = useCallback(
    async (targetPath: string, hidden: boolean) => {
      if (!server || !online || noTunnel) return;
      setLoading(true);
      setErrorMsg(null);
      setNeedsUpgrade(false);
      try {
        const res = await listServerFiles(server.id, targetPath, hidden);
        setCurrentPath(res.path || res.home || '/');
        setPathInput(res.path || res.home || '/');
        setEntries(Array.isArray(res.entries) ? res.entries : []);
        setTruncated(Boolean(res.truncated));
      } catch (err: any) {
        if (err instanceof ApiError && err.code === 'agent_upgrade_required') {
          setNeedsUpgrade(true);
          setErrorMsg('当前节点探针版本不支持文件管理');
        } else {
          setErrorMsg(err?.message || '读取目录失败');
        }
      } finally {
        setLoading(false);
      }
    },
    [server, online, noTunnel]
  );

  useEffect(() => {
    if (!isOpen || !item) {
      uploadRef.current?.handle.cancel();
      setUploadState(null);
      setCurrentPath('');
      setEditingPath(false);
      setEntries([]);
      setTruncated(false);
      setErrorMsg(null);
      setNeedsUpgrade(false);
      setCreateMode(null);
      setCreateName('');
      setRenamingName(null);
      setRenameValue('');
      setDeletingName(null);
      setEditorState(null);
      setOpeningEditor(null);
      return;
    }
    if (online && !noTunnel) {
      loadDirectory('', showHidden);
    }
  }, [isOpen, item?.server.id]);

  const handleToggleHidden = () => {
    const next = !showHidden;
    setShowHidden(next);
    if (online && !noTunnel) {
      loadDirectory(currentPath, next);
    }
  };

  const handleJumpPath = (e: React.FormEvent) => {
    e.preventDefault();
    const target = pathInput.trim();
    if (!target) return;
    setEditingPath(false);
    loadDirectory(target, showHidden);
  };

  const handleDownload = async (entry: FileEntry) => {
    if (!server) return;
    try {
      const fullPath = joinRemotePath(currentPath, entry.name);
      const { ticket } = await createFileDownloadTicket(server.id, fullPath);
      const url = buildFileDownloadURL(server.id, ticket);
      const a = document.createElement('a');
      a.href = url;
      a.download = entry.name;
      a.style.display = 'none';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
    } catch (err: any) {
      showToast(err?.message || '下载失败', 'error');
    }
  };

  const startUploadFile = async (file: File, overwrite: boolean) => {
    if (!server || !currentPath) return;
    const handle = uploadServerFile(server.id, currentPath, file, overwrite, (loaded, total) => {
      setUploadState((prev) => (prev && prev.name === file.name ? { ...prev, loaded, total } : prev));
    });
    const nextState: ActiveUploadState = {
      name: file.name,
      loaded: 0,
      total: file.size,
      handle,
    };
    setUploadState(nextState);
    try {
      await handle.promise;
      setUploadState(null);
      await loadDirectory(currentPath, showHidden);
    } catch (err: any) {
      setUploadState(null);
      if (err instanceof ApiError && err.code === 'already_exists' && !overwrite) {
        const confirmed = await confirmAction({
          title: '文件已存在',
          message: `"${file.name}" 已存在，是否覆盖？`,
          confirmLabel: '覆盖',
          cancelLabel: '取消',
          destructive: true,
        });
        if (confirmed) {
          await startUploadFile(file, true);
        }
        return;
      }
      if (err instanceof ApiError && err.code === 'canceled') {
        return;
      }
      showToast(err?.message || '上传失败', 'error');
    }
  };

  const handleFilesSelected = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files ? Array.from(e.target.files) : [];
    e.target.value = '';
    if (files.length === 0) return;
    for (const file of files) {
      await startUploadFile(file, false);
    }
  };

  const handleMutationError = (err: any, fallback: string) => {
    if (err instanceof ApiError && err.code === 'agent_upgrade_required') {
      setNeedsUpgrade(true);
      setErrorMsg(err.message || '当前节点探针版本不支持文件管理');
      return;
    }
    showToast(err?.message || fallback, 'error');
  };

  const handleOpenCreate = (mode: 'file' | 'dir') => {
    setRenamingName(null);
    setCreateMode(mode);
    setCreateName('');
  };

  const handleSubmitCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!server || !currentPath || !createMode) return;
    const trimmed = createName.trim();
    if (!trimmed) return;
    setCreating(true);
    try {
      if (createMode === 'file') {
        await createServerFile(server.id, currentPath, trimmed);
      } else {
        await createServerDirectory(server.id, currentPath, trimmed);
      }
      setCreateMode(null);
      setCreateName('');
      await loadDirectory(currentPath, showHidden);
    } catch (err: any) {
      handleMutationError(err, createMode === 'file' ? '创建文件失败' : '创建文件夹失败');
    } finally {
      setCreating(false);
    }
  };

  const handleStartRename = (entry: FileEntry) => {
    setCreateMode(null);
    setRenamingName(entry.name);
    setRenameValue(entry.name);
  };

  const handleSubmitRename = async (e: React.FormEvent, entry: FileEntry) => {
    e.preventDefault();
    if (!server || !currentPath) return;
    const nextName = renameValue.trim();
    if (!nextName || nextName === entry.name) {
      setRenamingName(null);
      return;
    }
    setRenaming(true);
    try {
      await renameServerFile(server.id, joinRemotePath(currentPath, entry.name), nextName);
      setRenamingName(null);
      await loadDirectory(currentPath, showHidden);
    } catch (err: any) {
      handleMutationError(err, '重命名失败');
    } finally {
      setRenaming(false);
    }
  };

  const handleDelete = async (entry: FileEntry) => {
    if (!server || !currentPath) return;
    const isDir = entry.type === 'dir';
    const confirmed = await confirmAction({
      title: isDir ? '删除文件夹' : '删除文件',
      message: isDir
        ? `确定删除文件夹 "${entry.name}" 及其全部内容？`
        : `确定删除 "${entry.name}"？`,
      confirmLabel: '删除',
      cancelLabel: '取消',
      destructive: true,
    });
    if (!confirmed) return;
    setDeletingName(entry.name);
    try {
      await deleteServerFile(server.id, joinRemotePath(currentPath, entry.name), isDir);
      await loadDirectory(currentPath, showHidden);
    } catch (err: any) {
      handleMutationError(err, '删除失败');
    } finally {
      setDeletingName(null);
    }
  };

  const handleOpenEditor = async (entry: FileEntry) => {
    if (!server || !currentPath || entry.type !== 'file') return;
    const fullPath = joinRemotePath(currentPath, entry.name);
    setOpeningEditor(entry.name);
    try {
      const res = await readServerFileContent(server.id, fullPath);
      setCreateMode(null);
      setRenamingName(null);
      setEditorState({
        path: res.path || fullPath,
        name: res.name || entry.name,
        originalContent: res.content,
        content: res.content,
        saving: false,
      });
    } catch (err: any) {
      handleMutationError(err, '打开文件失败');
    } finally {
      setOpeningEditor(null);
    }
  };

  const handleSaveEditor = async () => {
    const ed = editorRef.current;
    if (!server || !ed || ed.saving || ed.content === ed.originalContent) return;
    setEditorState((prev) => (prev ? { ...prev, saving: true } : null));
    try {
      await saveServerFileContent(server.id, ed.path, ed.content);
      setEditorState((prev) =>
        prev && prev.path === ed.path
          ? { ...prev, originalContent: ed.content, saving: false }
          : prev
      );
      showToast('已保存');
      void loadDirectory(currentPath, showHidden);
    } catch (err: any) {
      setEditorState((prev) => (prev ? { ...prev, saving: false } : null));
      handleMutationError(err, '保存失败');
    }
  };

  const handleBackFromEditor = async () => {
    if (!(await confirmDiscardEditor())) return;
    setEditorState(null);
  };

  const handleEditorKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
      e.preventDefault();
      void handleSaveEditor();
      return;
    }
    if (e.key === 'Tab') {
      e.preventDefault();
      const target = e.currentTarget;
      const start = target.selectionStart;
      const end = target.selectionEnd;
      setEditorState((prev) => {
        if (!prev) return null;
        const nextContent = prev.content.slice(0, start) + '  ' + prev.content.slice(end);
        return { ...prev, content: nextContent };
      });
      requestAnimationFrame(() => {
        target.selectionStart = start + 2;
        target.selectionEnd = start + 2;
      });
    }
  };

  if (!isOpen || !item || !server) return null;

  const isEditorDirty = Boolean(editorState && editorState.content !== editorState.originalContent);

  const breadcrumbs = splitBreadcrumbs(currentPath);
  const canParent = currentPath !== '' && currentPath !== '/' && !(currentPath.length <= 3 && currentPath.endsWith('\\'));
  const uploadPct =
    uploadState && uploadState.total > 0
      ? Math.min(100, Math.round((uploadState.loaded / uploadState.total) * 100))
      : 0;

  const blockingNotice = !online
    ? '主机已离线'
    : noTunnel
    ? '已开启无长连模式，无法浏览文件'
    : errorMsg;

  return (
    <div
      className="fixed inset-0 z-[60] glass-backdrop flex items-center justify-center p-3 sm:p-4"
      {...backdropProps}
    >
      <div className="glass-modal rounded-xl max-w-4xl w-full flex flex-col overflow-hidden animate-in fade-in zoom-in-95 duration-150 h-[78vh]">
        {editorState ? (
          <>
            {/* Editor Header */}
            <div className="px-4 py-3 border-b glass-chrome flex items-center justify-between gap-3">
              <div className="flex items-center gap-2.5 min-w-0 flex-1">
                <button
                  type="button"
                  onClick={handleBackFromEditor}
                  className="px-2.5 py-1 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 inline-flex items-center gap-1 shrink-0 cursor-pointer"
                >
                  <ArrowLeft size={13} />
                  <span>返回</span>
                </button>
                <span className="text-xs font-mono text-slate-800 dark:text-slate-100 truncate">
                  {editorState.path}
                </span>
                {isEditorDirty && (
                  <span
                    className="w-2 h-2 rounded-full bg-accent shrink-0"
                    aria-label="未保存"
                  />
                )}
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <button
                  type="button"
                  onClick={handleSaveEditor}
                  disabled={!isEditorDirty || editorState.saving}
                  className="px-3 py-1 rounded-full bg-accent hover:bg-accent/90 text-white text-xs font-medium inline-flex items-center gap-1 transition cursor-pointer disabled:opacity-40"
                >
                  <Save size={13} />
                  <span>保存</span>
                </button>
                <button
                  type="button"
                  onClick={requestClose}
                  aria-label="关闭"
                  className="p-1.5 rounded-full text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
                >
                  <X size={16} />
                </button>
              </div>
            </div>

            {/* Editor Textarea */}
            <div className="flex-1 flex flex-col min-h-0 p-3">
              <textarea
                value={editorState.content}
                onChange={(e) =>
                  setEditorState((prev) => (prev ? { ...prev, content: e.target.value } : null))
                }
                onKeyDown={handleEditorKeyDown}
                spellCheck={false}
                className="flex-1 w-full resize-none rounded-lg p-3 font-mono text-xs leading-relaxed bg-white/75 dark:bg-slate-950/60 border border-slate-200/80 dark:border-slate-800 text-slate-900 dark:text-slate-100 focus:outline-none focus:border-accent/50"
              />
            </div>
          </>
        ) : (
          <>
        {/* Header Bar */}
        <div className="px-4 py-3 border-b glass-chrome flex items-center justify-between gap-3 flex-wrap sm:flex-nowrap">
          <div className="flex items-center gap-2.5 min-w-0 flex-1">
            <span className="text-sm font-bold text-slate-900 dark:text-white shrink-0 truncate max-w-[160px]">
              {server.name}
            </span>

            {editingPath ? (
              <form onSubmit={handleJumpPath} className="flex items-center gap-1.5 flex-1 min-w-0">
                <input
                  type="text"
                  value={pathInput}
                  onChange={(e) => setPathInput(e.target.value)}
                  onBlur={() => setEditingPath(false)}
                  autoFocus
                  className="flex-1 min-w-0 px-2.5 py-1 rounded-md text-xs font-mono bg-white/80 dark:bg-slate-900/80 border border-accent/40 text-slate-800 dark:text-slate-100 focus:outline-none"
                />
                <button
                  type="submit"
                  onMouseDown={(e) => e.preventDefault()}
                  className="px-2.5 py-1 rounded-md bg-accent hover:bg-accent/90 text-white text-xs font-medium shrink-0 cursor-pointer"
                >
                  跳转
                </button>
              </form>
            ) : (
              <div
                onClick={() => {
                  if (online && !noTunnel && !needsUpgrade) {
                    setPathInput(currentPath);
                    setEditingPath(true);
                  }
                }}
                className="flex items-center gap-0.5 min-w-0 flex-1 overflow-x-auto px-2 py-1 rounded-md bg-white/50 dark:bg-white/[0.06] border border-slate-200/70 dark:border-slate-700/70 text-xs font-mono cursor-text"
              >
                {breadcrumbs.map((bc, idx) => (
                  <React.Fragment key={bc.path}>
                    {idx > 1 && <span className="text-slate-400 px-0.5">/</span>}
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        loadDirectory(bc.path, showHidden);
                      }}
                      className="px-1 py-0.5 rounded hover:bg-white/80 dark:hover:bg-white/10 text-slate-700 dark:text-slate-200 shrink-0 cursor-pointer"
                    >
                      {bc.label}
                    </button>
                  </React.Fragment>
                ))}
              </div>
            )}
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              onClick={() => handleOpenCreate('file')}
              disabled={!online || noTunnel || needsUpgrade || !currentPath}
              className="px-2.5 py-1 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1 transition cursor-pointer disabled:opacity-40"
            >
              <FilePlus size={13} />
              <span>新建文件</span>
            </button>

            <button
              type="button"
              onClick={() => handleOpenCreate('dir')}
              disabled={!online || noTunnel || needsUpgrade || !currentPath}
              className="px-2.5 py-1 rounded-full glass-btn text-xs font-medium text-slate-700 dark:text-slate-200 flex items-center gap-1 transition cursor-pointer disabled:opacity-40"
            >
              <FolderPlus size={13} />
              <span>新建文件夹</span>
            </button>

            <button
              type="button"
              onClick={handleToggleHidden}
              disabled={!online || noTunnel || needsUpgrade}
              className={`px-2.5 py-1 rounded-full text-xs font-medium flex items-center gap-1 transition cursor-pointer disabled:opacity-40 ${
                showHidden
                  ? 'bg-accent/15 text-accent border border-accent/30'
                  : 'glass-btn text-slate-700 dark:text-slate-200'
              }`}
            >
              {showHidden ? <Eye size={13} /> : <EyeOff size={13} />}
              <span>隐藏文件</span>
            </button>

            <input
              ref={fileInputRef}
              type="file"
              multiple
              className="hidden"
              onChange={handleFilesSelected}
            />
            <button
              type="button"
              onClick={() => fileInputRef.current?.click()}
              disabled={!online || noTunnel || needsUpgrade || !currentPath || Boolean(uploadState)}
              className="px-2.5 py-1 rounded-full bg-accent hover:bg-accent/90 text-white text-xs font-medium flex items-center gap-1 transition cursor-pointer disabled:opacity-40"
            >
              <Upload size={13} />
              <span>上传</span>
            </button>

            <button
              type="button"
              onClick={() => loadDirectory(currentPath, showHidden)}
              disabled={!online || noTunnel || loading}
              aria-label="刷新"
              className="p-1.5 rounded-full glass-btn text-slate-600 dark:text-slate-300 transition cursor-pointer disabled:opacity-40"
              title="刷新"
            >
              <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
            </button>

            <button
              type="button"
              onClick={requestClose}
              aria-label="关闭"
              className="p-1.5 rounded-full text-slate-400 hover:text-slate-700 dark:hover:text-white hover:bg-white/60 dark:hover:bg-white/10 transition cursor-pointer"
            >
              <X size={16} />
            </button>
          </div>
        </div>

        {/* Inline Create Bar */}
        {createMode && !blockingNotice && (
          <form
            onSubmit={handleSubmitCreate}
            className="px-4 py-2 border-b border-slate-200/70 dark:border-slate-800 bg-white/40 dark:bg-white/[0.03] flex items-center gap-2 text-xs"
          >
            {createMode === 'dir' ? (
              <FolderPlus size={14} className="text-accent shrink-0" />
            ) : (
              <FilePlus size={14} className="text-accent shrink-0" />
            )}
            <input
              type="text"
              value={createName}
              onChange={(e) => setCreateName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') {
                  e.stopPropagation();
                  setCreateMode(null);
                  setCreateName('');
                }
              }}
              placeholder={createMode === 'dir' ? '文件夹名' : '文件名'}
              autoFocus
              disabled={creating}
              className="flex-1 min-w-0 px-2.5 py-1 rounded-md font-mono bg-white/80 dark:bg-slate-900/80 border border-accent/40 text-slate-800 dark:text-slate-100 focus:outline-none"
            />
            <button
              type="submit"
              disabled={creating || !createName.trim()}
              className="px-2.5 py-1 rounded-md bg-accent hover:bg-accent/90 text-white font-medium shrink-0 cursor-pointer disabled:opacity-40"
            >
              创建
            </button>
            <button
              type="button"
              onClick={() => {
                setCreateMode(null);
                setCreateName('');
              }}
              disabled={creating}
              className="px-2.5 py-1 rounded-md glass-btn text-slate-700 dark:text-slate-200 font-medium shrink-0 cursor-pointer"
            >
              取消
            </button>
          </form>
        )}

        {/* File Table Body */}
        <div className="flex-1 overflow-y-auto">
          {blockingNotice ? (
            <div className="h-full flex flex-col items-center justify-center gap-3 p-6 text-center">
              <p className="text-sm text-slate-600 dark:text-slate-300">{blockingNotice}</p>
              {needsUpgrade && onUpgradeAgent && (
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onUpgradeAgent(item);
                  }}
                  className="px-3.5 py-1.5 rounded-full bg-warn/15 hover:bg-warn/25 text-warn border border-warn/30 text-xs font-medium inline-flex items-center gap-1.5 cursor-pointer"
                >
                  <ArrowUpCircle size={14} />
                  <span>更新探针</span>
                </button>
              )}
            </div>
          ) : (
            <table className="w-full text-xs text-left border-collapse">
              <thead className="sticky top-0 glass-chrome border-b border-slate-200/70 dark:border-slate-800 text-slate-500 dark:text-slate-400">
                <tr>
                  <th className="py-2 px-4 font-medium">名称</th>
                  <th className="py-2 px-3 font-medium w-24 text-right">大小</th>
                  <th className="py-2 px-3 font-medium w-36">修改时间</th>
                  <th className="py-2 px-4 font-medium w-60 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100/80 dark:divide-slate-800/70">
                {canParent && (
                  <tr
                    onClick={() => loadDirectory(parentRemotePath(currentPath), showHidden)}
                    className="hover:bg-white/60 dark:hover:bg-white/[0.04] cursor-pointer"
                  >
                    <td className="py-2 px-4 font-mono text-slate-700 dark:text-slate-200 flex items-center gap-2">
                      <CornerLeftUp size={14} className="text-slate-400 shrink-0" />
                      <span>..</span>
                    </td>
                    <td className="py-2 px-3 text-right text-slate-400">-</td>
                    <td className="py-2 px-3 text-slate-400">-</td>
                    <td className="py-2 px-4" />
                  </tr>
                )}

                {entries.map((entry) => {
                  const isDir = entry.type === 'dir';
                  const isLink = entry.type === 'symlink';
                  const isRenaming = renamingName === entry.name;
                  const isDeleting = deletingName === entry.name;
                  const isOpening = openingEditor === entry.name;
                  return (
                    <tr
                      key={entry.name}
                      className="hover:bg-white/60 dark:hover:bg-white/[0.04]"
                    >
                      <td className="py-2 px-4 font-mono">
                        {isRenaming ? (
                          <form
                            onSubmit={(e) => handleSubmitRename(e, entry)}
                            className="flex items-center gap-1.5"
                          >
                            <input
                              type="text"
                              value={renameValue}
                              onChange={(e) => setRenameValue(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Escape') {
                                  e.stopPropagation();
                                  setRenamingName(null);
                                }
                              }}
                              autoFocus
                              disabled={renaming}
                              className="flex-1 min-w-0 px-2 py-0.5 rounded font-mono text-xs bg-white/80 dark:bg-slate-900/80 border border-accent/40 text-slate-800 dark:text-slate-100 focus:outline-none"
                            />
                            <button
                              type="submit"
                              disabled={renaming || !renameValue.trim()}
                              className="px-2 py-0.5 rounded bg-accent hover:bg-accent/90 text-white font-medium shrink-0 cursor-pointer disabled:opacity-40"
                            >
                              保存
                            </button>
                            <button
                              type="button"
                              onClick={() => setRenamingName(null)}
                              disabled={renaming}
                              className="px-2 py-0.5 rounded glass-btn text-slate-700 dark:text-slate-200 font-medium shrink-0 cursor-pointer"
                            >
                              取消
                            </button>
                          </form>
                        ) : isDir ? (
                          <button
                            type="button"
                            onClick={() => loadDirectory(joinRemotePath(currentPath, entry.name), showHidden)}
                            className="flex items-center gap-2 text-slate-800 dark:text-slate-100 hover:text-accent cursor-pointer text-left"
                          >
                            <Folder size={14} className="text-accent shrink-0" />
                            <span className="truncate">{entry.name}</span>
                          </button>
                        ) : isLink ? (
                          <div className="flex items-center gap-2 text-slate-700 dark:text-slate-300">
                            <Link2 size={14} className="text-slate-400 shrink-0" />
                            <span className="truncate">
                              {entry.name}
                              {entry.link_target ? ` -> ${entry.link_target}` : ''}
                            </span>
                          </div>
                        ) : (
                          <button
                            type="button"
                            onClick={() => handleOpenEditor(entry)}
                            disabled={isOpening}
                            className="flex items-center gap-2 text-slate-800 dark:text-slate-200 hover:text-accent cursor-pointer text-left disabled:opacity-50"
                          >
                            <FileIcon size={14} className="text-slate-400 shrink-0" />
                            <span className="truncate">{entry.name}</span>
                          </button>
                        )}
                      </td>
                      <td className="py-2 px-3 text-right font-mono text-slate-500 dark:text-slate-400">
                        {entry.type === 'file' ? formatBytes(entry.size) : '-'}
                      </td>
                      <td className="py-2 px-3 font-mono text-slate-500 dark:text-slate-400 whitespace-nowrap">
                        {formatModTime(entry.mtime)}
                      </td>
                      <td className="py-2 px-4 text-right whitespace-nowrap">
                        {!isRenaming && (
                          <div className="inline-flex items-center gap-1">
                            {entry.type === 'file' && (
                              <>
                                <button
                                  type="button"
                                  onClick={() => handleOpenEditor(entry)}
                                  disabled={isOpening || isDeleting}
                                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded glass-btn text-slate-700 dark:text-slate-200 hover:text-accent cursor-pointer disabled:opacity-40"
                                >
                                  <Pencil size={12} />
                                  <span>编辑</span>
                                </button>
                                <button
                                  type="button"
                                  onClick={() => handleDownload(entry)}
                                  disabled={isDeleting}
                                  className="inline-flex items-center gap-1 px-2 py-0.5 rounded glass-btn text-accent hover:bg-accent/10 cursor-pointer disabled:opacity-40"
                                >
                                  <Download size={12} />
                                  <span>下载</span>
                                </button>
                              </>
                            )}
                            <button
                              type="button"
                              onClick={() => handleStartRename(entry)}
                              disabled={isDeleting}
                              className="inline-flex items-center gap-1 px-2 py-0.5 rounded glass-btn text-slate-700 dark:text-slate-200 hover:text-accent cursor-pointer disabled:opacity-40"
                            >
                              <span>重命名</span>
                            </button>
                            <button
                              type="button"
                              onClick={() => handleDelete(entry)}
                              disabled={isDeleting}
                              className="inline-flex items-center gap-1 px-2 py-0.5 rounded glass-btn text-bad hover:bg-bad/10 cursor-pointer disabled:opacity-40"
                            >
                              <Trash2 size={12} />
                              <span>删除</span>
                            </button>
                          </div>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
        </div>

        {/* Footer: Upload progress & Truncation banner (shown only when active) */}
        {(uploadState || truncated) && (
          <div className="px-4 py-2.5 border-t glass-chrome flex flex-col gap-1.5 text-xs">
            {truncated && (
              <div className="text-warn">仅显示前 {entries.length} 项</div>
            )}
            {uploadState && (
              <div className="flex items-center gap-3">
                <span className="font-mono text-slate-800 dark:text-slate-100 truncate max-w-[220px]">
                  {uploadState.name}
                </span>
                <div className="flex-1 h-1.5 rounded-full bg-slate-200 dark:bg-slate-700 overflow-hidden">
                  <div
                    className="h-full bg-accent transition-all duration-150"
                    style={{ width: `${uploadPct}%` }}
                  />
                </div>
                <span className="font-mono text-slate-600 dark:text-slate-300 shrink-0">
                  {uploadPct}% ({formatBytes(uploadState.loaded)}/{formatBytes(uploadState.total)})
                </span>
                <button
                  type="button"
                  onClick={() => uploadState.handle.cancel()}
                  className="px-2 py-0.5 rounded glass-btn text-bad cursor-pointer shrink-0"
                >
                  取消
                </button>
              </div>
            )}
          </div>
        )}
          </>
        )}
      </div>
    </div>
  );
};
