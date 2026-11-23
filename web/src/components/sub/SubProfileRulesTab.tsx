import React, { useState, useMemo, useEffect } from 'react';
import {
  AlertCircle,
  Bot,
  Code2,
  Plus,
  Radio,
  Send,
  ShieldCheck,
  Trash2,
  Tv,
  Zap,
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
  const [addRuleError, setAddRuleError] = useState('');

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
    const trimmedPayload = newRulePayload.trim();
    const line = newRuleType === 'MATCH' ? `MATCH,${newRuleTarget}` : `${newRuleType},${trimmedPayload},${newRuleTarget}`;

    // 规则重复校验
    const lines = rulesText.split('\n');
    for (let i = 0; i < lines.length; i++) {
      const l = lines[i].trim();
      if (!l || l.startsWith('#') || l.startsWith('//')) continue;
      const parts = l.split(',').map((p) => p.trim());
      if (parts.length >= 2) {
        const type = parts[0].toUpperCase();
        if (newRuleType === 'MATCH' && type === 'MATCH') {
          setAddRuleError(`第 ${i + 1} 行已存在 MATCH 全局兜底规则，无需重复添加`);
          return;
        }
        if (parts.length >= 3 && type === newRuleType.toUpperCase() && parts[1].toLowerCase() === trimmedPayload.toLowerCase()) {
          const normTarget = parts[2] === '直连' ? 'DIRECT' : parts[2] === '拒绝' || parts[2] === '拦截' ? 'REJECT' : parts[2];
          const newNormTarget = newRuleTarget === '直连' ? 'DIRECT' : newRuleTarget === '拒绝' || newRuleTarget === '拦截' ? 'REJECT' : newRuleTarget;
          if (normTarget.toUpperCase() === newNormTarget.toUpperCase()) {
            setAddRuleError(`第 ${i + 1} 行已存在完全相同的规则「${l}」，请勿重复添加`);
            return;
          } else {
            setAddRuleError(`第 ${i + 1} 行已存在匹配条件「${newRuleType},${trimmedPayload}」的规则，后置规则无法生效`);
            return;
          }
        }
      }
    }

    setAddRuleError('');
    insertRuleSnippet(line);
    setNewRulePayload('');
    setTimeout(() => {
      const textarea = document.getElementById('sub-profile-rules-textarea') as HTMLTextAreaElement | null;
      if (textarea) {
        textarea.scrollTop = 0;
      }
    }, 10);
  };

  // 规则防呆实时检测器：检查每行规则的目标策略组是否存在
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

  // 规则重复实时检测器：检查完全重复与匹配条件重复
  const duplicateRuleIssues = useMemo(() => {
    const issues: {
      lineNumber: number;
      lineText: string;
      firstLineNumber: number;
      isExact: boolean;
    }[] = [];

    const seenExact = new Map<string, number>();
    const seenPredicate = new Map<string, number>();

    const lines = rulesText.split('\n');
    lines.forEach((rawLine, idx) => {
      const line = rawLine.trim();
      if (!line || line.startsWith('#') || line.startsWith('//')) return;

      const parts = line.split(',').map((p) => p.trim());
      if (parts.length < 2) return;

      const type = parts[0].toUpperCase();
      let payload = '';
      let target = '';

      if (type === 'MATCH') {
        target = parts[1];
      } else if (parts.length >= 3) {
        payload = parts[1];
        target = parts[2];
      } else {
        target = parts[1];
      }

      const normTarget = target === '直连' ? 'DIRECT' : target === '拒绝' || target === '拦截' ? 'REJECT' : target;
      const exactKey = `${type}|${payload.toLowerCase()}|${normTarget.toUpperCase()}`;
      const predKey = `${type}|${payload.toLowerCase()}`;

      if (seenExact.has(exactKey)) {
        issues.push({
          lineNumber: idx + 1,
          lineText: line,
          firstLineNumber: seenExact.get(exactKey)!,
          isExact: true,
        });
      } else {
        seenExact.set(exactKey, idx + 1);
        if (type !== 'MATCH') {
          if (seenPredicate.has(predKey)) {
            issues.push({
              lineNumber: idx + 1,
              lineText: line,
              firstLineNumber: seenPredicate.get(predKey)!,
              isExact: false,
            });
          } else {
            seenPredicate.set(predKey, idx + 1);
          }
        }
      }
    });

    return issues;
  }, [rulesText]);

  // 一键清理所有完全重复项
  const handleRemoveDuplicateRules = () => {
    const seenExact = new Set<string>();
    const lines = rulesText.split('\n');
    const newLines: string[] = [];

    lines.forEach((rawLine) => {
      const line = rawLine.trim();
      if (!line || line.startsWith('#') || line.startsWith('//')) {
        newLines.push(rawLine);
        return;
      }
      const parts = line.split(',').map((p) => p.trim());
      if (parts.length < 2) {
        newLines.push(rawLine);
        return;
      }
      const type = parts[0].toUpperCase();
      const payload = type !== 'MATCH' && parts.length >= 3 ? parts[1].toLowerCase() : '';
      const target = type === 'MATCH' ? parts[1] : parts.length >= 3 ? parts[2] : parts[1];
      const normTarget = target === '直连' ? 'DIRECT' : target === '拒绝' || target === '拦截' ? 'REJECT' : target;
      const key = `${type}|${payload}|${normTarget.toUpperCase()}`;

      if (!seenExact.has(key)) {
        seenExact.add(key);
        newLines.push(rawLine);
      }
    });

    onChangeRulesText(newLines.join('\n'));
  };

  // 单独删除指定行
  const handleRemoveSingleDuplicateLine = (lineNumber: number) => {
    const lines = rulesText.split('\n');
    if (lineNumber >= 1 && lineNumber <= lines.length) {
      lines.splice(lineNumber - 1, 1);
      onChangeRulesText(lines.join('\n'));
    }
  };

  return (
    <div className="space-y-3.5">
      {/* 常用分流场景快捷追加工具栏 */}
      <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40 space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center space-x-1.5 text-xs text-slate-800 dark:text-slate-200">
            <span className="font-semibold">分流规则快捷配置</span>
          </div>

          <div className="flex items-center space-x-2 text-xs">
            <button
              type="button"
              onClick={onAutoSetupWebsiteUrlTest}
              className="px-2.5 py-1 rounded-md bg-sky-600 hover:bg-sky-500 text-white font-medium text-xs transition cursor-pointer flex items-center space-x-1"
              title="自动添加常用服务 (AI、流媒体、TG) 的测速策略组与规则"
            >
              <Zap size={12} />
              <span>载入常用服务规则</span>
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
                `DOMAIN,api.ip.sb,DIRECT`,
                `DOMAIN-SUFFIX,ip.sb,DIRECT`,
                `DOMAIN,ipinfo.io,DIRECT`,
                `DOMAIN,ipwho.is,DIRECT`,
                `DOMAIN-SUFFIX,ipwho.is,DIRECT`,
                `DOMAIN-SUFFIX,cn,DIRECT`,
                `GEOIP,CN,DIRECT`,
              ])
            }
            className="p-2 rounded-md bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800 text-left transition cursor-pointer flex flex-col justify-between"
          >
            <span className="font-semibold text-slate-800 dark:text-slate-200 flex items-center space-x-1.5">
              <Radio size={13} className="text-slate-500" />
              <span>大陆与测活直连 (DIRECT)</span>
            </span>
            <span className="text-2xs text-slate-500 dark:text-slate-400 mt-1">
              → 大陆流量与 GFW 测活直连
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
              onChange={(e) => {
                setNewRuleType(e.target.value);
                setAddRuleError('');
              }}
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
              onChange={(e) => {
                setNewRulePayload(e.target.value);
                setAddRuleError('');
              }}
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
              onChange={(e) => {
                setNewRuleTarget(e.target.value);
                setAddRuleError('');
              }}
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
        {addRuleError && (
          <div className="flex items-center space-x-1.5 text-xs text-rose-600 dark:text-rose-400 font-medium pt-1">
            <AlertCircle size={13} className="shrink-0" />
            <span>{addRuleError}</span>
          </div>
        )}
      </div>

      {/* 重复规则检测与清理 */}
      {duplicateRuleIssues.length > 0 && (
        <div className="p-3 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-900/60 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center space-x-1.5 text-xs font-semibold text-slate-800 dark:text-slate-200">
              <AlertCircle size={14} className="text-amber-600 dark:text-amber-400 shrink-0" />
              <span>
                检测到 {duplicateRuleIssues.length} 处重复规则
                {duplicateRuleIssues.some((i) => i.isExact) ? '（包含完全重复项）' : ''}：
              </span>
            </div>
            {duplicateRuleIssues.some((i) => i.isExact) && (
              <button
                type="button"
                onClick={handleRemoveDuplicateRules}
                className="px-2.5 py-1 rounded-md bg-slate-800 hover:bg-slate-700 dark:bg-slate-700 dark:hover:bg-slate-600 text-white text-xs font-medium transition cursor-pointer flex items-center space-x-1 shadow-xs"
              >
                <Trash2 size={12} />
                <span>清理完全重复项</span>
              </button>
            )}
          </div>
          <div className="space-y-1.5 max-h-40 overflow-y-auto">
            {duplicateRuleIssues.map((issue, idx) => (
              <div
                key={idx}
                className="flex flex-wrap items-center justify-between gap-2 px-2.5 py-1.5 rounded-md bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs"
              >
                <div className="flex flex-wrap items-center gap-1.5 font-mono text-slate-700 dark:text-slate-300">
                  <span className="font-semibold text-amber-700 dark:text-amber-400">
                    第 {issue.lineNumber} 行:
                  </span>
                  <span className="font-medium text-slate-900 dark:text-slate-100">{issue.lineText}</span>
                  <span className="text-2xs text-slate-500 dark:text-slate-400 font-sans">
                    {issue.isExact
                      ? `(与第 ${issue.firstLineNumber} 行完全重复)`
                      : `(与第 ${issue.firstLineNumber} 行条件相同，自上而下匹配将不会生效)`}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => handleRemoveSingleDuplicateLine(issue.lineNumber)}
                  className="px-2 py-0.5 rounded-md bg-slate-100 dark:bg-slate-800 hover:bg-rose-100 dark:hover:bg-rose-950/60 text-slate-600 dark:text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 text-xs font-medium transition cursor-pointer flex items-center space-x-1"
                >
                  <Trash2 size={11} />
                  <span>删除此行</span>
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* 策略组有效性检测告警条 */}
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
                  <span>创建「{issue.target}」策略组</span>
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
            <span className="font-semibold text-slate-800 dark:text-slate-200">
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
