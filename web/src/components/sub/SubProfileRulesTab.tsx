import React, { useState, useMemo, useEffect } from 'react';
import {
  AlertCircle,
  Bot,
  Code2,
  Plus,
  Radio,
  Send,
  ShieldCheck,
  Sparkles,
  Trash2,
  Tv,
} from 'lucide-react';
import type { ProxyGroupDef } from '../../types';

export interface SubProfileRulesTabProps {
  rulesText: string;
  onChangeRulesText: (text: string) => void;
  groups: ProxyGroupDef[];
  onAutoSetupWebsiteUrlTest: () => void;
  onAutoCreateMissingGroup: (targetName: string) => void;
}

export const SubProfileRulesTab: React.FC<SubProfileRulesTabProps> = ({
  rulesText,
  onChangeRulesText,
  groups,
  onAutoSetupWebsiteUrlTest,
  onAutoCreateMissingGroup,
}) => {
  // 默认快捷分流目标组
  const [selectedQuickTarget, setSelectedQuickTarget] = useState('DIRECT');

  useEffect(() => {
    if (groups.length > 0 && !groups.some((g) => g.name === selectedQuickTarget) && selectedQuickTarget !== 'DIRECT' && selectedQuickTarget !== 'REJECT') {
      setSelectedQuickTarget(groups[0].name || 'DIRECT');
    }
  }, [groups, selectedQuickTarget]);

  // 单条防呆规则添加器状态
  const [newRuleType, setNewRuleType] = useState('DOMAIN-SUFFIX');
  const [newRulePayload, setNewRulePayload] = useState('');
  const [newRuleTarget, setNewRuleTarget] = useState('DIRECT');

  useEffect(() => {
    if (groups.length > 0 && !groups.some((g) => g.name === newRuleTarget) && newRuleTarget !== 'DIRECT' && newRuleTarget !== 'REJECT') {
      setNewRuleTarget(groups[0].name || 'DIRECT');
    }
  }, [groups, newRuleTarget]);

  const parsedRules = useMemo(() => {
    return rulesText
      .split('\n')
      .map((r) => r.trim())
      .filter(Boolean);
  }, [rulesText]);

  const insertRuleSnippet = (snippet: string) => {
    onChangeRulesText(rulesText ? `${snippet}\n${rulesText}` : snippet);
  };

  const handleAddSceneRules = (rulesToAdd: string[]) => {
    const existing = new Set(
      rulesText
        .split('\n')
        .map((l) => l.trim())
        .filter(Boolean)
    );
    const toPrepend: string[] = [];
    rulesToAdd.forEach((r) => {
      if (!existing.has(r)) toPrepend.push(r);
    });
    if (toPrepend.length > 0) {
      onChangeRulesText(rulesText ? `${toPrepend.join('\n')}\n${rulesText}` : toPrepend.join('\n'));
    }
  };

  const handleAddSingleRule = () => {
    if (newRuleType !== 'MATCH' && !newRulePayload.trim()) {
      return;
    }
    const line = newRuleType === 'MATCH' ? `MATCH,${newRuleTarget}` : `${newRuleType},${newRulePayload.trim()},${newRuleTarget}`;
    insertRuleSnippet(line);
    setNewRulePayload('');
    setTimeout(() => {
      const textarea = document.getElementById('sub-profile-rules-textarea') as HTMLTextAreaElement | null;
      if (textarea) {
        textarea.scrollTop = 0;
      }
    }, 10);
  };

  // 规则防呆实时检测器（Linter）：检查每行规则的目标策略组是否存在
  const ruleLinterIssues = useMemo(() => {
    const validTargets = new Set(groups.map((g) => g.name.trim()).filter(Boolean));
    validTargets.add('DIRECT');
    validTargets.add('REJECT');
    validTargets.add('直连');
    validTargets.add('拒绝');
    validTargets.add('拦截');

    const issues: {
      lineNumber: number;
      lineText: string;
      target: string;
      isMissing: boolean;
    }[] = [];

    const lines = rulesText.split('\n');
    lines.forEach((rawLine, idx) => {
      const line = rawLine.trim();
      if (!line || line.startsWith('#') || line.startsWith('//')) return;

      const parts = line.split(',').map((p) => p.trim());
      if (parts.length >= 2) {
        let target = '';
        if (parts[0].toUpperCase() === 'MATCH') {
          target = parts[1];
        } else if (parts.length >= 3) {
          target = parts[2];
        } else {
          target = parts[1];
        }

        if (target && !validTargets.has(target)) {
          issues.push({
            lineNumber: idx + 1,
            lineText: line,
            target,
            isMissing: true,
          });
        }
      }
    });

    return issues;
  }, [rulesText, groups]);

  return (
    <div className="space-y-3.5">
      {/* 常用分流场景快捷追加工具栏 */}
      <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center space-x-1.5 text-xs text-slate-800 dark:text-slate-200">
            <span className="font-bold">分流规则快捷配置</span>
          </div>

          <div className="flex items-center space-x-2 text-xs">
            <button
              type="button"
              onClick={onAutoSetupWebsiteUrlTest}
              className="px-2.5 py-1 rounded-md bg-sky-600 hover:bg-sky-500 text-white font-medium text-xs transition cursor-pointer flex items-center space-x-1"
              title="自动创建 OpenAI/流媒体/TG 的 URL-TEST 策略组并配置好对应的分流规则"
            >
              <Sparkles size={12} />
              <span>一键配齐网站专属 URL-TEST 架构</span>
            </button>

            <div className="flex items-center space-x-1 text-xs">
              <span className="text-slate-500 dark:text-slate-400 text-xs">目标策略组:</span>
              <select
                value={selectedQuickTarget}
                onChange={(e) => setSelectedQuickTarget(e.target.value)}
                className="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-md px-2 py-0.5 text-xs font-semibold text-slate-800 dark:text-slate-200 outline-none focus:border-sky-500 cursor-pointer"
              >
                {groups
                  .filter((g) => g.name.trim())
                  .map((g) => (
                    <option key={g.name} value={g.name}>
                      {g.name} ({g.type})
                    </option>
                  ))}
                <option value="DIRECT">DIRECT (直连)</option>
                <option value="REJECT">REJECT (拦截)</option>
              </select>
            </div>
          </div>
        </div>

        {/* 场景按钮栅格 */}
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
          <button
            type="button"
            onClick={() =>
              handleAddSceneRules([
                `DOMAIN-SUFFIX,openai.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,chatgpt.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,anthropic.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,claude.ai,${selectedQuickTarget}`,
                `DOMAIN-KEYWORD,openai,${selectedQuickTarget}`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <Bot size={13} className="text-slate-500" />
              <span>AI (ChatGPT / Claude)</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: {selectedQuickTarget}
            </span>
          </button>

          <button
            type="button"
            onClick={() =>
              handleAddSceneRules([
                `DOMAIN-SUFFIX,youtube.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,googlevideo.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,netflix.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,nflxvideo.net,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,spotify.com,${selectedQuickTarget}`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <Tv size={13} className="text-slate-500" />
              <span>海外流媒体 (YouTube/NF)</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: {selectedQuickTarget}
            </span>
          </button>

          <button
            type="button"
            onClick={() =>
              handleAddSceneRules([
                `DOMAIN-SUFFIX,t.me,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,telegram.org,${selectedQuickTarget}`,
                `IP-CIDR,91.108.4.0/22,${selectedQuickTarget},no-resolve`,
                `IP-CIDR,149.154.160.0/20,${selectedQuickTarget},no-resolve`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <Send size={13} className="text-slate-500" />
              <span>Telegram 消息</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: {selectedQuickTarget}
            </span>
          </button>

          <button
            type="button"
            onClick={() =>
              handleAddSceneRules([
                `DOMAIN-SUFFIX,cn,DIRECT`,
                `GEOIP,CN,DIRECT`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <Radio size={13} className="text-slate-500" />
              <span>大陆流量直连 (DIRECT)</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: DIRECT 直连
            </span>
          </button>

          <button
            type="button"
            onClick={() =>
              handleAddSceneRules([
                `DOMAIN-KEYWORD,adservice,REJECT`,
                `DOMAIN-SUFFIX,doubleclick.net,REJECT`,
                `DOMAIN-SUFFIX,google-analytics.com,REJECT`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <ShieldCheck size={13} className="text-slate-500" />
              <span>广告过滤拦截 (REJECT)</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: REJECT 拒绝
            </span>
          </button>

          <button
            type="button"
            onClick={() =>
              handleAddSceneRules([
                `DOMAIN-SUFFIX,apple.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,icloud.com,${selectedQuickTarget}`,
                `DOMAIN-SUFFIX,cdn-apple.com,DIRECT`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <span>Apple 国际服务</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: {selectedQuickTarget}
            </span>
          </button>

          <button
            type="button"
            onClick={() => handleAddSceneRules([`MATCH,${selectedQuickTarget}`])}
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <span>兜底规则 (MATCH)</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 流向: {selectedQuickTarget}
            </span>
          </button>

          <button
            type="button"
            onClick={() => onChangeRulesText('')}
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between text-slate-400 hover:text-rose-500"
          >
            <span className="font-medium flex items-center space-x-1">
              <Trash2 size={12} />
              <span>清空所有规则</span>
            </span>
            <span className="text-2xs text-slate-400 mt-1">重新编写</span>
          </button>
        </div>
      </div>

      {/* 单条规则可视化防呆添加器 */}
      <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-950/50 space-y-2">
        <div className="flex items-center space-x-1.5 text-xs font-semibold text-slate-700 dark:text-slate-300">
          <Plus size={13} className="text-sky-500" />
          <span>单条规则添加</span>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center">
          <div className="sm:col-span-3">
            <select
              value={newRuleType}
              onChange={(e) => setNewRuleType(e.target.value)}
              className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 font-medium cursor-pointer"
            >
              <option value="DOMAIN-SUFFIX">DOMAIN-SUFFIX (域名后缀)</option>
              <option value="DOMAIN-KEYWORD">DOMAIN-KEYWORD (域名关键词)</option>
              <option value="DOMAIN">DOMAIN (完全匹配)</option>
              <option value="IP-CIDR">IP-CIDR (IP网段)</option>
              <option value="GEOIP">GEOIP (地理IP)</option>
              <option value="GEOSITE">GEOSITE (预设域名集合)</option>
              <option value="RULE-SET">RULE-SET (远端规则集)</option>
              <option value="MATCH">MATCH (最终兜底)</option>
            </select>
          </div>

          <div className="sm:col-span-4">
            <input
              value={newRulePayload}
              onChange={(e) => setNewRulePayload(e.target.value)}
              disabled={newRuleType === 'MATCH'}
              placeholder={
                newRuleType === 'MATCH'
                  ? 'MATCH 无需填写载荷'
                  : newRuleType === 'GEOIP'
                  ? '例如: CN / US'
                  : newRuleType === 'IP-CIDR'
                  ? '例如: 149.154.160.0/20'
                  : '例如: openai.com'
              }
              className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 disabled:opacity-40 font-mono"
            />
          </div>

          <div className="sm:col-span-3">
            <select
              value={newRuleTarget}
              onChange={(e) => setNewRuleTarget(e.target.value)}
              className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-md px-2.5 py-1.5 text-xs text-slate-900 dark:text-slate-200 outline-none focus:border-sky-500 font-medium cursor-pointer"
            >
              <optgroup label="内置核心动作">
                <option value="DIRECT">DIRECT (直连)</option>
                <option value="REJECT">REJECT (拦截)</option>
              </optgroup>
              <optgroup label="现有策略组">
                {groups
                  .filter((g) => g.name.trim())
                  .map((g) => (
                    <option key={g.name} value={g.name}>
                      {g.name}
                    </option>
                  ))}
              </optgroup>
            </select>
          </div>

          <div className="sm:col-span-2">
            <button
              type="button"
              onClick={handleAddSingleRule}
              className="w-full px-3 py-1.5 rounded-md bg-sky-600 hover:bg-sky-500 text-white font-medium text-xs transition cursor-pointer flex items-center justify-center space-x-1"
            >
              <Plus size={12} />
              <span>添加到表</span>
            </button>
          </div>
        </div>
      </div>

      {/* 实时防呆检测告警条 */}
      {ruleLinterIssues.length > 0 && (
        <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900/60 space-y-2">
          <div className="flex items-center space-x-1.5 text-xs font-semibold text-slate-800 dark:text-slate-200">
            <AlertCircle size={14} className="text-amber-600 dark:text-amber-400 shrink-0" />
            <span>检测到 {ruleLinterIssues.length} 处分流规则目标在策略组中不存在：</span>
          </div>
          <div className="space-y-1.5 max-h-36 overflow-y-auto">
            {ruleLinterIssues.map((issue, idx) => (
              <div
                key={idx}
                className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs"
              >
                <span className="font-mono text-slate-700 dark:text-slate-300">
                  第 {issue.lineNumber} 行: <span className="font-semibold text-rose-600 dark:text-rose-400">{issue.lineText}</span>
                </span>
                <button
                  type="button"
                  onClick={() => onAutoCreateMissingGroup(issue.target)}
                  className="px-2 py-0.5 rounded-md bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-300 text-xs font-medium transition cursor-pointer flex items-center space-x-1"
                >
                  <Plus size={11} />
                  <span>一键创建「{issue.target}」策略组</span>
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* 规则代码编辑器 */}
      <div className="space-y-1.5">
        <div className="flex items-center justify-between text-xs px-1">
          <div className="flex items-center space-x-2">
            <Code2 size={13} className="text-slate-500" />
            <span className="font-bold text-slate-800 dark:text-slate-200">
              分流规则代码区 (按顺序匹配)
            </span>
            <span className="text-xs text-slate-500">
              ({parsedRules.length} 行)
            </span>
          </div>

          {/* 语法快捷插入按钮 */}
          <div className="flex flex-wrap items-center gap-1 text-2xs font-mono">
            <span className="text-slate-400 font-sans">插入语法:</span>
            {[
              'DOMAIN-SUFFIX',
              'DOMAIN-KEYWORD',
              'IP-CIDR',
              'GEOIP',
              'GEOSITE',
              'RULE-SET',
              'MATCH',
            ].map((syntax) => (
              <button
                key={syntax}
                type="button"
                onClick={() =>
                  insertRuleSnippet(
                    syntax === 'MATCH'
                      ? `MATCH,${selectedQuickTarget}`
                      : `${syntax},example.com,${selectedQuickTarget}`
                  )
                }
                className="px-1.5 py-0.5 rounded-sm bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 transition cursor-pointer"
              >
                {syntax}
              </button>
            ))}
          </div>
        </div>

        <textarea
          id="sub-profile-rules-textarea"
          value={rulesText}
          onChange={(e) => onChangeRulesText(e.target.value)}
          spellCheck={false}
          placeholder={`DOMAIN-SUFFIX,openai.com,OpenAI/AI\nDOMAIN-SUFFIX,youtube.com,海外流媒体\nDOMAIN-SUFFIX,cn,DIRECT\nGEOIP,CN,DIRECT\nMATCH,节点选择`}
          className="w-full min-h-[360px] bg-white dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-md p-3 text-xs font-mono text-slate-900 dark:text-slate-100 outline-none focus:border-sky-500 transition resize-y leading-relaxed"
        />

        <div className="text-2xs text-slate-500 dark:text-slate-400 flex items-center justify-between px-1">
          <span>
            标准格式：类型,载荷,目标策略组（目标必须与上面策略组名称或 DIRECT / REJECT 一致）
          </span>
          <span>MATCH 为最后兜底规则</span>
        </div>
      </div>
    </div>
  );
};
