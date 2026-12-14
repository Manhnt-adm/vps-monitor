package protocol

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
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
	CPUPercent       float64 `json:"cpu_percent"`
	CPUIOWaitPercent float64 `json:"cpu_iowait_percent,omitempty"`
	MemUsedBytes     int64   `json:"mem_used_bytes"`
	SwapUsedBytes    int64   `json:"swap_used_bytes"`
	DiskUsedBytes    int64   `json:"disk_used_bytes"`
	DiskReadBps      int64   `json:"disk_read_bps,omitempty"`
	DiskWriteBps     int64   `json:"disk_write_bps,omitempty"`
	Load1            float64 `json:"load_1"`
	Load5            float64 `json:"load_5"`
	Load15           float64 `json:"load_15"`
	NetRxBps         int64   `json:"net_rx_bps"`
	NetTxBps         int64   `json:"net_tx_bps"`
	NetRxTotal       int64   `json:"net_rx_total"`
	NetTxTotal       int64   `json:"net_tx_total"`
	UptimeSec        int64   `json:"uptime_sec"`
}

// ProcessInfo describes a single running process sampled from /proc.
type ProcessInfo struct {
	PID        int     `json:"pid"`
	Name       string  `json:"name"`
	State      string  `json:"state"`
	CPUPercent float64 `json:"cpu_percent"`
	MemBytes   int64   `json:"mem_bytes"`
	MemPercent float64 `json:"mem_percent"`
	Cmdline    string  `json:"cmdline"`
}

// ServiceInfo describes a systemd unit's current state.
type ServiceInfo struct {
	Name        string `json:"name"`
	ActiveState string `json:"active_state"`
	SubState    string `json:"sub_state"`
	Description string `json:"description"`
}

// ContainerInfo describes a Docker container's current state.
type ContainerInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	State  string `json:"state"`
	Status string `json:"status"`
}

// RuntimeCapabilities reports which runtime telemetry sources are available on the host.
type RuntimeCapabilities struct {
	Systemd   bool `json:"systemd"`
	Docker    bool `json:"docker"`
	Processes bool `json:"processes"`
}

// RuntimeSnapshot holds read-only process, service, and container state in Hub RAM only.
type RuntimeSnapshot struct {
	CollectedAt  int64               `json:"collected_at"`
	Capabilities RuntimeCapabilities `json:"capabilities"`
	Processes    []ProcessInfo       `json:"processes,omitempty"`
	Services     []ServiceInfo       `json:"services,omitempty"`
	Containers   []ContainerInfo     `json:"containers,omitempty"`
}

// AgentUpdateStatus reports the progress or error state of a self-update command.
type AgentUpdateStatus struct {
	CommandID     string `json:"command_id,omitempty"`
	TargetVersion string `json:"target_version,omitempty"`
	State         string `json:"state"`
	Error         string `json:"error,omitempty"`
	UpdatedAt     int64  `json:"updated_at"`
}

// MasterCommand is a control frame sent from the master server to an agent.
type MasterCommand struct {
	Type          string `json:"type"`
	ID            string `json:"id"`
	Action        string `json:"action"`
	TargetVersion string `json:"target_version,omitempty"`
}

// AgentMessage is the WebSocket frame sent from an agent to the master server.
type AgentMessage struct {
	Type         string             `json:"type"`
	TS           int64              `json:"ts"`
	Host         *HostInfo          `json:"host,omitempty"`
	Metrics      *Metrics           `json:"metrics,omitempty"`
	Runtime      *RuntimeSnapshot   `json:"runtime,omitempty"`
	UpdateStatus *AgentUpdateStatus `json:"update_status,omitempty"`
}

// NodeView is the dashboard representation of a monitored node and its latest state.
type NodeView struct {
	ID               string             `json:"id"`
	Name             string             `json:"name"`
	Region           string             `json:"region"`
	Tags             string             `json:"tags"`
	Online           bool               `json:"online"`
	LastSeenAt       int64              `json:"last_seen_at"`
	AccentColor      string             `json:"accent_color"`
	Provider         string             `json:"provider"`
	Price            float64            `json:"price"`
	Currency         string             `json:"currency"`
	BillingCycle     string             `json:"billing_cycle"`
	ExpiresAt        int64              `json:"expires_at"`
	Notes            string             `json:"notes"`
	LatencyMs        int64              `json:"latency_ms"`
	ActiveAlerts     []string           `json:"active_alerts,omitempty"`
	Host             *HostInfo          `json:"host,omitempty"`
	Metrics          *Metrics           `json:"metrics,omitempty"`
	UpdateStatus     *AgentUpdateStatus `json:"update_status,omitempty"`
	Uptime24hPercent *float64           `json:"uptime_24h_percent,omitempty"`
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
	LatencyMs     int64   `json:"latency_ms"`
}

// AlertConfig stores global alert thresholds, cooldowns, and Telegram notification settings.
type AlertConfig struct {
	Enabled          bool    `json:"enabled"`
	CPUThreshold     float64 `json:"cpu_threshold"`
	RAMThreshold     float64 `json:"ram_threshold"`
	DiskThreshold    float64 `json:"disk_threshold"`
	SwapThreshold    float64 `json:"swap_threshold"`
	SustainSec       int     `json:"sustain_sec"`
	CooldownMin      int     `json:"cooldown_min"`
	RenewalWarnDays  int     `json:"renewal_warn_days"`
	TelegramEnabled  bool    `json:"telegram_enabled"`
	TelegramBotToken string  `json:"telegram_bot_token"`
	TelegramChatID   string  `json:"telegram_chat_id"`
}

// AlertEvent represents a persisted or live alert state transition for a node.
type AlertEvent struct {
	ID        int64  `json:"id"`
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name"`
	Kind      string `json:"kind"`
	Severity  string `json:"severity"`
	Message   string `json:"message"`
	Resolved  bool   `json:"resolved"`
	CreatedAt int64  `json:"created_at"`
}

