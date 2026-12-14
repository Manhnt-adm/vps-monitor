package protocol

import (
	"encoding/json"
	"math"
	"strings"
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

func TestProtocolV21_MetricsAdditiveFields(t *testing.T) {
	// Zero additive fields should be omitted for backward compatibility.
	base := AgentMessage{
		Type: "metrics",
		TS:   1765704000,
		Metrics: &Metrics{
			CPUPercent: 10.0,
		},
	}
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatalf("Marshal base failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("Unmarshal base map failed: %v", err)
	}
	mt := m["metrics"].(map[string]any)
	for _, omitted := range []string{"cpu_iowait_percent", "disk_read_bps", "disk_write_bps"} {
		if _, ok := mt[omitted]; ok {
			t.Fatalf("expected %q to be omitted when zero in %s", omitted, string(raw))
		}
	}

	// Non-zero additive fields round-trip cleanly.
	withIO := AgentMessage{
		Type: "metrics",
		TS:   1765704000,
		Metrics: &Metrics{
			CPUPercent:       15.0,
			CPUIOWaitPercent: 3.25,
			DiskReadBps:      102400,
			DiskWriteBps:     204800,
		},
	}
	if err := withIO.Validate(); err != nil {
		t.Fatalf("expected valid metrics with IO fields, got %v", err)
	}
	rawIO, err := json.Marshal(withIO)
	if err != nil {
		t.Fatalf("Marshal withIO failed: %v", err)
	}
	var decoded AgentMessage
	if err := json.Unmarshal(rawIO, &decoded); err != nil {
		t.Fatalf("Unmarshal withIO failed: %v", err)
	}
	if *decoded.Metrics != *withIO.Metrics {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", decoded.Metrics, withIO.Metrics)
	}

	// Invalid additive fields are rejected.
	invalidCases := []struct {
		name   string
		mutate func(*Metrics)
	}{
		{"negative cpu_iowait_percent", func(mt *Metrics) { mt.CPUIOWaitPercent = -0.1 }},
		{"cpu_iowait_percent > 100", func(mt *Metrics) { mt.CPUIOWaitPercent = 100.5 }},
		{"NaN cpu_iowait_percent", func(mt *Metrics) { mt.CPUIOWaitPercent = math.NaN() }},
		{"negative disk_read_bps", func(mt *Metrics) { mt.DiskReadBps = -1 }},
		{"negative disk_write_bps", func(mt *Metrics) { mt.DiskWriteBps = -1 }},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			msg := AgentMessage{Type: "metrics", TS: 1765704000, Metrics: &Metrics{CPUPercent: 10}}
			tc.mutate(msg.Metrics)
			if err := msg.Validate(); err == nil {
				t.Fatalf("expected Validate() error for %s", tc.name)
			}
		})
	}
}

func TestProtocolV21_RuntimeSnapshotAndValidation(t *testing.T) {
	msg := AgentMessage{
		Type: "runtime",
		TS:   1765704000,
		Runtime: &RuntimeSnapshot{
			CollectedAt: 1765704000,
			Capabilities: RuntimeCapabilities{
				Systemd:   true,
				Docker:    true,
				Processes: true,
			},
			Processes: []ProcessInfo{
				{
					PID:        1234,
					Name:       "vps-master",
					State:      "S",
					CPUPercent: 2.5,
					MemBytes:   32 * 1024 * 1024,
					MemPercent: 3.1,
					Cmdline:    "/usr/local/bin/vps-master --listen :8080",
				},
			},
			Services: []ServiceInfo{
				{
					Name:        "vps-master.service",
					ActiveState: "active",
					SubState:    "running",
					Description: "Personal VPS Monitor Master",
				},
			},
			Containers: []ContainerInfo{
				{
					ID:     "abc123def456",
					Name:   "caddy",
					Image:  "caddy:2-alpine",
					State:  "running",
					Status: "Up 3 days",
				},
			},
		},
	}

	if err := msg.Validate(); err != nil {
		t.Fatalf("expected valid runtime message, got %v", err)
	}

	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal runtime failed: %v", err)
	}
	var decoded AgentMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal runtime failed: %v", err)
	}
	if decoded.Runtime == nil || len(decoded.Runtime.Processes) != 1 || len(decoded.Runtime.Services) != 1 || len(decoded.Runtime.Containers) != 1 {
		t.Fatalf("unexpected decoded runtime: %+v", decoded.Runtime)
	}
	if !decoded.Runtime.Capabilities.Systemd || !decoded.Runtime.Capabilities.Docker || !decoded.Runtime.Capabilities.Processes {
		t.Fatalf("capabilities mismatch: %+v", decoded.Runtime.Capabilities)
	}

	// Nil runtime rejected.
	if err := (&AgentMessage{Type: "runtime", TS: 1765704000}).Validate(); err == nil {
		t.Fatal("expected error for nil runtime")
	}

	// Hard caps enforced.
	tooManyProcs := make([]ProcessInfo, maxRuntimeProcesses+1)
	if err := (&AgentMessage{
		Type:    "runtime",
		TS:      1765704000,
		Runtime: &RuntimeSnapshot{Processes: tooManyProcs},
	}).Validate(); err == nil {
		t.Fatal("expected error for >25 processes")
	}

	tooManySvcs := make([]ServiceInfo, maxRuntimeServices+1)
	if err := (&AgentMessage{
		Type:    "runtime",
		TS:      1765704000,
		Runtime: &RuntimeSnapshot{Services: tooManySvcs},
	}).Validate(); err == nil {
		t.Fatal("expected error for >60 services")
	}

	tooManyCtrs := make([]ContainerInfo, maxRuntimeContainers+1)
	if err := (&AgentMessage{
		Type:    "runtime",
		TS:      1765704000,
		Runtime: &RuntimeSnapshot{Containers: tooManyCtrs},
	}).Validate(); err == nil {
		t.Fatal("expected error for >40 containers")
	}

	longCmd := strings.Repeat("a", maxCmdlineBytes+1)
	if err := (&AgentMessage{
		Type: "runtime",
		TS:   1765704000,
		Runtime: &RuntimeSnapshot{
			Processes: []ProcessInfo{{PID: 99, Cmdline: longCmd}},
		},
	}).Validate(); err == nil {
		t.Fatal("expected error for cmdline > 256 bytes")
	}
}

