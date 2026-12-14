package collector

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// CPUTimes holds cumulative CPU jiffies parsed from /proc/stat.
type CPUTimes struct {
	Idle   uint64
	IOWait uint64
	Total  uint64
}

// ParseProcStat parses the aggregate "cpu" line from /proc/stat.
func ParseProcStat(content string) (CPUTimes, error) {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "cpu" {
			continue
		}
		// Require at least user, nice, system, idle.
		if len(fields) < 5 {
			return CPUTimes{}, fmt.Errorf("unexpected cpu line field count: %d", len(fields))
		}
		// Sum the first 8 columns (user..steal); guest/guest_nice are already included in user/nice.
		limit := len(fields)
		if limit > 9 {
			limit = 9
		}
		var total, idle, iowait uint64
		for i := 1; i < limit; i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return CPUTimes{}, fmt.Errorf("parse cpu field %d: %w", i, err)
			}
			total += v
			// fields[4] is idle, fields[5] is iowait.
			switch i {
			case 4:
				idle = v
			case 5:
				iowait = v
			}
		}
		return CPUTimes{Idle: idle, IOWait: iowait, Total: total}, nil
	}
	return CPUTimes{}, errors.New("cpu line not found in /proc/stat")
}

// ComputeCPUPercent calculates CPU utilization percentage between two CPUTimes snapshots.
func ComputeCPUPercent(prev, curr CPUTimes) float64 {
	if curr.Total <= prev.Total {
		return 0
	}
	totalDelta := curr.Total - prev.Total
	var idleDelta uint64
	if curr.Idle > prev.Idle {
		idleDelta += curr.Idle - prev.Idle
	}
	if curr.IOWait > prev.IOWait {
		idleDelta += curr.IOWait - prev.IOWait
	}
	if idleDelta >= totalDelta {
		return 0
	}
	pct := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
	return math.Max(0, math.Min(100, pct))
}

// ComputeCPUIOWaitPercent calculates CPU iowait percentage between two CPUTimes snapshots.
func ComputeCPUIOWaitPercent(prev, curr CPUTimes) float64 {
	if curr.Total <= prev.Total || curr.IOWait <= prev.IOWait {
		return 0
	}
	totalDelta := curr.Total - prev.Total
	iowaitDelta := curr.IOWait - prev.IOWait
	if iowaitDelta >= totalDelta {
		return 100
	}
	pct := float64(iowaitDelta) / float64(totalDelta) * 100.0
	return math.Max(0, math.Min(100, pct))
}

// ParseProcMeminfo parses /proc/meminfo and returns memory and swap totals and usage in bytes.
// It uses MemAvailable when present and falls back to MemFree + Buffers + Cached on older kernels.
func ParseProcMeminfo(content string) (memTotal, memUsed, swapTotal, swapUsed uint64, err error) {
	var (
		hasMemTotal     bool
		hasMemAvailable bool
		memAvailableKB  uint64
		memFreeKB       uint64
		buffersKB       uint64
		cachedKB        uint64
		swapTotalKB     uint64
		swapFreeKB      uint64
		memTotalKB      uint64
	)

	for _, line := range strings.Split(content, "\n") {
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		rest := strings.Fields(line[colon+1:])
		if len(rest) == 0 {
			continue
		}
		val, parseErr := strconv.ParseUint(rest[0], 10, 64)
		if parseErr != nil {
			continue
		}
		switch key {
		case "MemTotal":
			memTotalKB = val
			hasMemTotal = true
		case "MemAvailable":
			memAvailableKB = val
			hasMemAvailable = true
		case "MemFree":
			memFreeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		case "SwapTotal":
			swapTotalKB = val
		case "SwapFree":
			swapFreeKB = val
		}
	}

	if !hasMemTotal {
		return 0, 0, 0, 0, errors.New("MemTotal not found in /proc/meminfo")
	}

	availKB := memAvailableKB
	if !hasMemAvailable {
		availKB = memFreeKB + buffersKB + cachedKB
	}
	var memUsedKB uint64
	if memTotalKB > availKB {
		memUsedKB = memTotalKB - availKB
	}

	var swapUsedKB uint64
	if swapTotalKB > swapFreeKB {
		swapUsedKB = swapTotalKB - swapFreeKB
	}

	const kib = 1024
	return memTotalKB * kib, memUsedKB * kib, swapTotalKB * kib, swapUsedKB * kib, nil
}

