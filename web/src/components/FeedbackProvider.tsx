import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  ConfirmOptions,
  ToastVariant,
  registerFeedbackHandlers,
} from '../utils/feedback';

interface ToastEntry {
  id: number;
  message: string;
  variant: ToastVariant;
}

interface PendingConfirm {
  options: ConfirmOptions;
  resolve: (confirmed: boolean) => void;
}

const ToastItem: React.FC<{
  toast: ToastEntry;
  onDismiss: (id: number) => void;
}> = ({ toast, onDismiss }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const timerRef = useRef<number | null>(null);

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const scheduleDismiss = useCallback(() => {
    clearTimer();
    timerRef.current = window.setTimeout(() => {
      onDismiss(toast.id);
    }, 4200);
  }, [clearTimer, onDismiss, toast.id]);

  useEffect(() => {
    const el = ref.current as (HTMLDivElement & { showPopover?: () => void; hidePopover?: () => void }) | null;
    if (el && typeof el.showPopover === 'function') {
      try {
        el.showPopover();
      } catch {
        // Ignore if popover is already open or unsupported
      }
    }
    scheduleDismiss();
    return () => {
      clearTimer();
      if (el && typeof el.hidePopover === 'function') {
        try {
          el.hidePopover();
        } catch {}
      }
    };
  }, [clearTimer, scheduleDismiss]);

  const dotColor =
    toast.variant === 'error'
      ? 'bg-bad'
      : toast.variant === 'warn'
        ? 'bg-warn'
        : 'bg-ok';

  return (
    <div
      ref={ref}
      {...({ popover: 'manual' } as any)}
      className="qy-toast pointer-events-auto"
    >
      <div
        onMouseEnter={clearTimer}
        onMouseLeave={scheduleDismiss}
        onFocus={clearTimer}
        onBlur={scheduleDismiss}
        className="glass-popover rounded-2xl px-3.5 py-2.5 text-xs text-slate-900 dark:text-slate-100 flex items-start justify-between gap-3 w-full"
      >
        <div className="flex items-start gap-2 min-w-0">
          <span className={`w-2 h-2 rounded-full mt-1 shrink-0 ${dotColor}`} aria-hidden="true" />
          <span className="leading-snug break-words">{toast.message}</span>
        </div>
        <button
          type="button"
          onClick={() => onDismiss(toast.id)}
          className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 cursor-pointer shrink-0 px-1 leading-none text-sm"
          aria-label="关闭通知"
        >
          ×
        </button>
      </div>
    </div>
  );
};

