import type { NodeView, WSStatus } from '../api/client';
import { formatBytes } from '../utils/format';

export type ViewMode = 'card' | 'table';
export type ThemeMode = 'light' | 'dark';

interface TopSummaryBarProps {
  nodes: NodeView[];
  wsStatus: WSStatus;
  search: string;
  onSearchChange: (val: string) => void;
  viewMode: ViewMode;
  onViewModeChange: (mode: ViewMode) => void;
  theme: ThemeMode;
  onToggleTheme: () => void;
  onRefresh: () => void;
  refreshing?: boolean;
  onOpenSettings: () => void;
  onAddNode: () => void;
  onLogout: () => void;
}

export function TopSummaryBar({
  nodes,
  wsStatus,
  search,
  onSearchChange,
  viewMode,
  onViewModeChange,
  theme,
  onToggleTheme,
  onRefresh,
  refreshing = false,
  onOpenSettings,
  onAddNode,
  onLogout,
}: TopSummaryBarProps) {
  const total = nodes.length;
  const online = nodes.filter((n) => n.online).length;

  let totalCores = 0;
  let totalRamBytes = 0;
  let totalAlerts = 0;
  for (const n of nodes) {
    if (n.host) {
      totalCores += n.host.cpu_cores || 0;
      totalRamBytes += n.host.mem_total_bytes || 0;
    }
    if (n.active_alerts && n.active_alerts.length > 0) {
      totalAlerts += n.active_alerts.length;
    } else if (!n.online) {
      totalAlerts += 1;
    }
  }

  const wsBadge = (() => {
    switch (wsStatus) {
      case 'connected':
        return { label: 'TRỰC TIẾP', color: '#10b981' };
      case 'connecting':
      case 'reconnecting':
        return { label: 'ĐANG NỐI', color: '#f59e0b' };
      default:
        return { label: 'MẤT KẾT NỐI', color: '#ef4444' };
    }
  })();

  return (
    <header className="sticky top-0 z-20 bg-[var(--bg-card)]/95 backdrop-blur border-b border-[var(--border-subtle)]">
      <div className="max-w-[1440px] mx-auto px-4 sm:px-6 py-2.5 flex flex-col gap-2.5 lg:flex-row lg:items-center lg:justify-between">
        {/* Left: Brand + Live Summary */}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 min-w-0">
          <div className="flex items-center gap-2 shrink-0">
            <span className="inline-block w-2.5 h-2.5 rounded-full bg-[var(--accent)]" />
            <h1 className="text-sm font-semibold tracking-tight text-[var(--text-primary)]">
              VPS Monitor
            </h1>
            <span
              className="inline-flex items-center gap-1.5 px-2 py-0.5 text-[10px] font-mono tabular-nums rounded-full border border-[var(--border-subtle)] bg-[var(--bg-surface)]"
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

          <div className="text-xs text-[var(--text-secondary)] font-mono tabular-nums flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
            <span className="font-medium text-[var(--text-primary)]">
              {online}/{total} máy đang chạy
            </span>
            <span className="text-[var(--text-muted)]">·</span>
            <span>Tổng {totalCores} nhân</span>
            <span className="text-[var(--text-muted)]">·</span>
            <span>{formatBytes(totalRamBytes)} RAM</span>
            <span className="text-[var(--text-muted)]">·</span>
            <span
              className={
                totalAlerts > 0
                  ? 'text-[#f59e0b] font-semibold'
                  : 'text-[var(--text-secondary)]'
              }
            >
              {totalAlerts} cảnh báo
            </span>
          </div>
        </div>

        {/* Right: Search & Controls */}
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="search"
            value={search}
            onChange={(e) => onSearchChange(e.target.value)}
            placeholder="Tìm máy chủ, vùng, thẻ..."
            className="w-full sm:w-48 px-3 py-1.5 text-xs bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
          />

          <button
            type="button"
            onClick={onRefresh}
            disabled={refreshing}
            title="Làm mới dữ liệu"
            className="px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer disabled:opacity-50"
          >
            {refreshing ? 'Đang tải...' : 'Làm mới'}
          </button>

          <div
            className="inline-flex rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-0.5"
            role="group"
            aria-label="Chế độ hiển thị"
          >
            <button
              type="button"
              onClick={() => onViewModeChange('card')}
              className={`px-2.5 py-1 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                viewMode === 'card'
                  ? 'bg-[var(--bg-card)] text-[var(--text-primary)] shadow-xs'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              Thẻ
            </button>
            <button
              type="button"
              onClick={() => onViewModeChange('table')}
              className={`px-2.5 py-1 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                viewMode === 'table'
                  ? 'bg-[var(--bg-card)] text-[var(--text-primary)] shadow-xs'
                  : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              Bảng
            </button>
          </div>

          <button
            type="button"
            onClick={onToggleTheme}
            title={theme === 'light' ? 'Chuyển sang giao diện Tối' : 'Chuyển sang giao diện Sáng'}
            className="px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer"
          >
            {theme === 'light' ? 'Tối' : 'Sáng'}
          </button>

          <button
            type="button"
            onClick={onOpenSettings}
            className="px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer"
          >
            Cài đặt
          </button>

          <button
            type="button"
            onClick={onAddNode}
            className="px-3 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg transition-colors cursor-pointer"
          >
            + Thêm máy
          </button>

          <button
            type="button"
            onClick={onLogout}
            className="px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer"
          >
            Đăng xuất
          </button>
        </div>
      </div>
    </header>
  );
}
