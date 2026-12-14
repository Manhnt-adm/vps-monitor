package api

import (
	"net/http"
	"strconv"

	"github.com/martin/vps-monitor/internal/alerts"
	"github.com/martin/vps-monitor/internal/protocol"
)

func maskAlertConfig(cfg protocol.AlertConfig) protocol.AlertConfig {
	if cfg.TelegramBotToken != "" {
		cfg.TelegramBotToken = "***"
	}
	return cfg
}

func (s *server) handleGetAlertSettings(w http.ResponseWriter, r *http.Request) {
	if s.alerts == nil {
		writeJSON(w, http.StatusOK, alerts.DefaultAlertConfig())
		return
	}
	cfg, err := s.alerts.LoadConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load alert settings")
		return
	}
	writeJSON(w, http.StatusOK, maskAlertConfig(cfg))
}

func (s *server) handlePutAlertSettings(w http.ResponseWriter, r *http.Request) {
	if s.alerts == nil {
		writeError(w, http.StatusServiceUnavailable, "alert engine not configured")
		return
	}

	var cfg protocol.AlertConfig
	if err := decodeJSONBody(w, r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if cfg.CPUThreshold < 0 || cfg.CPUThreshold > 100 ||
		cfg.RAMThreshold < 0 || cfg.RAMThreshold > 100 ||
		cfg.DiskThreshold < 0 || cfg.DiskThreshold > 100 ||
		cfg.SwapThreshold < 0 || cfg.SwapThreshold > 100 {
		writeError(w, http.StatusBadRequest, "thresholds must be between 0 and 100")
		return
	}
	if cfg.SustainSec < 0 || cfg.CooldownMin < 0 || cfg.RenewalWarnDays < 0 {
		writeError(w, http.StatusBadRequest, "durations and warning days must be non-negative")
		return
	}

	if err := s.alerts.SaveConfig(r.Context(), cfg); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save alert settings")
		return
	}

	saved, err := s.alerts.LoadConfig(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, maskAlertConfig(cfg))
		return
	}
	writeJSON(w, http.StatusOK, maskAlertConfig(saved))
}

func (s *server) handleTestTelegram(w http.ResponseWriter, r *http.Request) {
	if s.alerts == nil {
		writeError(w, http.StatusServiceUnavailable, "alert engine not configured")
		return
	}
	if err := s.alerts.TestTelegram(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) handleListAlerts(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		if parsed > 200 {
			parsed = 200
		}
		limit = parsed
	}

	events, err := s.st.ListAlertEvents(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list alert events")
		return
	}
	if events == nil {
		events = []protocol.AlertEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events": events,
	})
}
