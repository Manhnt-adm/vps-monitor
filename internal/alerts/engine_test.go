package alerts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

type mockNotifier struct {
	mu       sync.Mutex
	messages []string
	err      error
}

func (m *mockNotifier) Send(_ context.Context, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.messages = append(m.messages, text)
	return nil
}

func (m *mockNotifier) Messages() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.messages))
	copy(out, m.messages)
	return out
}

func waitForMessages(t *testing.T, m *mockNotifier, want int) []string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		msgs := m.Messages()
		if len(msgs) >= want {
			return msgs
		}
		time.Sleep(5 * time.Millisecond)
	}
	msgs := m.Messages()
	t.Fatalf("timed out waiting for %d telegram messages, got %d (%v)", want, len(msgs), msgs)
	return nil
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.CreateNode(context.Background(), "node-1", "vps-hanoi", "VN", "prod", "hash-1", 1700000000); err != nil {
		t.Fatalf("create test node: %v", err)
	}
	return st
}

func TestAlertEngine_SustainCooldownAndRecovery(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	var eventsMu sync.Mutex
	var events []protocol.AlertEvent
	eng := NewEngine(st, func(ev protocol.AlertEvent) {
		eventsMu.Lock()
		events = append(events, ev)
		eventsMu.Unlock()
	})
	t.Cleanup(eng.Close)

	mockTG := &mockNotifier{}
	eng.SetNotifierFactory(func(_, _ string) Notifier {
		return mockTG
	})

	cfg := DefaultAlertConfig()
	cfg.TelegramEnabled = true
	cfg.TelegramBotToken = "secret-token-123"
	cfg.TelegramChatID = "999999"
	if err := eng.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// Verify masked/empty token preservation on subsequent SaveConfig.
	cfgMasked := cfg
	cfgMasked.TelegramBotToken = "***"
	cfgMasked.CPUThreshold = 90
	if err := eng.SaveConfig(ctx, cfgMasked); err != nil {
		t.Fatalf("SaveConfig masked: %v", err)
	}
	loaded, err := eng.LoadConfig(ctx)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if loaded.TelegramBotToken != "secret-token-123" {
		t.Fatalf("expected preserved bot token, got %q", loaded.TelegramBotToken)
	}

	baseTime := time.Unix(1700000000, 0)
	highCPU := protocol.NodeView{
		ID:     "node-1",
		Name:   "vps-hanoi",
		Online: true,
		Host: &protocol.HostInfo{
			CPUCores:       2,
			MemTotalBytes:  2000,
			DiskTotalBytes: 2000,
			SwapTotalBytes: 1000,
		},
		Metrics: &protocol.Metrics{
			CPUPercent:    94,
			MemUsedBytes:  500,
			DiskUsedBytes: 500,
			SwapUsedBytes: 100,
		},
	}

	// 1. Brief spike < 30s does not fire.
	if active := eng.EvaluateNode(ctx, highCPU, baseTime); len(active) != 0 {
		t.Fatalf("expected no active alerts at t=0s, got %v", active)
	}
	if active := eng.EvaluateNode(ctx, highCPU, baseTime.Add(20*time.Second)); len(active) != 0 {
		t.Fatalf("expected no active alerts at t=20s, got %v", active)
	}
	if msgs := mockTG.Messages(); len(msgs) != 0 {
		t.Fatalf("expected 0 telegram messages during sustain window, got %d", len(msgs))
	}

	// 2. Sustained >= 30s fires 1 alert and populates ActiveAlerts.
	active := eng.EvaluateNode(ctx, highCPU, baseTime.Add(30*time.Second))
	if len(active) != 1 || active[0] != "CPU cao (94%)" {
		t.Fatalf("expected [CPU cao (94%%)], got %v", active)
	}
	waitForMessages(t, mockTG, 1)

	// 3. Repeat within 15m cooldown does not re-send, keeps ActiveAlerts.
	active = eng.EvaluateNode(ctx, highCPU, baseTime.Add(5*time.Minute))
	if len(active) != 1 || active[0] != "CPU cao (94%)" {
		t.Fatalf("expected [CPU cao (94%%)] during cooldown, got %v", active)
	}
	if msgs := mockTG.Messages(); len(msgs) != 1 {
		t.Fatalf("expected still 1 telegram alert during cooldown, got %d", len(msgs))
	}

	// 4. Drop below threshold sends 1 recovery notification and clears ActiveAlerts.
	normalCPU := highCPU
	normalMetrics := *highCPU.Metrics
	normalMetrics.CPUPercent = 45
	normalCPU.Metrics = &normalMetrics

	active = eng.EvaluateNode(ctx, normalCPU, baseTime.Add(6*time.Minute))
	if len(active) != 0 {
		t.Fatalf("expected 0 active alerts after recovery, got %v", active)
	}
	msgs := waitForMessages(t, mockTG, 2)
	if !strings.Contains(msgs[1], "Khôi phục") {
		t.Fatalf("expected recovery message, got %q", msgs[1])
	}

	// Verify DB persistence & onEvent callback.
	dbEvents, err := st.ListAlertEvents(ctx, 10)
	if err != nil {
		t.Fatalf("ListAlertEvents: %v", err)
	}
	if len(dbEvents) != 2 {
		t.Fatalf("expected 2 persisted alert events, got %d", len(dbEvents))
	}
	if !dbEvents[0].Resolved || dbEvents[1].Resolved {
		t.Fatalf("expected newest event resolved=true and older resolved=false, got %+v", dbEvents)
	}
	eventsMu.Lock()
	eventCount := len(events)
	eventsMu.Unlock()
	if eventCount != 2 {
		t.Fatalf("expected 2 onEvent callbacks, got %d", eventCount)
	}

	// 5. TestTelegram uses configured credentials.
	if err := eng.TestTelegram(ctx); err != nil {
		t.Fatalf("TestTelegram: %v", err)
	}
	if msgs := mockTG.Messages(); len(msgs) != 3 {
		t.Fatalf("expected 3 telegram messages after TestTelegram, got %d", len(msgs))
	}
}

