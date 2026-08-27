package storage

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// ObjectStore is the storage abstraction for binary blobs. The filesystem
// Storage implements it; future object-storage backends (S3, etc.) can plug in
// through the same interface.
type ObjectStore interface {
	WriteFileBytes(name, version string, data []byte) (string, int64, error)
	Open(path string) (*os.File, error)
	Remove(path string)
}

// Ensure ObjectStore is implemented by Storage.
var _ ObjectStore = (*Storage)(nil)

// List returns the storage paths of all blobs under the given package name,
// sorted by relative path.
func (s *Storage) List(name string) ([]string, error) {
	dir := filepath.Join(s.root, name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if filepath.Ext(e.Name()) == ".tmp" {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out, nil
}

// ListAll returns every blob relative path under the storage root.
func (s *Storage) ListAll() ([]string, error) {
	var out []string
	err := filepath.WalkDir(s.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(d.Name()) == ".tmp" {
			return nil
		}
		rel, err := filepath.Rel(s.root, p)
		if err != nil {
			return err
		}
		out = append(out, rel)
		return nil
	})
	if os.IsNotExist(err) && len(out) == 0 {
		return out, nil
	}
	sort.Strings(out)
	return out, err
}

// Stat returns the size in bytes of the blob at path.
func (s *Storage) Stat(path string) (int64, error) {
	info, err := os.Stat(filepath.Join(s.root, path))
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// OpenRange opens a blob and returns a section reader for the byte range
// [start, end) for HTTP Range / resumable download support.
func (s *Storage) OpenRange(path string, start, end int64) (io.ReadCloser, int64, error) {
	f, err := s.Open(path)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	size := info.Size()
	if start < 0 {
		start = 0
	}
	if end <= 0 || end > size {
		end = size
	}
	if start > end || start >= size {
		f.Close()
		return nil, 0, fmt.Errorf("invalid byte range %d-%d for size %d", start, end, size)
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		f.Close()
		return nil, 0, err
	}
	return &rangeCloser{r: io.LimitReader(f, end-start), closer: f}, end - start, nil
}

type rangeCloser struct {
	r      io.Reader
	closer io.Closer
}

func (rc *rangeCloser) Read(p []byte) (int, error) { return rc.r.Read(p) }
func (rc *rangeCloser) Close() error               { return rc.closer.Close() }
