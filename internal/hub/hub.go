package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/alerts"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

const (
	maxAgentConns     = 200
	maxUIConns        = 50
	uiWriteWait       = 5 * time.Second
	uiSendQueueCap    = 32
	uiPingInterval    = 25 * time.Second
	agentPingInterval = 10 * time.Second
	agentWriteWait    = 5 * time.Second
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
	latencyMs     int64
	host          *protocol.HostInfo
	metrics       *protocol.Metrics
	activeAlerts  []string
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

	var alertsCopy []string
	if len(n.activeAlerts) > 0 {
		alertsCopy = make([]string, len(n.activeAlerts))
		copy(alertsCopy, n.activeAlerts)
	}

	return protocol.NodeView{
		ID:           n.rec.ID,
		Name:         n.rec.Name,
		Region:       n.rec.Region,
		Tags:         n.rec.Tags,
		AccentColor:  n.rec.AccentColor,
		Provider:     n.rec.Provider,
		Price:        n.rec.Price,
		Currency:     n.rec.Currency,
		BillingCycle: n.rec.BillingCycle,
		ExpiresAt:    n.rec.ExpiresAt,
		Notes:        n.rec.Notes,
		Online:       n.online,
		LastSeenAt:   n.lastSeenAt,
		LatencyMs:    n.latencyMs,
		Host:         hostCopy,
		Metrics:      metricsCopy,
		ActiveAlerts: alertsCopy,
	}
}

type agentConn struct {
	conn      *websocket.Conn
	done      chan struct{}
	closeOnce sync.Once
}

func newAgentConn(conn *websocket.Conn) *agentConn {
	return &agentConn{
		conn: conn,
		done: make(chan struct{}),
	}
}

func (a *agentConn) stop() {
	a.closeOnce.Do(func() {
		close(a.done)
	})
}

func (a *agentConn) pingLoop() {
	ticker := time.NewTicker(agentPingInterval)
	defer ticker.Stop()

	sendPing := func() bool {
		payload := []byte(strconv.FormatInt(time.Now().UnixNano(), 10))
		err := a.conn.WriteControl(websocket.PingMessage, payload, time.Now().Add(agentWriteWait))
		return err == nil
	}

	// Send an initial ping shortly after connect so RTT is measured right away.
	if !sendPing() {
		return
	}

	for {
		select {
		case <-a.done:
			return
		case <-ticker.C:
			if !sendPing() {
				return
			}
		}
	}
}

type uiClient struct {
	conn      *websocket.Conn
	send      chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

func newUIClient(conn *websocket.Conn) *uiClient {
	return &uiClient{
		conn: conn,
		send: make(chan []byte, uiSendQueueCap),
		done: make(chan struct{}),
	}
}

func (c *uiClient) close() {
	c.closeOnce.Do(func() {
		close(c.done)
	})
}

func (c *uiClient) enqueue(data []byte) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.send <- data:
		return true
	case <-c.done:
		return false
	default:
		return false
	}
}

