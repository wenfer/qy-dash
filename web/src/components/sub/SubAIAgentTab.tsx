import React, { useState, useEffect, useRef } from 'react';
import {
  Bot,
  Send,
  Settings,
  Link2,
  Check,
  X,
  ThumbsUp,
  ThumbsDown,
  Copy,
  CheckCircle2,
  AlertCircle,
  AlertTriangle,
  RefreshCw,
  ChevronDown,
  ChevronRight,
  ShieldCheck,
  Clock,
  Trash2,
  ArrowRight,
  HelpCircle,
  ExternalLink,
  ShieldAlert,
} from 'lucide-react';
import {
  getAIConfig,
  saveAIConfig,
  testAIConnection,
  sendAIChat,
  applyAIPlan,
  submitAIFeedback,
  listMCPTokens,
  issueMCPToken,
  revokeMCPToken,
  listMCPConfirmations,
  approveMCPConfirmation,
  rejectMCPConfirmation,
} from '../../utils/api';
import { copyToClipboard } from '../../utils/clipboard';
import type {
  AIAgentConfig,
  AgentChatResponse,
  AgentMessage,
  AgentPlan,
  AgentAsk,
  AgentToolProgress,
  AgentMCPToken,
  AgentConfirmation,
  SubOutputPreview,
} from '../../types';

interface SubAIAgentTabProps {
  onSwitchTab?: (tab: 'outputs' | 'sources' | 'rules' | 'profiles' | 'nodes') => void;
  onRefreshData?: () => void;
}

interface ChatItem {
  id: string;
  role: 'user' | 'assistant';
  content?: string;
  isError?: boolean;
  toolProgress?: AgentToolProgress[];
  plan?: AgentPlan;
  ask?: AgentAsk;
  preview?: SubOutputPreview;
  subUrl?: string;
  tokensUsed?: number;
  traceId?: string;
  feedbackGiven?: boolean;
}

