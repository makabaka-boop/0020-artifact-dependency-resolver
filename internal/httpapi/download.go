package httpapi

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"artifactrepo/internal/httpx"
)

// handleDownload handles GET /artifacts/{name}/{version}/download, including
// HTTP Range requests for resumable downloads.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	version := r.PathValue("version")

	art, f, err := s.artifact.Download(r.Context(), name, version)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	defer f.Close()

	w.Header().Set("X-SHA256", art.SHA256)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Accept-Ranges", "bytes")

	// Serve the whole blob unless a single byte-range is requested.
	rangeHeader := r.Header.Get("Range")
	if rangeHeader == "" {
		w.Header().Set("Content-Length", strconv.FormatInt(art.Size, 10))
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, f)
		return
	}

	start, end, ok := parseByteRange(rangeHeader, art.Size)
	if !ok {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(art.Size, 10))
		httpx.WriteError(w, httpx.New(http.StatusRequestedRangeNotSatisfiable, "range_not_satisfiable", "invalid byte range"))
		return
	}

	rc, length, err := s.artifact.DownloadRange(r.Context(), name, version, start, end)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(start+length-1, 10)+"/"+strconv.FormatInt(art.Size, 10))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = io.Copy(w, rc)
}

// parseByteRange parses a single "bytes=start-end" range header value against a
// total size. It returns the absolute [start, end) half-open range and ok.
func parseByteRange(header string, size int64) (int64, int64, bool) {
	const prefix = "bytes="
	if !strings.HasPrefix(header, prefix) {
		return 0, 0, false
	}
	spec := strings.TrimSpace(header[len(prefix):])
	if strings.Contains(spec, ",") {
		return 0, 0, false // multiple ranges not supported
	}
	dash := strings.IndexByte(spec, '-')
	if dash < 0 {
		return 0, 0, false
	}
	startStr := strings.TrimSpace(spec[:dash])
	endStr := strings.TrimSpace(spec[dash+1:])

	var start, end int64
	if startStr == "" {
		// suffix range: last N bytes
		n, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		start = size - n
		end = size
	} else {
		s, err := strconv.ParseInt(startStr, 10, 64)
		if err != nil || s < 0 {
			return 0, 0, false
		}
		start = s
		if endStr == "" {
			end = size
		} else {
			e, err := strconv.ParseInt(endStr, 10, 64)
			if err != nil || e < start {
				return 0, 0, false
			}
			end = e + 1
			if end > size {
				end = size
			}
		}
	}
	if start >= size {
		return 0, 0, size == 0 && start == 0
	}
	if start < 0 || end > size || start >= end {
		return 0, 0, false
	}
	return start, end, true
}