export const FeedbackProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [toasts, setToasts] = useState<ToastEntry[]>([]);
  const [liveText, setLiveText] = useState('');
  const [pendingConfirm, setPendingConfirm] = useState<PendingConfirm | null>(null);

  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const cancelBtnRef = useRef<HTMLButtonElement | null>(null);
  const confirmBtnRef = useRef<HTMLButtonElement | null>(null);
  const queuedToastsRef = useRef<Array<{ message: string; variant: ToastVariant }>>([]);
  const confirmQueueRef = useRef<PendingConfirm[]>([]);
  const activeConfirmRef = useRef<PendingConfirm | null>(null);
  const nextIdRef = useRef(1);

  const announce = useCallback((message: string) => {
    const doc = document as Document & { ariaNotify?: (msg: string) => void };
    if (typeof doc.ariaNotify === 'function') {
      doc.ariaNotify(message);
    } else {
      setLiveText(message);
    }
  }, []);

  const pushToast = useCallback(
    (message: string, variant: ToastVariant) => {
      if (dialogRef.current?.open) {
        queuedToastsRef.current.push({ message, variant });
        return;
      }
      const id = nextIdRef.current++;
      setToasts((prev) => [...prev.slice(-4), { id, message, variant }]);
      announce(message);
    },
    [announce]
  );

  const dismissToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const openNextConfirm = useCallback(() => {
    if (activeConfirmRef.current || confirmQueueRef.current.length === 0) return;
    const next = confirmQueueRef.current.shift()!;
    activeConfirmRef.current = next;
    setPendingConfirm(next);
  }, []);

  const requestConfirm = useCallback(
    (options: ConfirmOptions) => {
      return new Promise<boolean>((resolve) => {
        confirmQueueRef.current.push({ options, resolve });
        openNextConfirm();
      });
    },
    [openNextConfirm]
  );

  useEffect(() => {
    registerFeedbackHandlers(pushToast, requestConfirm);
    return () => {
      registerFeedbackHandlers(null, null);
      while (confirmQueueRef.current.length > 0) {
        confirmQueueRef.current.shift()?.resolve(false);
      }
      activeConfirmRef.current?.resolve(false);
      activeConfirmRef.current = null;
    };
  }, [pushToast, requestConfirm]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog || !pendingConfirm) return;
    if (!dialog.open) {
      dialog.returnValue = '';
      dialog.showModal();
      const targetBtn = pendingConfirm.options.destructive ? cancelBtnRef.current : confirmBtnRef.current;
      window.setTimeout(() => targetBtn?.focus(), 0);
    }
  }, [pendingConfirm]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    const handleClose = () => {
      const confirmed = dialog.returnValue === 'confirm';
      dialog.returnValue = '';
      const cur = activeConfirmRef.current;
      activeConfirmRef.current = null;
      setPendingConfirm(null);
      cur?.resolve(confirmed);

      while (queuedToastsRef.current.length > 0) {
        const queued = queuedToastsRef.current.shift()!;
        pushToast(queued.message, queued.variant);
      }
      openNextConfirm();
    };

    dialog.addEventListener('close', handleClose);

    // Safari 外部点击关闭回退（仅允许非危险确认弹窗）
    let pressedOutside = false;
    const supportsClosedBy = 'closedBy' in HTMLDialogElement.prototype;
    const isOutside = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    const onPointerDown = (e: PointerEvent) => {
      if (supportsClosedBy || !dialog.open) return;
      pressedOutside = dialog.getAttribute('closedby') === 'any' && isOutside(e);
    };
    const onPointerUp = (e: PointerEvent) => {
      if (supportsClosedBy || !dialog.open) return;
      if (pressedOutside && dialog.getAttribute('closedby') === 'any' && isOutside(e)) {
        dialog.close('');
      }
      pressedOutside = false;
    };

    dialog.addEventListener('pointerdown', onPointerDown);
    dialog.addEventListener('pointerup', onPointerUp);

    return () => {
      dialog.removeEventListener('close', handleClose);
      dialog.removeEventListener('pointerdown', onPointerDown);
      dialog.removeEventListener('pointerup', onPointerUp);
    };
  }, [openNextConfirm, pushToast]);

  const destructive = Boolean(pendingConfirm?.options.destructive);

  return (
    <>
      {children}

      <div className="sr-only" aria-live="polite" aria-atomic="true">
        {liveText}
      </div>

      <div
        role="region"
        aria-label="系统通知"
        className="fixed bottom-4 right-4 z-[70] flex flex-col gap-2 w-80 max-w-[calc(100vw-2rem)] pointer-events-none"
      >
        {toasts.map((toast) => (
          <ToastItem key={toast.id} toast={toast} onDismiss={dismissToast} />
        ))}
      </div>

      <dialog
        ref={dialogRef}
        aria-labelledby="qy-confirm-title"
        {...({ closedby: destructive ? 'closerequest' : 'any' } as any)}
        className="glass-modal glass-dialog rounded-[22px] p-0 w-[26rem] text-slate-900 dark:text-slate-100"
      >
        {pendingConfirm && (
          <form method="dialog" className="p-5 space-y-4 text-xs">
            <div className="space-y-1.5">
              <h1 id="qy-confirm-title" className="text-sm font-semibold text-slate-900 dark:text-white">
                {pendingConfirm.options.title}
              </h1>
              <p className="text-slate-600 dark:text-slate-300 leading-relaxed whitespace-pre-line">
                {pendingConfirm.options.message}
              </p>
            </div>
            <div className="flex justify-end gap-2 pt-1">
              <button
                ref={cancelBtnRef}
                value="cancel"
                autoFocus={destructive}
                className="px-4 py-1.5 rounded-full border border-slate-200 dark:border-slate-700 bg-white/70 dark:bg-white/10 hover:bg-slate-100 dark:hover:bg-white/15 text-slate-700 dark:text-slate-200 font-medium cursor-pointer transition"
              >
                {pendingConfirm.options.cancelLabel || '取消'}
              </button>
              <button
                ref={confirmBtnRef}
                value="confirm"
                autoFocus={!destructive}
                className={`px-4 py-1.5 rounded-full text-white font-medium cursor-pointer transition ${
                  destructive ? 'bg-bad hover:bg-bad/90' : 'bg-accent hover:bg-accent/90'
                }`}
              >
                {pendingConfirm.options.confirmLabel || (destructive ? '删除' : '确认')}
              </button>
            </div>
          </form>
        )}
      </dialog>
    </>
  );
};