export const SubAIAgentTab: React.FC<SubAIAgentTabProps> = ({ onSwitchTab, onRefreshData }) => {
  // AI Config state
  const [config, setConfig] = useState<AIAgentConfig | null>(null);
  const [configModalOpen, setConfigModalOpen] = useState(false);
  const [testingConnection, setTestingConnection] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; model?: string; latency_ms?: number; error?: string } | null>(null);

  // MCP state
  const [mcpModalOpen, setMCPModalOpen] = useState(false);
  const [mcpTokens, setMcpTokens] = useState<AgentMCPToken[]>([]);
  const [pendingConfirmations, setPendingConfirmations] = useState<AgentConfirmation[]>([]);
  const [confirmationModalOpen, setConfirmationModalOpen] = useState(false);
  const [newMCPUrl, setNewMCPUrl] = useState<string | null>(null);
  const [copiedUrl, setCopiedUrl] = useState(false);

  // Chat conversation state
  const [messages, setMessages] = useState<ChatItem[]>([]);
  const [inputMessage, setInputMessage] = useState('');
  const [loading, setLoading] = useState(false);
  const [applyingPlanId, setApplyingPlanId] = useState<string | null>(null);
  const [sessionId, setSessionId] = useState<string>('');

  const chatEndRef = useRef<HTMLDivElement>(null);

  // Load config & MCP info on mount
  useEffect(() => {
    loadConfig();
    loadMCPData();
  }, []);

  useEffect(() => {
    chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, loading]);

  const loadConfig = async () => {
    try {
      const cfg = await getAIConfig();
      setConfig(cfg);
    } catch (e) {
      console.error('Failed to load AI config:', e);
    }
  };

  const loadMCPData = async () => {
    try {
      const [tokens, confirms] = await Promise.all([
        listMCPTokens().catch(() => []),
        listMCPConfirmations().catch(() => []),
      ]);
      setMcpTokens(Array.isArray(tokens) ? tokens : []);
      setPendingConfirmations(Array.isArray(confirms) ? confirms : []);
    } catch (e) {
      console.error('Failed to load MCP info:', e);
      setMcpTokens([]);
      setPendingConfirmations([]);
    }
  };

  const handleSendMessage = async (textToSend?: string) => {
    const text = (textToSend || inputMessage).trim();
    if (!text || loading) return;

    if (!config?.base_url) {
      setConfigModalOpen(true);
      return;
    }

    const userItemId = 'msg_' + Date.now();
    const newUserItem: ChatItem = {
      id: userItemId,
      role: 'user',
      content: text,
    };

    setMessages((prev) => [...prev, newUserItem]);
    if (!textToSend) {
      setInputMessage('');
    }
    setLoading(true);

    // Build dialogue history
    const historyPayload: AgentMessage[] = messages.map((m) => ({
      role: m.role,
      content: m.content || (m.plan ? `[提出了配置方案: ${m.plan.summary}]` : ''),
    }));

    try {
      const res = await sendAIChat({
        session_id: sessionId,
        message: text,
        history: historyPayload,
      });

      if (res.session_id) {
        setSessionId(res.session_id);
      }

      const assistantItem: ChatItem = {
        id: 'asst_' + Date.now(),
        role: 'assistant',
        content: res.content,
        toolProgress: res.tool_progress,
        plan: res.plan,
        ask: res.ask,
        preview: res.preview,
        subUrl: res.sub_url,
        tokensUsed: res.tokens_used,
        traceId: res.trace_id,
      };

      setMessages((prev) => [...prev, assistantItem]);
    } catch (err: any) {
      const errorItem: ChatItem = {
        id: 'err_' + Date.now(),
        role: 'assistant',
        content: `请求处理失败: ${err.message || '网络连接或接口异常'}`,
        isError: true,
      };
      setMessages((prev) => [...prev, errorItem]);
    } finally {
      setLoading(false);
    }
  };

  const handleApplyPlan = async (itemIndex: number, plan: AgentPlan) => {
    setApplyingPlanId(plan.plan_id);
    try {
      const res = await applyAIPlan({
        session_id: sessionId,
        plan: plan,
      });

      // Update message with execution preview result
      setMessages((prev) => {
        const copy = [...prev];
        const item = { ...copy[itemIndex] };
        item.preview = res.preview;
        item.subUrl = res.sub_url;
        copy[itemIndex] = item;
        return copy;
      });

      if (onRefreshData) {
        onRefreshData();
      }
    } catch (err: any) {
      alert(`应用配置失败: ${err.message || '未知错误'}`);
    } finally {
      setApplyingPlanId(null);
    }
  };

  const handleTogglePlanStep = (messageIndex: number, stepIndex: number) => {
    setMessages((prev) => {
      const copy = [...prev];
      const item = { ...copy[messageIndex] };
      if (!item.plan) return prev;
      const planCopy = { ...item.plan };
      const stepsCopy = [...planCopy.steps];
      const step = { ...stepsCopy[stepIndex] };
      step.cancelled = !step.cancelled;
      stepsCopy[stepIndex] = step;
      planCopy.steps = stepsCopy;
      item.plan = planCopy;
      copy[messageIndex] = item;
      return copy;
    });
  };

  const handleFeedback = async (item: ChatItem, verdict: 'adopt' | 'modify' | 'reject') => {
    if (!item.plan || !item.traceId) return;
    try {
      await submitAIFeedback({
        trace_id: item.traceId,
        session_id: sessionId,
        plan_id: item.plan.plan_id,
        verdict,
        model: config?.model,
      });
      setMessages((prev) =>
        prev.map((m) => (m.id === item.id ? { ...m, feedbackGiven: true } : m))
      );
    } catch (e) {
      console.error('Feedback failed:', e);
    }
  };

  const handleCopy = async (text: string) => {
    const ok = await copyToClipboard(text);
    if (ok) {
      setCopiedUrl(true);
      setTimeout(() => setCopiedUrl(false), 2000);
    }
  };

  return (
    <div className="flex flex-col h-[calc(100vh-12rem)] min-h-[500px] bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
      {/* 顶部工具栏 */}
      <div className="flex items-center justify-between px-4 py-2.5 bg-slate-50 dark:bg-slate-950/70 border-b border-slate-200 dark:border-slate-800 shrink-0">
        <div className="flex items-center gap-2.5">
          <div className="w-7 h-7 rounded-md bg-sky-500/10 dark:bg-sky-500/20 text-sky-600 dark:text-sky-400 flex items-center justify-center font-medium">
            <Bot size={16} />
          </div>
          <div>
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold text-slate-800 dark:text-slate-100">
                订阅转换 AI 助手
              </span>
              {config?.base_url ? (
                <span className="inline-flex items-center px-1.5 py-0.5 rounded text-2xs bg-emerald-50 dark:bg-emerald-950/60 text-emerald-600 dark:text-emerald-400 border border-emerald-200/60 dark:border-emerald-800/60">
                  <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 mr-1.5" />
                  {config.model || '已连接'}
                </span>
              ) : (
                <span className="inline-flex items-center px-1.5 py-0.5 rounded text-2xs bg-slate-100 dark:bg-slate-800 text-slate-500 border border-slate-200 dark:border-slate-700">
                  未配置 AI 接口
                </span>
              )}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2">
          {/* MCP 双确认待审批角标 */}
          {Array.isArray(pendingConfirmations) && pendingConfirmations.length > 0 && (
            <button
              onClick={() => setConfirmationModalOpen(true)}
              className="px-2.5 py-1 rounded text-xs font-medium bg-amber-500 hover:bg-amber-600 text-white transition flex items-center gap-1.5 cursor-pointer shadow-xs"
            >
              <ShieldAlert size={13} />
              <span>待审批 ({pendingConfirmations.length})</span>
            </button>
          )}

          {/* MCP 临时地址管理 */}
          <button
            onClick={() => {
              loadMCPData();
              setMCPModalOpen(true);
            }}
            className="px-2.5 py-1 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800 transition flex items-center gap-1.5 border border-slate-200 dark:border-slate-700 cursor-pointer"
          >
            <Link2 size={13} />
            <span>MCP 临时地址</span>
            {Array.isArray(mcpTokens) && mcpTokens.length > 0 && (
              <span className="px-1.5 py-0.5 rounded text-2xs bg-slate-200 dark:bg-slate-700 text-slate-700 dark:text-slate-300 font-medium">
                {mcpTokens.length}
              </span>
            )}
          </button>

          {/* 接口设置 */}
          <button
            onClick={() => setConfigModalOpen(true)}
            className="px-2.5 py-1 rounded-md text-xs font-medium text-slate-700 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800 transition flex items-center gap-1.5 border border-slate-200 dark:border-slate-700 cursor-pointer"
          >
            <Settings size={13} />
            <span>配置接口</span>
          </button>

          {/* 清空对话 */}
          {messages.length > 0 && (
            <button
              onClick={() => {
                if (confirm('确定清空当前对话记录吗？')) {
                  setMessages([]);
                  setSessionId('');
                }
              }}
              title="清空对话"
              className="p-1.5 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-800 transition cursor-pointer"
            >
              <Trash2 size={13} />
            </button>
          )}
        </div>
      </div>

      {/* 消息对话区域 */}
      <div className="flex-1 overflow-y-auto p-4 space-y-4">
        {messages.length === 0 ? (
          <div className="h-full flex flex-col items-center justify-center text-center p-6 max-w-lg mx-auto">
            <div className="w-10 h-10 rounded-lg bg-sky-50 dark:bg-sky-950/60 text-sky-600 dark:text-sky-400 flex items-center justify-center mb-3 border border-sky-100 dark:border-sky-900/60">
              <Bot size={20} />
            </div>
            <h3 className="text-sm font-semibold text-slate-800 dark:text-slate-100 mb-1">
              订阅转换对话式配置助手
            </h3>
            <p className="text-xs text-slate-500 dark:text-slate-400 mb-5 leading-relaxed">
              通过自然语言描述意图，自动读取系统现有节点与规则并生成订阅方案。
            </p>

            {!config?.base_url && (
              <div className="w-full p-3.5 mb-5 rounded-lg bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-left">
                <div className="flex items-start gap-2.5">
                  <AlertTriangle size={15} className="text-amber-500 shrink-0 mt-0.5" />
                  <div className="flex-1">
                    <div className="text-xs font-medium text-slate-800 dark:text-slate-200">
                      尚未配置 AI 模型接口
                    </div>
                    <div className="text-2xs text-slate-500 dark:text-slate-400 mt-0.5 leading-normal">
                      配置 OpenAI 兼容的模型接口后即可使用。
                    </div>
                    <button
                      onClick={() => setConfigModalOpen(true)}
                      className="mt-2.5 px-3 py-1 bg-sky-600 hover:bg-sky-500 text-white rounded text-xs font-medium transition cursor-pointer shadow-xs"
                    >
                      前往配置
                    </button>
                  </div>
                </div>
              </div>
            )}

            <div className="w-full space-y-2 text-left">
              <div className="text-2xs font-medium text-slate-500 dark:text-slate-400 mb-1">
                您可以试着这样说：
              </div>
              {[
                '把我的机场节点按地区分组，生成 Clash 订阅',
                '过滤掉所有过期、剩余流量通知与引流广告节点',
                '只要 vless 和 hysteria2 协议的节点，去掉其他协议',
                '将我的两个机场合并，并按主机端口去重',
              ].map((suggestion, idx) => (
                <button
                  key={idx}
                  onClick={() => handleSendMessage(suggestion)}
                  className="w-full p-2.5 rounded-lg bg-slate-50 hover:bg-sky-50/80 dark:bg-slate-800/60 dark:hover:bg-slate-800 text-xs text-slate-700 dark:text-slate-300 border border-slate-200/60 dark:border-slate-700/60 transition flex items-center justify-between cursor-pointer group"
                >
                  <span>{suggestion}</span>
                  <ArrowRight size={12} className="text-slate-400 group-hover:text-sky-600 transition" />
                </button>
              ))}
            </div>
          </div>
        ) : (
          messages.map((item, index) => (
            <div
              key={item.id}
              className={`flex flex-col ${item.role === 'user' ? 'items-end' : 'items-start'}`}
            >
              {/* 消息气泡 */}
              <div
                className={`max-w-[85%] rounded-lg p-3.5 text-xs leading-relaxed ${
                  item.role === 'user'
                    ? 'bg-sky-600 text-white'
                    : 'bg-slate-100 dark:bg-slate-800/80 text-slate-800 dark:text-slate-200 border border-slate-200/60 dark:border-slate-700/60'
                }`}
              >
                {/* 助手工具调用执行进度 */}
                {item.toolProgress && item.toolProgress.length > 0 && (
                  <div className="mb-2.5 space-y-1.5 pb-2.5 border-b border-slate-200 dark:border-slate-700/80">
                    <div className="text-2xs font-semibold text-slate-500 dark:text-slate-400 flex items-center gap-1">
                      <RefreshCw size={11} className="text-sky-500" />
                      <span>工具调用追踪</span>
                    </div>
                    {item.toolProgress.map((tp, pIdx) => (
                      <div
                        key={pIdx}
                        className="flex items-center justify-between text-2xs text-slate-600 dark:text-slate-300 bg-white dark:bg-slate-900 px-2 py-1 rounded border border-slate-200 dark:border-slate-700"
                      >
                        <span className="font-mono text-sky-600 dark:text-sky-400">{tp.skill}</span>
                        <span>{tp.summary}</span>
                      </div>
                    ))}
                  </div>
                )}

                {item.content && (
                  <div className={`whitespace-pre-wrap ${item.isError ? 'text-rose-600 dark:text-rose-400 flex items-start gap-1.5' : ''}`}>
                    {item.isError && <AlertCircle size={14} className="shrink-0 mt-0.5" />}
                    <span>{item.content}</span>
                  </div>
                )}

                {/* 交互追问卡片 (ask_user) */}
                {item.ask && (
                  <div className="mt-3 p-3 bg-white dark:bg-slate-900 rounded-lg border border-sky-200 dark:border-sky-900/70">
                    <div className="text-xs font-semibold text-slate-800 dark:text-slate-100 mb-2 flex items-center gap-1.5">
                      <HelpCircle size={13} className="text-sky-500" />
                      <span>{item.ask.question}</span>
                    </div>
                    {item.ask.options && item.ask.options.length > 0 && (
                      <div className="flex flex-wrap gap-1.5 mt-2">
                        {item.ask.options.map((opt, oIdx) => (
                          <button
                            key={oIdx}
                            onClick={() => handleSendMessage(opt.value)}
                            className="px-2.5 py-1 rounded bg-sky-50 hover:bg-sky-100 dark:bg-sky-950/60 dark:hover:bg-sky-900/80 text-sky-700 dark:text-sky-300 border border-sky-200 dark:border-sky-800 text-xs transition cursor-pointer"
                          >
                            <span>{opt.label}</span>
                            {opt.description && (
                              <span className="text-2xs text-slate-400 ml-1">({opt.description})</span>
                            )}
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                )}

                {/* 结构化 Plan 卡片 (report_plan) */}
                {item.plan && (
                  <div className="mt-3 p-3.5 bg-white dark:bg-slate-900 rounded-lg border border-slate-200 dark:border-slate-700/80 shadow-xs space-y-3">
                    <div className="flex items-center justify-between pb-2 border-b border-slate-100 dark:border-slate-800">
                      <div className="flex items-center gap-2">
                        <span className="font-semibold text-xs text-slate-900 dark:text-white">
                          配置实施计划
                        </span>
                        <span className="text-2xs font-mono px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-500">
                          {item.plan.plan_id}
                        </span>
                      </div>
                      <span className="text-2xs text-slate-400">
                        共 {item.plan.steps.length} 步
                      </span>
                    </div>

                    <div className="text-xs text-slate-700 dark:text-slate-300 font-medium">
                      {item.plan.summary}
                    </div>

                    {item.plan.warnings && item.plan.warnings.length > 0 && (
                      <div className="p-2.5 rounded-md bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-2xs text-slate-700 dark:text-slate-300 space-y-1">
                        {item.plan.warnings.map((w, wIdx) => (
                          <div key={wIdx} className="flex items-start gap-1.5">
                            <AlertTriangle size={12} className="text-amber-500 shrink-0 mt-0.5" />
                            <span>{w}</span>
                          </div>
                        ))}
                      </div>
                    )}

                    {/* 步骤清单 */}
                    <div className="space-y-2">
                      {item.plan.steps.map((step, sIdx) => (
                        <div
                          key={sIdx}
                          className={`p-2.5 rounded-md border text-2xs transition ${
                            step.cancelled
                              ? 'bg-slate-100/60 dark:bg-slate-950/40 border-slate-200 dark:border-slate-800 text-slate-400 dark:text-slate-500'
                              : 'bg-slate-50/70 dark:bg-slate-950/60 border-slate-200 dark:border-slate-800'
                          }`}
                        >
                          <div className="flex items-center justify-between mb-1">
                            <div className="flex items-center gap-1.5">
                              <span className="font-semibold text-slate-500 dark:text-slate-400">
                                #{step.seq}
                              </span>
                              <span className="font-semibold text-slate-800 dark:text-slate-200">
                                {step.skill}
                              </span>
                              <span className="px-1.5 py-0.5 rounded text-3xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300">
                                {step.impact}
                              </span>
                              {step.cancelled && (
                                <span className="px-1.5 py-0.5 rounded text-3xs font-medium bg-slate-200 dark:bg-slate-800 text-slate-500">
                                  已停用
                                </span>
                              )}
                            </div>
                            <button
                              onClick={() => handleTogglePlanStep(index, sIdx)}
                              className="text-3xs text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 cursor-pointer underline"
                            >
                              {step.cancelled ? '恢复步骤' : '取消此步'}
                            </button>
                          </div>
                          <div className="text-slate-600 dark:text-slate-400">{step.reason}</div>
                          {step.params && (
                            <div className="mt-1 font-mono text-3xs text-slate-500 bg-white/60 dark:bg-slate-900/40 p-1 rounded overflow-x-auto">
                              {JSON.stringify(step.params)}
                            </div>
                          )}
                        </div>
                      ))}
                    </div>

                    {/* 操作执行按钮 */}
                    {!item.preview ? (
                      <div className="pt-2 flex items-center justify-end gap-2 border-t border-slate-100 dark:border-slate-800">
                        <button
                          onClick={() => {
                            if (confirm('确认放弃此计划？')) {
                              setMessages((prev) => prev.filter((_, i) => i !== index));
                            }
                          }}
                          className="px-3 py-1 rounded text-xs text-slate-500 hover:text-slate-700 dark:hover:text-slate-300 transition cursor-pointer"
                        >
                          放弃
                        </button>
                        <button
                          onClick={() => handleApplyPlan(index, item.plan!)}
                          disabled={applyingPlanId === item.plan.plan_id}
                          className="px-3 py-1.5 rounded-md bg-sky-600 hover:bg-sky-500 text-white text-xs font-semibold transition flex items-center gap-1.5 cursor-pointer shadow-xs disabled:opacity-50"
                        >
                          {applyingPlanId === item.plan.plan_id ? (
                            <>
                              <RefreshCw size={12} className="animate-spin" />
                              <span>正在写入并验证...</span>
                            </>
                          ) : (
                            <>
                              <Check size={13} />
                              <span>确认并原子执行</span>
                            </>
                          )}
                        </button>
                      </div>
                    ) : (
                      <div className="p-3 bg-slate-50 dark:bg-slate-900 rounded-md border border-slate-200 dark:border-slate-800 space-y-2">
                        <div className="flex items-center justify-between">
                          <div className="flex items-center gap-1.5 text-xs font-medium text-slate-800 dark:text-slate-100">
                            <CheckCircle2 size={14} className="text-emerald-500" />
                            <span>配置已成功落库，预览验证通过</span>
                          </div>
                          {item.preview.node_count !== undefined && (
                            <span className="text-2xs text-slate-500 dark:text-slate-400">
                              有效节点: {item.preview.node_count} 个
                            </span>
                          )}
                        </div>

                        {item.subUrl && (
                          <div className="flex items-center gap-2 p-2 bg-white dark:bg-slate-950 rounded border border-slate-200 dark:border-slate-800">
                            <span className="text-2xs font-mono text-slate-600 dark:text-slate-300 truncate flex-1">
                              {item.subUrl}
                            </span>
                            <button
                              onClick={() => handleCopy(item.subUrl!)}
                              className="px-2 py-0.5 rounded text-2xs bg-sky-600 text-white font-medium hover:bg-sky-500 transition cursor-pointer shrink-0 flex items-center gap-1"
                            >
                              {copiedUrl ? <Check size={11} /> : <Copy size={11} />}
                              <span>{copiedUrl ? '已复制' : '复制链接'}</span>
                            </button>
                          </div>
                        )}

                        <div className="flex items-center justify-between pt-1">
                          {onSwitchTab && (
                            <button
                              onClick={() => onSwitchTab('outputs')}
                              className="text-2xs font-semibold text-sky-600 dark:text-sky-400 hover:underline flex items-center gap-1 cursor-pointer"
                            >
                              <span>前往「输出订阅」页签管理</span>
                              <ExternalLink size={11} />
                            </button>
                          )}

                          {/* 反馈组件 */}
                          {!item.feedbackGiven && (
                            <div className="flex items-center gap-2 text-2xs text-slate-500">
                              <span>该方案满意吗？</span>
                              <button
                                onClick={() => handleFeedback(item, 'adopt')}
                                title="采纳满意"
                                className="p-1 rounded hover:bg-emerald-100 dark:hover:bg-emerald-900/40 text-slate-400 hover:text-emerald-600 transition cursor-pointer"
                              >
                                <ThumbsUp size={12} />
                              </button>
                              <button
                                onClick={() => handleFeedback(item, 'reject')}
                                title="不符合预期"
                                className="p-1 rounded hover:bg-rose-100 dark:hover:bg-rose-900/40 text-slate-400 hover:text-rose-600 transition cursor-pointer"
                              >
                                <ThumbsDown size={12} />
                              </button>
                            </div>
                          )}
                        </div>
                      </div>
                    )}
                  </div>
                )}
              </div>
            </div>
          ))
        )}

        {loading && (
          <div className="flex items-center gap-2 text-xs text-slate-400 italic">
            <RefreshCw size={13} className="animate-spin text-sky-500" />
            <span>AI 正在思考并分析系统配置...</span>
          </div>
        )}
        <div ref={chatEndRef} />
      </div>

      {/* 底部输入框 */}
      <div className="p-3 bg-slate-50 dark:bg-slate-950/70 border-t border-slate-200 dark:border-slate-800 shrink-0">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            handleSendMessage();
          }}
          className="flex items-center gap-2"
        >
          <input
            type="text"
            value={inputMessage}
            onChange={(e) => setInputMessage(e.target.value)}
            placeholder={
              config?.base_url
                ? '描述您的订阅转换需求（如：把我的机场按地区分组并生成 Clash 订阅）...'
                : '请先点击右上角「配置接口」配置 AI 模型...'
            }
            disabled={loading || !config?.base_url}
            className="flex-1 px-3.5 py-2 text-xs rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-800 dark:text-slate-100 focus:outline-none focus:ring-1 focus:ring-sky-500 disabled:opacity-50"
          />
          <button
            type="submit"
            disabled={loading || !inputMessage.trim() || !config?.base_url}
            className="px-4 py-2 bg-sky-600 hover:bg-sky-500 text-white rounded-lg text-xs font-semibold transition flex items-center gap-1.5 cursor-pointer shadow-xs disabled:opacity-40"
          >
            <Send size={13} />
            <span>发送</span>
          </button>
        </form>
      </div>

      {/* 1. AI 接口配置弹窗 */}
      {configModalOpen && (
        <AIConfigModal
          isOpen={configModalOpen}
          config={config}
          onClose={() => setConfigModalOpen(false)}
          onSaved={(newCfg) => {
            setConfig(newCfg);
            setConfigModalOpen(false);
          }}
        />
      )}

      {/* 2. MCP 临时地址管理弹窗 */}
      {mcpModalOpen && (
        <MCPModal
          isOpen={mcpModalOpen}
          tokens={mcpTokens}
          onClose={() => setMCPModalOpen(false)}
          onRefresh={loadMCPData}
        />
      )}

      {/* 3. MCP 写操作双确认审批弹窗 */}
      {confirmationModalOpen && (
        <ConfirmationModal
          isOpen={confirmationModalOpen}
          confirmations={pendingConfirmations}
          onClose={() => setConfirmationModalOpen(false)}
          onRefresh={loadMCPData}
        />
      )}
    </div>
  );
};

/* ============================================================
 * 子组件：AI 接口配置弹窗 (FR-01)
 * ============================================================ */

interface AIConfigModalProps {
  isOpen: boolean;
  config: AIAgentConfig | null;
  onClose: () => void;
  onSaved: (cfg: AIAgentConfig) => void;
}

const AIConfigModal: React.FC<AIConfigModalProps> = ({ config, onClose, onSaved }) => {
  const [baseUrl, setBaseUrl] = useState(config?.base_url || '');
  const [apiKey, setApiKey] = useState(config?.api_key || '');
  const [modelName, setModelName] = useState(config?.model || 'deepseek-chat');
  const [contextWindow, setContextWindow] = useState<number>(config?.context_window || 128000);
  const [maxTokens, setMaxTokens] = useState<number>(config?.max_output_tokens || 4096);
  const [temperature, setTemperature] = useState<number>(config?.temperature || 0.2);
  const [headers, setHeaders] = useState(config?.headers || '');

  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<{ ok: boolean; model?: string; latency_ms?: number; error?: string } | null>(null);
  const [saving, setSaving] = useState(false);

  // 供应商快速预设
  const applyPreset = (preset: 'deepseek' | 'openai' | 'qwen' | 'kimi') => {
    switch (preset) {
      case 'deepseek':
        setBaseUrl('https://api.deepseek.com/v1');
        setModelName('deepseek-chat');
        setContextWindow(128000);
        break;
      case 'openai':
        setBaseUrl('https://api.openai.com/v1');
        setModelName('gpt-4o-mini');
        setContextWindow(128000);
        break;
      case 'qwen':
        setBaseUrl('https://dashscope.aliyuncs.com/compatible-mode/v1');
        setModelName('qwen-plus');
        setContextWindow(128000);
        break;
      case 'kimi':
        setBaseUrl('https://api.moonshot.cn/v1');
        setModelName('moonshot-v1-8k');
        setContextWindow(32000);
        break;
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await testAIConnection({
        base_url: baseUrl,
        api_key: apiKey,
        model: modelName,
      });
      setTestResult(res);
    } catch (err: any) {
      setTestResult({ ok: false, error: err.message || '连接失败' });
    } finally {
      setTesting(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const res = await saveAIConfig({
        base_url: baseUrl,
        api_key: apiKey,
        model: modelName,
        context_window: Number(contextWindow),
        max_output_tokens: Number(maxTokens),
        temperature: Number(temperature),
        headers,
      });
      onSaved(res);
    } catch (err: any) {
      alert(`保存失败: ${err.message || '未知错误'}`);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-900/40 animate-in fade-in duration-150">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg shadow-lg w-full max-w-lg overflow-hidden flex flex-col max-h-[90vh]">
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <div className="flex items-center gap-2">
            <Settings size={16} className="text-sky-600 dark:text-sky-400" />
            <h3 className="text-sm font-semibold text-slate-800 dark:text-slate-100">
              配置 AI 助手接口
            </h3>
          </div>
          <button
            onClick={onClose}
            className="p-1 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={15} />
          </button>
        </div>

        <form onSubmit={handleSave} className="p-5 overflow-y-auto space-y-4 text-xs">
          {/* 预设快捷填充 */}
          <div>
            <label className="block text-2xs font-medium text-slate-500 dark:text-slate-400 mb-1.5">
              快速预设
            </label>
            <div className="flex flex-wrap gap-1.5">
              <button
                type="button"
                onClick={() => applyPreset('deepseek')}
                className="px-2.5 py-1 rounded bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 font-medium transition cursor-pointer"
              >
                DeepSeek
              </button>
              <button
                type="button"
                onClick={() => applyPreset('openai')}
                className="px-2.5 py-1 rounded bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 font-medium transition cursor-pointer"
              >
                OpenAI
              </button>
              <button
                type="button"
                onClick={() => applyPreset('qwen')}
                className="px-2.5 py-1 rounded bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 font-medium transition cursor-pointer"
              >
                通义千问
              </button>
              <button
                type="button"
                onClick={() => applyPreset('kimi')}
                className="px-2.5 py-1 rounded bg-slate-100 hover:bg-slate-200 dark:bg-slate-800 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 font-medium transition cursor-pointer"
              >
                Kimi
              </button>
            </div>
          </div>

          <div>
            <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
              接口地址 (Base URL) <span className="text-rose-500">*</span>
            </label>
            <input
              type="text"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder="https://api.openai.com/v1"
              required
              className="w-full px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-800 dark:text-slate-100 font-mono focus:outline-none focus:ring-1 focus:ring-sky-500"
            />
          </div>

          <div>
            <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
              API Key 密钥 <span className="text-rose-500">*</span>
            </label>
            <input
              type="password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder={config?.api_key || 'sk-...'}
              className="w-full px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-800 dark:text-slate-100 font-mono focus:outline-none focus:ring-1 focus:ring-sky-500"
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                模型名称 (Model) <span className="text-rose-500">*</span>
              </label>
              <input
                type="text"
                value={modelName}
                onChange={(e) => setModelName(e.target.value)}
                placeholder="gpt-4o / deepseek-chat"
                required
                className="w-full px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-800 dark:text-slate-100 font-mono focus:outline-none focus:ring-1 focus:ring-sky-500"
              />
            </div>
            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                上下文窗口 (Context Window)
              </label>
              <select
                value={contextWindow}
                onChange={(e) => setContextWindow(Number(e.target.value))}
                className="w-full px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-800 dark:text-slate-100 focus:outline-none focus:ring-1 focus:ring-sky-500"
              >
                <option value={32000}>32,000 (32K)</option>
                <option value={64000}>64,000 (64K)</option>
                <option value={128000}>128,000 (128K 默认)</option>
                <option value={200000}>200,000 (200K)</option>
              </select>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                最大输出 Tokens
              </label>
              <input
                type="number"
                value={maxTokens}
                onChange={(e) => setMaxTokens(Number(e.target.value))}
                min={512}
                max={16384}
                className="w-full px-3 py-1.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-800 dark:text-slate-100 focus:outline-none focus:ring-1 focus:ring-sky-500"
              />
            </div>
            <div>
              <label className="block text-slate-700 dark:text-slate-300 font-medium mb-1">
                采样温度 Temperature: {temperature}
              </label>
              <input
                type="range"
                min={0}
                max={1}
                step={0.1}
                value={temperature}
                onChange={(e) => setTemperature(Number(e.target.value))}
                className="w-full mt-2"
              />
            </div>
          </div>

          {/* 测试连接反馈 */}
          {testResult && (
            <div
              className={`p-2.5 rounded-md text-xs flex items-center justify-between border ${
                testResult.ok
                  ? 'bg-slate-50 dark:bg-slate-950 text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-800'
                  : 'bg-rose-50/50 dark:bg-rose-950/20 text-rose-700 dark:text-rose-300 border-rose-200 dark:border-rose-900'
              }`}
            >
              <div className="flex items-center gap-1.5 truncate">
                {testResult.ok ? (
                  <CheckCircle2 size={14} className="text-emerald-500 shrink-0" />
                ) : (
                  <AlertTriangle size={14} className="text-rose-500 shrink-0" />
                )}
                <span className="truncate">
                  {testResult.ok
                    ? `连接成功！响应模型: ${testResult.model}`
                    : `连接失败: ${testResult.error}`}
                </span>
              </div>
              {testResult.latency_ms !== undefined && (
                <span className="text-2xs tabular-nums text-slate-500 shrink-0 ml-2">
                  {testResult.latency_ms} ms
                </span>
              )}
            </div>
          )}

          <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex items-center justify-between">
            <button
              type="button"
              onClick={handleTest}
              disabled={testing || !baseUrl}
              className="px-3 py-1.5 rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 transition font-medium cursor-pointer disabled:opacity-50 flex items-center gap-1.5"
            >
              {testing && <RefreshCw size={12} className="animate-spin" />}
              <span>测试连接</span>
            </button>

            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={onClose}
                className="px-3 py-1.5 rounded-md text-slate-600 dark:text-slate-400 hover:text-slate-800 transition cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-4 py-1.5 rounded-md bg-sky-600 hover:bg-sky-500 text-white font-semibold transition cursor-pointer shadow-xs disabled:opacity-50"
              >
                {saving ? '正在保存...' : '保存配置'}
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
};

/* ============================================================
 * 子组件：MCP 临时链接管理弹窗 (FR-09)
 * ============================================================ */

interface MCPModalProps {
  isOpen: boolean;
  tokens: AgentMCPToken[];
  onClose: () => void;
  onRefresh: () => void;
}

const MCPModal: React.FC<MCPModalProps> = ({ tokens = [], onClose, onRefresh }) => {
  const safeTokens = Array.isArray(tokens) ? tokens : [];
  const [scope, setScope] = useState<'readonly' | 'readwrite'>('readonly');
  const [ttlSec, setTtlSec] = useState<number>(3600);
  const [note, setNote] = useState('');
  const [generating, setGenerating] = useState(false);
  const [newUrl, setNewUrl] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const handleCopyNew = async () => {
    if (!newUrl) return;
    const ok = await copyToClipboard(newUrl);
    if (ok) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  const handleGenerate = async (e: React.FormEvent) => {
    e.preventDefault();
    setGenerating(true);
    try {
      const res = await issueMCPToken({
        scope,
        ttl_sec: Number(ttlSec),
        note,
      });
      const fullUrl = res.plain_token
        ? `${window.location.origin}/mcp/${res.plain_token}`
        : res.mcp_url;
      setNewUrl(fullUrl);
      setNote('');
      onRefresh();

      copyToClipboard(fullUrl).then((ok) => {
        if (ok) {
          setCopied(true);
          setTimeout(() => setCopied(false), 2000);
        }
      });
    } catch (err: any) {
      alert(`生成失败: ${err.message || '未知错误'}`);
    } finally {
      setGenerating(false);
    }
  };

  const handleRevoke = async (id: string) => {
    if (!confirm('确定撤销此 MCP 访问令牌？')) return;
    try {
      await revokeMCPToken(id);
      onRefresh();
    } catch (err: any) {
      alert(`撤销失败: ${err.message || '未知错误'}`);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-900/40 animate-in fade-in duration-150">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg shadow-lg w-full max-w-xl overflow-hidden flex flex-col max-h-[90vh]">
        <div className="flex items-center justify-between px-5 py-3 border-b border-slate-200 dark:border-slate-800">
          <div className="flex items-center gap-2">
            <Link2 size={16} className="text-sky-600 dark:text-sky-400" />
            <h3 className="text-sm font-semibold text-slate-800 dark:text-slate-100">
              MCP 临时访问
            </h3>
          </div>
          <button
            onClick={onClose}
            className="p-1 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={15} />
          </button>
        </div>

        <div className="p-5 overflow-y-auto space-y-4 text-xs">
          {/* 新生成的明文地址 */}
          {newUrl && (
            <div className="p-2.5 rounded-md bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-200 dark:border-emerald-800/60 space-y-1.5">
              <div className="flex items-center justify-between text-2xs text-emerald-800 dark:text-emerald-300 font-medium">
                <span>新生成地址（仅展示一次）</span>
                <button
                  type="button"
                  onClick={handleCopyNew}
                  className="px-2 py-0.5 rounded bg-emerald-600 hover:bg-emerald-500 text-white font-normal flex items-center gap-1 transition cursor-pointer"
                >
                  {copied ? <Check size={11} /> : <Copy size={11} />}
                  <span>{copied ? '已复制' : '复制地址'}</span>
                </button>
              </div>
              <div
                onClick={handleCopyNew}
                className="font-mono text-2xs select-all break-all text-slate-700 dark:text-slate-300 bg-white/80 dark:bg-slate-900/80 p-1.5 rounded border border-emerald-200/60 dark:border-emerald-900/60 cursor-pointer hover:border-emerald-400 transition"
                title="点击复制"
              >
                {newUrl}
              </div>
            </div>
          )}

          {/* 签发表单 */}
          <form
            onSubmit={handleGenerate}
            className="p-3 rounded-lg bg-slate-50 dark:bg-slate-950/60 border border-slate-200 dark:border-slate-800 space-y-2.5"
          >
            <div className="grid grid-cols-12 gap-2.5 items-end">
              <div className="col-span-4">
                <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">权限</label>
                <div className="grid grid-cols-2 p-0.5 rounded bg-slate-200/70 dark:bg-slate-800 text-center">
                  <button
                    type="button"
                    onClick={() => setScope('readonly')}
                    className={`py-1 text-2xs font-medium rounded transition cursor-pointer ${
                      scope === 'readonly'
                        ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-slate-100 shadow-xs'
                        : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                    }`}
                  >
                    只读
                  </button>
                  <button
                    type="button"
                    onClick={() => setScope('readwrite')}
                    className={`py-1 text-2xs font-medium rounded transition cursor-pointer ${
                      scope === 'readwrite'
                        ? 'bg-white dark:bg-slate-700 text-amber-600 dark:text-amber-400 shadow-xs'
                        : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200'
                    }`}
                  >
                    读写
                  </button>
                </div>
              </div>

              <div className="col-span-3">
                <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">有效期</label>
                <select
                  value={ttlSec}
                  onChange={(e) => setTtlSec(Number(e.target.value))}
                  className="w-full px-2 py-1 text-xs rounded border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-800 dark:text-slate-200 h-[27px]"
                >
                  <option value={3600}>1 小时</option>
                  <option value={21600}>6 小时</option>
                  <option value={86400}>24 小时</option>
                </select>
              </div>

              <div className="col-span-5">
                <label className="block text-2xs text-slate-500 dark:text-slate-400 mb-1">备注</label>
                <div className="flex gap-1.5">
                  <input
                    type="text"
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                    placeholder="选填"
                    className="flex-1 min-w-0 px-2.5 py-1 text-xs rounded border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-800 dark:text-slate-200 h-[27px]"
                  />
                  <button
                    type="submit"
                    disabled={generating}
                    className="px-3 py-1 rounded bg-sky-600 hover:bg-sky-500 text-white text-xs font-medium transition cursor-pointer disabled:opacity-50 shrink-0 h-[27px]"
                  >
                    {generating ? '生成中' : '生成'}
                  </button>
                </div>
              </div>
            </div>
          </form>

          {/* 活跃令牌列表 */}
          <div className="space-y-2">
            <div className="flex items-center justify-between text-xs">
              <span className="font-medium text-slate-700 dark:text-slate-200">
                已签发令牌
              </span>
              <span className="text-2xs text-slate-400">
                {safeTokens.filter((t) => !t.revoked_at && new Date(t.expires_at) > new Date()).length}/5 有效
              </span>
            </div>

            {safeTokens.length === 0 ? (
              <div className="text-slate-400 text-center py-4 bg-slate-50 dark:bg-slate-950/40 rounded border border-dashed border-slate-200 dark:border-slate-800">
                暂无令牌
              </div>
            ) : (
              <div className="space-y-1.5">
                {safeTokens.map((t) => {
                  const isRevoked = !!t.revoked_at;
                  const isExpired = new Date(t.expires_at) < new Date();
                  return (
                    <div
                      key={t.id}
                      className="px-3 py-2 rounded-md border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950 flex items-center justify-between gap-2"
                    >
                      <div className="flex items-center gap-2 min-w-0 flex-wrap">
                        <span className="font-mono font-semibold text-slate-800 dark:text-slate-200">
                          {t.token_prefix}****
                        </span>
                        <span
                          className={`px-1.5 py-0.5 rounded text-3xs font-medium border ${
                            t.scope === 'readwrite'
                              ? 'bg-amber-50 dark:bg-amber-950/40 text-amber-600 dark:text-amber-400 border-amber-200/60 dark:border-amber-800/60'
                              : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-400 border-slate-200 dark:border-slate-700'
                          }`}
                        >
                          {t.scope === 'readwrite' ? '读写' : '只读'}
                        </span>
                        {isRevoked ? (
                          <span className="text-3xs text-rose-500">已撤销</span>
                        ) : isExpired ? (
                          <span className="text-3xs text-slate-400">已过期</span>
                        ) : (
                          <span className="text-3xs text-emerald-600 dark:text-emerald-400">有效</span>
                        )}
                        <span className="text-2xs text-slate-400">
                          到期: {new Date(t.expires_at).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })}
                        </span>
                        {t.note && (
                          <span className="text-2xs text-slate-500 dark:text-slate-400 truncate max-w-[140px]" title={t.note}>
                            {t.note}
                          </span>
                        )}
                      </div>

                      {!isRevoked && !isExpired && (
                        <button
                          onClick={() => handleRevoke(t.id)}
                          className="px-2 py-0.5 rounded text-2xs text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/50 border border-rose-200 dark:border-rose-900 transition cursor-pointer shrink-0"
                        >
                          撤销
                        </button>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};

/* ============================================================
 * 子组件：MCP 双确认待审批弹窗 (FR-09.5)
 * ============================================================ */

interface ConfirmationModalProps {
  isOpen: boolean;
  confirmations: AgentConfirmation[];
  onClose: () => void;
  onRefresh: () => void;
}

const ConfirmationModal: React.FC<ConfirmationModalProps> = ({
  confirmations = [],
  onClose,
  onRefresh,
}) => {
  const safeConfirms = Array.isArray(confirmations) ? confirmations : [];
  const [processingId, setProcessingId] = useState<string | null>(null);

  const handleApprove = async (confirmId: string) => {
    setProcessingId(confirmId);
    try {
      await approveMCPConfirmation(confirmId);
      onRefresh();
    } catch (err: any) {
      alert(`批准失败: ${err.message || '未知错误'}`);
    } finally {
      setProcessingId(null);
    }
  };

  const handleReject = async (confirmId: string) => {
    setProcessingId(confirmId);
    try {
      await rejectMCPConfirmation(confirmId);
      onRefresh();
    } catch (err: any) {
      alert(`拒绝失败: ${err.message || '未知错误'}`);
    } finally {
      setProcessingId(null);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-900/40 animate-in fade-in duration-150">
      <div className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-lg shadow-lg w-full max-w-lg overflow-hidden flex flex-col max-h-[90vh]">
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <div className="flex items-center gap-2">
            <ShieldCheck size={16} className="text-amber-500" />
            <h3 className="text-sm font-semibold text-slate-800 dark:text-slate-100">
              写操作审批
            </h3>
          </div>
          <button
            onClick={onClose}
            className="p-1 rounded-md text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition cursor-pointer"
          >
            <X size={15} />
          </button>
        </div>

        <div className="p-5 overflow-y-auto space-y-4 text-xs">
          {safeConfirms.length === 0 ? (
            <div className="text-slate-400 italic text-center py-6">
              暂无待审批请求
            </div>
          ) : (
            safeConfirms.map((c) => (
              <div
                key={c.confirm_id}
                className="p-3.5 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-950 space-y-3"
              >
                <div className="flex items-center justify-between">
                  <span className="font-mono font-semibold text-sky-600 dark:text-sky-400">
                    {c.confirm_id}
                  </span>
                  <span className="text-2xs text-amber-600 flex items-center gap-1">
                    <Clock size={11} />
                    <span>到期: {new Date(c.expires_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>
                  </span>
                </div>

                <div className="text-slate-700 dark:text-slate-300 font-medium">
                  {c.plan_digest}
                </div>

                {c.plan_data && (
                  <pre className="p-2 rounded bg-white dark:bg-slate-900 border border-slate-200/60 dark:border-slate-800 font-mono text-3xs text-slate-500 overflow-x-auto max-h-32">
                    {c.plan_data}
                  </pre>
                )}

                <div className="flex items-center justify-end gap-2 pt-1 border-t border-slate-200/40 dark:border-slate-800">
                  <button
                    onClick={() => handleReject(c.confirm_id)}
                    disabled={processingId === c.confirm_id}
                    className="px-3 py-1 rounded text-xs text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition cursor-pointer disabled:opacity-50"
                  >
                    拒绝
                  </button>
                  <button
                    onClick={() => handleApprove(c.confirm_id)}
                    disabled={processingId === c.confirm_id}
                    className="px-3.5 py-1 rounded bg-sky-600 hover:bg-sky-500 text-white font-semibold transition cursor-pointer shadow-xs disabled:opacity-50"
                  >
                    批准写入
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
};
