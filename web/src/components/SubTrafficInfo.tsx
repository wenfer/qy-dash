import React, { useMemo } from 'react';
import { Activity, ArrowDownRight, ArrowUpRight, Calendar, Info } from 'lucide-react';
import { parseSubUserInfo } from '../utils/subUserinfo';
import { formatBytes } from '../utils/format';

interface SubTrafficInfoProps {
  userinfo?: string;
  className?: string;
  title?: string;
}

export const SubTrafficInfo: React.FC<SubTrafficInfoProps> = ({
  userinfo,
  className = '',
  title = '上游流量信息',
}) => {
  const parsed = useMemo(() => parseSubUserInfo(userinfo), [userinfo]);

  if (!userinfo || !userinfo.trim()) {
    return null;
  }

  // 如果无法解析出标准键值，降级展示原始字符串
  if (!parsed) {
    return (
      <div
        className={`bg-slate-50 dark:bg-slate-950/50 border border-slate-200 dark:border-slate-800 rounded-md p-2.5 text-xs ${className}`}
        title="上游 subscription-userinfo 原始数据"
      >
        <div className="flex items-center gap-1.5 text-slate-500 dark:text-slate-400 mb-1">
          <Info size={12} className="shrink-0" />
          <span className="font-semibold">{title}</span>
        </div>
        <code className="font-mono text-2xs text-slate-800 dark:text-slate-200 break-all select-all block">
          {userinfo}
        </code>
      </div>
    );
  }

  const { upload = 0, download = 0, total, expire } = parsed;
  const used = upload + download;
  const hasTotal = typeof total === 'number' && total > 0;
  const remaining = hasTotal ? Math.max(0, total - used) : null;
  const percentage = hasTotal ? Math.min(100, Math.max(0, (used / total) * 100)) : 0;

  // 进度条颜色根据使用率渐进
  const barColor =
    percentage >= 90
      ? 'bg-rose-500'
      : percentage >= 75
      ? 'bg-amber-500'
      : 'bg-sky-500 dark:bg-sky-400';

  // 到期时间计算
  let expireText = '';
  let expireStatus: 'expired' | 'warning' | 'normal' | 'permanent' | null = null;
  if (typeof expire === 'number') {
    if (expire === 0) {
      expireText = '长期有效';
      expireStatus = 'permanent';
    } else {
      const expDate = expire > 1e11 ? new Date(expire) : new Date(expire * 1000);
      if (!Number.isNaN(expDate.getTime())) {
        const formattedDate = expDate.toLocaleDateString('zh-CN', {
          year: 'numeric',
          month: '2-digit',
          day: '2-digit',
        });
        const diffMs = expDate.getTime() - Date.now();
        const diffDays = Math.ceil(diffMs / (86400 * 1000));
        if (diffDays < 0) {
          expireText = `${formattedDate} (已到期)`;
          expireStatus = 'expired';
        } else if (diffDays <= 7) {
          expireText = `${formattedDate} (${diffDays}天后到期)`;
          expireStatus = 'warning';
        } else {
          expireText = `${formattedDate} (剩余${diffDays}天)`;
          expireStatus = 'normal';
        }
      }
    }
  }

  return (
    <div
      className={`bg-slate-50/80 dark:bg-slate-950/60 border border-slate-200/90 dark:border-slate-800/90 rounded-md p-2.5 text-xs space-y-2 ${className}`}
      title={`上游 subscription-userinfo: ${userinfo}`}
    >
      {/* 头部摘要：已用/总量与到期时间 */}
      <div className="flex items-center justify-between gap-2 min-w-0">
        <div className="flex items-center gap-1.5 min-w-0 text-slate-700 dark:text-slate-300">
          <Activity size={13} className="text-sky-500 shrink-0" />
          <span className="font-semibold text-slate-900 dark:text-slate-100">
            {hasTotal ? (
              <>
                已用 <span className="tabular-nums font-mono text-sky-600 dark:text-sky-400">{formatBytes(used)}</span>
                <span className="text-slate-400 mx-1">/</span>
                总计 <span className="tabular-nums font-mono">{formatBytes(total)}</span>
              </>
            ) : (
              <>
                已用流量 <span className="tabular-nums font-mono text-sky-600 dark:text-sky-400">{formatBytes(used)}</span>
              </>
            )}
          </span>
          {hasTotal && (
            <span className="text-2xs text-slate-500 dark:text-slate-400 hidden sm:inline tabular-nums">
              (余 {formatBytes(remaining ?? 0)})
            </span>
          )}
        </div>

        {expireText && (
          <div
            className={`flex items-center gap-1 text-2xs px-1.5 py-0.5 rounded-sm font-medium border shrink-0 ${
              expireStatus === 'expired'
                ? 'bg-rose-50 dark:bg-rose-950/40 text-rose-600 dark:text-rose-400 border-rose-200 dark:border-rose-800'
                : expireStatus === 'warning'
                ? 'bg-amber-50 dark:bg-amber-950/40 text-amber-600 dark:text-amber-400 border-amber-200 dark:border-amber-800'
                : expireStatus === 'permanent'
                ? 'bg-emerald-50 dark:bg-emerald-950/40 text-emerald-600 dark:text-emerald-400 border-emerald-200 dark:border-emerald-800'
                : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 border-slate-200 dark:border-slate-700'
            }`}
          >
            <Calendar size={11} className="shrink-0 opacity-75" />
            <span>{expireText}</span>
          </div>
        )}
      </div>

      {/* 进度条（当存在总流量配额时） */}
      {hasTotal && (
        <div className="space-y-1">
          <div className="w-full bg-slate-200 dark:bg-slate-800 h-1.5 rounded-full overflow-hidden">
            <div
              className={`h-full transition-[width] duration-200 ease-out rounded-full ${barColor}`}
              style={{ width: `${percentage}%` }}
            />
          </div>
        </div>
      )}

      {/* 细分指标：上下行统计 */}
      {(upload > 0 || download > 0) && (
        <div className="flex items-center gap-3 text-2xs text-slate-500 dark:text-slate-400 pt-0.5">
          <span className="inline-flex items-center gap-0.5 tabular-nums">
            <ArrowUpRight size={11} className="text-slate-400 dark:text-slate-500" />
            上行 {formatBytes(upload)}
          </span>
          <span className="inline-flex items-center gap-0.5 tabular-nums">
            <ArrowDownRight size={11} className="text-slate-400 dark:text-slate-500" />
            下行 {formatBytes(download)}
          </span>
          {hasTotal && (
            <span className="ml-auto font-mono text-2xs text-slate-400 dark:text-slate-500">
              {percentage.toFixed(1)}%
            </span>
          )}
        </div>
      )}
    </div>
  );
};
