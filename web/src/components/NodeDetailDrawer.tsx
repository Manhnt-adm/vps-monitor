import { useEffect, useState, type FormEvent } from 'react';
import {
  api,
  ApiError,
  type AccentColor,
  type MetricPoint,
  type NodeView,
  type TimeRange,
} from '../api/client';
import {
  ACCENT_PALETTE,
  buildInstallCommand,
  dateInputToUnix,
  formatBytes,
  formatDateShort,
  formatPrice,
  formatRelativeTime,
  formatUptime,
  getAccentHex,
  unixToDateInput,
} from '../utils/format';
import { MetricChart } from './MetricChart';

interface NodeDetailDrawerProps {
  node: NodeView | null;
  onClose: () => void;
  onUpdated: (node: NodeView) => void;
  onDeleted: (id: string) => void;
}

const RANGES: TimeRange[] = ['1h', '24h', '7d'];
const ACCENT_KEYS = Object.keys(ACCENT_PALETTE) as AccentColor[];

export function NodeDetailDrawer({
  node,
  onClose,
  onUpdated,
  onDeleted,
}: NodeDetailDrawerProps) {
  const [range, setRange] = useState<TimeRange>('1h');
  const [points, setPoints] = useState<MetricPoint[]>([]);
  const [loadingMetrics, setLoadingMetrics] = useState(false);
  const [, setTick] = useState(0);

  const [editing, setEditing] = useState(false);
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [tags, setTags] = useState('');
  const [accentColor, setAccentColor] = useState<AccentColor>('blue');
  const [provider, setProvider] = useState('');
  const [price, setPrice] = useState('');
  const [currency, setCurrency] = useState('USD');
  const [billingCycle, setBillingCycle] = useState('monthly');
  const [expiresDate, setExpiresDate] = useState('');
  const [notes, setNotes] = useState('');
  const [saving, setSaving] = useState(false);

  const [rotatedToken, setRotatedToken] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  useEffect(() => {
    if (!node) return;
    const id = window.setInterval(() => {
      setTick((t) => (t + 1) % 1000000);
    }, 1000);
    return () => window.clearInterval(id);
  }, [node?.id]);

  useEffect(() => {
    if (!node) return;
    setEditing(false);
    setName(node.name);
    setRegion(node.region);
    setTags(node.tags);
    setAccentColor(
      node.accent_color && node.accent_color in ACCENT_PALETTE
        ? (node.accent_color as AccentColor)
        : 'blue'
    );
    setProvider(node.provider || '');
    setPrice(node.price && node.price > 0 ? String(node.price) : '');
    setCurrency(node.currency || 'USD');
    setBillingCycle(node.billing_cycle || 'monthly');
    setExpiresDate(unixToDateInput(node.expires_at));
    setNotes(node.notes || '');
    setRotatedToken(null);
    setCopied(false);
    setConfirmDelete(false);
    setActionError(null);
  }, [node?.id]);

  useEffect(() => {
    if (!node) return;
    let cancelled = false;
    setLoadingMetrics(true);
    api
      .getMetrics(node.id, range)
      .then((data) => {
        if (!cancelled) setPoints(data);
      })
      .catch(() => {
        if (!cancelled) setPoints([]);
      })
      .finally(() => {
        if (!cancelled) setLoadingMetrics(false);
      });
    return () => {
      cancelled = true;
    };
  }, [node?.id, range]);

  if (!node) return null;

  const h = node.host;
  const m = node.metrics;
  const accentHex = getAccentHex(node.accent_color);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || saving) return;
    setSaving(true);
    setActionError(null);
    try {
      const parsedPrice = price.trim() ? Number(price) : 0;
      const updated = await api.updateNode(node.id, {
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
      onUpdated(updated);
      setEditing(false);
    } catch (err) {
      setActionError(
        err instanceof ApiError ? err.message : 'Không thể cập nhật máy chủ.'
      );
    } finally {
      setSaving(false);
    }
  };

  const handleRotateToken = async () => {
    setActionError(null);
    try {
      const res = await api.rotateToken(node.id);
      setRotatedToken(res.agent_token);
      setCopied(false);
    } catch (err) {
      setActionError(
        err instanceof ApiError ? err.message : 'Không thể đổi token agent.'
      );
    }
  };

  const handleDelete = async () => {
    setActionError(null);
    try {
      await api.deleteNode(node.id);
      onDeleted(node.id);
    } catch (err) {
      setActionError(
        err instanceof ApiError ? err.message : 'Không thể xóa máy chủ.'
      );
    }
  };

  const installCmd = rotatedToken
    ? buildInstallCommand(window.location.origin, rotatedToken)
    : '';

  const copyCommand = async () => {
    if (!installCmd) return;
    try {
      await navigator.clipboard.writeText(installCmd);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };

  const inputCls =
    'w-full px-2.5 py-1.5 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]';

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/50">
      <div className="w-full max-w-2xl bg-[var(--bg-card)] border-l border-[var(--border-subtle)] h-full overflow-y-auto flex flex-col shadow-2xl">
        {/* Sticky Header */}
        <div className="sticky top-0 z-10 bg-[var(--bg-card)] border-b border-[var(--border-subtle)] px-5 py-3.5 flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 min-w-0">
            <span
              className="w-2.5 h-2.5 rounded-full shrink-0"
              style={{ backgroundColor: node.online ? accentHex : '#ef4444' }}
            />
            <h2 className="text-sm font-semibold text-[var(--text-primary)] truncate">
              {node.name}
            </h2>
            {node.region && (
              <span className="text-xs font-mono text-[var(--text-secondary)]">
                {node.region}
              </span>
            )}
            {node.online && node.latency_ms && node.latency_ms > 0 ? (
              <span className="px-2 py-0.5 text-[10px] font-mono tabular-nums rounded-full bg-[#10b981]/10 text-[#10b981] border border-[#10b981]/25">
                {node.latency_ms} ms
              </span>
            ) : null}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="px-2.5 py-1 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-[var(--border-subtle)] rounded-lg cursor-pointer"
          >
            Đóng
          </button>
        </div>

        <div className="p-5 space-y-5 flex-1">
          {actionError && (
            <div className="px-3 py-2 text-xs text-[#ef4444] bg-[#ef4444]/10 border border-[#ef4444]/30 rounded-lg">
              {actionError}
            </div>
          )}

          {/* Host Specifications */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl p-3.5">
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Hostname
              </div>
              <div className="font-mono text-[var(--text-primary)] truncate mt-0.5">
                {h?.hostname || '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Hệ điều hành
              </div>
              <div className="font-mono text-[var(--text-primary)] mt-0.5">
                {h?.os ? `${h.os}/${h.arch}` : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                CPU / RAM
              </div>
              <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                {h?.cpu_cores ? `${h.cpu_cores} nhân` : '--'} /{' '}
                {h?.mem_total_bytes ? formatBytes(h.mem_total_bytes) : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Trạng thái / Agent
              </div>
              <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                {node.online ? 'Đang chạy' : formatRelativeTime(node.last_seen_at)}{' '}
                {h?.agent_version ? `v${h.agent_version}` : ''}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Swap
              </div>
              <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                {m && h
                  ? `${formatBytes(m.swap_used_bytes)} / ${formatBytes(h.swap_total_bytes)}`
                  : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Tải (1/5/15p)
              </div>
              <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                {m
                  ? `${m.load_1.toFixed(2)} ${m.load_5.toFixed(2)} ${m.load_15.toFixed(2)}`
                  : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Tổng lưu lượng
              </div>
              <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                {m
                  ? `${formatBytes(m.net_rx_total)} / ${formatBytes(m.net_tx_total)}`
                  : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                Đã chạy
              </div>
              <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                {m ? formatUptime(m.uptime_sec) : '--'}
              </div>
            </div>
          </div>

          {/* Billing summary if present */}
          {(node.provider || (node.price && node.price > 0) || (node.expires_at && node.expires_at > 0) || node.notes) && (
            <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl p-3.5">
              <div>
                <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                  Nhà cung cấp
                </div>
                <div className="text-[var(--text-primary)] mt-0.5">
                  {node.provider || '--'}
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                  Chi phí
                </div>
                <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                  {node.price && node.price > 0
                    ? formatPrice(node.price, node.currency || 'USD')
                    : '--'}
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                  Hết hạn
                </div>
                <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                  {node.expires_at && node.expires_at > 0
                    ? formatDateShort(node.expires_at)
                    : '--'}
                </div>
              </div>
              {node.notes && (
                <div className="col-span-2 sm:col-span-3">
                  <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                    Ghi chú
                  </div>
                  <div className="text-[var(--text-secondary)] mt-0.5">
                    {node.notes}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* Time Range & Charts */}
          <div>
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                Biểu đồ lịch sử {loadingMetrics ? '(Đang tải...)' : ''}
              </h3>
              <div className="inline-flex border border-[var(--border-subtle)] rounded-lg bg-[var(--bg-surface)] p-0.5">
                {RANGES.map((r) => (
                  <button
                    key={r}
                    type="button"
                    onClick={() => setRange(r)}
                    className={`px-2.5 py-1 text-[11px] font-mono rounded-md transition-colors cursor-pointer ${
                      range === r
                        ? 'bg-[var(--accent)] text-white'
                        : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    {r}
                  </button>
                ))}
              </div>
            </div>

            <div className="space-y-3">
              <MetricChart
                title="Mức sử dụng CPU"
                kind="cpu"
                points={points}
                range={range}
              />
              <MetricChart
                title="Mức sử dụng RAM"
                kind="ram"
                points={points}
                range={range}
                memTotalBytes={h?.mem_total_bytes}
              />
              <MetricChart
                title="Băng thông mạng"
                kind="net"
                points={points}
                range={range}
              />
              <MetricChart
                title="Độ trễ kết nối (ms)"
                kind="latency"
                points={points}
                range={range}
              />
            </div>
          </div>

          {/* Metadata & Billing Edit */}
          <div className="border-t border-[var(--border-subtle)] pt-4">
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                Cấu hình máy chủ
              </h3>
              {!editing && (
                <button
                  type="button"
                  onClick={() => setEditing(true)}
                  className="text-xs font-medium text-[var(--accent)] hover:underline cursor-pointer"
                >
                  Chỉnh sửa thông tin
                </button>
              )}
            </div>

            {editing ? (
              <form onSubmit={handleSave} className="space-y-3">
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Tên máy chủ
                    </label>
                    <input
                      type="text"
                      maxLength={80}
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      required
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Khu vực
                    </label>
                    <input
                      type="text"
                      maxLength={40}
                      value={region}
                      onChange={(e) => setRegion(e.target.value)}
                      placeholder="vd: sg-1"
                      className={inputCls}
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Thẻ (tags)
                    </label>
                    <input
                      type="text"
                      maxLength={200}
                      value={tags}
                      onChange={(e) => setTags(e.target.value)}
                      placeholder="oracle,prod"
                      className={inputCls}
                    />
                  </div>
                </div>

                <div>
                  <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                    Màu thẻ
                  </label>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {ACCENT_KEYS.map((key) => {
                      const info = ACCENT_PALETTE[key];
                      return (
                        <button
                          key={key}
                          type="button"
                          onClick={() => setAccentColor(key)}
                          className={`inline-flex items-center gap-1.5 px-2 py-1 text-[11px] rounded-lg border cursor-pointer ${
                            accentColor === key
                              ? 'border-[var(--accent)] bg-[var(--accent-soft)] text-[var(--text-primary)] font-medium'
                              : 'border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)]'
                          }`}
                        >
                          <span
                            className="w-2 h-2 rounded-full"
                            style={{ backgroundColor: info.hex }}
                          />
                          {info.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Nhà cung cấp
                    </label>
                    <input
                      type="text"
                      maxLength={80}
                      value={provider}
                      onChange={(e) => setProvider(e.target.value)}
                      className={inputCls}
                    />
                  </div>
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

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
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
                  <div>
                    <label className="block text-[11px] text-[var(--text-secondary)] mb-1">
                      Ghi chú
                    </label>
                    <input
                      type="text"
                      maxLength={500}
                      value={notes}
                      onChange={(e) => setNotes(e.target.value)}
                      className={inputCls}
                    />
                  </div>
                </div>

                <div className="flex items-center gap-2 pt-1">
                  <button
                    type="submit"
                    disabled={saving}
                    className="px-3.5 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer"
                  >
                    {saving ? 'Đang lưu...' : 'Lưu thay đổi'}
                  </button>
                  <button
                    type="button"
                    onClick={() => setEditing(false)}
                    className="px-3.5 py-1.5 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-[var(--border-subtle)] rounded-lg cursor-pointer"
                  >
                    Hủy
                  </button>
                </div>
              </form>
            ) : (
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={handleRotateToken}
                  className="px-3 py-1.5 text-xs font-medium text-[#f59e0b] bg-[#f59e0b]/10 hover:bg-[#f59e0b]/20 border border-[#f59e0b]/30 rounded-lg cursor-pointer"
                >
                  Đổi Token Agent
                </button>

                {!confirmDelete ? (
                  <button
                    type="button"
                    onClick={() => setConfirmDelete(true)}
                    className="px-3 py-1.5 text-xs font-medium text-[#ef4444] bg-[#ef4444]/10 hover:bg-[#ef4444]/20 border border-[#ef4444]/30 rounded-lg cursor-pointer"
                  >
                    Xóa máy chủ
                  </button>
                ) : (
                  <div className="inline-flex items-center gap-2">
                    <span className="text-xs text-[#ef4444]">
                      Xóa máy & toàn bộ lịch sử?
                    </span>
                    <button
                      type="button"
                      onClick={handleDelete}
                      className="px-2.5 py-1 text-xs font-medium text-white bg-[#ef4444] rounded-lg cursor-pointer"
                    >
                      Xác nhận xóa
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmDelete(false)}
                      className="px-2.5 py-1 text-xs text-[var(--text-secondary)] border border-[var(--border-subtle)] rounded-lg cursor-pointer"
                    >
                      Hủy
                    </button>
                  </div>
                )}
              </div>
            )}

            {rotatedToken && (
              <div className="mt-4 bg-[var(--bg-surface)] border border-[#f59e0b]/40 rounded-xl p-3 space-y-2">
                <div className="text-xs font-medium text-[#f59e0b]">
                  Lệnh cài đặt mới (phiên agent cũ đã bị ngắt kết nối):
                </div>
                <pre className="text-[11px] font-mono text-[var(--text-primary)] bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-lg p-2.5 overflow-x-auto whitespace-pre-wrap break-all">
                  {installCmd}
                </pre>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px] text-[var(--text-muted)]">
                    Token này sẽ không hiển thị lại.
                  </span>
                  <button
                    type="button"
                    onClick={copyCommand}
                    className="px-2.5 py-1 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer"
                  >
                    {copied ? 'Đã sao chép' : 'Sao chép lệnh'}
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
