package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/api"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/hub"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

const testAdminPassword = "test-admin-password-123"

type testEnv struct {
	st     *store.Store
	hub    *hub.Hub
	srv    *httptest.Server
	cancel context.CancelFunc
}

func setupTestEnv(t *testing.T, trustProxy, insecureDev bool) *testEnv {
	t.Helper()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	_, sessionSecret, err := auth.EnsureBootstrapAuth(ctx, st, testAdminPassword)
	if err != nil {
		cancel()
		_ = st.Close()
		t.Fatalf("EnsureBootstrapAuth: %v", err)
	}

	h := hub.New(st, 10*time.Millisecond, 2*time.Second)
	if err := h.LoadNodes(ctx); err != nil {
		cancel()
		_ = st.Close()
		t.Fatalf("hub.LoadNodes: %v", err)
	}
	go h.RunOfflineSweeper(ctx)

	limiter := auth.NewLoginLimiter(5, 15*time.Minute)
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><body>VPS Monitor</body></html>")},
	}

	router := api.NewRouter(api.Config{
		SessionSecret: sessionSecret,
		TrustProxy:    trustProxy,
		InsecureDev:   insecureDev,
	}, st, h, limiter, staticFS)

	srv := httptest.NewServer(router)
	t.Cleanup(func() {
		cancel()
		srv.Close()
		_ = st.Close()
	})

	return &testEnv{
		st:     st,
		hub:    h,
		srv:    srv,
		cancel: cancel,
	}
}

func newClientWithJar(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	return &http.Client{Jar: jar}
}

func loginClient(t *testing.T, srvURL string, client *http.Client) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"password": testAdminPassword})
	resp, err := client.Post(srvURL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, want 200", resp.StatusCode)
	}
}

func wsURL(httpURL, path string) string {
	return "ws" + strings.TrimPrefix(httpURL, "http") + path
}

func TestAuthLoginRateLimitAndCookies(t *testing.T) {
	env := setupTestEnv(t, false, false)

	// 5 wrong attempts -> 401; 6th attempt -> 429 with Retry-After.
	for i := 1; i <= 5; i++ {
		body, _ := json.Marshal(map[string]string{"password": "wrong-password"})
		resp, err := http.Post(env.srv.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i, resp.StatusCode)
		}
	}

	body, _ := json.Marshal(map[string]string{"password": "wrong-password"})
	resp6, err := http.Post(env.srv.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("attempt 6: %v", err)
	}
	_ = resp6.Body.Close()
	if resp6.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("attempt 6 status = %d, want 429", resp6.StatusCode)
	}
	if resp6.Header.Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}

	// Fresh limiter env for valid login cookie check.
	env2 := setupTestEnv(t, false, false)
	validBody, _ := json.Marshal(map[string]string{"password": testAdminPassword})
	resp, err := http.Post(env2.srv.URL+"/api/auth/login", "application/json", bytes.NewReader(validBody))
	if err != nil {
		t.Fatalf("valid login: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid login status = %d, want 200", resp.StatusCode)
	}

	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == auth.SessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatalf("expected %s cookie to be set", auth.SessionCookieName)
	}
	if !sessionCookie.HttpOnly {
		t.Fatalf("expected HttpOnly=true on session cookie")
	}
	if sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected SameSite=Strict on session cookie, got %v", sessionCookie.SameSite)
	}
	if !sessionCookie.Secure {
		t.Fatalf("expected Secure=true when InsecureDev=false")
	}

	// /api/auth/me with cookie -> 200.
	meReq, _ := http.NewRequest(http.MethodGet, env2.srv.URL+"/api/auth/me", nil)
	meReq.AddCookie(sessionCookie)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil {
		t.Fatalf("/api/auth/me: %v", err)
	}
	_ = meResp.Body.Close()
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("/api/auth/me status = %d, want 200", meResp.StatusCode)
	}

	// /api/auth/logout clears cookie.
	logoutReq, _ := http.NewRequest(http.MethodPost, env2.srv.URL+"/api/auth/logout", nil)
	logoutReq.AddCookie(sessionCookie)
	logoutResp, err := http.DefaultClient.Do(logoutReq)
	if err != nil {
		t.Fatalf("/api/auth/logout: %v", err)
	}
	_ = logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusOK && logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("/api/auth/logout status = %d, want 200 or 204", logoutResp.StatusCode)
	}

	var cleared *http.Cookie
	for _, c := range logoutResp.Cookies() {
		if c.Name == auth.SessionCookieName {
			cleared = c
			break
		}
	}
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("expected session cookie to be cleared with MaxAge < 0, got %+v", cleared)
	}
}

