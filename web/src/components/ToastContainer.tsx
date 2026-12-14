import { AlertTriangle, CheckCircle2, Info, X, XCircle } from 'lucide-react';

export type ToastKind = 'info' | 'success' | 'warning' | 'error';

export interface ToastItem {
  id: string;
  kind: ToastKind;
  title: string;
  message?: string;
}

interface ToastContainerProps {
  toasts: ToastItem[];
  onDismiss: (id: string) => void;
}

export function ToastContainer({ toasts, onDismiss }: ToastContainerProps) {
  if (toasts.length === 0) return null;

  return (
    <div
      className="fixed bottom-4 right-4 z-50 flex flex-col gap-2 max-w-sm w-[calc(100vw-2rem)] pointer-events-none"
      aria-live="polite"
    >
      {toasts.map((t) => {
        const style = (() => {
          switch (t.kind) {
            case 'success':
              return {
                icon: CheckCircle2,
                color: 'var(--status-ok)',
                bg: 'var(--status-ok-bg)',
              };
            case 'warning':
              return {
                icon: AlertTriangle,
                color: 'var(--status-warn)',
                bg: 'var(--status-warn-bg)',
              };
            case 'error':
              return {
                icon: XCircle,
                color: 'var(--status-err)',
                bg: 'var(--status-err-bg)',
              };
            default:
              return {
                icon: Info,
                color: 'var(--accent)',
                bg: 'var(--accent-soft)',
              };
          }
        })();
        const Icon = style.icon;

        return (
          <div
            key={t.id}
            className="pointer-events-auto animate-toast-in bg-[var(--bg-card)] border border-[var(--border-strong)] rounded-xl shadow-lg p-3 flex items-start gap-2.5"
          >
            <span
              className="w-6 h-6 rounded-lg flex items-center justify-center shrink-0 mt-0.5"
              style={{ color: style.color, backgroundColor: style.bg }}
            >
              <Icon className="w-3.5 h-3.5" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="text-xs font-semibold text-[var(--text-primary)] truncate">
                {t.title}
              </div>
              {t.message && (
                <div className="text-[11px] text-[var(--text-secondary)] mt-0.5 line-clamp-2">
                  {t.message}
                </div>
              )}
            </div>
            <button
              type="button"
              onClick={() => onDismiss(t.id)}
              aria-label="Đóng thông báo"
              className="text-[var(--text-muted)] hover:text-[var(--text-primary)] p-0.5 rounded cursor-pointer shrink-0"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
