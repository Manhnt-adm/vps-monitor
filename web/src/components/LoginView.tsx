import { useState, type FormEvent } from 'react';
import { ApiError } from '../api/client';

interface LoginViewProps {
  onLogin: (password: string) => Promise<void>;
}

export function LoginView({ onLogin }: LoginViewProps) {
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!password.trim() || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      await onLogin(password);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 429) {
          const waitText = err.retryAfterSec
            ? ` Vui lòng thử lại sau ${Math.ceil(err.retryAfterSec / 60)} phút (${err.retryAfterSec}s).`
            : '';
          setError(`Quá nhiều lần đăng nhập sai.${waitText}`);
        } else if (err.status === 401) {
          setError('Mật khẩu quản trị không đúng.');
        } else {
          setError(err.message);
        }
      } else {
        setError('Không thể kết nối tới máy chủ.');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen bg-[var(--bg-canvas)] flex items-center justify-center px-4">
      <div className="w-full max-w-sm bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl p-6 shadow-[var(--shadow-card)]">
        <div className="mb-5">
          <div className="flex items-center gap-2 mb-1">
            <span className="inline-block w-2.5 h-2.5 rounded-full bg-[var(--accent)]" />
            <h1 className="text-base font-semibold tracking-tight text-[var(--text-primary)]">
              VPS Monitor
            </h1>
          </div>
          <p className="text-xs text-[var(--text-secondary)]">
            Nhập mật khẩu quản trị viên để truy cập bảng điều khiển.
          </p>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label
              htmlFor="admin-password"
              className="block text-xs font-medium text-[var(--text-secondary)] mb-1.5"
            >
              Mật khẩu
            </label>
            <input
              id="admin-password"
              type="password"
              autoFocus
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Nhập mật khẩu admin"
              className="w-full px-3 py-2 text-sm bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
              disabled={submitting}
            />
          </div>

          {error && (
            <div
              role="alert"
              className="px-3 py-2 text-xs text-[#ef4444] bg-[#ef4444]/10 border border-[#ef4444]/30 rounded-lg"
            >
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={submitting || !password}
            className="w-full py-2 px-3 text-sm font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-50 disabled:cursor-not-allowed rounded-lg transition-colors cursor-pointer"
          >
            {submitting ? 'Đang đăng nhập...' : 'Đăng nhập'}
          </button>
        </form>
      </div>
    </div>
  );
}
