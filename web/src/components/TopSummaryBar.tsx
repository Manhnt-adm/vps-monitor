import type { RefObject } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowUpCircle,
  Cpu,
  Layers,
  LayoutGrid,
  LogOut,
  MemoryStick,
  Moon,
  Plus,
  RefreshCw,
  Search,
  Server,
  Settings,
  Sun,
  Table2,
} from 'lucide-react';
import type { NodeView, WSStatus } from '../api/client';
import { compareSemver, formatBytes, formatVersion } from '../utils/format';

export type ViewMode = 'card' | 'table';
export type ThemeMode = 'light' | 'dark';
export type StatusFilter = 'all' | 'online' | 'offline' | 'alert';
export type GroupByMode = 'none' | 'region' | 'provider' | 'status';

interface TopSummaryBarProps {
  nodes: NodeView[];
  masterVersion?: string;
  wsStatus: WSStatus;
  search: string;
  onSearchChange: (val: string) => void;
  searchInputRef?: RefObject<HTMLInputElement | null>;
  statusFilter: StatusFilter;
  onStatusFilterChange: (f: StatusFilter) => void;
  groupBy: GroupByMode;
  onGroupByChange: (g: GroupByMode) => void;
  viewMode: ViewMode;
  onViewModeChange: (mode: ViewMode) => void;
  theme: ThemeMode;
  onToggleTheme: () => void;
  onRefresh: () => void;
  refreshing?: boolean;
  onUpdateAllAgents: () => void;
  updatingAll?: boolean;
  onOpenSettings: () => void;
  onAddNode: () => void;
  onLogout: () => void;
}

