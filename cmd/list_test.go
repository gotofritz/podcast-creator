package cmd

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

// @openspec episode-archive#episodes
func TestListCmd_PrintsEpisodes(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{
		Title:           "Rust Wins",
		Slug:            "rust-wins",
		DurationSeconds: 300,
		FileSizeBytes:   1024,
		PublishedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := runList(dir, &buf); err != nil {
		t.Fatal(err)
	}

	want := "2026-01-01  Rust Wins  300s  1024 bytes\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// @openspec episode-archive#order
func TestListCmd_OrdersNewestFirst(t *testing.T) {
	dir := t.TempDir()
	older := episode.Meta{
		Title:       "Old Episode",
		Slug:        "old-episode",
		PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	newer := episode.Meta{
		Title:       "New Episode",
		Slug:        "new-episode",
		PublishedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
	}
	for _, m := range []episode.Meta{older, newer} {
		if err := m.WriteTo(dir); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	if err := runList(dir, &buf); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), buf.String())
	}
	if !strings.Contains(lines[0], "New Episode") {
		t.Errorf("first line should be newest: got %q", lines[0])
	}
	if !strings.Contains(lines[1], "Old Episode") {
		t.Errorf("second line should be oldest: got %q", lines[1])
	}
}

func TestListCmd_WriteError(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{
		Title:       "Rust Wins",
		Slug:        "rust-wins",
		PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	if err := runList(dir, &failWriter{}); err == nil {
		t.Error("expected write error, got nil")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) {
	return 0, &brokenPipe{}
}

type brokenPipe struct{}

func (brokenPipe) Error() string { return "broken pipe" }
