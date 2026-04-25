package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/user/podcast-creator/internal/episode"
	"github.com/user/podcast-creator/internal/feed"
)

func TestFeedCmd_WritesFeedXML(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{
		Title:           "Ep 1",
		Slug:            "ep-1",
		PublishedAt:     time.Now(),
		DurationSeconds: 60,
		FileSizeBytes:   500,
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "feed.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<rss") {
		t.Error("invalid feed.xml")
	}
}

func TestFeedCmd_ContainsPodcastTitle(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{
		Title:       "Test Episode",
		Slug:        "test-episode",
		PublishedAt: time.Now(),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	cfg := feed.Config{Title: "My Great Podcast", BaseURL: "https://example.com"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, "feed.xml"))
	if !strings.Contains(string(data), "My Great Podcast") {
		t.Error("feed.xml missing podcast title")
	}
}

func TestFeedCmd_TrailingSlashBaseURL(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{
		Title:       "Ep 1",
		Slug:        "ep-1",
		PublishedAt: time.Now(),
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com/"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, "feed.xml"))
	if strings.Contains(string(data), "//ep-1.mp3") {
		t.Error("feed.xml contains double slash in episode URL")
	}
}

func TestFeedCmd_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "feed.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<rss") {
		t.Error("feed.xml missing <rss>")
	}
}
