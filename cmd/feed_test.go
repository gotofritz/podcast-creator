package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/episode"
	"github.com/user/podcast-creator/internal/feed"
)

// @openspec feed#episodes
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

// @openspec feed#about-the-podcast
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

// @openspec feed#slash-at-the-end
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

// @openspec feed#no-episodes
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

// @openspec feed#about-the-podcast
func TestFeedCmd_ViperWiring(t *testing.T) {
	dir := t.TempDir()
	m := episode.Meta{
		Title:           "Viper Ep",
		Slug:            "viper-ep",
		PublishedAt:     time.Now(),
		DurationSeconds: 90,
		FileSizeBytes:   1200,
	}
	if err := m.WriteTo(dir); err != nil {
		t.Fatal(err)
	}

	viper.Set("output.dir", dir)
	viper.Set("podcast.title", "Viper Test Podcast")
	viper.Set("podcast.base_url", "https://viper.example.com/")
	t.Cleanup(viper.Reset)

	if err := feedCmd.RunE(feedCmd, nil); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "feed.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Viper Test Podcast") {
		t.Error("feed.xml missing podcast title from viper config")
	}
	if strings.Contains(string(data), "//viper-ep.mp3") {
		t.Error("feed.xml contains double slash — trailing slash not stripped via viper path")
	}
}

func TestFeedCmd_IsRegisteredWithRoot(t *testing.T) {
	for _, c := range rootCmd.Commands() {
		if c.Use == "feed" {
			return
		}
	}
	t.Error("feedCmd is not registered with rootCmd")
}

// @openspec feed#replaced
//
// TestRunFeed_NoTempFileLeftAfterSuccess verifies that runFeed leaves only
// feed.xml in the output directory — no intermediate temp files.
func TestRunFeed_NoTempFileLeftAfterSuccess(t *testing.T) {
	dir := t.TempDir()
	cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatal(err)
	}

	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "feed.xml" {
			t.Errorf("unexpected file left behind: %s", e.Name())
		}
	}
}

// @openspec feed#readable
//
// TestRunFeed_OutputMode verifies that feed.xml is written with mode 0644.
// os.CreateTemp creates files with mode 0600; without an explicit Chmod the
// final file inherits the restricted mode, breaking workflows where another
// user or process reads the output directory.
func TestRunFeed_OutputMode(t *testing.T) {
	dir := t.TempDir()
	cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "feed.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0644 {
		t.Errorf("feed.xml mode = %04o, want 0644", got)
	}
}

// @openspec feed#replaced
//
// TestRunFeed_AtomicWrite_ReplacesReadOnlyFeed verifies that runFeed uses a
// temp-file + rename strategy. os.Rename replaces a target based on
// parent-directory permission, not target-file permission, so this test is
// RED with a plain os.WriteFile implementation (EACCES on the 0400 target)
// and GREEN with the temp+rename approach.
func TestRunFeed_AtomicWrite_ReplacesReadOnlyFeed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to any file regardless of mode")
	}
	dir := t.TempDir()
	feedPath := filepath.Join(dir, "feed.xml")
	if err := os.WriteFile(feedPath, []byte("<rss>old</rss>"), 0400); err != nil {
		t.Fatal(err)
	}

	cfg := feed.Config{Title: "Pod", BaseURL: "https://example.com"}
	if err := runFeed(dir, cfg); err != nil {
		t.Fatalf("runFeed failed on read-only feed.xml: %v (want success via atomic rename)", err)
	}

	data, err := os.ReadFile(feedPath)
	if err != nil {
		t.Fatalf("can't read feed.xml after write: %v", err)
	}
	if strings.Contains(string(data), "<rss>old</rss>") {
		t.Error("stale feed content not replaced")
	}
}
