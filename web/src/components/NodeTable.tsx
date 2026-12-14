import { useEffect, useState } from 'react';
import type { NodeView } from '../api/client';
import {
  calcPercent,
  formatBps,
  formatBytes,
  formatDateShort,
  formatRelativeTime,
  formatUptime,
  getAccentHex,
  getRenewalStatus,
  parseTags,
  statusColor,
} from '../utils/format';

interface NodeTableProps {
  nodes: NodeView[];
  totalNodesCount: number;
  selectedId: string | null;
  onSelect: (node: NodeView) => void;
  onAddNode: () => void;
}

function MeterBar({ percent }: { percent: number }) {
  const clamped = Math.min(100, Math.max(0, percent));
  const color = statusColor(clamped);
  return (
    <div className="w-14 h-1.5 bg-[var(--track-bg)] rounded-full overflow-hidden shrink-0">
      <div
        className="h-full transition-all duration-300 rounded-full"
        style={{ width: `${clamped}%`, backgroundColor: color }}
      />
    </div>
  );
}

export function NodeTable({
  nodes,
  totalNodesCount,
  selectedId,
  onSelect,
  onAddNode,
}: NodeTableProps) {
  const [, setTick] = useState(0);

  useEffect(() => {
    const id = window.setInterval(() => {
      setTick((t) => (t + 1) % 1000000);
    }, 1000);
    return () => window.clearInterval(id);
  }, []);

  if (totalNodesCount === 0) {
    return (
      <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl p-10 text-center shadow-[var(--shadow-card)]">
        <p className="text-sm text-[var(--text-primary)] font-semibold mb-1">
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
    <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl overflow-hidden shadow-[var(--shadow-card)]">
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left">
          <thead>
            <tr className="border-b border-[var(--border-subtle)] text-[11px] uppercase tracking-wider text-[var(--text-muted)] bg-[var(--bg-surface)]">
              <th className="py-2.5 pl-4 pr-3 font-medium">Máy chủ</th>
              <th className="py-2.5 px-3 font-medium text-right">CPU</th>
              <th className="py-2.5 px-3 font-medium text-right">RAM</th>
              <th className="py-2.5 px-3 font-medium text-right">Ổ đĩa</th>
              <th className="py-2.5 px-3 font-medium text-right">Swap</th>
              <th className="py-2.5 px-3 font-medium text-right">Mạng Vào / Ra</th>
              <th className="py-2.5 px-3 font-medium text-right">Tải (1p)</th>
              <th className="py-2.5 px-3 font-medium text-right">Độ trễ</th>
              <th className="py-2.5 px-3 font-medium text-right">Gia hạn</th>
              <th className="py-2.5 pl-3 pr-4 font-medium text-right">Trạng thái</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[var(--border-subtle)] text-xs">
            {nodes.map((node) => {
              const m = node.metrics;
              const h = node.host;
              const isSelected = node.id === selectedId;
              const tags = parseTags(node.tags);
              const accentHex = getAccentHex(node.accent_color);

              const cpuPct = m ? m.cpu_percent : 0;
              const memPct = m && h ? calcPercent(m.mem_used_bytes, h.mem_total_bytes) : 0;
              const diskPct = m && h ? calcPercent(m.disk_used_bytes, h.disk_total_bytes) : 0;
              const swapPct =
                m && h && h.swap_total_bytes > 0
                  ? calcPercent(m.swap_used_bytes, h.swap_total_bytes)
                  : 0;
              const renewal = getRenewalStatus(node.expires_at);

              return (
                <tr
                  key={node.id}
                  onClick={() => onSelect(node)}
                  className={`cursor-pointer transition-colors ${
                    isSelected
                      ? 'bg-[var(--accent-soft)]'
                      : 'hover:bg-[var(--bg-surface)]'
                  }`}
                >
                  <td className="py-3 pl-4 pr-3 align-middle">
                    <div className="flex items-center gap-2.5 min-w-[180px]">
                      <span
                        className="w-2.5 h-2.5 rounded-full shrink-0"
                        style={{
                          backgroundColor: node.online ? accentHex : '#ef4444',
                        }}
                        title={
                          node.online
                            ? 'Đang chạy'
                            : `Ngoại tuyến (${formatRelativeTime(node.last_seen_at)})`
                        }
                      />
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="font-medium text-[var(--text-primary)] truncate">
                            {node.name}
                          </span>
                          {node.region && (
                            <span className="text-[11px] font-mono text-[var(--text-secondary)] shrink-0">
                              {node.region}
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-1.5 mt-0.5 flex-wrap">
                          {h?.arch && (
                            <span className="text-[10px] font-mono text-[var(--text-muted)]">
                              {h.os}/{h.arch}
                            </span>
                          )}
                          {tags.map((tag) => (
                            <span
                              key={tag}
                              className="px-1.5 py-0 text-[10px] text-[var(--text-secondary)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded"
                            >
                              {tag}
                            </span>
                          ))}
                        </div>
                      </div>
                    </div>
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m ? (
                      <div className="inline-flex items-center justify-end gap-2">
                        <MeterBar percent={cpuPct} />
                        <span
                          className="font-mono tabular-nums w-11 text-right"
                          style={{ color: statusColor(cpuPct) }}
                        >
                          {cpuPct.toFixed(1)}%
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m && h ? (
                      <div className="inline-flex flex-col items-end">
                        <div className="inline-flex items-center gap-2">
                          <MeterBar percent={memPct} />
                          <span
                            className="font-mono tabular-nums w-11 text-right"
                            style={{ color: statusColor(memPct) }}
                          >
                            {memPct.toFixed(1)}%
                          </span>
                        </div>
                        <span className="font-mono tabular-nums text-[10px] text-[var(--text-muted)] mt-0.5">
                          {formatBytes(m.mem_used_bytes)} / {formatBytes(h.mem_total_bytes)}
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m && h ? (
                      <div className="inline-flex flex-col items-end">
                        <div className="inline-flex items-center gap-2">
                          <MeterBar percent={diskPct} />
                          <span
                            className="font-mono tabular-nums w-11 text-right"
                            style={{ color: statusColor(diskPct) }}
                          >
                            {diskPct.toFixed(1)}%
                          </span>
                        </div>
                        <span className="font-mono tabular-nums text-[10px] text-[var(--text-muted)] mt-0.5">
                          {formatBytes(m.disk_used_bytes)} / {formatBytes(h.disk_total_bytes)}
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right whitespace-nowrap">
                    {node.online && m && h ? (
                      h.swap_total_bytes > 0 ? (
                        <span className="font-mono tabular-nums text-[var(--text-primary)]">
                          {Math.round(swapPct)}%
                        </span>
                      ) : (
                        <span className="font-mono tabular-nums text-[var(--text-muted)]">0 B</span>
                      )
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right whitespace-nowrap">
                    {node.online && m ? (
                      <div className="inline-flex flex-col items-end font-mono tabular-nums">
                        <span className="text-[var(--text-primary)]">
                          <span className="text-[var(--text-muted)] mr-1">VÀO</span>
                          {formatBps(m.net_rx_bps)}
                        </span>
                        <span className="text-[var(--text-secondary)] text-[10px]">
                          <span className="text-[var(--text-muted)] mr-1">RA</span>
                          {formatBps(m.net_tx_bps)}
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m ? (
                      <span className="font-mono tabular-nums text-[var(--text-primary)]">
                        {m.load_1.toFixed(2)}
                      </span>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right whitespace-nowrap">
                    {node.online && node.latency_ms && node.latency_ms > 0 ? (
                      <span className="font-mono tabular-nums text-[var(--text-primary)]">
                        {node.latency_ms} ms
                      </span>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right whitespace-nowrap">
                    {renewal ? (
                      <span
                        className={`font-mono tabular-nums ${
                          renewal.expired
                            ? 'text-[#ef4444] font-medium'
                            : renewal.urgent
                            ? 'text-[#f59e0b] font-medium'
                            : 'text-[var(--text-secondary)]'
                        }`}
                      >
                        {formatDateShort(node.expires_at)}
                      </span>
                    ) : (
                      <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                    )}
                  </td>

                  <td className="py-3 pl-3 pr-4 align-middle text-right whitespace-nowrap">
                    {node.online && m ? (
                      <span className="font-mono tabular-nums text-[#10b981] font-medium">
                        {formatUptime(m.uptime_sec)}
                      </span>
                    ) : (
                      <span className="font-mono tabular-nums text-[#ef4444]">
                        {formatRelativeTime(node.last_seen_at)}
                      </span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}
