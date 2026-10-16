import React from 'react';
import { AlertCircle, CheckCircle2, Loader2, Timer, X } from 'lucide-react';
import type { SubOutputPreview, SubPreviewNode, SubSourcePreview } from '../types';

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
    return <span className="text-[11px] text-slate-500">无协议数据</span>;
  }
  return (
    <div className="flex flex-wrap gap-1.5">
      {entries.map(([proto, count]) => (
        <span
          key={proto}
          className="text-[11px] px-2 py-0.5 rounded bg-slate-800 border border-slate-700 text-slate-300 font-mono tabular-nums"
        >
          {proto} {count}
        </span>
      ))}
    </div>
  );
}

function NodeList({ nodes, truncatedNote }: { nodes: SubPreviewNode[]; truncatedNote?: string }) {
  if (!nodes || nodes.length === 0) {
    return <div className="text-[11px] text-slate-500">没有可展示的节点</div>;
  }
  return (
    <div className="space-y-1 max-h-64 overflow-y-auto pr-1">
      {nodes.map((n, idx) => (
        <div
          key={`${n.protocol}-${n.host}-${n.port}-${idx}`}
          className="flex items-center gap-2 text-[11px] bg-slate-950/60 border border-slate-800 rounded px-2.5 py-1.5"
        >
          <span className="font-mono text-sky-400/90 w-16 shrink-0 truncate">{n.protocol}</span>
          <span className="text-slate-200 flex-1 min-w-0 truncate">{n.name || '(无名称)'}</span>
          <span className="font-mono text-slate-500 shrink-0 truncate max-w-[45%]">
            {n.host}:{n.port}
          </span>
        </div>
      ))}
      {truncatedNote && <div className="text-[10px] text-amber-400/90 pt-1">{truncatedNote}</div>}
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
  if (!isOpen) return null;

  const preview = sourcePreview || outputPreview;
  const ok = preview?.ok;
  const elapsed = preview?.elapsed_ms ?? 0;
  const nodeCount = preview?.node_count ?? 0;

  return (
    <div className="fixed inset-0 z-[70] bg-slate-950/85 flex items-center justify-center p-4 animate-in fade-in duration-150">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-2xl w-full max-h-[88vh] flex flex-col overflow-hidden">
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-800">
          <div>
            <h3 className="font-semibold text-slate-100 text-sm">{title}</h3>
            <p className="text-[11px] text-slate-400 mt-0.5">使用真实数据试跑转换管道</p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        <div className="p-6 space-y-4 overflow-y-auto flex-1">
          {loading && (
            <div className="flex items-center justify-center gap-2 py-10 text-slate-400 text-xs">
              <Loader2 size={16} className="animate-spin" />
              正在拉取并解析...
            </div>
          )}

          {!loading && !preview && (
            <div className="text-xs text-slate-500 py-6 text-center">暂无预览数据</div>
          )}

          {!loading && preview && (
            <>
              <div className="flex items-center gap-2 rounded-lg px-3 py-2.5 border border-slate-800 bg-slate-950/60 text-xs">
                {ok ? (
                  <CheckCircle2 size={14} className="text-emerald-400 shrink-0" />
                ) : (
                  <AlertCircle size={14} className="text-rose-400 shrink-0" />
                )}
                <span className={ok ? 'text-slate-200' : 'text-rose-300'}>
                  {ok ? '解析成功' : `解析失败：${preview.error || '未知错误'}`}
                </span>
              </div>

              {ok && (
                <>
                  <div className="grid grid-cols-3 gap-3">
                    <div className="bg-slate-950/60 border border-slate-800 rounded-lg px-3 py-2.5">
                      <div className="text-[10px] text-slate-400">节点总数</div>
                      <div className="text-lg font-semibold text-slate-100 tabular-nums">
                        {nodeCount}
                      </div>
                    </div>
                    <div className="bg-slate-950/60 border border-slate-800 rounded-lg px-3 py-2.5">
                      <div className="text-[10px] text-slate-400">耗时</div>
                      <div className="text-lg font-semibold text-slate-100 tabular-nums flex items-center gap-1">
                        <Timer size={13} className="text-slate-400" />
                        {elapsed}
                        <span className="text-[10px] text-slate-400 font-normal">ms</span>
                      </div>
                    </div>
                    <div className="bg-slate-950/60 border border-slate-800 rounded-lg px-3 py-2.5">
                      <div className="text-[10px] text-slate-400">
                        {sourcePreview ? '识别格式' : '输出格式'}
                      </div>
                      <div className="text-sm font-semibold text-slate-100 font-mono mt-1 truncate">
                        {sourcePreview ? sourcePreview.format_detected : outputPreview?.format}
                      </div>
                    </div>
                  </div>

                  <div className="space-y-2">
                    <div className="text-[11px] text-slate-400">协议分布</div>
                    <ProtocolBreakdown breakdown={preview.protocol_breakdown || {}} />
                  </div>

                  {sourcePreview?.userinfo && (
                    <div className="space-y-1">
                      <div className="text-[11px] text-slate-400">上游流量信息</div>
                      <code className="text-[11px] font-mono text-slate-300 bg-slate-950/60 border border-slate-800 rounded px-2.5 py-1.5 block break-all">
                        {sourcePreview.userinfo}
                      </code>
                    </div>
                  )}

                  {outputPreview && outputPreview.skipped ? (
                    <div className="text-[11px] text-amber-300 bg-slate-950 border border-slate-800 rounded-lg px-2.5 py-1.5">
                      已跳过 {outputPreview.skipped} 个节点：当前格式（{outputPreview.format}）
                      不支持 REALITY / Hysteria2 / TUIC 等特性
                    </div>
                  ) : null}

                  {outputPreview && outputPreview.warnings && outputPreview.warnings.length > 0 ? (
                    <div className="space-y-1">
                      <div className="text-[11px] text-slate-400">
                        转换告警（{outputPreview.warnings.length}）
                      </div>
                      <div className="max-h-40 overflow-y-auto space-y-1 rounded-lg border border-slate-800 bg-slate-950 px-2.5 py-1.5">
                        {outputPreview.warnings.map((w, i) => (
                          <div key={i} className="text-[11px] text-amber-300/90 break-all">
                            • {w}
                          </div>
                        ))}
                      </div>
                    </div>
                  ) : null}

                  <div className="space-y-2">
                    <div className="text-[11px] text-slate-400">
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

        <div className="px-6 py-3.5 border-t border-slate-800 flex items-center justify-end">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-300 hover:text-white bg-slate-800 hover:bg-slate-700 transition cursor-pointer"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};