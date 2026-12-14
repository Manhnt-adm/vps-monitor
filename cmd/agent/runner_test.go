package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/protocol"
)

type stubCollector struct{}

func (s *stubCollector) HostInfo(agentVersion string) (protocol.HostInfo, error) {
	return protocol.HostInfo{
		OS:             "linux",
		Arch:           "arm64",
		Hostname:       "test-vps",
		CPUCores:       1,
		MemTotalBytes:  1024 * 1024 * 1024,
		SwapTotalBytes: 512 * 1024 * 1024,
		DiskTotalBytes: 20 * 1024 * 1024 * 1024,
		AgentVersion:   agentVersion,
	}, nil
}

func (s *stubCollector) Sample() (protocol.Metrics, error) {
	return protocol.Metrics{
		CPUPercent:    12.5,
		MemUsedBytes:  256 * 1024 * 1024,
		SwapUsedBytes: 0,
		DiskUsedBytes: 2 * 1024 * 1024 * 1024,
		Load1:         0.15,
		Load5:         0.10,
		Load15:        0.05,
		NetRxBps:      1024,
		NetTxBps:      2048,
		NetRxTotal:    100000,
		NetTxTotal:    200000,
		UptimeSec:     3600,
	}, nil
}

func (s *stubCollector) CollectRuntime(ctx context.Context) (protocol.RuntimeSnapshot, error) {
	return protocol.RuntimeSnapshot{
		CollectedAt: time.Now().Unix(),
		Capabilities: protocol.RuntimeCapabilities{
			Processes: true,
		},
		Processes: []protocol.ProcessInfo{
			{PID: 1, Name: "init", State: "S", CPUPercent: 0.1, MemBytes: 1024 * 1024, MemPercent: 0.1, Cmdline: "/sbin/init"},
		},
	}, nil
}

func TestNormalizeWSURL(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "https without trailing slash",
			input: "https://status.example.com",
			want:  "wss://status.example.com/api/agent/ws",
		},
		{
			name:  "https with trailing slash",
			input: "https://status.example.com/",
			want:  "wss://status.example.com/api/agent/ws",
		},
		{
			name:  "http with host and port",
			input: "http://127.0.0.1:8080",
			want:  "ws://127.0.0.1:8080/api/agent/ws",
		},
		{
			name:  "wss scheme preserved",
			input: "wss://status.example.com",
			want:  "wss://status.example.com/api/agent/ws",
		},
		{
			name:  "ws scheme with full path preserved",
			input: "ws://127.0.0.1:8080/api/agent/ws",
			want:  "ws://127.0.0.1:8080/api/agent/ws",
		},
		{
			name:    "empty url returns error",
			input:   "",
			wantErr: true,
		},
		{
			name:    "unsupported scheme returns error",
			input:   "ftp://example.com",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeWSURL(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NormalizeWSURL(%q) expected error, got %q", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeWSURL(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeWSURL(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestNextBackoff(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: -1, want: 1 * time.Second},
		{attempt: 0, want: 1 * time.Second},
		{attempt: 1, want: 2 * time.Second},
		{attempt: 2, want: 4 * time.Second},
		{attempt: 3, want: 8 * time.Second},
		{attempt: 4, want: 16 * time.Second},
		{attempt: 5, want: 30 * time.Second},
		{attempt: 6, want: 30 * time.Second},
		{attempt: 20, want: 30 * time.Second},
	}

	for _, tc := range tests {
		got := NextBackoff(tc.attempt)
		if got != tc.want {
			t.Errorf("NextBackoff(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}

func TestAgentRun_StreamsMetricsAndReconnects(t *testing.T) {
	const testToken = "secret-agent-token-123"

	var (
		mu          sync.Mutex
		connCount   int
		authHeaders []string
		received    []protocol.AgentMessage
	)

	secondConnMsg := make(chan struct{})
	var secondOnce sync.Once

	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/ws" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		mu.Lock()
		connCount++
		curConn := connCount
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		mu.Unlock()

		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Logf("upgrade error: %v", err)
			return
		}
		defer conn.Close()

		for {
			var msg protocol.AgentMessage
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			mu.Lock()
			received = append(received, msg)
			mu.Unlock()

			if curConn == 1 {
				// Drop the first connection after receiving the initial frame to trigger reconnect.
				return
			}
			if curConn >= 2 {
				secondOnce.Do(func() { close(secondConnMsg) })
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- Run(ctx, Config{
			MasterURL: srv.URL,
			Token:     testToken,
			Version:   "v1.0.0-test",
			Interval:  25 * time.Millisecond,
		}, &stubCollector{})
	}()

	select {
	case <-secondConnMsg:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for agent to reconnect and send metrics")
	}

	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Run() returned unexpected error on context cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Run() to stop after context cancel")
	}

	mu.Lock()
	defer mu.Unlock()

	if connCount < 2 {
		t.Fatalf("expected at least 2 connections (initial + reconnect), got %d", connCount)
	}
	for i, auth := range authHeaders {
		if auth != "Bearer "+testToken {
			t.Errorf("connection %d Authorization = %q, want %q", i+1, auth, "Bearer "+testToken)
		}
	}
	if len(received) < 2 {
		t.Fatalf("expected at least 2 received messages, got %d", len(received))
	}
	for i, m := range received[:2] {
		if err := m.Validate(); err != nil {
			t.Errorf("message %d failed Validate(): %v", i, err)
		}
		if m.Host == nil {
			t.Errorf("message %d expected Host info on connect, got nil", i)
		} else if m.Host.AgentVersion != "v1.0.0-test" {
			t.Errorf("message %d AgentVersion = %q, want %q", i, m.Host.AgentVersion, "v1.0.0-test")
		}
		if m.Metrics == nil {
			t.Errorf("message %d expected Metrics, got nil", i)
		}
	}
}

func TestAgentRun_SlowBackoffOn401(t *testing.T) {
	var attempts atomic.Int32
	firstAttempt := make(chan struct{})
	var once sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		once.Do(func() { close(firstAttempt) })
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()

	wsURL, err := NormalizeWSURL(srv.URL)
	if err != nil {
		t.Fatalf("NormalizeWSURL() error: %v", err)
	}

	// Direct streamSession check: HTTP 401 must surface ErrUnauthorized.
	err = streamSession(context.Background(), wsURL, Config{
		MasterURL: srv.URL,
		Token:     "bad-token",
		Version:   "v2.0.0-test",
		Interval:  50 * time.Millisecond,
	}, &stubCollector{})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("streamSession() error = %v, want errors.Is(_, ErrUnauthorized)", err)
	}

	// Backoff check: ErrUnauthorized uses slow 5m backoff; other errors use <= maxBackoff*1.2.
	if got := backoffForError(ErrUnauthorized, 0); got != 5*time.Minute {
		t.Fatalf("backoffForError(ErrUnauthorized) = %v, want 5m", got)
	}
	if got := backoffForError(errors.New("transient"), 0); got > 2*time.Second {
		t.Fatalf("backoffForError(transient) = %v, want <= 2s", got)
	}

	// Run loop check: after first 401, agent must sleep in 5m backoff and NOT hammer the server.
	attempts.Store(0)
	firstAttempt = make(chan struct{})
	once = sync.Once{}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{
			MasterURL: srv.URL,
			Token:     "bad-token",
			Version:   "v2.0.0-test",
			Interval:  20 * time.Millisecond,
		}, &stubCollector{})
	}()

	select {
	case <-firstAttempt:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first 401 dial attempt")
	}

	// Wait long enough that a 1s/2s or tight loop would have retried if slow backoff wasn't used,
	// while keeping the test fast.
	time.Sleep(150 * time.Millisecond)
	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected exactly 1 dial attempt during 5m backoff window, got %d", got)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() returned unexpected error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Run() to exit on cancel")
	}
}

