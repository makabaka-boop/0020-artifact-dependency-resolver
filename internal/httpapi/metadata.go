package httpapi

import (
	"net/http"

	"artifactrepo/internal/httpx"
)

// handleMetadata handles GET /artifacts/{name} returning name-level metadata.
func (s *Server) handleMetadata(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	meta, err := s.artifact.Metadata(r.Context(), name)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, meta)
}
