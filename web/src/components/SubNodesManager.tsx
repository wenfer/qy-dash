import React, { useCallback, useEffect, useMemo, useState } from 'react';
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
  Link as LinkIcon,
  Loader2,
  RefreshCw,
  Search,
  Server,
  ShieldAlert,
  X,
  Zap,
} from 'lucide-react';
import { detectSubNodes, getSubNodes, patrolSubNodes } from '../utils/api';
import type { NodePatrolReport, SubNodesResponse, SubPreviewNode } from '../types';
import { QUICK_REGION_PRESETS } from '../constants/subPresets';
import { safeRegexMatch } from '../utils/regex';

function formatTimeAgo(dateStr?: string): string {
  if (!dateStr) return '尚未巡检';
  const d = new Date(dateStr);
  if (isNaN(d.getTime()) || d.getTime() <= 0) return '尚未巡检';
  const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
  if (diffSec < 60) return '刚刚';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`;
  return `${Math.floor(diffSec / 86400)} 天前`;
}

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
  return 'bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700';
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
  if (isAlive === false) return 'text-rose-600 dark:text-rose-400';
  if (!latency || latency <= 0) return 'text-slate-400 dark:text-slate-500';
  if (latency < 120) return 'text-emerald-600 dark:text-emerald-400';
  if (latency < 280) return 'text-sky-600 dark:text-sky-400';
  if (latency < 600) return 'text-amber-600 dark:text-amber-400';
  return 'text-rose-600 dark:text-rose-400';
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
  const [statusFilter, setStatusFilter] = useState<'all' | 'alive' | 'dead' | 'songzhong' | 'normal'>('all');
  const [stripEmojiEnabled, setStripEmojiEnabled] = useState(true);
  const [sortBy, setSortBy] = useState<'default' | 'weight_desc' | 'latency_asc' | 'latency_desc' | 'name'>('default');

  const [copiedKey, setCopiedKey] = useState<string | null>(null);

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
    let pollCount = 0;
    const interval = setInterval(async () => {
      pollCount++;
      try {
        const resp = await getSubNodes();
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
            setPatrolling(false);
            setDetectMessage(null);
          }
        } else if (pollCount >= 10) {
          clearInterval(interval);
          setPatrolling(false);
          setDetectMessage(null);
        }
      } catch {
        if (pollCount >= 10) {
          clearInterval(interval);
          setPatrolling(false);
          setDetectMessage(null);
        }
      }
    }, 2000);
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
    let pollCount = 0;
    const interval = setInterval(async () => {
      pollCount++;
      await fetchNodes(false);
      if (pollCount >= 8) {
        clearInterval(interval);
        setDetecting(false);
        setDetectMessage(null);
      }
    }, 2500);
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
          if (!matchName && !matchHost && !matchProto) return false;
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
      <div className="flex flex-wrap items-center justify-between gap-2.5 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg px-3.5 py-2.5 shadow-xs text-xs">
        <div className="flex flex-wrap items-center gap-2 text-slate-700 dark:text-slate-300">
          <div className="flex items-center gap-1.5 font-semibold text-slate-900 dark:text-slate-100">
            <Clock size={14} className="text-sky-500" />
            <span>自动巡检</span>
          </div>
          <span className="text-slate-300 dark:text-slate-700">·</span>
          <span className="text-slate-500 dark:text-slate-400">
            后台每 {Math.round((patrol?.patrol_interval_s || 600) / 60)} 分钟自动测试全量节点可用性
          </span>
          <span className="text-slate-300 dark:text-slate-700">·</span>
          <span className="text-slate-600 dark:text-slate-300">
            上次巡检: <strong className="font-semibold text-slate-900 dark:text-white">{formatTimeAgo(patrol?.last_patrol_at)}</strong>
          </span>
          {patrol && patrol.total_nodes ? (
            <span className="inline-flex items-center gap-1.5 ml-1 px-2 py-0.5 rounded-full text-2xs bg-slate-100 dark:bg-slate-800 font-medium">
              <span className="text-emerald-600 dark:text-emerald-400 font-semibold">{patrol.alive_nodes ?? stats.alive_count} 可用</span>
              <span className="text-slate-400">/</span>
              <span className={(patrol.dead_nodes ?? stats.dead_count) > 0 ? 'text-rose-600 dark:text-rose-400 font-semibold' : 'text-slate-400'}>
                {patrol.dead_nodes ?? stats.dead_count} 不可用
              </span>
            </span>
          ) : null}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={handleStartPatrol}
            disabled={patrolling || detecting || loading}
            className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition flex items-center space-x-1.5 cursor-pointer shadow-xs ${
              patrolling
                ? 'bg-amber-100 dark:bg-amber-950/60 text-amber-700 dark:text-amber-300 border border-amber-300 dark:border-amber-800'
                : 'bg-emerald-600 hover:bg-emerald-500 dark:bg-emerald-600 dark:hover:bg-emerald-500 text-white'
            }`}
            title="立即后台对每一个节点发起可用性测试，并自动标记不可用节点"
          >
            {patrolling ? (
              <>
                <Loader2 size={13} className="animate-spin text-amber-600" />
                <span>巡检中...</span>
              </>
            ) : (
              <>
                <RefreshCw size={13} />
                <span>立即巡检</span>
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
          className={`text-left bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'all'
              ? 'border-sky-500 dark:border-sky-400'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击查看全部节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>总节点数</span>
            <Server size={12} className="text-sky-600 dark:text-sky-400" />
          </div>
          <div className="text-sm sm:text-base font-bold text-slate-900 dark:text-white mt-0.5 tabular-nums">
            {stats.total}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setStatusFilter(statusFilter === 'alive' ? 'all' : 'alive')}
          className={`text-left bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'alive'
              ? 'border-emerald-500 dark:border-emerald-400'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击筛选存活正常的节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>正常存活</span>
            <CheckCircle2 size={12} className="text-emerald-500" />
          </div>
          <div className="text-sm sm:text-base font-bold text-emerald-600 dark:text-emerald-400 mt-0.5 tabular-nums">
            {stats.alive_count}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setStatusFilter(statusFilter === 'dead' ? 'all' : 'dead')}
          className={`text-left bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'dead'
              ? 'border-rose-500 dark:border-rose-400 ring-1 ring-rose-500/30'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击筛选不可用节点（已被巡检标记为不可用并自动从订阅中剔除）"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span className="flex items-center gap-1">
              <span>不可用</span>
              {stats.dead_count > 0 && (
                <span className="px-1 py-0.2 text-3xs font-semibold rounded-xs bg-rose-600 text-white">
                  标记
                </span>
              )}
            </span>
            <AlertCircle size={12} className="text-rose-500" />
          </div>
          <div className="text-sm sm:text-base font-bold text-rose-600 dark:text-rose-400 mt-0.5 tabular-nums">
            {stats.dead_count}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setStatusFilter(statusFilter === 'songzhong' ? 'all' : 'songzhong')}
          className={`text-left bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            statusFilter === 'songzhong'
              ? 'border-amber-500 dark:border-amber-400'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700'
          }`}
          title="点击筛选判定送中的节点"
        >
          <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 flex items-center justify-between">
            <span>判定送中</span>
            <ShieldAlert size={12} className="text-amber-500" />
          </div>
          <div className="text-sm sm:text-base font-bold text-amber-600 dark:text-amber-400 mt-0.5 tabular-nums">
            {stats.songzhong_count}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setSortBy((prev) => (prev === 'latency_asc' ? 'latency_desc' : 'latency_asc'))}
          className={`col-span-2 sm:col-span-1 text-left bg-white dark:bg-slate-900 border rounded-md px-2.5 py-1.5 shadow-xs transition cursor-pointer ${
            sortBy.startsWith('latency')
              ? 'border-sky-500 dark:border-sky-400'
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
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg p-3 shadow-xs space-y-2.5">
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
              className="w-full pl-8 pr-7 py-1.5 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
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

          {/* 右侧动作按纽与快捷翻页 */}
          <div className="flex items-center gap-2 shrink-0">
            {/* 顶部快捷翻页器 */}
            {pageSize > 0 && totalPages > 1 && (
              <div className="flex items-center space-x-1 px-1.5 py-0.5 rounded-md border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 text-xs text-slate-600 dark:text-slate-300">
                <button
                  type="button"
                  disabled={validCurrentPage <= 1}
                  onClick={() => setCurrentPage((p) => Math.max(1, p - 1))}
                  className="p-1 rounded hover:bg-slate-200 dark:hover:bg-slate-800 disabled:opacity-30 cursor-pointer"
                  title="上一页"
                >
                  <ChevronLeft size={12} />
                </button>
                <span className="font-mono text-2xs px-1 tabular-nums font-medium text-slate-700 dark:text-slate-300">
                  {validCurrentPage} / {totalPages}
                </span>
                <button
                  type="button"
                  disabled={validCurrentPage >= totalPages}
                  onClick={() => setCurrentPage((p) => Math.min(totalPages, p + 1))}
                  className="p-1 rounded hover:bg-slate-200 dark:hover:bg-slate-800 disabled:opacity-30 cursor-pointer"
                  title="下一页"
                >
                  <ChevronRight size={12} />
                </button>
              </div>
            )}

            <button
              onClick={handleStartDetect}
              disabled={detecting || loading}
              className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition flex items-center space-x-1.5 cursor-pointer shadow-xs ${
                detecting
                  ? 'bg-sky-100 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border border-sky-300 dark:border-sky-800'
                  : 'bg-sky-600 hover:bg-sky-500 dark:bg-sky-500 dark:hover:bg-sky-400 text-white'
              }`}
              title="触发后台异步检测所有节点存活与握手延迟"
            >
              {detecting ? (
                <>
                  <Loader2 size={13} className="animate-spin" />
                  <span>正在检测...</span>
                </>
              ) : (
                <>
                  <Zap size={13} />
                  <span>检测延迟</span>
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
            className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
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
            className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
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
            className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
          >
            <option value="all">全部状态</option>
            <option value="alive">仅存活可用 ({stats.alive_count})</option>
            <option value="dead">仅不可用节点 ({stats.dead_count})</option>
            <option value="songzhong">仅送中节点 ({stats.songzhong_count})</option>
            <option value="normal">仅正常非送中</option>
          </select>

          {/* 实时过滤 Emoji 预览切换 */}
          <button
            type="button"
            onClick={() => setStripEmojiEnabled(!stripEmojiEnabled)}
            className={`px-2 py-1 text-xs rounded-md border transition cursor-pointer flex items-center gap-1 ${
              stripEmojiEnabled
                ? 'bg-sky-50 dark:bg-sky-950/60 text-sky-700 dark:text-sky-300 border-sky-300 dark:border-sky-800 font-semibold'
                : 'bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 border-slate-300 dark:border-slate-700 hover:border-slate-400 dark:hover:border-slate-600'
            }`}
            title="实时预览去除 Emoji 表情与国旗后的节点名称"
          >
            <span>过滤 Emoji</span>
            {stripEmojiEnabled && (
              <span className="w-1.5 h-1.5 rounded-full bg-sky-500 shrink-0" />
            )}
          </button>

          {/* 清除筛选快捷按钮 */}
          {isFiltered && (
            <button
              type="button"
              onClick={handleResetFilters}
              className="px-2 py-0.5 text-2xs rounded-md bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-sky-600 dark:text-sky-400 font-medium transition cursor-pointer flex items-center gap-1 shadow-2xs"
              title="重置所有搜索与筛选条件"
            >
              <X size={11} />
              <span>重置筛选</span>
            </button>
          )}

          {/* 排序方式与页码指示 */}
          <div className="ml-auto flex items-center gap-2">
            {pageSize > 0 && totalPages > 1 && (
              <span className="text-2xs font-medium text-slate-500 dark:text-slate-400 bg-slate-100 dark:bg-slate-800 px-2 py-1 rounded-md shrink-0 tabular-nums">
                第 {validCurrentPage} / {totalPages} 页
              </span>
            )}
            <span className="text-xs text-slate-500 dark:text-slate-400">排序:</span>
            <select
              value={sortBy}
              onChange={(e) => setSortBy(e.target.value as any)}
              className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-sky-500"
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
          <div className="flex items-center gap-2 text-xs text-sky-700 dark:text-sky-300 bg-sky-50 dark:bg-sky-950/40 border border-sky-200 dark:border-sky-800/80 rounded-sm px-2.5 py-1.5">
            <Loader2 size={12} className="animate-spin text-sky-500 shrink-0" />
            <span>{detectMessage}</span>
          </div>
        )}

        {error && (
          <div className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5">
            <AlertCircle size={12} className="text-rose-500 shrink-0" />
            <span className="font-medium text-rose-600 dark:text-rose-400">{error}</span>
          </div>
        )}
      </div>

      {/* 节点表格卡片 */}
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden shadow-xs">
        {loading && nodes.length === 0 ? (
          <div className="py-16 text-center text-slate-500 dark:text-slate-400 flex flex-col items-center justify-center space-y-2">
            <Loader2 size={24} className="animate-spin text-sky-500" />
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
              <thead className="sticky top-0 z-10 bg-slate-50 dark:bg-slate-900 border-b border-slate-200 dark:border-slate-800 shadow-xs">
                <tr className="text-xs font-semibold text-slate-600 dark:text-slate-400">
                  <th className="py-2 px-3 whitespace-nowrap bg-slate-50 dark:bg-slate-900">节点</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap bg-slate-50 dark:bg-slate-900">协议</th>
                  <th className="py-2 px-2 whitespace-nowrap bg-slate-50 dark:bg-slate-900">来源</th>
                  <th className="py-2 px-2 whitespace-nowrap bg-slate-50 dark:bg-slate-900">地址</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap bg-slate-50 dark:bg-slate-900">状态</th>
                  <th className="py-2 px-1.5 text-right whitespace-nowrap bg-slate-50 dark:bg-slate-900">延迟</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap bg-slate-50 dark:bg-slate-900">权重</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap bg-slate-50 dark:bg-slate-900">送中</th>
                  <th className="py-2 px-1 text-center whitespace-nowrap bg-slate-50 dark:bg-slate-900">操作</th>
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
                          ? 'bg-rose-50/50 dark:bg-rose-950/20 hover:bg-rose-100/50 dark:hover:bg-rose-950/40'
                          : 'hover:bg-slate-50/80 dark:hover:bg-slate-800/40'
                      }`}
                    >
                      {/* 节点名称 */}
                      <td className="py-2 px-3 overflow-hidden">
                        <div className="flex items-center gap-1.5 min-w-0">
                          {flag && <span className="text-sm shrink-0 select-none">{flag}</span>}
                          {isDead && (
                            <span
                              className="px-1.5 py-0.5 text-2xs font-semibold rounded-xs bg-rose-600 text-white shrink-0 tracking-wider select-none shadow-xs"
                              title={`巡检已标记为不可用: ${n.check_error || '无法连通'}`}
                            >
                              不可用
                            </span>
                          )}
                          <span
                            className={`font-medium truncate block min-w-0 ${
                              isDead
                                ? 'text-rose-900 dark:text-rose-200'
                                : 'text-slate-900 dark:text-slate-100'
                            }`}
                            title={n.name}
                          >
                            {displayName}
                          </span>
                          {n.dialer_proxy && (
                            <span
                              title={`经此前置代理中继 (dialer-proxy): ${n.dialer_proxy}`}
                              className="inline-flex items-center gap-1 text-2xs font-mono px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shrink-0"
                            >
                              <LinkIcon size={10} className="text-slate-400 dark:text-slate-500 shrink-0" />
                              <span>{n.dialer_proxy}</span>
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
                          className={`inline-block px-1.5 py-0.5 rounded-sm text-2xs font-mono font-semibold uppercase border whitespace-nowrap hover:border-sky-500 hover:text-sky-600 dark:hover:text-sky-400 transition cursor-pointer ${protoBadgeStyle()}`}
                        >
                          {formatProtoBadge(n.protocol)}
                        </button>
                      </td>

                      {/* 来源 */}
                      <td className="py-2 px-2 whitespace-nowrap overflow-hidden">
                        <button
                          type="button"
                          onClick={() => n.source_id && setSourceFilter(n.source_id)}
                          className="text-xs text-slate-600 dark:text-slate-400 hover:text-sky-600 dark:hover:text-sky-400 truncate block font-sans text-left transition cursor-pointer hover:underline underline-offset-2"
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
                          className="font-mono text-slate-700 dark:text-slate-300 hover:text-sky-600 dark:hover:text-sky-400 text-xs truncate block max-w-full text-left transition cursor-pointer group"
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
                            className="inline-flex items-center justify-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-rose-100 dark:bg-rose-950/80 text-rose-700 dark:text-rose-300 border border-rose-300 dark:border-rose-800 whitespace-nowrap cursor-help"
                          >
                            <AlertCircle size={10} className="shrink-0 text-rose-600 dark:text-rose-400" />
                            <span>不可用</span>
                          </span>
                        ) : (
                          <span
                            title={`巡检通过: 存活正常\n${n.checked_at ? `检测时间: ${new Date(n.checked_at).toLocaleString()}` : ''}`}
                            className="inline-flex items-center justify-center px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border border-slate-200 dark:border-slate-700 whitespace-nowrap"
                          >
                            存活
                          </span>
                        )}
                      </td>

                      {/* 延迟 */}
                      <td className="py-2 px-1.5 text-right font-mono text-xs font-semibold tabular-nums whitespace-nowrap overflow-hidden">
                        {isDead ? (
                          <span
                            className="text-rose-500 dark:text-rose-400 text-2xs font-medium cursor-help"
                            title={n.check_error || '连接超时或主机不可达'}
                          >
                            不可用
                          </span>
                        ) : typeof n.latency_ms === 'number' && n.latency_ms > 0 ? (
                          <span className={latencyColor(n.latency_ms, n.is_alive)}>
                            {n.latency_ms < 1 ? '<1 ms' : `${Math.round(n.latency_ms)} ms`}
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
                                ? 'bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                                : n.weight >= 50
                                ? 'bg-slate-100 dark:bg-slate-800 text-sky-700 dark:text-sky-400 border-slate-200 dark:border-slate-700'
                                : 'bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border-slate-200 dark:border-slate-700'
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
                            className="inline-flex items-center justify-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border border-slate-200 dark:border-slate-700 cursor-help whitespace-nowrap"
                          >
                            <ShieldAlert size={10} className="shrink-0" />
                            <span>送中</span>
                          </span>
                        ) : (
                          <span
                            title={n.songzhong_reason || 'Google/YouTube 判定正常'}
                            className="inline-flex items-center justify-center gap-0.5 px-1.5 py-0.5 rounded-sm text-2xs font-semibold bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700 whitespace-nowrap"
                          >
                            <Check size={10} className="text-emerald-500 shrink-0" />
                            <span>正常</span>
                          </span>
                        )}
                      </td>

                      {/* 操作 */}
                      <td className="py-2 px-1 text-center whitespace-nowrap overflow-hidden">
                        <div className="flex items-center justify-center gap-1">
                          {isDead && n.check_error && (
                            <span
                              className="p-1 rounded-sm text-rose-500 hover:text-rose-700 dark:hover:text-rose-300 cursor-help"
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
                              <Check size={13} className="text-emerald-500" />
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
                <>（筛选出 <strong className="font-semibold text-sky-600 dark:text-sky-400">{filteredNodes.length}</strong> 个）</>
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
              <span className="text-2xs text-amber-600 dark:text-amber-400 font-medium">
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
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
                title="第一页"
              >
                <ChevronsLeft size={14} />
              </button>
              <button
                type="button"
                disabled={validCurrentPage <= 1}
                onClick={() => setCurrentPage((p) => Math.max(1, p - 1))}
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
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
                        ? 'bg-sky-600 text-white shadow-xs'
                        : 'border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700'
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
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
                title="下一页"
              >
                <ChevronRight size={14} />
              </button>
              <button
                type="button"
                disabled={validCurrentPage >= totalPages}
                onClick={() => setCurrentPage(totalPages)}
                className="p-1 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-700 disabled:opacity-30 disabled:cursor-not-allowed transition cursor-pointer"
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
                className="px-2 py-1 text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-sky-500 cursor-pointer"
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
                  className="w-10 px-1 py-0.5 text-center text-xs rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-800 text-slate-800 dark:text-slate-200 focus:outline-hidden focus:ring-1 focus:ring-sky-500 tabular-nums"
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
