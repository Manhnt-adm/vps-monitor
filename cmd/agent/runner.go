package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/collector"
	"github.com/martin/vps-monitor/internal/protocol"
)

const (
	defaultInterval     = 2 * time.Second
	runtimeInterval     = 20 * time.Second
	runtimeTimeout      = 10 * time.Second
	hostRefreshInterval = 60 * time.Second
	maxBackoff          = 30 * time.Second
	authBackoff         = 5 * time.Minute
	dialTimeout         = 10 * time.Second
	writeTimeout        = 5 * time.Second
	wsReadDeadline      = 35 * time.Second
	wsReadLimit         = 16 * 1024
)

var selfUpdateInFlight atomic.Bool

// ErrUnauthorized indicates the master rejected the agent bearer token with HTTP 401.
var ErrUnauthorized = errors.New("unauthorized: master rejected agent token (HTTP 401)")

// Config holds runtime settings for the telemetry agent.
type Config struct {
	MasterURL       string
	Token           string
	Version         string
	UpdateRepo      string
	Interval        time.Duration
	RuntimeInterval time.Duration
}

// NormalizeWSURL converts an HTTP(S) or WS(S) master base URL into the agent WebSocket endpoint URL.
func NormalizeWSURL(masterURL string) (string, error) {
	raw := strings.TrimSpace(masterURL)
	if raw == "" {
		return "", errors.New("master URL is required")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid master URL: %w", err)
	}
	if u.Host == "" {
		return "", fmt.Errorf("invalid master URL %q: missing host", masterURL)
	}

	switch strings.ToLower(u.Scheme) {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "wss", "ws":
		u.Scheme = strings.ToLower(u.Scheme)
	default:
		return "", fmt.Errorf("unsupported URL scheme %q: must be http, https, ws, or wss", u.Scheme)
	}

	cleanPath := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(cleanPath, "/api/agent/ws") {
		u.Path = cleanPath + "/api/agent/ws"
	} else {
		u.Path = cleanPath
	}

	return u.String(), nil
}

// NextBackoff returns the exponential reconnect delay for a zero-based attempt, capped at 30s.
func NextBackoff(attempt int) time.Duration {
	if attempt <= 0 {
		return time.Second
	}
	if attempt >= 5 {
		return maxBackoff
	}
	d := time.Second << attempt
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

func jitteredBackoff(attempt int) time.Duration {
	base := NextBackoff(attempt)
	// Apply +-20% jitter in [0.8, 1.2).
	factor := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(base) * factor)
}

func backoffForError(err error, attempt int) time.Duration {
	if errors.Is(err, ErrUnauthorized) {
		return authBackoff
	}
	return jitteredBackoff(attempt)
}

