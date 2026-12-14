import type { NodeView } from '../api/client';
import {
  calcPercent,
  formatBytes,
  formatRelativeTime,
  formatUptime,
  getAccentHex,
  getRenewalStatus,
  statusColor,
} from '../utils/format';

interface NodeCardGridProps {
  nodes: NodeView[];
  totalNodesCount: number;
  selectedId: string | null;
  onSelect: (node: NodeView) => void;
  onAddNode: () => void;
}

function ResourceBar({
  label,
  percent,
  detail,
  offline,
}: {
  label: string;
  percent: number;
  detail: string;
  offline: boolean;
}) {
  const clamped = Math.min(100, Math.max(0, percent));
  const barColor = offline ? 'var(--text-muted)' : statusColor(clamped);

  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="font-medium text-[var(--text-secondary)]">{label}</span>
        <span className="font-mono tabular-nums text-[var(--text-primary)] text-right">
          {detail}
        </span>
      </div>
      <div className="w-full h-1.5 rounded-full bg-[var(--track-bg)] overflow-hidden">
        <div
          className="h-full rounded-full transition-all duration-300"
          style={{
            width: offline ? '0%' : `${clamped}%`,
            backgroundColor: barColor,
          }}
        />
      </div>
    </div>
  );
}

export function NodeCardGrid({
  nodes,
  totalNodesCount,
  selectedId,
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
          Thử thay đổi từ khóa tìm kiếm hoặc xóa bộ lọc.
        </p>
      </div>
    );
  }

  return (
    <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
      {nodes.map((node) => {
        const m = node.metrics;
        const h = node.host;
        const isSelected = node.id === selectedId;
        const accentHex = getAccentHex(node.accent_color);

        const cpuPct = m ? m.cpu_percent : 0;
        const memPct = m && h ? calcPercent(m.mem_used_bytes, h.mem_total_bytes) : 0;
        const diskPct = m && h ? calcPercent(m.disk_used_bytes, h.disk_total_bytes) : 0;
        const swapPct =
          m && h && h.swap_total_bytes > 0
            ? calcPercent(m.swap_used_bytes, h.swap_total_bytes)
            : 0;

        const statusBadge = (() => {
          if (isSelected) {
            return {
              text: 'Đang xem',
              className:
                'bg-[var(--accent-soft)] text-[var(--accent)] border-[var(--accent)]/30',
            };
          }
          if (node.online) {
            const lat =
              node.latency_ms && node.latency_ms > 0
                ? ` · ${node.latency_ms} ms`
                : '';
            return {
              text: `Đang chạy${lat}`,
              className:
                'bg-[#10b981]/10 text-[#10b981] border-[#10b981]/25',
            };
          }
          return {
            text: 'Ngoại tuyến',
            className: 'bg-[#ef4444]/10 text-[#ef4444] border-[#ef4444]/25',
          };
        })();

        const subtitleParts = [
          h?.hostname || (node.online ? '' : 'Chưa kết nối'),
          node.region,
          node.provider,
        ].filter(Boolean);

        const renewal = getRenewalStatus(node.expires_at);
        const alerts = node.active_alerts ?? [];

        return (
          <article
            key={node.id}
            style={{ borderTopColor: accentHex }}
            className={`bg-[var(--bg-card)] border border-[var(--border-subtle)] border-t-[3px] rounded-xl p-4 flex flex-col justify-between gap-3.5 shadow-[var(--shadow-card)] transition-colors ${
              isSelected ? 'ring-2 ring-[var(--accent)]/40' : ''
            }`}
          >
            {/* Header */}
            <div className="space-y-1">
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <span
                    className="w-2.5 h-2.5 rounded-full shrink-0"
                    style={{
                      backgroundColor: node.online ? accentHex : '#ef4444',
                    }}
                  />
                  <h2 className="text-sm font-semibold text-[var(--text-primary)] truncate">
                    {node.name}
                  </h2>
                </div>
                <span
                  className={`shrink-0 px-2 py-0.5 text-[11px] font-mono tabular-nums font-medium rounded-full border ${statusBadge.className}`}
                >
                  {statusBadge.text}
                </span>
              </div>

              <div className="text-xs text-[var(--text-muted)] truncate pl-4.5">
                {subtitleParts.length > 0
                  ? subtitleParts.join(' · ')
                  : h?.os
                  ? `${h.os}/${h.arch}`
                  : 'Đang chờ agent kết nối'}
              </div>
            </div>

            {/* 3 Resource Progress Bars */}
            <div className="space-y-2.5">
              <ResourceBar
                label="CPU"
                percent={cpuPct}
                offline={!node.online || !m}
                detail={
                  node.online && m
                    ? `${Math.round(cpuPct)}% · ${h?.cpu_cores ?? 0} nhân`
                    : '--'
                }
              />
              <ResourceBar
                label="RAM"
                percent={memPct}
                offline={!node.online || !m || !h}
                detail={
                  node.online && m && h
                    ? `${Math.round(memPct)}% · ${formatBytes(m.mem_used_bytes)} / ${formatBytes(h.mem_total_bytes)}`
                    : '--'
                }
              />
              <ResourceBar
                label="Ổ đĩa"
                percent={diskPct}
                offline={!node.online || !m || !h}
                detail={
                  node.online && m && h
                    ? `${Math.round(diskPct)}% · ${formatBytes(m.disk_used_bytes)} / ${formatBytes(h.disk_total_bytes)}`
                    : '--'
                }
              />
            </div>

            {/* 3 Mini-Stat Boxes */}
            <div className="grid grid-cols-3 gap-2">
              <div className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg px-2.5 py-1.5">
                <div className="text-[10px] text-[var(--text-muted)] truncate">
                  Tải 1/5/15p
                </div>
                <div className="text-[11px] font-mono tabular-nums font-medium text-[var(--text-primary)] truncate mt-0.5">
                  {node.online && m
                    ? `${m.load_1.toFixed(1)}/${m.load_5.toFixed(1)}/${m.load_15.toFixed(1)}`
                    : '--'}
                </div>
              </div>

              <div className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg px-2.5 py-1.5">
                <div className="text-[10px] text-[var(--text-muted)] truncate">
                  Đã chạy
                </div>
                <div className="text-[11px] font-mono tabular-nums font-medium text-[var(--text-primary)] truncate mt-0.5">
                  {node.online && m
                    ? formatUptime(m.uptime_sec)
                    : formatRelativeTime(node.last_seen_at)}
                </div>
              </div>

              <div className="bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg px-2.5 py-1.5">
                <div className="text-[10px] text-[var(--text-muted)] truncate">
                  Swap
                </div>
                <div className="text-[11px] font-mono tabular-nums font-medium text-[var(--text-primary)] truncate mt-0.5">
                  {node.online && m && h
                    ? h.swap_total_bytes > 0
                      ? `${Math.round(swapPct)}%`
                      : '0 B'
                    : '--'}
                </div>
              </div>
            </div>

            {/* Alert Status & Renewal Pill */}
            <div className="flex flex-wrap items-center justify-between gap-2 min-h-[22px]">
              <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                {alerts.length > 0 ? (
                  alerts.map((msg, idx) => (
                    <span
                      key={idx}
                      className={`px-2 py-0.5 text-[11px] font-medium rounded-md border ${
                        msg.toLowerCase().includes('ngoại tuyến') ||
                        msg.toLowerCase().includes('quá hạn')
                          ? 'bg-[#ef4444]/10 text-[#ef4444] border-[#ef4444]/25'
                          : 'bg-[#f59e0b]/10 text-[#f59e0b] border-[#f59e0b]/25'
                      }`}
                    >
                      {msg}
                    </span>
                  ))
                ) : !node.online ? (
                  <span className="px-2 py-0.5 text-[11px] font-medium rounded-md border bg-[#ef4444]/10 text-[#ef4444] border-[#ef4444]/25">
                    Máy ngoại tuyến
                  </span>
                ) : (
                  <span className="text-xs text-[var(--text-muted)]">
                    Không có cảnh báo.
                  </span>
                )}
              </div>

              {renewal && (
                <span
                  className={`px-2 py-0.5 text-[10px] font-mono tabular-nums rounded-full border shrink-0 ${
                    renewal.expired
                      ? 'bg-[#ef4444]/10 text-[#ef4444] border-[#ef4444]/25'
                      : renewal.urgent
                      ? 'bg-[#f59e0b]/10 text-[#f59e0b] border-[#f59e0b]/25'
                      : 'bg-[var(--bg-surface)] text-[var(--text-secondary)] border-[var(--border-subtle)]'
                  }`}
                >
                  {renewal.label}
                </span>
              )}
            </div>

            {/* Bottom CTA */}
            <button
              type="button"
              onClick={() => onSelect(node)}
              className={`w-full py-2 px-3 text-xs font-medium rounded-lg transition-colors cursor-pointer ${
                isSelected
                  ? 'bg-[var(--bg-surface)] text-[var(--accent)] border border-[var(--accent)]/40'
                  : 'bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-white'
              }`}
            >
              {isSelected ? 'Đang xem máy này' : 'Mở máy này →'}
            </button>
          </article>
        );
      })}
    </div>
  );
}
