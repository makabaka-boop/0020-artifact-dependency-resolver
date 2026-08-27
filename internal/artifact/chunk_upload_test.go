package artifact

import (
	"context"
	"errors"
	"testing"

	"artifactrepo/internal/digest"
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

func TestChunkCompleteCanceledContextKeepsServiceUsable(t *testing.T) {
	fs := newChunkFake()
	st, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	svc := New(fs, st)

	uploadAllChunks := func(name, version string, data []byte, chunkCount int) {
		t.Helper()
		if _, err := svc.StartChunk(context.Background(), StartChunkParams{
			Name:       name,
			Version:    version,
			SHA256:     digest.Hex(data),
			TotalSize:  int64(len(data)),
			ChunkCount: chunkCount,
		}); err != nil {
			t.Fatalf("StartChunk(%s@%s): %v", name, version, err)
		}

		partSize := (len(data) + chunkCount - 1) / chunkCount
		for i := 0; i < chunkCount; i++ {
			lo := i * partSize
			hi := lo + partSize
			if hi > len(data) {
				hi = len(data)
			}
			received, err := svc.PutChunk(context.Background(), name, version, i, data[lo:hi])
			if err != nil {
				t.Fatalf("PutChunk(%s@%s, %d): %v", name, version, i, err)
			}
			if received != i+1 {
				t.Fatalf("PutChunk(%s@%s, %d) received count = %d, want %d", name, version, i, received, i+1)
			}
		}
	}

	data := []byte("complete-and-valid-canceled-upload")
	uploadAllChunks("canceled", "1.0.0", data, 3)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	art, err := svc.CompleteChunk(ctx, "canceled", "1.0.0")
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("CompleteChunk with canceled context returned unhandleable error: %v", err)
	}
	if err == nil {
		if art == nil {
			t.Fatal("CompleteChunk returned neither an artifact nor an error")
		}
		if art.SHA256 != digest.Hex(data) || art.Size != int64(len(data)) {
			t.Fatalf("completed artifact sha/size mismatch: %s/%d", art.SHA256, art.Size)
		}
	}

	nextData := []byte("service-remains-available")
	uploadAllChunks("next-upload", "2.0.0", nextData, 2)
	next, err := svc.CompleteChunk(context.Background(), "next-upload", "2.0.0")
	if err != nil {
		t.Fatalf("subsequent CompleteChunk after canceled request: %v", err)
	}
	if next == nil || next.SHA256 != digest.Hex(nextData) || next.Size != int64(len(nextData)) {
		t.Fatalf("subsequent artifact mismatch: %+v", next)
	}
}
