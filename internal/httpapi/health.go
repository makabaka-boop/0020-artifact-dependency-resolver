package httpapi

import (
	"net/http"

	"artifactrepo/internal/httpx"
)

// handleHealthz reports service health, depending on DB ping.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		httpx.WriteError(w, httpx.New(http.StatusServiceUnavailable, "db_unavailable", "database ping failed"))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}
