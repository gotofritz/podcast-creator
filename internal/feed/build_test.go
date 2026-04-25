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

func TestBuild_EscapesSpecialChars(t *testing.T) {
	cfg := Config{
		Title:       "Foo & Bar <Podcast>",
		Description: `"Quoted" & noted`,
		Author:      "A&B",
		Email:       "a@example.com",
		Language:    "en",
		BaseURL:     "https://example.com",
		ImageURL:    "https://example.com/art.png",
	}
	episodes := []episode.Meta{
		{
			Title:       `Episode "One" & <Two>`,
			Slug:        "ep-1",
			Description: "A & B < C.",
			PublishedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		},
	}
	out, err := Build(cfg, episodes)
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		bad  string
		good string
		name string
	}{
		{"Foo & Bar", "Foo &amp; Bar", "& in channel title"},
		{"<Podcast>", "&lt;Podcast&gt;", "< > in channel title"},
		{`"Quoted"`, "&#34;Quoted&#34;", `" in channel description`},
		{"A&B", "A&amp;B", "& in author"},
		{`"One"`, "&#34;One&#34;", `" in episode title`},
		{"<Two>", "&lt;Two&gt;", "< > in episode title"},
		{"A & B", "A &amp; B", "& in episode description"},
	}
	for _, c := range checks {
		if strings.Contains(out, c.bad) {
			t.Errorf("unescaped %s: raw %q found in output", c.name, c.bad)
		}
		if !strings.Contains(out, c.good) {
			t.Errorf("escaped %s: %q not found in output", c.name, c.good)
		}
	}
}