// UIMessage is the WebSocket frame broadcast from the master server to dashboard clients.
// Supported Type values: "snapshot", "node_update", "node_created", "node_updated", "node_deleted", "alert_event", "agent_update_status".
type UIMessage struct {
	Type          string             `json:"type"`
	MasterVersion string             `json:"master_version,omitempty"`
	Nodes         []NodeView         `json:"nodes,omitempty"`
	Node          *NodeView          `json:"node,omitempty"`
	NodeID        string             `json:"node_id,omitempty"`
	Alert         *AlertEvent        `json:"alert,omitempty"`
	Runtime       *RuntimeSnapshot   `json:"runtime,omitempty"`
	UpdateStatus  *AgentUpdateStatus `json:"update_status,omitempty"`
}

const (
	maxRuntimeProcesses  = 25
	maxRuntimeServices   = 60
	maxRuntimeContainers = 40
	maxCmdlineBytes      = 256
)

var releaseTagRegex = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// IsValidReleaseTag reports whether v matches ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$.
func IsValidReleaseTag(v string) bool {
	return releaseTagRegex.MatchString(v)
}

type parsedSemver struct {
	major int
	minor int
	patch int
	pre   string
	valid bool
}

func parseSemver(s string) parsedSemver {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return parsedSemver{}
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return parsedSemver{}
	}
	return parsedSemver{major: maj, minor: min, patch: pat, pre: pre, valid: true}
}

// CompareSemver compares two semantic version strings (with optional leading 'v').
// Returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	if !pa.valid && !pb.valid {
		return strings.Compare(a, b)
	}
	if !pa.valid {
		return -1
	}
	if !pb.valid {
		return 1
	}

	if pa.major != pb.major {
		if pa.major < pb.major {
			return -1
		}
		return 1
	}
	if pa.minor != pb.minor {
		if pa.minor < pb.minor {
			return -1
		}
		return 1
	}
	if pa.patch != pb.patch {
		if pa.patch < pb.patch {
			return -1
		}
		return 1
	}

	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}

	ap := strings.Split(pa.pre, ".")
	bp := strings.Split(pb.pre, ".")
	n := len(ap)
	if len(bp) < n {
		n = len(bp)
	}
	for i := 0; i < n; i++ {
		ai, aErr := strconv.Atoi(ap[i])
		bi, bErr := strconv.Atoi(bp[i])
		switch {
		case aErr == nil && bErr == nil:
			if ai < bi {
				return -1
			}
			if ai > bi {
				return 1
			}
		case aErr == nil && bErr != nil:
			return -1
		case aErr != nil && bErr == nil:
			return 1
		default:
			if c := strings.Compare(ap[i], bp[i]); c != 0 {
				return c
			}
		}
	}
	if len(ap) < len(bp) {
		return -1
	}
	if len(ap) > len(bp) {
		return 1
	}
	return 0
}

// Validate checks that an AgentMessage has a valid type, timestamp, and payload.
func (m *AgentMessage) Validate() error {
	if m == nil {
		return errors.New("agent message is nil")
	}
	if m.TS <= 0 {
		return fmt.Errorf("invalid timestamp %d: must be > 0", m.TS)
	}

	switch m.Type {
	case "metrics":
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
	case "runtime":
		if m.Runtime == nil {
			return errors.New("runtime payload is required")
		}
		return validateRuntimeSnapshot(m.Runtime)
	case "update_status":
		if m.UpdateStatus == nil {
			return errors.New("update_status payload is required")
		}
		return validateAgentUpdateStatus(m.UpdateStatus)
	default:
		return fmt.Errorf("invalid message type %q: must be \"metrics\", \"runtime\", or \"update_status\"", m.Type)
	}
}

func validateRuntimeSnapshot(r *RuntimeSnapshot) error {
	if len(r.Processes) > maxRuntimeProcesses {
		return fmt.Errorf("too many processes %d: max %d", len(r.Processes), maxRuntimeProcesses)
	}
	if len(r.Services) > maxRuntimeServices {
		return fmt.Errorf("too many services %d: max %d", len(r.Services), maxRuntimeServices)
	}
	if len(r.Containers) > maxRuntimeContainers {
		return fmt.Errorf("too many containers %d: max %d", len(r.Containers), maxRuntimeContainers)
	}
	for _, p := range r.Processes {
		if len(p.Cmdline) > maxCmdlineBytes {
			return fmt.Errorf("process %d cmdline exceeds %d bytes", p.PID, maxCmdlineBytes)
		}
	}
	return nil
}

func validateAgentUpdateStatus(u *AgentUpdateStatus) error {
	switch u.State {
	case "idle", "downloading", "verifying", "restarting", "failed":
		return nil
	default:
		return fmt.Errorf("invalid update_status state %q", u.State)
	}
}

func validateMetrics(mt *Metrics) error {
	if math.IsNaN(mt.CPUPercent) || math.IsInf(mt.CPUPercent, 0) || mt.CPUPercent < 0 || mt.CPUPercent > 100 {
		return fmt.Errorf("invalid cpu_percent %v: must be in [0, 100]", mt.CPUPercent)
	}
	if math.IsNaN(mt.CPUIOWaitPercent) || math.IsInf(mt.CPUIOWaitPercent, 0) || mt.CPUIOWaitPercent < 0 || mt.CPUIOWaitPercent > 100 {
		return fmt.Errorf("invalid cpu_iowait_percent %v: must be in [0, 100]", mt.CPUIOWaitPercent)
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
		{"disk_read_bps", mt.DiskReadBps},
		{"disk_write_bps", mt.DiskWriteBps},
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