// ParseProcLoadavg parses the 1-, 5-, and 15-minute load averages from /proc/loadavg.
func ParseProcLoadavg(content string) (l1, l5, l15 float64, err error) {
	fields := strings.Fields(content)
	if len(fields) < 3 {
		return 0, 0, 0, fmt.Errorf("unexpected /proc/loadavg field count: %d", len(fields))
	}
	l1, err = strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("parse load1: %w", err)
	}
	l5, err = strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("parse load5: %w", err)
	}
	l15, err = strconv.ParseFloat(fields[2], 64)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("parse load15: %w", err)
	}
	return l1, l5, l15, nil
}

var virtualInterfacePrefixes = []string{
	"docker",
	"veth",
	"br-",
	"virbr",
	"tailscale",
	"wg",
	"tun",
	"cni",
	"flannel",
}

// IsVirtualInterface reports whether iface is a loopback, container, or tunnel interface
// that should be excluded from physical host network totals.
func IsVirtualInterface(name string) bool {
	if name == "lo" {
		return true
	}
	for _, prefix := range virtualInterfacePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// ParseProcNetDev parses /proc/net/dev and sums rx/tx bytes across non-virtual interfaces.
func ParseProcNetDev(content string) (rxBytes, txBytes uint64, err error) {
	for _, line := range strings.Split(content, "\n") {
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if iface == "" || IsVirtualInterface(iface) {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			return 0, 0, fmt.Errorf("unexpected /proc/net/dev field count for %s: %d", iface, len(fields))
		}
		rx, parseErr := strconv.ParseUint(fields[0], 10, 64)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse rx bytes for %s: %w", iface, parseErr)
		}
		tx, parseErr := strconv.ParseUint(fields[8], 10, 64)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse tx bytes for %s: %w", iface, parseErr)
		}
		rxBytes += rx
		txBytes += tx
	}
	return rxBytes, txBytes, nil
}

// ComputeNetRates computes bytes/sec for rx and tx, clamping counter resets to 0.
func ComputeNetRates(prevRx, prevTx, currRx, currTx uint64, elapsedSec float64) (rxBps, txBps uint64) {
	if elapsedSec <= 0 {
		return 0, 0
	}
	var rxDelta, txDelta uint64
	if currRx >= prevRx {
		rxDelta = currRx - prevRx
	}
	if currTx >= prevTx {
		txDelta = currTx - prevTx
	}
	return uint64(float64(rxDelta) / elapsedSec), uint64(float64(txDelta) / elapsedSec)
}

// ParseProcUptime parses the system uptime in whole seconds from /proc/uptime.
func ParseProcUptime(content string) (uint64, error) {
	fields := strings.Fields(content)
	if len(fields) < 1 {
		return 0, errors.New("empty /proc/uptime")
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("parse uptime: %w", err)
	}
	if secs < 0 {
		return 0, nil
	}
	return uint64(secs), nil
}

type diskstatEntry struct {
	name         string
	readSectors  uint64
	writeSectors uint64
}

func isIgnoredBlockDevice(name string) bool {
	return strings.HasPrefix(name, "loop") ||
		strings.HasPrefix(name, "ram") ||
		strings.HasPrefix(name, "zram")
}

func isPartitionOfPresentDisk(name string, present map[string]bool) bool {
	noDigits := strings.TrimRight(name, "0123456789")
	if len(noDigits) == len(name) || noDigits == "" {
		return false
	}
	if present[noDigits] {
		return true
	}
	if strings.HasSuffix(noDigits, "p") && len(noDigits) > 1 {
		base := noDigits[:len(noDigits)-1]
		if present[base] {
			return true
		}
	}
	return false
}

// ParseProcDiskstats parses /proc/diskstats and sums read/written bytes (512B sectors)
// across physical block devices, skipping loop*/ram*/zram* and partitions when the whole disk exists.
func ParseProcDiskstats(content string) (readBytes, writeBytes uint64, err error) {
	const sectorSize = 512

	var entries []diskstatEntry
	present := make(map[string]bool)

	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		name := fields[2]
		if name == "" || isIgnoredBlockDevice(name) {
			continue
		}
		readSec, parseErr := strconv.ParseUint(fields[5], 10, 64)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse sectors read for %s: %w", name, parseErr)
		}
		writeSec, parseErr := strconv.ParseUint(fields[9], 10, 64)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse sectors written for %s: %w", name, parseErr)
		}
		present[name] = true
		entries = append(entries, diskstatEntry{
			name:         name,
			readSectors:  readSec,
			writeSectors: writeSec,
		})
	}

	for _, e := range entries {
		if isPartitionOfPresentDisk(e.name, present) {
			continue
		}
		readBytes += e.readSectors * sectorSize
		writeBytes += e.writeSectors * sectorSize
	}
	return readBytes, writeBytes, nil
}
