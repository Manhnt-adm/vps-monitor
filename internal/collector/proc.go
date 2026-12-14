package collector

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
)

type diskStat struct {
	TotalBytes int64
	UsedBytes  int64
}

type procCollector struct {
	diskPath  string
	readFile  func(string) ([]byte, error)
	diskUsage func(string) (diskStat, error)
	hostname  func() (string, error)
	now       func() time.Time

	mu                 sync.Mutex
	hasPrevCPU         bool
	prevCPU            CPUTimes
	hasPrevNet         bool
	prevRx             uint64
	prevTx             uint64
	prevSampleAt       time.Time
	hasPrevDisk        bool
	prevDiskRead       uint64
	prevDiskWrite      uint64
	prevDiskSampleAt   time.Time
	prevProcTicks      map[int]uint64
	prevProcTotalTicks uint64
}

// prime records an initial CPU and network baseline and waits warmup so the
// first Sample() call produces non-zero deltas instead of a 0% dip.
func (c *procCollector) prime(warmup time.Duration) {
	now := c.now()
	var primed bool

	if statBytes, err := c.readFile("/proc/stat"); err == nil {
		if cpu, parseErr := ParseProcStat(string(statBytes)); parseErr == nil {
			c.mu.Lock()
			c.prevCPU = cpu
			c.hasPrevCPU = true
			c.mu.Unlock()
			primed = true
		}
	}

	if netBytes, err := c.readFile("/proc/net/dev"); err == nil {
		if rx, tx, parseErr := ParseProcNetDev(string(netBytes)); parseErr == nil {
			c.mu.Lock()
			c.prevRx = rx
			c.prevTx = tx
			c.hasPrevNet = true
			c.prevSampleAt = now
			c.mu.Unlock()
			primed = true
		}
	}

	if diskBytes, err := c.readFile("/proc/diskstats"); err == nil {
		if readB, writeB, parseErr := ParseProcDiskstats(string(diskBytes)); parseErr == nil {
			c.mu.Lock()
			c.prevDiskRead = readB
			c.prevDiskWrite = writeB
			c.hasPrevDisk = true
			c.prevDiskSampleAt = now
			c.mu.Unlock()
			primed = true
		}
	}

	if primed && warmup > 0 {
		time.Sleep(warmup)
	}
}

func (c *procCollector) HostInfo(agentVersion string) (protocol.HostInfo, error) {
	hostname, err := c.hostname()
	if err != nil {
		hostname = "unknown"
	}

	memBytes, err := c.readFile("/proc/meminfo")
	if err != nil {
		return protocol.HostInfo{}, err
	}
	memTotal, _, swapTotal, _, err := ParseProcMeminfo(string(memBytes))
	if err != nil {
		return protocol.HostInfo{}, err
	}

	disk, err := c.diskUsage(c.diskPath)
	if err != nil {
		return protocol.HostInfo{}, err
	}

	return protocol.HostInfo{
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		Hostname:       hostname,
		CPUCores:       runtime.NumCPU(),
		MemTotalBytes:  int64(memTotal),
		SwapTotalBytes: int64(swapTotal),
		DiskTotalBytes: disk.TotalBytes,
		AgentVersion:   agentVersion,
	}, nil
}

