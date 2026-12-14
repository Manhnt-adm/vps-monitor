import { useEffect, useMemo, useState } from 'react';
import { ArrowDown, ArrowUp, ArrowUpCircle, ArrowUpDown } from 'lucide-react';
import type { NodeView } from '../api/client';
import {
  calcPercent,
  compareSemver,
  formatBps,
  formatBytes,
  formatDateShort,
  formatRelativeTime,
  formatUptime,
  formatVersion,
  getAccentHex,
  getRenewalStatus,
  parseTags,
  statusColor,
  statusVarColor,
} from '../utils/format';
import { groupNodesList } from './NodeCardGrid';
import type { GroupByMode } from './TopSummaryBar';

type SortKey = 'name' | 'cpu' | 'ram' | 'disk' | 'latency' | 'uptime';
type SortDir = 'asc' | 'desc';

interface NodeTableProps {
  nodes: NodeView[];
  totalNodesCount: number;
  selectedId: string | null;
  masterVersion?: string;
  groupBy?: GroupByMode;
  onSelect: (node: NodeView) => void;
  onAddNode: () => void;
}

function MeterBar({ percent }: { percent: number }) {
  const clamped = Math.min(100, Math.max(0, percent));
  const color = statusColor(clamped);
  return (
    <div className="w-12 h-1.5 bg-[var(--track-bg)] rounded-full overflow-hidden shrink-0">
      <div
        className="h-full transition-all duration-300 rounded-full"
        style={{
          width: `${clamped}%`,
          minWidth: '4px',
          backgroundColor: color,
        }}
      />
    </div>
  );
}

