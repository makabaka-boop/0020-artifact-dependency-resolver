package artifact

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"artifactrepo/internal/digest"
	"artifactrepo/internal/httpx"
	"artifactrepo/internal/storage"
	"artifactrepo/internal/store"
)

// fakeStore implements Store; fakeTx implements store.Tx.
type fakeStore struct {
	artifacts map[string]*store.Artifact
	nextID    int64
}

func newFakeStore() *fakeStore {
	return &fakeStore{artifacts: map[string]*store.Artifact{}, nextID: 1}
}

func (f *fakeStore) GetByNameVersion(_ context.Context, name, version string) (*store.Artifact, error) {
	if a, ok := f.artifacts[name+"@"+version]; ok {
		return a, nil
	}
	return nil, store.ErrNotFound
}

func (f *fakeStore) GetDependency(_ context.Context, name, version string) (*store.Artifact, error) {
	return f.GetByNameVersion(context.Background(), name, version)
}

func (f *fakeStore) ListVersions(_ context.Context, name string) ([]*store.Artifact, error) {
	var out []*store.Artifact
	for _, a := range f.artifacts {
		if a.Name == name {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, store.ErrNotFound
	}
	return out, nil
}

func (f *fakeStore) Begin(_ context.Context) (store.Tx, error) { return &fakeTx{store: f}, nil }

func (f *fakeStore) CreateUploadSession(_ context.Context, us *store.UploadSession) (int64, bool, error) {
	us.ID = 1
	return 1, true, nil
}

func (f *fakeStore) GetUploadSession(_ context.Context, _, _ string) (*store.UploadSession, error) {
	return nil, store.ErrNotFound
}

func (f *fakeStore) MarkChunkReceived(_ context.Context, _ int64) (int, error) { return 1, nil }

func (f *fakeStore) CompleteUploadSession(_ context.Context, _ int64) error { return nil }

type fakeTx struct {
	store     *fakeStore
	committed bool
}

func (t *fakeTx) InsertArtifactTx(_ context.Context, a *store.Artifact) (int64, error) {
	a.ID = t.store.nextID
	t.store.nextID++
	t.store.artifacts[a.Name+"@"+a.Version] = a
	return a.ID, nil
}

func (t *fakeTx) InsertDependencyTx(_ context.Context, _ int64, _, _ string) error { return nil }

func (t *fakeTx) InsertAuditTx(_ context.Context, _ string, _ int64, _, _ string, _ any) error {
	return nil
}

func (t *fakeTx) Commit() error {
	t.committed = true
	return nil
}

func (t *fakeTx) Rollback() error { return nil }

func newService(t *testing.T, fs *fakeStore) (*Service, *storage.Storage) {
	st, _ := storage.New(t.TempDir())
	return New(fs, st), st
}

func TestUploadIdempotentSameDigest(t *testing.T) {
	fs := newFakeStore()
	svc, _ := newService(t, fs)
	data := []byte("hello-binary")
	sha := digest.Hex(data)

	params := UploadParams{Name: "app", Version: "1.0.0", SHA256: sha, File: bytes.NewReader(data)}
	r1, err := svc.Upload(context.Background(), params)
	if err != nil {
		t.Fatalf("first upload: %v", err)
	}
	if !r1.Created {
		t.Fatalf("first upload should be created")
	}

	r2, err := svc.Upload(context.Background(), UploadParams{Name: "app", Version: "1.0.0", SHA256: sha, File: bytes.NewReader(data)})
	if err != nil {
		t.Fatalf("second upload: %v", err)
	}
	if r2.Created {
		t.Fatalf("second upload should be idempotent (not created)")
	}
}

func TestUploadConflictDifferentDigest(t *testing.T) {
	fs := newFakeStore()
	svc, _ := newService(t, fs)
	data := []byte("hello")
	sha := digest.Hex(data)
	if _, err := svc.Upload(context.Background(), UploadParams{Name: "app", Version: "1.0.0", SHA256: sha, File: bytes.NewReader(data)}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err := svc.Upload(context.Background(), UploadParams{Name: "app", Version: "1.0.0", SHA256: digest.Hex([]byte("other")), File: bytes.NewReader([]byte("other"))})
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("expected 409 conflict, got %v", err)
	}
}

func TestUploadDependencyMissing(t *testing.T) {
	fs := newFakeStore()
	svc, _ := newService(t, fs)
	data := []byte("x")
	_, err := svc.Upload(context.Background(), UploadParams{
		Name: "app", Version: "1.0.0", SHA256: digest.Hex(data), File: bytes.NewReader(data),
		Dependencies: []DependencyInput{{Name: "ghost", Version: "1.0.0"}},
	})
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Status != 422 {
		t.Fatalf("expected 422 dependency_missing, got %v", err)
	}
}

func TestDownloadIntegrity(t *testing.T) {
	fs := newFakeStore()
	svc, _ := newService(t, fs)
	data := []byte("binary-content-123")
	sha := digest.Hex(data)
	if _, err := svc.Upload(context.Background(), UploadParams{Name: "lib", Version: "2.0.0", SHA256: sha, File: bytes.NewReader(data)}); err != nil {
		t.Fatalf("upload: %v", err)
	}
	art, rc, err := svc.Download(context.Background(), "lib", "2.0.0")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	defer rc.Close()
	got, _ := io.ReadAll(rc)
	if !bytes.Equal(got, data) {
		t.Fatalf("downloaded bytes mismatch")
	}
	if art.SHA256 != sha {
		t.Fatalf("artifact sha256 = %s, want %s", art.SHA256, sha)
	}
}

func TestDownloadNotFound(t *testing.T) {
	fs := newFakeStore()
	svc, _ := newService(t, fs)
	if _, _, err := svc.Download(context.Background(), "missing", "1.0.0"); err == nil {
		t.Fatalf("expected not found")
	}
}

func TestValidateName(t *testing.T) {
	ok := []string{"app", "my-app", "a.b", "a_b", "m1"}
	bad := []string{"", "App", "-app", "app!", "a b", "a/b"}
	for _, n := range ok {
		if !ValidateName(n) {
			t.Errorf("ValidateName(%q) false", n)
		}
	}
	for _, n := range bad {
		if ValidateName(n) {
			t.Errorf("ValidateName(%q) true", n)
		}
	}
}
