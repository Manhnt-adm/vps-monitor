package auth

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// maxLimiterEntries caps tracked IPs in LoginLimiter to prevent unbounded memory growth.
	maxLimiterEntries = 4096

	// ProxyModeNone ignores all proxy headers and uses RemoteAddr.
	ProxyModeNone = "none"
	// ProxyModeCloudflare trusts only CF-Connecting-IP, ignoring X-Forwarded-For.
	ProxyModeCloudflare = "cloudflare"
	// ProxyModeXFF trusts CF-Connecting-IP first, then X-Forwarded-For, then RemoteAddr.
	ProxyModeXFF = "xff"
)

type attemptRecord struct {
	count       int
	windowStart time.Time
}

// LoginLimiter enforces per-IP failed attempt limits over a fixed time window with bounded memory.
type LoginLimiter struct {
	mu          sync.Mutex
	maxFailures int
	maxEntries  int
	window      time.Duration
	attempts    map[string]*attemptRecord
}

// NewLoginLimiter constructs a LoginLimiter allowing up to maxFailures per window per IP.
func NewLoginLimiter(maxFailures int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{
		maxFailures: maxFailures,
		maxEntries:  maxLimiterEntries,
		window:      window,
		attempts:    make(map[string]*attemptRecord),
	}
}

// NewTokenFailureLimiter constructs a bounded rate limiter for invalid agent token attempts.
func NewTokenFailureLimiter(maxFailures int, window time.Duration) *LoginLimiter {
	return NewLoginLimiter(maxFailures, window)
}

// Allow reports whether ip may attempt a login at now, and the remaining lockout duration if blocked.
func (l *LoginLimiter) Allow(ip string, now time.Time) (allowed bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	rec, ok := l.attempts[ip]
	if !ok {
		return true, 0
	}

	elapsed := now.Sub(rec.windowStart)
	if elapsed >= l.window {
		delete(l.attempts, ip)
		return true, 0
	}

	if rec.count >= l.maxFailures {
		return false, l.window - elapsed
	}
	return true, 0
}

// RecordFailure records a failed attempt for ip at now, bounding map size to maxEntries.
func (l *LoginLimiter) RecordFailure(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if rec, ok := l.attempts[ip]; ok {
		if now.Sub(rec.windowStart) >= l.window {
			rec.count = 1
			rec.windowStart = now
			return
		}
		rec.count++
		return
	}

	if len(l.attempts) >= l.maxEntries {
		for k, v := range l.attempts {
			if now.Sub(v.windowStart) >= l.window {
				delete(l.attempts, k)
			}
		}
		for len(l.attempts) >= l.maxEntries {
			var oldestKey string
			var oldestTime time.Time
			first := true
			for k, v := range l.attempts {
				if first || v.windowStart.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.windowStart
					first = false
				}
			}
			if first {
				break
			}
			delete(l.attempts, oldestKey)
		}
	}

	l.attempts[ip] = &attemptRecord{
		count:       1,
		windowStart: now,
	}
}

// Reset clears recorded failures for ip.
func (l *LoginLimiter) Reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

// ExtractClientIP returns the client's IP address according to proxyMode.
// - ProxyModeNone (or default): ignores proxy headers and uses RemoteAddr.
// - ProxyModeCloudflare: trusts ONLY CF-Connecting-IP (ignores X-Forwarded-For), falling back to RemoteAddr.
// - ProxyModeXFF: trusts CF-Connecting-IP first, then X-Forwarded-For, falling back to RemoteAddr.
func ExtractClientIP(r *http.Request, proxyMode string) string {
	if r == nil {
		return ""
	}
	switch proxyMode {
	case ProxyModeCloudflare:
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			if ip := parseValidIP(cf); ip != "" {
				return ip
			}
		}
	case ProxyModeXFF:
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			if ip := parseValidIP(cf); ip != "" {
				return ip
			}
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if ip := parseValidIP(first); ip != "" {
				return ip
			}
		}
	}
	return stripPort(r.RemoteAddr)
}

func parseValidIP(raw string) string {
	candidate := stripPort(raw)
	if net.ParseIP(candidate) == nil {
		return ""
	}
	return candidate
}

func stripPort(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if host, _, err := net.SplitHostPort(trimmed); err == nil && host != "" {
		return host
	}
	return trimmed
}
