import { ArrowRight, ArrowUpCircle } from 'lucide-react';
import type { NodeView } from '../api/client';
import {
  calcPercent,
  compareSemver,
  formatBytes,
  formatRelativeTime,
  formatUptime,
  formatVersion,
  getAccentHex,
  getRenewalStatus,
  statusColor,
} from '../utils/format';
import type { GroupByMode } from './TopSummaryBar';

interface NodeCardGridProps {
  nodes: NodeView[];
  totalNodesCount: number;
  selectedId: string | null;
  masterVersion?: string;
  groupBy?: GroupByMode;
  onSelect: (node: NodeView, initialTab?: 'overview' | 'services' | 'processes' | 'agent') => void;
  onAddNode: () => void;
}

function ResourceBar({
  label,
  percent,
  pctText,
  capText,
  offline,
}: {
  label: string;
  percent: number;
  pctText: string;
  capText?: string;
  offline: boolean;
}) {
  const clamped = Math.min(100, Math.max(0, percent));
  const barColor = offline ? 'var(--text-muted)' : statusColor(clamped);

  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="font-medium text-[var(--text-secondary)]">{label}</span>
        <span className="font-mono tabular-nums text-right">
          {offline ? (
            <span className="text-[var(--text-muted)]">--</span>
          ) : (
            <>
              <span className="font-semibold text-[var(--text-primary)]">{pctText}</span>
              {capText && (
                <span className="text-[var(--text-muted)]"> · {capText}</span>
              )}
            </>
          )}
        </span>
      </div>
      <div className="w-full h-1.5 rounded-full bg-[var(--track-bg)] overflow-hidden">
        <div
          className="h-full rounded-full transition-all duration-300"
          style={{
            width: offline ? '0%' : `${clamped}%`,
            minWidth: offline ? '0px' : '6px',
            backgroundColor: barColor,
          }}
        />
      </div>
    </div>
  );
}

export function groupNodesList(
  nodes: NodeView[],
  groupBy: GroupByMode
): { key: string; label: string; nodes: NodeView[] }[] {
  if (groupBy === 'none') {
    return [{ key: 'all', label: '', nodes }];
  }

  const buckets = new Map<string, NodeView[]>();
  for (const n of nodes) {
    let key = '';
    if (groupBy === 'region') {
      key = n.region?.trim() || 'Chưa phân khu vực';
    } else if (groupBy === 'provider') {
      key = n.provider?.trim() || 'Chưa rõ nhà cung cấp';
    } else if (groupBy === 'status') {
      if (!n.online) key = 'Ngoại tuyến';
      else if (n.active_alerts && n.active_alerts.length > 0) key = 'Đang cảnh báo';
      else key = 'Đang chạy bình thường';
    }
    const list = buckets.get(key) ?? [];
    list.push(n);
    buckets.set(key, list);
  }

  return Array.from(buckets.entries()).map(([key, items]) => ({
    key,
    label: key,
    nodes: items,
  }));
}