func TestAgentRun_RespondsToServerPingWithPong(t *testing.T) {
	pongReceived := make(chan string, 1)
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		conn.SetPongHandler(func(appData string) error {
			select {
			case pongReceived <- appData:
			default:
			}
			return nil
		})

		// Read first frame so session is established.
		var msg protocol.AgentMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}

		// Send Ping frame to agent; agent's PingHandler must reply with Pong.
		if err := conn.WriteControl(websocket.PingMessage, []byte("rtt-probe"), time.Now().Add(time.Second)); err != nil {
			return
		}

		// Pump reads so PongHandler runs.
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{
			MasterURL: srv.URL,
			Token:     "valid-token",
			Version:   "v2.0.0-test",
			Interval:  50 * time.Millisecond,
		}, &stubCollector{})
	}()

	select {
	case payload := <-pongReceived:
		if payload != "rtt-probe" {
			t.Fatalf("pong payload = %q, want %q", payload, "rtt-probe")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Pong response from agent")
	}

	cancel()
	<-done
}

func TestAgentRun_StreamsRuntimeAndHandlesSelfUpdateCommand(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	var (
		mu             sync.Mutex
		runtimeCount   int
		updateStatuses []protocol.AgentUpdateStatus
	)
	gotRuntime := make(chan struct{}, 4)
	gotFailedUpdate := make(chan protocol.AgentUpdateStatus, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		sentCmd := false
		for {
			var msg protocol.AgentMessage
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			if err := msg.Validate(); err != nil {
				t.Errorf("invalid AgentMessage %q: %v", msg.Type, err)
			}
			mu.Lock()
			switch msg.Type {
			case "runtime":
				runtimeCount++
				select {
				case gotRuntime <- struct{}{}:
				default:
				}
			case "update_status":
				if msg.UpdateStatus != nil {
					updateStatuses = append(updateStatuses, *msg.UpdateStatus)
					if msg.UpdateStatus.State == "failed" {
						select {
						case gotFailedUpdate <- *msg.UpdateStatus:
						default:
						}
					}
				}
			}
			mu.Unlock()

			if !sentCmd {
				sentCmd = true
				// Send invalid tag so SelfUpdate fails deterministically without network access.
				_ = conn.WriteJSON(protocol.MasterCommand{
					Type:          "command",
					ID:            "cmd-1",
					Action:        "self_update",
					TargetVersion: "invalid-tag",
				})
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{
			MasterURL:       srv.URL,
			Token:           "valid-token",
			Version:         "v2.0.0",
			Interval:        40 * time.Millisecond,
			RuntimeInterval: 50 * time.Millisecond,
		}, &stubCollector{})
	}()

	// Wait for at least 2 runtime frames (initial + ticker) and the failed update_status.
	for i := 0; i < 2; i++ {
		select {
		case <-gotRuntime:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for runtime frame %d", i+1)
		}
	}

	select {
	case st := <-gotFailedUpdate:
		if st.CommandID != "cmd-1" {
			t.Errorf("update_status CommandID = %q, want %q", st.CommandID, "cmd-1")
		}
		if st.TargetVersion != "invalid-tag" {
			t.Errorf("update_status TargetVersion = %q, want %q", st.TargetVersion, "invalid-tag")
		}
		if st.Error == "" {
			t.Errorf("expected non-empty error on failed update_status")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for update_status failed frame")
	}

	cancel()
	<-done

	mu.Lock()
	defer mu.Unlock()
	if runtimeCount < 2 {
		t.Fatalf("runtimeCount = %d, want >= 2", runtimeCount)
	}
	if len(updateStatuses) == 0 {
		t.Fatal("expected at least 1 update_status frame")
	}
}
