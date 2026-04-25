package cmd

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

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
	err := runList(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Rust Wins") {
		t.Error("title missing")
	}
}