export function NodeCardGrid({
  nodes,
  totalNodesCount,
  selectedId,
  masterVersion,
  groupBy = 'none',
  onSelect,
  onAddNode,
}: NodeCardGridProps) {
  if (totalNodesCount === 0) {
    return (
      <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl p-10 text-center shadow-[var(--shadow-card)]">
        <p className="text-sm font-semibold text-[var(--text-primary)] mb-1">
          Chưa có máy chủ nào được theo dõi
        </p>
        <p className="text-xs text-[var(--text-secondary)] mb-4">
          Thêm máy chủ Linux VPS hoặc Termux đầu tiên để nhận lệnh cài đặt agent.
        </p>
        <button
          type="button"
          onClick={onAddNode}
          className="px-4 py-2 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg transition-colors cursor-pointer"
        >
          + Thêm máy
        </button>
      </div>
    );
  }

  if (nodes.length === 0) {
    return (
      <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl p-10 text-center shadow-[var(--shadow-card)]">
        <p className="text-sm font-medium text-[var(--text-primary)] mb-1">
          Không tìm thấy máy chủ phù hợp
        </p>
        <p className="text-xs text-[var(--text-secondary)]">
          Thử thay đổi từ khóa tìm kiếm hoặc xóa bộ lọc trạng thái.
        </p>
      </div>
    );
  }

  const groups = groupNodesList(nodes, groupBy);

  return (
    <div className="space-y-6">
      {groups.map((group) => (
        <section key={group.key} className="space-y-3">
          {groupBy !== 'none' && (
            <div className="flex items-center gap-2">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-[var(--text-secondary)]">
                {group.label}
              </h2>
              <span className="text-[11px] font-mono tabular-nums px-1.5 py-0.5 rounded bg-[var(--bg-surface)] text-[var(--text-muted)] border border-[var(--border-subtle)]">
                {group.nodes.length}
              </span>
            </div>
          )}

          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
            {group.nodes.map((node) => {
              const m = node.metrics;
              const h = node.host;
              const isSelected = node.id === selectedId;
              const accentHex = getAccentHex(node.accent_color);

              const cpuPct = m ? m.cpu_percent : 0;
              const memPct = m && h ? calcPercent(m.mem_used_bytes, h.mem_total_bytes) : 0;
              const diskPct = m && h ? calcPercent(m.disk_used_bytes, h.disk_total_bytes) : 0;

              const isNeverConnected = !node.online && node.last_seen_at === 0;
              const isOutdated =
                Boolean(
                  node.online &&
                    masterVersion &&
                    h?.agent_version &&
                    compareSemver(h.agent_version, masterVersion) < 0
                );

              const statusBadge = (() => {
                if (isSelected) {
                  return {
                    text: 'Đang xem',
                    color: 'var(--accent)',
                    bg: 'var(--accent-soft)',
                    border: 'color-mix(in srgb, var(--accent) 30%, transparent)',
                  };
                }
                if (node.online) {
                  const lat =
                    node.latency_ms && node.latency_ms > 0
                      ? ` · ${node.latency_ms} ms`
                      : '';
                  return {
                    text: `Đang chạy${lat}`,
                    color: 'var(--status-ok)',
                    bg: 'var(--status-ok-bg)',
                    border: 'color-mix(in srgb, var(--status-ok) 25%, transparent)',
                  };
                }
                return {
                  text: isNeverConnected ? 'Chờ cài đặt' : 'Ngoại tuyến',
                  color: 'var(--status-err)',
                  bg: 'var(--status-err-bg)',
                  border: 'color-mix(in srgb, var(--status-err) 25%, transparent)',
                };
              })();

              const subtitleParts = [
                h?.hostname || (node.online ? '' : isNeverConnected ? 'Chưa cài agent' : formatRelativeTime(node.last_seen_at)),
                node.region,
                node.provider,
              ].filter(Boolean);

              const renewal = getRenewalStatus(node.expires_at);
              const alerts = (node.active_alerts ?? []).filter(
                (msg) => node.online || !msg.toLowerCase().includes('ngoại tuyến')
              );

              return (
                <article
                  key={node.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => onSelect(node, 'overview')}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      onSelect(node, 'overview');
                    }
                  }}
                  className={`group bg-[var(--bg-card)] border border-[var(--border-subtle)] hover:border-[var(--border-strong)] rounded-xl overflow-hidden flex flex-col justify-between shadow-[var(--shadow-card)] transition-all cursor-pointer text-left focus:outline-none focus:ring-2 focus:ring-[var(--accent)]/40 ${
                    isSelected ? 'ring-2 ring-[var(--accent)]/40 border-[var(--accent)]/50' : ''
                  }`}
                >
                  {/* Smooth Top Accent Bar inside overflow-hidden */}
                  <div
                    className="h-[3px] w-full shrink-0"
                    style={{ backgroundColor: accentHex }}
                  />

                  <div className="p-4 flex flex-col justify-between gap-3.5 flex-1">
                    {/* Header */}
                    <div className="space-y-1">
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex items-center gap-2 min-w-0">
                          <span
                            className="w-2 h-2 rounded-full shrink-0"
                            style={{
                              backgroundColor: node.online ? accentHex : '#ef4444',
                            }}
                          />
                          <h3 className="text-sm font-semibold text-[var(--text-primary)] truncate">
                            {node.name}
                          </h3>
                        </div>
                        <span
                          className="shrink-0 px-2 py-0.5 text-[11px] font-mono tabular-nums font-medium rounded-full border"
                          style={{
                            color: statusBadge.color,
                            backgroundColor: statusBadge.bg,
                            borderColor: statusBadge.border,
                          }}
                        >
                          {statusBadge.text}
                        </span>
                      </div>

                      <div className="flex items-center justify-between gap-2 pl-4">
                        <div className="text-xs text-[var(--text-muted)] truncate">
                          {subtitleParts.length > 0
                            ? subtitleParts.join(' · ')
                            : h?.os
                            ? `${h.os}/${h.arch}`
                            : 'Đang chờ agent kết nối'}
                        </div>
                        {isOutdated && h?.agent_version && masterVersion && (
                          <span
                            className="shrink-0 inline-flex items-center gap-1 px-1.5 py-0.5 text-[10px] font-mono tabular-nums rounded border"
                            style={{
                              color: 'var(--status-warn)',
                              backgroundColor: 'var(--status-warn-bg)',
                              borderColor: 'color-mix(in srgb, var(--status-warn) 25%, transparent)',
                            }}
                            title="Agent có phiên bản mới"
                          >
                            <ArrowUpCircle className="w-2.5 h-2.5" />
                            {formatVersion(h.agent_version)} → {formatVersion(masterVersion)}
                          </span>
                        )}
                      </div>
                    </div>

                    {/* 3 Resource Progress Bars */}
                    <div className="space-y-2.5">
                      <ResourceBar
                        label="CPU"
                        percent={cpuPct}
                        offline={!node.online || !m}
                        pctText={`${Math.round(cpuPct)}%`}
                        capText={`${h?.cpu_cores ?? 0} nhân`}
                      />
                      <ResourceBar
                        label="RAM"
                        percent={memPct}
                        offline={!node.online || !m || !h}
                        pctText={`${Math.round(memPct)}%`}
                        capText={
                          m && h
                            ? `${formatBytes(m.mem_used_bytes)} / ${formatBytes(h.mem_total_bytes)}`
                            : undefined
                        }
                      />
                      <ResourceBar
                        label="Ổ đĩa"
                        percent={diskPct}
                        offline={!node.online || !m || !h}
                        pctText={`${Math.round(diskPct)}%`}
                        capText={
                          m && h
                            ? `${formatBytes(m.disk_used_bytes)} / ${formatBytes(h.disk_total_bytes)}`
                            : undefined
                        }
                      />
                    </div>

                    {/* Borderless Mini-Stats */}
                    <div className="grid grid-cols-3 gap-2 pt-2 border-t border-[var(--border-subtle)]">
                      <div>
                        <div className="text-[10px] text-[var(--text-muted)] truncate">
                          Tải 1/5/15p
                        </div>
                        <div className="text-[11px] font-mono tabular-nums font-medium text-[var(--text-primary)] truncate mt-0.5">
                          {node.online && m
                            ? `${m.load_1.toFixed(2)}/${m.load_5.toFixed(2)}/${m.load_15.toFixed(2)}`
                            : '--'}
                        </div>
                      </div>

                      <div>
                        <div className="text-[10px] text-[var(--text-muted)] truncate">
                          Đã chạy
                        </div>
                        <div className="text-[11px] font-mono tabular-nums font-medium text-[var(--text-primary)] truncate mt-0.5">
                          {node.online && m
                            ? formatUptime(m.uptime_sec)
                            : formatRelativeTime(node.last_seen_at)}
                        </div>
                      </div>

                      <div>
                        <div className="text-[10px] text-[var(--text-muted)] truncate">
                          Swap
                        </div>
                        <div className="text-[11px] font-mono tabular-nums font-medium text-[var(--text-primary)] truncate mt-0.5">
                          {node.online && m && h
                            ? `${formatBytes(m.swap_used_bytes)} / ${formatBytes(h.swap_total_bytes)}`
                            : '--'}
                        </div>
                      </div>
                    </div>

                    {/* Footer: Alerts / Renewal / Install CTA */}
                    <div className="flex flex-wrap items-center justify-between gap-2 pt-1 min-h-[24px]">
                      <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                        {isNeverConnected ? (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              onSelect(node, 'agent');
                            }}
                            className="inline-flex items-center gap-1 text-xs font-medium text-[var(--accent)] hover:underline cursor-pointer"
                          >
                            <span>Cài đặt Agent</span>
                            <ArrowRight className="w-3.5 h-3.5" />
                          </button>
                        ) : alerts.length > 0 ? (
                          alerts.map((msg, idx) => {
                            const isErr = msg.toLowerCase().includes('quá hạn');
                            return (
                              <span
                                key={idx}
                                className="px-2 py-0.5 text-[11px] font-medium rounded-md border"
                                style={{
                                  color: isErr ? 'var(--status-err)' : 'var(--status-warn)',
                                  backgroundColor: isErr
                                    ? 'var(--status-err-bg)'
                                    : 'var(--status-warn-bg)',
                                  borderColor: isErr
                                    ? 'color-mix(in srgb, var(--status-err) 25%, transparent)'
                                    : 'color-mix(in srgb, var(--status-warn) 25%, transparent)',
                                }}
                              >
                                {msg}
                              </span>
                            );
                          })
                        ) : !node.online ? (
                          <span className="text-[11px] text-[var(--text-muted)]">
                            Mất kết nối {formatRelativeTime(node.last_seen_at)}
                          </span>
                        ) : (
                          <span className="text-[11px] text-[var(--text-muted)] group-hover:text-[var(--text-secondary)] transition-colors">
                            Chi tiết & dịch vụ →
                          </span>
                        )}
                      </div>

                      {renewal && (
                        <span
                          className="px-2 py-0.5 text-[10px] font-mono tabular-nums rounded-full border shrink-0"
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
                                  backgroundColor: 'var(--bg-surface)',
                                  borderColor: 'var(--border-subtle)',
                                }
                          }
                        >
                          {renewal.label}
                        </span>
                      )}
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        </section>
      ))}
    </div>
  );
}
