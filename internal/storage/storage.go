// Package storage handles binary blob persistence on the filesystem.
package storage

import (
	"fmt"
	"os"
	"path/filepath"
)

// Storage is a filesystem-backed blob store.
type Storage struct {
	root string
}

// New creates a Storage rooted at dir, creating it if needed.
func New(dir string) (*Storage, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Storage{root: dir}, nil
}

// Path returns the absolute filesystem path for a name+version blob.
func (s *Storage) Path(name, version string) string {
	return filepath.Join(s.root, name, version)
}

// WriteFileBytes writes pre-computed bytes to the blob path after creating
// parent dirs. It returns the final path and number of bytes written.
func (s *Storage) WriteFileBytes(name, version string, data []byte) (string, int64, error) {
	p := s.Path(name, version)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", 0, err
	}
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", 0, err
	}
	n, err := f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	return p, int64(n), nil
}

// Open opens a blob for reading.
func (s *Storage) Open(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("blob not found: %s", path)
		}
		return nil, err
	}
	return f, nil
}

// Remove deletes a blob path (used for rollback cleanup).
func (s *Storage) Remove(path string) { _ = os.Remove(path) }

// ChunkPath returns the temp path for an upload chunk of a chunked session.
func (s *Storage) ChunkPath(name, version string, index int) string {
	return filepath.Join(s.root, name, ".upload-"+version+".part"+fmt.Sprint(index))
}

// WriteChunk writes a single chunk to its temp location, returning the path.
func (s *Storage) WriteChunk(name, version string, index int, data []byte) (string, error) {
	p := s.ChunkPath(name, version, index)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// ReadChunk reads a previously written chunk from its temp location.
func (s *Storage) ReadChunk(name, version string, index int) ([]byte, error) {
	return os.ReadFile(s.ChunkPath(name, version, index))
}

// RemoveSessionChunks removes all temp chunk files for a chunked session.
func (s *Storage) RemoveSessionChunks(name, version string, count int) {
	for i := 0; i < count; i++ {
		_ = os.Remove(s.ChunkPath(name, version, i))
	}
}
