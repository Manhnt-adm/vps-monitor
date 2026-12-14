package api

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/martin/vps-monitor/internal/auth"
)

const sessionTTL = 7 * 24 * time.Hour

type loginRequest struct {
	Password string `json:"password"`
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	ip := auth.ExtractClientIP(r, s.cfg.TrustProxy)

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

	if !auth.VerifyPassword(hash, req.Password) {
		s.limiter.RecordFailure(ip, now)
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}

	s.limiter.Reset(ip)
	token := auth.SignSession(s.cfg.SessionSecret, now, sessionTTL)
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
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": false})
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}