// Run streams host and telemetry metrics to the master server until ctx is canceled.
func Run(ctx context.Context, cfg Config, col collector.Collector) error {
	if col == nil {
		return errors.New("collector is required")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return errors.New("agent token is required")
	}
	wsURL, err := NormalizeWSURL(cfg.MasterURL)
	if err != nil {
		return err
	}
	if cfg.Interval <= 0 {
		cfg.Interval = defaultInterval
	}

	attempt := 0
	for {
		if ctx.Err() != nil {
			return nil
		}

		sessionStart := time.Now()
		err := streamSession(ctx, wsURL, cfg, col)
		if ctx.Err() != nil {
			return nil
		}

		if time.Since(sessionStart) >= maxBackoff {
			attempt = 0
		}
		wait := backoffForError(err, attempt)
		if errors.Is(err, ErrUnauthorized) {
			attempt = 0
			log.Printf("authentication rejected (%v); retrying in %s", err, wait.Round(time.Millisecond))
		} else {
			attempt++
			log.Printf("connection closed (%v); reconnecting in %s", err, wait.Round(time.Millisecond))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func streamSession(ctx context.Context, wsURL string, cfg Config, col collector.Collector) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: dialTimeout,
	}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+cfg.Token)

	conn, resp, err := dialer.DialContext(ctx, wsURL, headers)
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("%w: %v", ErrUnauthorized, err)
		}
		return fmt.Errorf("dial %s: %w", wsURL, err)
	}
	defer conn.Close()

	conn.SetReadLimit(wsReadLimit)
	if err := conn.SetReadDeadline(time.Now().Add(wsReadDeadline)); err != nil {
		return fmt.Errorf("set read deadline: %w", err)
	}
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsReadDeadline))
	})
	conn.SetPingHandler(func(appData string) error {
		if err := conn.SetReadDeadline(time.Now().Add(wsReadDeadline)); err != nil {
			return err
		}
		err := conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(writeTimeout))
		if err == websocket.ErrCloseSent {
			return nil
		}
		return err
	})

	var writeMu sync.Mutex
	writeJSON := func(v any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
			return fmt.Errorf("set write deadline: %w", err)
		}
		if err := conn.WriteJSON(v); err != nil {
			return fmt.Errorf("write frame: %w", err)
		}
		return nil
	}

	readErrCh := make(chan error, 1)
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				readErrCh <- err
				return
			}
			var cmd protocol.MasterCommand
			if err := json.Unmarshal(data, &cmd); err != nil {
				continue
			}
			if cmd.Action == "self_update" && (cmd.Type == "" || cmd.Type == "command") {
				if !selfUpdateInFlight.CompareAndSwap(false, true) {
					continue
				}
				go func(c protocol.MasterCommand) {
					defer selfUpdateInFlight.Store(false)
					reportStatus := func(state, errMsg string) {
						st := protocol.AgentUpdateStatus{
							CommandID:     c.ID,
							TargetVersion: c.TargetVersion,
							State:         state,
							Error:         errMsg,
							UpdatedAt:     time.Now().Unix(),
						}
						if err := writeJSON(protocol.AgentMessage{
							Type:         "update_status",
							TS:           time.Now().Unix(),
							UpdateStatus: &st,
						}); err != nil {
							log.Printf("send update_status (%s): %v", state, err)
						}
					}
					if err := SelfUpdate(ctx, UpdateConfig{Repo: cfg.UpdateRepo}, c.TargetVersion, cfg.Version, reportStatus); err != nil {
						reportStatus("failed", err.Error())
					}
				}(cmd)
			}
		}
	}()

	sendFrame := func(includeHost bool) error {
		metrics, err := col.Sample()
		if err != nil {
			return fmt.Errorf("sample metrics: %w", err)
		}
		msg := protocol.AgentMessage{
			Type:    "metrics",
			TS:      time.Now().Unix(),
			Metrics: &metrics,
		}
		if includeHost {
			host, err := col.HostInfo(cfg.Version)
			if err != nil {
				return fmt.Errorf("collect host info: %w", err)
			}
			msg.Host = &host
		}

		return writeJSON(msg)
	}

	sendRuntime := func() error {
		rCtx, rCancel := context.WithTimeout(ctx, runtimeTimeout)
		snap, err := col.CollectRuntime(rCtx)
		rCancel()
		if err != nil {
			return fmt.Errorf("collect runtime: %w", err)
		}
		return writeJSON(protocol.AgentMessage{
			Type:    "runtime",
			TS:      time.Now().Unix(),
			Runtime: &snap,
		})
	}

	if err := sendFrame(true); err != nil {
		return err
	}
	if err := ClearUpdateMarker(); err != nil {
		log.Printf("clear update marker: %v", err)
	}
	if err := sendRuntime(); err != nil {
		log.Printf("initial runtime collect failed: %v", err)
	}
	lastHostSent := time.Now()

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	rtInterval := cfg.RuntimeInterval
	if rtInterval <= 0 {
		rtInterval = runtimeInterval
	}
	runtimeTicker := time.NewTicker(rtInterval)
	defer runtimeTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = conn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, "shutdown"),
				time.Now().Add(time.Second),
			)
			return nil
		case err := <-readErrCh:
			return fmt.Errorf("read loop: %w", err)
		case <-ticker.C:
			includeHost := time.Since(lastHostSent) >= hostRefreshInterval
			if err := sendFrame(includeHost); err != nil {
				return err
			}
			if includeHost {
				lastHostSent = time.Now()
			}
		case <-runtimeTicker.C:
			if err := sendRuntime(); err != nil {
				log.Printf("runtime collect/send: %v", err)
			}
		}
	}
}
