package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	maxAgentConns         = 200
	maxUIConns            = 50
	uiWriteWait           = 5 * time.Second
	uiSendQueueCap        = 32
	uiPingInterval        = 25 * time.Second
	agentPingInterval     = 10 * time.Second
	agentWriteWait        = 5 * time.Second
	agentSendQueueCap     = 16
	uptimeRefreshInterval = 5 * time.Minute
)

var (
	// ErrMaxAgents is returned when the active agent WebSocket cap is reached.
	ErrMaxAgents = errors.New("hub: maximum agent connections reached")
	// ErrMaxUIClients is returned when the active UI WebSocket cap is reached.
	ErrMaxUIClients = errors.New("hub: maximum UI connections reached")
	// ErrNodeNotFound is returned when the target node does not exist in the hub.
	ErrNodeNotFound = errors.New("hub: node not found")
	// ErrAgentOffline is returned when an agent command is sent to an offline node.
	ErrAgentOffline = errors.New("hub: agent is offline")
	// ErrInvalidTargetVersion is returned when the master version is not a valid release tag.
	ErrInvalidTargetVersion = errors.New("hub: master version is not a valid release tag")
)

type nodeState struct {
	rec             store.NodeRecord
	online          bool
	lastSeenAt      int64
	lastSeenTime    time.Time
	lastPersisted   time.Time
	latencyMs       int64
	host            *protocol.HostInfo
	metrics         *protocol.Metrics
	runtime         *protocol.RuntimeSnapshot
	updateStatus    *protocol.AgentUpdateStatus
	uptime24h       *float64
	uptimeUpdatedAt time.Time
	activeAlerts    []string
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

	var updateStatusCopy *protocol.AgentUpdateStatus
	if n.updateStatus != nil {
		u := *n.updateStatus
		updateStatusCopy = &u
	}

	var uptimeCopy *float64
	if n.uptime24h != nil {
		v := *n.uptime24h
		uptimeCopy = &v
	}

	return protocol.NodeView{
		ID:               n.rec.ID,
		Name:             n.rec.Name,
		Region:           n.rec.Region,
		Tags:             n.rec.Tags,
		AccentColor:      n.rec.AccentColor,
		Provider:         n.rec.Provider,
		Price:            n.rec.Price,
		Currency:         n.rec.Currency,
		BillingCycle:     n.rec.BillingCycle,
		ExpiresAt:        n.rec.ExpiresAt,
		Notes:            n.rec.Notes,
		Online:           n.online,
		LastSeenAt:       n.lastSeenAt,
		LatencyMs:        n.latencyMs,
		Host:             hostCopy,
		Metrics:          metricsCopy,
		UpdateStatus:     updateStatusCopy,
		Uptime24hPercent: uptimeCopy,
		ActiveAlerts:     alertsCopy,
	}
}