func TestAlertEngine_OfflineAndRenewal(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	eng := NewEngine(st, nil)
	t.Cleanup(eng.Close)
	mockTG := &mockNotifier{}
	eng.SetNotifierFactory(func(_, _ string) Notifier { return mockTG })

	cfg := DefaultAlertConfig()
	cfg.TelegramEnabled = true
	cfg.TelegramBotToken = "tok"
	cfg.TelegramChatID = "chat"
	cfg.SustainSec = 0 // immediate for RAM/Disk/Swap check below
	if err := eng.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	now := time.Unix(1700000000, 0)

	// Offline transition + Renewal warning (3 days remaining).
	offlineNode := protocol.NodeView{
		ID:        "node-1",
		Name:      "vps-hanoi",
		Online:    false,
		ExpiresAt: now.Unix() + 3*86400,
	}
	active := eng.EvaluateNode(ctx, offlineNode, now)
	if len(active) != 2 {
		t.Fatalf("expected 2 active alerts (offline + renewal), got %v", active)
	}
	if active[0] != "Máy ngoại tuyến" || active[1] != "Sắp hết hạn trong 3 ngày" {
		t.Fatalf("unexpected active alert labels: %v", active)
	}
	waitForMessages(t, mockTG, 2)

	// Node comes back online with high RAM/Disk/Swap and renewal renewed (> 7 days).
	onlineNode := protocol.NodeView{
		ID:        "node-1",
		Name:      "vps-hanoi",
		Online:    true,
		ExpiresAt: now.Unix() + 30*86400,
		Host: &protocol.HostInfo{
			MemTotalBytes:  1000,
			DiskTotalBytes: 1000,
			SwapTotalBytes: 1000,
		},
		Metrics: &protocol.Metrics{
			CPUPercent:    10,
			MemUsedBytes:  890, // 89%
			DiskUsedBytes: 910, // 91%
			SwapUsedBytes: 880, // 88%
		},
	}
	active = eng.EvaluateNode(ctx, onlineNode, now.Add(1*time.Minute))
	if len(active) != 3 {
		t.Fatalf("expected 3 active resource alerts, got %v", active)
	}
	want := []string{"RAM cao (89%)", "Ổ đĩa cao (91%)", "Swap cao (88%)"}
	for i := range want {
		if active[i] != want[i] {
			t.Fatalf("active[%d] = %q, want %q", i, active[i], want[i])
		}
	}
}

