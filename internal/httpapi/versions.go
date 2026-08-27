package httpapi

import (
	"net/http"

	"artifactrepo/internal/httpx"
	"artifactrepo/internal/resolve"
)

// handleVersions handles GET /artifacts/{name}/versions.
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	items, err := s.artifact.Versions(r.Context(), name)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	resolve.SortVersions(items)
	out := make([]artifactJSON, 0, len(items))
	for _, a := range items {
		out = append(out, toArtifactJSON(a))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"versions": out})
}
