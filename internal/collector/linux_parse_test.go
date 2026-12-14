package collector

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"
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

func TestParseProcNetDev_FiltersVirtualNICs(t *testing.T) {
	fixture := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 9999999   1234    0    0    0     0          0         0  9999999   1234    0    0    0     0       0          0
docker0: 8888888  1000    0    0    0     0          0         0  8888888   1000    0    0    0     0       0          0
veth123: 7777777  1000    0    0    0     0          0         0  7777777   1000    0    0    0     0       0          0
br-abc: 6666666   1000    0    0    0     0          0         0  6666666   1000    0    0    0     0       0          0
virbr0: 5555555   1000    0    0    0     0          0         0  5555555   1000    0    0    0     0       0          0
tailscale0: 4444444 1000  0    0    0     0          0         0  4444444   1000    0    0    0     0       0          0
   wg0: 3333333   1000    0    0    0     0          0         0  3333333   1000    0    0    0     0       0          0
  tun0: 2222222   1000    0    0    0     0          0         0  2222222   1000    0    0    0     0       0          0
  cni0: 1111111   1000    0    0    0     0          0         0  1111111   1000    0    0    0     0       0          0
flannel.1: 111111 1000    0    0    0     0          0         0   111111   1000    0    0    0     0       0          0
  eth0: 1000000    500    0    0    0     0          0         0  2000000    600    0    0    0     0       0          0
  ens3:  500000    250    0    0    0     0          0         0   250000    100    0    0    0     0       0          0
`
	rx, tx, err := ParseProcNetDev(fixture)
	if err != nil {
		t.Fatalf("ParseProcNetDev() error: %v", err)
	}
	if rx != 1500000 || tx != 2250000 {
		t.Fatalf("ParseProcNetDev() = (rx=%d, tx=%d), want (1500000, 2250000)", rx, tx)
	}
}

func TestCollector_TermuxEACCESFallback(t *testing.T) {
	col := &procCollector{
		diskPath: "/data/data/com.termux/files/usr",
		readFile: func(path string) ([]byte, error) {
			switch path {
			case "/proc/stat", "/proc/net/dev":
				return nil, fmt.Errorf("open %s: %w", path, os.ErrPermission)
			case "/proc/meminfo":
				return []byte("MemTotal: 4096000 kB\nMemAvailable: 2048000 kB\nSwapTotal: 1024000 kB\nSwapFree: 512000 kB\n"), nil
			case "/proc/loadavg":
				return []byte("0.85 0.70 0.55 1/120 4242\n"), nil
			case "/proc/uptime":
				return []byte("7200.50 14400.00\n"), nil
			default:
				return nil, fmt.Errorf("unexpected path %s", path)
			}
		},
		diskUsage: func(path string) (diskStat, error) {
			if path != "/data/data/com.termux/files/usr" {
				return diskStat{}, fmt.Errorf("unexpected disk path: %s", path)
			}
			return diskStat{
				TotalBytes: 64 * 1024 * 1024 * 1024,
				UsedBytes:  16 * 1024 * 1024 * 1024,
			}, nil
		},
		hostname: func() (string, error) { return "termux-s20fe", nil },
		now:      time.Now,
	}

	col.prime(0)

	m, err := col.Sample()
	if err != nil {
		t.Fatalf("Sample() failed on EACCES for /proc/stat and /proc/net/dev: %v", err)
	}
	if m.CPUPercent != 0 {
		t.Errorf("CPUPercent = %v, want 0 on EACCES", m.CPUPercent)
	}
	if m.NetRxBps != 0 || m.NetTxBps != 0 || m.NetRxTotal != 0 || m.NetTxTotal != 0 {
		t.Errorf("net metrics = (%d, %d, %d, %d), want all 0 on EACCES", m.NetRxBps, m.NetTxBps, m.NetRxTotal, m.NetTxTotal)
	}
	if m.MemUsedBytes != 2048000*1024 {
		t.Errorf("MemUsedBytes = %d, want %d", m.MemUsedBytes, 2048000*1024)
	}
	if m.SwapUsedBytes != 512000*1024 {
		t.Errorf("SwapUsedBytes = %d, want %d", m.SwapUsedBytes, 512000*1024)
	}
	if m.DiskUsedBytes != 16*1024*1024*1024 {
		t.Errorf("DiskUsedBytes = %d, want %d", m.DiskUsedBytes, 16*1024*1024*1024)
	}
	if m.Load1 != 0.85 || m.Load5 != 0.70 || m.Load15 != 0.55 {
		t.Errorf("loads = (%v, %v, %v), want (0.85, 0.70, 0.55)", m.Load1, m.Load5, m.Load15)
	}
	if m.UptimeSec != 7200 {
		t.Errorf("UptimeSec = %d, want 7200", m.UptimeSec)
	}
}

func TestCollector_PrimePreventsZeroFirstSample(t *testing.T) {
	tick := 0
	t0 := time.Unix(1700000000, 0)
	col := &procCollector{
		diskPath: "/",
		readFile: func(path string) ([]byte, error) {
			switch path {
			case "/proc/stat":
				if tick == 0 {
					return []byte("cpu  100 0 100 800 0 0 0 0\n"), nil
				}
				return []byte("cpu  200 0 200 1000 0 0 0 0\n"), nil
			case "/proc/net/dev":
				if tick == 0 {
					return []byte("eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\n"), nil
				}
				return []byte("eth0: 3000 0 0 0 0 0 0 0 6000 0 0 0 0 0 0 0\n"), nil
			case "/proc/meminfo":
				return []byte("MemTotal: 1024 kB\nMemAvailable: 512 kB\n"), nil
			case "/proc/loadavg":
				return []byte("0.10 0.20 0.30 1/10 100\n"), nil
			case "/proc/uptime":
				return []byte("100.0 200.0\n"), nil
			default:
				return nil, fmt.Errorf("unexpected path %s", path)
			}
		},
		diskUsage: func(string) (diskStat, error) {
			return diskStat{TotalBytes: 1000, UsedBytes: 500}, nil
		},
		hostname: func() (string, error) { return "test-host", nil },
		now: func() time.Time {
			if tick == 0 {
				return t0
			}
			return t0.Add(2 * time.Second)
		},
	}

	col.prime(0)
	tick = 1
	m, err := col.Sample()
	if err != nil {
		t.Fatalf("Sample() error: %v", err)
	}
	if math.Abs(m.CPUPercent-50.0) > 1e-6 {
		t.Errorf("CPUPercent on first Sample() after prime = %v, want 50.0", m.CPUPercent)
	}
	if m.NetRxBps != 1000 || m.NetTxBps != 2000 {
		t.Errorf("Net rates on first Sample() after prime = (%d, %d), want (1000, 2000)", m.NetRxBps, m.NetTxBps)
	}
}

func TestDetectDiskPath(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("PREFIX", tmpDir)

	if got := DetectDiskPath("/custom/mount"); got != "/custom/mount" {
		t.Errorf("DetectDiskPath(override) = %q, want /custom/mount", got)
	}
	if got := DetectDiskPath(""); got != tmpDir {
		t.Errorf("DetectDiskPath(PREFIX) = %q, want %q", got, tmpDir)
	}
	t.Setenv("PREFIX", "/nonexistent/termux/prefix/path")
	if got := DetectDiskPath(""); got != "/" {
		t.Errorf("DetectDiskPath(fallback) = %q, want /", got)
	}
}
