package protocol

import (
	"errors"
	"fmt"
	"math"
)

// HostInfo describes static or slow-changing host metadata reported by an agent.
type HostInfo struct {
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	Hostname       string `json:"hostname"`
	CPUCores       int    `json:"cpu_cores"`
	MemTotalBytes  int64  `json:"mem_total_bytes"`
	SwapTotalBytes int64  `json:"swap_total_bytes"`
	DiskTotalBytes int64  `json:"disk_total_bytes"`
	AgentVersion   string `json:"agent_version"`
}

// Metrics represents a single telemetry sample collected by an agent.
type Metrics struct {
	CPUPercent    float64 `json:"cpu_percent"`
	MemUsedBytes  int64   `json:"mem_used_bytes"`
	SwapUsedBytes int64   `json:"swap_used_bytes"`
	DiskUsedBytes int64   `json:"disk_used_bytes"`
	Load1         float64 `json:"load_1"`
	Load5         float64 `json:"load_5"`
	Load15        float64 `json:"load_15"`
	NetRxBps      int64   `json:"net_rx_bps"`
	NetTxBps      int64   `json:"net_tx_bps"`
	NetRxTotal    int64   `json:"net_rx_total"`
	NetTxTotal    int64   `json:"net_tx_total"`
	UptimeSec     int64   `json:"uptime_sec"`
}

// AgentMessage is the WebSocket frame sent from an agent to the master server.
type AgentMessage struct {
	Type    string    `json:"type"`
	TS      int64     `json:"ts"`
	Host    *HostInfo `json:"host,omitempty"`
	Metrics *Metrics  `json:"metrics,omitempty"`
}

// NodeView is the dashboard representation of a monitored node and its latest state.
type NodeView struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Region     string    `json:"region"`
	Tags       string    `json:"tags"`
	Online     bool      `json:"online"`
	LastSeenAt int64     `json:"last_seen_at"`
	Host       *HostInfo `json:"host,omitempty"`
	Metrics    *Metrics  `json:"metrics,omitempty"`
}

// MetricPoint represents a single downsampled historical metric bucket.
type MetricPoint struct {
	TS            int64   `json:"ts"`
	CPUPercent    float64 `json:"cpu_percent"`
	CPUMax        float64 `json:"cpu_max"`
	MemUsedBytes  int64   `json:"mem_used_bytes"`
	SwapUsedBytes int64   `json:"swap_used_bytes"`
	DiskUsedBytes int64   `json:"disk_used_bytes"`
	Load1         float64 `json:"load_1"`
	NetRxBps      int64   `json:"net_rx_bps"`
	NetTxBps      int64   `json:"net_tx_bps"`
}

// UIMessage is the WebSocket frame broadcast from the master server to dashboard clients.
type UIMessage struct {
	Type  string     `json:"type"`
	Nodes []NodeView `json:"nodes,omitempty"`
	Node  *NodeView  `json:"node,omitempty"`
}

// Validate checks that an AgentMessage has a valid type, timestamp, metrics, and optional host metadata.
func (m *AgentMessage) Validate() error {
	if m == nil {
		return errors.New("agent message is nil")
	}
	if m.Type != "metrics" {
		return fmt.Errorf("invalid message type %q: must be \"metrics\"", m.Type)
	}
	if m.TS <= 0 {
		return fmt.Errorf("invalid timestamp %d: must be > 0", m.TS)
	}
	if m.Metrics == nil {
		return errors.New("metrics payload is required")
	}

	if err := validateMetrics(m.Metrics); err != nil {
		return err
	}
	if m.Host != nil {
		if err := validateHostInfo(m.Host); err != nil {
			return err
		}
	}
	return nil
}

func validateMetrics(mt *Metrics) error {
	if math.IsNaN(mt.CPUPercent) || math.IsInf(mt.CPUPercent, 0) || mt.CPUPercent < 0 || mt.CPUPercent > 100 {
		return fmt.Errorf("invalid cpu_percent %v: must be in [0, 100]", mt.CPUPercent)
	}
	for _, f := range []struct {
		name string
		val  float64
	}{
		{"load_1", mt.Load1},
		{"load_5", mt.Load5},
		{"load_15", mt.Load15},
	} {
		if math.IsNaN(f.val) || math.IsInf(f.val, 0) || f.val < 0 {
			return fmt.Errorf("invalid %s %v: must be >= 0", f.name, f.val)
		}
	}
	for _, n := range []struct {
		name string
		val  int64
	}{
		{"mem_used_bytes", mt.MemUsedBytes},
		{"swap_used_bytes", mt.SwapUsedBytes},
		{"disk_used_bytes", mt.DiskUsedBytes},
		{"net_rx_bps", mt.NetRxBps},
		{"net_tx_bps", mt.NetTxBps},
		{"net_rx_total", mt.NetRxTotal},
		{"net_tx_total", mt.NetTxTotal},
		{"uptime_sec", mt.UptimeSec},
	} {
		if n.val < 0 {
			return fmt.Errorf("invalid %s %d: must be >= 0", n.name, n.val)
		}
	}
	return nil
}

func validateHostInfo(h *HostInfo) error {
	if h.CPUCores < 0 {
		return fmt.Errorf("invalid cpu_cores %d: must be >= 0", h.CPUCores)
	}
	for _, n := range []struct {
		name string
		val  int64
	}{
		{"mem_total_bytes", h.MemTotalBytes},
		{"swap_total_bytes", h.SwapTotalBytes},
		{"disk_total_bytes", h.DiskTotalBytes},
	} {
		if n.val < 0 {
			return fmt.Errorf("invalid %s %d: must be >= 0", n.name, n.val)
		}
	}
	return nil
}