func (c *uiClient) writerLoop(h *Hub) {
	ticker := time.NewTicker(uiPingInterval)
	defer func() {
		ticker.Stop()
		h.UnregisterUI(c.conn)
		_ = c.conn.Close()
	}()

	for {
		select {
		case <-c.done:
			return
		case data := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(uiWriteWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(uiWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// Hub coordinates live agent telemetry, SQLite write throttling, alert evaluation,
// and non-blocking UI WebSocket broadcasts.
type Hub struct {
	st              *store.Store
	persistInterval time.Duration
	offlineTimeout  time.Duration

	mu          sync.RWMutex
	nodes       map[string]*nodeState
	agents      map[string]*agentConn
	uiClients   map[*websocket.Conn]*uiClient
	alertEngine *alerts.Engine
}

// New constructs a Hub backed by st with the given persistence throttle and offline timeout.
func New(st *store.Store, persistInterval, offlineTimeout time.Duration) *Hub {
	return &Hub{
		st:              st,
		persistInterval: persistInterval,
		offlineTimeout:  offlineTimeout,
		nodes:           make(map[string]*nodeState),
		agents:          make(map[string]*agentConn),
		uiClients:       make(map[*websocket.Conn]*uiClient),
	}
}

// SetAlertEngine attaches an optional alert evaluator to the hub.
func (h *Hub) SetAlertEngine(engine *alerts.Engine) {
	h.mu.Lock()
	h.alertEngine = engine
	h.mu.Unlock()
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
// It enforces the 200-agent cap, closes any prior connection for the same nodeID,
// and starts a 10s Ping loop to measure live WebSocket RTT.
func (h *Hub) RegisterAgent(nodeID string, conn *websocket.Conn) error {
	ac := newAgentConn(conn)

	h.mu.Lock()
	oldAgent, hasExisting := h.agents[nodeID]
	if !hasExisting && len(h.agents) >= maxAgentConns {
		h.mu.Unlock()
		return ErrMaxAgents
	}
	h.agents[nodeID] = ac
	h.mu.Unlock()

	if hasExisting && oldAgent != nil && oldAgent.conn != conn {
		oldAgent.stop()
		_ = oldAgent.conn.Close()
	}

	go ac.pingLoop()
	return nil
}

// RecordAgentLatency updates the latest measured WebSocket RTT (in ms) for nodeID.
func (h *Hub) RecordAgentLatency(nodeID string, rttMs int64) {
	if rttMs < 0 {
		rttMs = 0
	}
	h.mu.Lock()
	if st, ok := h.nodes[nodeID]; ok {
		st.latencyMs = rttMs
	}
	h.mu.Unlock()
}

// HandleAgentMessage updates live state for nodeID, evaluates alerts, broadcasts a node_update
// to UI clients, and persists host metadata and throttled metric samples to SQLite using
// the Master clock timestamp.
func (h *Hub) HandleAgentMessage(ctx context.Context, nodeID string, msg protocol.AgentMessage, now time.Time) {
	var (
		view          protocol.NodeView
		shouldPersist bool
		hostToSave    *protocol.HostInfo
		latencyMs     int64
		found         bool
		engine        *alerts.Engine
	)

	masterTS := now.Unix()

	h.mu.Lock()
	engine = h.alertEngine
	st, ok := h.nodes[nodeID]
	if ok {
		found = true
		st.online = true
		st.lastSeenAt = masterTS
		st.lastSeenTime = now
		latencyMs = st.latencyMs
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
		st.rec.LastSeenAt = masterTS
		view = st.toView()
	}
	h.mu.Unlock()

	if !found {
		return
	}

	if engine != nil {
		active := engine.EvaluateNode(ctx, view, now)
		h.mu.Lock()
		if st, ok := h.nodes[nodeID]; ok {
			st.activeAlerts = active
		}
		h.mu.Unlock()
		view.ActiveAlerts = active
	}

	h.broadcast(protocol.UIMessage{
		Type: "node_update",
		Node: &view,
	})

	if shouldPersist && msg.Metrics != nil {
		if err := h.st.PersistSampleAndTouch(ctx, nodeID, hostToSave, masterTS, *msg.Metrics, latencyMs); err != nil && !errors.Is(err, store.ErrNotFound) {
			log.Printf("hub: persist sample and touch (%s): %v", nodeID, err)
		}
	} else if hostToSave != nil || shouldPersist {
		if err := h.st.UpdateNodeHostAndSeen(ctx, nodeID, hostToSave, masterTS); err != nil && !errors.Is(err, store.ErrNotFound) {
			log.Printf("hub: update node host/seen (%s): %v", nodeID, err)
		}
	}
}

// UnregisterAgent removes conn for nodeID if it is still the active connection,
// marks the node offline, evaluates offline alerts, and broadcasts the status change.
func (h *Hub) UnregisterAgent(nodeID string, conn *websocket.Conn) {
	var (
		view      protocol.NodeView
		broadcast bool
		engine    *alerts.Engine
	)

	h.mu.Lock()
	engine = h.alertEngine
	if cur, ok := h.agents[nodeID]; ok && cur.conn == conn {
		cur.stop()
		delete(h.agents, nodeID)
		if st, exists := h.nodes[nodeID]; exists && st.online {
			st.online = false
			view = st.toView()
			broadcast = true
		}
	}
	h.mu.Unlock()

	if broadcast {
		if engine != nil {
			active := engine.EvaluateNode(context.Background(), view, time.Now())
			h.mu.Lock()
			if st, exists := h.nodes[nodeID]; exists {
				st.activeAlerts = active
			}
			h.mu.Unlock()
			view.ActiveAlerts = active
		}
		h.broadcast(protocol.UIMessage{
			Type: "node_update",
			Node: &view,
		})
	}
}

// DisconnectNode immediately closes any active agent WebSocket for nodeID and marks it offline.
func (h *Hub) DisconnectNode(nodeID string) {
	var (
		ac        *agentConn
		view      protocol.NodeView
		broadcast bool
		engine    *alerts.Engine
	)

	h.mu.Lock()
	engine = h.alertEngine
	ac = h.agents[nodeID]
	delete(h.agents, nodeID)
	if st, exists := h.nodes[nodeID]; exists && st.online {
		st.online = false
		view = st.toView()
		broadcast = true
	}
	h.mu.Unlock()

	if ac != nil {
		ac.stop()
		_ = ac.conn.Close()
	}
	if broadcast {
		if engine != nil {
			active := engine.EvaluateNode(context.Background(), view, time.Now())
			h.mu.Lock()
			if st, exists := h.nodes[nodeID]; exists {
				st.activeAlerts = active
			}
			h.mu.Unlock()
			view.ActiveAlerts = active
		}
		h.broadcast(protocol.UIMessage{
			Type: "node_update",
			Node: &view,
		})
	}
}

// RemoveNode removes nodeID from the hub's in-memory state and closes any active agent connection.
func (h *Hub) RemoveNode(nodeID string) {
	h.mu.Lock()
	ac := h.agents[nodeID]
	delete(h.agents, nodeID)
	delete(h.nodes, nodeID)
	h.mu.Unlock()

	if ac != nil {
		ac.stop()
		_ = ac.conn.Close()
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
	st.rec.AccentColor = rec.AccentColor
	st.rec.Provider = rec.Provider
	st.rec.Price = rec.Price
	st.rec.Currency = rec.Currency
	st.rec.BillingCycle = rec.BillingCycle
	st.rec.ExpiresAt = rec.ExpiresAt
	st.rec.Notes = rec.Notes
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
// starts its bounded non-blocking writer goroutine, and queues the initial snapshot frame.
func (h *Hub) RegisterUI(conn *websocket.Conn) error {
	snap := h.Snapshot()
	snapData, err := json.Marshal(protocol.UIMessage{
		Type:  "snapshot",
		Nodes: snap,
	})
	if err != nil {
		return err
	}

	client := newUIClient(conn)

	h.mu.Lock()
	if len(h.uiClients) >= maxUIConns {
		h.mu.Unlock()
		return ErrMaxUIClients
	}
	h.uiClients[conn] = client
	h.mu.Unlock()

	if !client.enqueue(snapData) {
		h.UnregisterUI(conn)
		client.close()
		_ = conn.Close()
		return errors.New("hub: failed to enqueue initial snapshot")
	}

	go client.writerLoop(h)
	return nil
}

// UnregisterUI removes a dashboard WebSocket client and stops its writer loop.
func (h *Hub) UnregisterUI(conn *websocket.Conn) {
	h.mu.Lock()
	client, ok := h.uiClients[conn]
	if ok {
		delete(h.uiClients, conn)
	}
	h.mu.Unlock()

	if ok && client != nil {
		client.close()
	}
}

// DisconnectAllUI immediately closes all active UI WebSocket connections (e.g. on logout or password change).
func (h *Hub) DisconnectAllUI() {
	h.mu.Lock()
	clients := make([]*uiClient, 0, len(h.uiClients))
	for _, c := range h.uiClients {
		clients = append(clients, c)
	}
	h.uiClients = make(map[*websocket.Conn]*uiClient)
	h.mu.Unlock()

	for _, c := range clients {
		c.close()
		_ = c.conn.Close()
	}
}

// BroadcastNodeCreated notifies all UI clients that a new node was created.
func (h *Hub) BroadcastNodeCreated(node protocol.NodeView) {
	h.broadcast(protocol.UIMessage{
		Type: "node_created",
		Node: &node,
	})
}

// BroadcastNodeUpdated notifies all UI clients that a node's metadata was updated.
func (h *Hub) BroadcastNodeUpdated(node protocol.NodeView) {
	h.broadcast(protocol.UIMessage{
		Type: "node_updated",
		Node: &node,
	})
}

// BroadcastNodeDeleted notifies all UI clients that a node was deleted.
func (h *Hub) BroadcastNodeDeleted(nodeID string) {
	h.broadcast(protocol.UIMessage{
		Type:   "node_deleted",
		NodeID: nodeID,
	})
}

// BroadcastAlert notifies all UI clients of a new or resolved alert event.
func (h *Hub) BroadcastAlert(ev protocol.AlertEvent) {
	h.broadcast(protocol.UIMessage{
		Type:  "alert_event",
		Alert: &ev,
	})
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
		staleConns []*agentConn
		engine     *alerts.Engine
	)

	h.mu.Lock()
	engine = h.alertEngine
	for id, st := range h.nodes {
		if !st.online {
			continue
		}
		if now.Sub(st.lastSeenTime) > h.offlineTimeout {
			st.online = false
			updates = append(updates, st.toView())
			if ac, ok := h.agents[id]; ok {
				staleConns = append(staleConns, ac)
				delete(h.agents, id)
			}
		}
	}
	h.mu.Unlock()

	for _, ac := range staleConns {
		ac.stop()
		_ = ac.conn.Close()
	}
	for i := range updates {
		u := updates[i]
		if engine != nil {
			active := engine.EvaluateNode(context.Background(), u, now)
			h.mu.Lock()
			if st, exists := h.nodes[u.ID]; exists {
				st.activeAlerts = active
			}
			h.mu.Unlock()
			u.ActiveAlerts = active
		}
		h.broadcast(protocol.UIMessage{
			Type: "node_update",
			Node: &u,
		})
	}
}

func (h *Hub) broadcast(msg protocol.UIMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("hub: marshal ui message: %v", err)
		return
	}

	h.mu.RLock()
	clients := make([]*uiClient, 0, len(h.uiClients))
	for _, c := range h.uiClients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		if !c.enqueue(data) {
			h.UnregisterUI(c.conn)
			_ = c.conn.Close()
		}
	}
}
