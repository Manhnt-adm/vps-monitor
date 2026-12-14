import { useEffect, useState, type FormEvent } from 'react';
import {
  api,
  ApiError,
  type AlertConfig,
  type AlertEvent,
  type NodeView,
} from '../api/client';
import {
  formatDateShort,
  formatDateTime,
  formatPrice,
  getRenewalStatus,
  monthlyEquivalent,
} from '../utils/format';

type SettingsTab = 'alerts' | 'billing' | 'security';

interface SettingsModalProps {
  open: boolean;
  nodes: NodeView[];
  onClose: () => void;
  onPasswordChanged: () => void;
}

const DEFAULT_CONFIG: AlertConfig = {
  enabled: true,
  cpu_threshold: 90,
  ram_threshold: 85,
  disk_threshold: 85,
  swap_threshold: 85,
  sustain_sec: 30,
  cooldown_min: 15,
  renewal_warn_days: 7,
  telegram_enabled: false,
  telegram_bot_token: '',
  telegram_chat_id: '',
};

export function SettingsModal({
  open,
  nodes,
  onClose,
  onPasswordChanged,
}: SettingsModalProps) {
  const [tab, setTab] = useState<SettingsTab>('alerts');

  // Alerts tab state
  const [cfg, setCfg] = useState<AlertConfig>(DEFAULT_CONFIG);
  const [events, setEvents] = useState<AlertEvent[]>([]);
  const [loadingAlerts, setLoadingAlerts] = useState(false);
  const [savingAlerts, setSavingAlerts] = useState(false);
  const [testingTg, setTestingTg] = useState(false);
  const [alertNotice, setAlertNotice] = useState<{
    kind: 'ok' | 'err';
    text: string;
  } | null>(null);

  // Security tab state
  const [currentPwd, setCurrentPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [confirmPwd, setConfirmPwd] = useState('');
  const [savingPwd, setSavingPwd] = useState(false);
  const [pwdNotice, setPwdNotice] = useState<{
    kind: 'ok' | 'err';
    text: string;
  } | null>(null);

  useEffect(() => {
    if (!open) return;
    setAlertNotice(null);
    setPwdNotice(null);
    let cancelled = false;
    setLoadingAlerts(true);
    Promise.all([api.getAlertConfig(), api.listAlertEvents(25)])
      .then(([loadedCfg, loadedEvents]) => {
        if (cancelled) return;
        setCfg(loadedCfg);
        setEvents(loadedEvents);
      })
      .catch((err) => {
        if (cancelled) return;
        setAlertNotice({
          kind: 'err',
          text:
            err instanceof ApiError
              ? err.message
              : 'Không thể tải cấu hình cảnh báo.',
        });
      })
      .finally(() => {
        if (!cancelled) setLoadingAlerts(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open]);

  if (!open) return null;

  const handleSaveAlerts = async (e: FormEvent) => {
    e.preventDefault();
    if (savingAlerts) return;
    setSavingAlerts(true);
    setAlertNotice(null);
    try {
      const saved = await api.saveAlertConfig(cfg);
      setCfg(saved);
      setAlertNotice({ kind: 'ok', text: 'Đã lưu cấu hình cảnh báo.' });
    } catch (err) {
      setAlertNotice({
        kind: 'err',
        text: err instanceof ApiError ? err.message : 'Lưu cấu hình thất bại.',
      });
    } finally {
      setSavingAlerts(false);
    }
  };

  const handleTestTelegram = async () => {
    if (testingTg) return;
    setTestingTg(true);
    setAlertNotice(null);
    try {
      const res = await api.testTelegram();
      setAlertNotice({
        kind: 'ok',
        text: res.message || 'Đã gửi tin nhắn thử nghiệm tới Telegram.',
      });
    } catch (err) {
      setAlertNotice({
        kind: 'err',
        text:
          err instanceof ApiError
            ? err.message
            : 'Gửi thử Telegram thất bại.',
      });
    } finally {
      setTestingTg(false);
    }
  };

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault();
    if (savingPwd) return;
    if (newPwd.length < 10) {
      setPwdNotice({
        kind: 'err',
        text: 'Mật khẩu mới phải có ít nhất 10 ký tự.',
      });
      return;
    }
    if (newPwd !== confirmPwd) {
      setPwdNotice({
        kind: 'err',
        text: 'Xác nhận mật khẩu mới không khớp.',
      });
      return;
    }
    setSavingPwd(true);
    setPwdNotice(null);
    try {
      await api.changePassword(currentPwd, newPwd);
      setCurrentPwd('');
      setNewPwd('');
      setConfirmPwd('');
      onPasswordChanged();
    } catch (err) {
      setPwdNotice({
        kind: 'err',
        text:
          err instanceof ApiError ? err.message : 'Đổi mật khẩu thất bại.',
      });
    } finally {
      setSavingPwd(false);
    }
  };

  // Monthly cost aggregation grouped by currency
  const totalsByCurrency = new Map<string, number>();
  for (const n of nodes) {
    if (n.price && n.price > 0) {
      const cur = (n.currency || 'USD').toUpperCase();
      const monthly = monthlyEquivalent(n.price, n.billing_cycle || 'monthly');
      totalsByCurrency.set(cur, (totalsByCurrency.get(cur) ?? 0) + monthly);
    }
  }
  const billedNodes = nodes.filter(
    (n) => (n.price && n.price > 0) || (n.expires_at && n.expires_at > 0) || n.provider
  );

  const inputCls =
    'w-full px-3 py-1.5 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)] font-mono tabular-nums';

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4 py-6">
      <div className="w-full max-w-2xl max-h-[90vh] bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl overflow-hidden flex flex-col shadow-xl">
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3">
          <h2 className="text-sm font-semibold text-[var(--text-primary)]">
            Cài đặt hệ thống
          </h2>
          <button
            type="button"
            onClick={onClose}
            className="px-2.5 py-1 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-[var(--border-subtle)] rounded-lg cursor-pointer"
          >
            Đóng
          </button>
        </div>

        {/* Tabs */}
        <div className="px-5 pt-3 border-b border-[var(--border-subtle)] flex items-center gap-4 text-xs">
          {(
            [
              { id: 'alerts', label: 'Cảnh báo & Telegram' },
              { id: 'billing', label: 'Chi phí VPS' },
              { id: 'security', label: 'Bảo mật' },
            ] as { id: SettingsTab; label: string }[]
          ).map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setTab(t.id)}
              className={`pb-2.5 font-medium border-b-2 transition-colors cursor-pointer ${
                tab === t.id
                  ? 'border-[var(--accent)] text-[var(--accent)]'
                  : 'border-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {/* Content */}
        <div className="p-5 overflow-y-auto flex-1 space-y-5">
          {tab === 'alerts' && (
            <>
              <form onSubmit={handleSaveAlerts} className="space-y-4">
                <div className="flex items-center justify-between">
                  <label className="flex items-center gap-2 text-xs font-medium text-[var(--text-primary)] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={cfg.enabled}
                      onChange={(e) =>
                        setCfg({ ...cfg, enabled: e.target.checked })
                      }
                      className="rounded border-[var(--border-strong)]"
                    />
                    Bật bộ máy cảnh báo tự động
                  </label>
                  {loadingAlerts && (
                    <span className="text-[11px] text-[var(--text-muted)]">
                      Đang tải...
                    </span>
                  )}
                </div>

                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Ngưỡng CPU (%)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={100}
                      value={cfg.cpu_threshold}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          cpu_threshold: Number(e.target.value) || 0,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Ngưỡng RAM (%)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={100}
                      value={cfg.ram_threshold}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          ram_threshold: Number(e.target.value) || 0,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Ngưỡng Ổ đĩa (%)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={100}
                      value={cfg.disk_threshold}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          disk_threshold: Number(e.target.value) || 0,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Ngưỡng Swap (%)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={100}
                      value={cfg.swap_threshold}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          swap_threshold: Number(e.target.value) || 0,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Duy trì vượt ngưỡng (giây)
                    </label>
                    <input
                      type="number"
                      min={0}
                      value={cfg.sustain_sec}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          sustain_sec: Number(e.target.value) || 0,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Chờ lặp lại (phút)
                    </label>
                    <input
                      type="number"
                      min={1}
                      value={cfg.cooldown_min}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          cooldown_min: Number(e.target.value) || 1,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Báo gia hạn trước (ngày)
                    </label>
                    <input
                      type="number"
                      min={1}
                      value={cfg.renewal_warn_days}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          renewal_warn_days: Number(e.target.value) || 1,
                        })
                      }
                      className={inputCls}
                    />
                  </div>
                </div>

                <div className="border-t border-[var(--border-subtle)] pt-4 space-y-3">
                  <label className="flex items-center gap-2 text-xs font-medium text-[var(--text-primary)] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={cfg.telegram_enabled}
                      onChange={(e) =>
                        setCfg({
                          ...cfg,
                          telegram_enabled: e.target.checked,
                        })
                      }
                      className="rounded border-[var(--border-strong)]"
                    />
                    Gửi thông báo qua Telegram Bot
                  </label>

                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Telegram Bot Token
                      </label>
                      <input
                        type="password"
                        value={cfg.telegram_bot_token}
                        onChange={(e) =>
                          setCfg({
                            ...cfg,
                            telegram_bot_token: e.target.value,
                          })
                        }
                        placeholder="123456:ABC-DEF..."
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Telegram Chat ID
                      </label>
                      <input
                        type="text"
                        value={cfg.telegram_chat_id}
                        onChange={(e) =>
                          setCfg({
                            ...cfg,
                            telegram_chat_id: e.target.value,
                          })
                        }
                        placeholder="-1001234567890"
                        className={inputCls}
                      />
                    </div>
                  </div>
                </div>

                {alertNotice && (
                  <div
                    className={`px-3 py-2 text-xs rounded-lg border ${
                      alertNotice.kind === 'ok'
                        ? 'bg-[#10b981]/10 text-[#10b981] border-[#10b981]/30'
                        : 'bg-[#ef4444]/10 text-[#ef4444] border-[#ef4444]/30'
                    }`}
                  >
                    {alertNotice.text}
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-end gap-2">
                  <button
                    type="button"
                    onClick={handleTestTelegram}
                    disabled={testingTg}
                    className="px-3 py-1.5 text-xs font-medium text-[var(--text-primary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg cursor-pointer disabled:opacity-50"
                  >
                    {testingTg ? 'Đang gửi...' : 'Gửi thử Telegram'}
                  </button>
                  <button
                    type="submit"
                    disabled={savingAlerts}
                    className="px-3.5 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer disabled:opacity-50"
                  >
                    {savingAlerts ? 'Đang lưu...' : 'Lưu cấu hình'}
                  </button>
                </div>
              </form>

              {/* Recent Alert Events */}
              <div className="border-t border-[var(--border-subtle)] pt-4">
                <h3 className="text-xs font-semibold text-[var(--text-secondary)] mb-2.5">
                  Nhật ký cảnh báo gần đây
                </h3>
                {events.length === 0 ? (
                  <div className="text-xs text-[var(--text-muted)] py-3 text-center bg-[var(--bg-surface)] rounded-lg border border-[var(--border-subtle)]">
                    Chưa có sự kiện cảnh báo nào được ghi nhận.
                  </div>
                ) : (
                  <div className="border border-[var(--border-subtle)] rounded-lg divide-y divide-[var(--border-subtle)] max-h-52 overflow-y-auto">
                    {events.map((ev) => (
                      <div
                        key={ev.id}
                        className="px-3 py-2 text-xs flex items-center justify-between gap-3 bg-[var(--bg-surface)]"
                      >
                        <div className="min-w-0">
                          <span className="font-medium text-[var(--text-primary)] mr-2">
                            {ev.node_name || ev.node_id}
                          </span>
                          <span className="text-[var(--text-secondary)]">
                            {ev.message}
                          </span>
                        </div>
                        <div className="flex items-center gap-2 shrink-0">
                          <span
                            className={`px-1.5 py-0.5 text-[10px] rounded font-medium ${
                              ev.resolved
                                ? 'bg-[#10b981]/10 text-[#10b981]'
                                : 'bg-[#f59e0b]/10 text-[#f59e0b]'
                            }`}
                          >
                            {ev.resolved ? 'Đã ổn' : 'Cảnh báo'}
                          </span>
                          <span className="text-[11px] font-mono tabular-nums text-[var(--text-muted)]">
                            {formatDateTime(ev.created_at)}
                          </span>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </>
          )}

          {tab === 'billing' && (
            <div className="space-y-4">
              <div className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl p-4 flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="text-xs text-[var(--text-secondary)]">
                    Ước tính chi phí hàng tháng
                  </div>
                  <div className="text-[11px] text-[var(--text-muted)] mt-0.5">
                    Tổng hợp từ {billedNodes.length} máy chủ có thông tin thanh toán
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {totalsByCurrency.size === 0 ? (
                    <span className="text-sm font-mono tabular-nums font-semibold text-[var(--text-muted)]">
                      0 ₫ / tháng
                    </span>
                  ) : (
                    Array.from(totalsByCurrency.entries()).map(([cur, amt]) => (
                      <span
                        key={cur}
                        className="px-3 py-1 rounded-lg bg-[var(--bg-card)] border border-[var(--border-subtle)] text-sm font-mono tabular-nums font-semibold text-[var(--text-primary)]"
                      >
                        {formatPrice(amt, cur)} / tháng
                      </span>
                    ))
                  )}
                </div>
              </div>

              {billedNodes.length === 0 ? (
                <div className="text-xs text-[var(--text-muted)] py-6 text-center bg-[var(--bg-surface)] rounded-lg border border-[var(--border-subtle)]">
                  Chưa có máy chủ nào được nhập thông tin nhà cung cấp, giá tiền hoặc ngày hết hạn.
                </div>
              ) : (
                <div className="border border-[var(--border-subtle)] rounded-lg overflow-hidden">
                  <table className="w-full text-left border-collapse text-xs">
                    <thead>
                      <tr className="bg-[var(--bg-surface)] border-b border-[var(--border-subtle)] text-[11px] text-[var(--text-secondary)]">
                        <th className="py-2 px-3 font-medium">Máy chủ</th>
                        <th className="py-2 px-3 font-medium">Nhà cung cấp</th>
                        <th className="py-2 px-3 font-medium text-right">Chi phí</th>
                        <th className="py-2 px-3 font-medium text-right">Hết hạn</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border-subtle)]">
                      {billedNodes.map((n) => {
                        const ren = getRenewalStatus(n.expires_at);
                        return (
                          <tr key={n.id}>
                            <td className="py-2.5 px-3 font-medium text-[var(--text-primary)]">
                              {n.name}
                            </td>
                            <td className="py-2.5 px-3 text-[var(--text-secondary)]">
                              {n.provider || '--'}
                            </td>
                            <td className="py-2.5 px-3 text-right font-mono tabular-nums text-[var(--text-primary)]">
                              {n.price && n.price > 0
                                ? `${formatPrice(n.price, n.currency || 'USD')} / ${
                                    n.billing_cycle === 'yearly'
                                      ? 'năm'
                                      : n.billing_cycle === 'quarterly'
                                      ? 'quý'
                                      : 'tháng'
                                  }`
                                : '--'}
                            </td>
                            <td className="py-2.5 px-3 text-right font-mono tabular-nums">
                              {ren ? (
                                <span
                                  className={
                                    ren.expired
                                      ? 'text-[#ef4444] font-medium'
                                      : ren.urgent
                                      ? 'text-[#f59e0b] font-medium'
                                      : 'text-[var(--text-secondary)]'
                                  }
                                >
                                  {formatDateShort(n.expires_at)}
                                </span>
                              ) : (
                                <span className="text-[var(--text-muted)]">--</span>
                              )}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {tab === 'security' && (
            <form onSubmit={handleChangePassword} className="space-y-4 max-w-md">
              <div className="text-xs text-[var(--text-secondary)]">
                Đổi mật khẩu quản trị viên (tối thiểu 10 ký tự). Tất cả phiên đăng nhập hiện tại sẽ bị đăng xuất ngay sau khi đổi mật khẩu.
              </div>

              <div>
                <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1">
                  Mật khẩu hiện tại
                </label>
                <input
                  type="password"
                  required
                  autoComplete="current-password"
                  value={currentPwd}
                  onChange={(e) => setCurrentPwd(e.target.value)}
                  className={inputCls}
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1">
                  Mật khẩu mới
                </label>
                <input
                  type="password"
                  required
                  minLength={10}
                  autoComplete="new-password"
                  value={newPwd}
                  onChange={(e) => setNewPwd(e.target.value)}
                  placeholder="Ít nhất 10 ký tự"
                  className={inputCls}
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1">
                  Xác nhận mật khẩu mới
                </label>
                <input
                  type="password"
                  required
                  minLength={10}
                  autoComplete="new-password"
                  value={confirmPwd}
                  onChange={(e) => setConfirmPwd(e.target.value)}
                  className={inputCls}
                />
              </div>

              {pwdNotice && (
                <div
                  className={`px-3 py-2 text-xs rounded-lg border ${
                    pwdNotice.kind === 'ok'
                      ? 'bg-[#10b981]/10 text-[#10b981] border-[#10b981]/30'
                      : 'bg-[#ef4444]/10 text-[#ef4444] border-[#ef4444]/30'
                  }`}
                >
                  {pwdNotice.text}
                </div>
              )}

              <button
                type="submit"
                disabled={savingPwd || !currentPwd || !newPwd}
                className="px-4 py-2 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer disabled:opacity-50"
              >
                {savingPwd ? 'Đang cập nhật...' : 'Đổi mật khẩu Admin'}
              </button>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}
