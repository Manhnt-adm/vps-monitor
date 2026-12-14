package collector

import (
	"math"
	"testing"
)

func TestParseProcStat(t *testing.T) {
	fixture := `cpu  10132153 290696 3084719 46828483 16683 0 25195 0 0 0
cpu0 5066076 145348 1542359 23414241 8341 0 12597 0 0 0
intr 12345678
`
	got, err := ParseProcStat(fixture)
	if err != nil {
		t.Fatalf("ParseProcStat() unexpected error: %v", err)
	}
	wantIdle := uint64(46828483 + 16683)
	wantTotal := uint64(10132153 + 290696 + 3084719 + 46828483 + 16683 + 0 + 25195 + 0)
	if got.Idle != wantIdle || got.Total != wantTotal {
		t.Fatalf("ParseProcStat() = %+v, want Idle=%d Total=%d", got, wantIdle, wantTotal)
	}

	if _, err := ParseProcStat("intr 12345\n"); err == nil {
		t.Fatal("ParseProcStat() expected error when cpu line is missing")
	}
}

func TestComputeCPUPercent(t *testing.T) {
	prev := CPUTimes{Idle: 1000, Total: 2000}
	curr := CPUTimes{Idle: 1250, Total: 3000}
	// delta total = 1000, delta idle = 250 => 75.0%
	got := ComputeCPUPercent(prev, curr)
	if math.Abs(got-75.0) > 1e-6 {
		t.Fatalf("ComputeCPUPercent() = %v, want 75.0", got)
	}

	// Zero delta returns 0.
	if got := ComputeCPUPercent(curr, curr); got != 0 {
		t.Fatalf("ComputeCPUPercent(same) = %v, want 0", got)
	}

	// Decreased total returns 0.
	if got := ComputeCPUPercent(curr, prev); got != 0 {
		t.Fatalf("ComputeCPUPercent(decreased) = %v, want 0", got)
	}

	// Idle delta exceeding total delta is clamped to 0.
	if got := ComputeCPUPercent(CPUTimes{Idle: 100, Total: 200}, CPUTimes{Idle: 250, Total: 300}); got != 0 {
		t.Fatalf("ComputeCPUPercent(idle>total) = %v, want 0", got)
	}
}

func TestParseProcMeminfo_MemAvailableAndFallback(t *testing.T) {
	withAvail := `MemTotal:        1024000 kB
MemFree:          100000 kB
MemAvailable:     512000 kB
Buffers:           50000 kB
Cached:           200000 kB
SwapTotal:        512000 kB
SwapFree:         256000 kB
`
	memTotal, memUsed, swapTotal, swapUsed, err := ParseProcMeminfo(withAvail)
	if err != nil {
		t.Fatalf("ParseProcMeminfo(withAvail) error: %v", err)
	}
	if memTotal != 1024000*1024 || memUsed != (1024000-512000)*1024 {
		t.Fatalf("mem got total=%d used=%d", memTotal, memUsed)
	}
	if swapTotal != 512000*1024 || swapUsed != 256000*1024 {
		t.Fatalf("swap got total=%d used=%d", swapTotal, swapUsed)
	}

	fallback := `MemTotal:        1024000 kB
MemFree:          100000 kB
Buffers:           50000 kB
Cached:           200000 kB
SwapTotal:             0 kB
SwapFree:              0 kB
`
	memTotal, memUsed, swapTotal, swapUsed, err = ParseProcMeminfo(fallback)
	if err != nil {
		t.Fatalf("ParseProcMeminfo(fallback) error: %v", err)
	}
	wantUsed := uint64(1024000-(100000+50000+200000)) * 1024
	if memTotal != 1024000*1024 || memUsed != wantUsed {
		t.Fatalf("fallback mem got total=%d used=%d, want used=%d", memTotal, memUsed, wantUsed)
	}
	if swapTotal != 0 || swapUsed != 0 {
		t.Fatalf("fallback swap got total=%d used=%d, want 0/0", swapTotal, swapUsed)
	}

	if _, _, _, _, err := ParseProcMeminfo("MemFree: 100 kB\n"); err == nil {
		t.Fatal("ParseProcMeminfo() expected error when MemTotal missing")
	}
}

func TestParseProcLoadavg(t *testing.T) {
	l1, l5, l15, err := ParseProcLoadavg("0.42 1.15 0.98 2/184 19482\n")
	if err != nil {
		t.Fatalf("ParseProcLoadavg() error: %v", err)
	}
	if l1 != 0.42 || l5 != 1.15 || l15 != 0.98 {
		t.Fatalf("ParseProcLoadavg() = (%v, %v, %v), want (0.42, 1.15, 0.98)", l1, l5, l15)
	}

	if _, _, _, err := ParseProcLoadavg("0.42 1.15\n"); err == nil {
		t.Fatal("ParseProcLoadavg() expected error for truncated input")
	}
}

func TestParseProcNetDev_SkipsLoopback(t *testing.T) {
	fixture := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 9999999   1234    0    0    0     0          0         0  9999999   1234    0    0    0     0       0          0
  eth0: 1000000    500    0    0    0     0          0         0  2000000    600    0    0    0     0       0          0
  eth1:  500000    250    0    0    0     0          0         0   250000    100    0    0    0     0       0          0
`
	rx, tx, err := ParseProcNetDev(fixture)
	if err != nil {
		t.Fatalf("ParseProcNetDev() error: %v", err)
	}
	if rx != 1500000 || tx != 2250000 {
		t.Fatalf("ParseProcNetDev() = (rx=%d, tx=%d), want (1500000, 2250000)", rx, tx)
	}
}

func TestComputeNetRates_CounterResetGuard(t *testing.T) {
	// Normal positive delta over 2 seconds.
	rxBps, txBps := ComputeNetRates(1000, 2000, 5000, 6000, 2.0)
	if rxBps != 2000 || txBps != 2000 {
		t.Fatalf("ComputeNetRates(normal) = (%d, %d), want (2000, 2000)", rxBps, txBps)
	}

	// Counter reset: currRx < prevRx and currTx < prevTx MUST return 0 instead of underflowing uint64.
	rxBps, txBps = ComputeNetRates(50000, 80000, 1200, 300, 2.0)
	if rxBps != 0 || txBps != 0 {
		t.Fatalf("ComputeNetRates(counter reset) = (%d, %d), want (0, 0)", rxBps, txBps)
	}

	// Partial reset: only rx wrapped, tx normal.
	rxBps, txBps = ComputeNetRates(50000, 1000, 100, 3000, 2.0)
	if rxBps != 0 || txBps != 1000 {
		t.Fatalf("ComputeNetRates(partial reset) = (%d, %d), want (0, 1000)", rxBps, txBps)
	}

	// Zero or negative elapsed time returns 0.
	rxBps, txBps = ComputeNetRates(1000, 1000, 5000, 5000, 0)
	if rxBps != 0 || txBps != 0 {
		t.Fatalf("ComputeNetRates(elapsed=0) = (%d, %d), want (0, 0)", rxBps, txBps)
	}
}

func TestParseProcUptime(t *testing.T) {
	up, err := ParseProcUptime("123456.78 234567.89\n")
	if err != nil {
		t.Fatalf("ParseProcUptime() error: %v", err)
	}
	if up != 123456 {
		t.Fatalf("ParseProcUptime() = %d, want 123456", up)
	}

	if _, err := ParseProcUptime(""); err == nil {
		t.Fatal("ParseProcUptime() expected error for empty input")
	}
}