func TestNodeCRUDAndTokenRotation(t *testing.T) {
	env := setupTestEnv(t, false, true)
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	// POST /api/nodes -> returns 64-char raw token once.
	createPayload, _ := json.Marshal(map[string]string{
		"name":   "oracle-1",
		"region": "ap-southeast",
		"tags":   "prod,arm64",
	})
	createResp, err := client.Post(env.srv.URL+"/api/nodes", "application/json", bytes.NewReader(createPayload))
	if err != nil {
		t.Fatalf("POST /api/nodes: %v", err)
	}
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/nodes status = %d, want 201", createResp.StatusCode)
	}

	var created struct {
		Node       protocol.NodeView `json:"node"`
		AgentToken string            `json:"agent_token"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Node.ID == "" {
		t.Fatalf("expected non-empty node ID")
	}
	if len(created.AgentToken) != 64 {
		t.Fatalf("expected 64-char raw agent_token, got len=%d", len(created.AgentToken))
	}

	// GET /api/nodes never leaks token or token hash.
	listResp, err := client.Get(env.srv.URL + "/api/nodes")
	if err != nil {
		t.Fatalf("GET /api/nodes: %v", err)
	}
	var rawBuf bytes.Buffer
	_, _ = rawBuf.ReadFrom(listResp.Body)
	_ = listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/nodes status = %d, want 200", listResp.StatusCode)
	}
	bodyStr := rawBuf.String()
	tokenHash := auth.HashToken(created.AgentToken)
	if strings.Contains(bodyStr, created.AgentToken) || strings.Contains(bodyStr, tokenHash) || strings.Contains(bodyStr, "token_hash") {
		t.Fatalf("GET /api/nodes leaked token or hash: %s", bodyStr)
	}

	// PATCH /api/nodes/{id} updates metadata.
	patchPayload, _ := json.Marshal(map[string]string{
		"name":   "oracle-1-renamed",
		"region": "us-west",
		"tags":   "staging",
	})
	patchReq, _ := http.NewRequest(http.MethodPatch, env.srv.URL+"/api/nodes/"+created.Node.ID, bytes.NewReader(patchPayload))
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := client.Do(patchReq)
	if err != nil {
		t.Fatalf("PATCH /api/nodes: %v", err)
	}
	_ = patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /api/nodes status = %d, want 200", patchResp.StatusCode)
	}

	// Connect an active agent WS with the initial token.
	hdr := http.Header{"Authorization": []string{"Bearer " + created.AgentToken}}
	agentConn, _, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/agent/ws"), hdr)
	if err != nil {
		t.Fatalf("dial agent ws: %v", err)
	}
	defer agentConn.Close()

	// POST /api/nodes/{id}/rotate-token disconnects active agent WS (Review Focus #4).
	rotResp, err := client.Post(env.srv.URL+"/api/nodes/"+created.Node.ID+"/rotate-token", "application/json", nil)
	if err != nil {
		t.Fatalf("POST rotate-token: %v", err)
	}
	var rotBody struct {
		AgentToken string `json:"agent_token"`
	}
	_ = json.NewDecoder(rotResp.Body).Decode(&rotBody)
	_ = rotResp.Body.Close()
	if rotResp.StatusCode != http.StatusOK {
		t.Fatalf("rotate-token status = %d, want 200", rotResp.StatusCode)
	}
	if len(rotBody.AgentToken) != 64 || rotBody.AgentToken == created.AgentToken {
		t.Fatalf("expected new 64-char agent_token on rotation")
	}

	_ = agentConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := agentConn.ReadMessage(); err == nil {
		t.Fatalf("expected old agent WS connection to be closed after token rotation")
	}

	// Reconnect agent with new token, then DELETE node and verify WS closes + node removed.
	hdr2 := http.Header{"Authorization": []string{"Bearer " + rotBody.AgentToken}}
	agentConn2, _, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/agent/ws"), hdr2)
	if err != nil {
		t.Fatalf("dial agent ws with rotated token: %v", err)
	}
	defer agentConn2.Close()

	delReq, _ := http.NewRequest(http.MethodDelete, env.srv.URL+"/api/nodes/"+created.Node.ID, nil)
	delResp, err := client.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /api/nodes: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent && delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE status = %d, want 204 or 200", delResp.StatusCode)
	}

	_ = agentConn2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := agentConn2.ReadMessage(); err == nil {
		t.Fatalf("expected agent WS connection to be closed after node deletion")
	}

	listResp2, _ := client.Get(env.srv.URL + "/api/nodes")
	var nodes []protocol.NodeView
	_ = json.NewDecoder(listResp2.Body).Decode(&nodes)
	_ = listResp2.Body.Close()
	if len(nodes) != 0 {
		t.Fatalf("expected 0 nodes after delete, got %d", len(nodes))
	}
}

func TestAgentWSAndUIBroadcast(t *testing.T) {
	env := setupTestEnv(t, false, true)
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	// Invalid Bearer -> 401.
	badHdr := http.Header{"Authorization": []string{"Bearer invalid-token"}}
	_, badResp, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/agent/ws"), badHdr)
	if err == nil {
		t.Fatalf("expected dial with invalid bearer to fail")
	}
	if badResp == nil || badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized for invalid bearer, got %+v", badResp)
	}

	// Create a valid node.
	createPayload, _ := json.Marshal(map[string]string{"name": "vps-1", "region": "sg", "tags": "edge"})
	createResp, _ := client.Post(env.srv.URL+"/api/nodes", "application/json", bytes.NewReader(createPayload))
	var created struct {
		Node       protocol.NodeView `json:"node"`
		AgentToken string            `json:"agent_token"`
	}
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	_ = createResp.Body.Close()

	// Connect UI WS with session cookie and matching Origin.
	cookies := client.Jar.Cookies(mustParseURL(t, env.srv.URL))
	uiHdr := http.Header{
		"Origin": []string{env.srv.URL},
	}
	for _, c := range cookies {
		uiHdr.Add("Cookie", c.Name+"="+c.Value)
	}
	uiConn, _, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/ui/ws"), uiHdr)
	if err != nil {
		t.Fatalf("dial ui ws: %v", err)
	}
	defer uiConn.Close()

	// Expect initial snapshot.
	var snap protocol.UIMessage
	_ = uiConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := uiConn.ReadJSON(&snap); err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if snap.Type != "snapshot" || len(snap.Nodes) != 1 || snap.Nodes[0].Online {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Connect valid agent and stream AgentMessage.
	agentHdr := http.Header{"Authorization": []string{"Bearer " + created.AgentToken}}
	agentConn, _, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/agent/ws"), agentHdr)
	if err != nil {
		t.Fatalf("dial agent ws: %v", err)
	}

	msg := protocol.AgentMessage{
		Type: "metrics",
		TS:   time.Now().Unix(),
		Host: &protocol.HostInfo{
			OS:             "linux",
			Arch:           "amd64",
			Hostname:       "vps-1",
			CPUCores:       1,
			MemTotalBytes:  1024 * 1024 * 1024,
			DiskTotalBytes: 20 * 1024 * 1024 * 1024,
			AgentVersion:   "0.1.0",
		},
		Metrics: &protocol.Metrics{
			CPUPercent:    15.5,
			MemUsedBytes:  512 * 1024 * 1024,
			DiskUsedBytes: 5 * 1024 * 1024 * 1024,
			Load1:         0.25,
			UptimeSec:     120,
		},
	}
	if err := agentConn.WriteJSON(msg); err != nil {
		t.Fatalf("agent WriteJSON: %v", err)
	}

	// UI WS receives node_update with online: true.
	var upd protocol.UIMessage
	_ = uiConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := uiConn.ReadJSON(&upd); err != nil {
		t.Fatalf("read node_update: %v", err)
	}
	if upd.Type != "node_update" || upd.Node == nil || !upd.Node.Online || upd.Node.Metrics == nil || upd.Node.Metrics.CPUPercent != 15.5 {
		t.Fatalf("unexpected node_update: %+v", upd)
	}

	// Oversized >16KB frame closes agent WS (Review Focus #5).
	oversized := strings.Repeat("a", 17*1024)
	_ = agentConn.WriteMessage(websocket.TextMessage, []byte(oversized))
	_ = agentConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := agentConn.ReadMessage(); err == nil {
		t.Fatalf("expected agent WS to close on >16KB frame")
	}

	// Disconnect marks online: false via node_update.
	var offUpd protocol.UIMessage
	_ = uiConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := uiConn.ReadJSON(&offUpd); err != nil {
		t.Fatalf("read offline node_update: %v", err)
	}
	if offUpd.Type != "node_update" || offUpd.Node == nil || offUpd.Node.Online {
		t.Fatalf("expected online=false node_update, got %+v", offUpd)
	}
}

func TestSecurityHeadersAndOriginCheck(t *testing.T) {
	env := setupTestEnv(t, false, true)
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	resp, err := client.Get(env.srv.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	_ = resp.Body.Close()

	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want no-referrer", got)
	}
	if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
		t.Fatalf("Content-Security-Policy = %q, missing default-src 'self'", got)
	}

	// /api/ui/ws with mismatched Origin -> 403 Forbidden (Review Focus #3).
	cookies := client.Jar.Cookies(mustParseURL(t, env.srv.URL))
	evilHdr := http.Header{
		"Origin": []string{"https://evil.example"},
	}
	for _, c := range cookies {
		evilHdr.Add("Cookie", c.Name+"="+c.Value)
	}
	_, wsResp, err := websocket.DefaultDialer.Dial(wsURL(env.srv.URL, "/api/ui/ws"), evilHdr)
	if err == nil {
		t.Fatalf("expected dial with mismatched Origin to fail")
	}
	if wsResp == nil || wsResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for mismatched Origin, got %+v", wsResp)
	}
}

func TestMetricsHistoryEndpoint(t *testing.T) {
	env := setupTestEnv(t, false, true)
	client := newClientWithJar(t)
	loginClient(t, env.srv.URL, client)

	// Create node and insert sample directly in store.
	now := time.Now().Unix()
	rec, err := env.st.CreateNode(context.Background(), "node-hist", "hist-vps", "eu", "db", auth.HashToken("tok-hist"), now)
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	env.hub.UpsertNodeMeta(rec)

	err = env.st.InsertSample(context.Background(), rec.ID, now-60, protocol.Metrics{
		CPUPercent:   42.5,
		MemUsedBytes: 256 * 1024 * 1024,
		Load1:        0.5,
	})
	if err != nil {
		t.Fatalf("InsertSample: %v", err)
	}

	resp, err := client.Get(env.srv.URL + "/api/nodes/" + rec.ID + "/metrics?range=1h")
	if err != nil {
		t.Fatalf("GET metrics 1h: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET metrics 1h status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		Points []protocol.MetricPoint `json:"points"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode metrics response: %v", err)
	}
	if len(body.Points) != 1 || body.Points[0].CPUPercent != 42.5 {
		t.Fatalf("unexpected points: %+v", body.Points)
	}

	// Invalid range -> 400.
	badResp, err := client.Get(env.srv.URL + "/api/nodes/" + rec.ID + "/metrics?range=30d")
	if err != nil {
		t.Fatalf("GET metrics 30d: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET metrics 30d status = %d, want 400", badResp.StatusCode)
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	return u
}
