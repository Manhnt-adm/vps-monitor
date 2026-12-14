export type AccentColor = 'emerald' | 'amber' | 'purple' | 'blue' | 'rose' | 'slate';

export interface HostInfo {
  os: string;
  arch: string;
  hostname: string;
  cpu_cores: number;
  mem_total_bytes: number;
  swap_total_bytes: number;
  disk_total_bytes: number;
  agent_version: string;
}

export interface Metrics {
  cpu_percent: number;
  mem_used_bytes: number;
  swap_used_bytes: number;
  disk_used_bytes: number;
  load_1: number;
  load_5: number;
  load_15: number;
  net_rx_bps: number;
  net_tx_bps: number;
  net_rx_total: number;
  net_tx_total: number;
  uptime_sec: number;
}

export interface NodeView {
  id: string;
  name: string;
  region: string;
  tags: string;
  online: boolean;
  last_seen_at: number;
  accent_color?: AccentColor | string;
  provider?: string;
  price?: number;
  currency?: string;
  billing_cycle?: string;
  expires_at?: number;
  notes?: string;
  latency_ms?: number;
  active_alerts?: string[];
  host?: HostInfo;
  metrics?: Metrics | null;
}

export interface MetricPoint {
  ts: number;
  cpu_percent: number;
  cpu_max: number;
  mem_used_bytes: number;
  swap_used_bytes: number;
  disk_used_bytes: number;
  load_1: number;
  net_rx_bps: number;
  net_tx_bps: number;
  latency_ms: number;
}

export interface AlertConfig {
  enabled: boolean;
  cpu_threshold: number;
  ram_threshold: number;
  disk_threshold: number;
  swap_threshold: number;
  sustain_sec: number;
  cooldown_min: number;
  renewal_warn_days: number;
  telegram_enabled: boolean;
  telegram_bot_token: string;
  telegram_chat_id: string;
}

export interface AlertEvent {
  id: number;
  node_id: string;
  node_name: string;
  kind: string;
  severity: string;
  message: string;
  resolved: boolean;
  created_at: number;
}

export interface UIMessage {
  type:
    | 'snapshot'
    | 'node_update'
    | 'node_created'
    | 'node_updated'
    | 'node_deleted'
    | 'alert_event';
  nodes?: NodeView[];
  node?: NodeView;
  node_id?: string;
  alert?: AlertEvent;
}

export type TimeRange = '1h' | '24h' | '7d';

export interface NodeMetaPayload {
  name: string;
  region: string;
  tags: string;
  accent_color?: AccentColor | string;
  provider?: string;
  price?: number;
  currency?: string;
  billing_cycle?: string;
  expires_at?: number;
  notes?: string;
}

export type CreateNodePayload = NodeMetaPayload;
export type UpdateNodePayload = NodeMetaPayload;

export interface CreateNodeResponse {
  node: NodeView;
  agent_token: string;
}

export interface RotateTokenResponse {
  agent_token: string;
}

export class ApiError extends Error {
  status: number;
  retryAfterSec?: number;

  constructor(status: number, message: string, retryAfterSec?: number) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.retryAfterSec = retryAfterSec;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });

  if (!res.ok) {
    let msg = res.statusText || `HTTP ${res.status}`;
    try {
      const body = (await res.json()) as { error?: string; message?: string };
      if (body.error) msg = body.error;
      else if (body.message) msg = body.message;
    } catch {
      // ignore non-JSON error body
    }

    const retryHeader = res.headers.get('Retry-After');
    const retryAfterSec = retryHeader ? parseInt(retryHeader, 10) : undefined;
    throw new ApiError(
      res.status,
      msg,
      Number.isFinite(retryAfterSec) ? retryAfterSec : undefined
    );
  }

  if (res.status === 204) {
    return undefined as T;
  }

  const text = await res.text();
  if (!text) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