func TestProtocolV21_UpdateStatusCommandAndUI(t *testing.T) {
	cmd := MasterCommand{
		Type:          "command",
		ID:            "cmd-1",
		Action:        "self_update",
		TargetVersion: "v2.1.0",
	}
	cmdRaw, err := json.Marshal(cmd)
	if err != nil {
		t.Fatalf("Marshal MasterCommand failed: %v", err)
	}
	var cmdBack MasterCommand
	if err := json.Unmarshal(cmdRaw, &cmdBack); err != nil {
		t.Fatalf("Unmarshal MasterCommand failed: %v", err)
	}
	if cmdBack != cmd {
		t.Fatalf("MasterCommand mismatch: got %+v, want %+v", cmdBack, cmd)
	}

	for _, state := range []string{"idle", "downloading", "verifying", "restarting", "failed"} {
		msg := AgentMessage{
			Type: "update_status",
			TS:   1765704000,
			UpdateStatus: &AgentUpdateStatus{
				CommandID:     "cmd-1",
				TargetVersion: "v2.1.0",
				State:         state,
				UpdatedAt:     1765704000,
			},
		}
		if err := msg.Validate(); err != nil {
			t.Fatalf("expected state %q to be valid, got %v", state, err)
		}
	}

	if err := (&AgentMessage{Type: "update_status", TS: 1765704000}).Validate(); err == nil {
		t.Fatal("expected error for nil update_status")
	}
	if err := (&AgentMessage{
		Type:         "update_status",
		TS:           1765704000,
		UpdateStatus: &AgentUpdateStatus{State: "bogus"},
	}).Validate(); err == nil {
		t.Fatal("expected error for invalid update_status state")
	}

	uptime := 99.65
	ui := UIMessage{
		Type:          "agent_update_status",
		MasterVersion: "v2.1.0",
		NodeID:        "node-1",
		Nodes: []NodeView{
			{
				ID:               "node-1",
				Uptime24hPercent: &uptime,
				UpdateStatus: &AgentUpdateStatus{
					CommandID:     "cmd-1",
					TargetVersion: "v2.1.0",
					State:         "restarting",
					UpdatedAt:     1765704001,
				},
			},
		},
		UpdateStatus: &AgentUpdateStatus{
			CommandID:     "cmd-1",
			TargetVersion: "v2.1.0",
			State:         "restarting",
			UpdatedAt:     1765704001,
		},
	}
	uiRaw, err := json.Marshal(ui)
	if err != nil {
		t.Fatalf("Marshal UIMessage failed: %v", err)
	}
	var uiMap map[string]any
	if err := json.Unmarshal(uiRaw, &uiMap); err != nil {
		t.Fatalf("Unmarshal UIMessage map failed: %v", err)
	}
	for _, key := range []string{"type", "master_version", "node_id", "nodes", "update_status"} {
		if _, ok := uiMap[key]; !ok {
			t.Fatalf("missing UIMessage key %q in %s", key, string(uiRaw))
		}
	}
}

func TestProtocolV21_SemverAndReleaseTag(t *testing.T) {
	validTags := []string{"v0.0.1", "v2.0.0", "v2.1.0", "v2.1.0-rc.1", "v10.20.30-alpha-1.2"}
	for _, tag := range validTags {
		if !IsValidReleaseTag(tag) {
			t.Fatalf("expected IsValidReleaseTag(%q) = true", tag)
		}
	}

	invalidTags := []string{"", "2.1.0", "v2.1", "vv2.1.0", "v2.1.0/", "v2.1.0+meta", "v2.1.0/../evil", "v2.1.0\n"}
	for _, tag := range invalidTags {
		if IsValidReleaseTag(tag) {
			t.Fatalf("expected IsValidReleaseTag(%q) = false", tag)
		}
	}

	cmpCases := []struct {
		a, b string
		want int
	}{
		{"v2.1.0", "2.1.0", 0},
		{"v2.0.0", "v2.1.0", -1},
		{"v2.10.0", "v2.2.0", 1},
		{"v3.0.0", "v2.9.9", 1},
		{"v2.1.0-rc.1", "v2.1.0", -1},
		{"v2.1.0", "v2.1.0-rc.1", 1},
		{"v2.1.0-alpha.1", "v2.1.0-alpha.2", -1},
		{"v2.1.0-alpha.2", "v2.1.0-alpha.beta", -1},
		{"v2.1.0-alpha.beta", "v2.1.0-beta", -1},
		{"v2.1.0-beta", "v2.1.0-rc.1", -1},
		{"v2.1.0-rc.1", "v2.1.0-rc.1", 0},
		{"v2.1.0", "dev", 1},
	}
	for _, tc := range cmpCases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
