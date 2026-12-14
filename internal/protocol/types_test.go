package protocol

import (
	"encoding/json"
	"testing"
)

func TestAgentMessage_JSONRoundTrip(t *testing.T) {
	orig := AgentMessage{
		Type: "metrics",
		TS:   1765704000,
		Host: &HostInfo{
			OS:             "linux",
			Arch:           "amd64",
			Hostname:       "vps-oracle-2",
			CPUCores:       1,
			MemTotalBytes:  1030792151,
			SwapTotalBytes: 1073741824,
			DiskTotalBytes: 48318382080,
			AgentVersion:   "0.1.0",
		},
		Metrics: &Metrics{
			CPUPercent:    14.2,
			MemUsedBytes:  412000000,
			SwapUsedBytes: 12000000,
			DiskUsedBytes: 12800000000,
			Load1:         0.18,
			Load5:         0.22,
			Load15:        0.19,
			NetRxBps:      45200,
			NetTxBps:      12800,
			NetRxTotal:    982341234,
			NetTxTotal:    412341234,
			UptimeSec:     432100,
		},
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decodedMap map[string]any
	if err := json.Unmarshal(raw, &decodedMap); err != nil {
		t.Fatalf("Unmarshal to map failed: %v", err)
	}

	for _, key := range []string{"type", "ts", "host", "metrics"} {
		if _, ok := decodedMap[key]; !ok {
			t.Fatalf("missing top-level JSON key %q in %s", key, string(raw))
		}
	}

	hostMap := decodedMap["host"].(map[string]any)
	for _, key := range []string{
		"os", "arch", "hostname", "cpu_cores",
		"mem_total_bytes", "swap_total_bytes", "disk_total_bytes", "agent_version",
	} {
		if _, ok := hostMap[key]; !ok {
			t.Fatalf("missing host JSON key %q in %s", key, string(raw))
		}
	}

	metricsMap := decodedMap["metrics"].(map[string]any)
	for _, key := range []string{
		"cpu_percent", "mem_used_bytes", "swap_used_bytes", "disk_used_bytes",
		"load_1", "load_5", "load_15",
		"net_rx_bps", "net_tx_bps", "net_rx_total", "net_tx_total", "uptime_sec",
	} {
		if _, ok := metricsMap[key]; !ok {
			t.Fatalf("missing metrics JSON key %q in %s", key, string(raw))
		}
	}

	var roundTrip AgentMessage
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("Unmarshal to AgentMessage failed: %v", err)
	}
	if roundTrip.Type != orig.Type || roundTrip.TS != orig.TS {
		t.Fatalf("top-level mismatch: got %+v, want %+v", roundTrip, orig)
	}
	if roundTrip.Host == nil || *roundTrip.Host != *orig.Host {
		t.Fatalf("Host mismatch: got %+v, want %+v", roundTrip.Host, orig.Host)
	}
	if roundTrip.Metrics == nil || *roundTrip.Metrics != *orig.Metrics {
		t.Fatalf("Metrics mismatch: got %+v, want %+v", roundTrip.Metrics, orig.Metrics)
	}
}

func TestUIMessage_JSONFields(t *testing.T) {
	msg := UIMessage{
		Type: "snapshot",
		Nodes: []NodeView{
			{
				ID:         "node-1",
				Name:       "oracle-sg",
				Region:     "ap-southeast-1",
				Tags:       "prod,arm",
				Online:     true,
				LastSeenAt: 1765704000,
			},
		},
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal UIMessage failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("Unmarshal UIMessage map failed: %v", err)
	}
	if _, ok := m["nodes"]; !ok {
		t.Fatalf("expected nodes key in %s", string(raw))
	}
	if _, ok := m["node"]; ok {
		t.Fatalf("expected node key to be omitted when nil in %s", string(raw))
	}

	pt := MetricPoint{
		TS:            1765704000,
		CPUPercent:    10.5,
		CPUMax:        25.0,
		MemUsedBytes:  1024,
		SwapUsedBytes: 0,
		DiskUsedBytes: 2048,
		Load1:         0.5,
		NetRxBps:      100,
		NetTxBps:      200,
	}
	ptRaw, err := json.Marshal(pt)
	if err != nil {
		t.Fatalf("Marshal MetricPoint failed: %v", err)
	}
	var ptMap map[string]any
	if err := json.Unmarshal(ptRaw, &ptMap); err != nil {
		t.Fatalf("Unmarshal MetricPoint map failed: %v", err)
	}
	for _, key := range []string{
		"ts", "cpu_percent", "cpu_max", "mem_used_bytes",
		"swap_used_bytes", "disk_used_bytes", "load_1", "net_rx_bps", "net_tx_bps", "latency_ms",
	} {
		if _, ok := ptMap[key]; !ok {
			t.Fatalf("missing MetricPoint JSON key %q in %s", key, string(ptRaw))
		}
	}
}

