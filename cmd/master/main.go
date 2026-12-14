package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/martin/vps-monitor/internal/alerts"
	"github.com/martin/vps-monitor/internal/api"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/hub"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

const (
	persistInterval      = 10 * time.Second
	offlineTimeout       = 10 * time.Second
	retentionWindow      = 7 * 24 * time.Hour
	alertRetentionWindow = 30 * 24 * time.Hour
	pruneInterval        = 1 * time.Hour
	renewalSweepInterval = 1 * time.Hour
)

var version = "dev"

func main() {
	listenAddr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	dbPath := flag.String("db", "./data/vps-monitor.db", "SQLite database path")
	proxyMode := flag.String("proxy-mode", auth.ProxyModeNone, "Client IP extraction mode: none, cloudflare, xff")
	trustProxy := flag.Bool("trust-proxy", false, "Deprecated alias for --proxy-mode=cloudflare")
	insecureDev := flag.Bool("insecure-dev", false, "Disable Secure flag on session cookies for local HTTP development")
	flag.Parse()

	mode := strings.ToLower(strings.TrimSpace(*proxyMode))
	if mode == "" {
		mode = strings.ToLower(strings.TrimSpace(os.Getenv("PROXY_MODE")))
	}
	if mode == "" {
		mode = auth.ProxyModeNone
	}
	if !*trustProxy && strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY")), "true") {
		*trustProxy = true
	}
	if *trustProxy && mode == auth.ProxyModeNone {
		mode = auth.ProxyModeCloudflare
	}
	switch mode {
	case auth.ProxyModeNone, auth.ProxyModeCloudflare, auth.ProxyModeXFF:
	default:
		log.Fatalf("invalid --proxy-mode %q: must be none, cloudflare, or xff", mode)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("close store: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	generatedPass, sessionSecret, sessionEpoch, err := auth.EnsureBootstrapAuth(ctx, st, os.Getenv("ADMIN_PASSWORD"))
	if err != nil {
		log.Fatalf("bootstrap auth: %v", err)
	}
	if generatedPass != "" {
		fmt.Printf("Initial admin password (save this now, it will not be shown again): %s\n", generatedPass)
	}

	h := hub.New(st, persistInterval, offlineTimeout)
	h.SetMasterVersion(version)
	alertEngine := alerts.NewEngine(st, func(ev protocol.AlertEvent) {
		h.BroadcastAlert(ev)
	})
	defer alertEngine.Close()
	h.SetAlertEngine(alertEngine)

	if err := h.LoadNodes(ctx); err != nil {
		log.Fatalf("load nodes: %v", err)
	}

	pruneOnce(ctx, st, time.Now())
	go h.RunOfflineSweeper(ctx)
	go runRetentionPruner(ctx, st)
	go runRenewalSweeper(ctx, h, alertEngine)

	limiter := auth.NewLoginLimiter(5, 15*time.Minute)
	agentLimiter := auth.NewTokenFailureLimiter(10, 5*time.Minute)
	handler := api.NewRouter(api.Config{
		MasterVersion:    version,
		SessionSecret:    sessionSecret,
		SessionEpoch:     sessionEpoch,
		ProxyMode:        mode,
		TrustProxy:       *trustProxy,
		InsecureDev:      *insecureDev,
		AgentAuthLimiter: agentLimiter,
		AlertEngine:      alertEngine,
	}, st, h, limiter, embeddedStaticFS())

	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("vps-master %s listening on %s (proxy_mode=%s, insecure_dev=%v)", version, *listenAddr, mode, *insecureDev)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		log.Println("shutting down vps-master...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("http shutdown: %v", err)
		}
	case err := <-errCh:
		if err != nil {
			log.Fatalf("http server error: %v", err)
		}
	}
}

func pruneOnce(ctx context.Context, st *store.Store, now time.Time) {
	metricCutoff := now.Add(-retentionWindow).Unix()
	if deleted, err := st.PruneMetricsOlderThan(ctx, metricCutoff); err != nil {
		log.Printf("retention prune metrics error: %v", err)
	} else if deleted > 0 {
		log.Printf("retention pruned %d old metric samples", deleted)
	}

	alertCutoff := now.Add(-alertRetentionWindow).Unix()
	if deleted, err := st.PruneAlertEventsOlderThan(ctx, alertCutoff); err != nil {
		log.Printf("retention prune alerts error: %v", err)
	} else if deleted > 0 {
		log.Printf("retention pruned %d old alert events", deleted)
	}
}

func runRetentionPruner(ctx context.Context, st *store.Store) {
	ticker := time.NewTicker(pruneInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			pruneOnce(ctx, st, now)
		}
	}
}

func runRenewalSweeper(ctx context.Context, h *hub.Hub, engine *alerts.Engine) {
	engine.EvaluateRenewalAll(ctx, h.Snapshot())

	ticker := time.NewTicker(renewalSweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			engine.EvaluateRenewalAll(ctx, h.Snapshot())
		}
	}
}
