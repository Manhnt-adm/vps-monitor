//go:build linux

package collector

import (
	"os"
	"syscall"
	"time"
)

const baselineWarmup = 250 * time.Millisecond

func newCollector(opts Options) Collector {
	c := &procCollector{
		diskPath:  DetectDiskPath(opts.DiskPath),
		readFile:  os.ReadFile,
		diskUsage: linuxDiskUsage,
		hostname:  os.Hostname,
		now:       time.Now,
	}
	c.prime(baselineWarmup)
	return c
}

func linuxDiskUsage(path string) (diskStat, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return diskStat{}, err
	}
	total := int64(st.Blocks) * int64(st.Bsize)
	var usedBlocks uint64
	if st.Blocks > st.Bavail {
		usedBlocks = st.Blocks - st.Bavail
	}
	used := int64(usedBlocks) * int64(st.Bsize)
	return diskStat{
		TotalBytes: total,
		UsedBytes:  used,
	}, nil
}
