import { useEffect, useMemo, useState } from 'react';
import {
  api,
  connectUIWebSocket,
  type NodeView,
  type WSStatus,
} from './api/client';
import { AddNodeModal } from './components/AddNodeModal';
import { LoginView } from './components/LoginView';
import { NodeCardGrid } from './components/NodeCardGrid';
import { NodeDetailDrawer } from './components/NodeDetailDrawer';
import { NodeTable } from './components/NodeTable';
import { SettingsModal } from './components/SettingsModal';
import {
  TopSummaryBar,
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

export default function App() {
  const [auth, setAuth] = useState<AuthState>('checking');
  const [nodes, setNodes] = useState<NodeView[]>([]);
  const [wsStatus, setWsStatus] = useState<WSStatus>('disconnected');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);

  const [theme, setTheme] = useState<ThemeMode>(loadInitialTheme);
  const [viewMode, setViewMode] = useState<ViewMode>('card');
  const [search, setSearch] = useState('');
  const [refreshing, setRefreshing] = useState(false);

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
      .then(() => {
        if (!cancelled) setAuth('authenticated');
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
      return;
    }

    api
      .listNodes()
      .then((initial) => setNodes(sortNodes(initial)))
      .catch(() => {
        // WS snapshot will also populate
      });

    const disconnect = connectUIWebSocket({
      onSnapshot: (snapshot) => {
        setNodes(sortNodes(snapshot));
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
      onStatusChange: (status) => {
        setWsStatus(status);
      },
      onAuthError: () => {
        setAuth('unauthenticated');
      },
    });

    return () => disconnect();
  }, [auth]);

  const handleLogin = async (password: string) => {
    await api.login(password);
    setAuth('authenticated');
  };

  const handleLogout = async () => {
    try {
      await api.logout();
    } finally {
      setAuth('unauthenticated');
    }
  };

  const handleRefresh = async () => {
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
  };

  const filteredNodes = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return nodes;
    return nodes.filter((n) => {
      return (
        n.name.toLowerCase().includes(q) ||
        n.region.toLowerCase().includes(q) ||
        n.tags.toLowerCase().includes(q) ||
        (n.provider && n.provider.toLowerCase().includes(q)) ||
        (n.host?.hostname && n.host.hostname.toLowerCase().includes(q))
      );
    });
  }, [nodes, search]);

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
        wsStatus={wsStatus}
        search={search}
        onSearchChange={setSearch}
        viewMode={viewMode}
        onViewModeChange={setViewMode}
        theme={theme}
        onToggleTheme={() =>
          setTheme((curr) => (curr === 'light' ? 'dark' : 'light'))
        }
        onRefresh={handleRefresh}
        refreshing={refreshing}
        onOpenSettings={() => setSettingsOpen(true)}
        onAddNode={() => setAddOpen(true)}
        onLogout={handleLogout}
      />

      <main className="flex-1 max-w-[1440px] w-full mx-auto px-4 sm:px-6 py-5">
        {viewMode === 'card' ? (
          <NodeCardGrid
            nodes={filteredNodes}
            totalNodesCount={nodes.length}
            selectedId={selectedId}
            onSelect={(n) => setSelectedId(n.id)}
            onAddNode={() => setAddOpen(true)}
          />
        ) : (
          <NodeTable
            nodes={filteredNodes}
            totalNodesCount={nodes.length}
            selectedId={selectedId}
            onSelect={(n) => setSelectedId(n.id)}
            onAddNode={() => setAddOpen(true)}
          />
        )}
      </main>

      <NodeDetailDrawer
        node={selectedNode}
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
    </div>
  );
}
