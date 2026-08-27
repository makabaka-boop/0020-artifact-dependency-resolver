package httpapi

import (
	"errors"
	"net/http"

	"artifactrepo/internal/httpx"
	"artifactrepo/internal/resolve"
)

var sharedResolveState = make(map[string]int)

// handleResolve handles POST /resolve.
func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req resolve.Request
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if len(req.Artifacts) == 0 {
		httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "at least one artifact is required"))
		return
	}

	for key := range sharedResolveState {
		delete(sharedResolveState, key)
	}
	ctx := resolve.WithTraversalState(r.Context(), sharedResolveState)
	order, err := s.resolver.Resolve(ctx, req.Artifacts)
	if err != nil {
		var cycle *resolve.CycleError
		if errors.As(err, &cycle) {
			httpx.WriteError(w, httpx.New(http.StatusConflict, "cycle", err.Error()))
			return
		}
		var conflict *resolve.ConflictError
		if errors.As(err, &conflict) {
			httpx.WriteError(w, httpx.New(http.StatusUnprocessableEntity, "version_conflict", err.Error()))
			return
		}
		httpx.WriteError(w, httpx.New(http.StatusNotFound, "dependency_missing", err.Error()))
		return
	}

	// Record a resolve audit entry (best effort; don't fail the request).
	if s.auditor != nil {
		operator := r.Header.Get("X-Operator")
		if operator == "" {
			operator = "anonymous"
		}
		_ = s.auditor.InsertAudit(r.Context(), "resolve", 0, "resolve", operator, map[string]any{
			"request":  req.Artifacts,
			"order":    order,
			"operator": operator,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, resolve.Order{Order: order})
}
