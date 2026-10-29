import { useRef, useCallback } from 'react';

/**
 * useModalBackdrop
 * 弹出窗口点击外部区域自动关闭 Hook
 * - 当鼠标在弹窗遮罩/背景区域按下并抬起时触发 onClose
 * - 若鼠标在弹窗内容区域按下（如文本选区拖拽）后滑出背景释放，不会误触发关闭
 */
export function useModalBackdrop(onClose?: () => void) {
  const isBackdropMouseDown = useRef(false);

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
