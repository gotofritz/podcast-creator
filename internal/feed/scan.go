package feed

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/user/podcast-creator/internal/episode"
)

// ScanMetas reads all *.meta.yaml files from dir and returns them sorted by
// PublishedAt descending (newest first).
func ScanMetas(dir string) ([]episode.Meta, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.meta.yaml"))
	if err != nil {
		return nil, fmt.Errorf("glob meta files: %w", err)
	}

	metas := make([]episode.Meta, 0, len(matches))
	for _, path := range matches {
		m, err := episode.ReadMeta(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		metas = append(metas, *m)
	}

	sort.Slice(metas, func(i, j int) bool {
		return metas[i].PublishedAt.After(metas[j].PublishedAt)
	})

	return metas, nil
}
