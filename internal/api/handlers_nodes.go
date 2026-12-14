package api

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/hub"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

type nodeMetaRequest struct {
	Name         string  `json:"name"`
	Region       string  `json:"region"`
	Tags         string  `json:"tags"`
	AccentColor  string  `json:"accent_color"`
	Provider     string  `json:"provider"`
	Price        float64 `json:"price"`
	Currency     string  `json:"currency"`
	BillingCycle string  `json:"billing_cycle"`
	ExpiresAt    int64   `json:"expires_at"`
	Notes        string  `json:"notes"`
}

func validateNodeMeta(req nodeMetaRequest) (store.NodeMeta, string) {
	meta := store.NodeMeta{
		Name:         strings.TrimSpace(req.Name),
		Region:       strings.TrimSpace(req.Region),
		Tags:         strings.TrimSpace(req.Tags),
		AccentColor:  strings.TrimSpace(req.AccentColor),
		Provider:     strings.TrimSpace(req.Provider),
		Price:        req.Price,
		Currency:     strings.TrimSpace(req.Currency),
		BillingCycle: strings.TrimSpace(req.BillingCycle),
		ExpiresAt:    req.ExpiresAt,
		Notes:        strings.TrimSpace(req.Notes),
	}

	if meta.Name == "" {
		return meta, "name is required"
	}
	if utf8.RuneCountInString(meta.Name) > 80 {
		return meta, "name must be <= 80 characters"
	}
	if utf8.RuneCountInString(meta.Region) > 40 {
		return meta, "region must be <= 40 characters"
	}
	if utf8.RuneCountInString(meta.Tags) > 200 {
		return meta, "tags must be <= 200 characters"
	}
	if utf8.RuneCountInString(meta.Provider) > 80 {
		return meta, "provider must be <= 80 characters"
	}
	if utf8.RuneCountInString(meta.Currency) > 10 {
		return meta, "currency must be <= 10 characters"
	}
	if utf8.RuneCountInString(meta.BillingCycle) > 20 {
		return meta, "billing_cycle must be <= 20 characters"
	}
	if utf8.RuneCountInString(meta.Notes) > 500 {
		return meta, "notes must be <= 500 characters"
	}
	if math.IsNaN(meta.Price) || math.IsInf(meta.Price, 0) || meta.Price < 0 {
		return meta, "price must be non-negative"
	}
	if meta.ExpiresAt < 0 {
		return meta, "expires_at must be non-negative"
	}
	if meta.AccentColor == "" {
		meta.AccentColor = "emerald"
	}
	switch meta.AccentColor {
	case "emerald", "amber", "purple", "blue", "rose", "slate":
	default:
		return meta, "accent_color must be one of emerald, amber, purple, blue, rose, slate"
	}

	return meta, ""
}

func nodeViewFromRecord(rec store.NodeRecord) protocol.NodeView {
	return protocol.NodeView{
		ID:           rec.ID,
		Name:         rec.Name,
		Region:       rec.Region,
		Tags:         rec.Tags,
		AccentColor:  rec.AccentColor,
		Provider:     rec.Provider,
		Price:        rec.Price,
		Currency:     rec.Currency,
		BillingCycle: rec.BillingCycle,
		ExpiresAt:    rec.ExpiresAt,
		Notes:        rec.Notes,
		LastSeenAt:   rec.LastSeenAt,
	}
}

func (s *server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes := s.hub.Snapshot()
	writeJSON(w, http.StatusOK, nodes)
}

func (s *server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req nodeMetaRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	meta, errMsg := validateNodeMeta(req)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	id, err := auth.GenerateRandomHex(16)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate node id")
		return
	}
	rawToken, err := auth.GenerateRandomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate agent token")
		return
	}

	rec, err := s.st.CreateNodeWithMeta(r.Context(), id, meta, auth.HashToken(rawToken), time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create node")
		return
	}

	s.hub.UpsertNodeMeta(rec)
	view, ok := s.hub.GetNodeView(rec.ID)
	if !ok {
		view = nodeViewFromRecord(rec)
	}
	s.hub.BroadcastNodeCreated(view)

	writeJSON(w, http.StatusCreated, map[string]any{
		"node":        view,
		"agent_token": rawToken,
	})
}

func (s *server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	var req nodeMetaRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	meta, errMsg := validateNodeMeta(req)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	rec, err := s.st.UpdateNodeWithMeta(r.Context(), id, meta)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update node")
		return
	}

	s.hub.UpsertNodeMeta(rec)
	view, ok := s.hub.GetNodeView(rec.ID)
	if !ok {
		view = nodeViewFromRecord(rec)
	}
	s.hub.BroadcastNodeUpdated(view)
	writeJSON(w, http.StatusOK, view)
}

func (s *server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	err := s.st.DeleteNode(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete node")
		return
	}

	s.hub.RemoveNode(id)
	s.hub.BroadcastNodeDeleted(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleRotateToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	rawToken, err := auth.GenerateRandomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	err = s.st.RotateNodeToken(r.Context(), id, auth.HashToken(rawToken))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to rotate token")
		return
	}

	// Review Focus #4: immediately disconnect any active agent using the revoked token.
	s.hub.DisconnectNode(id)

	writeJSON(w, http.StatusOK, map[string]string{
		"agent_token": rawToken,
	})
}

func (s *server) handleGetNodeRuntime(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	if _, ok := s.hub.GetNodeView(id); !ok {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}

	snap, ok := s.hub.GetNodeRuntime(id)
	if !ok {
		writeJSON(w, http.StatusOK, protocol.RuntimeSnapshot{})
		return
	}

	writeJSON(w, http.StatusOK, snap)
}

func (s *server) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	err := s.hub.TriggerAgentUpdate(id)
	switch {
	case errors.Is(err, hub.ErrNodeNotFound):
		writeError(w, http.StatusNotFound, "node not found")
		return
	case errors.Is(err, hub.ErrAgentOffline):
		writeError(w, http.StatusConflict, "agent is offline")
		return
	case errors.Is(err, hub.ErrInvalidTargetVersion):
		writeError(w, http.StatusBadRequest, "master version is not a valid release tag")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "failed to trigger agent update")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"node_id": id,
	})
}

func (s *server) handleUpdateAllAgents(w http.ResponseWriter, r *http.Request) {
	ids, err := s.hub.TriggerUpdateAllAgents()
	if errors.Is(err, hub.ErrInvalidTargetVersion) {
		writeError(w, http.StatusBadRequest, "master version is not a valid release tag")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to trigger agent updates")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"node_ids": ids,
		"count":    len(ids),
	})
}
