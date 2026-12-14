package collector

import "github.com/martin/vps-monitor/internal/protocol"

// Collector gathers host metadata and point-in-time system telemetry.
type Collector interface {
	HostInfo(agentVersion string) (protocol.HostInfo, error)
	Sample() (protocol.Metrics, error)
}

// New returns a platform-appropriate Collector implementation.
func New() Collector {
	return newCollector()
}
