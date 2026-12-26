import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertCircle,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  Clock,
  Copy,
  Filter,
  Globe2,
  Link as LinkIcon,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  ShieldAlert,
  X,
  Zap,
} from 'lucide-react';
import {
  detectSubNodes,
  getSubNodes,
  getSubNodesRenameStatus,
  patrolSubNodes,
  renameSubNodesByGeo,
  resetSubNodeNames,
} from '../utils/api';
import type { NodePatrolReport, SubNodesResponse, SubPreviewNode } from '../types';
import { QUICK_REGION_PRESETS } from '../constants/subPresets';
import { safeRegexMatch } from '../utils/regex';
import { formatRelativeTime } from '../utils/format';

// 过滤 emoji 表情与国旗字符缓存（与后端 StripEmoji 对齐）
const emojiCache = new Map<string, string>();
const MAX_EMOJI_CACHE = 5000;

export function stripEmoji(str: string): string {
  if (!str) return '';
  const cached = emojiCache.get(str);
  if (cached !== undefined) return cached;

  const stripped = str
    .replace(/[\uD83C][\uDDE6-\uDDFF][\uD83C][\uDDE6-\uDDFF]/g, '')
    .replace(/[\u{1F300}-\u{1FAFF}]|[\u{2600}-\u{27BF}]|[\u{FE00}-\u{FE0F}]|[\u{200D}]/gu, '')
    .replace(/\s+/g, ' ')
    .trim();
  const res = stripped || str;
  if (emojiCache.size >= MAX_EMOJI_CACHE) {
    const keysToDelete = Array.from(emojiCache.keys()).slice(0, 500);
    for (const k of keysToDelete) emojiCache.delete(k);
  }
  emojiCache.set(str, res);
  return res;
}

// 从节点名尝试提取国旗 emoji 或匹配预设地区缓存
const flagCache = new Map<string, string>();
const MAX_FLAG_CACHE = 5000;

function extractNodeFlag(name: string): string {
  if (!name) return '';
  const cached = flagCache.get(name);
  if (cached !== undefined) return cached;

  let flag = '';
  // 匹配自带的 flag emoji (如 🇭🇰, 🇯🇵, 🇺🇸 等)
  const emojiMatch = name.match(/[\uD83C][\uDDE6-\uDDFF][\uD83C][\uDDE6-\uDDFF]/);
  if (emojiMatch) {
    flag = emojiMatch[0];
  } else {
    // 匹配常见国家地区关键词（经 safeRegexMatch 消除 Go 行内修饰符并安全容错）
    for (const preset of QUICK_REGION_PRESETS) {
      if (preset.flag && safeRegexMatch(preset.regex, name)) {
        flag = preset.flag;
        break;
      }
    }
  }

  if (flagCache.size >= MAX_FLAG_CACHE) {
    const keysToDelete = Array.from(flagCache.keys()).slice(0, 500);
    for (const k of keysToDelete) flagCache.delete(k);
  }
  flagCache.set(name, flag);
  return flag;
}

// 页码数字与省略号序列计算辅助函数
function getPageNumbers(current: number, total: number): (number | 'dots')[] {
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1);
  }
  const pages: (number | 'dots')[] = [];
  pages.push(1);
  if (current > 3) {
    pages.push('dots');
  }
  const start = Math.max(2, current - 1);
  const end = Math.min(total - 1, current + 1);
  for (let i = start; i <= end; i++) {
    pages.push(i);
  }
  if (current < total - 2) {
    pages.push('dots');
  }
  pages.push(total);
  return pages;
}

/** 协议标签低调中性风格 */
function protoBadgeStyle(): string {
  return 'bg-white/55 dark:bg-white/[0.08] text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700';
}

/** 规范化协议简写以适应锁定列宽 */
function formatProtoBadge(proto?: string): string {
  if (!proto) return '-';
  const p = proto.toLowerCase();
  if (p === 'shadowsocks') return 'SS';
  if (p === 'hysteria2') return 'HY2';
  if (p === 'vless_reality') return 'REALITY';
  if (p === 'wireguard') return 'WG';
  return proto.toUpperCase();
}

/** 延迟配色 */
function latencyColor(latency?: number, isAlive?: boolean): string {
  if (isAlive === false) return 'text-bad';
  if (!latency || latency <= 0) return 'text-slate-400 dark:text-slate-500';
  if (latency < 120) return 'text-ok';
  if (latency < 280) return 'text-accent';
  if (latency < 600) return 'text-warn';
  return 'text-bad';
}

interface SubNodesManagerProps {
  initialSourceFilter?: string;
  refreshTrigger?: number;
  onNodesLoaded?: (count: number) => void;
}

