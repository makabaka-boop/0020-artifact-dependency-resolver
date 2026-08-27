package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"artifactrepo/internal/artifact"
	"artifactrepo/internal/httpx"
	"artifactrepo/internal/store"
)

// isMaxBytesErr reports whether err is a http.MaxBytesError.
func isMaxBytesErr(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

// artifactJSON is the artifact response shape.
type artifactJSON struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

func toArtifactJSON(a *store.Artifact) artifactJSON {
	return artifactJSON{Name: a.Name, Version: a.Version, SHA256: a.SHA256, Size: a.Size}
}

// handleUpload handles POST /artifacts (multipart form).
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if s.maxUploadBytes > 0 {
		r.Body = http.MaxBytesReader(w, r.Body, s.maxUploadBytes)
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		if isMaxBytesErr(err) {
			httpx.WriteError(w, httpx.New(http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds upload limit"))
			return
		}
		httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "invalid multipart form: "+err.Error()))
		return
	}

	name := r.FormValue("name")
	version := r.FormValue("version")
	sha256 := r.FormValue("sha256")

	file, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "missing file field: "+err.Error()))
		return
	}
	defer file.Close()

	var deps []artifact.DependencyInput
	if raw := r.FormValue("dependencies"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &deps); err != nil {
			httpx.WriteError(w, httpx.New(http.StatusBadRequest, "bad_request", "invalid dependencies JSON: "+err.Error()))
			return
		}
	}

	params := artifact.UploadParams{
		Name:         name,
		Version:      version,
		SHA256:       sha256,
		File:         file,
		Dependencies: deps,
		Operator:     r.Header.Get("X-Operator"),
	}

	result, err := s.artifact.Upload(r.Context(), params)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	status := http.StatusCreated
	if !result.Created {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, toArtifactJSON(result.Artifact))
}
