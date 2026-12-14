package auth

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type attemptRecord struct {
	count       int
	windowStart time.Time
}

// LoginLimiter enforces per-IP failed login attempt limits over a fixed time window.
type LoginLimiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	attempts    map[string]*attemptRecord
}

// NewLoginLimiter constructs a LoginLimiter allowing up to maxFailures per window per IP.
func NewLoginLimiter(maxFailures int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{
		maxFailures: maxFailures,
		window:      window,
		attempts:    make(map[string]*attemptRecord),
	}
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

// RecordFailure records a failed login attempt for ip at now.
func (l *LoginLimiter) RecordFailure(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.attempts) > 1000 {
		for k, v := range l.attempts {
			if now.Sub(v.windowStart) >= l.window {
				delete(l.attempts, k)
			}
		}
	}

	rec, ok := l.attempts[ip]
	if !ok || now.Sub(rec.windowStart) >= l.window {
		l.attempts[ip] = &attemptRecord{
			count:       1,
			windowStart: now,
		}
		return
	}
	rec.count++
}

// Reset clears recorded failures for ip.
func (l *LoginLimiter) Reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

// ExtractClientIP returns the client's IP address.
// When trustProxy is false, proxy headers (CF-Connecting-IP, X-Forwarded-For) are ignored.
// When trustProxy is true, CF-Connecting-IP is preferred, falling back to X-Forwarded-For and RemoteAddr.
func ExtractClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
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
