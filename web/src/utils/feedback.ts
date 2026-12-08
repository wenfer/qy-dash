export type ToastVariant = 'ok' | 'error' | 'warn';

export interface ConfirmOptions {
  title: string;
  message: string;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
}

type ToastHandler = (message: string, variant: ToastVariant) => void;
type ConfirmHandler = (options: ConfirmOptions) => Promise<boolean>;

let toastHandler: ToastHandler | null = null;
let confirmHandler: ConfirmHandler | null = null;

export function registerFeedbackHandlers(
  onToast: ToastHandler | null,
  onConfirm: ConfirmHandler | null
): void {
  toastHandler = onToast;
  confirmHandler = onConfirm;
}

export function showToast(message: string, variant: ToastVariant = 'ok'): void {
  if (toastHandler) {
    toastHandler(message, variant);
    return;
  }
  console.warn('[Feedback] Toast invoked before mount:', variant, message);
}

export function confirmAction(options: ConfirmOptions): Promise<boolean> {
  if (confirmHandler) {
    return confirmHandler(options);
  }
  return Promise.resolve(window.confirm(`${options.title}\n\n${options.message}`));
}
