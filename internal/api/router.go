package api

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/martin/vps-monitor/internal/alerts"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/hub"
	"github.com/martin/vps-monitor/internal/store"
)

const (
	cspHeader         = "default-src 'self'; connect-src 'self' ws: wss:; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:;"
	permissionsPolicy = "camera=(), microphone=(), geolocation=()"
	bcryptConcurrency = 2
)

// Config configures the HTTP/WebSocket API router.
type Config struct {
	MasterVersion    string
	SessionSecret    []byte
	SessionEpoch     int64
	ProxyMode        string
	TrustProxy       bool
	InsecureDev      bool
	AgentAuthLimiter *auth.LoginLimiter
	AlertEngine      *alerts.Engine
}

type server struct {
	cfg          Config
	st           *store.Store
	hub          *hub.Hub
	limiter      *auth.LoginLimiter
	agentLimiter *auth.LoginLimiter
	alerts       *alerts.Engine
	staticFS     fs.FS
	sessionEpoch atomic.Int64
	bcryptSem    chan struct{}
}

// NewRouter constructs the hardened HTTP handler for REST, WebSockets, and the embedded SPA.
func NewRouter(cfg Config, st *store.Store, h *hub.Hub, limiter *auth.LoginLimiter, staticFS fs.FS) http.Handler {
	agentLimiter := cfg.AgentAuthLimiter
	if agentLimiter == nil {
		agentLimiter = auth.NewTokenFailureLimiter(10, 5*time.Minute)
	}
	s := &server{
		cfg:          cfg,
		st:           st,
		hub:          h,
		limiter:      limiter,
		agentLimiter: agentLimiter,
		alerts:       cfg.AlertEngine,
		staticFS:     staticFS,
		bcryptSem:    make(chan struct{}, bcryptConcurrency),
	}
	epoch := cfg.SessionEpoch
	if epoch < 1 {
		epoch = 1
	}
	s.sessionEpoch.Store(epoch)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.requireAuth(s.handleLogout))
	mux.HandleFunc("POST /api/auth/change-password", s.requireAuth(s.handleChangePassword))
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleMe))

	mux.HandleFunc("GET /api/nodes", s.requireAuth(s.handleListNodes))
	mux.HandleFunc("POST /api/nodes", s.requireAuth(s.handleCreateNode))
	mux.HandleFunc("POST /api/nodes/update-all-agents", s.requireAuth(s.handleUpdateAllAgents))
	mux.HandleFunc("PATCH /api/nodes/{id}", s.requireAuth(s.handleUpdateNode))
	mux.HandleFunc("DELETE /api/nodes/{id}", s.requireAuth(s.handleDeleteNode))
	mux.HandleFunc("POST /api/nodes/{id}/rotate-token", s.requireAuth(s.handleRotateToken))
	mux.HandleFunc("GET /api/nodes/{id}/metrics", s.requireAuth(s.handleGetMetrics))
	mux.HandleFunc("GET /api/nodes/{id}/runtime", s.requireAuth(s.handleGetNodeRuntime))
	mux.HandleFunc("POST /api/nodes/{id}/update-agent", s.requireAuth(s.handleUpdateAgent))

	mux.HandleFunc("GET /api/settings/alerts", s.requireAuth(s.handleGetAlertSettings))
	mux.HandleFunc("PUT /api/settings/alerts", s.requireAuth(s.handlePutAlertSettings))
	mux.HandleFunc("POST /api/settings/alerts/test-telegram", s.requireAuth(s.handleTestTelegram))
	mux.HandleFunc("GET /api/alerts", s.requireAuth(s.handleListAlerts))

	mux.HandleFunc("GET /api/agent/ws", s.handleAgentWS)
	mux.HandleFunc("GET /api/ui/ws", s.handleUIWS)

	mux.HandleFunc("/", s.handleStatic)

	return s.securityHeadersMiddleware(s.originCheckMiddleware(mux))
}

func (s *server) proxyMode() string {
	if s.cfg.ProxyMode != "" {
		return s.cfg.ProxyMode
	}
	if s.cfg.TrustProxy {
		return auth.ProxyModeCloudflare
	}
	return auth.ProxyModeNone
}

func (s *server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", permissionsPolicy)
		h.Set("Content-Security-Policy", cspHeader)
		if !s.cfg.InsecureDev {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) originCheckMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			secFetch := r.Header.Get("Sec-Fetch-Site")
			if secFetch != "" && secFetch != "same-origin" {
				writeError(w, http.StatusForbidden, "cross-site request rejected")
				return
			}

			origin := r.Header.Get("Origin")
			if origin != "" && !originMatchesRequest(origin, r.Host, s.cfg.InsecureDev) {
				writeError(w, http.StatusForbidden, "origin mismatch")
				return
			}

			if origin == "" && secFetch == "" {
				if _, err := r.Cookie(auth.SessionCookieName); err == nil {
					writeError(w, http.StatusForbidden, "missing origin or sec-fetch-site")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func originMatchesRequest(origin, host string, insecureDev bool) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if !insecureDev {
		if !strings.EqualFold(u.Scheme, "https") {
			return false
		}
	} else {
		if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
			return false
		}
	}
	return strings.EqualFold(u.Host, host)
}

func (s *server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.SessionCookieName)
		if err != nil || !auth.VerifySession(s.cfg.SessionSecret, s.sessionEpoch.Load(), c.Value, time.Now()) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":         "ok",
		"master_version": s.cfg.MasterVersion,
	})
}

func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.staticFS == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" {
		cleaned = "index.html"
	}

	f, err := s.staticFS.Open(cleaned)
	if err == nil {
		info, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && !info.IsDir() {
			http.FileServer(http.FS(s.staticFS)).ServeHTTP(w, r)
			return
		}
	}

	// SPA fallback to index.html.
	idx, err := s.staticFS.Open("index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	defer idx.Close()

	data, err := io.ReadAll(idx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read index")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}
