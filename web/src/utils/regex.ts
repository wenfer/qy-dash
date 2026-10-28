/**
 * 正则表达式安全辅助工具
 * 用于消除 Go/Perl 格式行内修饰符在 JavaScript RegExp 中的语法报错，
 * 并提供安全的匹配与构造方法，杜绝任何未捕获异常导致 React 渲染崩溃。
 */

/**
 * 将 Go/Perl 风格的正则表达式字符串转换为 JavaScript 安全的正则形式
 * 剥离如 (?i), (?-i), (?m), (?s) 等 JS 不支持的行内修饰符
 */
export function cleanGoRegexForJS(pattern?: string | null): string {
  if (!pattern) return '';
  return pattern.replace(/\(\?[a-zA-Z-]+\)/g, '');
}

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
    const cleanPattern = cleanGoRegexForJS(pattern);
    return new RegExp(cleanPattern, flags).test(text);
  } catch {
    return false;
  }
}

/**
 * 安全创建 RegExp 对象，失败时返回 null
 */
export function safeCreateRegex(pattern?: string | null, flags = 'i'): RegExp | null {
  if (!pattern) return null;
  try {
    const cleanPattern = cleanGoRegexForJS(pattern);
    return new RegExp(cleanPattern, flags);
  } catch {
    return null;
  }
}
