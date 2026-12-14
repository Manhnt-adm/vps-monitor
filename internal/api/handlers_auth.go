package api

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/martin/vps-monitor/internal/auth"
)

const sessionTTL = 7 * 24 * time.Hour

type loginRequest struct {
	Password string `json:"password"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   !s.cfg.InsecureDev,
	})
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	ip := auth.ExtractClientIP(r, s.proxyMode())

	if allowed, retryAfter := s.limiter.Allow(ip, now); !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many failed login attempts")
		return
	}

	var req loginRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	hash, ok, err := s.st.GetSetting(r.Context(), "admin_password_hash")
	if err != nil || !ok {
		writeError(w, http.StatusInternalServerError, "auth not configured")
		return
	}

	select {
	case s.bcryptSem <- struct{}{}:
		defer func() { <-s.bcryptSem }()
	case <-r.Context().Done():
		writeError(w, http.StatusServiceUnavailable, "server busy")
		return
	}

	if !auth.VerifyPassword(hash, req.Password) {
		s.limiter.RecordFailure(ip, now)
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}

	s.limiter.Reset(ip)
	epoch := s.sessionEpoch.Load()
	token := auth.SignSession(s.cfg.SessionSecret, epoch, now, sessionTTL)
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   !s.cfg.InsecureDev,
	})

	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if newEpoch, err := auth.RevokeAllSessions(r.Context(), s.st); err == nil {
		s.sessionEpoch.Store(newEpoch)
	}
	s.hub.DisconnectAllUI()
	s.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (s *server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.CurrentPassword == "" || req.NewPassword == "" {
		writeError(w, http.StatusBadRequest, "current_password and new_password are required")
		return
	}

	select {
	case s.bcryptSem <- struct{}{}:
		defer func() { <-s.bcryptSem }()
	case <-r.Context().Done():
		writeError(w, http.StatusServiceUnavailable, "server busy")
		return
	}

	newEpoch, err := auth.ChangeAdminPassword(r.Context(), s.st, req.CurrentPassword, req.NewPassword)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "incorrect"):
			writeError(w, http.StatusUnauthorized, msg)
		case strings.Contains(msg, "at least"):
			writeError(w, http.StatusBadRequest, msg)
		default:
			writeError(w, http.StatusInternalServerError, "failed to change password")
		}
		return
	}

	s.sessionEpoch.Store(newEpoch)
	s.hub.DisconnectAllUI()
	s.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":  true,
		"master_version": s.cfg.MasterVersion,
	})
}