func TestTelegramNotifier_Send(t *testing.T) {
	var gotPath string
	var gotBody struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)

		if strings.Contains(gotBody.Text, "fail") {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"ok":false,"description":"bad gateway"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	notifier := NewTelegramNotifier("123:ABC", "-100456", srv.Client())
	notifier.SetBaseURL(srv.URL)

	ctx := context.Background()
	if err := notifier.Send(ctx, "hello vps"); err != nil {
		t.Fatalf("Send success failed: %v", err)
	}
	if gotPath != "/bot123:ABC/sendMessage" {
		t.Fatalf("unexpected path %q", gotPath)
	}
	if gotBody.ChatID != "-100456" || gotBody.Text != "hello vps" {
		t.Fatalf("unexpected JSON payload: %+v", gotBody)
	}

	if err := notifier.Send(ctx, "please fail"); err == nil {
		t.Fatalf("expected error on non-200 response")
	}
}

type blockingNotifier struct {
	startedCh chan struct{}
	releaseCh chan struct{}
	once      sync.Once
	mu        sync.Mutex
	messages  []string
}

func (b *blockingNotifier) Send(ctx context.Context, text string) error {
	b.once.Do(func() { close(b.startedCh) })
	select {
	case <-b.releaseCh:
	case <-ctx.Done():
		return ctx.Err()
	}
	b.mu.Lock()
	b.messages = append(b.messages, text)
	b.mu.Unlock()
	return nil
}

func TestAlertEngine_AsyncNonBlockingTelegram(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	eng := NewEngine(st, nil)
	t.Cleanup(eng.Close)

	bn := &blockingNotifier{
		startedCh: make(chan struct{}),
		releaseCh: make(chan struct{}),
	}
	eng.SetNotifierFactory(func(_, _ string) Notifier { return bn })

	cfg := DefaultAlertConfig()
	cfg.TelegramEnabled = true
	cfg.TelegramBotToken = "tok"
	cfg.TelegramChatID = "chat"
	if err := eng.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	now := time.Unix(1700000000, 0)
	offlineNode := protocol.NodeView{ID: "node-1", Name: "vps-hanoi", Online: false}

	// EvaluateNode must return immediately even when Telegram Send blocks,
	// and must not block even when queuing more than channel capacity (64).
	start := time.Now()
	for i := 0; i < 80; i++ {
		n := offlineNode
		n.ID = "node-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
		eng.EvaluateNode(ctx, n, now)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("EvaluateNode blocked for %v; expected non-blocking async dispatch", elapsed)
	}

	select {
	case <-bn.startedCh:
	case <-time.After(1 * time.Second):
		t.Fatal("background worker did not start sending")
	}

	close(bn.releaseCh)
	eng.Close()

	bn.mu.Lock()
	delivered := len(bn.messages)
	bn.mu.Unlock()
	if delivered == 0 {
		t.Fatal("expected at least 1 message delivered after unblocking")
	}
}

