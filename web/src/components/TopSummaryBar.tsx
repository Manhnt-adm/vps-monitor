import type { NodeView, WSStatus } from '../api/client';
import { formatBps } from '../utils/format';

interface TopSummaryBarProps {
  nodes: NodeView[];
  wsStatus: WSStatus;
  onAddNode: () => void;
  onLogout: () => void;
}

export function TopSummaryBar({
  nodes,
  wsStatus,
  onAddNode,
  onLogout,
}: TopSummaryBarProps) {
  const total = nodes.length;
  const online = nodes.filter((n) => n.online).length;
  const offline = total - online;

  let totalRx = 0;
  let totalTx = 0;
  for (const n of nodes) {
    if (n.online && n.metrics) {
      totalRx += n.metrics.net_rx_bps;
      totalTx += n.metrics.net_tx_bps;
    }
  }

  const wsBadge = (() => {
    switch (wsStatus) {
      case 'connected':
        return { label: 'LIVE', color: '#10b981' };
      case 'connecting':
      case 'reconnecting':
        return { label: 'SYNC', color: '#f59e0b' };
      default:
        return { label: 'DISC', color: '#ef4444' };
    }
  })();

  return (
    <header className="sticky top-0 z-20 bg-[#08090a]/95 backdrop-blur border-b border-white/[0.08]">
      <div className="max-w-[1440px] mx-auto px-4 sm:px-6 h-13 flex items-center justify-between gap-4">
        <div className="flex items-center gap-6 min-w-0">
          <div className="flex items-center gap-2 shrink-0">
            <span className="inline-block w-2 h-2 rounded-full bg-[#3b82f6]" />
            <h1 className="text-sm font-semibold tracking-tight text-[#f3f4f6]">
              VPS Monitor
            </h1>
            <span
              className="ml-1 inline-flex items-center gap-1.5 px-1.5 py-0.5 text-[10px] font-mono tabular-nums rounded border border-white/[0.08] bg-[#121417]"
              style={{ color: wsBadge.color }}
              title={`WebSocket: ${wsStatus}`}
            >
              <span
                className="w-1.5 h-1.5 rounded-full"
                style={{ backgroundColor: wsBadge.color }}
              />
              {wsBadge.label}
            </span>
          </div>

          <div className="hidden md:flex items-center gap-5 text-xs text-[#9ca3af]">
            <div className="flex items-center gap-1.5">
              <span>Nodes</span>
              <span className="font-mono tabular-nums text-[#f3f4f6] font-medium">
                {total}
              </span>
            </div>
            <div className="flex items-center gap-1.5">
              <span>Online</span>
              <span className="font-mono tabular-nums text-[#10b981] font-medium">
                {online}
              </span>
            </div>
            <div className="flex items-center gap-1.5">
              <span>Offline</span>
              <span
                className={`font-mono tabular-nums font-medium ${
                  offline > 0 ? 'text-[#ef4444]' : 'text-[#6b7280]'
                }`}
              >
                {offline}
              </span>
            </div>
            <div className="h-3.5 w-px bg-white/[0.08]" />
            <div className="flex items-center gap-3">
              <div className="flex items-center gap-1.5">
                <span className="text-[#6b7280]">RX</span>
                <span className="font-mono tabular-nums text-[#e5e7eb]">
                  {formatBps(totalRx)}
                </span>
              </div>
              <div className="flex items-center gap-1.5">
                <span className="text-[#6b7280]">TX</span>
                <span className="font-mono tabular-nums text-[#e5e7eb]">
                  {formatBps(totalTx)}
                </span>
              </div>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={onAddNode}
            className="px-3 py-1.5 text-xs font-medium text-white bg-[#3b82f6] hover:bg-[#2563eb] rounded transition-colors cursor-pointer"
          >
            + Add Node
          </button>
          <button
            type="button"
            onClick={onLogout}
            className="px-3 py-1.5 text-xs font-medium text-[#d1d5db] bg-[#121417] hover:bg-white/[0.06] border border-white/[0.08] rounded transition-colors cursor-pointer"
          >
            Logout
          </button>
        </div>
      </div>
    </header>
  );
}
