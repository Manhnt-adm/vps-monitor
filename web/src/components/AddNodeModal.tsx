import { useEffect, useState, type FormEvent } from 'react';
import { api, ApiError, type AccentColor, type NodeView } from '../api/client';
import {
  ACCENT_PALETTE,
  buildInstallCommand,
  copyTextWithFallback,
  dateInputToUnix,
} from '../utils/format';

interface AddNodeModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (node: NodeView) => void;
}

const ACCENT_KEYS = Object.keys(ACCENT_PALETTE) as AccentColor[];

export function AddNodeModal({ open, onClose, onCreated }: AddNodeModalProps) {
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [tags, setTags] = useState('');
  const [accentColor, setAccentColor] = useState<AccentColor>('emerald');

  const [showBilling, setShowBilling] = useState(false);
  const [provider, setProvider] = useState('');
  const [price, setPrice] = useState('');
  const [currency, setCurrency] = useState('USD');
  const [billingCycle, setBillingCycle] = useState('monthly');
  const [expiresDate, setExpiresDate] = useState('');
  const [notes, setNotes] = useState('');

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [issuedToken, setIssuedToken] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!open) {
      setName('');
      setRegion('');
      setTags('');
      setAccentColor('emerald');
      setShowBilling(false);
      setProvider('');
      setPrice('');
      setCurrency('USD');
      setBillingCycle('monthly');
      setExpiresDate('');
      setNotes('');
      setError(null);
      setIssuedToken(null);
      setCopied(false);
    }
  }, [open]);

  if (!open) return null;

  const resetAndClose = () => {
    setName('');
    setRegion('');
    setTags('');
    setAccentColor('emerald');
    setShowBilling(false);
    setProvider('');
    setPrice('');
    setCurrency('USD');
    setBillingCycle('monthly');
    setExpiresDate('');
    setNotes('');
    setError(null);
    setIssuedToken(null);
    setCopied(false);
    onClose();
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      const parsedPrice = price.trim() ? Number(price) : 0;
      const res = await api.createNode({
        name: name.trim(),
        region: region.trim(),
        tags: tags.trim(),
        accent_color: accentColor,
        provider: provider.trim(),
        price: Number.isFinite(parsedPrice) && parsedPrice > 0 ? parsedPrice : 0,
        currency: currency.trim() || 'USD',
        billing_cycle: billingCycle,
        expires_at: dateInputToUnix(expiresDate),
        notes: notes.trim(),
      });
      onCreated(res.node);
      setIssuedToken(res.agent_token);
    } catch (err) {
      setError(
        err instanceof ApiError ? err.message : 'Không thể tạo máy chủ mới.'
      );
    } finally {
      setSubmitting(false);
    }
  };

  const installCmd = issuedToken
    ? buildInstallCommand(window.location.origin, issuedToken)
    : '';

  const copyCommand = async () => {
    if (!installCmd) return;
    const ok = await copyTextWithFallback(installCmd);
    if (ok) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    }
  };

  const inputCls =
    'w-full px-3 py-2 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]';

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 px-4 py-6"
      onClick={(e) => {
        if (e.target === e.currentTarget) resetAndClose();
      }}
    >
      <div className="w-full max-w-lg max-h-[90vh] overflow-y-auto bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl shadow-xl">
        <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between">
          <h2 className="text-sm font-semibold text-[var(--text-primary)]">
            {issuedToken
              ? 'Đã tạo máy chủ — Cài đặt Agent'
              : 'Thêm máy chủ mới'}
          </h2>
          <button
            type="button"
            onClick={resetAndClose}
            className="text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            Đóng
          </button>
        </div>

        {issuedToken ? (
          <div className="p-5 space-y-4">
            <div className="px-3 py-2 text-xs text-[#f59e0b] bg-[#f59e0b]/10 border border-[#f59e0b]/30 rounded-lg">
              Hãy lưu lại câu lệnh này ngay. Token của agent chỉ hiển thị một lần duy nhất và không thể xem lại.
            </div>

            <div>
              <div className="text-[11px] uppercase tracking-wider text-[var(--text-muted)] mb-1.5">
                Chạy trên VPS Linux hoặc Termux đích
              </div>
              <pre className="text-xs font-mono text-[var(--text-primary)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg p-3 overflow-x-auto whitespace-pre-wrap break-all">
                {installCmd}
              </pre>
            </div>

            <div className="flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={copyCommand}
                className="px-3.5 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer"
              >
                {copied ? 'Đã sao chép!' : 'Sao chép lệnh cài đặt'}
              </button>
              <button
                type="button"
                onClick={resetAndClose}
                className="px-3.5 py-1.5 text-xs text-[var(--text-secondary)] border border-[var(--border-subtle)] rounded-lg hover:bg-[var(--bg-surface-hover)] cursor-pointer"
              >
                Xong
              </button>
            </div>
          </div>
        ) : (
          <form onSubmit={handleSubmit} className="p-5 space-y-4">
            <div>
              <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1">
                Tên máy chủ *
              </label>
              <input
                type="text"
                autoFocus
                required
                maxLength={80}
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="vd: vps-oracle-2"
                className={inputCls}
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1">
                  Khu vực (Region)
                </label>
                <input
                  type="text"
                  maxLength={40}
                  value={region}
                  onChange={(e) => setRegion(e.target.value)}
                  placeholder="vd: sg-1, vn-hcm"
                  className={inputCls}
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1">
                  Thẻ (cách nhau bởi dấu phẩy)
                </label>
                <input
                  type="text"
                  maxLength={200}
                  value={tags}
                  onChange={(e) => setTags(e.target.value)}
                  placeholder="vd: oracle, 1c1g, prod"
                  className={inputCls}
                />
              </div>
            </div>

            {/* Accent Color Picker */}
            <div>
              <label className="block text-xs font-medium text-[var(--text-secondary)] mb-1.5">
                Màu nhận diện thẻ
              </label>
              <div className="flex flex-wrap items-center gap-2">
                {ACCENT_KEYS.map((key) => {
                  const info = ACCENT_PALETTE[key];
                  const active = accentColor === key;
                  return (
                    <button
                      key={key}
                      type="button"
                      onClick={() => setAccentColor(key)}
                      title={info.label}
                      className={`inline-flex items-center gap-1.5 px-2.5 py-1 text-[11px] rounded-lg border transition-colors cursor-pointer ${
                        active
                          ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--text-primary)] font-medium'
                          : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:border-[var(--border-strong)]'
                      }`}
                    >
                      <span
                        className="w-2.5 h-2.5 rounded-full"
                        style={{ backgroundColor: info.hex }}
                      />
                      {info.label}
                    </button>
                  );
                })}
              </div>
            </div>

            {/* Optional Billing Fields */}
            <div className="border-t border-[var(--border-subtle)] pt-3">
              <button
                type="button"
                onClick={() => setShowBilling((v) => !v)}
                className="text-xs font-medium text-[var(--accent)] hover:underline cursor-pointer"
              >
                {showBilling
                  ? '▾ Ẩn thông tin chi phí & gia hạn'
                  : '▸ Thêm thông tin chi phí & ngày gia hạn (tùy chọn)'}
              </button>

              {showBilling && (
                <div className="mt-3 space-y-3">
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Nhà cung cấp
                      </label>
                      <input
                        type="text"
                        maxLength={80}
                        value={provider}
                        onChange={(e) => setProvider(e.target.value)}
                        placeholder="vd: Vultr, Oracle, Vietnix"
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Ngày hết hạn
                      </label>
                      <input
                        type="date"
                        value={expiresDate}
                        onChange={(e) => setExpiresDate(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-3 gap-2">
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Chi phí
                      </label>
                      <input
                        type="number"
                        min={0}
                        step="any"
                        value={price}
                        onChange={(e) => setPrice(e.target.value)}
                        placeholder="0"
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Tiền tệ
                      </label>
                      <select
                        value={currency}
                        onChange={(e) => setCurrency(e.target.value)}
                        className={inputCls}
                      >
                        <option value="USD">USD</option>
                        <option value="VND">VND</option>
                        <option value="EUR">EUR</option>
                      </select>
                    </div>
                    <div>
                      <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                        Chu kỳ
                      </label>
                      <select
                        value={billingCycle}
                        onChange={(e) => setBillingCycle(e.target.value)}
                        className={inputCls}
                      >
                        <option value="monthly">Hàng tháng</option>
                        <option value="quarterly">Hàng quý</option>
                        <option value="yearly">Hàng năm</option>
                      </select>
                    </div>
                  </div>

                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Ghi chú
                    </label>
                    <input
                      type="text"
                      maxLength={500}
                      value={notes}
                      onChange={(e) => setNotes(e.target.value)}
                      placeholder="Ghi chú IP, mục đích sử dụng..."
                      className={inputCls}
                    />
                  </div>
                </div>
              )}
            </div>

            {error && (
              <div className="px-3 py-2 text-xs text-[#ef4444] bg-[#ef4444]/10 border border-[#ef4444]/30 rounded-lg">
                {error}
              </div>
            )}

            <div className="flex items-center justify-end gap-2 pt-1">
              <button
                type="button"
                onClick={resetAndClose}
                className="px-3.5 py-1.5 text-xs text-[var(--text-secondary)] border border-[var(--border-subtle)] rounded-lg hover:bg-[var(--bg-surface-hover)] cursor-pointer"
              >
                Hủy
              </button>
              <button
                type="submit"
                disabled={submitting || !name.trim()}
                className="px-3.5 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] disabled:opacity-50 rounded-lg cursor-pointer"
              >
                {submitting ? 'Đang tạo...' : 'Tạo máy chủ'}
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
