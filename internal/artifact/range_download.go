package artifact

import (
	"context"
	"io"

	"artifactrepo/internal/httpx"
	"artifactrepo/internal/store"
)

// DownloadRange returns a reader for the byte range [start, end) of the blob,
// along with the resolved metadata, supporting resumable downloads.
func (s *Service) DownloadRange(ctx context.Context, name, version string, start, end int64) (io.ReadCloser, int64, error) {
	if !ValidateName(name) {
		return nil, 0, httpx.New(400, "invalid_name", "illegal package name")
	}
	a, err := s.store.GetByNameVersion(ctx, name, version)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, 0, httpx.New(404, "not_found", "artifact not found")
		}
		return nil, 0, err
	}
	rc, length, err := s.storage.OpenRange(a.StoragePath, start, end)
	if err != nil {
		return nil, 0, httpx.New(500, "read_failed", err.Error())
	}
	return rc, length, nil
}
