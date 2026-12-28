package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

// @openspec episode-archive#by-age
func TestArchiveCmd_RemovesOldEpisodes(t *testing.T) {
	dir := t.TempDir()
	old := episode.Meta{Slug: "old-ep",
		PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
	if err := old.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old-ep.mp3"), make([]byte, 1000), 0644); err != nil {
		t.Fatal(err)
	}

	err := runArchive(dir, ArchiveOptions{OlderThan: 90 * 24 * time.Hour, DryRun: false})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "old-ep.mp3")); !errors.Is(err, os.ErrNotExist) {
		t.Error("mp3 should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "old-ep.meta.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Error("meta.yaml should be removed")
	}
}

// @openspec episode-archive#dry-run
func TestArchiveCmd_DryRunKeepsFiles(t *testing.T) {
	dir := t.TempDir()
	old := episode.Meta{Slug: "dry-ep",
		PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
	if err := old.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dry-ep.mp3"), make([]byte, 1000), 0644); err != nil {
		t.Fatal(err)
	}

	err := runArchive(dir, ArchiveOptions{OlderThan: 90 * 24 * time.Hour, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "dry-ep.mp3")); err != nil {
		t.Error("mp3 should be kept in dry-run mode")
	}
	if _, err := os.Stat(filepath.Join(dir, "dry-ep.meta.yaml")); err != nil {
		t.Error("meta.yaml should be kept in dry-run mode")
	}
}

// @openspec episode-archive#by-age
func TestArchiveCmd_KeepsRecentEpisodes(t *testing.T) {
	dir := t.TempDir()
	recent := episode.Meta{Slug: "new-ep",
		PublishedAt: time.Now().Add(-10 * 24 * time.Hour)}
	if err := recent.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new-ep.mp3"), make([]byte, 500), 0644); err != nil {
		t.Fatal(err)
	}

	err := runArchive(dir, ArchiveOptions{OlderThan: 90 * 24 * time.Hour, DryRun: false})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "new-ep.mp3")); err != nil {
		t.Error("recent mp3 should not be removed")
	}
}

// @openspec episode-archive#by-slug
func TestArchiveCmd_SlugFilter(t *testing.T) {
	dir := t.TempDir()
	for _, slug := range []string{"ep-alpha", "ep-beta"} {
		m := episode.Meta{Slug: slug, PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
		if err := m.WriteTo(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, slug+".mp3"), make([]byte, 500), 0644); err != nil {
			t.Fatal(err)
		}
	}

	err := runArchive(dir, ArchiveOptions{Slug: "ep-alpha", DryRun: false})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "ep-alpha.mp3")); !errors.Is(err, os.ErrNotExist) {
		t.Error("ep-alpha.mp3 should be removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "ep-beta.mp3")); err != nil {
		t.Error("ep-beta.mp3 should be kept")
	}
}

// @openspec episode-archive#slug-with-a-path
func TestEpisodePaths_RejectsTraversal(t *testing.T) {
	bad := []string{"../../etc/passwd", "/abs/path", "", "foo/bar", "../sibling"}
	for _, slug := range bad {
		_, _, err := episodePaths("/output", slug)
		if err == nil {
			t.Errorf("slug %q should be rejected", slug)
		}
	}
}

func TestEpisodePaths_AcceptsSafeSlug(t *testing.T) {
	dir := t.TempDir()
	mp3, meta, err := episodePaths(dir, "my-episode")
	if err != nil {
		t.Fatal(err)
	}
	if mp3 != filepath.Join(dir, "my-episode.mp3") {
		t.Errorf("mp3: %q", mp3)
	}
	if meta != filepath.Join(dir, "my-episode.meta.yaml") {
		t.Errorf("meta: %q", meta)
	}
}

// @openspec episode-archive#slug-with-a-path
func TestArchiveCmd_TraversalSlugReturnsError(t *testing.T) {
	// Use a parent dir so the traversal target "sentinel.mp3" sits one level up
	// from outputDir — exactly where a slug of "../sentinel" would resolve.
	parent := t.TempDir()
	outputDir := filepath.Join(parent, "output")
	if err := os.Mkdir(outputDir, 0755); err != nil {
		t.Fatal(err)
	}

	sentinel := filepath.Join(parent, "sentinel.mp3")
	if err := os.WriteFile(sentinel, []byte("do not delete"), 0644); err != nil {
		t.Fatal(err)
	}

	// Write the malicious meta.yaml directly — episode.WriteTo would reject it.
	raw := "slug: ../sentinel\npublished_at: 2020-01-01T00:00:00Z\ntitle: bad\n"
	if err := os.WriteFile(filepath.Join(outputDir, "bad.meta.yaml"), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}

	err := runArchive(outputDir, ArchiveOptions{OlderThan: 90 * 24 * time.Hour, DryRun: false})
	if err == nil {
		t.Fatal("expected error for traversal slug, got nil")
	}

	if _, statErr := os.Stat(sentinel); statErr != nil {
		t.Errorf("sentinel file outside outputDir was deleted: %v", statErr)
	}
}

// @openspec episode-archive#no-episodes
func TestArchiveCmd_EmptyOutputDir(t *testing.T) {
	err := runArchive("", ArchiveOptions{OlderThan: 24 * time.Hour})
	if err == nil {
		t.Fatal("expected error for empty outputDir")
	}
}

func TestArchiveCmd_IsRegisteredWithRoot(t *testing.T) {
	for _, c := range rootCmd.Commands() {
		if c.Use == "archive" {
			return
		}
	}
	t.Error("archiveCmd is not registered with rootCmd")
}
