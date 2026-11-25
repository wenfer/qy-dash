import React, { useEffect, useState } from 'react';
import { ServerWithStats } from '../types';
import { QRCodeSVG } from 'qrcode.react';
import { X, Copy, Check } from 'lucide-react';
import { formatNodeName } from '../utils/format';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface QRCodeModalProps {
  isOpen: boolean;
  onClose: () => void;
  item: ServerWithStats | null;
  customLink?: string;
  customTitle?: string;
}

export const QRCodeModal: React.FC<QRCodeModalProps> = ({
  isOpen,
  onClose,
  item,
  customLink,
  customTitle,
}) => {
  const [copied, setCopied] = useState(false);
  const [selectedNodeIndex, setSelectedNodeIndex] = useState(0);

  const backdropProps = useModalBackdrop(onClose);
  const nodes = item?.nodes?.length ? item.nodes : item?.node ? [item.node] : [];
  const selectedNode = nodes[selectedNodeIndex] || nodes[0];
  const link = customLink || selectedNode?.share_link || '';

  useEffect(() => {
    if (isOpen) {
      setSelectedNodeIndex(0);
      setCopied(false);
    }
  }, [isOpen, item?.server.id]);

  if (!isOpen || !link) return null;

  const nodeName = item ? formatNodeName(item.server.country_code, item.server.name) : '';
  const title = customTitle || nodeName || (item ? `${item.server.name}` : '节点二维码');

  const handleCopy = () => {
    navigator.clipboard.writeText(link);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  return (
    <div
      className="fixed inset-0 z-50 backdrop-blur-md bg-slate-950/60 dark:bg-slate-950/85 flex items-center justify-center p-4"
      {...backdropProps}
    >
      <div className="glass-modal rounded-lg max-w-md w-full p-6 relative text-center">
        <div className="flex justify-between items-center mb-4 text-left">
          <div>
            <h3 className="text-base font-semibold text-slate-900 dark:text-white">客户端连接与二维码</h3>
            <p className="text-xs text-slate-500 dark:text-slate-400">{title}</p>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-700 dark:hover:text-white p-1 rounded-sm hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {!customLink && nodes.length > 1 && (
          <div className="grid grid-cols-2 gap-2 mb-3" role="tablist" aria-label="选择协议节点">
            {nodes.map((node, index) => (
              <button
                key={node.id || `${node.protocol}-${node.listen_port}`}
                type="button"
                role="tab"
                aria-selected={selectedNodeIndex === index}
                onClick={() => { setSelectedNodeIndex(index); setCopied(false); }}
                className={`rounded-md border px-3 py-2 text-xs text-left transition ${selectedNodeIndex === index ? 'border-accent/25 bg-accent/10 text-accent dark:bg-accent/10/30 dark:text-accent' : 'border-slate-200 text-slate-600 dark:border-slate-800 dark:text-slate-400'}`}
              >
                <span className="block font-medium">{node.protocol === 'hysteria2' ? 'Hysteria2' : 'VLESS Reality'}</span>
                <span className="font-mono">{node.transport === 'udp-quic' ? 'UDP/QUIC' : 'TCP'} : {node.listen_port}</span>
              </button>
            ))}
          </div>
        )}

        {/* QR Code Container */}
        <div className="bg-white p-3.5 rounded-md inline-block mx-auto my-1 border border-slate-200 dark:border-transparent shadow-xs">
          <QRCodeSVG value={link} size={200} level="M" />
        </div>

        {/* Node Specs breakdown if item has node */}
        {selectedNode && (
          <div className="text-left text-xs bg-white/50 dark:bg-white/[0.05] p-3 rounded-lg border border-slate-200 dark:border-slate-800/80 my-3 font-mono space-y-1 text-slate-700 dark:text-slate-300">
            {nodeName && (
              <div>
                <span className="text-slate-500">节点名称:</span> {nodeName}
              </div>
            )}
            <div>
              <span className="text-slate-500">连接地址:</span> {selectedNode.domain || item?.server.host}
            </div>
            <div>
              <span className="text-slate-500">监听端口:</span> {selectedNode.listen_port} / {selectedNode.transport === 'udp-quic' ? 'UDP' : 'TCP'}
            </div>
            <div>
              <span className="text-slate-500">协议安全:</span> {selectedNode.protocol}
            </div>
            {selectedNode.server_name && (
              <div>
                <span className="text-slate-500">服务名称:</span> {selectedNode.server_name}
              </div>
            )}
          </div>
        )}

        {/* Link Textarea */}
        <div className="text-left mb-3">
          <label className="block text-xs font-medium text-slate-600 dark:text-slate-400 mb-1">
            分享导入链接
          </label>
          <textarea
            readOnly
            rows={2}
            value={link}
            className="w-full bg-white/50 dark:bg-white/[0.05] border border-slate-200 dark:border-slate-800 rounded-lg p-2 text-xs text-slate-800 dark:text-slate-300 font-mono select-all focus:outline-none"
          />
        </div>

        <button
          onClick={handleCopy}
          className={`w-full py-2.5 rounded-lg text-xs font-medium transition flex items-center justify-center space-x-1.5 cursor-pointer shadow-xs ${
            copied
              ? 'bg-ok hover:bg-ok text-white'
              : 'bg-accent hover:bg-accent/85 text-white'
          }`}
        >
          {copied ? (
            <>
              <Check size={14} />
              <span>已复制到剪贴板</span>
            </>
          ) : (
            <>
              <Copy size={14} />
              <span>复制分享链接</span>
            </>
          )}
        </button>
      </div>
    </div>
  );
};