func (c *procCollector) Sample() (protocol.Metrics, error) {
	var (
		currCPU CPUTimes
		hasCPU  bool
	)
	if statBytes, err := c.readFile("/proc/stat"); err != nil {
		if !errors.Is(err, os.ErrPermission) {
			return protocol.Metrics{}, err
		}
	} else {
		currCPU, err = ParseProcStat(string(statBytes))
		if err != nil {
			return protocol.Metrics{}, err
		}
		hasCPU = true
	}

	memBytes, err := c.readFile("/proc/meminfo")
	if err != nil {
		return protocol.Metrics{}, err
	}
	_, memUsed, _, swapUsed, err := ParseProcMeminfo(string(memBytes))
	if err != nil {
		return protocol.Metrics{}, err
	}

	var l1, l5, l15 float64
	if loadBytes, err := c.readFile("/proc/loadavg"); err != nil {
		if !errors.Is(err, os.ErrPermission) {
			return protocol.Metrics{}, err
		}
	} else {
		l1, l5, l15, err = ParseProcLoadavg(string(loadBytes))
		if err != nil {
			return protocol.Metrics{}, err
		}
	}

	var (
		currRx uint64
		currTx uint64
		hasNet bool
	)
	if netBytes, err := c.readFile("/proc/net/dev"); err != nil {
		if !errors.Is(err, os.ErrPermission) {
			return protocol.Metrics{}, err
		}
	} else {
		currRx, currTx, err = ParseProcNetDev(string(netBytes))
		if err != nil {
			return protocol.Metrics{}, err
		}
		hasNet = true
	}

	var (
		currDiskRead  uint64
		currDiskWrite uint64
		hasDisk       bool
	)
	if diskBytes, err := c.readFile("/proc/diskstats"); err != nil {
		if !errors.Is(err, os.ErrPermission) && !errors.Is(err, os.ErrNotExist) {
			return protocol.Metrics{}, err
		}
	} else {
		currDiskRead, currDiskWrite, err = ParseProcDiskstats(string(diskBytes))
		if err != nil {
			return protocol.Metrics{}, err
		}
		hasDisk = true
	}

	var uptimeSec uint64
	if uptimeBytes, err := c.readFile("/proc/uptime"); err != nil {
		if !errors.Is(err, os.ErrPermission) {
			return protocol.Metrics{}, err
		}
	} else {
		uptimeSec, err = ParseProcUptime(string(uptimeBytes))
		if err != nil {
			return protocol.Metrics{}, err
		}
	}

	disk, err := c.diskUsage(c.diskPath)
	if err != nil {
		return protocol.Metrics{}, err
	}

	now := c.now()
	c.mu.Lock()
	var cpuPct, iowaitPct float64
	if hasCPU {
		if c.hasPrevCPU {
			cpuPct = ComputeCPUPercent(c.prevCPU, currCPU)
			iowaitPct = ComputeCPUIOWaitPercent(c.prevCPU, currCPU)
		}
		c.prevCPU = currCPU
		c.hasPrevCPU = true
	}

	var rxBps, txBps uint64
	if hasNet {
		if c.hasPrevNet {
			elapsed := now.Sub(c.prevSampleAt).Seconds()
			rxBps, txBps = ComputeNetRates(c.prevRx, c.prevTx, currRx, currTx, elapsed)
		}
		c.prevRx = currRx
		c.prevTx = currTx
		c.prevSampleAt = now
		c.hasPrevNet = true
	}

	var diskReadBps, diskWriteBps uint64
	if hasDisk {
		if c.hasPrevDisk {
			elapsed := now.Sub(c.prevDiskSampleAt).Seconds()
			diskReadBps, diskWriteBps = ComputeNetRates(c.prevDiskRead, c.prevDiskWrite, currDiskRead, currDiskWrite, elapsed)
		}
		c.prevDiskRead = currDiskRead
		c.prevDiskWrite = currDiskWrite
		c.prevDiskSampleAt = now
		c.hasPrevDisk = true
	}
	c.mu.Unlock()

	return protocol.Metrics{
		CPUPercent:       cpuPct,
		CPUIOWaitPercent: iowaitPct,
		MemUsedBytes:     int64(memUsed),
		SwapUsedBytes:    int64(swapUsed),
		DiskUsedBytes:    disk.UsedBytes,
		DiskReadBps:      int64(diskReadBps),
		DiskWriteBps:     int64(diskWriteBps),
		Load1:            l1,
		Load5:            l5,
		Load15:           l15,
		NetRxBps:         int64(rxBps),
		NetTxBps:         int64(txBps),
		NetRxTotal:       int64(currRx),
		NetTxTotal:       int64(currTx),
		UptimeSec:        int64(uptimeSec),
	}, nil
}
