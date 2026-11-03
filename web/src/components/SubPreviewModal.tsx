import React from 'react';
import { AlertCircle, AlertTriangle, CheckCircle2, Link as LinkIcon, Loader2, Timer, X } from 'lucide-react';
import type { SubOutputPreview, SubPreviewNode, SubSourcePreview } from '../types';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface SubPreviewModalProps {
  isOpen: boolean;
  title: string;
  /** 订阅源预览数据 */
  sourcePreview?: SubSourcePreview | null;
  /** 输出订阅预览数据 */
  outputPreview?: SubOutputPreview | null;
  loading: boolean;
  onClose: () => void;
}

function ProtocolBreakdown({ breakdown }: { breakdown: Record<string, number> }) {
  const entries = Object.entries(breakdown || {}).sort((a, b) => b[1] - a[1]);
  if (entries.length === 0) {
    return <span className="text-xs text-slate-500">无协议数据</span>;
  }
  return (
    <div className="flex flex-wrap gap-1.5">
      {entries.map(([proto, count]) => (
        <span
          key={proto}
          className="text-xs px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-800 dark:text-slate-200 font-mono tabular-nums font-semibold"
        >
          {proto} {count}
        </span>
      ))}
    </div>
  );
}

function NodeList({ nodes, truncatedNote }: { nodes: SubPreviewNode[]; truncatedNote?: string }) {
  if (!nodes || nodes.length === 0) {
    return <div className="text-xs text-slate-500">没有可展示的节点</div>;
  }
  return (
    <div className="space-y-1 max-h-64 overflow-y-auto pr-1">
      {nodes.map((n, idx) => (
        <div
          key={`${n.protocol}-${n.host}-${n.port}-${idx}`}
          className="flex items-center gap-2 text-xs bg-slate-50 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5"
        >
          <span className="font-mono text-sky-700 dark:text-sky-400 font-semibold w-16 shrink-0 truncate">{n.protocol}</span>
          <span className="text-slate-900 dark:text-slate-200 font-medium flex-1 min-w-0 truncate">{n.name || '(无名称)'}</span>
          {n.dialer_proxy && (
            <span
              title={`经此前置代理中继 (dialer-proxy): ${n.dialer_proxy}`}
              className="inline-flex items-center gap-1 text-2xs font-mono px-1.5 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border border-slate-200 dark:border-slate-700 shrink-0"
            >
              <LinkIcon size={10} className="text-slate-400 dark:text-slate-500 shrink-0" />
              <span>{n.dialer_proxy}</span>
            </span>
          )}
          {n.is_alive === false ? (
            <span
              title={n.check_error || '节点不可达或连接超时'}
              className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border border-slate-200 dark:border-slate-700 shrink-0"
            >
              离线
            </span>
          ) : typeof n.latency_ms === 'number' && n.latency_ms > 0 ? (
            <span className="font-mono text-2xs text-emerald-600 dark:text-emerald-400 shrink-0">
              {Math.round(n.latency_ms)}ms
            </span>
          ) : null}
          {n.is_songzhong && (
            <span
              title={n.songzhong_reason || '被 Google/YouTube 识别为中国大陆'}
              className="px-1.5 py-0.5 rounded-sm text-2xs font-medium bg-slate-100 dark:bg-slate-800 text-amber-600 dark:text-amber-400 border border-slate-200 dark:border-slate-700 shrink-0"
            >
              送中
            </span>
          )}
          <span className="font-mono text-slate-500 shrink-0 truncate max-w-[35%]">
            {n.host}:{n.port}
          </span>
        </div>
      ))}
      {truncatedNote && <div className="text-2xs text-amber-600 dark:text-amber-400/90 pt-1 font-medium">{truncatedNote}</div>}
    </div>
  );
}

