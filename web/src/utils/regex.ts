/**
 * 正则表达式安全辅助工具
 * 用于消除 Go/Perl 格式行内修饰符在 JavaScript RegExp 中的语法报错，
 * 并提供安全的匹配、验证与标签转换方法，杜绝任何未捕获异常导致 React 渲染崩溃。
 */

/**
 * 将 Go/Perl 风格的正则表达式字符串转换为 JavaScript 安全的正则形式
 * 剥离如 (?i), (?-i), (?m), (?s) 等 JS 不支持的行内修饰符
 */
function cleanGoRegexForJS(pattern?: string | null): string {
  if (!pattern) return '';
  return pattern.replace(/\(\?[a-zA-Z-]+\)/g, '');
}

/**
 * 校验正则表达式的合法性，返回 { valid, error }
 */
export function validateRegex(pattern?: string | null): { valid: boolean; error?: string } {
  if (!pattern || !pattern.trim()) return { valid: true };
  try {
    const cleanPattern = cleanGoRegexForJS(pattern);
    new RegExp(cleanPattern, 'i');
    return { valid: true };
  } catch (err: unknown) {
    const message = err instanceof Error ? err.message : String(err);
    return {
      valid: false,
      error: message || '正则表达式语法错误，请检查括号与特殊符号是否闭合',
    };
  }
}

// 正则编译与匹配全局缓存，避免反复 new RegExp 造成的频繁 GC 与卡顿
const regexCache = new Map<string, RegExp>();
const MAX_REGEX_CACHE_SIZE = 500;

/**
 * 安全地编译或测试正则表达式，若遇到语法错误或非法字符则返回 false，永不抛出崩溃异常
 */
export function safeRegexMatch(
  pattern?: string | null,
  text?: string | null,
  flags = 'i'
): boolean {
  if (!pattern || !text) return false;
  try {
    const cacheKey = `${flags}:::${pattern}`;
    let re = regexCache.get(cacheKey);
    if (!re) {
      const cleanPattern = cleanGoRegexForJS(pattern);
      re = new RegExp(cleanPattern, flags);
      if (regexCache.size >= MAX_REGEX_CACHE_SIZE) {
        // 清理前 100 个旧条目，防止无界增长
        const keysToDelete = Array.from(regexCache.keys()).slice(0, 100);
        for (const k of keysToDelete) {
          regexCache.delete(k);
        }
      }
      regexCache.set(cacheKey, re);
    }
    if (re.global || re.sticky) {
      re.lastIndex = 0;
    }
    return re.test(text);
  } catch {
    return false;
  }
}

/**
 * 转义字符串中的正则表达式特殊字符，便于安全组合
 */
export function escapeRegexToken(token: string): string {
  return token.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * 将标签列表转为标准的 Go / Clash 正则表达式
 * 示例：['香港', 'HK', 'IPLC'] -> '(?i)香港|HK|IPLC'
 */
export function tokensToRegex(tokens: string[]): string {
  const cleanTokens = Array.from(
    new Set(
      tokens
        .map((t) => t.trim())
        .filter(Boolean)
    )
  );
  if (cleanTokens.length === 0) return '';
  const escaped = cleanTokens.map((t) => escapeRegexToken(t));
  return `(?i)${escaped.join('|')}`;
}

/**
 * 反向解析已有正则表达式为可视化标签
 * 若包含复杂语法（如先行断言、字符组范围、通配符等）则标记 isComplex: true
 */
export function regexToTokens(pattern?: string | null): { tokens: string[]; isComplex: boolean } {
  if (!pattern || !pattern.trim()) {
    return { tokens: [], isComplex: false };
  }

  const trimmed = pattern.trim();
  // 剥离开头的 (?i) 或其他行内标志
  let inner = trimmed.replace(/^\(\?[a-zA-Z-]+\)/, '').trim();

  // 若外层被一层大括号或括号包裹: (a|b)
  if (inner.startsWith('(') && inner.endsWith(')')) {
    let depth = 0;
    let isSingleWrapper = true;
    for (let i = 0; i < inner.length - 1; i++) {
      if (inner[i] === '\\') {
        i++;
        continue;
      }
      if (inner[i] === '(') depth++;
      if (inner[i] === ')') depth--;
      if (depth === 0) {
        isSingleWrapper = false;
        break;
      }
    }
    if (isSingleWrapper) {
      inner = inner.slice(1, -1).trim();
    }
  }

  // 检测是否存在高级复杂正则结构
  const complexIndicators = [
    '(?=', '(?!', '(?<=', '(?<!',
    '\\d', '\\w', '\\s', '\\b',
    '.*', '.+', '[^', '{', '}',
  ];
  const hasComplex = complexIndicators.some((ci) => inner.includes(ci));

  // 尝试按未转义的 | 分割
  const tokens: string[] = [];
  let current = '';
  let isEscaped = false;

  for (let i = 0; i < inner.length; i++) {
    const char = inner[i];
    if (isEscaped) {
      current += char;
      isEscaped = false;
      continue;
    }
    if (char === '\\') {
      isEscaped = true;
      continue;
    }
    if (char === '|') {
      if (current.trim()) {
        tokens.push(current.trim());
      }
      current = '';
      continue;
    }
    current += char;
  }
  if (current.trim()) {
    tokens.push(current.trim());
  }

  // 去重并过滤
  const uniqueTokens = Array.from(new Set(tokens.filter(Boolean)));

  return {
    tokens: uniqueTokens,
    isComplex: hasComplex,
  };
}

/**
 * 查找文本中命中的具体关键词，用于测试台直观高亮反馈
 */
export function findMatchingToken(pattern?: string | null, text?: string | null): string | null {
  if (!pattern || !text) return null;
  const { tokens } = regexToTokens(pattern);
  for (const token of tokens) {
    if (safeRegexMatch(escapeRegexToken(token), text)) {
      return token;
    }
  }
  if (safeRegexMatch(pattern, text)) {
    return pattern;
  }
  return null;
}
