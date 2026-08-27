package artifact

import (
	"bytes"
	"context"

	"artifactrepo/internal/digest"
	"artifactrepo/internal/httpx"
	"artifactrepo/internal/semver"
	"artifactrepo/internal/store"
)

// StartChunkParams describes a new chunked upload session.
type StartChunkParams struct {
	Name       string
	Version    string
	SHA256     string
	TotalSize  int64
	ChunkCount int
	Deps       []DependencyInput
	Operator   string
}

// StartChunkResult reports the session ID and whether it was newly created.
type StartChunkResult struct {
	SessionID int64
	New       bool
}

// StartChunk validates inputs and opens (or resumes) a chunked upload session.
func (s *Service) StartChunk(ctx context.Context, p StartChunkParams) (*StartChunkResult, error) {
	if !ValidateName(p.Name) {
		return nil, httpx.New(400, "invalid_name", "illegal package name")
	}
	if !semver.IsValid(p.Version) {
		return nil, httpx.New(400, "invalid_version", "version is not a valid semver 2.0.0")
	}
	if !digest.Valid(p.SHA256) {
		return nil, httpx.New(400, "invalid_sha256", "sha256 must be a 64-char hex digest")
	}
	if p.TotalSize <= 0 {
		return nil, httpx.New(400, "invalid_size", "total_size must be positive")
	}
	if p.ChunkCount <= 0 || p.ChunkCount > 10000 {
		return nil, httpx.New(400, "invalid_chunk_count", "chunk_count must be between 1 and 10000")
	}
	for _, d := range p.Deps {
		if !ValidateName(d.Name) {
			return nil, httpx.New(400, "invalid_name", "illegal dependency name: "+d.Name)
		}
		if !semver.IsValid(d.Version) {
			return nil, httpx.New(400, "invalid_version", "dependency version is not valid semver: "+d.Version)
		}
		// Validate the dependency will exist.
		if _, err := s.store.GetDependency(ctx, d.Name, d.Version); err != nil {
			if err == store.ErrNotFound {
				return nil, httpx.New(422, "dependency_missing", "dependency "+d.Name+"@"+d.Version+" does not exist")
			}
			return nil, err
		}
	}

	us := &store.UploadSession{
		Name:        p.Name,
		Version:     p.Version,
		SHA256:      p.SHA256,
		TotalSize:   p.TotalSize,
		ChunkCount:  p.ChunkCount,
		StoragePath: s.storage.Path(p.Name, p.Version),
		Operator:    p.Operator,
	}
	id, created, err := s.store.CreateUploadSession(ctx, us)
	if err != nil {
		return nil, err
	}
	return &StartChunkResult{SessionID: id, New: created}, nil
}

// PutChunk writes one chunk of a session, returning how many chunks have been
// received so far.
func (s *Service) PutChunk(ctx context.Context, name, version string, index int, data []byte) (int, error) {
	if !ValidateName(name) {
		return 0, httpx.New(400, "invalid_name", "illegal package name")
	}
	sess, err := s.store.GetUploadSession(ctx, name, version)
	if err != nil {
		if err == store.ErrNotFound {
			return 0, httpx.New(404, "no_session", "no active upload session for "+name+"@"+version)
		}
		return 0, err
	}
	if index < 0 || index >= sess.ChunkCount {
		return 0, httpx.New(400, "invalid_chunk_index", "chunk index out of range")
	}
	// Persist the chunk bytes before bumping the received count. If the write
	// fails (e.g. the package directory collides with an existing file and
	// reports "not a directory"), the session must stay at the previous count so
	// a later complete reports incomplete_session instead of read_failed.
	path, err := s.storage.WriteChunk(name, version, index, data)
	if err != nil {
		return 0, err
	}
	received, err := s.store.MarkChunkReceived(ctx, sess.ID)
	if err != nil {
		// The chunk landed on disk but the counter did not advance; drop the
		// orphaned temp file so storage state matches the persisted count.
		s.storage.Remove(path)
		return 0, err
	}
	return received, nil
}

// CompleteChunk reassembles all chunks, verifies the sha256, and persists the
// artifact atomically (blob + rows + audit) in one transaction. On any failure
// the temp chunks are removed.
func (s *Service) CompleteChunk(ctx context.Context, name, version string) (*store.Artifact, error) {
	if !ValidateName(name) {
		return nil, httpx.New(400, "invalid_name", "illegal package name")
	}
	sess, err := s.store.GetUploadSession(ctx, name, version)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, httpx.New(404, "no_session", "no active upload session for "+name+"@"+version)
		}
		return nil, err
	}
	if sess.ReceivedChunks < sess.ChunkCount {
		return nil, httpx.New(409, "incomplete_session", "not all chunks received")
	}

	buf := new(bytes.Buffer)
	for i := 0; i < sess.ChunkCount; i++ {
		part, err := s.storage.ReadChunk(name, version, i)
		if err != nil {
			s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
			return nil, httpx.New(500, "read_failed", err.Error())
		}
		_, _ = buf.Write(part)
	}
	data := buf.Bytes()

	sha := digest.Hex(data)
	if !digest.Equal(sha, sess.SHA256) {
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, httpx.New(409, "sha256_mismatch", "sha256 mismatch: expected "+sess.SHA256+" got "+sha)
	}
	if int64(len(data)) != sess.TotalSize {
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, httpx.New(409, "size_mismatch", "assembled size mismatch")
	}

	path, _, err := s.storage.WriteFileBytes(name, version, data)
	if err != nil {
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, err
	}

	tx, err := s.store.Begin(ctx)
	if err != nil {
		s.storage.Remove(path)
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, err
	}
	defer tx.Rollback()

	art := &store.Artifact{Name: name, Version: version, SHA256: sha, Size: int64(len(data)), StoragePath: path}
	id, err := tx.InsertArtifactTx(ctx, art)
	if err != nil {
		s.storage.Remove(path)
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, err
	}
	if err := s.audit.Record(ctx, tx, "artifact", id, "upload", sess.Operator, map[string]any{
		"name": name, "version": version, "sha256": sha, "size": len(data), "chunked": true,
	}); err != nil {
		s.storage.Remove(path)
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		s.storage.Remove(path)
		s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
		return nil, err
	}
	_ = s.store.CompleteUploadSession(ctx, sess.ID)
	s.storage.RemoveSessionChunks(name, version, sess.ChunkCount)
	return art, nil
}
