package feed

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/user/podcast-creator/internal/episode"
)

// ScanMetas reads all *.meta.yaml files from dir and returns them sorted by
// PublishedAt descending (newest first).
func ScanMetas(dir string) ([]episode.Meta, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("scan output dir: %w", err)
	}

	var metas []episode.Meta
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".meta.yaml") {
			continue
		}
		m, err := episode.ReadMeta(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", e.Name(), err)
		}
		metas = append(metas, *m)
	}

	sort.SliceStable(metas, func(i, j int) bool {
		ti, tj := metas[i].PublishedAt, metas[j].PublishedAt
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return metas[i].Slug < metas[j].Slug
	})

	return metas, nil
}
