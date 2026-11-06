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
