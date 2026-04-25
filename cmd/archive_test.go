package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

func TestArchiveCmd_RemovesOldEpisodes(t *testing.T) {
	dir := t.TempDir()
	old := episode.Meta{Slug: "old-ep",
		PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
	old.WriteTo(dir)
	os.WriteFile(filepath.Join(dir, "old-ep.mp3"), make([]byte, 1000), 0644)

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

func TestArchiveCmd_DryRunKeepsFiles(t *testing.T) {
	dir := t.TempDir()
	old := episode.Meta{Slug: "dry-ep",
		PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
	old.WriteTo(dir)
	os.WriteFile(filepath.Join(dir, "dry-ep.mp3"), make([]byte, 1000), 0644)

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

func TestArchiveCmd_KeepsRecentEpisodes(t *testing.T) {
	dir := t.TempDir()
	recent := episode.Meta{Slug: "new-ep",
		PublishedAt: time.Now().Add(-10 * 24 * time.Hour)}
	recent.WriteTo(dir)
	os.WriteFile(filepath.Join(dir, "new-ep.mp3"), make([]byte, 500), 0644)

	err := runArchive(dir, ArchiveOptions{OlderThan: 90 * 24 * time.Hour, DryRun: false})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "new-ep.mp3")); err != nil {
		t.Error("recent mp3 should not be removed")
	}
}

func TestArchiveCmd_SlugFilter(t *testing.T) {
	dir := t.TempDir()
	for _, slug := range []string{"ep-alpha", "ep-beta"} {
		m := episode.Meta{Slug: slug, PublishedAt: time.Now().Add(-100 * 24 * time.Hour)}
		m.WriteTo(dir)
		os.WriteFile(filepath.Join(dir, slug+".mp3"), make([]byte, 500), 0644)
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
	mp3, meta, err := episodePaths("/output", "my-episode")
	if err != nil {
		t.Fatal(err)
	}
	if mp3 != "/output/my-episode.mp3" {
		t.Errorf("mp3: %q", mp3)
	}
	if meta != "/output/my-episode.meta.yaml" {
		t.Errorf("meta: %q", meta)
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
