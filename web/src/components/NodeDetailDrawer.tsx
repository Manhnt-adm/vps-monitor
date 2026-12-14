import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  Activity,
  ArrowDown,
  ArrowUpCircle,
  Box,
  Check,
  Copy,
  Cpu,
  HardDrive,
  Info,
  KeyRound,
  RefreshCw,
  Search,
  ServerCog,
  Settings2,
  Trash2,
  X,
} from 'lucide-react';
import {
  api,
  ApiError,
  type AccentColor,
  type AgentUpdateStatus,
  type MetricPoint,
  type NodeView,
  type RuntimeSnapshot,
  type TimeRange,
} from '../api/client';
import {
  ACCENT_PALETTE,
  buildInstallCommand,
  calcPercent,
  compareSemver,
  copyTextWithFallback,
  dateInputToUnix,
  formatBps,
  formatBytes,
  formatDateShort,
  formatPrice,
  formatRelativeTime,
  formatUptime,
  formatVersion,
  getAccentHex,
  getRenewalStatus,
  statusColor,
  unixToDateInput,
} from '../utils/format';
import { MetricChart } from './MetricChart';

export type DrawerTab = 'overview' | 'services' | 'processes' | 'agent';

interface NodeDetailDrawerProps {
  node: NodeView | null;
  masterVersion?: string;
  initialTab?: DrawerTab;
  onClose: () => void;
  onUpdated: (node: NodeView) => void;
  onDeleted: (id: string) => void;
}

const RANGES: TimeRange[] = ['1h', '24h', '7d'];
const ACCENT_KEYS = Object.keys(ACCENT_PALETTE) as AccentColor[];

function formatUpdateStateLabel(st?: AgentUpdateStatus | null): string | null {
  if (!st || st.state === 'idle') return null;
  switch (st.state) {
    case 'downloading':
      return 'Đang tải...';
    case 'verifying':
      return 'Đang xác thực...';
    case 'restarting':
      return 'Đang khởi động lại...';
    case 'failed':
      return st.error ? `Lỗi: ${st.error}` : 'Cập nhật thất bại';
    default:
      return st.state;
  }
}

