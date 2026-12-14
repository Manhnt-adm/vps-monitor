package collector

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/martin/vps-monitor/internal/protocol"
)

const (
	maxTopProcesses = 20
	topSliceLimit   = 15
	maxServices     = 60
	maxContainers   = 40
)

// ParseProcPIDStat parses /proc/<pid>/stat and returns process name, state, and utime+stime ticks.
func ParseProcPIDStat(content string) (name, state string, ticks uint64, err error) {
	openIdx := strings.IndexByte(content, '(')
	closeIdx := strings.LastIndexByte(content, ')')
	if openIdx < 0 || closeIdx <= openIdx {
		return "", "", 0, errors.New("malformed /proc/<pid>/stat: missing comm parentheses")
	}
	name = content[openIdx+1 : closeIdx]
	rest := strings.Fields(content[closeIdx+1:])
	if len(rest) < 13 {
		return "", "", 0, fmt.Errorf("unexpected /proc/<pid>/stat field count: %d", len(rest))
	}
	state = rest[0]
	utime, err := strconv.ParseUint(rest[11], 10, 64)
	if err != nil {
		return "", "", 0, fmt.Errorf("parse utime: %w", err)
	}
	stime, err := strconv.ParseUint(rest[12], 10, 64)
	if err != nil {
		return "", "", 0, fmt.Errorf("parse stime: %w", err)
	}
	return name, state, utime + stime, nil
}

// ParseProcPIDStatm parses /proc/<pid>/statm and returns resident memory in bytes.
func ParseProcPIDStatm(content string, pageSize int64) (int64, error) {
	if pageSize <= 0 {
		pageSize = 4096
	}
	fields := strings.Fields(content)
	if len(fields) < 2 {
		return 0, fmt.Errorf("unexpected /proc/<pid>/statm field count: %d", len(fields))
	}
	rssPages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse rss pages: %w", err)
	}
	if rssPages < 0 {
		return 0, nil
	}
	return rssPages * pageSize, nil
}

// ComputeProcCPUPercent calculates a process's CPU usage percentage over a tick delta.
func ComputeProcCPUPercent(prevTicks, currTicks, totalDelta uint64) float64 {
	if totalDelta == 0 || currTicks <= prevTicks {
		return 0
	}
	pct := float64(currTicks-prevTicks) / float64(totalDelta) * 100.0
	return math.Max(0, math.Min(100, pct))
}

// SelectTopProcesses returns the deduplicated union of the Top 15 CPU and Top 15 RAM
// processes, capped at 20 and sorted by CPU desc then RAM desc.
func SelectTopProcesses(procs []protocol.ProcessInfo) []protocol.ProcessInfo {
	if len(procs) == 0 {
		return nil
	}

	byCPU := make([]protocol.ProcessInfo, len(procs))
	copy(byCPU, procs)
	sort.Slice(byCPU, func(i, j int) bool {
		if byCPU[i].CPUPercent != byCPU[j].CPUPercent {
			return byCPU[i].CPUPercent > byCPU[j].CPUPercent
		}
		if byCPU[i].MemBytes != byCPU[j].MemBytes {
			return byCPU[i].MemBytes > byCPU[j].MemBytes
		}
		return byCPU[i].PID < byCPU[j].PID
	})

	byRAM := make([]protocol.ProcessInfo, len(procs))
	copy(byRAM, procs)
	sort.Slice(byRAM, func(i, j int) bool {
		if byRAM[i].MemBytes != byRAM[j].MemBytes {
			return byRAM[i].MemBytes > byRAM[j].MemBytes
		}
		if byRAM[i].CPUPercent != byRAM[j].CPUPercent {
			return byRAM[i].CPUPercent > byRAM[j].CPUPercent
		}
		return byRAM[i].PID < byRAM[j].PID
	})

	seen := make(map[int]bool, maxTopProcesses)
	selected := make([]protocol.ProcessInfo, 0, maxTopProcesses)

	for i := 0; i < len(byCPU) && i < topSliceLimit; i++ {
		if !seen[byCPU[i].PID] {
			seen[byCPU[i].PID] = true
			selected = append(selected, byCPU[i])
		}
	}
	for i := 0; i < len(byRAM) && i < topSliceLimit; i++ {
		if !seen[byRAM[i].PID] {
			seen[byRAM[i].PID] = true
			selected = append(selected, byRAM[i])
		}
	}

	sort.Slice(selected, func(i, j int) bool {
		if selected[i].CPUPercent != selected[j].CPUPercent {
			return selected[i].CPUPercent > selected[j].CPUPercent
		}
		if selected[i].MemBytes != selected[j].MemBytes {
			return selected[i].MemBytes > selected[j].MemBytes
		}
		return selected[i].PID < selected[j].PID
	})

	if len(selected) > maxTopProcesses {
		selected = selected[:maxTopProcesses]
	}
	return selected
}

// ParseSystemctlUnits parses `systemctl list-units --type=service --state=running,failed --no-pager --no-legend --plain`
// output, sorting failed units first and capping at 60 entries.
func ParseSystemctlUnits(output string) []protocol.ServiceInfo {
	var services []protocol.ServiceInfo
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "●")
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		services = append(services, protocol.ServiceInfo{
			Name:        fields[0],
			ActiveState: fields[2],
			SubState:    fields[3],
			Description: desc,
		})
	}

	sort.Slice(services, func(i, j int) bool {
		iFailed := services[i].ActiveState == "failed"
		jFailed := services[j].ActiveState == "failed"
		if iFailed != jFailed {
			return iFailed
		}
		return services[i].Name < services[j].Name
	})

	if len(services) > maxServices {
		services = services[:maxServices]
	}
	return services
}

type dockerContainerJSON struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	Image  string   `json:"Image"`
	State  string   `json:"State"`
	Status string   `json:"Status"`
}

// ParseDockerContainers parses the JSON response from Docker Engine API GET /containers/json?all=1.
func ParseDockerContainers(body []byte) ([]protocol.ContainerInfo, error) {
	var raw []dockerContainerJSON
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}

	out := make([]protocol.ContainerInfo, 0, len(raw))
	for _, c := range raw {
		id := c.ID
		if len(id) > 12 {
			id = id[:12]
		}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		out = append(out, protocol.ContainerInfo{
			ID:     id,
			Name:   name,
			Image:  c.Image,
			State:  c.State,
			Status: c.Status,
		})
		if len(out) >= maxContainers {
			break
		}
	}
	return out, nil
}
