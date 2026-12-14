//go:build linux

package collector

import (
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
)

type linuxCollector struct {
	mu           sync.Mutex
	hasPrev      bool
	prevCPU      CPUTimes
	prevRx       uint64
	prevTx       uint64
	prevSampleAt time.Time
}

func newCollector() Collector {
	return &linuxCollector{}
}

func (c *linuxCollector) HostInfo(agentVersion string) (protocol.HostInfo, error) {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	memBytes, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return protocol.HostInfo{}, err
	}
	memTotal, _, swapTotal, _, err := ParseProcMeminfo(string(memBytes))
	if err != nil {
		return protocol.HostInfo{}, err
	}

	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return protocol.HostInfo{}, err
	}
	diskTotal := int64(st.Blocks) * int64(st.Bsize)

	return protocol.HostInfo{
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		Hostname:       hostname,
		CPUCores:       runtime.NumCPU(),
		MemTotalBytes:  int64(memTotal),
		SwapTotalBytes: int64(swapTotal),
		DiskTotalBytes: diskTotal,
		AgentVersion:   agentVersion,
	}, nil
}

func (c *linuxCollector) Sample() (protocol.Metrics, error) {
	statBytes, err := os.ReadFile("/proc/stat")
	if err != nil {
		return protocol.Metrics{}, err
	}
	currCPU, err := ParseProcStat(string(statBytes))
	if err != nil {
		return protocol.Metrics{}, err
	}

	memBytes, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return protocol.Metrics{}, err
	}
	_, memUsed, _, swapUsed, err := ParseProcMeminfo(string(memBytes))
	if err != nil {
		return protocol.Metrics{}, err
	}

	loadBytes, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return protocol.Metrics{}, err
	}
	l1, l5, l15, err := ParseProcLoadavg(string(loadBytes))
	if err != nil {
		return protocol.Metrics{}, err
	}

	netBytes, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return protocol.Metrics{}, err
	}
	currRx, currTx, err := ParseProcNetDev(string(netBytes))
	if err != nil {
		return protocol.Metrics{}, err
	}

	uptimeBytes, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return protocol.Metrics{}, err
	}
	uptimeSec, err := ParseProcUptime(string(uptimeBytes))
	if err != nil {
		return protocol.Metrics{}, err
	}

	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return protocol.Metrics{}, err
	}
	var usedBlocks uint64
	if st.Blocks > st.Bfree {
		usedBlocks = st.Blocks - st.Bfree
	}
	diskUsed := int64(usedBlocks) * int64(st.Bsize)

	now := time.Now()
	c.mu.Lock()
	var cpuPct float64
	var rxBps, txBps uint64
	if c.hasPrev {
		cpuPct = ComputeCPUPercent(c.prevCPU, currCPU)
		elapsed := now.Sub(c.prevSampleAt).Seconds()
		rxBps, txBps = ComputeNetRates(c.prevRx, c.prevTx, currRx, currTx, elapsed)
	}
	c.prevCPU = currCPU
	c.prevRx = currRx
	c.prevTx = currTx
	c.prevSampleAt = now
	c.hasPrev = true
	c.mu.Unlock()

	return protocol.Metrics{
		CPUPercent:    cpuPct,
		MemUsedBytes:  int64(memUsed),
		SwapUsedBytes: int64(swapUsed),
		DiskUsedBytes: diskUsed,
		Load1:         l1,
		Load5:         l5,
		Load15:        l15,
		NetRxBps:      int64(rxBps),
		NetTxBps:      int64(txBps),
		NetRxTotal:    int64(currRx),
		NetTxTotal:    int64(currTx),
		UptimeSec:     int64(uptimeSec),
	}, nil
}
