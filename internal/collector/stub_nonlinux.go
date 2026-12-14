//go:build !linux

package collector

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
)

type stubCollector struct {
	startedAt time.Time
}

func newCollector(_ Options) Collector {
	return &stubCollector{startedAt: time.Now()}
}

func (c *stubCollector) HostInfo(agentVersion string) (protocol.HostInfo, error) {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "dev-local"
	}
	return protocol.HostInfo{
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		Hostname:       hostname,
		CPUCores:       runtime.NumCPU(),
		MemTotalBytes:  8 * 1024 * 1024 * 1024,
		SwapTotalBytes: 2 * 1024 * 1024 * 1024,
		DiskTotalBytes: 128 * 1024 * 1024 * 1024,
		AgentVersion:   agentVersion,
	}, nil
}

func (c *stubCollector) Sample() (protocol.Metrics, error) {
	return protocol.Metrics{
		CPUPercent:    12.5,
		MemUsedBytes:  3 * 1024 * 1024 * 1024,
		SwapUsedBytes: 256 * 1024 * 1024,
		DiskUsedBytes: 42 * 1024 * 1024 * 1024,
		Load1:         0.45,
		Load5:         0.38,
		Load15:        0.30,
		NetRxBps:      12500,
		NetTxBps:      4200,
		NetRxTotal:    10240000,
		NetTxTotal:    5120000,
		UptimeSec:     int64(time.Since(c.startedAt).Seconds()) + 3600,
	}, nil
}

func (c *stubCollector) CollectRuntime(_ context.Context) (protocol.RuntimeSnapshot, error) {
	return protocol.RuntimeSnapshot{
		CollectedAt:  time.Now().Unix(),
		Capabilities: protocol.RuntimeCapabilities{},
	}, nil
}