export const SubPreviewModal: React.FC<SubPreviewModalProps> = ({
  isOpen,
  title,
  sourcePreview,
  outputPreview,
  loading,
  onClose,
}) => {
  const backdropProps = useModalBackdrop(onClose);
  if (!isOpen) return null;

  const preview = sourcePreview || outputPreview;
  const ok = preview?.ok;
  const elapsed = preview?.elapsed_ms ?? 0;
  const nodeCount = preview?.node_count ?? 0;

  return (
    <div
      className="fixed inset-0 z-[70] bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full max-h-[88vh] flex flex-col overflow-hidden shadow-lg">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-900/90">
          <div>
            <h3 className="text-lg font-bold text-slate-900 dark:text-slate-100">{title}</h3>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-4 overflow-y-auto flex-1">
          {loading && (
            <div className="flex items-center justify-center gap-2 py-10 text-slate-500 dark:text-slate-400 text-xs">
              <Loader2 size={16} className="animate-spin text-sky-500" />
              正在拉取并解析...
            </div>
          )}

          {!loading && !preview && (
            <div className="text-xs text-slate-500 py-6 text-center">暂无预览数据</div>
          )}

          {!loading && preview && (
            <>
              <div className="flex items-center gap-2 rounded-lg px-3 py-2.5 border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900 text-xs text-slate-850 dark:text-slate-200">
                {ok ? (
                  <CheckCircle2 size={14} className="text-emerald-600 dark:text-emerald-400 shrink-0" />
                ) : (
                  <AlertCircle size={14} className="text-rose-600 dark:text-rose-400 shrink-0" />
                )}
                <span className="font-medium">
                  {ok ? '解析成功' : `解析失败：${preview.error || '未知错误'}`}
                </span>
              </div>

              {ok && (
                <>
                  <div className="grid grid-cols-3 border-y border-slate-200 dark:border-slate-800 divide-x divide-slate-200 dark:divide-slate-800">
                    <div className="py-2.5 pr-3">
                      <div className="text-2xs text-slate-600 dark:text-slate-400 font-semibold">节点总数</div>
                      <div className="text-lg font-bold text-slate-900 dark:text-slate-100 tabular-nums">
                        {nodeCount}
                      </div>
                    </div>
                    <div className="px-3 py-2.5">
                      <div className="text-2xs text-slate-600 dark:text-slate-400 font-semibold">耗时</div>
                      <div className="text-lg font-bold text-slate-900 dark:text-slate-100 tabular-nums flex items-center gap-1">
                        <Timer size={13} className="text-slate-500 dark:text-slate-400" />
                        {elapsed}
                        <span className="text-2xs text-slate-500 font-normal">ms</span>
                      </div>
                    </div>
                    <div className="py-2.5 pl-3">
                      <div className="text-2xs text-slate-600 dark:text-slate-400 font-semibold">
                        {sourcePreview ? '识别格式' : '输出格式'}
                      </div>
                      <div className="text-sm font-semibold text-slate-900 dark:text-slate-100 font-mono mt-1 truncate">
                        {sourcePreview ? sourcePreview.format_detected : outputPreview?.format}
                      </div>
                    </div>
                  </div>

                  <div className="space-y-2">
                    <div className="text-xs font-semibold text-slate-700 dark:text-slate-400">协议分布</div>
                    <ProtocolBreakdown breakdown={preview.protocol_breakdown || {}} />
                  </div>

                  {outputPreview?.source_breakdown && outputPreview.source_breakdown.length > 0 && (
                    <div className="space-y-2">
                      <div className="text-xs font-semibold text-slate-700 dark:text-slate-400 flex items-center justify-between">
                        <span>引用订阅源状态（{outputPreview.source_breakdown.length} 个源）</span>
                        {outputPreview.source_breakdown.some((s) => s.status === 'error' || s.status === 'cached_fallback') && (
                          <span className="text-2xs text-amber-700 dark:text-amber-400 font-normal">
                            存在异常或降级源
                          </span>
                        )}
                      </div>
                      <div className="space-y-1.5">
                        {outputPreview.source_breakdown.map((s) => (
                          <div
                            key={s.id}
                            className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/60 px-3 py-2 text-xs transition"
                          >
                            <div className="flex items-center justify-between gap-2">
                              <div className="flex items-center space-x-2 min-w-0">
                                <span
                                  className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                                    s.status === 'ok'
                                      ? 'bg-emerald-500'
                                      : s.status === 'cached_fallback'
                                      ? 'bg-amber-500'
                                      : s.status === 'disabled'
                                      ? 'bg-slate-400'
                                      : 'bg-rose-500'
                                  }`}
                                />
                                <span className="font-semibold text-slate-900 dark:text-slate-100 truncate">
                                  {s.name}
                                </span>
                                {s.type === 'builtin_xray' && (
                                  <span className="text-2xs px-1 py-0.5 rounded-sm bg-slate-200/70 dark:bg-slate-800 text-slate-600 dark:text-slate-400">
                                    自建
                                  </span>
                                )}
                              </div>

                              <div className="flex items-center space-x-2 shrink-0">
                                <span className="font-mono tabular-nums text-slate-600 dark:text-slate-300">
                                  {s.node_count ?? 0} 节点
                                </span>
                                <span
                                  className={`text-2xs px-1.5 py-0.5 rounded-sm font-medium border ${
                                    s.status === 'ok'
                                      ? 'bg-slate-100 dark:bg-slate-800 text-emerald-700 dark:text-emerald-400 border-slate-200 dark:border-slate-700'
                                      : s.status === 'cached_fallback'
                                      ? 'bg-slate-100 dark:bg-slate-800 text-amber-700 dark:text-amber-400 border-slate-200 dark:border-slate-700'
                                      : s.status === 'disabled'
                                      ? 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                                      : 'bg-slate-100 dark:bg-slate-800 text-rose-600 dark:text-rose-400 border-slate-200 dark:border-slate-700'
                                  }`}
                                >
                                  {s.status === 'ok' && '正常'}
                                  {s.status === 'cached_fallback' && '缓存降级'}
                                  {s.status === 'error' && '抓取失败'}
                                  {s.status === 'disabled' && '已停用'}
                                  {s.status === 'not_found' && '未找到'}
                                </span>
                              </div>
                            </div>

                            {s.error && (
                              <div className="mt-1.5 pt-1.5 border-t border-slate-200 dark:border-slate-800 text-xs text-rose-600 dark:text-rose-400 flex items-start gap-1 break-all">
                                <AlertCircle size={12} className="shrink-0 mt-0.5 text-rose-500" />
                                <span>{s.error}</span>
                              </div>
                            )}
                          </div>
                        ))}
                      </div>
                    </div>
                  )}

                  {sourcePreview?.userinfo && (
                    <div className="space-y-1">
                      <div className="text-xs font-semibold text-slate-700 dark:text-slate-400">上游流量信息</div>
                      <code className="text-xs font-mono text-slate-800 dark:text-slate-300 bg-slate-50 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-sm px-2.5 py-1.5 block break-all">
                        {sourcePreview.userinfo}
                      </code>
                    </div>
                  )}

                  {outputPreview && outputPreview.skipped ? (
                    <div className="text-xs text-slate-700 dark:text-slate-300 bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-2.5 py-1.5 font-medium flex items-center space-x-1.5">
                      <AlertTriangle size={13} className="text-amber-500 shrink-0" />
                      <span>已跳过 {outputPreview.skipped} 个节点：当前格式（{outputPreview.format}）不支持 REALITY / Hysteria2 / TUIC 等特性</span>
                    </div>
                  ) : null}

                  {outputPreview && outputPreview.warnings && outputPreview.warnings.length > 0 ? (
                    <div className="space-y-1">
                      <div className="text-xs font-semibold text-slate-700 dark:text-slate-400">
                        转换告警（{outputPreview.warnings.length}）
                      </div>
                      <div className="max-h-40 overflow-y-auto space-y-1 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 px-2.5 py-1.5">
                        {outputPreview.warnings.map((w, i) => (
                          <div key={i} className="text-xs text-slate-700 dark:text-slate-300 break-all flex items-start space-x-1">
                            <span className="text-amber-500 font-bold shrink-0">•</span>
                            <span>{w}</span>
                          </div>
                        ))}
                      </div>
                    </div>
                  ) : null}

                  <div className="space-y-2">
                    <div className="text-xs font-semibold text-slate-700 dark:text-slate-400">
                      节点样例{sourcePreview?.truncated ? '（仅显示前若干条）' : ''}
                    </div>
                    {/* 这里的 ?. 必须逐层写：sourcePreview?.samples?.length
                        只保护了 sourcePreview 为 null，samples 自身为 null 时
                        仍会抛 TypeError。后端已保证序列化为 []，
                        前端再兜一层，避免任何来源的脏数据打挂整个界面。 */}
                    <NodeList
                      nodes={(sourcePreview?.samples || outputPreview?.nodes || []) as SubPreviewNode[]}
                      truncatedNote={
                        nodeCount > (sourcePreview?.samples?.length || outputPreview?.nodes?.length || 0)
                          ? `共 ${nodeCount} 个节点，此处仅展示部分`
                          : undefined
                      }
                    />
                  </div>
                </>
              )}
            </>
          )}
        </div>

        <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-900/90 flex items-center justify-end">
          <button
            onClick={onClose}
            className="px-4 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-white dark:bg-slate-800 hover:bg-slate-100 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
