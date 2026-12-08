import React, { useState } from 'react';
import { ArrowUpCircle, Check, Copy } from 'lucide-react';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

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

  const backdropProps = useModalBackdrop(onClose, isOpen);

  if (!isOpen || !upgradeInfo) return null;

  const handleCopy = () => {
    if (upgradeInfo.command) {
      navigator.clipboard.writeText(upgradeInfo.command);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 glass-backdrop flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="glass-modal rounded-xl max-w-lg w-full p-6 relative animate-in fade-in zoom-in-95 duration-150">
        <div className="flex items-center space-x-2 mb-4">
          <ArrowUpCircle size={18} className="text-accent shrink-0" />
          <h3 className="text-base font-semibold text-slate-900 dark:text-white">
            探针 Agent 升级与维护 - [{upgradeInfo.serverName}]
          </h3>
        </div>

        <div className="p-3 rounded-lg mb-4 text-xs leading-relaxed glass-section text-slate-700 dark:text-slate-300 font-medium">
          {upgradeInfo.message}
        </div>

        {upgradeInfo.command && (
          <div className="space-y-2 mb-5">
            <label className="text-xs text-slate-700 dark:text-slate-400 font-semibold block">
              一键安装与升级命令:
            </label>
            <div className="glass-section rounded-lg p-3 font-mono text-xs text-slate-900 dark:text-slate-200 break-all select-all relative group">
              {upgradeInfo.command}
            </div>
          </div>
        )}

        <div className="flex items-center justify-end space-x-2 pt-3 border-t border-slate-200/70 dark:border-white/10">
          {upgradeInfo.command && (
            <button
              onClick={handleCopy}
              className="px-3.5 py-1.5 rounded-lg bg-accent hover:bg-accent/85 text-xs font-semibold text-white transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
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
            className="px-3.5 py-1.5 rounded-lg glass-btn text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
