package hub

import (
	"context"
	"errors"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

const (
	maxAgentConns = 200
	maxUIConns    = 50
	uiWriteWait   = 5 * time.Second
)

var (
	// ErrMaxAgents is returned when the active agent WebSocket cap is reached.
	ErrMaxAgents = errors.New("hub: maximum agent connections reached")
	// ErrMaxUIClients is returned when the active UI WebSocket cap is reached.
	ErrMaxUIClients = errors.New("hub: maximum UI connections reached")
)

type nodeState struct {
	rec           store.NodeRecord
	online        bool
	lastSeenAt    int64
	lastSeenTime  time.Time
	lastPersisted time.Time
	host          *protocol.HostInfo
	metrics       *protocol.Metrics
}

func (n *nodeState) toView() protocol.NodeView {
	var hostCopy *protocol.HostInfo
	if n.host != nil {
		h := *n.host
		hostCopy = &h
	} else if n.rec.Host.Hostname != "" || n.rec.Host.OS != "" || n.rec.Host.CPUCores > 0 {
		h := n.rec.Host
		hostCopy = &h
	}

	var metricsCopy *protocol.Metrics
	if n.metrics != nil {
		m := *n.metrics
		metricsCopy = &m
	}

	return protocol.NodeView{
		ID:         n.rec.ID,
		Name:       n.rec.Name,
		Region:     n.rec.Region,
		Tags:       n.rec.Tags,
		Online:     n.online,
		LastSeenAt: n.lastSeenAt,
		Host:       hostCopy,
		Metrics:    metricsCopy,
	}
}

type uiClient struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
}

func (c *uiClient) writeJSON(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(uiWriteWait))
	return c.conn.WriteJSON(v)
}

// Hub coordinates live agent telemetry, SQLite write throttling, and UI WebSocket broadcasts.
type Hub struct {
	st              *store.Store
	persistInterval time.Duration
	offlineTimeout  time.Duration

	mu        sync.RWMutex
	nodes     map[string]*nodeState
	agents    map[string]*websocket.Conn
	uiClients map[*websocket.Conn]*uiClient
}

// New constructs a Hub backed by st with the given persistence throttle and offline timeout.
func New(st *store.Store, persistInterval, offlineTimeout time.Duration) *Hub {
	return &Hub{
		st:              st,
		persistInterval: persistInterval,
		offlineTimeout:  offlineTimeout,
		nodes:           make(map[string]*nodeState),
		agents:          make(map[string]*websocket.Conn),
		uiClients:       make(map[*websocket.Conn]*uiClient),
	}
}

// LoadNodes populates the hub's in-memory node map from SQLite.
func (h *Hub) LoadNodes(ctx context.Context) error {
	recs, err := h.st.ListNodes(ctx)
	if err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for _, rec := range recs {
		st, exists := h.nodes[rec.ID]
		if !exists {
			st = &nodeState{
				rec:        rec,
				lastSeenAt: rec.LastSeenAt,
			}
			h.nodes[rec.ID] = st
		} else {
			st.rec = rec
		}
	}
	return nil
}

// RegisterAgent registers an active WebSocket connection for nodeID.
// It enforces the 200-agent cap and closes any prior connection for the same nodeID.
func (h *Hub) RegisterAgent(nodeID string, conn *websocket.Conn) error {
	h.mu.Lock()
	oldConn, hasExisting := h.agents[nodeID]
	if !hasExisting && len(h.agents) >= maxAgentConns {
		h.mu.Unlock()
		return ErrMaxAgents
	}
	h.agents[nodeID] = conn
	h.mu.Unlock()

	if hasExisting && oldConn != nil && oldConn != conn {
		_ = oldConn.Close()
	}
	return nil
}

// HandleAgentMessage updates live state for nodeID, broadcasts a node_update to UI clients,
// and persists host metadata and throttled metric samples to SQLite.
func (h *Hub) HandleAgentMessage(ctx context.Context, nodeID string, msg protocol.AgentMessage, now time.Time) {
	var (
		view          protocol.NodeView
		shouldPersist bool
		hostToSave    *protocol.HostInfo
		found         bool
	)

	h.mu.Lock()
	st, ok := h.nodes[nodeID]
	if ok {
		found = true
		st.online = true
		st.lastSeenAt = now.Unix()
		st.lastSeenTime = now
		if msg.Metrics != nil {
			m := *msg.Metrics
			st.metrics = &m
		}
		if msg.Host != nil {
			hc := *msg.Host
			st.host = &hc
			st.rec.Host = hc
			hostToSave = &hc
		}
		if st.lastPersisted.IsZero() || now.Sub(st.lastPersisted) >= h.persistInterval {
			st.lastPersisted = now
			shouldPersist = true
		}
		st.rec.LastSeenAt = now.Unix()
		view = st.toView()
	}
	h.mu.Unlock()

	if !found {
		return
	}

	h.broadcast(protocol.UIMessage{
		Type: "node_update",
		Node: &view,
	})

	if hostToSave != nil || shouldPersist {
		if err := h.st.UpdateNodeHostAndSeen(ctx, nodeID, hostToSave, now.Unix()); err != nil && !errors.Is(err, store.ErrNotFound) {
			log.Printf("hub: update node host/seen (%s): %v", nodeID, err)
		}
	}
	if shouldPersist && msg.Metrics != nil {
		if err := h.st.InsertSample(ctx, nodeID, msg.TS, *msg.Metrics); err != nil {
			log.Printf("hub: insert sample (%s): %v", nodeID, err)
		}
	}
}

