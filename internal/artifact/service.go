// Package artifact implements upload, download and version-list domain services.
package artifact

import (
	"context"
	"io"
	"regexp"
	"sync"

	"artifactrepo/internal/audit"
	"artifactrepo/internal/digest"
	"artifactrepo/internal/httpx"
	"artifactrepo/internal/semver"
	"artifactrepo/internal/storage"
	"artifactrepo/internal/store"
	"artifactrepo/internal/uploadlock"
)

// nameRegex restricts package names to lowercase alphanumerics, dashes, dots, underscores.
var nameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

// Store is the subset of store.Store used by the artifact service.
type Store interface {
	GetByNameVersion(ctx context.Context, name, version string) (*store.Artifact, error)
	GetDependency(ctx context.Context, name, version string) (*store.Artifact, error)
	ListVersions(ctx context.Context, name string) ([]*store.Artifact, error)
	Begin(ctx context.Context) (store.Tx, error)
	CreateUploadSession(ctx context.Context, us *store.UploadSession) (int64, bool, error)
	GetUploadSession(ctx context.Context, name, version string) (*store.UploadSession, error)
	MarkChunkReceived(ctx context.Context, sessionID int64) (int, error)
	CompleteUploadSession(ctx context.Context, sessionID int64) error
}

// Service coordinates artifact operations across store, storage and audit.
type Service struct {
	store   Store
	storage *storage.Storage
	audit   *audit.Writer
	lock    *uploadlock.Locker
}

// New builds a Service.
func New(s Store, st *storage.Storage) *Service {
	return &Service{store: s, storage: st, audit: audit.New(), lock: uploadlock.New()}
}

func (s *Service) requestLifecycle(ctx context.Context) func() {
	done := make(chan struct{})
	// The context may already be done before we register, and the caller also
	// closes the channel on return. Guard the close with a shared sync.Once so
	// the channel is only ever closed once regardless of which path fires;
	// closing twice panics with "close of closed channel". The goroutine exits
	// either when the context is cancelled (it closes done) or when the caller
	// closes done on return, so it never leaks.
	var once sync.Once
	closeDone := func() { once.Do(func() { close(done) }) }
	go func() {
		select {
		case <-ctx.Done():
			closeDone()
		case <-done:
		}
	}()
	return closeDone
}

// UploadParams holds the uploaded artifact inputs.
type UploadParams struct {
	Name         string
	Version      string
	SHA256       string
	File         io.Reader
	Dependencies []DependencyInput
	Operator     string
}

// DependencyInput is a declared dependency from the upload request.
type DependencyInput struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// UploadResult describes the upload outcome.
type UploadResult struct {
	Artifact *store.Artifact
	Created  bool
}

// ValidateName checks the package name format.
func ValidateName(name string) bool { return nameRegex.MatchString(name) }

// Upload validates and persists an artifact (idempotent on same digest).
func (s *Service) Upload(ctx context.Context, p UploadParams) (*UploadResult, error) {
	if !ValidateName(p.Name) {
		return nil, httpx.New(400, "invalid_name", "illegal package name: must match ^[a-z0-9][a-z0-9._-]{0,127}$")
	}
	if !semver.IsValid(p.Version) {
		return nil, httpx.New(400, "invalid_version", "version is not a valid semver 2.0.0")
	}
	if !digest.Valid(p.SHA256) {
		return nil, httpx.New(400, "invalid_sha256", "sha256 must be a 64-char hex digest")
	}
	for _, d := range p.Dependencies {
		if !ValidateName(d.Name) {
			return nil, httpx.New(400, "invalid_name", "illegal dependency name: "+d.Name)
		}
		if !semver.IsValid(d.Version) {
			return nil, httpx.New(400, "invalid_version", "dependency version is not valid semver: "+d.Version)
		}
	}

	// Serialize concurrent uploads of the same name+version so a duplicate
	// burst collapses to exactly one write and the idempotency window is safe.
	unlock := s.lock.Lock(uploadlock.Key{Name: p.Name, Version: p.Version})
	defer unlock()

	// Idempotency check: existing artifact with same name+version.
	if existing, err := s.store.GetByNameVersion(ctx, p.Name, p.Version); err == nil {
		if !digest.Equal(existing.SHA256, p.SHA256) {
			return nil, httpx.New(409, "sha256_conflict", "same name+version already exists with a different sha256")
		}
		return &UploadResult{Artifact: existing, Created: false}, nil
	} else if err != store.ErrNotFound {
		return nil, err
	}

	// Validate dependencies exist and satisfy exact version constraints.
	for _, d := range p.Dependencies {
		if _, err := s.store.GetDependency(ctx, d.Name, d.Version); err != nil {
			if err == store.ErrNotFound {
				return nil, httpx.New(422, "dependency_missing", "dependency "+d.Name+"@"+d.Version+" does not exist")
			}
			return nil, err
		}
	}

	// Read the stream fully to compute digest + verify, then persist bytes.
	data, err := io.ReadAll(p.File)
	if err != nil {
		return nil, httpx.New(500, "read_failed", err.Error())
	}
	sha := digest.Hex(data)
	if !digest.Equal(sha, p.SHA256) {
		return nil, httpx.New(409, "sha256_mismatch", "sha256 mismatch: expected "+p.SHA256+" got "+sha)
	}
	size := int64(len(data))

	path, _, err := s.storage.WriteFileBytes(p.Name, p.Version, data)
	if err != nil {
		return nil, err
	}

	tx, err := s.store.Begin(ctx)
	if err != nil {
		s.storage.Remove(path)
		return nil, err
	}
	defer tx.Rollback()

	art := &store.Artifact{Name: p.Name, Version: p.Version, SHA256: sha, Size: size, StoragePath: path}
	id, err := tx.InsertArtifactTx(ctx, art)
	if err != nil {
		s.storage.Remove(path)
		return nil, err
	}
	for _, d := range p.Dependencies {
		if err := tx.InsertDependencyTx(ctx, id, d.Name, d.Version); err != nil {
			s.storage.Remove(path)
			return nil, err
		}
	}
	if err := s.audit.Record(ctx, tx, "artifact", id, "upload", p.Operator, map[string]any{
		"name": p.Name, "version": p.Version, "sha256": sha, "size": size,
	}); err != nil {
		s.storage.Remove(path)
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		s.storage.Remove(path)
		return nil, err
	}
	return &UploadResult{Artifact: art, Created: true}, nil
}

// Download returns the blob reader and metadata for a name+version.
func (s *Service) Download(ctx context.Context, name, version string) (*store.Artifact, io.ReadCloser, error) {
	if !ValidateName(name) {
		return nil, nil, httpx.New(400, "invalid_name", "illegal package name")
	}
	a, err := s.store.GetByNameVersion(ctx, name, version)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, nil, httpx.New(404, "not_found", "artifact not found")
		}
		return nil, nil, err
	}
	f, err := s.storage.Open(a.StoragePath)
	if err != nil {
		return nil, nil, httpx.New(500, "read_failed", err.Error())
	}
	return a, f, nil
}

// Versions lists all versions for a name (unsorted; caller sorts).
func (s *Service) Versions(ctx context.Context, name string) ([]*store.Artifact, error) {
	if !ValidateName(name) {
		return nil, httpx.New(400, "invalid_name", "illegal package name")
	}
	items, err := s.store.ListVersions(ctx, name)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, httpx.New(404, "not_found", "no artifacts for name "+name)
	}
	return items, nil
}
