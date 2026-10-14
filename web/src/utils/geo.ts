/**
 * ISO 3166-1 alpha-2 国家码 → 国旗 emoji。
 *
 * 由两个「区域指示符号」组成（U+1F1E6 为字母 A 的基位），
 * 无需维护 200+ 条字面量表，天然覆盖全部国家。
 *
 * 例：'HK' → 🇭🇰
 *
 * 选用 emoji 而非 flag-icons / circle-flags 等 CSS 库的原因：
 * 项目里已有大量 emoji 国标（节点名中的 🇭🇰🇯🇵 等），emoji 与既有视觉风格一致，
 * 且零依赖、零构建体积。
 */
export function flagOf(countryCode?: string): string {
  if (!countryCode || countryCode.length !== 2) return '';
  const cc = countryCode.toUpperCase();
  const A = 0x1f1e6;
  const isLetter = (c: string) => c >= 'A' && c <= 'Z';
  if (!isLetter(cc[0]) || !isLetter(cc[1])) return '';
  return String.fromCodePoint(A + (cc.charCodeAt(0) - 65), A + (cc.charCodeAt(1) - 65));
}

/**
 * 带占位符的国旗展示。
 *
 * `country_code` 为空时返回一个中性占位符而非空串——
 * 留空白会被误读为「还没加载出来」，而实际状态是「尚未解析」，
 * 两者对用户的含义完全不同。
 *
 * emoji 国旗在部分系统（尤其 Windows）会渲染成两个字母（如 HK）而非图形，
 * 这是平台字体问题，不为此引入图片方案兜底。
 */
export function flagWithFallback(countryCode?: string): string {
  return flagOf(countryCode) || '◻';
}