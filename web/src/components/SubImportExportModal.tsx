import React, { useState, useEffect, useMemo } from 'react';
import {
  AlertCircle,
  ArrowDownUp,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  Filter,
  HelpCircle,
  Layers,
  Loader2,
  Upload,
  X,
} from 'lucide-react';
import { exportSubscriptions, importSubscriptions } from '../utils/api';
import { APP_VERSION } from '../utils/version';
import type { ConversionRule, SubProfile } from '../types';
import { useModalBackdrop } from '../hooks/useModalBackdrop';

interface SubImportExportModalProps {
  isOpen: boolean;
  onClose: () => void;
  onImportSuccess: () => void;
  rules: ConversionRule[];
  profiles: SubProfile[];
  initialTab?: 'import' | 'export';
  initialExportScope?: 'all' | 'rules' | 'profiles';
}

const AI_PROMPT_TEMPLATE = `你是一位网络代理与订阅转换配置专家。请帮我将以下 Sub-Store 脚本 / 订阅转换规则 / 策略组配置，转换为 QY-XRAY 支持的规则 JSON 格式。

要求直接输出合法 JSON，可以包含「转换规则 (rules)」和「分流规则 (profiles)」中的任意一项或两项。
格式规范如下：

\`\`\`json
{
  "rules": [
    {
      "name": "香港与台湾节点筛选及重命名",
      "description": "保留港台节点并按地区格式化名称",
      "include_keywords": "HK,香港,TW,台湾",
      "exclude_keywords": "官网,剩余,流量,过期",
      "protocols": "vless,vmess,trojan,ss,shadowsocks,socks5,http,hysteria2,tuic,anytls",
      "filter_expired": true,
      "dedup_by": "host_port",
      "rename_template": "{region} {index:02d} | {name}",
      "keep_original_name": false,
      "sort_by": "region",
      "max_nodes": 0,
      "embed_local_nodes": false,
      "script": "function convert(nodes) {\\n  // 可选：JavaScript 最终过滤/改写脚本，入参为 nodes 数组，必须返回同构数组\\n  return nodes.filter(n => !n.name.includes('测试'));\\n}"
    }
  ],
  "profiles": [
    {
      "name": "基础分流配置",
      "description": "包含自动测速组与常用国内直连分流",
      "groups": [
        {
          "name": "节点选择",
          "type": "select",
          "includes": ["香港自动", "DIRECT"]
        },
        {
          "name": "香港自动",
          "type": "url-test",
          "filter": "香港|HK",
          "url": "http://www.gstatic.com/generate_204",
          "interval": 300,
          "tolerance": 50
        }
      ],
      "rules": [
        "DOMAIN-SUFFIX,google.com,节点选择",
        "GEOIP,CN,DIRECT",
        "MATCH,节点选择"
      ],
      "rule_providers": []
    }
  ]
}
\`\`\`

我的原始规则/Sub-Store脚本内容如下：
（请在此处粘贴你的脚本或规则）
`;

const SAMPLE_RULE_JSON = `{
  "rules": [
    {
      "name": "常用节点清洗与重命名模板",
      "description": "过滤过期节点、按主机端口去重，并格式化节点名称",
      "include_keywords": "HK,TW,SG,JP,US",
      "exclude_keywords": "剩余,官网,到期",
      "protocols": "vless,vmess,trojan,ss,shadowsocks,socks5,http,hysteria2,tuic,anytls",
      "filter_expired": true,
      "dedup_by": "host_port",
      "rename_template": "{region} {index:02d} | {name}",
      "keep_original_name": false,
      "sort_by": "region",
      "max_nodes": 0,
      "script": "function convert(nodes) {\\n  // 脚本拥有最终发言权，可自由增删改查\\n  return nodes;\\n}"
    }
  ]
}`;

