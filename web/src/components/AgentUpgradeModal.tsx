import React, { useState } from 'react';
import { ArrowUpCircle, Check, Copy } from 'lucide-react';

export interface UpgradeInfo {
  serverName: string;
  mode: string;
  message: string;
  command?: string;
}

interface AgentUpgradeModalProps {
  isOpen: boolean;
  onClose: () => void;
  upgradeInfo: UpgradeInfo | null;
}

export const AgentUpgradeModal: React.FC<AgentUpgradeModalProps> = ({
  isOpen,
  onClose,
  upgradeInfo,
}) => {
  const [copied, setCopied] = useState(false);

  if (!isOpen || !upgradeInfo) return null;

  const handleCopy = () => {
    if (upgradeInfo.command) {
      navigator.clipboard.writeText(upgradeInfo.command);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-950/85 flex items-center justify-center p-4">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-lg w-full p-6 shadow-lg relative animate-in fade-in zoom-in-95 duration-150">
        <div className="flex items-center space-x-2.5 mb-4">
          <div className="w-8 h-8 rounded-lg bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 flex items-center justify-center text-sky-600 dark:text-sky-400">
            <ArrowUpCircle size={18} />
          </div>
          <div>
            <h3 className="text-base font-bold text-slate-900 dark:text-white">
              探针 Agent 升级与维护 - [{upgradeInfo.serverName}]
            </h3>
          </div>
        </div>

        <div
          className={`p-3 rounded-lg mb-4 text-xs leading-relaxed border ${
            upgradeInfo.mode === 'online'
              ? 'bg-emerald-50 dark:bg-slate-800/80 border-emerald-200 dark:border-slate-700 text-emerald-800 dark:text-emerald-400 font-medium'
              : 'bg-slate-50 dark:bg-slate-800/80 border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300'
          }`}
        >
          {upgradeInfo.message}
        </div>

        {upgradeInfo.command && (
          <div className="space-y-2 mb-5">
            <label className="text-xs text-slate-700 dark:text-slate-400 font-semibold block">
              一键安装与升级命令:
            </label>
            <div className="bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 font-mono text-[11px] text-slate-900 dark:text-slate-200 break-all select-all relative group shadow-inner">
              {upgradeInfo.command}
            </div>
            <p className="text-[11px] text-slate-500 leading-relaxed">
              提示：若在线更新未生效，可登录主机执行上方命令平滑覆盖并重新加载守护进程。
            </p>
          </div>
        )}

        <div className="flex items-center justify-end space-x-2 pt-3 border-t border-slate-200 dark:border-slate-800/80">
          {upgradeInfo.command && (
            <button
              onClick={handleCopy}
              className="px-3.5 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-600 text-xs font-semibold text-white transition flex items-center space-x-1.5 cursor-pointer shadow-sm"
            >
              {copied ? (
                <>
                  <Check size={13} className="text-white" />
                  <span>已复制命令</span>
                </>
              ) : (
                <>
                  <Copy size={13} />
                  <span>复制命令</span>
                </>
              )}
            </button>
          )}
          <button
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs font-medium text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-sm"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
