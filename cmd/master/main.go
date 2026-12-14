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

	"github.com/martin/vps-monitor/internal/api"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/hub"
	"github.com/martin/vps-monitor/internal/store"
)

const (
	persistInterval = 10 * time.Second
	offlineTimeout  = 15 * time.Second
	retentionWindow = 7 * 24 * time.Hour
	pruneInterval   = 1 * time.Hour
)

func main() {
	listenAddr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	dbPath := flag.String("db", "./data/vps-monitor.db", "SQLite database path")
	trustProxy := flag.Bool("trust-proxy", false, "Trust CF-Connecting-IP / X-Forwarded-For headers")
	insecureDev := flag.Bool("insecure-dev", false, "Disable Secure flag on session cookies for local HTTP development")
	flag.Parse()

	if !*trustProxy && strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY")), "true") {
		*trustProxy = true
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

	generatedPass, sessionSecret, err := auth.EnsureBootstrapAuth(ctx, st, os.Getenv("ADMIN_PASSWORD"))
	if err != nil {
		log.Fatalf("bootstrap auth: %v", err)
	}
	if generatedPass != "" {
		fmt.Printf("Initial admin password (save this now, it will not be shown again): %s\n", generatedPass)
	}

	h := hub.New(st, persistInterval, offlineTimeout)
	if err := h.LoadNodes(ctx); err != nil {
		log.Fatalf("load nodes: %v", err)
	}
	go h.RunOfflineSweeper(ctx)
	go runRetentionPruner(ctx, st)

	limiter := auth.NewLoginLimiter(5, 15*time.Minute)
	handler := api.NewRouter(api.Config{
		SessionSecret: sessionSecret,
		TrustProxy:    *trustProxy,
		InsecureDev:   *insecureDev,
	}, st, h, limiter, embeddedStaticFS())

	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("vps-master listening on %s (trust_proxy=%v, insecure_dev=%v)", *listenAddr, *trustProxy, *insecureDev)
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

func runRetentionPruner(ctx context.Context, st *store.Store) {
	ticker := time.NewTicker(pruneInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			cutoff := now.Add(-retentionWindow).Unix()
			if deleted, err := st.PruneMetricsOlderThan(ctx, cutoff); err != nil {
				log.Printf("retention prune error: %v", err)
			} else if deleted > 0 {
				log.Printf("retention pruned %d old metric samples", deleted)
			}
		}
	}
}
