package collector

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/martin/vps-monitor/internal/protocol"
)

func TestParseProcPIDStat(t *testing.T) {
	// Process name with spaces and nested parentheses.
	line := "1234 (Web Content (v2)) S 1 1234 1234 0 -1 4194304 100 0 0 0 1500 500 0 0 20 0 1 0 1000 10000 500"
	name, state, ticks, err := ParseProcPIDStat(line)
	if err != nil {
		t.Fatalf("ParseProcPIDStat() error: %v", err)
	}
	if name != "Web Content (v2)" {
		t.Errorf("name = %q, want %q", name, "Web Content (v2)")
	}
	if state != "S" {
		t.Errorf("state = %q, want S", state)
	}
	if ticks != 2000 {
		t.Errorf("ticks = %d, want 2000", ticks)
	}

	if _, _, _, err := ParseProcPIDStat("1234 broken"); err == nil {
		t.Fatal("expected error for malformed stat line")
	}
}

func TestParseProcPIDStatm(t *testing.T) {
	mem, err := ParseProcPIDStatm("5000 1200 300 10 0 400 0\n", 4096)
	if err != nil {
		t.Fatalf("ParseProcPIDStatm() error: %v", err)
	}
	if mem != 1200*4096 {
		t.Errorf("mem = %d, want %d", mem, 1200*4096)
	}
}

func TestComputeProcCPUPercent(t *testing.T) {
	got := ComputeProcCPUPercent(100, 350, 1000)
	if math.Abs(got-25.0) > 1e-6 {
		t.Errorf("ComputeProcCPUPercent() = %v, want 25.0", got)
	}
	if got := ComputeProcCPUPercent(350, 100, 1000); got != 0 {
		t.Errorf("ComputeProcCPUPercent(decreased) = %v, want 0", got)
	}
	if got := ComputeProcCPUPercent(100, 200, 0); got != 0 {
		t.Errorf("ComputeProcCPUPercent(zero delta) = %v, want 0", got)
	}
}

func TestSelectTopProcesses(t *testing.T) {
	var procs []protocol.ProcessInfo
	// 25 processes: 1..15 have high CPU, 16..25 have high RAM, 1 overlaps.
	for i := 1; i <= 25; i++ {
		cpu := float64(30 - i)
		mem := int64(i * 1024)
		if i > 15 {
			cpu = 0.1
			mem = int64(i * 1024 * 1024)
		}
		procs = append(procs, protocol.ProcessInfo{
			PID:        i,
			Name:       fmt.Sprintf("p%d", i),
			CPUPercent: cpu,
			MemBytes:   mem,
		})
	}

	top := SelectTopProcesses(procs)
	if len(top) != 20 {
		t.Fatalf("SelectTopProcesses() len = %d, want 20", len(top))
	}
	if top[0].PID != 1 {
		t.Errorf("top[0].PID = %d, want 1 (highest CPU)", top[0].PID)
	}
	seen := make(map[int]bool)
	for _, p := range top {
		if seen[p.PID] {
			t.Fatalf("duplicate PID %d in SelectTopProcesses()", p.PID)
		}
		seen[p.PID] = true
	}
}

func TestParseSystemctlUnits(t *testing.T) {
	output := `nginx.service          loaded active running A high performance web server
postgresql.service     loaded active running PostgreSQL RDBMS
broken-app.service     loaded failed failed  Broken Application Service
alpha-fail.service     loaded failed failed  Alpha Failed Service
`
	svcs := ParseSystemctlUnits(output)
	if len(svcs) != 4 {
		t.Fatalf("len(svcs) = %d, want 4", len(svcs))
	}
	// Failed units must be sorted first, alphabetically.
	if svcs[0].Name != "alpha-fail.service" || svcs[0].ActiveState != "failed" {
		t.Errorf("svcs[0] = %+v, want alpha-fail.service failed", svcs[0])
	}
	if svcs[1].Name != "broken-app.service" || svcs[1].ActiveState != "failed" {
		t.Errorf("svcs[1] = %+v, want broken-app.service failed", svcs[1])
	}
	if svcs[2].Name != "nginx.service" || svcs[2].Description != "A high performance web server" {
		t.Errorf("svcs[2] = %+v, unexpected", svcs[2])
	}

	// Verify 60-unit cap.
	var many strings.Builder
	for i := 0; i < 75; i++ {
		fmt.Fprintf(&many, "svc-%02d.service loaded active running Service %d\n", i, i)
	}
	if capped := ParseSystemctlUnits(many.String()); len(capped) != 60 {
		t.Errorf("capped len = %d, want 60", len(capped))
	}
}

func TestParseDockerContainers(t *testing.T) {
	body := `[
		{
			"Id": "abcdef1234567890fedcba0987654321",
			"Names": ["/vps-proxy"],
			"Image": "caddy:2-alpine",
			"State": "running",
			"Status": "Up 5 days"
		}
	]`
	got, err := ParseDockerContainers([]byte(body))
	if err != nil {
		t.Fatalf("ParseDockerContainers() error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].ID != "abcdef123456" || got[0].Name != "vps-proxy" || got[0].Image != "caddy:2-alpine" {
		t.Errorf("unexpected container: %+v", got[0])
	}
}
