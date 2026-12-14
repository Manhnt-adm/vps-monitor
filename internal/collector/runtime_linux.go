//go:build linux

package collector

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
)

const (
	systemdTimeout   = 2 * time.Second
	dockerTimeout    = 2 * time.Second
	dockerMaxBodyLen = 512 * 1024
	defaultDockerSock = "/var/run/docker.sock"
)

func (c *procCollector) CollectRuntime(ctx context.Context) (protocol.RuntimeSnapshot, error) {
	snap := protocol.RuntimeSnapshot{
		CollectedAt: c.now().Unix(),
	}

	if procs, ok := c.collectProcesses(); ok {
		snap.Capabilities.Processes = true
		snap.Processes = procs
	}

	if services, ok := collectSystemdServices(ctx); ok {
		snap.Capabilities.Systemd = true
		snap.Services = services
	}

	if containers, ok := collectDockerContainers(ctx); ok {
		snap.Capabilities.Docker = true
		snap.Containers = containers
	}

	return snap, nil
}

func (c *procCollector) collectProcesses() ([]protocol.ProcessInfo, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}

	var memTotalBytes uint64
	if memBytes, err := c.readFile("/proc/meminfo"); err == nil {
		if mt, _, _, _, parseErr := ParseProcMeminfo(string(memBytes)); parseErr == nil {
			memTotalBytes = mt
		}
	}

	var currTotalTicks uint64
	if statBytes, err := c.readFile("/proc/stat"); err == nil {
		if cpu, parseErr := ParseProcStat(string(statBytes)); parseErr == nil {
			currTotalTicks = cpu.Total
		}
	}

	c.mu.Lock()
	prevTicks := c.prevProcTicks
	prevTotal := c.prevProcTotalTicks
	c.mu.Unlock()

	var totalDelta uint64
	if prevTotal > 0 && currTotalTicks > prevTotal {
		totalDelta = currTotalTicks - prevTotal
	}

	pageSize := int64(os.Getpagesize())
	nextTicks := make(map[int]uint64, len(entries))
	procs := make([]protocol.ProcessInfo, 0, len(entries))

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}

		pidDir := filepath.Join("/proc", entry.Name())
		statBytes, err := c.readFile(filepath.Join(pidDir, "stat"))
		if err != nil {
			continue
		}
		name, state, ticks, err := ParseProcPIDStat(string(statBytes))
		if err != nil {
			continue
		}
		nextTicks[pid] = ticks

		var memBytes int64
		if statmBytes, err := c.readFile(filepath.Join(pidDir, "statm")); err == nil {
			if mb, parseErr := ParseProcPIDStatm(string(statmBytes), pageSize); parseErr == nil {
				memBytes = mb
			}
		}

		var memPct float64
		if memTotalBytes > 0 && memBytes > 0 {
			memPct = float64(memBytes) / float64(memTotalBytes) * 100.0
			if memPct > 100 {
				memPct = 100
			}
		}

		var cpuPct float64
		if totalDelta > 0 && prevTicks != nil {
			if pt, ok := prevTicks[pid]; ok {
				cpuPct = ComputeProcCPUPercent(pt, ticks, totalDelta)
			}
		}

		cmdline := ""
		if cmdBytes, err := c.readFile(filepath.Join(pidDir, "cmdline")); err == nil {
			cmdline = RedactCmdline(string(cmdBytes))
		}
		if cmdline == "" && name != "" {
			cmdline = "[" + name + "]"
		}

		procs = append(procs, protocol.ProcessInfo{
			PID:        pid,
			Name:       name,
			State:      state,
			CPUPercent: cpuPct,
			MemBytes:   memBytes,
			MemPercent: memPct,
			Cmdline:    cmdline,
		})
	}

	c.mu.Lock()
	c.prevProcTicks = nextTicks
	c.prevProcTotalTicks = currTotalTicks
	c.mu.Unlock()

	return SelectTopProcesses(procs), true
}

func collectSystemdServices(ctx context.Context) ([]protocol.ServiceInfo, bool) {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return nil, false
	}

	sctx, cancel := context.WithTimeout(ctx, systemdTimeout)
	defer cancel()

	cmd := exec.CommandContext(
		sctx,
		"systemctl",
		"list-units",
		"--type=service",
		"--state=running,failed",
		"--no-pager",
		"--no-legend",
		"--plain",
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	return ParseSystemctlUnits(string(out)), true
}

func collectDockerContainers(ctx context.Context) ([]protocol.ContainerInfo, bool) {
	host := strings.TrimSpace(os.Getenv("VPSMON_DOCKER_HOST"))
	if host == "" {
		host = defaultDockerSock
	}

	var client *http.Client
	var url string

	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		client = &http.Client{Timeout: dockerTimeout}
		url = strings.TrimRight(host, "/") + "/containers/json?all=1"
	} else {
		sockPath := strings.TrimPrefix(host, "unix://")
		if _, err := os.Stat(sockPath); err != nil {
			return nil, false
		}
		transport := &http.Transport{
			DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(dctx, "unix", sockPath)
			},
		}
		client = &http.Client{
			Timeout:   dockerTimeout,
			Transport: transport,
		}
		url = "http://docker/containers/json?all=1"
	}

	dctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(dctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, dockerMaxBodyLen))
	if err != nil {
		return nil, false
	}
	containers, err := ParseDockerContainers(body)
	if err != nil {
		return nil, false
	}
	return containers, true
}
