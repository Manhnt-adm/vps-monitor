package api

import (
	"crypto/subtle"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/protocol"
)

const (
	wsReadLimit    = 16 * 1024
	agentReadGrace = 25 * time.Second
	uiReadGrace    = 60 * time.Second
)

var agentUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

var uiUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

func extractBearerToken(r *http.Request) string {
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(hdr) < 7 || !strings.EqualFold(hdr[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(hdr[7:])
}

func (s *server) handleAgentWS(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	ip := auth.ExtractClientIP(r, s.proxyMode())

	if s.agentLimiter != nil {
		if allowed, retryAfter := s.agentLimiter.Allow(ip, now); !allowed {
			secs := int(math.Ceil(retryAfter.Seconds()))
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, "too many invalid agent auth attempts")
			return
		}
	}

	rawToken := extractBearerToken(r)
	if rawToken == "" {
		if s.agentLimiter != nil {
			s.agentLimiter.RecordFailure(ip, now)
		}
		writeError(w, http.StatusUnauthorized, "missing bearer token")
		return
	}

	tokenHash := auth.HashToken(rawToken)
	rec, err := s.st.GetNodeByTokenHash(r.Context(), tokenHash)
	if err != nil || subtle.ConstantTimeCompare([]byte(rec.TokenHash), []byte(tokenHash)) != 1 {
		if s.agentLimiter != nil {
			s.agentLimiter.RecordFailure(ip, now)
		}
		writeError(w, http.StatusUnauthorized, "invalid bearer token")
		return
	}

	if s.agentLimiter != nil {
		s.agentLimiter.Reset(ip)
	}

	conn, err := agentUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	if err := s.hub.RegisterAgent(rec.ID, conn); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "agent limit reached"), time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	defer func() {
		s.hub.UnregisterAgent(rec.ID, conn)
		_ = conn.Close()
	}()

	conn.SetReadLimit(wsReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(agentReadGrace))
	conn.SetPongHandler(func(appData string) error {
		if appData != "" {
			if sentNano, parseErr := strconv.ParseInt(appData, 10, 64); parseErr == nil && sentNano > 0 {
				rttMs := time.Since(time.Unix(0, sentNano)).Milliseconds()
				if rttMs < 0 {
					rttMs = 0
				}
				s.hub.RecordAgentLatency(rec.ID, rttMs)
			}
		}
		return conn.SetReadDeadline(time.Now().Add(agentReadGrace))
	})

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(agentReadGrace))

		var msg protocol.AgentMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if err := msg.Validate(); err != nil {
			continue
		}

		s.hub.HandleAgentMessage(r.Context(), rec.ID, msg, time.Now())
	}
}

func (s *server) handleUIWS(w http.ResponseWriter, r *http.Request) {
	// Strict Origin + scheme validation before upgrading to prevent CSWSH.
	origin := r.Header.Get("Origin")
	if origin == "" || !originMatchesRequest(origin, r.Host, s.cfg.InsecureDev) {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return
	}

	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil || !auth.VerifySession(s.cfg.SessionSecret, s.sessionEpoch.Load(), c.Value, time.Now()) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	conn, err := uiUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	if err := s.hub.RegisterUI(conn); err != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "ui limit reached"), time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	defer func() {
		s.hub.UnregisterUI(conn)
		_ = conn.Close()
	}()

	conn.SetReadLimit(wsReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(uiReadGrace))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(uiReadGrace))
	})

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}
