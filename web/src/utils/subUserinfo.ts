export interface ParsedSubUserInfo {
  upload?: number; // bytes
  download?: number; // bytes
  total?: number; // bytes
  expire?: number; // timestamp in seconds (or ms if > 1e11)
  raw: string;
}

/**
 * 解析 HTTP 响应头中的 subscription-userinfo。
 * 格式形如：upload=12345; download=67890; total=107374182400; expire=1767225600
 */
export function parseSubUserInfo(raw?: string): ParsedSubUserInfo | null {
  if (!raw || !raw.trim()) return null;
  const parts = raw.split(';').map((s) => s.trim()).filter(Boolean);
  const result: ParsedSubUserInfo = { raw };
  let hasValidField = false;

  for (const part of parts) {
    const idx = part.indexOf('=');
    if (idx === -1) continue;
    const key = part.slice(0, idx).trim().toLowerCase();
    const val = part.slice(idx + 1).trim();
    const num = Number(val);
    if (!Number.isNaN(num) && num >= 0) {
      if (key === 'upload') {
        result.upload = num;
        hasValidField = true;
      } else if (key === 'download') {
        result.download = num;
        hasValidField = true;
      } else if (key === 'total') {
        result.total = num;
        hasValidField = true;
      } else if (key === 'expire') {
        result.expire = num;
        hasValidField = true;
      }
    }
  }

  if (!hasValidField) return null;
  return result;
}

/**
 * 校验解析出的 subscription-userinfo 是否包含上游实际响应的有效流量统计数据。
 *
 * 核心判定准则（对齐用户诉求）：
 * 1. 订阅源上游如果响应了统计流量才显示；
 * 2. 未响应、不支持、或全为 0 (如 upload=0; download=0; total=0)、或仅含到期时间而无流量限额/用量统计时，均不显示流量统计。
 */
export function hasTrafficStats(parsed: ParsedSubUserInfo | null): boolean {
  if (!parsed) return false;
  const hasTotal = typeof parsed.total === 'number' && parsed.total > 0;
  const hasUsage =
    (typeof parsed.upload === 'number' && parsed.upload > 0) ||
    (typeof parsed.download === 'number' && parsed.download > 0);
  return hasTotal || hasUsage;
}
