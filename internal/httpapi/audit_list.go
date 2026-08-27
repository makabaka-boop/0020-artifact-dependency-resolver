package httpapi

import (
	"net/http"
	"strconv"

	"artifactrepo/internal/httpx"
	"artifactrepo/internal/store"
)

// auditEntryJSON is the audit response shape.
type auditEntryJSON struct {
	ID         int64  `json:"id"`
	EntityType string `json:"entity_type"`
	EntityID   int64  `json:"entity_id"`
	Action     string `json:"action"`
	Operator   string `json:"operator"`
	Payload    string `json:"payload"`
	CreatedAt  string `json:"created_at"`
}

// handleAuditList handles GET /audit with optional query filters.
func (s *Server) handleAuditList(w http.ResponseWriter, r *http.Request) {
	if s.auditStore == nil {
		httpx.WriteError(w, httpx.New(http.StatusNotImplemented, "not_implemented", "audit listing not available"))
		return
	}
	q := store.ListAuditQuery{
		EntityType: r.URL.Query().Get("entity_type"),
		Action:     r.URL.Query().Get("action"),
		Operator:   r.URL.Query().Get("operator"),
	}
	if raw := r.URL.Query().Get("entity_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "entity_id must be a positive integer"))
			return
		}
		q.EntityID = id
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "limit must be a positive integer"))
			return
		}
		q.Limit = n
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "offset must be a non-negative integer"))
			return
		}
		q.Offset = n
	}

	entries, err := s.auditStore.ListAudit(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	total, err := s.auditStore.CountAudit(r.Context(), q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out := make([]auditEntryJSON, 0, len(entries))
	for _, e := range entries {
		out = append(out, auditEntryJSON{
			ID:         e.ID,
			EntityType: e.EntityType,
			EntityID:   e.EntityID,
			Action:     e.Action,
			Operator:   e.Operator,
			Payload:    e.Payload,
			CreatedAt:  e.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": out, "total": total})
}
