import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  api,
  ApiError,
  connectUIWebSocket,
  type AgentUpdateStatus,
  type AlertEvent,
  type NodeView,
  type WSStatus,
} from './api/client';
import { AddNodeModal } from './components/AddNodeModal';
import { LoginView } from './components/LoginView';
import { NodeCardGrid } from './components/NodeCardGrid';
import { NodeDetailDrawer, type DrawerTab } from './components/NodeDetailDrawer';
import { NodeTable } from './components/NodeTable';
import { SettingsModal } from './components/SettingsModal';
import {
  ToastContainer,
  type ToastItem,
  type ToastKind,
} from './components/ToastContainer';
import {
  TopSummaryBar,
  type GroupByMode,
  type StatusFilter,
  type ThemeMode,
  type ViewMode,
} from './components/TopSummaryBar';

type AuthState = 'checking' | 'unauthenticated' | 'authenticated';

const THEME_STORAGE_KEY = 'vpsmon_theme';

function loadInitialTheme(): ThemeMode {
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY);
    if (saved === 'dark' || saved === 'light') return saved;
  } catch {
    // ignore storage errors
  }
  return 'light';
}

function sortNodes(list: NodeView[]): NodeView[] {
  return [...list].sort((a, b) => {
    if (a.online !== b.online) return a.online ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
}

function upsertNode(prev: NodeView[], incoming: NodeView): NodeView[] {
  const idx = prev.findIndex((n) => n.id === incoming.id);
  if (idx === -1) return sortNodes([...prev, incoming]);
  const next = [...prev];
  next[idx] = incoming;
  return sortNodes(next);
}

function SkeletonGrid({ viewMode }: { viewMode: ViewMode }) {
  if (viewMode === 'table') {
    return (
      <div className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl overflow-hidden shadow-[var(--shadow-card)]">
        <div className="divide-y divide-[var(--border-subtle)]">
          {[1, 2, 3, 4].map((i) => (
            <div key={i} className="px-4 py-3.5 flex items-center justify-between gap-4 animate-pulse">
              <div className="flex items-center gap-3">
                <div className="w-2.5 h-2.5 rounded-full bg-[var(--track-bg)]" />
                <div className="h-3.5 w-32 rounded bg-[var(--track-bg)]" />
              </div>
              <div className="flex items-center gap-6">
                <div className="h-3 w-16 rounded bg-[var(--track-bg)]" />
                <div className="h-3 w-20 rounded bg-[var(--track-bg)]" />
                <div className="h-3 w-14 rounded bg-[var(--track-bg)] hidden sm:block" />
              </div>
            </div>
          ))}
        </div>
      </div>
    );
  }

  return (
    <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
      {[1, 2, 3].map((i) => (
        <div
          key={i}
          className="bg-[var(--bg-card)] border border-[var(--border-subtle)] rounded-xl overflow-hidden shadow-[var(--shadow-card)] animate-pulse"
        >
          <div className="h-[3px] w-full bg-[var(--track-bg)]" />
          <div className="p-4 space-y-4">
            <div className="flex items-center justify-between">
              <div className="h-4 w-36 rounded bg-[var(--track-bg)]" />
              <div className="h-5 w-20 rounded-full bg-[var(--track-bg)]" />
            </div>
            <div className="space-y-3">
              <div className="h-2 w-full rounded-full bg-[var(--track-bg)]" />
              <div className="h-2 w-full rounded-full bg-[var(--track-bg)]" />
              <div className="h-2 w-full rounded-full bg-[var(--track-bg)]" />
            </div>
            <div className="grid grid-cols-3 gap-2 pt-2 border-t border-[var(--border-subtle)]">
              <div className="h-6 rounded bg-[var(--track-bg)]" />
              <div className="h-6 rounded bg-[var(--track-bg)]" />
              <div className="h-6 rounded bg-[var(--track-bg)]" />
            </div>
          </div>
        </div>
      ))}
    </div>
  );
}

export default function App() {
  const [auth, setAuth] = useState<AuthState>('checking');
  const [nodes, setNodes] = useState<NodeView[]>([]);
  const [loadingInitial, setLoadingInitial] = useState(true);
  const [masterVersion, setMasterVersion] = useState<string | undefined>(undefined);
  const [wsStatus, setWsStatus] = useState<WSStatus>('disconnected');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [drawerTab, setDrawerTab] = useState<DrawerTab>('overview');
  const [addOpen, setAddOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);

  const [theme, setTheme] = useState<ThemeMode>(loadInitialTheme);
  const [viewMode, setViewMode] = useState<ViewMode>('card');
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');
  const [groupBy, setGroupBy] = useState<GroupByMode>('none');
  const [search, setSearch] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [updatingAll, setUpdatingAll] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const pushToast = useCallback(
    (kind: ToastKind, title: string, message?: string) => {
      const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
      setToasts((prev) => [...prev.slice(-3), { id, kind, title, message }]);
      window.setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id));
      }, 5000);
    },
    []
  );

  const dismissToast = useCallback((id: string) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    try {
      localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // ignore storage errors
    }
  }, [theme]);

  useEffect(() => {
    let cancelled = false;
    api
      .me()
      .then((res) => {
        if (!cancelled) {
          if (res.master_version) setMasterVersion(res.master_version);
          setAuth('authenticated');
        }
      })
      .catch(() => {
        if (!cancelled) setAuth('unauthenticated');
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (auth !== 'authenticated') {
      setNodes([]);
      setSelectedId(null);
      setSettingsOpen(false);
      setWsStatus('disconnected');
      setLoadingInitial(true);
      return;
    }

    setLoadingInitial(true);
    api
      .listNodes()
      .then((initial) => {
        setNodes(sortNodes(initial));
      })
      .catch(() => {
        // WS snapshot will also populate
      })
      .finally(() => {
        setLoadingInitial(false);
      });

    const disconnect = connectUIWebSocket({
      onSnapshot: (snapshot, mv) => {
        if (mv) setMasterVersion(mv);
        setNodes(sortNodes(snapshot));
        setLoadingInitial(false);
      },
      onNodeUpdate: (updated) => {
        setNodes((prev) => upsertNode(prev, updated));
      },
      onNodeCreated: (created) => {
        setNodes((prev) => upsertNode(prev, created));
      },
      onNodeUpdated: (updated) => {
        setNodes((prev) => upsertNode(prev, updated));
      },
      onNodeDeleted: (deletedId) => {
        setNodes((prev) => prev.filter((n) => n.id !== deletedId));
        setSelectedId((curr) => (curr === deletedId ? null : curr));
      },
      onAlertEvent: (alert: AlertEvent) => {
        const kind: ToastKind = alert.resolved
          ? 'success'
          : alert.severity === 'critical'
          ? 'error'
          : 'warning';
        pushToast(
          kind,
          alert.resolved
            ? `Đã khôi phục: ${alert.node_name}`
            : `Cảnh báo: ${alert.node_name}`,
          alert.message
        );
      },
      onAgentUpdateStatus: (nodeId: string, status: AgentUpdateStatus) => {
        setNodes((prev) =>
          prev.map((n) =>
            n.id === nodeId ? { ...n, update_status: status } : n
          )
        );
        if (status.state === 'restarting') {
          pushToast(
            'success',
            'Agent đang khởi động lại',
            `Cập nhật hoàn tất${status.target_version ? ` (${status.target_version})` : ''}.`
          );
        } else if (status.state === 'failed') {
          pushToast(
            'error',
            'Cập nhật Agent thất bại',
            status.error || 'Không thể hoàn tất quá trình tự cập nhật.'
          );
        }
      },
      onStatusChange: (status) => {
        setWsStatus(status);
      },
      onAuthError: () => {
        setAuth('unauthenticated');
      },
    });

    return () => disconnect();
  }, [auth, pushToast]);

  const handleRefresh = useCallback(async () => {
    if (refreshing) return;
    setRefreshing(true);
    try {
      const fresh = await api.listNodes();
      setNodes(sortNodes(fresh));
    } catch {
      // ignore transient errors
    } finally {
      setRefreshing(false);
    }
  }, [refreshing]);

  const handleUpdateAllAgents = useCallback(async () => {
    if (updatingAll) return;
    setUpdatingAll(true);
    try {
      const res = await api.triggerUpdateAllAgents();
      const count = res.triggered?.length ?? res.count ?? 0;
      pushToast(
        'info',
        'Đã gửi lệnh cập nhật Agent',
        count > 0
          ? `Đang cập nhật ${count} máy chủ theo thứ tự.`
          : 'Tất cả máy chủ trực tuyến đã ở phiên bản mới nhất.'
      );
    } catch (err) {
      pushToast(
        'error',
        'Không thể cập nhật hàng loạt',
        err instanceof ApiError ? err.message : 'Vui lòng thử lại sau.'
      );
    } finally {
      setUpdatingAll(false);
    }
  }, [updatingAll, pushToast]);

  // Global Keyboard Shortcuts (/, Esc, R, G, T) when not typing in an input
  useEffect(() => {
    if (auth !== 'authenticated') return;
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName?.toLowerCase();
      const isInput =
        tag === 'input' ||
        tag === 'textarea' ||
        tag === 'select' ||
        target?.isContentEditable;

      if (e.key === 'Escape') {
        if (addOpen) setAddOpen(false);
        else if (settingsOpen) setSettingsOpen(false);
        else if (selectedId) setSelectedId(null);
        else if (search) setSearch('');
        return;
      }

      if (isInput || e.ctrlKey || e.metaKey || e.altKey) return;

      if (e.key === '/') {
        e.preventDefault();
        searchInputRef.current?.focus();
      } else if (e.key === 'r' || e.key === 'R') {
        e.preventDefault();
        void handleRefresh();
      } else if (e.key === 'g' || e.key === 'G') {
        e.preventDefault();
        setViewMode((m) => (m === 'card' ? 'table' : 'card'));
      } else if (e.key === 't' || e.key === 'T') {
        e.preventDefault();
        setTheme((curr) => (curr === 'light' ? 'dark' : 'light'));
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [auth, addOpen, settingsOpen, selectedId, search, handleRefresh]);

  const handleLogin = async (password: string) => {
    await api.login(password);
    const me = await api.me().catch(() => null);
    if (me?.master_version) setMasterVersion(me.master_version);
    setAuth('authenticated');
  };

  const handleLogout = async () => {
    try {
      await api.logout();
    } finally {
      setAuth('unauthenticated');
    }
  };

  const filteredNodes = useMemo(() => {
    const q = search.trim().toLowerCase();
    return nodes.filter((n) => {
      if (statusFilter === 'online' && !n.online) return false;
      if (statusFilter === 'offline' && n.online) return false;
      if (
        statusFilter === 'alert' &&
        n.online &&
        (!n.active_alerts || n.active_alerts.length === 0)
      ) {
        return false;
      }

      if (!q) return true;
      return (
        n.name.toLowerCase().includes(q) ||
        n.region.toLowerCase().includes(q) ||
        n.tags.toLowerCase().includes(q) ||
        (n.provider && n.provider.toLowerCase().includes(q)) ||
        (n.host?.hostname && n.host.hostname.toLowerCase().includes(q))
      );
    });
  }, [nodes, search, statusFilter]);

  if (auth === 'checking') {
    return (
      <div className="min-h-screen bg-[var(--bg-canvas)] flex items-center justify-center text-xs font-mono text-[var(--text-muted)]">
        Đang tải...
      </div>
    );
  }

  if (auth === 'unauthenticated') {
    return <LoginView onLogin={handleLogin} />;
  }

  const selectedNode = nodes.find((n) => n.id === selectedId) ?? null;

  return (
    <div className="min-h-screen bg-[var(--bg-canvas)] text-[var(--text-primary)] flex flex-col">
      <TopSummaryBar
        nodes={nodes}
        masterVersion={masterVersion}
        wsStatus={wsStatus}
        search={search}
        onSearchChange={setSearch}
        searchInputRef={searchInputRef}
        statusFilter={statusFilter}
        onStatusFilterChange={setStatusFilter}
        groupBy={groupBy}
        onGroupByChange={setGroupBy}
        viewMode={viewMode}
        onViewModeChange={setViewMode}
        theme={theme}
        onToggleTheme={() =>
          setTheme((curr) => (curr === 'light' ? 'dark' : 'light'))
        }
        onRefresh={() => void handleRefresh()}
        refreshing={refreshing}
        onUpdateAllAgents={() => void handleUpdateAllAgents()}
        updatingAll={updatingAll}
        onOpenSettings={() => setSettingsOpen(true)}
        onAddNode={() => setAddOpen(true)}
        onLogout={() => void handleLogout()}
      />

      <main className="flex-1 max-w-[1440px] w-full mx-auto px-4 sm:px-6 py-5">
        {loadingInitial && nodes.length === 0 ? (
          <SkeletonGrid viewMode={viewMode} />
        ) : viewMode === 'card' ? (
          <NodeCardGrid
            nodes={filteredNodes}
            totalNodesCount={nodes.length}
            selectedId={selectedId}
            masterVersion={masterVersion}
            groupBy={groupBy}
            onSelect={(n, initialTab = 'overview') => {
              setDrawerTab(initialTab);
              setSelectedId(n.id);
            }}
            onAddNode={() => setAddOpen(true)}
          />
        ) : (
          <NodeTable
            nodes={filteredNodes}
            totalNodesCount={nodes.length}
            selectedId={selectedId}
            masterVersion={masterVersion}
            groupBy={groupBy}
            onSelect={(n) => {
              setDrawerTab('overview');
              setSelectedId(n.id);
            }}
            onAddNode={() => setAddOpen(true)}
          />
        )}
      </main>

      <NodeDetailDrawer
        node={selectedNode}
        masterVersion={masterVersion}
        initialTab={drawerTab}
        onClose={() => setSelectedId(null)}
        onUpdated={(updated) => {
          setNodes((prev) => upsertNode(prev, updated));
        }}
        onDeleted={(id) => {
          setNodes((prev) => prev.filter((n) => n.id !== id));
          setSelectedId(null);
        }}
      />

      <AddNodeModal
        open={addOpen}
        onClose={() => setAddOpen(false)}
        onCreated={(created) => {
          setNodes((prev) => upsertNode(prev, created));
        }}
      />

      <SettingsModal
        open={settingsOpen}
        nodes={nodes}
        onClose={() => setSettingsOpen(false)}
        onPasswordChanged={() => {
          setSettingsOpen(false);
          setAuth('unauthenticated');
        }}
      />

      <ToastContainer toasts={toasts} onDismiss={dismissToast} />
    </div>
  );
}
