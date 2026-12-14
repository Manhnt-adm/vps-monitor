import type { NodeView } from '../api/client';
import {
  calcPercent,
  formatBps,
  formatBytes,
  formatRelativeTime,
  formatUptime,
  parseTags,
  statusColor,
} from '../utils/format';

interface NodeTableProps {
  nodes: NodeView[];
  selectedId: string | null;
  onSelect: (node: NodeView) => void;
  onAddNode: () => void;
}

function MeterBar({ percent }: { percent: number }) {
  const clamped = Math.min(100, Math.max(0, percent));
  const color = statusColor(clamped);
  return (
    <div className="w-14 h-1.5 bg-white/[0.07] rounded-xs overflow-hidden shrink-0">
      <div
        className="h-full transition-all duration-300"
        style={{ width: `${clamped}%`, backgroundColor: color }}
      />
    </div>
  );
}

export function NodeTable({
  nodes,
  selectedId,
  onSelect,
  onAddNode,
}: NodeTableProps) {
  if (nodes.length === 0) {
    return (
      <div className="bg-[#121417] border border-white/[0.08] rounded-md p-10 text-center">
        <p className="text-sm text-[#e5e7eb] font-medium mb-1">
          No monitored nodes yet
        </p>
        <p className="text-xs text-[#9ca3af] mb-4">
          Add your first Linux VPS or Termux node to generate an agent install command.
        </p>
        <button
          type="button"
          onClick={onAddNode}
          className="px-3.5 py-1.5 text-xs font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] rounded transition-colors cursor-pointer"
        >
          + Add Node
        </button>
      </div>
    );
  }

  return (
    <div className="bg-[#121417] border border-white/[0.08] rounded-md overflow-hidden">
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left">
          <thead>
            <tr className="border-b border-white/[0.08] text-[11px] uppercase tracking-wider text-[#9ca3af] bg-[#08090a]/40">
              <th className="py-2.5 pl-4 pr-3 font-medium">Node</th>
              <th className="py-2.5 px-3 font-medium text-right">CPU</th>
              <th className="py-2.5 px-3 font-medium text-right">Memory</th>
              <th className="py-2.5 px-3 font-medium text-right">Disk</th>
              <th className="py-2.5 px-3 font-medium text-right">Net In / Out</th>
              <th className="py-2.5 px-3 font-medium text-right">Load (1m)</th>
              <th className="py-2.5 pl-3 pr-4 font-medium text-right">Uptime</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.06] text-xs">
            {nodes.map((node) => {
              const m = node.metrics;
              const h = node.host;
              const isSelected = node.id === selectedId;
              const tags = parseTags(node.tags);

              const cpuPct = m ? m.cpu_percent : 0;
              const memPct = m && h ? calcPercent(m.mem_used_bytes, h.mem_total_bytes) : 0;
              const diskPct = m && h ? calcPercent(m.disk_used_bytes, h.disk_total_bytes) : 0;

              return (
                <tr
                  key={node.id}
                  onClick={() => onSelect(node)}
                  className={`cursor-pointer transition-colors ${
                    isSelected
                      ? 'bg-[#3b82f6]/10'
                      : 'hover:bg-white/[0.03]'
                  }`}
                >
                  <td className="py-3 pl-4 pr-3 align-middle">
                    <div className="flex items-center gap-2.5 min-w-[180px]">
                      <span
                        className="w-2 h-2 rounded-full shrink-0"
                        style={{
                          backgroundColor: node.online ? '#10b981' : '#ef4444',
                        }}
                        title={
                          node.online
                            ? 'Online'
                            : `Offline (last seen ${formatRelativeTime(node.last_seen_at)})`
                        }
                      />
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="font-medium text-[#f3f4f6] truncate">
                            {node.name}
                          </span>
                          {node.region && (
                            <span className="text-[11px] font-mono text-[#9ca3af] shrink-0">
                              {node.region}
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-1.5 mt-0.5 flex-wrap">
                          {h?.arch && (
                            <span className="text-[10px] font-mono text-[#6b7280]">
                              {h.os}/{h.arch}
                            </span>
                          )}
                          {tags.map((tag) => (
                            <span
                              key={tag}
                              className="px-1.5 py-0 text-[10px] text-[#9ca3af] bg-white/[0.04] border border-white/[0.06] rounded"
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
                          className="font-mono tabular-nums w-12 text-right"
                          style={{ color: statusColor(cpuPct) }}
                        >
                          {cpuPct.toFixed(1)}%
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[#6b7280]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m && h ? (
                      <div className="inline-flex flex-col items-end">
                        <div className="inline-flex items-center gap-2">
                          <MeterBar percent={memPct} />
                          <span
                            className="font-mono tabular-nums w-12 text-right"
                            style={{ color: statusColor(memPct) }}
                          >
                            {memPct.toFixed(1)}%
                          </span>
                        </div>
                        <span className="font-mono tabular-nums text-[10px] text-[#9ca3af] mt-0.5">
                          {formatBytes(m.mem_used_bytes)} / {formatBytes(h.mem_total_bytes)}
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[#6b7280]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m && h ? (
                      <div className="inline-flex flex-col items-end">
                        <div className="inline-flex items-center gap-2">
                          <MeterBar percent={diskPct} />
                          <span
                            className="font-mono tabular-nums w-12 text-right"
                            style={{ color: statusColor(diskPct) }}
                          >
                            {diskPct.toFixed(1)}%
                          </span>
                        </div>
                        <span className="font-mono tabular-nums text-[10px] text-[#9ca3af] mt-0.5">
                          {formatBytes(m.disk_used_bytes)} / {formatBytes(h.disk_total_bytes)}
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[#6b7280]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right whitespace-nowrap">
                    {node.online && m ? (
                      <div className="inline-flex flex-col items-end font-mono tabular-nums">
                        <span className="text-[#e5e7eb]">
                          <span className="text-[#6b7280] mr-1">IN</span>
                          {formatBps(m.net_rx_bps)}
                        </span>
                        <span className="text-[#9ca3af] text-[10px]">
                          <span className="text-[#6b7280] mr-1">OUT</span>
                          {formatBps(m.net_tx_bps)}
                        </span>
                      </div>
                    ) : (
                      <span className="font-mono tabular-nums text-[#6b7280]">--</span>
                    )}
                  </td>

                  <td className="py-3 px-3 align-middle text-right">
                    {node.online && m ? (
                      <span className="font-mono tabular-nums text-[#e5e7eb]">
                        {m.load_1.toFixed(2)}
                      </span>
                    ) : (
                      <span className="font-mono tabular-nums text-[#6b7280]">--</span>
                    )}
                  </td>

                  <td className="py-3 pl-3 pr-4 align-middle text-right whitespace-nowrap">
                    {node.online && m ? (
                      <span className="font-mono tabular-nums text-[#e5e7eb]">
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