export const api = {
  async me(): Promise<{ authenticated: boolean }> {
    return request<{ authenticated: boolean }>('/api/auth/me');
  },

  async login(password: string): Promise<void> {
    await request<unknown>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ password }),
    });
  },

  async logout(): Promise<void> {
    await request<unknown>('/api/auth/logout', {
      method: 'POST',
    });
  },

  async changePassword(currentPassword: string, newPassword: string): Promise<void> {
    await request<unknown>('/api/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({
        current_password: currentPassword,
        new_password: newPassword,
      }),
    });
  },

  async listNodes(): Promise<NodeView[]> {
    const data = await request<NodeView[] | { nodes: NodeView[] }>('/api/nodes');
    return Array.isArray(data) ? data : data.nodes ?? [];
  },

  async createNode(payload: CreateNodePayload): Promise<CreateNodeResponse> {
    const data = await request<
      CreateNodeResponse | (NodeView & { agent_token: string })
    >('/api/nodes', {
      method: 'POST',
      body: JSON.stringify(payload),
    });

    if ('node' in data && data.node) {
      return { node: data.node, agent_token: data.agent_token };
    }
    const { agent_token, ...rest } = data as NodeView & { agent_token: string };
    return { node: rest, agent_token };
  },

  async updateNode(id: string, payload: UpdateNodePayload): Promise<NodeView> {
    const data = await request<NodeView | { node: NodeView }>(
      `/api/nodes/${encodeURIComponent(id)}`,
      {
        method: 'PATCH',
        body: JSON.stringify(payload),
      }
    );
    return 'node' in data && data.node ? data.node : (data as NodeView);
  },

  async deleteNode(id: string): Promise<void> {
    await request<unknown>(`/api/nodes/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  },

  async rotateToken(id: string): Promise<RotateTokenResponse> {
    const data = await request<{ agent_token?: string; token?: string }>(
      `/api/nodes/${encodeURIComponent(id)}/rotate-token`,
      { method: 'POST' }
    );
    return { agent_token: data.agent_token ?? data.token ?? '' };
  },

  async getMetrics(id: string, range: TimeRange): Promise<MetricPoint[]> {
    const data = await request<MetricPoint[] | { points: MetricPoint[] }>(
      `/api/nodes/${encodeURIComponent(id)}/metrics?range=${encodeURIComponent(range)}`
    );
    return Array.isArray(data) ? data : data.points ?? [];
  },

  async getAlertConfig(): Promise<AlertConfig> {
    return request<AlertConfig>('/api/settings/alerts');
  },

  async saveAlertConfig(cfg: AlertConfig): Promise<AlertConfig> {
    return request<AlertConfig>('/api/settings/alerts', {
      method: 'PUT',
      body: JSON.stringify(cfg),
    });
  },

  async testTelegram(): Promise<{ ok?: boolean; message?: string }> {
    return request<{ ok?: boolean; message?: string }>(
      '/api/settings/alerts/test-telegram',
      { method: 'POST' }
    );
  },

  async listAlertEvents(limit = 50): Promise<AlertEvent[]> {
    const data = await request<AlertEvent[] | { events: AlertEvent[] }>(
      `/api/alerts?limit=${limit}`
    );
    return Array.isArray(data) ? data : data.events ?? [];
  },
};

export type WSStatus = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export interface UIWebSocketHandlers {
  onSnapshot: (nodes: NodeView[]) => void;
  onNodeUpdate: (node: NodeView) => void;
  onNodeCreated?: (node: NodeView) => void;
  onNodeUpdated?: (node: NodeView) => void;
  onNodeDeleted?: (nodeId: string) => void;
  onAlertEvent?: (alert: AlertEvent) => void;
  onStatusChange: (status: WSStatus) => void;
  onAuthError?: () => void;
}

export function connectUIWebSocket(handlers: UIWebSocketHandlers): () => void {
  let closedByCaller = false;
  let ws: WebSocket | null = null;
  let retryTimer: number | null = null;
  let attempt = 0;

  const backoffMs = (n: number) => Math.min(15000, 1000 * Math.pow(2, n));

  const connect = () => {
    if (closedByCaller) return;
    handlers.onStatusChange(attempt === 0 ? 'connecting' : 'reconnecting');

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = `${proto}//${window.location.host}/api/ui/ws`;

    try {
      ws = new WebSocket(url);
    } catch {
      scheduleReconnect();
      return;
    }

    ws.onopen = () => {
      attempt = 0;
      handlers.onStatusChange('connected');
    };

    ws.onmessage = (event) => {
      try {
        const msg = JSON.parse(event.data as string) as UIMessage;
        if (msg.type === 'snapshot' && Array.isArray(msg.nodes)) {
          handlers.onSnapshot(msg.nodes);
        } else if (msg.type === 'node_update' && msg.node) {
          handlers.onNodeUpdate(msg.node);
        } else if (msg.type === 'node_created' && msg.node) {
          handlers.onNodeCreated?.(msg.node);
        } else if (msg.type === 'node_updated' && msg.node) {
          handlers.onNodeUpdated?.(msg.node);
        } else if (msg.type === 'node_deleted' && msg.node_id) {
          handlers.onNodeDeleted?.(msg.node_id);
        } else if (msg.type === 'alert_event' && msg.alert) {
          handlers.onAlertEvent?.(msg.alert);
        }
      } catch {
        // ignore malformed frames
      }
    };

    ws.onclose = (ev) => {
      ws = null;
      if (closedByCaller) {
        handlers.onStatusChange('disconnected');
        return;
      }
      if (ev.code === 1008 || ev.code === 4401) {
        handlers.onStatusChange('disconnected');
        handlers.onAuthError?.();
        return;
      }

      // On unexpected close (e.g. code 1006 after logout or password change),
      // probe /api/auth/me to detect revoked/expired session cleanly.
      api
        .me()
        .then(() => {
          if (!closedByCaller) scheduleReconnect();
        })
        .catch((err) => {
          if (closedByCaller) return;
          if (err instanceof ApiError && err.status === 401) {
            handlers.onStatusChange('disconnected');
            handlers.onAuthError?.();
          } else {
            scheduleReconnect();
          }
        });
    };

    ws.onerror = () => {
      // onclose will handle reconnect or auth check
    };
  };

  const scheduleReconnect = () => {
    if (closedByCaller) return;
    handlers.onStatusChange('reconnecting');
    const delay = backoffMs(attempt);
    attempt += 1;
    retryTimer = window.setTimeout(connect, delay);
  };

  connect();

  return () => {
    closedByCaller = true;
    if (retryTimer !== null) {
      window.clearTimeout(retryTimer);
      retryTimer = null;
    }
    if (ws) {
      ws.close();
      ws = null;
    }
    handlers.onStatusChange('disconnected');
  };
}
