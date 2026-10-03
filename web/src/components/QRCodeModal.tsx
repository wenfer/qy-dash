import React, { useState } from 'react';
import { ServerWithStats } from '../types';
import { QRCodeSVG } from 'qrcode.react';
import { X, Copy, Check } from 'lucide-react';

interface QRCodeModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
}

export const QRCodeModal: React.FC<QRCodeModalProps> = ({ isOpen, onClose, item }) => {
  const [copied, setCopied] = useState(false);

  if (!isOpen || !item || !item.node) return null;

  const { server: s, node } = item;
  const link = node.share_link;

  const handleCopy = () => {
    navigator.clipboard.writeText(link);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-4">
      <div className="bg-slate-900 border border-slate-800 rounded-xl max-w-md w-full p-6 shadow-2xl relative text-center">
        <div className="flex justify-between items-center mb-4 text-left">
          <div>
            <h3 className="text-base font-bold text-white">客户端连接与二维码</h3>
            <p className="text-[11px] text-slate-400 font-mono">{s.name}</p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-white p-1 rounded hover:bg-slate-800 transition"
          >
            <X size={18} />
          </button>
        </div>

        {/* QR Code Container */}
        <div className="bg-white p-4 rounded-xl inline-block shadow-inner mx-auto my-1">
          <QRCodeSVG value={link} size={200} level="M" />
        </div>

        {/* Node Specs breakdown */}
        <div className="text-left text-xs bg-slate-950 p-3 rounded-lg border border-slate-800/80 my-3 font-mono space-y-1 text-slate-300">
          <div>
            <span className="text-slate-500">连接地址:</span> {node.domain || s.host}
          </div>
          <div>
            <span className="text-slate-500">监听端口:</span> {node.listen_port}
          </div>
          <div>
            <span className="text-slate-500">协议安全:</span> VLESS + XTLS-Reality
          </div>
          <div>
            <span className="text-slate-500">伪装域名:</span> {node.server_name}
          </div>
          <div className="truncate">
            <span className="text-slate-500">用户UUID:</span> {node.uuid}
          </div>
        </div>

        {/* Link Textarea */}
        <div className="text-left mb-3">
          <label className="block text-[11px] font-medium text-slate-400 mb-1">
            VLESS 分享链接
          </label>
          <textarea
            readOnly
            rows={2}
            value={link}
            className="w-full bg-slate-950 border border-slate-800 rounded-lg p-2 text-[11px] text-slate-300 font-mono select-all focus:outline-none"
          />
        </div>

        <button
          onClick={handleCopy}
          className={`w-full py-2.5 rounded-lg text-xs font-medium transition flex items-center justify-center space-x-1.5 ${
            copied
              ? 'bg-emerald-500 text-white'
              : 'bg-sky-500 hover:bg-sky-600 text-white shadow-sm'
          }`}
        >
          {copied ? (
            <>
              <Check size={14} />
              <span>已复制到剪贴板！</span>
            </>
          ) : (
            <>
              <Copy size={14} />
              <span>一键复制客户端分享链接</span>
            </>
          )}
        </button>
      </div>
    </div>
  );
};