export function TopSummaryBar({
  nodes,
  masterVersion,
  wsStatus,
  search,
  onSearchChange,
  searchInputRef,
  statusFilter,
  onStatusFilterChange,
  groupBy,
  onGroupByChange,
  viewMode,
  onViewModeChange,
  theme,
  onToggleTheme,
  onRefresh,
  refreshing = false,
  onUpdateAllAgents,
  updatingAll = false,
  onOpenSettings,
  onAddNode,
  onLogout,
}: TopSummaryBarProps) {
  const total = nodes.length;
  const onlineCount = nodes.filter((n) => n.online).length;
  const offlineCount = total - onlineCount;

  let totalCores = 0;
  let totalRamBytes = 0;
  let alertNodesCount = 0;
  let totalAlerts = 0;
  let outdatedOnlineCount = 0;

  for (const n of nodes) {
    if (n.host) {
      totalCores += n.host.cpu_cores || 0;
      totalRamBytes += n.host.mem_total_bytes || 0;
    }
    const hasAlert = (n.active_alerts && n.active_alerts.length > 0) || !n.online;
    if (hasAlert) alertNodesCount += 1;

    if (n.active_alerts && n.active_alerts.length > 0) {
      totalAlerts += n.active_alerts.length;
    } else if (!n.online) {
      totalAlerts += 1;
    }

    if (
      n.online &&
      masterVersion &&
      n.host?.agent_version &&
      compareSemver(n.host.agent_version, masterVersion) < 0
    ) {
      outdatedOnlineCount += 1;
    }
  }

  const wsBadge = (() => {
    switch (wsStatus) {
      case 'connected':
        return {
          label: 'TRỰC TIẾP',
          color: 'var(--status-ok)',
          bg: 'var(--status-ok-bg)',
        };
      case 'connecting':
      case 'reconnecting':
        return {
          label: 'ĐANG NỐI',
          color: 'var(--status-warn)',
          bg: 'var(--status-warn-bg)',
        };
      default:
        return {
          label: 'MẤT KẾT NỐI',
          color: 'var(--status-err)',
          bg: 'var(--status-err-bg)',
        };
    }
  })();

  const filterPills: { key: StatusFilter; label: string; count: number }[] = [
    { key: 'all', label: 'Tất cả', count: total },
    { key: 'online', label: 'Đang chạy', count: onlineCount },
    { key: 'offline', label: 'Ngoại tuyến', count: offlineCount },
    { key: 'alert', label: 'Cảnh báo', count: alertNodesCount },
  ];

  return (
    <header className="sticky top-0 z-20 bg-[var(--bg-card)]/95 backdrop-blur border-b border-[var(--border-subtle)]">
      {/* Row 1: Compact 52px Top Bar */}
      <div className="max-w-[1440px] mx-auto px-4 sm:px-6 h-auto min-h-[52px] py-2 lg:py-0 lg:h-[52px] flex flex-wrap lg:flex-nowrap items-center justify-between gap-3">
        {/* Left: Brand + Live Status + Inline Fleet Metrics */}
        <div className="flex items-center gap-3 min-w-0">
          <div className="flex items-center gap-2 shrink-0">
            <span className="w-6 h-6 rounded-md bg-[var(--accent-soft)] text-[var(--accent)] flex items-center justify-center">
              <Activity className="w-3.5 h-3.5" />
            </span>
            <h1 className="text-sm font-semibold tracking-tight text-[var(--text-primary)] whitespace-nowrap">
              VPS Monitor
            </h1>
            {masterVersion && (
              <span className="hidden sm:inline-block text-[11px] font-mono text-[var(--text-muted)] whitespace-nowrap">
                {formatVersion(masterVersion)}
              </span>
            )}
            <span
              className="inline-flex items-center gap-1.5 px-2 py-0.5 text-[10px] font-mono tabular-nums font-medium rounded-full whitespace-nowrap"
              style={{ color: wsBadge.color, backgroundColor: wsBadge.bg }}
              title={`WebSocket: ${wsStatus}`}
            >
              <span
                className="w-1.5 h-1.5 rounded-full"
                style={{ backgroundColor: wsBadge.color }}
              />
              {wsBadge.label}
            </span>
          </div>

          <div className="hidden md:flex items-center gap-3 text-xs text-[var(--text-secondary)] whitespace-nowrap pl-2 border-l border-[var(--border-subtle)]">
            <span className="inline-flex items-center gap-1.5">
              <Server className="w-3.5 h-3.5 text-[var(--text-muted)]" />
              <span className="font-semibold tabular-nums text-[var(--text-primary)]">
                {onlineCount}/{total}
              </span>
              <span className="text-[var(--text-muted)]">máy</span>
            </span>

            <span className="inline-flex items-center gap-1.5">
              <Cpu className="w-3.5 h-3.5 text-[var(--text-muted)]" />
              <span className="font-semibold tabular-nums text-[var(--text-primary)]">
                {totalCores}
              </span>
              <span className="text-[var(--text-muted)]">nhân</span>
            </span>

            <span className="inline-flex items-center gap-1.5">
              <MemoryStick className="w-3.5 h-3.5 text-[var(--text-muted)]" />
              <span className="font-semibold tabular-nums text-[var(--text-primary)]">
                {formatBytes(totalRamBytes)}
              </span>
              <span className="text-[var(--text-muted)]">RAM</span>
            </span>

            <span
              className="inline-flex items-center gap-1.5"
              style={{
                color: totalAlerts > 0 ? 'var(--status-warn)' : 'var(--text-muted)',
              }}
            >
              <AlertTriangle className="w-3.5 h-3.5" />
              <span className="font-semibold tabular-nums">{totalAlerts}</span>
              <span>cảnh báo</span>
            </span>
          </div>
        </div>

        {/* Right: Primary Actions */}
        <div className="flex items-center gap-1.5 shrink-0">
          {outdatedOnlineCount > 0 && masterVersion && (
            <button
              type="button"
              onClick={onUpdateAllAgents}
              disabled={updatingAll}
              className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded-lg border transition-colors cursor-pointer whitespace-nowrap disabled:opacity-50"
              style={{
                color: 'var(--status-warn)',
                backgroundColor: 'var(--status-warn-bg)',
                borderColor: 'color-mix(in srgb, var(--status-warn) 30%, transparent)',
              }}
              title={`Cập nhật ${outdatedOnlineCount} agent lên ${formatVersion(masterVersion)}`}
            >
              <ArrowUpCircle className={`w-3.5 h-3.5 ${updatingAll ? 'animate-pulse' : ''}`} />
              <span>
                {updatingAll
                  ? 'Đang gửi lệnh...'
                  : `Cập nhật ${outdatedOnlineCount} Agent`}
              </span>
            </button>
          )}

          <button
            type="button"
            onClick={onRefresh}
            disabled={refreshing}
            title="Làm mới dữ liệu (R)"
            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer whitespace-nowrap disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'animate-spin' : ''}`} />
            <span className="hidden xl:inline">Làm mới</span>
          </button>

          <button
            type="button"
            onClick={onToggleTheme}
            title={
              theme === 'light'
                ? 'Chuyển sang giao diện Tối (T)'
                : 'Chuyển sang giao diện Sáng (T)'
            }
            aria-label="Đổi giao diện sáng/tối"
            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer whitespace-nowrap"
          >
            {theme === 'light' ? (
              <Moon className="w-3.5 h-3.5" />
            ) : (
              <Sun className="w-3.5 h-3.5" />
            )}
            <span className="hidden xl:inline">
              {theme === 'light' ? 'Tối' : 'Sáng'}
            </span>
          </button>

          <button
            type="button"
            onClick={onOpenSettings}
            title="Cài đặt cảnh báo & bảo mật"
            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer whitespace-nowrap"
          >
            <Settings className="w-3.5 h-3.5" />
            <span className="hidden sm:inline">Cài đặt</span>
          </button>

          <button
            type="button"
            onClick={onAddNode}
            className="inline-flex items-center gap-1 px-3 py-1.5 text-xs font-medium text-white bg-[var(--accent)] hover:bg-[var(--accent-hover)] rounded-lg transition-colors cursor-pointer whitespace-nowrap"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>Thêm máy</span>
          </button>

          <button
            type="button"
            onClick={onLogout}
            title="Đăng xuất"
            aria-label="Đăng xuất"
            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium text-[var(--text-secondary)] bg-[var(--bg-surface)] hover:bg-[var(--bg-surface-hover)] border border-[var(--border-subtle)] rounded-lg transition-colors cursor-pointer whitespace-nowrap"
          >
            <LogOut className="w-3.5 h-3.5" />
            <span className="hidden xl:inline">Đăng xuất</span>
          </button>
        </div>
      </div>

      {/* Row 2: Sub-toolbar (Filter Pills + Group-by + Search + View Toggle) */}
      <div className="border-t border-[var(--border-subtle)] bg-[var(--bg-canvas)]/70">
        <div className="max-w-[1440px] mx-auto px-4 sm:px-6 py-2 flex flex-wrap items-center justify-between gap-2.5">
          {/* Status Filter Pills */}
          <div
            className="flex flex-wrap items-center gap-1"
            role="tablist"
            aria-label="Lọc trạng thái máy chủ"
          >
            {filterPills.map((pill) => {
              const active = statusFilter === pill.key;
              return (
                <button
                  key={pill.key}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => onStatusFilterChange(pill.key)}
                  className={`inline-flex items-center gap-1.5 px-2.5 py-1 text-xs rounded-md transition-colors cursor-pointer whitespace-nowrap ${
                    active
                      ? 'bg-[var(--bg-card)] text-[var(--text-primary)] font-medium border border-[var(--border-strong)] shadow-xs'
                      : 'text-[var(--text-muted)] hover:text-[var(--text-primary)] border border-transparent hover:bg-[var(--bg-surface)]'
                  }`}
                >
                  <span>{pill.label}</span>
                  <span
                    className={`text-[11px] font-mono tabular-nums px-1.5 py-0 rounded-full ${
                      active
                        ? 'bg-[var(--accent-soft)] text-[var(--accent)]'
                        : 'bg-[var(--bg-surface)] text-[var(--text-muted)]'
                    }`}
                  >
                    {pill.count}
                  </span>
                </button>
              );
            })}
          </div>

          {/* Right Controls: Group-by, Search with / hint, View Toggle */}
          <div className="flex flex-wrap items-center gap-2 ml-auto">
            <label className="inline-flex items-center gap-1.5 text-xs text-[var(--text-muted)] bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-lg px-2 py-1">
              <Layers className="w-3.5 h-3.5 shrink-0" />
              <span className="hidden sm:inline">Nhóm:</span>
              <select
                value={groupBy}
                onChange={(e) => onGroupByChange(e.target.value as GroupByMode)}
                aria-label="Nhóm máy chủ theo"
                className="bg-transparent text-xs font-medium text-[var(--text-primary)] focus:outline-none cursor-pointer pr-1"
              >
                <option value="none">Không nhóm</option>
                <option value="region">Khu vực</option>
                <option value="provider">Nhà cung cấp</option>
                <option value="status">Trạng thái</option>
              </select>
            </label>

            <div className="relative flex items-center">
              <Search className="w-3.5 h-3.5 text-[var(--text-muted)] absolute left-2.5 pointer-events-none" />
              <input
                ref={searchInputRef}
                type="search"
                value={search}
                onChange={(e) => onSearchChange(e.target.value)}
                placeholder="Tìm máy chủ, vùng, thẻ..."
                className="w-44 sm:w-56 pl-8 pr-7 py-1 text-xs bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-lg text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none focus:border-[var(--accent)]"
              />
              {!search && (
                <kbd className="hidden sm:inline-flex items-center justify-center absolute right-2 px-1.5 py-0 text-[10px] font-mono text-[var(--text-muted)] bg-[var(--bg-surface)] border border-[var(--border-subtle)] rounded pointer-events-none">
                  /
                </kbd>
              )}
            </div>

            <div
              className="inline-flex rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-0.5"
              role="group"
              aria-label="Chế độ hiển thị"
            >
              <button
                type="button"
                onClick={() => onViewModeChange('card')}
                title="Hiển thị dạng thẻ (G)"
                className={`inline-flex items-center gap-1 px-2 py-1 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                  viewMode === 'card'
                    ? 'bg-[var(--bg-card)] text-[var(--text-primary)] shadow-xs'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                }`}
              >
                <LayoutGrid className="w-3.5 h-3.5" />
                <span className="hidden sm:inline">Thẻ</span>
              </button>
              <button
                type="button"
                onClick={() => onViewModeChange('table')}
                title="Hiển thị dạng bảng (G)"
                className={`inline-flex items-center gap-1 px-2 py-1 text-xs font-medium rounded-md transition-colors cursor-pointer ${
                  viewMode === 'table'
                    ? 'bg-[var(--bg-card)] text-[var(--text-primary)] shadow-xs'
                    : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                }`}
              >
                <Table2 className="w-3.5 h-3.5" />
                <span className="hidden sm:inline">Bảng</span>
              </button>
            </div>
          </div>
        </div>
      </div>
    </header>
  );
}
