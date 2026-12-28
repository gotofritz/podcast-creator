package episode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

// @openspec episode-generation#unsafe-slug
func TestWriteTo_RejectsUnsafeSlug(t *testing.T) {
	dir := t.TempDir()
	cases := []string{"", "../escape", "/absolute", "sub/dir"}
	for _, slug := range cases {
		m := &episode.Meta{Slug: slug}
		if err := m.WriteTo(dir); err == nil {
			t.Errorf("slug %q: expected error, got nil", slug)
		}
	}
}

func TestWriteAndReadMeta(t *testing.T) {
	dir := t.TempDir()
	m := &episode.Meta{
		Title:           "Rust Wins",
		Slug:            "rust-wins",
		JoplinID:        "abc123",
		SourceURL:       "https://example.com",
		PublishedAt:     time.Date(2026, 2, 28, 9, 0, 0, 0, time.UTC),
		DurationSeconds: 342,
		FileSizeBytes:   5482340,
		Description:     "First sentence.",
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	got, err := episode.ReadMeta(filepath.Join(dir, "rust-wins.meta.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != m.Title {
		t.Errorf("title mismatch: got %q, want %q", got.Title, m.Title)
	}
	if got.DurationSeconds != m.DurationSeconds {
		t.Errorf("duration mismatch: got %d, want %d", got.DurationSeconds, m.DurationSeconds)
	}
	if got.Slug != m.Slug {
		t.Errorf("slug mismatch: got %q, want %q", got.Slug, m.Slug)
	}
	if got.JoplinID != m.JoplinID {
		t.Errorf("joplin id mismatch: got %q, want %q", got.JoplinID, m.JoplinID)
	}
	if got.FileSizeBytes != m.FileSizeBytes {
		t.Errorf("file size mismatch: got %d, want %d", got.FileSizeBytes, m.FileSizeBytes)
	}
	if got.Description != m.Description {
		t.Errorf("description mismatch: got %q, want %q", got.Description, m.Description)
	}
	if !got.PublishedAt.Equal(m.PublishedAt) {
		t.Errorf("published at mismatch: got %v, want %v", got.PublishedAt, m.PublishedAt)
	}
}

// TestMetaWriteTo_OutputMode verifies that the written meta.yaml has mode 0644.
// os.CreateTemp creates files with mode 0600; without an explicit Chmod the
// final file inherits the restricted mode.
func TestMetaWriteTo_OutputMode(t *testing.T) {
	dir := t.TempDir()
	m := &episode.Meta{Slug: "test-ep", Title: "Test", PublishedAt: time.Now().UTC()}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "test-ep.meta.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0644 {
		t.Errorf("meta.yaml mode = %04o, want 0644", got)
	}
}

// TestWriteTo_PreservesBodyHash verifies that body_hash round-trips through
// WriteTo and ReadMeta unchanged.
func TestWriteTo_PreservesBodyHash(t *testing.T) {
	dir := t.TempDir()
	m := &episode.Meta{
		Slug:        "ep-1",
		Title:       "Ep 1",
		PublishedAt: time.Now().UTC(),
		BodyHash:    "abc123deadbeef",
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	got, err := episode.ReadMeta(filepath.Join(dir, "ep-1.meta.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got.BodyHash != m.BodyHash {
		t.Errorf("body_hash round-trip: got %q, want %q", got.BodyHash, m.BodyHash)
	}
}

// TestWriteTo_NoTempFileLeftAfterSuccess verifies that WriteTo cleans up
// any intermediate temp file it creates, leaving only the final meta file.
func TestWriteTo_NoTempFileLeftAfterSuccess(t *testing.T) {
	dir := t.TempDir()
	m := &episode.Meta{Slug: "clean-ep", Title: "Clean", PublishedAt: time.Now().UTC()}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "clean-ep.meta.yaml" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected only clean-ep.meta.yaml, found: %v", names)
	}
}

// TestWriteTo_ReplacesReadOnlyFile verifies that WriteTo uses a temp-file +
// rename strategy (atomic write). os.Rename replaces a target file based on
// parent-directory permission, not target-file permission, so this test is
// RED with a plain os.WriteFile implementation (EACCES) and GREEN with
// the temp+rename approach.
func TestWriteTo_ReplacesReadOnlyFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to any file regardless of mode")
	}
	dir := t.TempDir()
	finalPath := filepath.Join(dir, "rust-wins.meta.yaml")
	if err := os.WriteFile(finalPath, []byte("stale"), 0400); err != nil {
		t.Fatal(err)
	}

	m := &episode.Meta{Slug: "rust-wins", Title: "Rust Wins", PublishedAt: time.Now().UTC()}
	if err := m.WriteTo(dir); err != nil {
		t.Fatalf("WriteTo failed on read-only target: %v (want success via atomic rename)", err)
	}

	data, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("can't read written meta: %v", err)
	}
	if !strings.Contains(string(data), "rust-wins") {
		t.Errorf("stale content not replaced; got: %s", data)
	}
}
