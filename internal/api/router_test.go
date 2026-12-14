package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/alerts"
	"github.com/martin/vps-monitor/internal/api"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/hub"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

func setupTestEnvWithVersion(t *testing.T, masterVersion string) *testEnv {
	t.Helper()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	_, sessionSecret, sessionEpoch, err := auth.EnsureBootstrapAuth(ctx, st, testAdminPassword)
	if err != nil {
		cancel()
		_ = st.Close()
		t.Fatalf("EnsureBootstrapAuth: %v", err)
	}

	h := hub.New(st, 10*time.Millisecond, 2*time.Second)
	h.SetMasterVersion(masterVersion)
	alertEngine := alerts.NewEngine(st, func(ev protocol.AlertEvent) {
		h.BroadcastAlert(ev)
	})
	h.SetAlertEngine(alertEngine)

	if err := h.LoadNodes(ctx); err != nil {
		cancel()
		alertEngine.Close()
		_ = st.Close()
		t.Fatalf("hub.LoadNodes: %v", err)
	}
	go h.RunOfflineSweeper(ctx)

	limiter := auth.NewLoginLimiter(5, 15*time.Minute)
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><body>VPS Monitor</body></html>")},
	}

	router := api.NewRouter(api.Config{
		MasterVersion: masterVersion,
		SessionSecret: sessionSecret,
		SessionEpoch:  sessionEpoch,
		InsecureDev:   true,
		AlertEngine:   alertEngine,
	}, st, h, limiter, staticFS)

	srv := httptest.NewServer(router)
	t.Cleanup(func() {
		cancel()
		srv.Close()
		alertEngine.Close()
		_ = st.Close()
	})

	return &testEnv{
		st:          st,
		hub:         h,
		alertEngine: alertEngine,
		srv:         srv,
		cancel:      cancel,
	}
}