func TestProtocolV2_NodeViewAndAlertsJSON(t *testing.T) {
	node := NodeView{
		ID:           "node-v2",
		Name:         "Singapore-01",
		Region:       "ap-southeast-1",
		Tags:         "prod,kvm",
		Online:       true,
		LastSeenAt:   1765704000,
		AccentColor:  "emerald",
		Provider:     "Hetzner",
		Price:        4.5,
		Currency:     "EUR",
		BillingCycle: "monthly",
		ExpiresAt:    1797240000,
		Notes:        "Primary proxy",
		LatencyMs:    42,
		ActiveAlerts: []string{"CPU cao: 95%"},
	}
	raw, err := json.Marshal(node)
	if err != nil {
		t.Fatalf("Marshal NodeView failed: %v", err)
	}
	var nm map[string]any
	if err := json.Unmarshal(raw, &nm); err != nil {
		t.Fatalf("Unmarshal NodeView map failed: %v", err)
	}
	for _, key := range []string{
		"accent_color", "provider", "price", "currency",
		"billing_cycle", "expires_at", "notes", "latency_ms", "active_alerts",
	} {
		if _, ok := nm[key]; !ok {
			t.Fatalf("missing NodeView JSON key %q in %s", key, string(raw))
		}
	}

	ev := &AlertEvent{
		ID:        7,
		NodeID:    "node-v2",
		NodeName:  "Singapore-01",
		Kind:      "cpu",
		Severity:  "critical",
		Message:   "CPU >= 90%",
		Resolved:  false,
		CreatedAt: 1765704010,
	}
	uiAlert := UIMessage{
		Type:   "alert_event",
		NodeID: "node-v2",
		Alert:  ev,
	}
	alertRaw, err := json.Marshal(uiAlert)
	if err != nil {
		t.Fatalf("Marshal UIMessage alert_event failed: %v", err)
	}
	var am map[string]any
	if err := json.Unmarshal(alertRaw, &am); err != nil {
		t.Fatalf("Unmarshal UIMessage alert_event failed: %v", err)
	}
	if am["type"] != "alert_event" || am["node_id"] != "node-v2" {
		t.Fatalf("unexpected UIMessage alert_event fields: %s", string(alertRaw))
	}
	if _, ok := am["alert"]; !ok {
		t.Fatalf("expected alert key in %s", string(alertRaw))
	}

	cfg := AlertConfig{
		Enabled:          true,
		CPUThreshold:     90,
		RAMThreshold:     85,
		DiskThreshold:    85,
		SwapThreshold:    85,
		SustainSec:       30,
		CooldownMin:      15,
		RenewalWarnDays:  7,
		TelegramEnabled:  true,
		TelegramBotToken: "123:abc",
		TelegramChatID:   "-100999",
	}
	cfgRaw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal AlertConfig failed: %v", err)
	}
	var cfgBack AlertConfig
	if err := json.Unmarshal(cfgRaw, &cfgBack); err != nil {
		t.Fatalf("Unmarshal AlertConfig failed: %v", err)
	}
	if cfgBack != cfg {
		t.Fatalf("AlertConfig round-trip mismatch: got %+v, want %+v", cfgBack, cfg)
	}
}

