package artifact

import "sort"

// BlobIndexEntry describes a single stored blob in the directory index.
type BlobIndexEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Path    string `json:"path"`
}

// Index returns a directory listing of every stored blob, suitable for
// operator-facing inspection of the storage backend.
func (s *Service) Index() ([]BlobIndexEntry, error) {
	paths, err := s.storage.ListAll()
	if err != nil {
		return nil, err
	}
	out := make([]BlobIndexEntry, 0, len(paths))
	for _, p := range paths {
		name, version, ok := splitPath(p)
		if !ok {
			// Ignore temp/in-progress files not matching name/version layout.
			continue
		}
		out = append(out, BlobIndexEntry{Name: name, Version: version, Path: p})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Version < out[j].Version
	})
	return out, nil
}

// splitPath splits a relative storage path "name/version" into its parts.
func splitPath(p string) (string, string, bool) {
	for i := 0; i < len(p); i++ {
		if p[i] == '/' {
			name := p[:i]
			version := p[i+1:]
			if name == "" || version == "" {
				return "", "", false
			}
			return name, version, true
		}
	}
	return "", "", false
}
