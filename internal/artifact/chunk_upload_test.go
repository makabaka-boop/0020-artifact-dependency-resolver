package artifact

import (
	"context"
	"errors"
	"sync"
	"testing"

	"artifactrepo/internal/digest"
	"artifactrepo/internal/storage"
	"artifactrepo/internal/store"
)

// chunkFakeStore implements the artifact.Store interface with real session
// bookkeeping for chunked-upload tests.
type chunkFakeStore struct {
	*fakeStore
	sessions      map[string]*store.UploadSession
	completeCalls int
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
			f.completeCalls++
			return nil
		}
	}
	return store.ErrNotFound
}

func TestCompleteChunkPreCanceledContextDoesNotPanicAndServiceRemainsAvailable(t *testing.T) {
	fs := newChunkFake()
	st, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("create temporary storage: %v", err)
	}
	svc := New(fs, st)

	prepare := func(name, version string, data []byte) {
		t.Helper()
		start, err := svc.StartChunk(context.Background(), StartChunkParams{
			Name:       name,
			Version:    version,
			SHA256:     digest.Hex(data),
			TotalSize:  int64(len(data)),
			ChunkCount: 1,
		})
		if err != nil {
			t.Fatalf("StartChunk(%s@%s): %v", name, version, err)
		}
		if !start.New || start.SessionID == 0 {
			t.Fatalf("StartChunk(%s@%s) = %+v, want a new session", name, version, start)
		}
		received, err := svc.PutChunk(context.Background(), name, version, 0, data)
		if err != nil {
			t.Fatalf("PutChunk(%s@%s): %v", name, version, err)
		}
		if received != 1 {
			t.Fatalf("PutChunk(%s@%s) received = %d, want 1", name, version, received)
		}
	}

	const firstName = "canceled-complete"
	const firstVersion = "1.0.0"
	firstData := []byte("one complete chunk with matching size and sha256")
	prepare(firstName, firstVersion, firstData)

	ctx, cancel := context.WithCancel(context.Background())
	startCancel := make(chan struct{})
	cancelObserved := make(chan struct{})
	var wg sync.WaitGroup
	var firstArtifact *store.Artifact
	var firstErr error

	wg.Add(2)
	go func() {
		defer wg.Done()
		<-startCancel
		cancel()
		<-ctx.Done()
		close(cancelObserved)
	}()
	go func() {
		defer wg.Done()
		close(startCancel)
		<-cancelObserved
		firstArtifact, firstErr = svc.CompleteChunk(ctx, firstName, firstVersion)
	}()
	wg.Wait()

	firstSession := fs.sessions[firstName+"@"+firstVersion]
	if firstSession == nil {
		t.Fatalf("first upload session disappeared")
	}
	expectedRecords := 0
	expectedCompleteCalls := 0
	if firstErr == nil {
		expectedRecords = 1
		expectedCompleteCalls = 1
		if firstArtifact == nil {
			t.Fatalf("CompleteChunk returned neither an artifact nor an error")
		}
		if firstArtifact.SHA256 != digest.Hex(firstData) || firstArtifact.Size != int64(len(firstData)) {
			t.Fatalf("completed artifact = %+v, want matching sha256 and size %d", firstArtifact, len(firstData))
		}
		if firstSession.Status != store.SessionCompleted {
			t.Fatalf("first session status = %q, want %q after successful completion", firstSession.Status, store.SessionCompleted)
		}
	} else {
		if !errors.Is(firstErr, context.Canceled) {
			t.Fatalf("CompleteChunk error = %v, want context.Canceled or successful completion", firstErr)
		}
		if firstArtifact != nil {
			t.Fatalf("canceled completion returned artifact %+v", firstArtifact)
		}
		if firstSession.Status != store.SessionActive {
			t.Fatalf("first session status = %q, want %q after controlled cancellation", firstSession.Status, store.SessionActive)
		}
	}
	if got := len(fs.artifacts); got != expectedRecords {
		t.Fatalf("artifact records after canceled-context completion = %d, want %d", got, expectedRecords)
	}
	if fs.completeCalls != expectedCompleteCalls {
		t.Fatalf("CompleteUploadSession calls after canceled-context completion = %d, want %d", fs.completeCalls, expectedCompleteCalls)
	}

	const secondName = "service-still-available"
	const secondVersion = "2.0.0"
	secondData := []byte("a subsequent upload proves the service remains usable")
	prepare(secondName, secondVersion, secondData)
	secondArtifact, err := svc.CompleteChunk(context.Background(), secondName, secondVersion)
	if err != nil {
		t.Fatalf("subsequent CompleteChunk: %v", err)
	}
	if secondArtifact == nil || secondArtifact.SHA256 != digest.Hex(secondData) || secondArtifact.Size != int64(len(secondData)) {
		t.Fatalf("subsequent artifact = %+v, want matching sha256 and size %d", secondArtifact, len(secondData))
	}
	secondSession := fs.sessions[secondName+"@"+secondVersion]
	if secondSession == nil || secondSession.Status != store.SessionCompleted {
		t.Fatalf("subsequent session = %+v, want completed", secondSession)
	}
	if got := len(fs.artifacts); got != expectedRecords+1 {
		t.Fatalf("final artifact records = %d, want %d", got, expectedRecords+1)
	}
	if fs.completeCalls != expectedCompleteCalls+1 {
		t.Fatalf("final CompleteUploadSession calls = %d, want %d", fs.completeCalls, expectedCompleteCalls+1)
	}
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
