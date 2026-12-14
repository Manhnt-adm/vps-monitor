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
            ? ` Retry in ${Math.ceil(err.retryAfterSec / 60)} min (${err.retryAfterSec}s).`
            : '';
          setError(`Too many failed attempts.${waitText}`);
        } else if (err.status === 401) {
          setError('Invalid admin password.');
        } else {
          setError(err.message);
        }
      } else {
        setError('Unable to reach server.');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen bg-[#08090a] flex items-center justify-center px-4">
      <div className="w-full max-w-sm bg-[#121417] border border-white/[0.08] rounded-md p-6">
        <div className="mb-5">
          <div className="flex items-center gap-2 mb-1">
            <span className="inline-block w-2 h-2 rounded-full bg-[#3b82f6]" />
            <h1 className="text-base font-semibold tracking-tight text-[#f3f4f6]">
              VPS Monitor
            </h1>
          </div>
          <p className="text-xs text-[#9ca3af]">
            Enter administrator password to access fleet telemetry.
          </p>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label
              htmlFor="admin-password"
              className="block text-xs font-medium text-[#d1d5db] mb-1.5"
            >
              Password
            </label>
            <input
              id="admin-password"
              type="password"
              autoFocus
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Enter admin password"
              className="w-full px-3 py-2 text-sm bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] placeholder-[#6b7280] focus:outline-none focus:border-[#3b82f6]"
              disabled={submitting}
            />
          </div>

          {error && (
            <div
              role="alert"
              className="px-3 py-2 text-xs text-[#ef4444] bg-[#ef4444]/10 border border-[#ef4444]/30 rounded"
            >
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={submitting || !password}
            className="w-full py-2 px-3 text-sm font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] disabled:opacity-50 disabled:cursor-not-allowed rounded transition-colors cursor-pointer"
          >
            {submitting ? 'Signing in...' : 'Sign in'}
          </button>
        </form>
      </div>
    </div>
  );
}
