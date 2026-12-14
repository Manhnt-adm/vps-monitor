package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/martin/vps-monitor/internal/collector"
)

var (
	version    = "dev"
	updateRepo = "Manhnt-adm/vps-monitor"
)

func main() {
	var (
		masterURL   string
		token       string
		diskPath    string
		repo        string
		interval    time.Duration
		showVersion bool
	)

	flag.StringVar(&masterURL, "master", os.Getenv("VPSMON_MASTER"), "Master server URL (env: VPSMON_MASTER)")
	flag.StringVar(&token, "token", os.Getenv("VPSMON_TOKEN"), "Agent bearer token (env: VPSMON_TOKEN)")
	flag.StringVar(&diskPath, "disk-path", os.Getenv("VPSMON_DISK_PATH"), "Disk path to monitor (env: VPSMON_DISK_PATH; auto-detected on Termux/Android)")
	flag.StringVar(&repo, "update-repo", updateRepo, "GitHub owner/repo for agent self-updates")
	flag.DurationVar(&interval, "interval", defaultInterval, "Telemetry sampling and push interval")
	flag.BoolVar(&showVersion, "version", false, "Print agent version and exit")
	flag.Parse()

	if showVersion {
		fmt.Println(version)
		return
	}

	if err := CheckPendingUpdateRollback(version); err != nil {
		log.Printf("pending update rollback check: %v", err)
	}

	if strings.TrimSpace(masterURL) == "" {
		fmt.Fprintln(os.Stderr, "error: --master (or VPSMON_MASTER) is required")
		flag.Usage()
		os.Exit(2)
	}
	if strings.TrimSpace(token) == "" {
		fmt.Fprintln(os.Stderr, "error: --token (or VPSMON_TOKEN) is required")
		flag.Usage()
		os.Exit(2)
	}
	if interval <= 0 {
		fmt.Fprintln(os.Stderr, "error: --interval must be > 0")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := Config{
		MasterURL:  masterURL,
		Token:      token,
		Version:    version,
		UpdateRepo: repo,
		Interval:   interval,
	}

	col := collector.NewWithOptions(collector.Options{
		DiskPath: diskPath,
	})
	if err := Run(ctx, cfg, col); err != nil {
		log.Fatalf("vps-agent failed: %v", err)
	}
}