func TestAgentMessage_Validate(t *testing.T) {
	valid := func() AgentMessage {
		return AgentMessage{
			Type: "metrics",
			TS:   1765704000,
			Metrics: &Metrics{
				CPUPercent:    14.2,
				MemUsedBytes:  412000000,
				SwapUsedBytes: 12000000,
				DiskUsedBytes: 12800000000,
				Load1:         0.18,
				Load5:         0.22,
				Load15:        0.19,
				NetRxBps:      45200,
				NetTxBps:      12800,
				NetRxTotal:    982341234,
				NetTxTotal:    412341234,
				UptimeSec:     432100,
			},
		}
	}

	if err := func() error { m := valid(); return m.Validate() }(); err != nil {
		t.Fatalf("expected valid payload without host to pass, got %v", err)
	}

	withHost := valid()
	withHost.Host = &HostInfo{
		OS:             "linux",
		Arch:           "amd64",
		Hostname:       "vps-1",
		CPUCores:       1,
		MemTotalBytes:  1024,
		SwapTotalBytes: 0,
		DiskTotalBytes: 4096,
		AgentVersion:   "0.1.0",
	}
	if err := withHost.Validate(); err != nil {
		t.Fatalf("expected valid payload with host to pass, got %v", err)
	}

	cases := []struct {
		name   string
		mutate func(m *AgentMessage)
	}{
		{
			name:   "wrong type",
			mutate: func(m *AgentMessage) { m.Type = "ping" },
		},
		{
			name:   "zero ts",
			mutate: func(m *AgentMessage) { m.TS = 0 },
		},
		{
			name:   "negative ts",
			mutate: func(m *AgentMessage) { m.TS = -1 },
		},
		{
			name:   "nil metrics",
			mutate: func(m *AgentMessage) { m.Metrics = nil },
		},
		{
			name:   "cpu below 0",
			mutate: func(m *AgentMessage) { m.Metrics.CPUPercent = -0.1 },
		},
		{
			name:   "cpu above 100",
			mutate: func(m *AgentMessage) { m.Metrics.CPUPercent = 100.1 },
		},
		{
			name:   "negative mem_used_bytes",
			mutate: func(m *AgentMessage) { m.Metrics.MemUsedBytes = -1 },
		},
		{
			name:   "negative swap_used_bytes",
			mutate: func(m *AgentMessage) { m.Metrics.SwapUsedBytes = -1 },
		},
		{
			name:   "negative disk_used_bytes",
			mutate: func(m *AgentMessage) { m.Metrics.DiskUsedBytes = -1 },
		},
		{
			name:   "negative net_rx_bps",
			mutate: func(m *AgentMessage) { m.Metrics.NetRxBps = -1 },
		},
		{
			name:   "negative net_tx_bps",
			mutate: func(m *AgentMessage) { m.Metrics.NetTxBps = -1 },
		},
		{
			name:   "negative net_rx_total",
			mutate: func(m *AgentMessage) { m.Metrics.NetRxTotal = -1 },
		},
		{
			name:   "negative net_tx_total",
			mutate: func(m *AgentMessage) { m.Metrics.NetTxTotal = -1 },
		},
		{
			name:   "negative uptime_sec",
			mutate: func(m *AgentMessage) { m.Metrics.UptimeSec = -1 },
		},
		{
			name:   "negative load_1",
			mutate: func(m *AgentMessage) { m.Metrics.Load1 = -0.1 },
		},
		{
			name: "negative host mem_total_bytes",
			mutate: func(m *AgentMessage) {
				m.Host = &HostInfo{CPUCores: 1, MemTotalBytes: -1}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := valid()
			tc.mutate(&m)
			if err := m.Validate(); err == nil {
				t.Fatalf("expected Validate() error for %s, got nil", tc.name)
			}
		})
	}

	var nilMsg *AgentMessage
	if err := nilMsg.Validate(); err == nil {
		t.Fatalf("expected Validate() error for nil AgentMessage, got nil")
	}
}
