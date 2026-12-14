package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/martin/vps-monitor/internal/auth"
	"github.com/martin/vps-monitor/internal/protocol"
	"github.com/martin/vps-monitor/internal/store"
)

type nodeMetaRequest struct {
	Name   string `json:"name"`
	Region string `json:"region"`
	Tags   string `json:"tags"`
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

	req.Name = strings.TrimSpace(req.Name)
	req.Region = strings.TrimSpace(req.Region)
	req.Tags = strings.TrimSpace(req.Tags)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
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

	rec, err := s.st.CreateNode(r.Context(), id, req.Name, req.Region, req.Tags, auth.HashToken(rawToken), time.Now().Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create node")
		return
	}

	s.hub.UpsertNodeMeta(rec)
	view, ok := s.hub.GetNodeView(rec.ID)
	if !ok {
		view = protocol.NodeView{
			ID:         rec.ID,
			Name:       rec.Name,
			Region:     rec.Region,
			Tags:       rec.Tags,
			LastSeenAt: rec.LastSeenAt,
		}
	}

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
	req.Name = strings.TrimSpace(req.Name)
	req.Region = strings.TrimSpace(req.Region)
	req.Tags = strings.TrimSpace(req.Tags)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	rec, err := s.st.UpdateNode(r.Context(), id, req.Name, req.Region, req.Tags)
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
		view = protocol.NodeView{
			ID:         rec.ID,
			Name:       rec.Name,
			Region:     rec.Region,
			Tags:       rec.Tags,
			LastSeenAt: rec.LastSeenAt,
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing node id")
		return
	}

	s.hub.DisconnectNode(id)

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
