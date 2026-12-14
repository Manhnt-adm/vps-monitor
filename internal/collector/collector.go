package collector

import (
	"context"
	"os"
	"runtime"
	"strings"

	"github.com/martin/vps-monitor/internal/protocol"
)

// Options configures a Collector instance.
type Options struct {
	DiskPath string
}

// Collector gathers host metadata and point-in-time system telemetry.
type Collector interface {
	HostInfo(agentVersion string) (protocol.HostInfo, error)
	Sample() (protocol.Metrics, error)
	CollectRuntime(ctx context.Context) (protocol.RuntimeSnapshot, error)
}

// New returns a platform-appropriate Collector implementation with default options.
func New() Collector {
	return NewWithOptions(Options{})
}

// NewWithOptions returns a platform-appropriate Collector configured with opts.
func NewWithOptions(opts Options) Collector {
	return newCollector(opts)
}

// DetectDiskPath selects the filesystem path to monitor for disk usage.
// Precedence: explicit override -> Termux $PREFIX (if set and exists) -> /data on Android -> /.
func DetectDiskPath(override string) string {
	if p := strings.TrimSpace(override); p != "" {
		return p
	}
	if prefix := strings.TrimSpace(os.Getenv("PREFIX")); prefix != "" {
		if _, err := os.Stat(prefix); err == nil {
			return prefix
		}
	}
	if runtime.GOOS == "android" {
		return "/data"
	}
	return "/"
}
