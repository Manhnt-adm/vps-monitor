import { useEffect, useState } from 'react';
import {
  api,
  connectUIWebSocket,
  type NodeView,
  type WSStatus,
} from './api/client';
import { AddNodeModal } from './components/AddNodeModal';
import { LoginView } from './components/LoginView';
import { NodeDetailDrawer } from './components/NodeDetailDrawer';
import { NodeTable } from './components/NodeTable';
import { TopSummaryBar } from './components/TopSummaryBar';

type AuthState = 'checking' | 'unauthenticated' | 'authenticated';

function sortNodes(list: NodeView[]): NodeView[] {
  return [...list].sort((a, b) => {
    if (a.online !== b.online) return a.online ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
}

export default function App() {
  const [auth, setAuth] = useState<AuthState>('checking');
  const [nodes, setNodes] = useState<NodeView[]>([]);
  const [wsStatus, setWsStatus] = useState<WSStatus>('disconnected');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [addOpen, setAddOpen] = useState(false);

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
        setNodes((prev) => {
          const idx = prev.findIndex((n) => n.id === updated.id);
          if (idx === -1) return sortNodes([...prev, updated]);
          const next = [...prev];
          next[idx] = updated;
          return sortNodes(next);
        });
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

  if (auth === 'checking') {
    return (
      <div className="min-h-screen bg-[#08090a] flex items-center justify-center text-xs font-mono text-[#6b7280]">
        Loading...
      </div>
    );
  }

  if (auth === 'unauthenticated') {
    return <LoginView onLogin={handleLogin} />;
  }

  const selectedNode = nodes.find((n) => n.id === selectedId) ?? null;

  return (
    <div className="min-h-screen bg-[#08090a] text-[#e5e7eb] flex flex-col">
      <TopSummaryBar
        nodes={nodes}
        wsStatus={wsStatus}
        onAddNode={() => setAddOpen(true)}
        onLogout={handleLogout}
      />

      <main className="flex-1 max-w-[1440px] w-full mx-auto px-4 sm:px-6 py-5">
        <NodeTable
          nodes={nodes}
          selectedId={selectedId}
          onSelect={(n) => setSelectedId(n.id)}
          onAddNode={() => setAddOpen(true)}
        />
      </main>

      <NodeDetailDrawer
        node={selectedNode}
        onClose={() => setSelectedId(null)}
        onUpdated={(updated) => {
          setNodes((prev) =>
            sortNodes(prev.map((n) => (n.id === updated.id ? updated : n)))
          );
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
          setNodes((prev) => {
            if (prev.some((n) => n.id === created.id)) return prev;
            return sortNodes([...prev, created]);
          });
        }}
      />
    </div>
  );
}
