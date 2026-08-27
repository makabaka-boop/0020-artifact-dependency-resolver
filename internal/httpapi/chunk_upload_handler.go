package httpapi

import (
	"io"
	"net/http"
	"strconv"

	"artifactrepo/internal/artifact"
	"artifactrepo/internal/httpx"
)

// handleChunkStart handles POST /artifacts/{name}/{version}/chunks.
func (s *Server) handleChunkStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	version := r.PathValue("version")

	var body struct {
		SHA256     string                     `json:"sha256"`
		TotalSize  int64                      `json:"total_size"`
		ChunkCount int                        `json:"chunk_count"`
		Deps       []artifact.DependencyInput `json:"dependencies"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, err)
		return
	}

	res, err := s.artifact.StartChunk(r.Context(), artifact.StartChunkParams{
		Name:       name,
		Version:    version,
		SHA256:     body.SHA256,
		TotalSize:  body.TotalSize,
		ChunkCount: body.ChunkCount,
		Deps:       body.Deps,
		Operator:   r.Header.Get("X-Operator"),
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	status := http.StatusCreated
	if !res.New {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, map[string]any{"session_id": res.SessionID})
}

// handleChunkPut handles PUT /artifacts/{name}/{version}/chunks/{index}.
func (s *Server) handleChunkPut(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	version := r.PathValue("version")
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 0 {
		httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "chunk index must be a non-negative integer"))
		return
	}

	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.maxChunkBytes()))
	if err != nil {
		httpx.WriteError(w, httpx.New(http.StatusRequestEntityTooLarge, "payload_too_large", "chunk exceeds size limit"))
		return
	}
	received, err := s.artifact.PutChunk(r.Context(), name, version, index, data)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"received_chunks": received})
}

// handleChunkComplete handles POST /artifacts/{name}/{version}/complete.
func (s *Server) handleChunkComplete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	version := r.PathValue("version")
	art, err := s.artifact.CompleteChunk(r.Context(), name, version)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toArtifactJSON(art))
}

// maxChunkBytes returns a per-chunk read cap derived from the upload limit.
func (s *Server) maxChunkBytes() int64 {
	if s.maxUploadBytes <= 0 {
		return 1 << 30
	}
	return s.maxUploadBytes
}