func TestAlertEngine_RemoveNode(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	eng := NewEngine(st, nil)
	t.Cleanup(eng.Close)

	mockTG := &mockNotifier{}
	eng.SetNotifierFactory(func(_, _ string) Notifier { return mockTG })

	cfg := DefaultAlertConfig()
	cfg.TelegramEnabled = true
	cfg.TelegramBotToken = "tok"
	cfg.TelegramChatID = "chat"
	if err := eng.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	t0 := time.Unix(1700000000, 0)
	eng.EvaluateNode(ctx, protocol.NodeView{ID: "node-1", Name: "vps-hanoi", Online: false}, t0)
	waitForMessages(t, mockTG, 1)

	// Removing node clears tracked state: coming online should NOT send recovery,
	// and going offline again within cooldown should fire a new alert.
	eng.RemoveNode("node-1")

	eng.EvaluateNode(ctx, protocol.NodeView{ID: "node-1", Name: "vps-hanoi", Online: true}, t0.Add(time.Minute))
	time.Sleep(30 * time.Millisecond)
	if msgs := mockTG.Messages(); len(msgs) != 1 {
		t.Fatalf("expected no recovery message after RemoveNode, got %v", msgs)
	}

	eng.EvaluateNode(ctx, protocol.NodeView{ID: "node-1", Name: "vps-hanoi", Online: false}, t0.Add(2*time.Minute))
	waitForMessages(t, mockTG, 2)
}

func TestAlertEngine_EvaluateRenewalAllOfflineNode(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	eng := NewEngine(st, nil)
	t.Cleanup(eng.Close)

	mockTG := &mockNotifier{}
	eng.SetNotifierFactory(func(_, _ string) Notifier { return mockTG })

	cfg := DefaultAlertConfig()
	cfg.TelegramEnabled = true
	cfg.TelegramBotToken = "tok"
	cfg.TelegramChatID = "chat"
	cfg.RenewalWarnDays = 7
	if err := eng.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	offlineExpiring := protocol.NodeView{
		ID:        "node-1",
		Name:      "vps-hanoi",
		Online:    false,
		ExpiresAt: time.Now().Add(48 * time.Hour).Unix(),
	}

	eng.EvaluateRenewalAll(ctx, []protocol.NodeView{offlineExpiring})
	msgs := waitForMessages(t, mockTG, 1)
	if !strings.Contains(msgs[0], "Sắp hết hạn") {
		t.Fatalf("expected renewal warning message, got %q", msgs[0])
	}

	// Verify only renewal event was persisted (not offline event).
	events, err := st.ListAlertEvents(ctx, 10)
	if err != nil {
		t.Fatalf("ListAlertEvents: %v", err)
	}
	if len(events) != 1 || events[0].Kind != "renewal" {
		t.Fatalf("expected 1 renewal alert event, got %+v", events)
	}

	// Second call within cooldown should not re-send.
	eng.EvaluateRenewalAll(ctx, []protocol.NodeView{offlineExpiring})
	time.Sleep(30 * time.Millisecond)
	if got := len(mockTG.Messages()); got != 1 {
		t.Fatalf("expected cooldown to suppress duplicate renewal alert, got %d", got)
	}
}

func TestAlertEngine_TokenClearVsMasked(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	eng := NewEngine(st, nil)
	t.Cleanup(eng.Close)

	cfg := DefaultAlertConfig()
	cfg.TelegramEnabled = true
	cfg.TelegramBotToken = "real-secret-token"
	cfg.TelegramChatID = "12345"
	if err := eng.SaveConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveConfig initial: %v", err)
	}

	// Masked token "***" must preserve existing token.
	cfgMasked := cfg
	cfgMasked.TelegramBotToken = "***"
	if err := eng.SaveConfig(ctx, cfgMasked); err != nil {
		t.Fatalf("SaveConfig masked: %v", err)
	}
	loaded, err := eng.LoadConfig(ctx)
	if err != nil {
		t.Fatalf("LoadConfig after masked: %v", err)
	}
	if loaded.TelegramBotToken != "real-secret-token" {
		t.Fatalf("expected preserved token, got %q", loaded.TelegramBotToken)
	}

	// Empty token "" must clear existing token.
	cfgCleared := cfg
	cfgCleared.TelegramBotToken = ""
	if err := eng.SaveConfig(ctx, cfgCleared); err != nil {
		t.Fatalf("SaveConfig clear: %v", err)
	}
	loaded, err = eng.LoadConfig(ctx)
	if err != nil {
		t.Fatalf("LoadConfig after clear: %v", err)
	}
	if loaded.TelegramBotToken != "" {
		t.Fatalf("expected cleared token \"\", got %q", loaded.TelegramBotToken)
	}
}