export function NodeTable({
  nodes,
  totalNodesCount,
  selectedId,
  masterVersion,
  groupBy = 'none',
  onSelect,
  onAddNode,
}: NodeTableProps) {
  const [, setTick] = useState(0);
  const [sortKey, setSortKey] = useState<SortKey | null>(null);
  const [sortDir, setSortDir] = useState<SortDir>('desc');

  useEffect(() => {
    const id = window.setInterval(() => {
      setTick((t) => (t + 1) % 1000000);
    }, 1000);
    return () => window.clearInterval(id);
  }, []);

  const toggleSort = (key: SortKey) => {
    if (sortKey === key) {
      if (sortDir === 'desc') {
        setSortDir('asc');
      } else {
        setSortKey(null);
      }
    } else {
      setSortKey(key);
      setSortDir(key === 'name' ? 'asc' : 'desc');
    }
  };

  const sortedNodes = useMemo(() => {
    if (!sortKey) return nodes;
    const mul = sortDir === 'asc' ? 1 : -1;
    return [...nodes].sort((a, b) => {
      if (sortKey === 'name') {
        return a.name.localeCompare(b.name) * mul;
      }
      // Put offline nodes last when sorting by numeric live metrics
      if (a.online !== b.online) return a.online ? -1 : 1;

      const val = (n: NodeView): number => {
        const m = n.metrics;
        const h = n.host;
        switch (sortKey) {
          case 'cpu':
            return m ? m.cpu_percent : -1;
          case 'ram':
            return m && h ? calcPercent(m.mem_used_bytes, h.mem_total_bytes) : -1;
          case 'disk':
            return m && h ? calcPercent(m.disk_used_bytes, h.disk_total_bytes) : -1;
          case 'latency':
            return n.latency_ms ?? 999999;
          case 'uptime':
            return m ? m.uptime_sec : -1;
        }
      };
      return (val(a) - val(b)) * mul;
    });
  }, [nodes, sortKey, sortDir]);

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
          Thử thay đổi từ khóa tìm kiếm hoặc xóa bộ lọc trạng thái.
        </p>
      </div>
    );
  }

  const SortHeader = ({
    colKey,
    label,
    align = 'right',
    sticky = false,
  }: {
    colKey: SortKey;
    label: string;
    align?: 'left' | 'right';
    sticky?: boolean;
  }) => {
    const active = sortKey === colKey;
    return (
      <th
        className={`py-2.5 px-2.5 font-medium whitespace-nowrap ${
          align === 'left' ? 'text-left pl-4' : 'text-right'
        } ${
          sticky
            ? 'sticky left-0 z-10 bg-[var(--bg-surface)] shadow-[1px_0_0_var(--border-subtle)] md:shadow-none'
            : ''
        }`}
      >
        <button
          type="button"
          onClick={() => toggleSort(colKey)}
          className={`inline-flex items-center gap-1 hover:text-[var(--text-primary)] transition-colors cursor-pointer uppercase ${
            active ? 'text-[var(--accent)] font-semibold' : ''
          }`}
        >
          <span>{label}</span>
          {active ? (
            sortDir === 'asc' ? (
              <ArrowUp className="w-3 h-3" />
            ) : (
              <ArrowDown className="w-3 h-3" />
            )
          ) : (
            <ArrowUpDown className="w-3 h-3 opacity-45" />
          )}
        </button>
      </th>
    );
  };

  const groups = groupNodesList(sortedNodes, groupBy);

  return (
    <div className="space-y-5">
      {groups.map((group) => (
        <section key={group.key} className="space-y-2.5">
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

          <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl overflow-hidden shadow-[var(--shadow-card)]">
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left">
                <thead>
                  <tr className="border-b border-[var(--border-subtle)] text-[11px] uppercase tracking-wider text-[var(--text-muted)] bg-[var(--bg-surface)]">
                    <SortHeader colKey="name" label="Máy chủ" align="left" sticky />
                    <SortHeader colKey="cpu" label="CPU" />
                    <SortHeader colKey="ram" label="RAM" />
                    <SortHeader colKey="disk" label="Ổ đĩa" />
                    <th className="py-2.5 px-2.5 font-medium text-right whitespace-nowrap hidden xl:table-cell">
                      Swap
                    </th>
                    <th className="py-2.5 px-2.5 font-medium text-right whitespace-nowrap">
                      Mạng Vào / Ra
                    </th>
                    <th className="py-2.5 px-2.5 font-medium text-right whitespace-nowrap">
                      Tải (1p)
                    </th>
                    <SortHeader colKey="latency" label="Độ trễ" />
                    <th className="py-2.5 px-2.5 font-medium text-right whitespace-nowrap hidden lg:table-cell">
                      Gia hạn
                    </th>
                    <SortHeader colKey="uptime" label="Đã chạy" />
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border-subtle)] text-xs">
                  {group.nodes.map((node) => {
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
                    const isOutdated = Boolean(
                      node.online &&
                        masterVersion &&
                        h?.agent_version &&
                        compareSemver(h.agent_version, masterVersion) < 0
                    );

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
                        <td
                          className={`py-2.5 pl-4 pr-2.5 align-middle sticky left-0 z-10 shadow-[1px_0_0_var(--border-subtle)] md:shadow-none ${
                            isSelected ? 'bg-[var(--bg-card)]' : 'bg-[var(--bg-card)]'
                          }`}
                        >
                          <div className="flex items-center gap-2 min-w-[155px] max-w-[230px]">
                            <span
                              className="w-2 h-2 rounded-full shrink-0"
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
                              <div className="flex items-center gap-1.5">
                                <span className="font-medium text-[var(--text-primary)] truncate">
                                  {node.name}
                                </span>
                                {node.region && (
                                  <span className="text-[10px] font-mono text-[var(--text-muted)] shrink-0">
                                    {node.region}
                                  </span>
                                )}
                              </div>
                              <div className="flex items-center gap-1 mt-0.5 flex-wrap">
                                {h?.arch && (
                                  <span className="text-[10px] font-mono text-[var(--text-muted)]">
                                    {h.os}/{h.arch}
                                  </span>
                                )}
                                {isOutdated && h?.agent_version && masterVersion && (
                                  <span
                                    className="inline-flex items-center gap-0.5 px-1 py-0 text-[10px] font-mono rounded"
                                    style={{
                                      color: 'var(--status-warn)',
                                      backgroundColor: 'var(--status-warn-bg)',
                                    }}
                                  >
                                    <ArrowUpCircle className="w-2.5 h-2.5" />
                                    {formatVersion(h.agent_version)}
                                  </span>
                                )}
                                {tags.slice(0, 2).map((tag) => (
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

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap">
                          {node.online && m ? (
                            <div className="inline-flex items-center justify-end gap-1.5">
                              <MeterBar percent={cpuPct} />
                              <span
                                className="font-mono tabular-nums w-11 text-right font-medium"
                                style={{ color: statusVarColor(cpuPct) }}
                              >
                                {cpuPct.toFixed(1)}%
                              </span>
                            </div>
                          ) : (
                            <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                          )}
                        </td>

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap">
                          {node.online && m && h ? (
                            <div className="inline-flex flex-col items-end">
                              <div className="inline-flex items-center gap-1.5">
                                <MeterBar percent={memPct} />
                                <span
                                  className="font-mono tabular-nums w-11 text-right font-medium"
                                  style={{ color: statusVarColor(memPct) }}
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

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap">
                          {node.online && m && h ? (
                            <div className="inline-flex flex-col items-end">
                              <div className="inline-flex items-center gap-1.5">
                                <MeterBar percent={diskPct} />
                                <span
                                  className="font-mono tabular-nums w-11 text-right font-medium"
                                  style={{ color: statusVarColor(diskPct) }}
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

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap hidden xl:table-cell">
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

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap">
                          {node.online && m ? (
                            <div className="inline-flex flex-col items-end font-mono tabular-nums">
                              <span className="text-[var(--text-primary)]">
                                <span className="text-[var(--text-muted)] mr-1 text-[10px]">↓</span>
                                {formatBps(m.net_rx_bps)}
                              </span>
                              <span className="text-[var(--text-secondary)] text-[10px]">
                                <span className="text-[var(--text-muted)] mr-1">↑</span>
                                {formatBps(m.net_tx_bps)}
                              </span>
                            </div>
                          ) : (
                            <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                          )}
                        </td>

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap">
                          {node.online && m ? (
                            <span className="font-mono tabular-nums text-[var(--text-primary)]">
                              {m.load_1.toFixed(2)}
                            </span>
                          ) : (
                            <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                          )}
                        </td>

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap">
                          {node.online && node.latency_ms && node.latency_ms > 0 ? (
                            <span className="font-mono tabular-nums text-[var(--text-primary)]">
                              {node.latency_ms} ms
                            </span>
                          ) : (
                            <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                          )}
                        </td>

                        <td className="py-2.5 px-2.5 align-middle text-right whitespace-nowrap hidden lg:table-cell">
                          {renewal ? (
                            <span
                              className="font-mono tabular-nums font-medium"
                              style={{
                                color: renewal.expired
                                  ? 'var(--status-err)'
                                  : renewal.urgent
                                  ? 'var(--status-warn)'
                                  : 'var(--text-secondary)',
                              }}
                            >
                              {formatDateShort(node.expires_at)}
                            </span>
                          ) : (
                            <span className="font-mono tabular-nums text-[var(--text-muted)]">--</span>
                          )}
                        </td>

                        <td className="py-2.5 pl-2.5 pr-4 align-middle text-right whitespace-nowrap">
                          {node.online && m ? (
                            <span
                              className="font-mono tabular-nums font-medium"
                              style={{ color: 'var(--status-ok)' }}
                            >
                              {formatUptime(m.uptime_sec)}
                            </span>
                          ) : (
                            <span
                              className="font-mono tabular-nums"
                              style={{ color: 'var(--status-err)' }}
                            >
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
        </section>
      ))}
    </div>
  );
}
