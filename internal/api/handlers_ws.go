package api

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/protocol"
)

const (
	wsReadLimit    = 16 * 1024
	agentReadGrace = 15 * time.Second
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
	rawToken := extractBearerToken(r)
	if rawToken == "" {
		writeError(w, http.StatusUnauthorized, "missing bearer token")
		return
	}

	tokenHash := auth.HashToken(rawToken)
	rec, err := s.st.GetNodeByTokenHash(r.Context(), tokenHash)
	if err != nil || subtle.ConstantTimeCompare([]byte(rec.TokenHash), []byte(tokenHash)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid bearer token")
		return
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
	conn.SetPongHandler(func(string) error {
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
	// Review Focus #3: strict Origin validation before upgrading to prevent CSWSH.
	origin := r.Header.Get("Origin")
	if origin == "" || !originMatchesHost(origin, r.Host) {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return
	}

	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil || !auth.VerifySession(s.cfg.SessionSecret, c.Value, time.Now()) {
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
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}
