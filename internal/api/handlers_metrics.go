package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/martin/vps-monitor/internal/store"
)

func (s *server) handleGetMetrics(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	if _, err := s.st.GetNode(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to look up node")
		return
	}

	rangeStr := r.URL.Query().Get("range")
	if rangeStr == "" {
		rangeStr = "1h"
	}

	points, err := s.st.QueryMetrics(r.Context(), id, rangeStr, time.Now().Unix())
	if errors.Is(err, store.ErrInvalidRange) {
		writeError(w, http.StatusBadRequest, "invalid range: must be 1h, 24h, or 7d")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query metrics")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"points": points,
	})
}