type agentConn struct {
	conn      *websocket.Conn
	send      chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

func newAgentConn(conn *websocket.Conn) *agentConn {
	return &agentConn{
		conn: conn,
		send: make(chan []byte, agentSendQueueCap),
		done: make(chan struct{}),
	}
}

func (a *agentConn) stop() {
	a.closeOnce.Do(func() {
		close(a.done)
	})
}

func (a *agentConn) enqueue(data []byte) bool {
	select {
	case <-a.done:
		return false
	default:
	}
	select {
	case a.send <- data:
		return true
	case <-a.done:
		return false
	default:
		return false
	}
}

func (a *agentConn) writerLoop() {
	ticker := time.NewTicker(agentPingInterval)
	defer func() {
		ticker.Stop()
		a.stop()
		_ = a.conn.Close()
	}()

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
		case data := <-a.send:
			_ = a.conn.SetWriteDeadline(time.Now().Add(agentWriteWait))
			if err := a.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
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

	mu            sync.RWMutex
	masterVersion string
	nodes         map[string]*nodeState
	agents        map[string]*agentConn
	uiClients     map[*websocket.Conn]*uiClient
	alertEngine   *alerts.Engine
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

// SetMasterVersion records the running master server version for UI snapshots and agent updates.
func (h *Hub) SetMasterVersion(v string) {
	h.mu.Lock()
	h.masterVersion = v
	h.mu.Unlock()
}

// SetAlertEngine attaches an optional alert evaluator to the hub.
func (h *Hub) SetAlertEngine(engine *alerts.Engine) {
	h.mu.Lock()
	h.alertEngine = engine
	h.mu.Unlock()
}

// LoadNodes populates the hub's in-memory node map from SQLite and seeds cached 24h uptime.
func (h *Hub) LoadNodes(ctx context.Context) error {
	recs, err := h.st.ListNodes(ctx)
	if err != nil {
		return err
	}

	h.mu.Lock()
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
	h.mu.Unlock()

	now := time.Now()
	nowUnix := now.Unix()
	for _, rec := range recs {
		pct, hasData, err := h.st.NodeUptime24h(ctx, rec.ID, nowUnix)
		if err != nil {
			continue
		}
		h.mu.Lock()
		if st, ok := h.nodes[rec.ID]; ok {
			if hasData {
				v := pct
				st.uptime24h = &v
			} else {
				st.uptime24h = nil
			}
			st.uptimeUpdatedAt = now
		}
		h.mu.Unlock()
	}
	return nil
}

// RegisterAgent registers an active WebSocket connection for nodeID.
// It enforces the 200-agent cap, closes any prior connection for the same nodeID,
// and starts the writer/ping loop to serialize all WS writes and measure RTT.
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

	go ac.writerLoop()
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

func cloneRuntimeSnapshot(src *protocol.RuntimeSnapshot) *protocol.RuntimeSnapshot {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.Processes) > 0 {
		cp.Processes = make([]protocol.ProcessInfo, len(src.Processes))
		copy(cp.Processes, src.Processes)
	}
	if len(src.Services) > 0 {
		cp.Services = make([]protocol.ServiceInfo, len(src.Services))
		copy(cp.Services, src.Services)
	}
	if len(src.Containers) > 0 {
		cp.Containers = make([]protocol.ContainerInfo, len(src.Containers))
		copy(cp.Containers, src.Containers)
	}
	return &cp
}

// HandleAgentMessage updates live state for nodeID, evaluates alerts, broadcasts updates
// to UI clients, and persists host metadata and throttled metric samples to SQLite using
// the Master clock timestamp. Runtime and update_status frames are kept in RAM only.
func (h *Hub) HandleAgentMessage(ctx context.Context, nodeID string, msg protocol.AgentMessage, now time.Time) {
	masterTS := now.Unix()

	if msg.Type == "runtime" {
		h.mu.Lock()
		if st, ok := h.nodes[nodeID]; ok {
			st.online = true
			st.lastSeenAt = masterTS
			st.lastSeenTime = now
			st.rec.LastSeenAt = masterTS
			st.runtime = cloneRuntimeSnapshot(msg.Runtime)
		}
		h.mu.Unlock()
		return
	}

	if msg.Type == "update_status" {
		var statusCopy *protocol.AgentUpdateStatus
		var found bool
		h.mu.Lock()
		if st, ok := h.nodes[nodeID]; ok {
			found = true
			st.online = true
			st.lastSeenAt = masterTS
			st.lastSeenTime = now
			st.rec.LastSeenAt = masterTS
			if msg.UpdateStatus != nil {
				u := *msg.UpdateStatus
				st.updateStatus = &u
				uCopy := u
				statusCopy = &uCopy
			}
		}
		h.mu.Unlock()
		if found && statusCopy != nil {
			h.broadcast(protocol.UIMessage{
				Type:         "agent_update_status",
				NodeID:       nodeID,
				UpdateStatus: statusCopy,
			})
		}
		return
	}

	var (
		view                protocol.NodeView
		shouldPersist       bool
		shouldRefreshUptime bool
		hostToSave          *protocol.HostInfo
		latencyMs           int64
		found               bool
		engine              *alerts.Engine
	)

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
		if st.uptimeUpdatedAt.IsZero() || now.Sub(st.uptimeUpdatedAt) >= uptimeRefreshInterval {
			shouldRefreshUptime = true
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

	if shouldRefreshUptime {
		if pct, hasData, err := h.st.NodeUptime24h(ctx, nodeID, masterTS); err == nil {
			h.mu.Lock()
			if st, ok := h.nodes[nodeID]; ok {
				if hasData {
					v := pct
					st.uptime24h = &v
				} else {
					st.uptime24h = nil
				}
				st.uptimeUpdatedAt = now
			}
			h.mu.Unlock()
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

// RemoveNode removes nodeID from the hub's in-memory state, closes any active agent
// connection without firing an offline alert, and clears alert engine state for nodeID.
func (h *Hub) RemoveNode(nodeID string) {
	h.mu.Lock()
	engine := h.alertEngine
	ac := h.agents[nodeID]
	delete(h.agents, nodeID)
	delete(h.nodes, nodeID)
	h.mu.Unlock()

	if ac != nil {
		ac.stop()
		_ = ac.conn.Close()
	}
	if engine != nil {
		engine.RemoveNode(nodeID)
	}
}

// GetNodeRuntime returns a copy of the latest in-memory RuntimeSnapshot for nodeID.
func (h *Hub) GetNodeRuntime(nodeID string) (*protocol.RuntimeSnapshot, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	st, ok := h.nodes[nodeID]
	if !ok || st.runtime == nil {
		return nil, false
	}
	return cloneRuntimeSnapshot(st.runtime), true
}

func newCommandID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}

// SendAgentCommand queues a MasterCommand onto the active WebSocket writer for nodeID.
func (h *Hub) SendAgentCommand(nodeID string, cmd protocol.MasterCommand) error {
	data, err := json.Marshal(cmd)
	if err != nil {
		return err
	}

	h.mu.RLock()
	_, nodeExists := h.nodes[nodeID]
	ac := h.agents[nodeID]
	h.mu.RUnlock()

	if !nodeExists {
		return ErrNodeNotFound
	}
	if ac == nil {
		return ErrAgentOffline
	}
	if !ac.enqueue(data) {
		return ErrAgentOffline
	}
	return nil
}

// TriggerAgentUpdate sends a self_update command to nodeID targeting the master's version.
func (h *Hub) TriggerAgentUpdate(nodeID string) error {
	h.mu.RLock()
	targetVersion := h.masterVersion
	_, nodeExists := h.nodes[nodeID]
	ac := h.agents[nodeID]
	h.mu.RUnlock()

	if !nodeExists {
		return ErrNodeNotFound
	}
	if !protocol.IsValidReleaseTag(targetVersion) {
		return ErrInvalidTargetVersion
	}
	if ac == nil {
		return ErrAgentOffline
	}

	cmd := protocol.MasterCommand{
		Type:          "command",
		ID:            newCommandID(),
		Action:        "self_update",
		TargetVersion: targetVersion,
	}
	return h.SendAgentCommand(nodeID, cmd)
}

// TriggerUpdateAllAgents dispatches self_update commands staggered 2s apart in a background
// goroutine to all connected agents whose reported version is older than MasterVersion.
func (h *Hub) TriggerUpdateAllAgents() ([]string, error) {
	h.mu.RLock()
	targetVersion := h.masterVersion
	if !protocol.IsValidReleaseTag(targetVersion) {
		h.mu.RUnlock()
		return nil, ErrInvalidTargetVersion
	}

	var targets []string
	for id, ac := range h.agents {
		if ac == nil {
			continue
		}
		st, ok := h.nodes[id]
		if !ok {
			continue
		}
		if st.host != nil && st.host.AgentVersion != "" && protocol.CompareSemver(st.host.AgentVersion, targetVersion) >= 0 {
			continue
		}
		targets = append(targets, id)
	}
	h.mu.RUnlock()

	sort.Strings(targets)
	if len(targets) == 0 {
		return []string{}, nil
	}

	go func(ids []string) {
		for i, id := range ids {
			if i > 0 {
				time.Sleep(2 * time.Second)
			}
			if err := h.TriggerAgentUpdate(id); err != nil {
				log.Printf("hub: staggered agent update (%s): %v", id, err)
			}
		}
	}(targets)

	return targets, nil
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
	h.mu.RLock()
	mv := h.masterVersion
	h.mu.RUnlock()

	snapData, err := json.Marshal(protocol.UIMessage{
		Type:          "snapshot",
		MasterVersion: mv,
		Nodes:         snap,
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
