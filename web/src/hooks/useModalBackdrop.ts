import { useRef, useCallback, useEffect } from 'react';

const escapeCloseStack: Array<() => void> = [];
let keyListenerAttached = false;

function handleGlobalKeyDown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || escapeCloseStack.length === 0) return;
  const topClose = escapeCloseStack[escapeCloseStack.length - 1];
  e.stopPropagation();
  topClose();
}

function registerEscapeHandler(fn: () => void) {
  escapeCloseStack.push(fn);
  if (!keyListenerAttached && typeof document !== 'undefined') {
    document.addEventListener('keydown', handleGlobalKeyDown);
    keyListenerAttached = true;
  }
  return () => {
    const idx = escapeCloseStack.lastIndexOf(fn);
    if (idx !== -1) {
      escapeCloseStack.splice(idx, 1);
    }
    if (escapeCloseStack.length === 0 && keyListenerAttached && typeof document !== 'undefined') {
      document.removeEventListener('keydown', handleGlobalKeyDown);
      keyListenerAttached = false;
    }
  };
}

/**
 * useModalBackdrop
 * 弹出窗口点击外部区域自动关闭 Hook（可选由 isOpen 门控支持 Esc 关闭最顶层弹窗）
 * - 当鼠标在弹窗遮罩/背景区域按下并抬起时触发 onClose
 * - 若鼠标在弹窗内容区域按下（如文本选区拖拽）后滑出背景释放，不会误触发关闭
 * - 传入 isOpen===true 时，按下 Escape 键仅关闭栈顶弹窗
 */
export function useModalBackdrop(onClose?: () => void, isOpen?: boolean) {
  const isBackdropMouseDown = useRef(false);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!isOpen) return;
    const closeTop = () => onCloseRef.current?.();
    return registerEscapeHandler(closeTop);
  }, [isOpen]);

  const onMouseDown = useCallback((e: React.MouseEvent) => {
    isBackdropMouseDown.current = e.target === e.currentTarget;
  }, []);

  const onClick = useCallback(
    (e: React.MouseEvent) => {
      if (isBackdropMouseDown.current && e.target === e.currentTarget) {
        onClose?.();
      }
      isBackdropMouseDown.current = false;
    },
    [onClose]
  );

  return { onMouseDown, onClick };
}
