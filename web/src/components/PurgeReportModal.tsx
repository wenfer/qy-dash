import React from 'react';
import { AlertTriangle, Check, Minus, X } from 'lucide-react';
import { PurgeResult } from '../types';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

export interface PurgeReportData {
  name: string;
  result: PurgeResult;
}

interface PurgeReportModalProps {
  report: PurgeReportData | null;
  onClose: () => void;
}

const STAGE_LABELS: Record<string, string> = {
  xray: 'Xray 服务',
  agent: 'Agent 探针',
  dns: 'DNS 解析',
  database: '本地记录',
};

export const PurgeReportModal: React.FC<PurgeReportModalProps> = ({ report, onClose }) => {
  const backdropProps = useModalBackdrop(onClose);
  if (!report) return null;

  const hasWarnings = Boolean(report.result.warnings?.length);

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-md w-full p-5 shadow-lg animate-in fade-in zoom-in-95 duration-150">
        <div className="flex items-center space-x-2.5 mb-4">
          <div
            className={`w-8 h-8 rounded-lg bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 flex items-center justify-center ${
              hasWarnings
                ? 'text-amber-600 dark:text-amber-400'
                : 'text-emerald-600 dark:text-emerald-400'
            }`}
          >
            {hasWarnings ? <AlertTriangle size={18} /> : <Check size={18} />}
          </div>
          <div>
            <h3 className="text-base font-bold text-slate-900 dark:text-white">
              卸载报告 - [{report.name}]
            </h3>
          </div>
        </div>

        <div className="space-y-1.5 mb-4">
          {report.result.steps?.map((step, i) => {
            const tone =
              step.status === 'done'
                ? 'text-emerald-600 dark:text-emerald-400'
                : step.status === 'failed'
                ? 'text-rose-600 dark:text-rose-400'
                : 'text-slate-400 dark:text-slate-500';
            return (
              <div key={i} className="flex items-start gap-2 text-xs">
                <span className={`shrink-0 mt-0.5 ${tone}`}>
                  {step.status === 'done' ? (
                    <Check size={12} />
                  ) : step.status === 'failed' ? (
                    <X size={12} />
                  ) : (
                    <Minus size={12} />
                  )}
                </span>
                <div className="min-w-0">
                  <span className="text-slate-800 dark:text-slate-300 font-medium">
                    {STAGE_LABELS[step.stage] || step.stage}
                  </span>
                  {step.detail && <span className="text-slate-500"> · {step.detail}</span>}
                </div>
              </div>
            );
          })}
        </div>

        {hasWarnings && report.result.warnings ? (
          <div className="p-2.5 rounded-lg bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 mb-4 space-y-1">
            {report.result.warnings.map((w, i) => (
              <p
                key={i}
                className="text-xs text-slate-700 dark:text-slate-300 leading-relaxed font-medium"
              >
                • {w}
              </p>
            ))}
          </div>
        ) : null}

        <div className="flex justify-end pt-2 border-t border-slate-200 dark:border-slate-800">
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            知道了
          </button>
        </div>
      </div>
    </div>
  );
};
