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
  const decimals = idx === 0 ? 0 : val >= 100 ? 0 : 1;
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

export function statusVarColor(percent: number): string {
  if (percent >= 90) return 'var(--status-err)';
  if (percent >= 80) return 'var(--status-warn)';
  return 'var(--status-ok)';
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

export function formatVersion(v: string | undefined | null): string {
  if (!v) return '--';
  const clean = v.trim().replace(/^v+/i, '');
  if (!clean) return '--';
  return `v${clean}`;
}

interface ParsedSemver {
  major: number;
  minor: number;
  patch: number;
  pre: string;
  valid: boolean;
}

function parseSemver(raw: string): ParsedSemver {
  let s = (raw || '').trim().replace(/^v+/i, '');
  const plusIdx = s.indexOf('+');
  if (plusIdx >= 0) s = s.slice(0, plusIdx);
  let pre = '';
  const dashIdx = s.indexOf('-');
  if (dashIdx >= 0) {
    pre = s.slice(dashIdx + 1);
    s = s.slice(0, dashIdx);
  }
  const parts = s.split('.');
  if (parts.length !== 3) {
    return { major: 0, minor: 0, patch: 0, pre: '', valid: false };
  }
  const major = Number(parts[0]);
  const minor = Number(parts[1]);
  const patch = Number(parts[2]);
  if (
    !Number.isInteger(major) ||
    !Number.isInteger(minor) ||
    !Number.isInteger(patch) ||
    major < 0 ||
    minor < 0 ||
    patch < 0 ||
    parts.some((p) => p === '' || !/^\d+$/.test(p))
  ) {
    return { major: 0, minor: 0, patch: 0, pre: '', valid: false };
  }
  return { major, minor, patch, pre, valid: true };
}

export function compareSemver(a: string, b: string): number {
  const pa = parseSemver(a);
  const pb = parseSemver(b);
  if (!pa.valid && !pb.valid) return a.localeCompare(b);
  if (!pa.valid) return -1;
  if (!pb.valid) return 1;

  if (pa.major !== pb.major) return pa.major < pb.major ? -1 : 1;
  if (pa.minor !== pb.minor) return pa.minor < pb.minor ? -1 : 1;
  if (pa.patch !== pb.patch) return pa.patch < pb.patch ? -1 : 1;

  if (pa.pre === pb.pre) return 0;
  if (!pa.pre) return 1;
  if (!pb.pre) return -1;

  const ap = pa.pre.split('.');
  const bp = pb.pre.split('.');
  const n = Math.min(ap.length, bp.length);
  for (let i = 0; i < n; i++) {
    const aNum = /^\d+$/.test(ap[i]);
    const bNum = /^\d+$/.test(bp[i]);
    if (aNum && bNum) {
      const ai = Number(ap[i]);
      const bi = Number(bp[i]);
      if (ai !== bi) return ai < bi ? -1 : 1;
    } else if (aNum && !bNum) {
      return -1;
    } else if (!aNum && bNum) {
      return 1;
    } else if (ap[i] !== bp[i]) {
      return ap[i] < bp[i] ? -1 : 1;
    }
  }
  if (ap.length !== bp.length) return ap.length < bp.length ? -1 : 1;
  return 0;
}

export async function copyTextWithFallback(text: string): Promise<boolean> {
  if (!text) return false;
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // fall through to textarea fallback
    }
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.top = '-9999px';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function buildInstallCommand(origin: string, token: string): string {
  return `curl -fsSL https://raw.githubusercontent.com/Manhnt-adm/vps-monitor/main/scripts/install-agent.sh | sudo bash -s -- --master ${origin} --token ${token}`;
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
