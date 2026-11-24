/**
 * 复制文本到剪贴板，兼容现代 Clipboard API (HTTPS/localhost)
 * 与传统 execCommand 降级方案 (HTTP/无安全上下文/移动端/无权限环境)。
 */
export async function copyToClipboard(text: string): Promise<boolean> {
  if (!text) return false;

  // 1. 优先尝试现代 navigator.clipboard API (需安全上下文)
  if (typeof navigator !== 'undefined' && navigator?.clipboard && typeof navigator.clipboard.writeText === 'function') {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 写入失败（如未授权或在非安全上下文触发），降级到 execCommand
    }
  }

  // 2. 降级方案：创建不可见 textarea 并执行 document.execCommand('copy')
  if (typeof document !== 'undefined') {
    try {
      const textarea = document.createElement('textarea');
      textarea.value = text;
      textarea.setAttribute('readonly', '');
      textarea.style.position = 'fixed';
      textarea.style.top = '-9999px';
      textarea.style.left = '-9999px';
      textarea.style.opacity = '0';
      document.body.appendChild(textarea);
      textarea.focus();
      textarea.select();
      textarea.setSelectionRange(0, textarea.value.length);
      const success = document.execCommand('copy');
      document.body.removeChild(textarea);
      return success;
    } catch {
      return false;
    }
  }

  return false;
}
