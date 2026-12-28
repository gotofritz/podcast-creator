package feed

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
)

// test-local structs for decoding the RSS output.
type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Description string    `xml:"description"`
	Author      string    `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd author"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string       `xml:"title"`
	Description string       `xml:"description"`
	PubDate     string       `xml:"pubDate"`
	Enclosure   rssEnclosure `xml:"enclosure"`
	Duration    string       `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd duration"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

func parseRSS(t *testing.T, out string) rssDoc {
	t.Helper()
	var doc rssDoc
	if err := xml.NewDecoder(strings.NewReader(out)).Decode(&doc); err != nil {
		t.Fatalf("output is not well-formed XML: %v", err)
	}
	return doc
}

// @openspec feed#episodes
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
	out, err := Build(cfg, episodes)
	if err != nil {
		t.Fatal(err)
	}

	doc := parseRSS(t, out)

	if doc.Channel.Title != "My Podcast" {
		t.Errorf("channel title: got %q", doc.Channel.Title)
	}
	if len(doc.Channel.Items) != 1 {
		t.Fatalf("want 1 item, got %d", len(doc.Channel.Items))
	}
	item := doc.Channel.Items[0]
	if !strings.Contains(item.Enclosure.URL, "ep-1.mp3") {
		t.Errorf("enclosure URL missing ep-1.mp3: %q", item.Enclosure.URL)
	}
	if item.Duration == "" {
		t.Error("itunes:duration missing")
	}
}

// @openspec feed#special-characters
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

	// XML decode proves well-formedness; decoded values must round-trip to originals.
	doc := parseRSS(t, out)

	if doc.Channel.Title != cfg.Title {
		t.Errorf("channel title: got %q, want %q", doc.Channel.Title, cfg.Title)
	}
	if doc.Channel.Description != cfg.Description {
		t.Errorf("channel description: got %q, want %q", doc.Channel.Description, cfg.Description)
	}
	if len(doc.Channel.Items) != 1 {
		t.Fatalf("want 1 item, got %d", len(doc.Channel.Items))
	}
	if doc.Channel.Author != cfg.Author {
		t.Errorf("itunes:author: got %q, want %q", doc.Channel.Author, cfg.Author)
	}
	item := doc.Channel.Items[0]
	if item.Title != episodes[0].Title {
		t.Errorf("item title: got %q, want %q", item.Title, episodes[0].Title)
	}
	if item.Description != episodes[0].Description {
		t.Errorf("item description: got %q, want %q", item.Description, episodes[0].Description)
	}
}