const SAMPLE_PROFILE_JSON = `{
  "profiles": [
    {
      "name": "常用策略组与分流方案",
      "description": "包含手动主组、香港/日本自动测速组与直连规则",
      "groups": [
        {
          "name": "节点选择",
          "type": "select",
          "includes": ["香港测速", "日本测速", "DIRECT"]
        },
        {
          "name": "香港测速",
          "type": "url-test",
          "filter": "香港|HK",
          "url": "http://www.gstatic.com/generate_204",
          "interval": 300,
          "tolerance": 50
        },
        {
          "name": "日本测速",
          "type": "url-test",
          "filter": "日本|JP",
          "url": "http://www.gstatic.com/generate_204",
          "interval": 300,
          "tolerance": 50
        }
      ],
      "rules": [
        "DOMAIN-SUFFIX,google.com,节点选择",
        "DOMAIN-KEYWORD,github,节点选择",
        "GEOIP,CN,DIRECT",
        "MATCH,节点选择"
      ],
      "rule_providers": []
    }
  ]
}`;

export const SubImportExportModal: React.FC<SubImportExportModalProps> = ({
  isOpen,
  onClose,
  onImportSuccess,
  rules,
  profiles,
  initialTab = 'import',
  initialExportScope = 'all',
}) => {
  const [activeTab, setActiveTab] = useState<'import' | 'export'>(initialTab);
  const [exportScope, setExportScope] = useState<'all' | 'rules' | 'profiles'>(initialExportScope);

  // 导入状态
  const [importText, setImportText] = useState('');
  const [showAIAssistant, setShowAIAssistant] = useState(false);
  const [copiedPrompt, setCopiedPrompt] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState('');
  const [importSuccessMsg, setImportSuccessMsg] = useState('');

  // 导出状态
  const [exportJSON, setExportJSON] = useState('');
  const [exportLoading, setExportLoading] = useState(false);
  const [copiedExport, setCopiedExport] = useState(false);

  useEffect(() => {
    if (isOpen) {
      setActiveTab(initialTab);
      setExportScope(initialExportScope);
      setImportError('');
      setImportSuccessMsg('');
    }
  }, [isOpen, initialTab, initialExportScope]);

  // 当切换到导出 Tab 或更改范围时，拉取最新导出数据
  useEffect(() => {
    if (isOpen && activeTab === 'export') {
      loadExportData();
    }
  }, [isOpen, activeTab, exportScope]);

  const loadExportData = async () => {
    setExportLoading(true);
    try {
      const data = await exportSubscriptions(exportScope);
      setExportJSON(JSON.stringify(data, null, 2));
    } catch {
      // 降级：从本地 props 组装
      const fallback: Record<string, any> = {
        version: APP_VERSION,
        exported_at: new Date().toISOString(),
      };
      if (exportScope === 'all' || exportScope === 'rules') fallback.rules = rules;
      if (exportScope === 'all' || exportScope === 'profiles') fallback.profiles = profiles;
      setExportJSON(JSON.stringify(fallback, null, 2));
    } finally {
      setExportLoading(false);
    }
  };

  // 智能解析用户录入的 JSON，实时预览待导入项目
  const parsedPreview = useMemo(() => {
    const trimmed = importText.trim();
    if (!trimmed) return null;
    try {
      const parsed = JSON.parse(trimmed);
      let detectedRules: any[] = [];
      let detectedProfiles: any[] = [];

      if (Array.isArray(parsed)) {
        for (const item of parsed) {
          if (item && (item.groups || item.rule_providers)) {
            detectedProfiles.push(item);
          } else if (item && item.name) {
            detectedRules.push(item);
          }
        }
      } else if (parsed && typeof parsed === 'object') {
        if (Array.isArray(parsed.rules)) detectedRules.push(...parsed.rules);
        if (Array.isArray(parsed.profiles)) detectedProfiles.push(...parsed.profiles);
        // 单个对象
        if (detectedRules.length === 0 && detectedProfiles.length === 0) {
          if (parsed.groups || parsed.rule_providers) {
            detectedProfiles.push(parsed);
          } else if (parsed.name) {
            detectedRules.push(parsed);
          }
        }
      }
      return {
        valid: true,
        rules: detectedRules,
        profiles: detectedProfiles,
        total: detectedRules.length + detectedProfiles.length,
      };
    } catch (e) {
      return {
        valid: false,
        error: e instanceof Error ? e.message : '无效的 JSON 格式',
        rules: [],
        profiles: [],
        total: 0,
      };
    }
  }, [importText]);

  const handleCopyPrompt = async () => {
    try {
      await navigator.clipboard.writeText(AI_PROMPT_TEMPLATE);
      setCopiedPrompt(true);
      setTimeout(() => setCopiedPrompt(false), 2000);
    } catch {
      // fallback
    }
  };

  const handleCopyExport = async () => {
    if (!exportJSON) return;
    try {
      await navigator.clipboard.writeText(exportJSON);
      setCopiedExport(true);
      setTimeout(() => setCopiedExport(false), 2000);
    } catch {
      // fallback
    }
  };

  const handleDownloadExport = () => {
    if (!exportJSON) return;
    const blob = new Blob([exportJSON], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    const dateStr = new Date().toISOString().slice(0, 10).replace(/-/g, '');
    a.href = url;
    a.download = `qy-xray-sub-rules-${exportScope}-${dateStr}.json`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  };

  const handleFileUpload = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = (evt) => {
      const content = evt.target?.result as string;
      if (content) {
        setImportText(content);
        setImportError('');
      }
    };
    reader.readAsText(file);
    e.target.value = '';
  };

  const handleExecuteImport = async () => {
    if (!parsedPreview || !parsedPreview.valid || parsedPreview.total === 0) {
      setImportError('请先输入有效的规则 JSON 内容');
      return;
    }
    setImporting(true);
    setImportError('');
    setImportSuccessMsg('');
    try {
      const res = await importSubscriptions(importText);
      const msg = `成功导入 ${res.imported_rules} 条转换规则，${res.imported_profiles} 条分流规则！`;
      setImportSuccessMsg(msg);
      onImportSuccess();
      setTimeout(() => {
        onClose();
      }, 1500);
    } catch (e) {
      setImportError(e instanceof Error ? e.message : '导入失败');
    } finally {
      setImporting(false);
    }
  };

  const backdropProps = useModalBackdrop(onClose);

  if (!isOpen) return null;

  return (
    <div
      className="fixed inset-0 z-[70] bg-slate-950/60 dark:bg-slate-950/80 flex items-center justify-center p-4 animate-in fade-in duration-150"
      {...backdropProps}
    >
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg max-w-2xl w-full max-h-[92vh] flex flex-col overflow-hidden shadow-lg">
        {/* Header */}
        <div className="flex items-center justify-between px-6 py-4 border-b border-slate-200 dark:border-slate-800">
          <div className="flex items-center space-x-2.5">
            <ArrowDownUp size={18} className="text-sky-500 shrink-0" />
            <div>
              <h3 className="text-lg font-bold text-slate-900 dark:text-slate-100">订阅规则导入与导出</h3>
            </div>
          </div>
          <button
            onClick={onClose}
            className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={18} />
          </button>
        </div>

        {/* Tab 栏 */}
        <div className="flex border-b border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950/40 px-6 pt-2">
          <button
            onClick={() => setActiveTab('import')}
            className={`px-4 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
              activeTab === 'import'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                : 'border-transparent text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Upload size={13} />
            <span>导入规则 / 脚本转换</span>
          </button>
          <button
            onClick={() => setActiveTab('export')}
            className={`px-4 py-2 text-xs font-medium border-b-2 transition flex items-center space-x-1.5 cursor-pointer ${
              activeTab === 'export'
                ? 'border-sky-500 text-sky-600 dark:text-sky-400 font-semibold'
                : 'border-transparent text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
            }`}
          >
            <Download size={13} />
            <span>导出配置备份</span>
          </button>
        </div>

        {/* 主体 */}
        <div className="p-6 overflow-y-auto space-y-5 flex-1 text-xs bg-slate-50/50 dark:bg-transparent">
          {/* TAB 1: 导入 */}
          {activeTab === 'import' && (
            <div className="space-y-4">
              {/* 指引折叠区 */}
              <div className="bg-white dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden shadow-xs">
                <button
                  type="button"
                  onClick={() => setShowAIAssistant((prev) => !prev)}
                  className="w-full px-3.5 py-2.5 flex items-center justify-between text-left hover:bg-slate-50 dark:hover:bg-slate-900/60 transition cursor-pointer"
                >
                  <div className="flex items-center space-x-2 text-slate-800 dark:text-slate-300 font-medium">
                    <HelpCircle size={14} className="text-sky-500" />
                    <span>Sub-Store 脚本转换指南与提示词</span>
                  </div>
                  {showAIAssistant ? (
                    <ChevronUp size={14} className="text-slate-500 dark:text-slate-400" />
                  ) : (
                    <ChevronDown size={14} className="text-slate-500 dark:text-slate-400" />
                  )}
                </button>

                {showAIAssistant && (
                  <div className="px-3.5 pb-3.5 pt-1 border-t border-slate-200 dark:border-slate-800/80 space-y-2.5 text-slate-600 dark:text-slate-300">
                    <p className="text-xs text-slate-600 dark:text-slate-400 leading-relaxed">
                      你可以将你现有的 Sub-Store JS 脚本或 Clash/Surge 分流配置与下方预设的 Prompt
                      一同发给 ChatGPT、Claude 或 Gemini，AI 会自动输出本系统可直接导入的 JSON 数据：
                    </p>
                    <div className="flex items-center justify-between bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-3 py-2">
                      <span className="text-xs text-slate-600 dark:text-slate-400">
                        包含 Schema 规范、转换规则与分流规则格式的完整提示词
                      </span>
                      <button
                        type="button"
                        onClick={handleCopyPrompt}
                        className="px-2.5 py-1 rounded-sm bg-sky-500 hover:bg-sky-600 text-white font-medium text-xs transition flex items-center space-x-1 cursor-pointer shadow-xs"
                      >
                        {copiedPrompt ? <Check size={12} /> : <Copy size={12} />}
                        <span>{copiedPrompt ? '已复制' : '复制转换提示词'}</span>
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {/* 工具条与操作 */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <label className="px-2.5 py-1 rounded-sm bg-white dark:bg-slate-800 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 border border-slate-200 dark:border-transparent font-medium text-xs transition flex items-center space-x-1 cursor-pointer shadow-xs">
                    <Upload size={12} />
                    <span>上传 JSON 文件</span>
                    <input
                      type="file"
                      accept=".json,application/json"
                      onChange={handleFileUpload}
                      className="hidden"
                    />
                  </label>
                  <button
                    type="button"
                    onClick={() => {
                      setImportText(SAMPLE_RULE_JSON);
                      setImportError('');
                    }}
                    className="px-2.5 py-1 rounded-sm bg-white dark:bg-slate-800/80 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 border border-slate-200 dark:border-transparent text-xs font-medium transition cursor-pointer shadow-xs"
                  >
                    载入转换规则示例
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setImportText(SAMPLE_PROFILE_JSON);
                      setImportError('');
                    }}
                    className="px-2.5 py-1 rounded-sm bg-white dark:bg-slate-800/80 hover:bg-slate-50 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 border border-slate-200 dark:border-transparent text-xs font-medium transition cursor-pointer shadow-xs"
                  >
                    载入分流规则示例
                  </button>
                </div>
                {importText && (
                  <button
                    type="button"
                    onClick={() => {
                      setImportText('');
                      setImportError('');
                      setImportSuccessMsg('');
                    }}
                    className="text-xs text-slate-500 hover:text-slate-700 dark:hover:text-slate-300 transition cursor-pointer"
                  >
                    清空输入
                  </button>
                )}
              </div>

              {/* JSON 文本框 */}
              <div>
                <textarea
                  value={importText}
                  onChange={(e) => {
                    setImportText(e.target.value);
                    setImportError('');
                    setImportSuccessMsg('');
                  }}
                  rows={8}
                  placeholder={`在此粘贴 JSON 文本，支持以下格式：\n1. 打包格式: { "rules": [...], "profiles": [...] }\n2. 规则数组: [ { "name": "...", ... } ]\n3. 单条规则对象: { "name": "...", "protocols": "...", ... }`}
                  className="w-full bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 text-xs font-mono text-slate-900 dark:text-slate-200 focus:outline-none focus:border-sky-500 focus:ring-1 focus:ring-sky-500 leading-relaxed resize-y shadow-inner"
                />
              </div>

              {/* 错误回显 */}
              {importError && (
                <div className="flex items-center gap-2 p-3 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg text-rose-600 dark:text-rose-400 font-medium">
                  <AlertCircle size={14} className="text-rose-500 shrink-0" />
                  <span>{importError}</span>
                </div>
              )}

              {/* 成功回显 */}
              {importSuccessMsg && (
                <div className="flex items-center gap-2 p-3 bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg text-emerald-700 dark:text-emerald-400 font-medium">
                  <Check size={14} className="text-emerald-600 dark:text-emerald-400 shrink-0" />
                  <span>{importSuccessMsg}</span>
                </div>
              )}

              {/* 实时解析结果预览 */}
              {parsedPreview && (
                <div className="bg-white dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 rounded-lg p-3.5 space-y-2.5 shadow-xs">
                  <div className="flex items-center justify-between text-slate-600 dark:text-slate-400">
                    <span className="font-semibold text-slate-900 dark:text-slate-200">待导入内容识别：</span>
                    {parsedPreview.valid ? (
                      <span className="text-sky-600 dark:text-sky-400 font-medium">
                        已解析到 {parsedPreview.total} 项内容
                      </span>
                    ) : (
                      <span className="text-rose-600 dark:text-rose-400 font-medium">语法解析失败</span>
                    )}
                  </div>

                  {parsedPreview.valid && (
                    <div className="space-y-2">
                      {parsedPreview.rules.length > 0 && (
                        <div>
                          <div className="text-xs text-slate-600 dark:text-slate-400 flex items-center gap-1 mb-1 font-medium">
                            <Filter size={11} className="text-sky-500" />
                            <span>转换规则 ({parsedPreview.rules.length} 条):</span>
                          </div>
                          <div className="flex flex-wrap gap-1.5">
                            {parsedPreview.rules.map((r, i) => (
                              <span
                                key={i}
                                className="px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 text-xs border border-slate-200 dark:border-slate-700/80 font-medium shadow-xs"
                              >
                                {r.name || `未命名规则 ${i + 1}`}
                                {r.script ? ' (带 JS 脚本)' : ''}
                              </span>
                            ))}
                          </div>
                        </div>
                      )}

                      {parsedPreview.profiles.length > 0 && (
                        <div className="pt-2 border-t border-slate-200 dark:border-slate-800/80">
                          <div className="text-xs text-slate-600 dark:text-slate-400 flex items-center gap-1 mb-1 font-medium">
                            <Layers size={11} className="text-sky-500" />
                            <span>分流规则 ({parsedPreview.profiles.length} 条):</span>
                          </div>
                          <div className="flex flex-wrap gap-1.5">
                            {parsedPreview.profiles.map((p, i) => (
                              <span
                                key={i}
                                className="px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 text-xs border border-slate-200 dark:border-slate-700/80 font-medium shadow-xs"
                              >
                                {p.name || `未命名分流 ${i + 1}`} (
                                {p.groups?.length || 0} 组 · {p.rules?.length || 0} 规则)
                              </span>
                            ))}
                          </div>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}

          {/* TAB 2: 导出 */}
          {activeTab === 'export' && (
            <div className="space-y-4">
              <div className="flex items-center justify-between text-slate-700 dark:text-slate-300">
                <span className="font-semibold text-slate-900 dark:text-slate-200">选择导出范围：</span>
                <div className="flex items-center gap-3 text-xs">
                  <label className="flex items-center gap-1.5 cursor-pointer font-medium">
                    <input
                      type="radio"
                      name="scope"
                      value="all"
                      checked={exportScope === 'all'}
                      onChange={() => setExportScope('all')}
                      className="accent-sky-500 cursor-pointer"
                    />
                    <span>全量规则</span>
                  </label>
                  <label className="flex items-center gap-1.5 cursor-pointer font-medium">
                    <input
                      type="radio"
                      name="scope"
                      value="rules"
                      checked={exportScope === 'rules'}
                      onChange={() => setExportScope('rules')}
                      className="accent-sky-500 cursor-pointer"
                    />
                    <span>仅转换规则 ({rules.length})</span>
                  </label>
                  <label className="flex items-center gap-1.5 cursor-pointer font-medium">
                    <input
                      type="radio"
                      name="scope"
                      value="profiles"
                      checked={exportScope === 'profiles'}
                      onChange={() => setExportScope('profiles')}
                      className="accent-sky-500 cursor-pointer"
                    />
                    <span>仅分流规则 ({profiles.length})</span>
                  </label>
                </div>
              </div>

              {/* JSON 预览框 */}
              <div className="relative">
                {exportLoading ? (
                  <div className="h-64 flex items-center justify-center bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg text-slate-500 shadow-inner">
                    <Loader2 size={16} className="animate-spin mr-2" />
                    正在生成导出数据...
                  </div>
                ) : (
                  <textarea
                    readOnly
                    value={exportJSON}
                    rows={12}
                    className="w-full bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg p-3 text-xs font-mono text-slate-900 dark:text-slate-300 leading-relaxed outline-none select-all shadow-inner"
                  />
                )}
              </div>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between bg-white dark:bg-slate-900">
          <button
            type="button"
            onClick={onClose}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent transition cursor-pointer shadow-xs"
          >
            关闭
          </button>

          {activeTab === 'import' && (
            <button
              type="button"
              disabled={importing || !parsedPreview?.valid || !parsedPreview?.total}
              onClick={handleExecuteImport}
              className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
            >
              {importing && <Loader2 size={13} className="animate-spin" />}
              <span>
                {importing
                  ? '导入中...'
                  : `确认导入${parsedPreview?.total ? ` (${parsedPreview.total} 项)` : ''}`}
              </span>
            </button>
          )}

          {activeTab === 'export' && (
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={handleCopyExport}
                disabled={exportLoading || !exportJSON}
                className="px-3.5 py-1.5 rounded-lg text-xs font-medium text-slate-700 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 border border-slate-200 dark:border-transparent disabled:opacity-50 transition flex items-center gap-1.5 cursor-pointer shadow-xs"
              >
                {copiedExport ? <Check size={13} className="text-emerald-500" /> : <Copy size={13} />}
                <span>{copiedExport ? '已复制到剪贴板' : '复制 JSON'}</span>
              </button>
              <button
                type="button"
                onClick={handleDownloadExport}
                disabled={exportLoading || !exportJSON}
                className="px-4 py-1.5 rounded-lg text-xs font-medium text-white bg-sky-500 hover:bg-sky-600 disabled:opacity-50 transition flex items-center space-x-1.5 cursor-pointer shadow-xs"
              >
                <Download size={13} />
                <span>下载 .json 文件</span>
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
