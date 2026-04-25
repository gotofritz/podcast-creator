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
	m.WriteTo(dir)
	os.WriteFile(filepath.Join(dir, "t.mp3"), []byte("fake"), 0644)

	metas, err := ScanMetas(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 {
		t.Fatalf("want 1, got %d", len(metas))
	}
}

func TestScanMetas_SortedDescending(t *testing.T) {
	dir := t.TempDir()
	older := episode.Meta{Title: "Older", Slug: "older", PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	newer := episode.Meta{Title: "Newer", Slug: "newer", PublishedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	older.WriteTo(dir)
	newer.WriteTo(dir)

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
