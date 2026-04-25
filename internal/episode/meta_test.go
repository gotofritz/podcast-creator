package episode_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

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
