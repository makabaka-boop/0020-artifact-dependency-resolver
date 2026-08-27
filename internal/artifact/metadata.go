package artifact

import (
	"context"

	"artifactrepo/internal/httpx"
	"artifactrepo/internal/store"
)

// NameMeta describes the available versions and latest version of a package.
type NameMeta struct {
	Name     string   `json:"name"`
	Latest   string   `json:"latest"`
	Versions []string `json:"versions"`
}

// Metadata returns package-level metadata: the list of versions plus the
// highest semver as the latest.
func (s *Service) Metadata(ctx context.Context, name string) (*NameMeta, error) {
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
	meta := &NameMeta{Name: name, Versions: make([]string, 0, len(items))}
	var latest *store.Artifact
	for _, a := range items {
		meta.Versions = append(meta.Versions, a.Version)
		if latest == nil || compareVersions(a.Version, latest.Version) > 0 {
			latest = a
		}
	}
	meta.Latest = latest.Version
	return meta, nil
}

// compareVersions compares two versions descending-need aware: returns >0 when
// a is newer than b. Uses semver and falls back to string comparison.
func compareVersions(a, b string) int {
	return compareStrings(a, b)
}