// UnregisterAgent removes conn for nodeID if it is still the active connection,
// marks the node offline, and broadcasts the status change.
func (h *Hub) UnregisterAgent(nodeID string, conn *websocket.Conn) {
	var (
		view      protocol.NodeView
		broadcast bool
	)

	h.mu.Lock()
	if cur, ok := h.agents[nodeID]; ok && cur == conn {
		delete(h.agents, nodeID)
		if st, exists := h.nodes[nodeID]; exists && st.online {
			st.online = false
			view = st.toView()
			broadcast = true
		}
	}
	h.mu.Unlock()

	if broadcast {
		h.broadcast(protocol.UIMessage{
			Type: "node_update",
			Node: &view,
		})
	}
}

// DisconnectNode immediately closes any active agent WebSocket for nodeID and marks it offline.
func (h *Hub) DisconnectNode(nodeID string) {
	var (
		conn      *websocket.Conn
		view      protocol.NodeView
		broadcast bool
	)

	h.mu.Lock()
	conn = h.agents[nodeID]
	delete(h.agents, nodeID)
	if st, exists := h.nodes[nodeID]; exists && st.online {
		st.online = false
		view = st.toView()
		broadcast = true
	}
	h.mu.Unlock()

	if conn != nil {
		_ = conn.Close()
	}
	if broadcast {
		h.broadcast(protocol.UIMessage{
			Type: "node_update",
			Node: &view,
		})
	}
}

// RemoveNode removes nodeID from the hub's in-memory state and closes any active agent connection.
func (h *Hub) RemoveNode(nodeID string) {
	h.mu.Lock()
	conn := h.agents[nodeID]
	delete(h.agents, nodeID)
	delete(h.nodes, nodeID)
	h.mu.Unlock()

	if conn != nil {
		_ = conn.Close()
	}
}

// UpsertNodeMeta inserts or updates static node metadata in the hub.
func (h *Hub) UpsertNodeMeta(rec store.NodeRecord) {
	h.mu.Lock()
	defer h.mu.Unlock()

	st, exists := h.nodes[rec.ID]
	if !exists {
		h.nodes[rec.ID] = &nodeState{
			rec:        rec,
			lastSeenAt: rec.LastSeenAt,
		}
		return
	}
	st.rec.Name = rec.Name
	st.rec.Region = rec.Region
	st.rec.Tags = rec.Tags
	st.rec.TokenHash = rec.TokenHash
	if rec.LastSeenAt > st.lastSeenAt {
		st.lastSeenAt = rec.LastSeenAt
	}
}

// GetNodeView returns the current NodeView for nodeID if present.
func (h *Hub) GetNodeView(nodeID string) (protocol.NodeView, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	st, ok := h.nodes[nodeID]
	if !ok {
		return protocol.NodeView{}, false
	}
	return st.toView(), true
}

// Snapshot returns a deterministic list of all nodes and their latest live state.
func (h *Hub) Snapshot() []protocol.NodeView {
	h.mu.RLock()
	items := make([]*nodeState, 0, len(h.nodes))
	for _, st := range h.nodes {
		items = append(items, st)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].rec.CreatedAt != items[j].rec.CreatedAt {
			return items[i].rec.CreatedAt < items[j].rec.CreatedAt
		}
		return items[i].rec.ID < items[j].rec.ID
	})
	views := make([]protocol.NodeView, 0, len(items))
	for _, st := range items {
		views = append(views, st.toView())
	}
	h.mu.RUnlock()
	return views
}

// RegisterUI registers a dashboard WebSocket client, enforcing the 50-client cap,
// and immediately sends the initial snapshot frame.
func (h *Hub) RegisterUI(conn *websocket.Conn) error {
	client := &uiClient{conn: conn}

	h.mu.Lock()
	if len(h.uiClients) >= maxUIConns {
		h.mu.Unlock()
		return ErrMaxUIClients
	}
	h.uiClients[conn] = client
	h.mu.Unlock()

	snap := h.Snapshot()
	if err := client.writeJSON(protocol.UIMessage{
		Type:  "snapshot",
		Nodes: snap,
	}); err != nil {
		h.UnregisterUI(conn)
		_ = conn.Close()
		return err
	}
	return nil
}

// UnregisterUI removes a dashboard WebSocket client.
func (h *Hub) UnregisterUI(conn *websocket.Conn) {
	h.mu.Lock()
	delete(h.uiClients, conn)
	h.mu.Unlock()
}

// RunOfflineSweeper checks every 2s for nodes whose last seen time exceeds offlineTimeout,
// marks them offline, closes stale connections, and broadcasts node_update.
func (h *Hub) RunOfflineSweeper(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			h.sweepOffline(now)
		}
	}
}

func (h *Hub) sweepOffline(now time.Time) {
	var (
		updates    []protocol.NodeView
		staleConns []*websocket.Conn
	)

	h.mu.Lock()
	for id, st := range h.nodes {
		if !st.online {
			continue
		}
		if now.Sub(st.lastSeenTime) > h.offlineTimeout {
			st.online = false
			updates = append(updates, st.toView())
			if conn, ok := h.agents[id]; ok {
				staleConns = append(staleConns, conn)
				delete(h.agents, id)
			}
		}
	}
	h.mu.Unlock()

	for _, conn := range staleConns {
		_ = conn.Close()
	}
	for i := range updates {
		u := updates[i]
		h.broadcast(protocol.UIMessage{
			Type: "node_update",
			Node: &u,
		})
	}
}

func (h *Hub) broadcast(msg protocol.UIMessage) {
	h.mu.RLock()
	clients := make([]*uiClient, 0, len(h.uiClients))
	for _, c := range h.uiClients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		if err := c.writeJSON(msg); err != nil {
			h.UnregisterUI(c.conn)
			_ = c.conn.Close()
		}
	}
}
