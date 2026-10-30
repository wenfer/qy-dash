import React, { useState } from 'react';
import { Activity, Loader2, Shuffle } from 'lucide-react';
import { apiFetch } from '../utils/api';
import {
  DEFAULT_REALITY_SNI,
  describeSNIProximity,
  MeasuredSNI,
  REALITY_SNI_PRESETS,
} from '../utils/realitySni';

interface RealitySNIFieldProps {
  serverId: string;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  inputId?: string;
}

export const RealitySNIField: React.FC<RealitySNIFieldProps> = ({
  serverId,
  value,
  onChange,
  disabled = false,
  inputId = 'reality-sni',
}) => {
  const [testing, setTesting] = useState(false);
  const [candidates, setCandidates] = useState<MeasuredSNI[]>([]);
  const [error, setError] = useState('');

  const recommend = async () => {
    setTesting(true);
    setError('');
    try {
      const res = await apiFetch(`/api/v1/servers/${serverId}/reality-sni`, { method: 'POST' });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || '节点实测失败');
      const measured = Array.isArray(data.candidates) ? data.candidates.slice(0, 5) as MeasuredSNI[] : [];
      setCandidates(measured);
      if (data.recommended?.domain) onChange(data.recommended.domain);
    } catch (err: any) {
      setCandidates([]);
      setError(err.message || '节点实测失败');
    } finally {
      setTesting(false);
    }
  };

  const pickRandom = () => {
    const alternatives = REALITY_SNI_PRESETS.filter((item) => item.category !== 'Apple' && item.domain !== value.trim());
    if (alternatives.length > 0) onChange(alternatives[Math.floor(Math.random() * alternatives.length)].domain);
  };

  return (
    <div className="space-y-1.5">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5">
        <label htmlFor={inputId} className="text-xs font-medium text-slate-700 dark:text-slate-300">
          Reality 目标伪装域名 (SNI)
        </label>
        <div className="flex flex-wrap items-center gap-1">
          <button
            type="button"
            onClick={recommend}
            disabled={disabled || testing}
            className="px-2 py-0.5 rounded-sm bg-sky-50 dark:bg-sky-950/40 border border-sky-200 dark:border-sky-800 text-xs text-sky-700 dark:text-sky-300 cursor-pointer disabled:opacity-60 flex items-center gap-1"
            title="从当前 VPS 验证 TLS 1.3、HTTP/2、证书、网络前缀与连接延迟"
          >
            {testing ? <Loader2 size={10} className="animate-spin" /> : <Activity size={10} />}
            <span>{testing ? '实测中' : '节点实测推荐'}</span>
          </button>
          <button
            type="button"
            onClick={pickRandom}
            disabled={disabled}
            className="px-2 py-0.5 rounded-sm bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700 text-xs text-slate-700 dark:text-slate-300 cursor-pointer disabled:opacity-60 flex items-center gap-1"
          >
            <Shuffle size={10} /><span>随机</span>
          </button>
        </div>
      </div>

      <input
        id={inputId}
        type="text"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        disabled={disabled}
        placeholder={`例如: ${DEFAULT_REALITY_SNI}`}
        className="w-full bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2 text-slate-900 dark:text-white font-mono text-xs focus:outline-none focus:border-sky-500 disabled:opacity-60"
      />

      {error && <p role="alert" className="text-xs text-rose-600 dark:text-rose-400">{error}</p>}
      {candidates.length > 0 && (
        <div className="border border-slate-200 dark:border-slate-800 rounded-md divide-y divide-slate-200 dark:divide-slate-800" aria-label="节点实测 SNI 候选">
          {candidates.map((candidate, index) => (
            <button
              key={candidate.domain}
              type="button"
              disabled={disabled}
              onClick={() => onChange(candidate.domain)}
              className={`w-full px-2.5 py-2 flex items-center justify-between gap-3 text-left hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-60 ${value === candidate.domain ? 'bg-sky-50 dark:bg-sky-950/30' : ''}`}
            >
              <span className="min-w-0">
                <span className="font-mono text-xs text-slate-800 dark:text-slate-200">{candidate.domain}</span>
                <span className="block text-2xs text-slate-500 truncate">{candidate.name} · {candidate.remote_ip}</span>
              </span>
              <span className="shrink-0 text-right">
                <span className="block font-mono text-xs text-slate-700 dark:text-slate-300">{candidate.connect_ms.toFixed(0)} ms</span>
                <span className="text-2xs text-slate-500">{index === 0 ? '推荐 · ' : ''}{describeSNIProximity(candidate.proximity)}</span>
              </span>
            </button>
          ))}
        </div>
      )}

      <select
        aria-label="选择 Reality SNI 预设"
        value={REALITY_SNI_PRESETS.some((item) => item.domain === value.trim()) ? value.trim() : 'custom'}
        onChange={(event) => event.target.value !== 'custom' && onChange(event.target.value)}
        disabled={disabled}
        className="w-full bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-sm px-2 py-1.5 text-xs text-slate-700 dark:text-slate-300 focus:outline-none focus:border-sky-500 cursor-pointer disabled:opacity-60"
      >
        <option value="custom" disabled>选择经过验证的预置域名…</option>
        <optgroup label="优先候选">
          {REALITY_SNI_PRESETS.filter((item) => item.category !== 'Apple').map((item) => (
            <option key={item.domain} value={item.domain}>{item.domain} - {item.name}</option>
          ))}
        </optgroup>
        <optgroup label="Apple 生态（仅作备用）">
          {REALITY_SNI_PRESETS.filter((item) => item.category === 'Apple').map((item) => (
            <option key={item.domain} value={item.domain}>{item.domain} - {item.name}</option>
          ))}
        </optgroup>
      </select>
    </div>
  );
};
