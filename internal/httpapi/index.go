package httpapi

import (
	"net/http"
	"strconv"

	"artifactrepo/internal/httpx"
)

// handleIndex handles GET /artifacts returning a directory index of all stored
// blobs.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	entries, err := s.artifact.Index()
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"blobs": entries})
}

// handleHeadDownload handles HEAD /artifacts/{name}/{version}/download,
// returning metadata headers without the body.
func (s *Server) handleHeadDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	version := r.PathValue("version")
	art, f, err := s.artifact.Download(r.Context(), name, version)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	f.Close()
	w.Header().Set("X-SHA256", art.SHA256)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(art.Size, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	w.WriteHeader(http.StatusOK)
}
