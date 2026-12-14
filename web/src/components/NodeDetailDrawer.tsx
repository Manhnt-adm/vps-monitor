import { useEffect, useState, type FormEvent } from 'react';
import {
  api,
  ApiError,
  type MetricPoint,
  type NodeView,
  type TimeRange,
} from '../api/client';
import {
  buildInstallCommand,
  formatBytes,
  formatRelativeTime,
  formatUptime,
} from '../utils/format';
import { MetricChart } from './MetricChart';

interface NodeDetailDrawerProps {
  node: NodeView | null;
  onClose: () => void;
  onUpdated: (node: NodeView) => void;
  onDeleted: (id: string) => void;
}

const RANGES: TimeRange[] = ['1h', '24h', '7d'];

export function NodeDetailDrawer({
  node,
  onClose,
  onUpdated,
  onDeleted,
}: NodeDetailDrawerProps) {
  const [range, setRange] = useState<TimeRange>('1h');
  const [points, setPoints] = useState<MetricPoint[]>([]);
  const [loadingMetrics, setLoadingMetrics] = useState(false);

  const [editing, setEditing] = useState(false);
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [tags, setTags] = useState('');
  const [saving, setSaving] = useState(false);

  const [rotatedToken, setRotatedToken] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  useEffect(() => {
    if (!node) return;
    setEditing(false);
    setName(node.name);
    setRegion(node.region);
    setTags(node.tags);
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

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || saving) return;
    setSaving(true);
    setActionError(null);
    try {
      const updated = await api.updateNode(node.id, {
        name: name.trim(),
        region: region.trim(),
        tags: tags.trim(),
      });
      onUpdated(updated);
      setEditing(false);
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : 'Failed to update node.');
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
      setActionError(err instanceof ApiError ? err.message : 'Failed to rotate token.');
    }
  };

  const handleDelete = async () => {
    setActionError(null);
    try {
      await api.deleteNode(node.id);
      onDeleted(node.id);
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : 'Failed to delete node.');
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

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/60">
      <div className="w-full max-w-2xl bg-[#121417] border-l border-white/[0.08] h-full overflow-y-auto flex flex-col">
        <div className="sticky top-0 z-10 bg-[#121417] border-b border-white/[0.08] px-5 py-3.5 flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 min-w-0">
            <span
              className="w-2 h-2 rounded-full shrink-0"
              style={{ backgroundColor: node.online ? '#10b981' : '#ef4444' }}
            />
            <h2 className="text-sm font-semibold text-[#f3f4f6] truncate">
              {node.name}
            </h2>
            {node.region && (
              <span className="text-xs font-mono text-[#9ca3af]">{node.region}</span>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="px-2.5 py-1 text-xs text-[#9ca3af] hover:text-white border border-white/[0.08] rounded cursor-pointer"
          >
            Close
          </button>
        </div>

        <div className="p-5 space-y-5 flex-1">
          {actionError && (
            <div className="px-3 py-2 text-xs text-[#ef4444] bg-[#ef4444]/10 border border-[#ef4444]/30 rounded">
              {actionError}
            </div>
          )}

          {/* Host Specifications */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs bg-[#08090a] border border-white/[0.08] rounded p-3">
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Hostname
              </div>
              <div className="font-mono text-[#e5e7eb] truncate mt-0.5">
                {h?.hostname || '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Platform
              </div>
              <div className="font-mono text-[#e5e7eb] mt-0.5">
                {h?.os ? `${h.os}/${h.arch}` : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                CPU / RAM
              </div>
              <div className="font-mono tabular-nums text-[#e5e7eb] mt-0.5">
                {h?.cpu_cores ? `${h.cpu_cores}C` : '--'} /{' '}
                {h?.mem_total_bytes ? formatBytes(h.mem_total_bytes) : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Last Seen / Agent
              </div>
              <div className="font-mono tabular-nums text-[#e5e7eb] mt-0.5">
                {node.online ? 'online' : formatRelativeTime(node.last_seen_at)}{' '}
                {h?.agent_version ? `v${h.agent_version}` : ''}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Swap
              </div>
              <div className="font-mono tabular-nums text-[#e5e7eb] mt-0.5">
                {m && h
                  ? `${formatBytes(m.swap_used_bytes)} / ${formatBytes(h.swap_total_bytes)}`
                  : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Load (1/5/15)
              </div>
              <div className="font-mono tabular-nums text-[#e5e7eb] mt-0.5">
                {m
                  ? `${m.load_1.toFixed(2)} ${m.load_5.toFixed(2)} ${m.load_15.toFixed(2)}`
                  : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Total Traffic
              </div>
              <div className="font-mono tabular-nums text-[#e5e7eb] mt-0.5">
                {m
                  ? `${formatBytes(m.net_rx_total)} / ${formatBytes(m.net_tx_total)}`
                  : '--'}
              </div>
            </div>
            <div>
              <div className="text-[10px] uppercase tracking-wider text-[#6b7280]">
                Uptime
              </div>
              <div className="font-mono tabular-nums text-[#e5e7eb] mt-0.5">
                {m ? formatUptime(m.uptime_sec) : '--'}
              </div>
            </div>
          </div>

          {/* Time Range & Charts */}
          <div>
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[#9ca3af]">
                Historical Metrics {loadingMetrics ? '(Loading...)' : ''}
              </h3>
              <div className="inline-flex border border-white/[0.08] rounded bg-[#08090a] p-0.5">
                {RANGES.map((r) => (
                  <button
                    key={r}
                    type="button"
                    onClick={() => setRange(r)}
                    className={`px-2.5 py-1 text-[11px] font-mono rounded-xs transition-colors cursor-pointer ${
                      range === r
                        ? 'bg-[#3b82f6] text-white'
                        : 'text-[#9ca3af] hover:text-white'
                    }`}
                  >
                    {r}
                  </button>
                ))}
              </div>
            </div>

            <div className="space-y-3">
              <MetricChart
                title="CPU Utilization"
                kind="cpu"
                points={points}
                range={range}
              />
              <MetricChart
                title="Memory Utilization"
                kind="ram"
                points={points}
                range={range}
                memTotalBytes={h?.mem_total_bytes}
              />
              <MetricChart
                title="Network Throughput"
                kind="net"
                points={points}
                range={range}
              />
            </div>
          </div>

          {/* Metadata Edit */}
          <div className="border-t border-white/[0.08] pt-4">
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[#9ca3af]">
                Node Configuration
              </h3>
              {!editing && (
                <button
                  type="button"
                  onClick={() => setEditing(true)}
                  className="text-xs text-[#3b82f6] hover:underline cursor-pointer"
                >
                  Edit metadata
                </button>
              )}
            </div>

            {editing ? (
              <form onSubmit={handleSave} className="space-y-3">
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div>
                    <label className="block text-[11px] text-[#9ca3af] mb-1">
                      Name
                    </label>
                    <input
                      type="text"
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      required
                      className="w-full px-2.5 py-1.5 text-xs bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] focus:outline-none focus:border-[#3b82f6]"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[#9ca3af] mb-1">
                      Region
                    </label>
                    <input
                      type="text"
                      value={region}
                      onChange={(e) => setRegion(e.target.value)}
                      placeholder="e.g. sg-1"
                      className="w-full px-2.5 py-1.5 text-xs bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] focus:outline-none focus:border-[#3b82f6]"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-[#9ca3af] mb-1">
                      Tags (comma-separated)
                    </label>
                    <input
                      type="text"
                      value={tags}
                      onChange={(e) => setTags(e.target.value)}
                      placeholder="oracle,prod"
                      className="w-full px-2.5 py-1.5 text-xs bg-[#08090a] border border-white/[0.08] rounded text-[#f3f4f6] focus:outline-none focus:border-[#3b82f6]"
                    />
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="submit"
                    disabled={saving}
                    className="px-3 py-1.5 text-xs font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] rounded cursor-pointer"
                  >
                    {saving ? 'Saving...' : 'Save'}
                  </button>
                  <button
                    type="button"
                    onClick={() => setEditing(false)}
                    className="px-3 py-1.5 text-xs text-[#9ca3af] hover:text-white border border-white/[0.08] rounded cursor-pointer"
                  >
                    Cancel
                  </button>
                </div>
              </form>
            ) : (
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={handleRotateToken}
                  className="px-3 py-1.5 text-xs font-medium text-[#f59e0b] bg-[#f59e0b]/10 hover:bg-[#f59e0b]/20 border border-[#f59e0b]/30 rounded cursor-pointer"
                >
                  Rotate Agent Token
                </button>

                {!confirmDelete ? (
                  <button
                    type="button"
                    onClick={() => setConfirmDelete(true)}
                    className="px-3 py-1.5 text-xs font-medium text-[#ef4444] bg-[#ef4444]/10 hover:bg-[#ef4444]/20 border border-[#ef4444]/30 rounded cursor-pointer"
                  >
                    Delete Node
                  </button>
                ) : (
                  <div className="inline-flex items-center gap-2">
                    <span className="text-xs text-[#ef4444]">
                      Delete node & history?
                    </span>
                    <button
                      type="button"
                      onClick={handleDelete}
                      className="px-2.5 py-1 text-xs font-medium text-white bg-[#ef4444] rounded cursor-pointer"
                    >
                      Confirm Delete
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmDelete(false)}
                      className="px-2.5 py-1 text-xs text-[#9ca3af] border border-white/[0.08] rounded cursor-pointer"
                    >
                      Cancel
                    </button>
                  </div>
                )}
              </div>
            )}

            {rotatedToken && (
              <div className="mt-4 bg-[#08090a] border border-[#f59e0b]/40 rounded p-3 space-y-2">
                <div className="text-xs font-medium text-[#f59e0b]">
                  New one-time install command (previous agent session disconnected):
                </div>
                <pre className="text-[11px] font-mono text-[#e5e7eb] bg-[#121417] border border-white/[0.08] rounded p-2.5 overflow-x-auto whitespace-pre-wrap break-all">
                  {installCmd}
                </pre>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px] text-[#9ca3af]">
                    This token will not be shown again.
                  </span>
                  <button
                    type="button"
                    onClick={copyCommand}
                    className="px-2.5 py-1 text-xs font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] rounded cursor-pointer"
                  >
                    {copied ? 'Copied' : 'Copy command'}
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