func createNodeForTest(t *testing.T, env *testEnv, client *http.Client, name string) (string, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"name": name})
	resp, err := client.Post(env.srv.URL+"/api/nodes", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create node status = %d, want 201", resp.StatusCode)
	}
	var out struct {
		Node       protocol.NodeView `json:"node"`
		AgentToken string            `json:"agent_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode create node: %v", err)
	}
	return out.Node.ID, out.AgentToken
}

func dialUIWSForTest(t *testing.T, env *testEnv, client *http.Client) *websocket.Conn {
	t.Helper()
	parsedURL, _ := url.Parse(env.srv.URL)
	var cookieHeader string
	for _, c := range client.Jar.Cookies(parsedURL) {
		if c.Name == auth.SessionCookieName {
			cookieHeader = c.Name + "=" + c.Value
		}
	}
	hdr := http.Header{}
	hdr.Set("Origin", env.srv.URL)
	hdr.Set("Cookie", cookieHeader)

	conn, _, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/ui/ws"), hdr)
	if err != nil {
		t.Fatalf("dial UI WS: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func dialAgentWSForTest(t *testing.T, env *testEnv, token string) *websocket.Conn {
	t.Helper()
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/agent/ws"), hdr)
	if err != nil {
		t.Fatalf("dial Agent WS: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestMasterVersionEndpointsAndSnapshot(t *testing.T) {
	env := setupTestEnvWithVersion(t, "v2.1.0")
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	// 1. GET /api/health exposes master_version.
	hResp, err := http.Get(env.srv.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	defer hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want 200", hResp.StatusCode)
	}
	var healthBody struct {
		Status        string `json:"status"`
		MasterVersion string `json:"master_version"`
	}
	if err := json.NewDecoder(hResp.Body).Decode(&healthBody); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if healthBody.MasterVersion != "v2.1.0" {
		t.Fatalf("health master_version = %q, want v2.1.0", healthBody.MasterVersion)
	}

	// 2. GET /api/auth/me exposes master_version.
	meResp, err := client.Get(env.srv.URL + "/api/auth/me")
	if err != nil {
		t.Fatalf("GET /api/auth/me: %v", err)
	}
	defer meResp.Body.Close()
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/auth/me status = %d, want 200", meResp.StatusCode)
	}
	var meBody struct {
		Authenticated bool   `json:"authenticated"`
		MasterVersion string `json:"master_version"`
	}
	if err := json.NewDecoder(meResp.Body).Decode(&meBody); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if !meBody.Authenticated || meBody.MasterVersion != "v2.1.0" {
		t.Fatalf("me = %+v, want authenticated=true and master_version=v2.1.0", meBody)
	}

	// 3. UI WS initial snapshot includes master_version.
	uiConn := dialUIWSForTest(t, env, client)
	_ = uiConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var snap protocol.UIMessage
	if err := uiConn.ReadJSON(&snap); err != nil {
		t.Fatalf("read UI snapshot: %v", err)
	}
	if snap.Type != "snapshot" || snap.MasterVersion != "v2.1.0" {
		t.Fatalf("snapshot = %+v, want type=snapshot and master_version=v2.1.0", snap)
	}
}

func TestNodeRuntimeEndpoint(t *testing.T) {
	env := setupTestEnvWithVersion(t, "v2.1.0")
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	nodeID, token := createNodeForTest(t, env, client, "runtime-node")

	// Unauthenticated request -> 401.
	unauthResp, err := http.Get(env.srv.URL + "/api/nodes/" + nodeID + "/runtime")
	if err != nil {
		t.Fatalf("unauth GET runtime: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth GET runtime status = %d, want 401", unauthResp.StatusCode)
	}

	// Unknown node -> 404.
	missingResp, err := client.Get(env.srv.URL + "/api/nodes/nonexistent-node/runtime")
	if err != nil {
		t.Fatalf("GET runtime missing node: %v", err)
	}
	_ = missingResp.Body.Close()
	if missingResp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET runtime missing node status = %d, want 404", missingResp.StatusCode)
	}

	// Before runtime snapshot is sent for an existing node -> 200 with empty snapshot.
	emptyResp, err := client.Get(env.srv.URL + "/api/nodes/" + nodeID + "/runtime")
	if err != nil {
		t.Fatalf("GET runtime before data: %v", err)
	}
	var emptySnap protocol.RuntimeSnapshot
	if err := json.NewDecoder(emptyResp.Body).Decode(&emptySnap); err != nil {
		_ = emptyResp.Body.Close()
		t.Fatalf("decode empty runtime: %v", err)
	}
	_ = emptyResp.Body.Close()
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("GET runtime before data status = %d, want 200", emptyResp.StatusCode)
	}
	if len(emptySnap.Processes) != 0 || len(emptySnap.Services) != 0 {
		t.Fatalf("expected empty runtime snapshot before data, got %+v", emptySnap)
	}

	// Connect agent and send runtime frame.
	agentConn := dialAgentWSForTest(t, env, token)
	runtimeMsg := protocol.AgentMessage{
		Type: "runtime",
		TS:   time.Now().Unix(),
		Runtime: &protocol.RuntimeSnapshot{
			CollectedAt: time.Now().Unix(),
			Capabilities: protocol.RuntimeCapabilities{
				Processes: true,
				Systemd:   true,
			},
			Processes: []protocol.ProcessInfo{
				{PID: 101, Name: "nginx", State: "S", CPUPercent: 1.5, MemBytes: 2048},
			},
			Services: []protocol.ServiceInfo{
				{Name: "nginx.service", ActiveState: "active", SubState: "running"},
			},
		},
	}
	if err := agentConn.WriteJSON(runtimeMsg); err != nil {
		t.Fatalf("write runtime frame: %v", err)
	}

	// Poll briefly until hub processes the WS frame.
	deadline := time.Now().Add(2 * time.Second)
	var gotSnap protocol.RuntimeSnapshot
	for time.Now().Before(deadline) {
		resp, err := client.Get(env.srv.URL + "/api/nodes/" + nodeID + "/runtime")
		if err != nil {
			t.Fatalf("GET runtime: %v", err)
		}
		if resp.StatusCode == http.StatusOK {
			err = json.NewDecoder(resp.Body).Decode(&gotSnap)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatalf("decode runtime: %v", err)
			}
			break
		}
		_ = resp.Body.Close()
		time.Sleep(20 * time.Millisecond)
	}

	if len(gotSnap.Processes) != 1 || gotSnap.Processes[0].Name != "nginx" {
		t.Fatalf("unexpected runtime processes: %+v", gotSnap.Processes)
	}
	if len(gotSnap.Services) != 1 || gotSnap.Services[0].Name != "nginx.service" {
		t.Fatalf("unexpected runtime services: %+v", gotSnap.Services)
	}
}

func TestUpdateAgentAndUpdateAllEndpoints(t *testing.T) {
	env := setupTestEnvWithVersion(t, "v2.1.0")
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	outdatedID, outdatedToken := createNodeForTest(t, env, client, "outdated-node")
	currentID, currentToken := createNodeForTest(t, env, client, "current-node")

	// Offline node -> 409 Conflict.
	offResp, err := client.Post(env.srv.URL+"/api/nodes/"+outdatedID+"/update-agent", "application/json", nil)
	if err != nil {
		t.Fatalf("POST update-agent offline: %v", err)
	}
	_ = offResp.Body.Close()
	if offResp.StatusCode != http.StatusConflict {
		t.Fatalf("offline update-agent status = %d, want 409", offResp.StatusCode)
	}

	uiConn := dialUIWSForTest(t, env, client)
	_ = uiConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var snap protocol.UIMessage
	if err := uiConn.ReadJSON(&snap); err != nil {
		t.Fatalf("read UI snapshot: %v", err)
	}

	// Connect both agents and report their versions via metrics frames.
	outdatedConn := dialAgentWSForTest(t, env, outdatedToken)
	currentConn := dialAgentWSForTest(t, env, currentToken)

	now := time.Now().Unix()
	if err := outdatedConn.WriteJSON(protocol.AgentMessage{
		Type:    "metrics",
		TS:      now,
		Host:    &protocol.HostInfo{OS: "linux", Arch: "amd64", Hostname: "old", AgentVersion: "v2.0.0"},
		Metrics: &protocol.Metrics{CPUPercent: 10},
	}); err != nil {
		t.Fatalf("write outdated metrics: %v", err)
	}
	if err := currentConn.WriteJSON(protocol.AgentMessage{
		Type:    "metrics",
		TS:      now,
		Host:    &protocol.HostInfo{OS: "linux", Arch: "amd64", Hostname: "new", AgentVersion: "v2.1.0"},
		Metrics: &protocol.Metrics{CPUPercent: 10},
	}); err != nil {
		t.Fatalf("write current metrics: %v", err)
	}

	// Wait for hub to record host versions.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		v1, ok1 := env.hub.GetNodeView(outdatedID)
		v2, ok2 := env.hub.GetNodeView(currentID)
		if ok1 && ok2 && v1.Online && v2.Online && v1.Host != nil && v2.Host != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Trigger single agent update -> agent WS receives MasterCommand.
	updResp, err := client.Post(env.srv.URL+"/api/nodes/"+outdatedID+"/update-agent", "application/json", nil)
	if err != nil {
		t.Fatalf("POST update-agent: %v", err)
	}
	_ = updResp.Body.Close()
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("POST update-agent status = %d, want 200", updResp.StatusCode)
	}

	_ = outdatedConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var cmd protocol.MasterCommand
	if err := outdatedConn.ReadJSON(&cmd); err != nil {
		t.Fatalf("read MasterCommand on agent WS: %v", err)
	}
	if cmd.Type != "command" || cmd.Action != "self_update" || cmd.TargetVersion != "v2.1.0" || cmd.ID == "" {
		t.Fatalf("unexpected MasterCommand: %+v", cmd)
	}

	// Agent sends update_status -> UI WS receives agent_update_status.
	if err := outdatedConn.WriteJSON(protocol.AgentMessage{
		Type: "update_status",
		TS:   time.Now().Unix(),
		UpdateStatus: &protocol.AgentUpdateStatus{
			CommandID:     cmd.ID,
			TargetVersion: "v2.1.0",
			State:         "downloading",
			UpdatedAt:     time.Now().Unix(),
		},
	}); err != nil {
		t.Fatalf("write update_status: %v", err)
	}

	foundStatus := false
	_ = uiConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for !foundStatus {
		var uiMsg protocol.UIMessage
		if err := uiConn.ReadJSON(&uiMsg); err != nil {
			t.Fatalf("read UI WS waiting for agent_update_status: %v", err)
		}
		if uiMsg.Type == "agent_update_status" && uiMsg.NodeID == outdatedID {
			if uiMsg.UpdateStatus == nil || uiMsg.UpdateStatus.State != "downloading" {
				t.Fatalf("unexpected UpdateStatus payload: %+v", uiMsg)
			}
			foundStatus = true
		}
	}

	// POST /api/nodes/update-all-agents only targets outdated online agents.
	allResp, err := client.Post(env.srv.URL+"/api/nodes/update-all-agents", "application/json", nil)
	if err != nil {
		t.Fatalf("POST update-all-agents: %v", err)
	}
	defer allResp.Body.Close()
	if allResp.StatusCode != http.StatusOK {
		t.Fatalf("POST update-all-agents status = %d, want 200", allResp.StatusCode)
	}
	var allOut struct {
		OK      bool     `json:"ok"`
		NodeIDs []string `json:"node_ids"`
		Count   int      `json:"count"`
	}
	if err := json.NewDecoder(allResp.Body).Decode(&allOut); err != nil {
		t.Fatalf("decode update-all-agents: %v", err)
	}
	if !allOut.OK || allOut.Count != 1 || len(allOut.NodeIDs) != 1 || allOut.NodeIDs[0] != outdatedID {
		t.Fatalf("update-all-agents = %+v, want only [%s]", allOut, outdatedID)
	}
}

func TestDeleteOnlineNodeWithoutOfflineAlert(t *testing.T) {
	env := setupTestEnvWithVersion(t, "v2.1.0")
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	nodeID, token := createNodeForTest(t, env, client, "delete-no-alert")
	agentConn := dialAgentWSForTest(t, env, token)

	if err := agentConn.WriteJSON(protocol.AgentMessage{
		Type:    "metrics",
		TS:      time.Now().Unix(),
		Metrics: &protocol.Metrics{CPUPercent: 15},
	}); err != nil {
		t.Fatalf("write metrics: %v", err)
	}

	// Wait until node is online in Hub.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if v, ok := env.hub.GetNodeView(nodeID); ok && v.Online {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	req, _ := http.NewRequest(http.MethodDelete, env.srv.URL+"/api/nodes/"+nodeID, nil)
	delResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("DELETE node: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE node status = %d, want 204", delResp.StatusCode)
	}

	// Give any async WS close handlers a brief moment to run.
	time.Sleep(100 * time.Millisecond)

	events, err := env.st.ListAlertEvents(context.Background(), 50)
	if err != nil {
		t.Fatalf("ListAlertEvents: %v", err)
	}
	for _, ev := range events {
		if ev.NodeID == nodeID && ev.Kind == "offline" {
			t.Fatalf("unexpected offline alert recorded on node delete: %+v", ev)
		}
	}
}
