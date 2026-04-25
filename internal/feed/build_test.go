package feed

import (
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

func TestBuild_ValidRSS(t *testing.T) {
	cfg := Config{
		Title:       "My Podcast",
		Description: "Test feed",
		Author:      "Alice",
		Email:       "alice@example.com",
		Language:    "en",
		BaseURL:     "https://alice.github.io/podcast",
		ImageURL:    "https://alice.github.io/podcast/artwork.png",
	}
	episodes := []episode.Meta{
		{
			Title:           "Ep 1",
			Slug:            "ep-1",
			PublishedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			DurationSeconds: 300,
			FileSizeBytes:   1000000,
			Description:     "First episode.",
		},
	}
	xml, err := Build(cfg, episodes)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(xml, "<rss") {
		t.Error("missing <rss>")
	}
	if !strings.Contains(xml, "My Podcast") {
		t.Error("missing title")
	}
	if !strings.Contains(xml, "ep-1.mp3") {
		t.Error("missing episode URL")
	}
	if !strings.Contains(xml, "<itunes:duration>") {
		t.Error("missing itunes duration")
	}
}
