import type { AccentColor } from '../api/client';

export function formatBytes(bytes: number | undefined | null): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes) || bytes <= 0) {
    return '0 B';
  }
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx += 1;
  }
  const decimals = idx === 0 ? 0 : val >= 100 ? 0 : val >= 10 ? 1 : 1;
  return `${val.toFixed(decimals).replace('.', ',')} ${units[idx]}`;
}

export function formatBps(bps: number | undefined | null): string {
  if (bps === undefined || bps === null || !Number.isFinite(bps) || bps <= 0) {
    return '0 B/s';
  }
  return `${formatBytes(bps)}/s`;
}

export function formatUptime(seconds: number | undefined | null): string {
  if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds <= 0) {
    return '0p';
  }
  const total = Math.floor(seconds);
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const mins = Math.floor((total % 3600) / 60);

  if (days > 0) return `${days}n ${hours}g`;
  if (hours > 0) return `${hours}g ${mins}p`;
  return `${mins}p`;
}

export function formatRelativeTime(unixSec: number | undefined | null): string {
  if (!unixSec || unixSec <= 0) return 'chưa kết nối';
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - unixSec);
  if (diff < 5) return 'vừa xong';
  if (diff < 60) return `${diff} giây trước`;
  if (diff < 3600) return `${Math.floor(diff / 60)} phút trước`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} giờ trước`;
  return `${Math.floor(diff / 86400)} ngày trước`;
}

export function formatDateTime(unixSec: number | undefined | null): string {
  if (!unixSec || unixSec <= 0) return '--';
  const d = new Date(unixSec * 1000);
  return d.toLocaleString('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function formatDateShort(unixSec: number | undefined | null): string {
  if (!unixSec || unixSec <= 0) return '--';
  const d = new Date(unixSec * 1000);
  return d.toLocaleDateString('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
  });
}

export function unixToDateInput(unixSec: number | undefined | null): string {
  if (!unixSec || unixSec <= 0) return '';
  const d = new Date(unixSec * 1000);
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return `${yyyy}-${mm}-${dd}`;
}

export function dateInputToUnix(val: string): number {
  if (!val) return 0;
  const ms = Date.parse(`${val}T23:59:59`);
  if (!Number.isFinite(ms)) return 0;
  return Math.floor(ms / 1000);
}

export function getRenewalStatus(
  expiresAt: number | undefined | null
): { label: string; urgent: boolean; expired: boolean } | null {
  if (!expiresAt || expiresAt <= 0) return null;
  const diffSec = expiresAt - Math.floor(Date.now() / 1000);
  const days = Math.ceil(diffSec / 86400);
  if (days < 0) {
    return { label: `Quá hạn ${Math.abs(days)} ngày`, urgent: true, expired: true };
  }
  if (days === 0) {
    return { label: 'Hết hạn hôm nay', urgent: true, expired: false };
  }
  if (days <= 7) {
    return { label: `Gia hạn sau ${days} ngày`, urgent: true, expired: false };
  }
  return { label: `Gia hạn: ${formatDateShort(expiresAt)}`, urgent: false, expired: false };
}

export function formatPrice(price: number, currency: string): string {
  if (!Number.isFinite(price) || price <= 0) return '--';
  const cur = (currency || 'USD').toUpperCase();
  if (cur === 'VND') {
    return `${Math.round(price).toLocaleString('vi-VN')} ₫`;
  }
  if (cur === 'USD') {
    return `$${price.toFixed(2)}`;
  }
  if (cur === 'EUR') {
    return `€${price.toFixed(2)}`;
  }
  return `${price.toFixed(2)} ${cur}`;
}

export function monthlyEquivalent(price: number, cycle: string): number {
  if (!Number.isFinite(price) || price <= 0) return 0;
  switch ((cycle || 'monthly').toLowerCase()) {
    case 'yearly':
    case 'annual':
      return price / 12;
    case 'quarterly':
      return price / 3;
    default:
      return price;
  }
}

export function statusColor(percent: number): string {
  if (percent >= 90) return '#ef4444';
  if (percent >= 80) return '#f59e0b';
  return '#10b981';
}

export function calcPercent(used: number | undefined, total: number | undefined): number {
  if (!used || !total || total <= 0) return 0;
  return Math.min(100, Math.max(0, (used / total) * 100));
}

export function parseTags(tags: string | undefined | null): string[] {
  if (!tags) return [];
  return tags
    .split(',')
    .map((t) => t.trim())
    .filter(Boolean);
}

export function buildInstallCommand(origin: string, token: string): string {
  return `curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/install-agent.sh | bash -s -- --master ${origin} --token ${token}`;
}

export const ACCENT_PALETTE: Record<
  AccentColor,
  { label: string; hex: string; borderTop: string; dot: string }
> = {
  emerald: {
    label: 'Xanh ngọc',
    hex: '#10b981',
    borderTop: '#10b981',
    dot: '#10b981',
  },
  blue: {
    label: 'Xanh dương',
    hex: '#3b82f6',
    borderTop: '#3b82f6',
    dot: '#3b82f6',
  },
  amber: {
    label: 'Vàng hổ phách',
    hex: '#f59e0b',
    borderTop: '#f59e0b',
    dot: '#f59e0b',
  },
  purple: {
    label: 'Tím',
    hex: '#8b5cf6',
    borderTop: '#8b5cf6',
    dot: '#8b5cf6',
  },
  rose: {
    label: 'Đỏ hồng',
    hex: '#f43f5e',
    borderTop: '#f43f5e',
    dot: '#f43f5e',
  },
  slate: {
    label: 'Xám trung tính',
    hex: '#64748b',
    borderTop: '#64748b',
    dot: '#64748b',
  },
};

export function getAccentHex(color?: string): string {
  if (color && color in ACCENT_PALETTE) {
    return ACCENT_PALETTE[color as AccentColor].hex;
  }
  return ACCENT_PALETTE.blue.hex;
}