export const SubNodesManager: React.FC<SubNodesManagerProps> = ({
  initialSourceFilter,
  refreshTrigger,
  onNodesLoaded,
}) => {
  const [nodes, setNodes] = useState<SubPreviewNode[]>([]);
  const [loading, setLoading] = useState(true);
  const [detecting, setDetecting] = useState(false);
  const [patrolling, setPatrolling] = useState(false);
  const [patrol, setPatrol] = useState<NodePatrolReport | null>(null);
  const [detectMessage, setDetectMessage] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(false);
  const [renameMessage, setRenameMessage] = useState<string | null>(null);
  const [error, setError] = useState('');

  const [stats, setStats] = useState({
    total: 0,
    alive_count: 0,
    dead_count: 0,
    songzhong_count: 0,
    avg_latency: 0,
  });

  const [searchInput, setSearchInput] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');

  // 180ms 防抖同步，避免高频输入时反复触发全量重排与重绘
  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedSearch(searchInput);
    }, 180);
    return () => clearTimeout(timer);
  }, [searchInput]);

  // 分页状态管理（默认 50 条/页，支持本地持久化记忆）
  const [pageSize, setPageSize] = useState<number>(() => {
    try {
      const saved = localStorage.getItem('qy_sub_nodes_pagesize');
      if (saved) {
        const val = parseInt(saved, 10);
        if ([50, 100, 200, 500, 0].includes(val)) return val;
      }
    } catch {}
    return 50;
  });
  const [currentPage, setCurrentPage] = useState<number>(1);
  const [jumpInput, setJumpInput] = useState<string>('');

  const [sourceFilter, setSourceFilter] = useState(initialSourceFilter || 'all');
  const [protoFilter, setProtoFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState<'all' | 'alive' | 'dead' | 'songzhong' | 'normal' | 'fronting' | 'residential'>('all');
  const [stripEmojiEnabled, setStripEmojiEnabled] = useState(true);
  const [sortBy, setSortBy] = useState<'default' | 'weight_desc' | 'latency_asc' | 'latency_desc' | 'name'>('default');

  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const patrolTimerRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const detectTimerRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const renameTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const unmountedRef = useRef(false);

  useEffect(() => {
    unmountedRef.current = false;
    return () => {
      unmountedRef.current = true;
      if (patrolTimerRef.current) {
        clearInterval(patrolTimerRef.current);
        patrolTimerRef.current = null;
      }
      if (detectTimerRef.current) {
        clearInterval(detectTimerRef.current);
        detectTimerRef.current = null;
      }
      if (renameTimerRef.current) {
        clearTimeout(renameTimerRef.current);
        renameTimerRef.current = null;
      }
    };
  }, []);

  // 同步外部传入的 initialSourceFilter
  useEffect(() => {
    if (initialSourceFilter !== undefined) {
      setSourceFilter(initialSourceFilter);
    }
  }, [initialSourceFilter]);

  // 加载节点列表与最新巡检状态（微秒级只读接口）
  const fetchNodes = useCallback(async (showLoading = true) => {
    if (showLoading) setLoading(true);
    setError('');
    try {
      const resp: SubNodesResponse = await getSubNodes();
      const loadedNodes = resp.nodes || [];
      setNodes(loadedNodes);
      setStats({
        total: resp.total || 0,
        alive_count: resp.alive_count || 0,
        dead_count: resp.dead_count || 0,
        songzhong_count: resp.songzhong_count || 0,
        avg_latency: resp.avg_latency || 0,
      });
      if (resp.patrol) {
        setPatrol(resp.patrol);
        if (resp.patrol.is_patrolling) {
          setPatrolling(true);
        }
      }
      onNodesLoaded?.(resp.total || 0);
    } catch (e) {
      setError(e instanceof Error ? e.message : '获取节点列表失败');
    } finally {
      if (showLoading) setLoading(false);
    }
  }, [onNodesLoaded]);

  useEffect(() => {
    fetchNodes(true);
  }, [fetchNodes]);

  // 监听外部刷新触发器
  useEffect(() => {
    if (typeof refreshTrigger === 'number' && refreshTrigger > 0) {
      fetchNodes(false);
    }
  }, [refreshTrigger, fetchNodes]);

  // 触发全量节点可用性定时巡检任务
  const handleStartPatrol = async () => {
    if (patrolling || detecting) return;
    setPatrolling(true);
    setDetectMessage('正在巡检所有节点，检测可用性并标记...');
    try {
      const res = await patrolSubNodes();
      if (res.patrol) {
        setPatrol(res.patrol);
      }
      setDetectMessage(res.message || '巡检已启动');
    } catch (e) {
      setDetectMessage(null);
      setError(e instanceof Error ? e.message : '启动全量巡检失败');
      setPatrolling(false);
      return;
    }

    // 开启轮询，每 2 秒拉取一次节点缓存与巡检结果，持续至完成或最多 30 秒
    if (patrolTimerRef.current) {
      clearInterval(patrolTimerRef.current);
      patrolTimerRef.current = null;
    }
    let pollCount = 0;
    const interval = setInterval(async () => {
      if (unmountedRef.current) {
        clearInterval(interval);
        return;
      }
      pollCount++;
      try {
        const resp = await getSubNodes();
        if (unmountedRef.current) return;
        setNodes(resp.nodes || []);
        setStats({
          total: resp.total || 0,
          alive_count: resp.alive_count || 0,
          dead_count: resp.dead_count || 0,
          songzhong_count: resp.songzhong_count || 0,
          avg_latency: resp.avg_latency || 0,
        });
        if (resp.patrol) {
          setPatrol(resp.patrol);
          if (!resp.patrol.is_patrolling || pollCount >= 15) {
            clearInterval(interval);
            patrolTimerRef.current = null;
            setPatrolling(false);
            setDetectMessage(null);
          }
        } else if (pollCount >= 10) {
          clearInterval(interval);
          patrolTimerRef.current = null;
          setPatrolling(false);
          setDetectMessage(null);
        }
      } catch {
        if (!unmountedRef.current && pollCount >= 10) {
          clearInterval(interval);
          patrolTimerRef.current = null;
          setPatrolling(false);
          setDetectMessage(null);
        }
      }
    }, 2000);
    patrolTimerRef.current = interval;
  };

  // 按 IP 归属批量规范命名地区不明的节点（后台异步执行，链式轮询结果防并发叠加）
  const handleRenameByGeo = async () => {
    if (renaming || patrolling || detecting) return;
    setRenaming(true);
    setRenameMessage('已启动后台规范命名任务，正在按 IP 归属查询...');
    setError('');
    try {
      await renameSubNodesByGeo();
      if (renameTimerRef.current) {
        clearTimeout(renameTimerRef.current);
        renameTimerRef.current = null;
      }
      let settled = false;
      let inFlight = false;
      let polls = 0;
      const finish = (message?: string, isError = false) => {
        if (settled) return;
        settled = true;
        if (renameTimerRef.current) {
          clearTimeout(renameTimerRef.current);
          renameTimerRef.current = null;
        }
        setRenaming(false);
        if (isError) {
          setRenameMessage(null);
          setError(message || '按 IP 归属规范命名失败');
          return;
        }
        setRenameMessage(message || '规范命名完成');
        void fetchNodes(false);
      };
      const poll = async () => {
        if (settled || inFlight || unmountedRef.current) return;
        inFlight = true;
        try {
          const st = await getSubNodesRenameStatus();
          if (settled || unmountedRef.current) return;
          if (st.error) {
            finish(`规范命名失败：${st.error}`, true);
            return;
          }
          if (st.result || !st.task?.running) {
            const r = st.result;
            const timeout = r?.timed_out ? `，超时未完成 ${r.timed_out} 个` : '';
            finish(
              st.message ||
                `规范命名完成：重命名 ${r?.renamed ?? 0} 个，跳过已识别地区 ${r?.skipped ?? 0} 个，归属未解析 ${r?.unresolved ?? 0} 个，地区词表未收录 ${r?.unlisted ?? 0} 个${timeout}`,
            );
            return;
          }
          polls++;
          if (polls >= 200) {
            finish('规范命名任务仍在后台运行，请稍后刷新节点列表查看结果');
            return;
          }
          renameTimerRef.current = setTimeout(() => {
            void poll();
          }, 1500);
        } catch (e) {
          finish(e instanceof Error ? e.message : '查询规范命名任务状态失败', true);
        } finally {
          inFlight = false;
        }
      };
      renameTimerRef.current = setTimeout(() => {
        void poll();
      }, 1500);
    } catch (e) {
      setRenameMessage(null);
      setRenaming(false);
      setError(e instanceof Error ? e.message : '按 IP 归属规范命名失败');
    }
  };

  // 清空名称覆盖，恢复上游原始名称
  const handleResetNames = async () => {
    if (renaming || patrolling || detecting) return;
    if (!window.confirm('确定清空全部按 IP 规范命名的覆盖、恢复上游原始名称吗？此操作不可撤销。')) return;
    setRenaming(true);
    setRenameMessage(null);
    setError('');
    try {
      const res = await resetSubNodeNames();
      setRenameMessage(res.message || '已恢复全部节点的上游原始名称');
      await fetchNodes(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : '恢复节点原始名称失败');
    } finally {
      setRenaming(false);
    }
  };

  // 触发异步存活与延迟检测
  const handleStartDetect = async () => {
    if (detecting) return;
    setDetecting(true);
    setDetectMessage('已启动后台异步检测，结果将持续自动更新...');
    try {
      const res = await detectSubNodes();
      setDetectMessage(res.message || '已在后台启动检测');
    } catch (e) {
      setDetectMessage(null);
      setError(e instanceof Error ? e.message : '启动检测失败');
      setDetecting(false);
      return;
    }

    // 开启轮询，每 2.5 秒刷新一次节点缓存状态，持续 20 秒
    if (detectTimerRef.current) {
      clearInterval(detectTimerRef.current);
      detectTimerRef.current = null;
    }
    let pollCount = 0;
    const interval = setInterval(async () => {
      if (unmountedRef.current) {
        clearInterval(interval);
        return;
      }
      pollCount++;
      await fetchNodes(false);
      if (!unmountedRef.current && pollCount >= 8) {
        clearInterval(interval);
        detectTimerRef.current = null;
        setDetecting(false);
        setDetectMessage(null);
      }
    }, 2500);
    detectTimerRef.current = interval;
  };

  // 提取订阅源下拉选项
  const availableSources = useMemo(() => {
    const map = new Map<string, string>();
    for (const n of nodes) {
      if (n.source_id && n.source_name) {
        map.set(n.source_id, n.source_name);
      }
    }
    return Array.from(map.entries()).map(([id, name]) => ({ id, name }));
  }, [nodes]);

  // 当所选的 sourceFilter 对应订阅源被停用或无节点时，自愈回退为 'all'
  useEffect(() => {
    if (sourceFilter !== 'all' && !loading && nodes.length > 0) {
      const exists = availableSources.some((s) => s.id === sourceFilter);
      if (!exists) {
        setSourceFilter('all');
      }
    }
  }, [availableSources, sourceFilter, loading, nodes.length]);

  // 提取协议下拉选项
  const availableProtos = useMemo(() => {
    const set = new Set<string>();
    for (const n of nodes) {
      if (n.protocol) {
        set.add(n.protocol.toLowerCase());
      }
    }
    return Array.from(set).sort();
  }, [nodes]);

  // 复制节点地址
  const handleCopyHost = (host: string, port: number, key: string) => {
    navigator.clipboard.writeText(`${host}:${port}`);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(null), 1500);
  };

  const residentialCount = useMemo(() => nodes.filter((n) => n.is_residential).length, [nodes]);

  // 节点过滤与排序
  const filteredNodes = useMemo(() => {
    return nodes
      .filter((n) => {
        // 搜索过滤
        if (debouncedSearch.trim()) {
          const q = debouncedSearch.trim().toLowerCase();
          const matchName = n.name && n.name.toLowerCase().includes(q);
          const matchHost = n.host && n.host.toLowerCase().includes(q);
          const matchProto = n.protocol && n.protocol.toLowerCase().includes(q);
          const matchResidential = Boolean(n.is_residential) && '家宽'.includes(q);
          if (!matchName && !matchHost && !matchProto && !matchResidential) return false;
        }
        // 来源过滤
        if (sourceFilter !== 'all') {
          if (sourceFilter === 'builtin_xray') {
            if (n.source_id !== 'builtin_xray') return false;
          } else if (n.source_id !== sourceFilter) {
            return false;
          }
        }
        // 协议过滤
        if (protoFilter !== 'all' && n.protocol.toLowerCase() !== protoFilter) {
          return false;
        }
        // 状态过滤
        if (statusFilter === 'alive' && n.is_alive === false) return false;
        if (statusFilter === 'dead' && n.is_alive !== false) return false;
        if (statusFilter === 'songzhong' && !n.is_songzhong) return false;
        if (statusFilter === 'normal' && n.is_songzhong) return false;
        if (statusFilter === 'fronting' && !n.requires_fronting && !n.dialer_proxy) return false;
        if (statusFilter === 'residential' && !n.is_residential) return false;

        return true;
      })
      .sort((a, b) => {
        if (sortBy === 'weight_desc') {
          return (b.weight ?? 0) - (a.weight ?? 0);
        }
        if (sortBy === 'latency_asc') {
          const latA = a.is_alive === false ? 999999 : a.latency_ms || 99999;
          const latB = b.is_alive === false ? 999999 : b.latency_ms || 99999;
          return latA - latB;
        }
        if (sortBy === 'latency_desc') {
          const latA = a.is_alive === false ? -1 : a.latency_ms || 0;
          const latB = b.is_alive === false ? -1 : b.latency_ms || 0;
          return latB - latA;
        }
        if (sortBy === 'name') {
          return (a.name || '').localeCompare(b.name || '');
        }
        return (a.source_order ?? 0) - (b.source_order ?? 0);
      });
  }, [nodes, debouncedSearch, sourceFilter, protoFilter, statusFilter, sortBy]);

  // 任何筛选、排序或分页条数改变时，自动将当前页复位至第 1 页
  useEffect(() => {
    setCurrentPage(1);
  }, [debouncedSearch, sourceFilter, protoFilter, statusFilter, sortBy, pageSize]);

  // 分页计算
  const totalPages = pageSize > 0 ? Math.max(1, Math.ceil(filteredNodes.length / pageSize)) : 1;
  const validCurrentPage = Math.min(Math.max(1, currentPage), totalPages);

  // 当前页切片展示节点（仅渲染当前页 DOM，将 16000+ DOM 节点降至约 450 个）
  const paginatedNodes = useMemo(() => {
    if (pageSize <= 0) return filteredNodes;
    const start = (validCurrentPage - 1) * pageSize;
    return filteredNodes.slice(start, start + pageSize);
  }, [filteredNodes, validCurrentPage, pageSize]);

  // 是否存在激活的筛选/排序条件
  const isFiltered =
    searchInput.trim() !== '' ||
    debouncedSearch.trim() !== '' ||
    sourceFilter !== 'all' ||
    protoFilter !== 'all' ||
    statusFilter !== 'all' ||
    sortBy !== 'default';

  const handleResetFilters = () => {
    setSearchInput('');
    setDebouncedSearch('');
    setSourceFilter('all');
    setProtoFilter('all');
    setStatusFilter('all');
    setSortBy('default');
    setCurrentPage(1);
  };

  return (
    <div className="space-y-3.5">
      {/* 节点巡检状态栏 */}
      <div className="flex flex-wrap items-center justify-between gap-2.5 glass-modal rounded-lg px-3.5 py-2.5 shadow-xs text-xs">
        <div className="flex flex-wrap items-center gap-2 text-slate-700 dark:text-slate-300">
          <div className="flex items-center gap-1.5 font-semibold text-slate-900 dark:text-slate-100">
            <Clock size={14} className="text-accent" />
            <span>自动巡检</span>
          </div>
          <span className="text-slate-300 dark:text-slate-700">·</span>
          <span className="text-slate-500 dark:text-slate-400">
            后台每 {Math.round((patrol?.patrol_interval_s || 3600) / 60)} 分钟自动测试全量节点可用性
          </span>
          <span className="text-slate-300 dark:text-slate-700">·</span>
          <span className="text-slate-600 dark:text-slate-300">
            上次巡检: <strong className="font-semibold text-slate-900 dark:text-white">{formatRelativeTime(patrol?.last_patrol_at, '尚未巡检')}</strong>
          </span>
          {patrol && patrol.total_nodes ? (
            <span className="inline-flex items-center gap-1.5 ml-1 px-2 py-0.5 rounded-full text-2xs bg-white/55 dark:bg-white/[0.08] font-medium">
              <span className="text-ok font-semibold">{patrol.alive_nodes ?? stats.alive_count} 可用</span>
              <span className="text-slate-400">/</span>
              <span className={(patrol.dead_nodes ?? stats.dead_count) > 0 ? 'text-bad font-semibold' : 'text-slate-400'}>
                {patrol.dead_nodes ?? stats.dead_count} 不可用
              </span>
            </span>
          ) : null}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={handleRenameByGeo}
            disabled={renaming || patrolling || detecting || loading}
            className="px-3 py-1.5 rounded-lg text-xs font-semibold transition flex items-center space-x-1.5 cursor-pointer shadow-xs bg-accent/10 hover:bg-accent/20 text-accent border border-accent/25 disabled:opacity-50"
            title="对名称无法识别地区的节点（含纯 IP 命名）按 IP 归属加上国家地区前缀，结果独立保存，刷新订阅源不丢失"
          >
            {renaming ? (
              <Loader2 size={13} className="animate-spin" />
            ) : (
              <Globe2 size={13} />
            )}
            <span>{renaming ? '规范命名中...' : '按 IP 规范命名'}</span>
          </button>
          <button
            type="button"
            onClick={handleResetNames}
            disabled={renaming || patrolling || detecting || loading}
            className="px-2.5 py-1.5 rounded-lg text-xs font-medium transition flex items-center space-x-1 cursor-pointer shadow-xs bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-50"
            title="清空全部名称覆盖，恢复订阅源上游原始名称"
          >
            <RotateCcw size={12} />
            <span>恢复原名</span>
          </button>
          <button
            type="button"
            onClick={handleStartPatrol}
            disabled={patrolling || detecting || loading}
            className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition flex items-center space-x-1.5 cursor-pointer shadow-xs ${
              patrolling
                ? 'bg-warn/15 text-warn border border-warn/40'
                : 'bg-ok hover:bg-ok/85 text-white'
            }`}
            title="后台逐一巡检可用性并剔除失效节点"
          >
            {patrolling ? (
              <>
                <Loader2 size={13} className="animate-spin text-warn" />
                <span>巡检中...</span>
              </>
            ) : (
              <>
                <RefreshCw size={13} />
                <span>节点巡检</span>
              </>
            )}
          </button>
        </div>
      </div>

      {/* 顶部指标统计条（紧凑型，点击快速筛选与排序） */}
      <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
        <button
          type="button"
          onClick={() => setStatusFilter('all')}
          className={`text-left glass-chip rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'all'
              ? 'border-accent/25'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击查看全部节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>总节点数</span>
            <Server size={12} className="text-accent" />
          </div>
          <div className="text-sm sm:text-base font-bold text-slate-900 dark:text-white mt-0.5 tabular-nums">
            {stats.total}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setStatusFilter(statusFilter === 'alive' ? 'all' : 'alive')}
          className={`text-left glass-chip rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'alive'
              ? 'border-ok'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击筛选存活正常的节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>正常存活</span>
            <CheckCircle2 size={12} className="text-ok" />
          </div>
          <div className="text-sm sm:text-base font-bold text-ok mt-0.5 tabular-nums">
            {stats.alive_count}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setStatusFilter(statusFilter === 'dead' ? 'all' : 'dead')}
          className={`text-left glass-chip rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'dead'
              ? 'border-bad ring-1 ring-bad'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击筛选不可用节点（已被巡检标记为不可用并自动从订阅中剔除）"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span className="flex items-center gap-1">
              <span>不可用</span>
              {stats.dead_count > 0 && (
                <span className="px-1 py-0.2 text-3xs font-semibold rounded-xs bg-bad text-white">
                  标记
                </span>
              )}
            </span>
            <AlertCircle size={12} className="text-bad" />
          </div>
          <div className="text-sm sm:text-base font-bold text-bad mt-0.5 tabular-nums">
            {stats.dead_count}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setStatusFilter(statusFilter === 'songzhong' ? 'all' : 'songzhong')}
          className={`text-left glass-chip rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'songzhong'
              ? 'border-warn'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击筛选判定送中的节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>判定送中</span>
            <ShieldAlert size={12} className="text-warn" />
          </div>
          <div className="text-sm sm:text-base font-bold text-warn mt-0.5 tabular-nums">
            {stats.songzhong_count}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setSortBy((prev) => (prev === 'latency_asc' ? 'latency_desc' : 'latency_asc'))}
          className={`col-span-2 sm:col-span-1 text-left glass-chip rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            sortBy.startsWith('latency')
              ? 'border-accent/25'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击按延迟升序/降序排列节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>平均延迟 {sortBy === 'latency_asc' ? '↑' : sortBy === 'latency_desc' ? '↓' : ''}</span>
            <Activity size={12} className="text-slate-500 dark:text-slate-400" />
          </div>
          <div className="text-sm sm:text-base font-bold text-slate-900 dark:text-white mt-0.5 tabular-nums">
            {stats.avg_latency > 0 ? (stats.avg_latency < 1 ? '<1 ms' : `${Math.round(stats.avg_latency)} ms`) : '—'}
          </div>
        </button>
      </div>

      {/* 操作与筛选栏 */}
      <div className="glass-modal rounded-lg p-3 shadow-xs space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          {/* 搜索框 */}
          <div className="relative flex-1 min-w-[200px] max-w-sm">
            <Search size={14} className="absolute left-2.5 top-2.5 text-slate-400" />
            <input
              type="text"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  setDebouncedSearch(searchInput);
                }
              }}
              placeholder="搜索节点名称、IP 或域名..."
              className="w-full pl-8 pr-7 py-1.5 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-hidden focus:ring-1 focus:ring-accent"
            />
            {searchInput && (
              <button
                type="button"
                onClick={() => {
                  setSearchInput('');
                  setDebouncedSearch('');
                }}
                className="absolute right-2 top-2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-pointer"
                title="清空搜索"
              >
                <X size={13} />
              </button>
            )}
          </div>

          {/* 右侧动作按钮 */}
          <div className="flex items-center gap-2 shrink-0">
            <button
              onClick={handleStartDetect}
              disabled={detecting || loading}
              className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition flex items-center space-x-1.5 cursor-pointer shadow-xs ${
                detecting
                  ? 'bg-accent/15 text-accent border border-accent/25'
                  : 'bg-accent hover:bg-accent/85 text-white'
              }`}
              title="批量测试所有节点的握手延迟"
            >
              {detecting ? (
                <>
                  <Loader2 size={13} className="animate-spin" />
                  <span>测速中...</span>
                </>
              ) : (
                <>
                  <Zap size={13} />
                  <span>批量测速</span>
                </>
              )}
            </button>

            <button
              onClick={() => fetchNodes(true)}
              disabled={loading}
              className="p-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-white transition cursor-pointer"
              title="刷新节点列表与状态"
            >
              <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
            </button>
          </div>
        </div>

        {/* 多维度下拉筛选器 */}
        <div className="flex flex-wrap items-center gap-2 pt-1 border-t border-slate-100 dark:border-slate-800/80 text-xs">
          <div className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
            <Filter size={12} />
            <span className="font-medium text-xs">筛选:</span>
          </div>

          {/* 来源筛选 */}
          <select
            value={sourceFilter}
            onChange={(e) => setSourceFilter(e.target.value)}
            className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-accent"
          >
            <option value="all">全部来源 ({nodes.length})</option>
            {availableSources.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>

          {/* 协议筛选 */}
          <select
            value={protoFilter}
            onChange={(e) => setProtoFilter(e.target.value)}
            className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-accent"
          >
            <option value="all">全部协议</option>
            {availableProtos.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>

          {/* 状态筛选 */}
          <select
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value as any)}
            className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-accent"
          >
            <option value="all">全部状态</option>
            <option value="alive">仅存活可用 ({stats.alive_count})</option>
            <option value="dead">仅不可用节点 ({stats.dead_count})</option>
            <option value="songzhong">仅送中节点 ({stats.songzhong_count})</option>
            <option value="normal">仅正常非送中</option>
            <option value="fronting">仅需前置节点</option>
            <option value="residential">仅家宽节点 ({residentialCount})</option>
          </select>

          {/* 实时过滤 Emoji 预览切换 */}
          <button
            type="button"
            onClick={() => setStripEmojiEnabled(!stripEmojiEnabled)}
            className={`px-2 py-1 text-xs rounded-md border transition cursor-pointer flex items-center gap-1 ${
              stripEmojiEnabled
                ? 'bg-accent/10 text-accent border-accent/25 font-semibold'
                : 'bg-white/70 dark:bg-white/10 text-slate-700 dark:text-slate-300 border-slate-300 dark:border-slate-700 hover:border-slate-400 dark:hover:border-slate-600'
            }`}
            title="实时预览去除 Emoji 表情与国旗后的节点名称"
          >
            <span>过滤 Emoji</span>
            {stripEmojiEnabled && (
              <span className="w-1.5 h-1.5 rounded-full bg-accent shrink-0" />
            )}
          </button>

          {/* 清除筛选快捷按钮 */}
          {isFiltered && (
            <button
              type="button"
              onClick={handleResetFilters}
              className="px-2 py-0.5 text-2xs rounded-md bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-accent font-medium transition cursor-pointer flex items-center gap-1 shadow-2xs"
              title="重置所有搜索与筛选条件"
            >
              <X size={11} />
              <span>重置筛选</span>
            </button>
          )}

          {/* 排序方式 */}
          <div className="ml-auto flex items-center gap-2">
            <span className="text-xs text-slate-500 dark:text-slate-400">排序:</span>
            <select
              value={sortBy}
              onChange={(e) => setSortBy(e.target.value as any)}
              className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-accent"
            >
              <option value="default">默认顺序</option>
              <option value="weight_desc">按权重由高到低</option>
              <option value="latency_asc">延迟由低到高</option>
              <option value="latency_desc">延迟由高到低</option>
              <option value="name">按节点名称</option>
            </select>
          </div>
        </div>

        {/* 提示信息 */}
        {detectMessage && (
          <div className="flex items-center gap-2 text-xs text-accent bg-accent/10 border border-accent/25 rounded-sm px-2.5 py-1.5">
            <Loader2 size={12} className="animate-spin text-accent shrink-0" />
            <span>{detectMessage}</span>
          </div>
        )}

        {renameMessage && (
          <div className="flex items-center gap-2 text-xs text-ok bg-ok/10 border border-ok/25 rounded-sm px-2.5 py-1.5">
            <Globe2 size={12} className="text-ok shrink-0" />
            <span>{renameMessage}</span>
            <button type="button" onClick={() => setRenameMessage(null)} className="ml-auto cursor-pointer text-ok/70 hover:text-ok" aria-label="关闭提示">
              <X size={12} />
            </button>
          </div>
        )}

        {error && (
          <div className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5">
            <AlertCircle size={12} className="text-bad shrink-0" />
            <span className="font-medium text-bad">{error}</span>
          </div>
        )}
      </div>

      {/* 节点表格卡片 */}
      <div className="glass-modal rounded-lg overflow-hidden shadow-xs">
        {loading && nodes.length === 0 ? (
          <div className="py-16 text-center text-slate-500 dark:text-slate-400 flex flex-col items-center justify-center space-y-2">
            <Loader2 size={24} className="animate-spin text-accent" />
            <span className="text-xs">正在快速读取节点缓存...</span>
          </div>
        ) : filteredNodes.length === 0 ? (
          <div className="py-16 text-center text-slate-500 dark:text-slate-400 text-xs">
            {nodes.length === 0 ? '暂无可用底层节点，请先在「订阅源」中添加或刷新源' : '未匹配到符合筛选条件的节点'}
          </div>
        ) : (
          <div className="overflow-x-auto max-h-[calc(100vh-270px)] overflow-y-auto border border-slate-200/80 dark:border-slate-800 rounded-md">
            <table className="w-full text-left border-collapse text-xs table-fixed min-w-[880px]">
              <colgroup>
                <col className="w-[25%]" />
                <col className="w-[8%]" />
                <col className="w-[11%]" />
                <col className="w-[24%]" />
                <col className="w-[6%]" />
                <col className="w-[8%]" />
                <col className="w-[6%]" />
                <col className="w-[7%]" />
                <col className="w-[5%]" />
              </colgroup>
              <thead className="sticky top-0 z-10 bg-white/95 dark:bg-slate-900/95 border-b border-slate-200 dark:border-slate-800 shadow-xs">
                <tr className="text-xs font-semibold text-slate-600 dark:text-slate-400">
                  <th className="py-2 px-3 whitespace-nowrap">节点</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap">协议</th>
                  <th className="py-2 px-2 whitespace-nowrap">来源</th>
                  <th className="py-2 px-2 whitespace-nowrap">地址</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap">状态</th>
                  <th className="py-2 px-1.5 text-right whitespace-nowrap">延迟</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap">权重</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap">送中</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800/60 font-medium">
                {paginatedNodes.map((n, idx) => {
                  const globalIndex = pageSize > 0 ? (validCurrentPage - 1) * pageSize + idx : idx;
                  const nodeKey = `${n.protocol}-${n.host}-${n.port}-${globalIndex}`;
                  const rawName = n.name || '(无名称)';
                  const displayName = stripEmojiEnabled ? stripEmoji(rawName) : rawName;
                  const flag = stripEmojiEnabled ? '' : extractNodeFlag(n.name);
                  const isCopied = copiedKey === nodeKey;
                  const isDead = n.is_alive === false;

                  return (
                    <tr
                      key={nodeKey}
                      className={`transition ${
                        isDead
                          ? 'bg-bad/10 hover:bg-bad/15'
                          : 'hover:bg-slate-50/80 dark:hover:bg-slate-800/40'
                      }`}
                    >
                      {/* 节点名称 */}
                      <td className="py-2 px-3 overflow-hidden">
                        <div className="flex items-center gap-1.5 min-w-0">
                          {flag && <span className="text-sm shrink-0 select-none">{flag}</span>}
                          {isDead && (
                            <span
                              className="px-1.5 py-0.5 text-2xs font-semibold rounded-xs bg-bad text-white shrink-0 tracking-wider select-none shadow-xs"
                              title={`巡检已标记为不可用: ${n.check_error || '无法连通'}`}
                            >
                              不可用
                            </span>
                          )}
                          <span
                            className={`font-medium truncate block min-w-0 ${
                              isDead
                                ? 'text-bad'
                                : 'text-slate-900 dark:text-slate-100'
                            }`}
                            title={n.name}
                          >
                            {displayName}
                          </span>
                          {n.is_residential && (
                            <span className="inline-flex items-center text-2xs font-medium px-1.5 py-0.5 rounded-sm bg-ok/10 text-ok border border-ok/25 shrink-0">
                              家宽
                            </span>
                          )}
                          {(n.requires_fronting || n.dialer_proxy) && (
                            <span
                              title={
                                n.dialer_proxy
                                  ? `需前置代理中继 (dialer-proxy: ${n.dialer_proxy})，已跳过巡检`
                                  : '订阅源/规则标记为需前置代理，已跳过巡检'
                              }
                              className="inline-flex items-center gap-1 text-xs font-mono px-1.5 py-0.5 rounded-sm bg-accent/10 text-accent border border-accent/25 shrink-0"
                            >
                              <LinkIcon size={10} className="text-accent shrink-0" />
                              <span>{n.dialer_proxy ? `需前置: ${n.dialer_proxy}` : '需前置'}</span>
                            </span>
                          )}
                        </div>
                      </td>

                      {/* 协议 */}
                      <td className="py-2 px-1 text-center whitespace-nowrap overflow-hidden">
                        <button
                          type="button"
                          onClick={() => setProtoFilter(n.protocol.toLowerCase())}
                          title={`点击快速筛选 ${n.protocol.toUpperCase()} 协议`}
                          className={`inline-block px-1.5 py-0.5 rounded-sm text-xs font-mono font-semibold uppercase border whitespace-nowrap hover:border-accent/25 hover:text-accent transition cursor-pointer ${protoBadgeStyle()}`}
                        >
                          {formatProtoBadge(n.protocol)}
                        </button>
                      </td>

                      {/* 来源 */}
                      <td className="py-2 px-2 whitespace-nowrap overflow-hidden">
                        <button
                          type="button"
                          onClick={() => n.source_id && setSourceFilter(n.source_id)}
                          className="text-xs text-slate-600 dark:text-slate-400 hover:text-accent truncate block font-sans text-left transition cursor-pointer hover:underline underline-offset-2"
                          title={n.source_name ? `点击快速筛选来源: ${n.source_name}` : '订阅源'}
                        >
                          {n.source_name || '订阅源'}
                        </button>
                      </td>

                      {/* 地址与端口（支持点击复制） */}
                      <td className="py-2 px-2 whitespace-nowrap overflow-hidden">
                        <button
                          type="button"
                          onClick={() => handleCopyHost(n.host, n.port, nodeKey)}
                          className="font-mono text-slate-700 dark:text-slate-300 hover:text-accent text-xs truncate block max-w-full text-left transition cursor-pointer group"
                          title={`点击快速复制 ${n.host}:${n.port}`}
                        >
                          <span className="group-hover:underline underline-offset-2">{n.host}:{n.port}</span>
                        </button>
                      </td>

                      {/* 存活状态 */}
                      <td className="py-2 px-1 text-center whitespace-nowrap overflow-hidden">
                        {isDead ? (
                          <span
                            title={`巡检未通过: 不可用\n失败原因: ${n.check_error || '连接超时或主机不可达'}\n${n.checked_at ? `检测时间: ${new Date(n.checked_at).toLocaleString()}` : ''}`}
                            className="inline-flex items-center justify-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-bad/15 text-bad border border-bad/40 whitespace-nowrap cursor-help"
                          >
                            <AlertCircle size={10} className="shrink-0 text-bad" />
                            <span>不可用</span>
                          </span>
                        ) : (
                          <span
                            title={`巡检通过: 存活正常\n${n.checked_at ? `检测时间: ${new Date(n.checked_at).toLocaleString()}` : ''}`}
                            className="inline-flex items-center justify-center px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-white/55 dark:bg-white/[0.08] text-ok border border-slate-200 dark:border-slate-700 whitespace-nowrap"
                          >
                            存活
                          </span>
                        )}
                      </td>

                      {/* 延迟 */}
                      <td className="py-2 px-1.5 text-right font-mono text-xs font-semibold tabular-nums whitespace-nowrap overflow-hidden">
                        {isDead ? (
                          <span
                            className="text-bad text-2xs font-medium cursor-help"
                            title={n.check_error || '连接超时或主机不可达'}
                          >
                            不可用
                          </span>
                        ) : typeof n.latency_ms === 'number' && n.latency_ms > 0 ? (
                          <span className={latencyColor(n.latency_ms, n.is_alive)}>
                            {n.latency_ms < 1 ? '<1 ms' : `${Math.round(n.latency_ms)} ms`}
                          </span>
                        ) : (n.requires_fronting || n.dialer_proxy) ? (
                          <span
                            className="text-accent text-2xs font-medium cursor-help"
                            title="该节点需要前置代理才能连通，已跳过直接巡检"
                          >
                            免巡检
                          </span>
                        ) : (
                          <span className="text-slate-400 dark:text-slate-600 font-normal">未检测</span>
                        )}
                      </td>

                      {/* 权重 */}
                      <td className="py-2 px-1 text-center font-mono text-xs tabular-nums whitespace-nowrap overflow-hidden">
                        {isDead ? (
                          <span className="text-slate-400 dark:text-slate-600 font-normal">0 分</span>
                        ) : typeof n.weight === 'number' && n.weight > 0 ? (
                          <span
                            className={`inline-block px-1 py-0.5 rounded-sm text-2xs font-semibold border whitespace-nowrap ${
                              n.weight >= 80
                                ? 'bg-white/55 dark:bg-white/[0.08] text-ok border-slate-200 dark:border-slate-700'
                                : n.weight >= 50
                                ? 'bg-white/55 dark:bg-white/[0.08] text-accent border-slate-200 dark:border-slate-700'
                                : 'bg-white/55 dark:bg-white/[0.08] text-warn border-slate-200 dark:border-slate-700'
                            }`}
                            title={`质量权重: ${n.weight} 分`}
                          >
                            {Math.round(n.weight)} 分
                          </span>
                        ) : (
                          <span className="text-slate-400 dark:text-slate-600 font-normal">—</span>
                        )}
                      </td>

                      {/* 送中判定 */}
                      <td className="py-2 px-1 text-center whitespace-nowrap overflow-hidden">
                        {n.is_songzhong ? (
                          <span
                            title={n.songzhong_reason || '送中节点：被识别为中国大陆'}
                            className="inline-flex items-center justify-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-white/55 dark:bg-white/[0.08] text-warn border border-slate-200 dark:border-slate-700 cursor-help whitespace-nowrap"
                          >
                            <ShieldAlert size={10} className="shrink-0" />
                            <span>送中</span>
                          </span>
                        ) : (
                          <span
                            title={n.songzhong_reason || 'Google/YouTube 判定正常'}
                            className="inline-flex items-center justify-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-white/55 dark:bg-white/[0.08] text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700 whitespace-nowrap"
                          >
                            <Check size={10} className="text-ok shrink-0" />
                            <span>正常</span>
                          </span>
                        )}
                      </td>

                      {/* 操作 */}
                      <td className="py-2 px-1 text-center whitespace-nowrap overflow-hidden">
                        <div className="flex items-center justify-center gap-1">
                          {isDead && n.check_error && (
                            <span
                              className="p-1 rounded-sm text-bad hover:text-bad cursor-help"
                              title={`巡检失败原因: ${n.check_error}`}
                            >
                              <AlertCircle size={12} />
                            </span>
                          )}
                          <button
                            onClick={() => handleCopyHost(n.host, n.port, nodeKey)}
                            className="p-1 rounded-sm text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
                            title="复制服务器主机与端口"
                          >
                            {isCopied ? (
                              <Check size={13} className="text-ok" />
                            ) : (
                              <Copy size={13} />
                            )}
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {/* 底部数量提示与分页控制器 */}
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 bg-slate-50/80 dark:bg-slate-950/40 border-t border-slate-200 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-400">
          {/* 左侧节点数量统计与显示范围 */}
          <div className="flex flex-wrap items-center gap-2">
            <span>
              共 <strong className="font-semibold text-slate-900 dark:text-white">{nodes.length}</strong> 个节点
              {filteredNodes.length !== nodes.length && (
                <>（筛选出 <strong className="font-semibold text-accent">{filteredNodes.length}</strong> 个）</>
              )}
            </span>
            {pageSize > 0 && filteredNodes.length > 0 && (
              <>
                <span className="text-slate-300 dark:text-slate-700">·</span>
                <span>
                  显示第 <strong className="font-semibold text-slate-800 dark:text-slate-200">{(validCurrentPage - 1) * pageSize + 1}</strong> - <strong className="font-semibold text-slate-800 dark:text-slate-200">{Math.min(validCurrentPage * pageSize, filteredNodes.length)}</strong> 条
                </span>
              </>
            )}
            {pageSize === 0 && filteredNodes.length > 500 && (
              <span className="text-2xs text-warn font-medium">
                (当前展示全部节点，建议选用分页以获得极速流畅体验)
              </span>
            )}
          </div>

          {/* 中间页码按钮组（仅在启用分页且多于 1 页时展示） */}
          {pageSize > 0 && totalPages > 1 && (
            <div className="flex items-center gap-1 select-none">
              <button
                type="button"
                disabled={validCurrentPage <= 1}
                onClick={() => setCurrentPage(1)}
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
                title="第一页"
              >
                <ChevronsLeft size={14} />
              </button>
              <button
                type="button"
                disabled={validCurrentPage <= 1}
                onClick={() => setCurrentPage((p) => Math.max(1, p - 1))}
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
                title="上一页"
              >
                <ChevronLeft size={14} />
              </button>

              {getPageNumbers(validCurrentPage, totalPages).map((p, idx) => {
                if (p === 'dots') {
                  return (
                    <span key={`dots-${idx}`} className="px-1 text-slate-400 dark:text-slate-600 select-none">
                      …
                    </span>
                  );
                }
                const isCur = p === validCurrentPage;
                return (
                  <button
                    key={p}
                    type="button"
                    onClick={() => setCurrentPage(Number(p))}
                    className={`min-w-[26px] h-6 px-1 rounded-md text-xs font-semibold tabular-nums transition cursor-pointer ${
                      isCur
                        ? 'bg-accent text-white shadow-xs'
                        : 'border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700'
                    }`}
                  >
                    {p}
                  </button>
                );
              })}

              <button
                type="button"
                disabled={validCurrentPage >= totalPages}
                onClick={() => setCurrentPage((p) => Math.min(totalPages, p + 1))}
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
                title="下一页"
              >
                <ChevronRight size={14} />
              </button>
              <button
                type="button"
                disabled={validCurrentPage >= totalPages}
                onClick={() => setCurrentPage(totalPages)}
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white/70 dark:bg-white/10 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
                title="最后一页"
              >
                <ChevronsRight size={14} />
              </button>
            </div>
          )}

          {/* 右侧每页行数下拉与跳页输入 */}
          <div className="flex items-center gap-3">
            <div className="flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
              <span>每页:</span>
              <select
                value={pageSize}
                onChange={(e) => {
                  const val = Number(e.target.value);
                  setPageSize(val);
                  try {
                    localStorage.setItem('qy_sub_nodes_pagesize', String(val));
                  } catch {}
                }}
                className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-accent cursor-pointer"
              >
                <option value={50}>50 条</option>
                <option value={100}>100 条</option>
                <option value={200}>200 条</option>
                <option value={500}>500 条</option>
                <option value={0}>展示全部</option>
              </select>
            </div>

            {pageSize > 0 && totalPages > 1 && (
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  const num = parseInt(jumpInput, 10);
                  if (!isNaN(num) && num >= 1 && num <= totalPages) {
                    setCurrentPage(num);
                    setJumpInput('');
                  }
                }}
                className="flex items-center gap-1 text-slate-600 dark:text-slate-400"
              >
                <span>跳至</span>
                <input
                  type="text"
                  value={jumpInput}
                  onChange={(e) => setJumpInput(e.target.value.replace(/\D/g, ''))}
                  placeholder={String(validCurrentPage)}
                  className="w-10 px-1 py-0.5 text-center text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white/70 dark:bg-white/10 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-accent tabular-nums"
                />
                <span>页</span>
              </form>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
