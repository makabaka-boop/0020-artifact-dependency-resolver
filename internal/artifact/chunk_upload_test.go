package artifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"artifactrepo/internal/digest"
	"artifactrepo/internal/httpx"
	"artifactrepo/internal/storage"
	"artifactrepo/internal/store"
)

// chunkFakeStore implements the artifact.Store interface with real session
// bookkeeping for chunked-upload tests.
type chunkFakeStore struct {
	*fakeStore
	sessions map[string]*store.UploadSession
}

func newChunkFake() *chunkFakeStore {
	return &chunkFakeStore{fakeStore: newFakeStore(), sessions: map[string]*store.UploadSession{}}
}

func (f *chunkFakeStore) CreateUploadSession(_ context.Context, us *store.UploadSession) (int64, bool, error) {
	if s, ok := f.sessions[us.Name+"@"+us.Version]; ok {
		return s.ID, false, nil
	}
	us.ID = int64(len(f.sessions) + 1)
	us.Status = store.SessionActive
	f.sessions[us.Name+"@"+us.Version] = us
	return us.ID, true, nil
}

func (f *chunkFakeStore) GetUploadSession(_ context.Context, name, version string) (*store.UploadSession, error) {
	if s, ok := f.sessions[name+"@"+version]; ok {
		return s, nil
	}
	return nil, store.ErrNotFound
}

func (f *chunkFakeStore) MarkChunkReceived(_ context.Context, sessionID int64) (int, error) {
	for _, s := range f.sessions {
		if s.ID == sessionID {
			s.ReceivedChunks++
			return s.ReceivedChunks, nil
		}
	}
	return 0, store.ErrNotFound
}

func (f *chunkFakeStore) CompleteUploadSession(_ context.Context, sessionID int64) error {
	for _, s := range f.sessions {
		if s.ID == sessionID {
			s.Status = store.SessionCompleted
			return nil
		}
	}
	return store.ErrNotFound
}

func TestChunkUploadFullFlow(t *testing.T) {
	fs := newChunkFake()
	st, _ := storage.New(t.TempDir())
	svc := New(fs, st)

	data := []byte("chunked-artifact-binary-content")
	sha := digest.Hex(data)
	const chunks = 3
	partSize := (len(data) + chunks - 1) / chunks

	start, err := svc.StartChunk(context.Background(), StartChunkParams{
		Name: "pkg", Version: "1.0.0", SHA256: sha, TotalSize: int64(len(data)), ChunkCount: chunks,
	})
	if err != nil {
		t.Fatalf("StartChunk: %v", err)
	}
	if !start.New || start.SessionID == 0 {
		t.Fatalf("expected new session, got %+v", start)
	}

	for i := 0; i < chunks; i++ {
		lo := i * partSize
		hi := lo + partSize
		if hi > len(data) {
			hi = len(data)
		}
		if _, err := svc.PutChunk(context.Background(), "pkg", "1.0.0", i, data[lo:hi]); err != nil {
			t.Fatalf("PutChunk(%d): %v", i, err)
		}
	}

	art, err := svc.CompleteChunk(context.Background(), "pkg", "1.0.0")
	if err != nil {
		t.Fatalf("CompleteChunk: %v", err)
	}
	if art.SHA256 != sha || art.Size != int64(len(data)) {
		t.Fatalf("artifact sha/size mismatch: %s/%d", art.SHA256, art.Size)
	}
	// Chunks should be cleaned up.
	parts, _ := st.List("pkg")
	if len(parts) != 1 {
		t.Fatalf("expected exactly the final blob, got %v", parts)
	}
}

func TestChunkUploadWriteFailureDoesNotAdvanceSession(t *testing.T) {
	fs := newChunkFake()
	root := t.TempDir()
	st, err := storage.New(root)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	svc := New(fs, st)

	const (
		name    = "blocked"
		version = "1.0.0"
	)
	data := []byte("single chunk")
	if err := os.WriteFile(filepath.Join(root, name), []byte("blocks package directory"), 0o600); err != nil {
		t.Fatalf("create package-path collision: %v", err)
	}

	if _, err := svc.StartChunk(context.Background(), StartChunkParams{
		Name: name, Version: version, SHA256: digest.Hex(data), TotalSize: int64(len(data)), ChunkCount: 1,
	}); err != nil {
		t.Fatalf("StartChunk: %v", err)
	}

	received, err := svc.PutChunk(context.Background(), name, version, 0, data)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "not a directory") {
		t.Fatalf("PutChunk error = %v, want storage error containing %q", err, "not a directory")
	}
	if received != 0 {
		t.Fatalf("PutChunk received = %d, want 0 after failed write", received)
	}

	sess, err := fs.GetUploadSession(context.Background(), name, version)
	if err != nil {
		t.Fatalf("GetUploadSession: %v", err)
	}
	if sess.ReceivedChunks != 0 {
		t.Errorf("persisted received_chunks = %d, want 0 after failed write", sess.ReceivedChunks)
	}

	_, err = svc.CompleteChunk(context.Background(), name, version)
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("CompleteChunk error = %v, want application error", err)
	}
	if appErr.Status != 409 || appErr.Code != "incomplete_session" {
		t.Fatalf("CompleteChunk status/code = %d/%q, want 409/%q", appErr.Status, appErr.Code, "incomplete_session")
	}
}

func TestChunkStartInvalidVersion(t *testing.T) {
	fs := newChunkFake()
	st, _ := storage.New(t.TempDir())
	svc := New(fs, st)
	_, err := svc.StartChunk(context.Background(), StartChunkParams{
		Name: "pkg", Version: "not-semver", SHA256: "a", TotalSize: 1, ChunkCount: 1,
	})
	if err == nil {
		t.Fatalf("expected invalid_version error")
	}
}

func TestChunkCompleteIncomplete(t *testing.T) {
	fs := newChunkFake()
	st, _ := storage.New(t.TempDir())
	svc := New(fs, st)
	if _, err := svc.StartChunk(context.Background(), StartChunkParams{
		Name: "pkg", Version: "1.0.0", SHA256: digest.Hex([]byte("x")), TotalSize: 1, ChunkCount: 2,
	}); err != nil {
		t.Fatalf("StartChunk: %v", err)
	}
	if _, err := svc.CompleteChunk(context.Background(), "pkg", "1.0.0"); err == nil {
		t.Fatalf("expected incomplete_session error")
	}
}
