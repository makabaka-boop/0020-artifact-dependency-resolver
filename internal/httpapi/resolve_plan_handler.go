package httpapi

import (
	"errors"
	"net/http"

	"artifactrepo/internal/httpx"
	"artifactrepo/internal/resolve"
)

// handleResolvePlan handles POST /resolve/plan returning a consolidated
// version solution per dependency name.
func (s *Server) handleResolvePlan(w http.ResponseWriter, r *http.Request) {
	var req resolve.PlanRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if len(req.Artifacts) == 0 {
		httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "at least one artifact is required"))
		return
	}

	plan, err := s.resolver.ResolvePlan(r.Context(), req.Artifacts)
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

	httpx.WriteJSON(w, http.StatusOK, resolve.PlanResponse{Resolution: plan})
}
