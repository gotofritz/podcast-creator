package feed

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

func TestScanMetas(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{Title: "T", Slug: "t", PublishedAt: time.Now()}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "t.mp3"), []byte("fake"), 0644); err != nil {
		t.Fatal(err)
	}

	metas, err := ScanMetas(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 {
		t.Fatalf("want 1, got %d", len(metas))
	}
}

// @openspec feed#newest-first
func TestScanMetas_SortedDescending(t *testing.T) {
	dir := t.TempDir()
	older := episode.Meta{Title: "Older", Slug: "older", PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	newer := episode.Meta{Title: "Newer", Slug: "newer", PublishedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	if err := older.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	if err := newer.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	metas, err := ScanMetas(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 2 {
		t.Fatalf("want 2, got %d", len(metas))
	}
	if !metas[0].PublishedAt.After(metas[1].PublishedAt) {
		t.Errorf("want descending order: first=%v second=%v", metas[0].PublishedAt, metas[1].PublishedAt)
	}
}

// @openspec feed#no-episodes
func TestScanMetas_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	metas, err := ScanMetas(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 0 {
		t.Fatalf("want 0, got %d", len(metas))
	}
}

func TestScanMetas_NonexistentDir(t *testing.T) {
	_, err := ScanMetas("/nonexistent/path/that/does/not/exist")
	if err == nil {
		t.Error("want error for nonexistent directory, got nil")
	}
}

// @openspec feed#same-time
func TestScanMetas_SameTimestampOrderedBySlug(t *testing.T) {
	dir := t.TempDir()
	ts := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, slug := range []string{"zebra", "apple", "mango"} {
		m := episode.Meta{Title: slug, Slug: slug, PublishedAt: ts}
		if err := m.WriteTo(dir); err != nil {
			t.Fatal(err)
		}
	}

	metas, err := ScanMetas(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 3 {
		t.Fatalf("want 3, got %d", len(metas))
	}
	if metas[0].Slug != "apple" || metas[1].Slug != "mango" || metas[2].Slug != "zebra" {
		t.Errorf("want apple, mango, zebra; got %s, %s, %s", metas[0].Slug, metas[1].Slug, metas[2].Slug)
	}
}