export function NodeDetailDrawer({
  node,
  masterVersion,
  initialTab = 'overview',
  onClose,
  onUpdated,
  onDeleted,
}: NodeDetailDrawerProps) {
  const [tab, setTab] = useState<DrawerTab>(initialTab);
  const [range, setRange] = useState<TimeRange>('1h');
  const [points, setPoints] = useState<MetricPoint[]>([]);
  const [loadingMetrics, setLoadingMetrics] = useState(false);
  const [, setTick] = useState(0);

  // Runtime (services + processes)
  const [runtime, setRuntime] = useState<RuntimeSnapshot | null>(null);
  const [loadingRuntime, setLoadingRuntime] = useState(false);
  const [runtimeError, setRuntimeError] = useState<string | null>(null);
  const [svcSearch, setSvcSearch] = useState('');
  const [svcFilter, setSvcFilter] = useState<'all' | 'active' | 'failed'>('all');
  const [procSearch, setProcSearch] = useState('');
  const [procSort, setProcSort] = useState<'cpu' | 'ram'>('cpu');
  const [expandedPid, setExpandedPid] = useState<number | null>(null);

  // Agent update trigger
  const [triggeringUpdate, setTriggeringUpdate] = useState(false);

  // Config / Edit form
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

  // Reset tab when initialTab or node changes
  useEffect(() => {
    if (node) {
      setTab(initialTab);
    }
  }, [node?.id, initialTab]);

  // Body scroll lock + Esc close
  useEffect(() => {
    if (!node) return;
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);

    return () => {
      document.body.style.overflow = prevOverflow;
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [node?.id, onClose]);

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
    setRuntime(null);
    setRuntimeError(null);
    setSvcSearch('');
    setSvcFilter('all');
    setProcSearch('');
    setExpandedPid(null);
  }, [node?.id]);

  // Fetch historical charts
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

  // Fetch runtime snapshot when services/processes tab open + 15s auto-refresh
  const loadRuntime = useCallback(
    async (nodeId: string, silent = false) => {
      if (!silent) setLoadingRuntime(true);
      setRuntimeError(null);
      try {
        const snap = await api.fetchNodeRuntime(nodeId);
        setRuntime(snap);
      } catch (err) {
        setRuntimeError(
          err instanceof ApiError
            ? err.message
            : 'Chưa nhận được dữ liệu runtime từ agent.'
        );
      } finally {
        if (!silent) setLoadingRuntime(false);
      }
    },
    []
  );

  useEffect(() => {
    if (!node) return;
    if (tab !== 'services' && tab !== 'processes') return;
    void loadRuntime(node.id, false);
    if (!node.online) return;
    const id = window.setInterval(() => {
      void loadRuntime(node.id, true);
    }, 15000);
    return () => window.clearInterval(id);
  }, [node?.id, node?.online, tab, loadRuntime]);

  const filteredServices = useMemo(() => {
    const list = runtime?.services ?? [];
    const q = svcSearch.trim().toLowerCase();
    const filtered = list.filter((s) => {
      const isFailed = s.active_state === 'failed' || s.sub_state === 'failed';
      const isRunning = s.active_state === 'active';
      if (svcFilter === 'active' && !isRunning) return false;
      if (svcFilter === 'failed' && !isFailed) return false;
      if (
        q &&
        !s.name.toLowerCase().includes(q) &&
        !(s.description && s.description.toLowerCase().includes(q))
      ) {
        return false;
      }
      return true;
    });
    // Pin failed services at top
    return [...filtered].sort((a, b) => {
      const af = a.active_state === 'failed' ? 0 : 1;
      const bf = b.active_state === 'failed' ? 0 : 1;
      if (af !== bf) return af - bf;
      return a.name.localeCompare(b.name);
    });
  }, [runtime?.services, svcSearch, svcFilter]);

  const filteredContainers = useMemo(() => {
    const list = runtime?.containers ?? [];
    const q = svcSearch.trim().toLowerCase();
    return list.filter((c) => {
      const isRunning = c.state === 'running';
      const isFailed = c.state === 'exited' || c.state === 'dead';
      if (svcFilter === 'active' && !isRunning) return false;
      if (svcFilter === 'failed' && !isFailed) return false;
      if (
        q &&
        !c.name.toLowerCase().includes(q) &&
        !c.image.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [runtime?.containers, svcSearch, svcFilter]);

  const filteredProcesses = useMemo(() => {
    const list = runtime?.processes ?? [];
    const q = procSearch.trim().toLowerCase();
    const filtered = q
      ? list.filter(
          (p) =>
            p.name.toLowerCase().includes(q) ||
            String(p.pid).includes(q) ||
            (p.cmdline && p.cmdline.toLowerCase().includes(q))
        )
      : list;
    return [...filtered].sort((a, b) => {
      if (procSort === 'ram') {
        return b.mem_bytes - a.mem_bytes;
      }
      return b.cpu_percent - a.cpu_percent;
    });
  }, [runtime?.processes, procSearch, procSort]);

  if (!node) return null;

  const h = node.host;
  const m = node.metrics;
  const accentHex = getAccentHex(node.accent_color);
  const diskPct = m && h ? calcPercent(m.disk_used_bytes, h.disk_total_bytes) : 0;
  const renewal = getRenewalStatus(node.expires_at);

  const isOutdated = Boolean(
    node.online &&
      masterVersion &&
      h?.agent_version &&
      compareSemver(h.agent_version, masterVersion) < 0
  );
  const updateState = node.update_status;
  const isUpdatingNow =
    updateState?.state === 'downloading' ||
    updateState?.state === 'verifying' ||
    updateState?.state === 'restarting';
  const updateLabel = formatUpdateStateLabel(updateState);

  const handleTriggerUpdate = async () => {
    if (triggeringUpdate || isUpdatingNow) return;
    setTriggeringUpdate(true);
    setActionError(null);
    try {
      await api.triggerAgentUpdate(node.id);
    } catch (err) {
      setActionError(
        err instanceof ApiError ? err.message : 'Không thể gửi lệnh cập nhật agent.'
      );
    } finally {
      setTriggeringUpdate(false);
    }
  };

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
    const ok = await copyTextWithFallback(installCmd);
    if (ok) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    }
  };

  const inputCls =
    'w-full px-2.5 py-1.5 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] focus:outline-none focus:border-[var(--accent)]';

  const tabs: { key: DrawerTab; label: string; icon: typeof Activity }[] = [
    { key: 'overview', label: 'Tổng quan & Biểu đồ', icon: Activity },
    { key: 'services', label: 'Dịch vụ', icon: ServerCog },
    { key: 'processes', label: 'Tiến trình', icon: Cpu },
    { key: 'agent', label: 'Cấu hình & Agent', icon: Settings2 },
  ];

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end bg-black/50 backdrop-blur-[1px]"
      role="dialog"
      aria-modal="true"
      aria-labelledby="drawer-node-title"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="w-full max-w-3xl bg-[var(--bg-card)] border-l border-[var(--border-subtle)] h-full overflow-y-auto flex flex-col shadow-2xl animate-drawer-in">
        {/* Sticky Header */}
        <div className="sticky top-0 z-10 bg-[var(--bg-card)] border-b border-[var(--border-subtle)]">
          <div className="px-5 py-3 flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <span
                className="w-2.5 h-2.5 rounded-full shrink-0"
                style={{ backgroundColor: node.online ? accentHex : '#ef4444' }}
              />
              <h2
                id="drawer-node-title"
                className="text-sm font-semibold text-[var(--text-primary)] truncate"
              >
                {node.name}
              </h2>
              {node.region && (
                <span className="text-xs font-mono text-[var(--text-muted)] shrink-0">
                  {node.region}
                </span>
              )}
              {h?.agent_version && (
                <span className="px-1.5 py-0.5 text-[10px] font-mono tabular-nums rounded bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--text-secondary)] shrink-0">
                  {formatVersion(h.agent_version)}
                </span>
              )}
              {node.online && node.latency_ms && node.latency_ms > 0 ? (
                <span
                  className="px-2 py-0.5 text-[10px] font-mono tabular-nums rounded-full shrink-0"
                  style={{
                    color: 'var(--status-ok)',
                    backgroundColor: 'var(--status-ok-bg)',
                  }}
                >
                  {node.latency_ms} ms
                </span>
              ) : null}
            </div>

            <div className="flex items-center gap-2 shrink-0">
              {(isOutdated || isUpdatingNow) && (
                <button
                  type="button"
                  onClick={handleTriggerUpdate}
                  disabled={triggeringUpdate || isUpdatingNow}
                  className="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium rounded-lg border transition-colors cursor-pointer disabled:opacity-60"
                  style={{
                    color: 'var(--status-warn)',
                    backgroundColor: 'var(--status-warn-bg)',
                    borderColor: 'color-mix(in srgb, var(--status-warn) 30%, transparent)',
                  }}
                >
                  <ArrowUpCircle className={`w-3.5 h-3.5 ${isUpdatingNow ? 'animate-spin' : ''}`} />
                  <span>
                    {updateLabel ||
                      (masterVersion
                        ? `Cập nhật ${formatVersion(masterVersion)}`
                        : 'Cập nhật Agent')}
                  </span>
                </button>
              )}

              <button
                type="button"
                onClick={onClose}
                aria-label="Đóng bảng chi tiết"
                className="inline-flex items-center gap-1 px-2.5 py-1 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] border border-[var(--border-subtle)] rounded-lg hover:bg-[var(--bg-surface)] cursor-pointer"
              >
                <X className="w-3.5 h-3.5" />
                <span className="hidden sm:inline">Đóng</span>
              </button>
            </div>
          </div>

          {/* 4-Tab Bar */}
          <div className="px-5 flex items-center gap-1 overflow-x-auto border-t border-[var(--border-subtle)] bg-[var(--bg-surface)]/50">
            {tabs.map((t) => {
              const Icon = t.icon;
              const active = tab === t.key;
              return (
                <button
                  key={t.key}
                  type="button"
                  onClick={() => setTab(t.key)}
                  className={`inline-flex items-center gap-1.5 px-3 py-2.5 text-xs font-medium border-b-2 transition-colors whitespace-nowrap cursor-pointer ${
                    active
                      ? 'border-[var(--accent)] text-[var(--accent)]'
                      : 'border-transparent text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  <Icon className="w-3.5 h-3.5" />
                  <span>{t.label}</span>
                </button>
              );
            })}
          </div>
        </div>

        {/* Body */}
        <div className="p-5 space-y-5 flex-1">
          {actionError && (
            <div
              className="px-3 py-2 text-xs rounded-lg border"
              style={{
                color: 'var(--status-err)',
                backgroundColor: 'var(--status-err-bg)',
                borderColor: 'color-mix(in srgb, var(--status-err) 30%, transparent)',
              }}
            >
              {actionError}
            </div>
          )}

          {updateState?.state === 'failed' && updateState.error && (
            <div
              className="px-3 py-2 text-xs rounded-lg border"
              style={{
                color: 'var(--status-err)',
                backgroundColor: 'var(--status-err-bg)',
                borderColor: 'color-mix(in srgb, var(--status-err) 30%, transparent)',
              }}
            >
              Cập nhật Agent thất bại: {updateState.error}
            </div>
          )}

          {/* TAB 1: OVERVIEW & CHARTS */}
          {tab === 'overview' && (
            <>
              {/* Full Host Specifications */}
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
                    Uptime 24h
                  </div>
                  <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                    {node.uptime_24h_percent != null
                      ? `${node.uptime_24h_percent.toFixed(1)}%`
                      : '--'}
                  </div>
                </div>

                <div>
                  <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                    Ổ đĩa
                  </div>
                  <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                    {m && h
                      ? `${formatBytes(m.disk_used_bytes)} / ${formatBytes(h.disk_total_bytes)} (${Math.round(diskPct)}%)`
                      : '--'}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                    Disk I/O (Đọc/Ghi)
                  </div>
                  <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                    {m
                      ? `${formatBps(m.disk_read_bps)} / ${formatBps(m.disk_write_bps)}`
                      : '--'}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                    CPU IOWait
                  </div>
                  <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                    {m ? `${(m.cpu_iowait_percent ?? 0).toFixed(1)}%` : '--'}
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
                    {node.online && m
                      ? formatUptime(m.uptime_sec)
                      : formatRelativeTime(node.last_seen_at)}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                    Agent
                  </div>
                  <div className="font-mono tabular-nums text-[var(--text-primary)] mt-0.5">
                    {formatVersion(h?.agent_version)}
                  </div>
                </div>
              </div>

              {/* Billing summary */}
              {(node.provider ||
                (node.price && node.price > 0) ||
                (node.expires_at && node.expires_at > 0) ||
                node.notes) && (
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl p-3.5 items-center">
                  <div>
                    <div className="text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                      Nhà cung cấp
                    </div>
                    <div className="text-[var(--text-primary)] font-medium mt-0.5">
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
                  <div className="flex sm:justify-end">
                    {renewal && (
                      <span
                        className="px-2.5 py-0.5 text-[11px] font-mono tabular-nums rounded-full border"
                        style={
                          renewal.expired
                            ? {
                                color: 'var(--status-err)',
                                backgroundColor: 'var(--status-err-bg)',
                                borderColor: 'color-mix(in srgb, var(--status-err) 25%, transparent)',
                              }
                            : renewal.urgent
                            ? {
                                color: 'var(--status-warn)',
                                backgroundColor: 'var(--status-warn-bg)',
                                borderColor: 'color-mix(in srgb, var(--status-warn) 25%, transparent)',
                              }
                            : {
                                color: 'var(--text-secondary)',
                                backgroundColor: 'var(--bg-card)',
                                borderColor: 'var(--border-subtle)',
                              }
                        }
                      >
                        {renewal.label}
                      </span>
                    )}
                  </div>
                  {node.notes && (
                    <div className="col-span-2 sm:col-span-4 pt-2 border-t border-[var(--border-subtle)]">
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

              {/* Time Range & 2x2 Chart Grid */}
              <div>
                <div className="flex items-center justify-between mb-3">
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                    Biểu đồ lịch sử {loadingMetrics ? '· Đang tải...' : ''}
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

                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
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
            </>
          )}

          {/* TAB 2: SERVICES & CONTAINERS (READ-ONLY) */}
          {tab === 'services' && (
            <div className="space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="relative flex-1 min-w-[200px]">
                  <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="search"
                    value={svcSearch}
                    onChange={(e) => setSvcSearch(e.target.value)}
                    placeholder="Tìm tên systemd unit hoặc container..."
                    className="w-full pl-8 pr-3 py-1.5 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                  />
                </div>

                <div className="flex items-center gap-1.5">
                  {(
                    [
                      { key: 'all', label: 'Tất cả' },
                      { key: 'active', label: 'Đang chạy' },
                      { key: 'failed', label: 'Lỗi' },
                    ] as const
                  ).map((f) => (
                    <button
                      key={f.key}
                      type="button"
                      onClick={() => setSvcFilter(f.key)}
                      className={`px-2.5 py-1 text-xs rounded-lg border transition-colors cursor-pointer ${
                        svcFilter === f.key
                          ? 'bg-[var(--accent-soft)] text-[var(--accent)] border-[var(--accent)]/30 font-medium'
                          : 'bg-[var(--bg-surface)] text-[var(--text-secondary)] border-[var(--border-subtle)]'
                      }`}
                    >
                      {f.label}
                    </button>
                  ))}

                  <button
                    type="button"
                    onClick={() => void loadRuntime(node.id, false)}
                    disabled={loadingRuntime}
                    title="Làm mới danh sách dịch vụ"
                    className="p-1.5 text-xs text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg cursor-pointer disabled:opacity-50"
                  >
                    <RefreshCw
                      className={`w-3.5 h-3.5 ${loadingRuntime ? 'animate-spin' : ''}`}
                    />
                  </button>
                </div>
              </div>

              {runtimeError && (
                <div className="px-3 py-2.5 text-xs text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg flex items-center gap-2">
                  <Info className="w-4 h-4 shrink-0" />
                  <span>{runtimeError}</span>
                </div>
              )}

              {runtime && (
                <>
                  {/* Systemd Units */}
                  <div className="space-y-2">
                    <div className="flex items-center justify-between">
                      <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                        Systemd Units ({filteredServices.length})
                      </h3>
                      <span className="text-[11px] font-mono text-[var(--text-muted)]">
                        Cập nhật {formatRelativeTime(runtime.collected_at)}
                      </span>
                    </div>

                    {!runtime.capabilities.systemd ? (
                      <div className="px-3 py-3 text-xs text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg flex items-center gap-2">
                        <Info className="w-4 h-4 shrink-0" />
                        <span>
                          Máy chủ này không sử dụng systemd (ví dụ: Termux hoặc container).
                        </span>
                      </div>
                    ) : filteredServices.length === 0 ? (
                      <div className="px-3 py-4 text-xs text-center text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg">
                        Không có systemd unit nào khớp bộ lọc.
                      </div>
                    ) : (
                      <div className="border border-[var(--border-subtle)] rounded-xl overflow-hidden divide-y divide-[var(--border-subtle)]">
                        {filteredServices.map((s) => {
                          const isFailed =
                            s.active_state === 'failed' || s.sub_state === 'failed';
                          const isActive = s.active_state === 'active';
                          return (
                            <div
                              key={s.name}
                              className="px-3.5 py-2.5 flex items-center justify-between gap-3 bg-[var(--bg-card)] hover:bg-[var(--bg-surface)]/70"
                            >
                              <div className="min-w-0">
                                <div className="text-xs font-mono font-medium text-[var(--text-primary)] truncate">
                                  {s.name}
                                </div>
                                {s.description && (
                                  <div className="text-[11px] text-[var(--text-muted)] truncate mt-0.5">
                                    {s.description}
                                  </div>
                                )}
                              </div>
                              <span
                                className="shrink-0 px-2 py-0.5 text-[11px] font-mono rounded-full"
                                style={
                                  isFailed
                                    ? {
                                        color: 'var(--status-err)',
                                        backgroundColor: 'var(--status-err-bg)',
                                      }
                                    : isActive
                                    ? {
                                        color: 'var(--status-ok)',
                                        backgroundColor: 'var(--status-ok-bg)',
                                      }
                                    : {
                                        color: 'var(--text-muted)',
                                        backgroundColor: 'var(--bg-surface)',
                                      }
                                }
                              >
                                {s.active_state}
                                {s.sub_state ? ` (${s.sub_state})` : ''}
                              </span>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>

                  {/* Docker Containers */}
                  <div className="space-y-2 pt-2">
                    <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)] flex items-center gap-1.5">
                      <Box className="w-3.5 h-3.5" />
                      <span>Docker Containers ({filteredContainers.length})</span>
                    </h3>

                    {!runtime.capabilities.docker ? (
                      <div className="px-3 py-3 text-xs text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg flex items-center gap-2">
                        <Info className="w-4 h-4 shrink-0" />
                        <span>
                          Docker không khả dụng hoặc không có quyền truy cập socket trên máy chủ này.
                        </span>
                      </div>
                    ) : filteredContainers.length === 0 ? (
                      <div className="px-3 py-4 text-xs text-center text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg">
                        Không có container nào khớp bộ lọc.
                      </div>
                    ) : (
                      <div className="border border-[var(--border-subtle)] rounded-xl overflow-hidden divide-y divide-[var(--border-subtle)]">
                        {filteredContainers.map((c) => {
                          const running = c.state === 'running';
                          return (
                            <div
                              key={c.id}
                              className="px-3.5 py-2.5 flex items-center justify-between gap-3 bg-[var(--bg-card)]"
                            >
                              <div className="min-w-0">
                                <div className="flex items-center gap-2">
                                  <span className="text-xs font-mono font-medium text-[var(--text-primary)] truncate">
                                    {c.name}
                                  </span>
                                  <span className="text-[10px] font-mono text-[var(--text-muted)]">
                                    {c.id.slice(0, 12)}
                                  </span>
                                </div>
                                <div className="text-[11px] font-mono text-[var(--text-muted)] truncate mt-0.5">
                                  {c.image} · {c.status}
                                </div>
                              </div>
                              <span
                                className="shrink-0 px-2 py-0.5 text-[11px] font-mono rounded-full"
                                style={
                                  running
                                    ? {
                                        color: 'var(--status-ok)',
                                        backgroundColor: 'var(--status-ok-bg)',
                                      }
                                    : {
                                        color: 'var(--status-err)',
                                        backgroundColor: 'var(--status-err-bg)',
                                      }
                                }
                              >
                                {c.state}
                              </span>
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>
                </>
              )}
            </div>
          )}

          {/* TAB 3: PROCESSES (READ-ONLY) */}
          {tab === 'processes' && (
            <div className="space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="relative flex-1 min-w-[200px]">
                  <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    type="search"
                    value={procSearch}
                    onChange={(e) => setProcSearch(e.target.value)}
                    placeholder="Tìm theo tên tiến trình, PID hoặc lệnh..."
                    className="w-full pl-8 pr-3 py-1.5 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
                  />
                </div>

                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => setProcSort('cpu')}
                    className={`inline-flex items-center gap-1 px-2.5 py-1 text-xs rounded-lg border cursor-pointer ${
                      procSort === 'cpu'
                        ? 'bg-[var(--accent-soft)] text-[var(--accent)] border-[var(--accent)]/30 font-medium'
                        : 'bg-[var(--bg-surface)] text-[var(--text-secondary)] border-[var(--border-subtle)]'
                    }`}
                  >
                    <span>CPU%</span>
                    {procSort === 'cpu' && <ArrowDown className="w-3 h-3" />}
                  </button>
                  <button
                    type="button"
                    onClick={() => setProcSort('ram')}
                    className={`inline-flex items-center gap-1 px-2.5 py-1 text-xs rounded-lg border cursor-pointer ${
                      procSort === 'ram'
                        ? 'bg-[var(--accent-soft)] text-[var(--accent)] border-[var(--accent)]/30 font-medium'
                        : 'bg-[var(--bg-surface)] text-[var(--text-secondary)] border-[var(--border-subtle)]'
                    }`}
                  >
                    <span>RAM</span>
                    {procSort === 'ram' && <ArrowDown className="w-3 h-3" />}
                  </button>
                  <button
                    type="button"
                    onClick={() => void loadRuntime(node.id, false)}
                    disabled={loadingRuntime}
                    title="Làm mới danh sách tiến trình"
                    className="p-1.5 text-xs text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg cursor-pointer disabled:opacity-50"
                  >
                    <RefreshCw
                      className={`w-3.5 h-3.5 ${loadingRuntime ? 'animate-spin' : ''}`}
                    />
                  </button>
                </div>
              </div>

              {runtimeError && (
                <div className="px-3 py-2.5 text-xs text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg flex items-center gap-2">
                  <Info className="w-4 h-4 shrink-0" />
                  <span>{runtimeError}</span>
                </div>
              )}

              {runtime && !runtime.capabilities.processes && (
                <div className="px-3 py-3 text-xs text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg flex items-center gap-2">
                  <Info className="w-4 h-4 shrink-0" />
                  <span>Không thể đọc danh sách tiến trình (/proc) trên máy chủ này.</span>
                </div>
              )}

              {runtime && runtime.capabilities.processes && (
                <div className="border border-[var(--border-subtle)] rounded-xl overflow-hidden bg-[var(--bg-card)]">
                  <div className="overflow-x-auto">
                    <table className="w-full border-collapse text-left text-xs">
                      <thead>
                        <tr className="border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[10px] uppercase tracking-wider text-[var(--text-muted)]">
                          <th className="py-2 pl-3.5 pr-2 font-medium">PID</th>
                          <th className="py-2 px-2 font-medium">Tiến trình</th>
                          <th className="py-2 px-2 font-medium text-right">CPU%</th>
                          <th className="py-2 pl-2 pr-3.5 font-medium text-right">RAM</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-[var(--border-subtle)]">
                        {filteredProcesses.length === 0 ? (
                          <tr>
                            <td
                              colSpan={4}
                              className="py-6 text-center text-xs text-[var(--text-muted)]"
                            >
                              Không tìm thấy tiến trình phù hợp.
                            </td>
                          </tr>
                        ) : (
                          filteredProcesses.map((p) => {
                            const expanded = expandedPid === p.pid;
                            return (
                              <tr
                                key={p.pid}
                                onClick={() =>
                                  setExpandedPid(expanded ? null : p.pid)
                                }
                                title={p.cmdline || p.name}
                                className="hover:bg-[var(--bg-surface)]/70 cursor-pointer"
                              >
                                <td className="py-2 pl-3.5 pr-2 font-mono tabular-nums text-[var(--text-muted)] align-top">
                                  {p.pid}
                                </td>
                                <td className="py-2 px-2 align-top max-w-[260px]">
                                  <div className="flex items-center gap-1.5">
                                    <span className="font-mono font-medium text-[var(--text-primary)] truncate">
                                      {p.name}
                                    </span>
                                    <span className="text-[10px] font-mono text-[var(--text-muted)]">
                                      {p.state}
                                    </span>
                                  </div>
                                  {p.cmdline && (
                                    <div
                                      className={`text-[10px] font-mono text-[var(--text-muted)] mt-0.5 ${
                                        expanded ? 'break-all whitespace-pre-wrap' : 'truncate'
                                      }`}
                                    >
                                      {p.cmdline}
                                    </div>
                                  )}
                                </td>
                                <td className="py-2 px-2 text-right align-top whitespace-nowrap">
                                  <div className="inline-flex items-center justify-end gap-1.5">
                                    <div className="w-10 h-1.5 bg-[var(--track-bg)] rounded-full overflow-hidden hidden sm:block">
                                      <div
                                        className="h-full rounded-full"
                                        style={{
                                          width: `${Math.min(100, Math.max(2, p.cpu_percent))}%`,
                                          backgroundColor: statusColor(p.cpu_percent),
                                        }}
                                      />
                                    </div>
                                    <span className="font-mono tabular-nums text-[var(--text-primary)] w-11 text-right">
                                      {p.cpu_percent.toFixed(1)}%
                                    </span>
                                  </div>
                                </td>
                                <td className="py-2 pl-2 pr-3.5 text-right align-top whitespace-nowrap">
                                  <div className="inline-flex items-center justify-end gap-1.5">
                                    <div className="w-10 h-1.5 bg-[var(--track-bg)] rounded-full overflow-hidden hidden sm:block">
                                      <div
                                        className="h-full rounded-full"
                                        style={{
                                          width: `${Math.min(100, Math.max(2, p.mem_percent))}%`,
                                          backgroundColor: '#3b82f6',
                                        }}
                                      />
                                    </div>
                                    <span className="font-mono tabular-nums text-[var(--text-primary)]">
                                      {formatBytes(p.mem_bytes)}
                                    </span>
                                  </div>
                                </td>
                              </tr>
                            );
                          })
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* TAB 4: CONFIG & AGENT */}
          {tab === 'agent' && (
            <div className="space-y-5">
              {/* Agent Version & Update Card */}
              <div className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl p-4 flex flex-wrap items-center justify-between gap-3">
                <div className="space-y-1">
                  <div className="text-xs font-semibold text-[var(--text-primary)] flex items-center gap-1.5">
                    <HardDrive className="w-3.5 h-3.5 text-[var(--accent)]" />
                    <span>Phiên bản Agent</span>
                  </div>
                  <div className="text-xs font-mono tabular-nums text-[var(--text-secondary)]">
                    Hiện tại: <strong className="text-[var(--text-primary)]">{formatVersion(h?.agent_version)}</strong>
                    {masterVersion && (
                      <span className="text-[var(--text-muted)]">
                        {' '}· Master: {formatVersion(masterVersion)}
                      </span>
                    )}
                  </div>
                  {updateLabel && (
                    <div className="text-[11px] font-mono text-[var(--status-warn)]">
                      Trạng thái cập nhật: {updateLabel}
                    </div>
                  )}
                </div>

                {node.online && (
                  <button
                    type="button"
                    onClick={handleTriggerUpdate}
                    disabled={triggeringUpdate || isUpdatingNow}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer disabled:opacity-50"
                  >
                    <ArrowUpCircle className={`w-3.5 h-3.5 ${isUpdatingNow ? 'animate-spin' : ''}`} />
                    <span>
                      {isUpdatingNow
                        ? updateLabel
                        : isOutdated && masterVersion
                        ? `Cập nhật lên ${formatVersion(masterVersion)}`
                        : 'Kiểm tra / Cập nhật lại Agent'}
                    </span>
                  </button>
                )}
              </div>

              {/* Rotate Token & Install Command */}
              <div className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-xl p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-xs font-semibold text-[var(--text-primary)] flex items-center gap-1.5">
                      <KeyRound className="w-3.5 h-3.5 text-[var(--text-muted)]" />
                      <span>Cài đặt & Token Agent</span>
                    </h3>
                    <p className="text-[11px] text-[var(--text-muted)] mt-0.5">
                      Tạo token mới sẽ ngắt kết nối phiên agent hiện tại cho đến khi chạy lại lệnh cài đặt.
                    </p>
                  </div>
                  <button
                    type="button"
                    onClick={handleRotateToken}
                    className="px-3 py-1.5 text-xs font-medium rounded-lg border cursor-pointer"
                    style={{
                      color: 'var(--status-warn)',
                      backgroundColor: 'var(--status-warn-bg)',
                      borderColor: 'color-mix(in srgb, var(--status-warn) 30%, transparent)',
                    }}
                  >
                    Đổi Token Agent
                  </button>
                </div>

                {rotatedToken && (
                  <div className="bg-[var(--bg-card)] border border-[var(--border-strong)] rounded-lg p-3 space-y-2">
                    <div className="text-[11px] font-medium" style={{ color: 'var(--status-warn)' }}>
                      Lệnh cài đặt mới (Linux / sudo bash):
                    </div>
                    <pre className="text-[11px] font-mono text-[var(--text-primary)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg p-2.5 overflow-x-auto whitespace-pre-wrap break-all">
                      {installCmd}
                    </pre>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11px] text-[var(--text-muted)]">
                        Token chỉ hiển thị một lần.
                      </span>
                      <button
                        type="button"
                        onClick={copyCommand}
                        className="inline-flex items-center gap-1.5 px-3 py-1 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg cursor-pointer"
                      >
                        {copied ? (
                          <>
                            <Check className="w-3.5 h-3.5" />
                            <span>Đã sao chép</span>
                          </>
                        ) : (
                          <>
                            <Copy className="w-3.5 h-3.5" />
                            <span>Sao chép lệnh</span>
                          </>
                        )}
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {/* Edit Metadata & Billing */}
              <div className="border-t border-[var(--border-subtle)] pt-4">
                <div className="flex items-center justify-between mb-3">
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                    Thông tin & Thanh toán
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
                  <div className="text-xs text-[var(--text-secondary)]">
                    {node.provider || node.region || node.notes
                      ? `${node.provider || 'Chưa rõ nhà cung cấp'} · ${node.region || 'Chưa rõ khu vực'}${
                          node.notes ? ` · ${node.notes}` : ''
                        }`
                      : 'Chưa có thông tin bổ sung. Nhấn "Chỉnh sửa thông tin" để cập nhật.'}
                  </div>
                )}
              </div>

              {/* Danger Zone */}
              <div className="border-t border-[var(--border-subtle)] pt-4 flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h3 className="text-xs font-semibold" style={{ color: 'var(--status-err)' }}>
                    Vùng nguy hiểm
                  </h3>
                  <p className="text-[11px] text-[var(--text-muted)]">
                    Xóa máy chủ và toàn bộ lịch sử metrics khỏi hệ thống.
                  </p>
                </div>

                {!confirmDelete ? (
                  <button
                    type="button"
                    onClick={() => setConfirmDelete(true)}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border cursor-pointer"
                    style={{
                      color: 'var(--status-err)',
                      backgroundColor: 'var(--status-err-bg)',
                      borderColor: 'color-mix(in srgb, var(--status-err) 30%, transparent)',
                    }}
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    <span>Xóa máy chủ</span>
                  </button>
                ) : (
                  <div className="inline-flex items-center gap-2">
                    <button
                      type="button"
                      onClick={handleDelete}
                      className="px-3 py-1.5 text-xs font-medium text-white bg-[#dc2626] hover:bg-[#b91c1c] rounded-lg cursor-pointer"
                    >
                      Xác nhận xóa
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmDelete(false)}
                      className="px-2.5 py-1.5 text-xs text-[var(--text-secondary)] border border-[var(--border-subtle)] rounded-lg cursor-pointer"
                    >
                      Hủy
                    </button>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
