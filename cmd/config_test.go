package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestConfigInitCmd_IsRegisteredWithRoot(t *testing.T) {
	var found bool
	for _, c := range rootCmd.Commands() {
		if c.Use == "config" {
			found = true
			var hasInit bool
			for _, sub := range c.Commands() {
				if sub.Use == "init" {
					hasInit = true
					break
				}
			}
			if !hasInit {
				t.Error("config command has no 'init' subcommand")
			}
			break
		}
	}
	if !found {
		t.Error("configCmd is not registered with rootCmd")
	}
}

func TestRunConfigInit_WritesFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("could not read written config: %v", err)
	}
	if !strings.Contains(string(data), "podcast:") {
		t.Error("config file missing 'podcast:' section")
	}
	if !strings.Contains(string(data), "JOPLIN_API_TOKEN") {
		t.Error("config file should mention JOPLIN_API_TOKEN")
	}
}

func TestRunConfigInit_LocalOutputDirIsDot(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, _ := os.ReadFile(dest)
	if !strings.Contains(string(data), "\n  dir: .\n") {
		t.Errorf("local config should have output.dir: . , got:\n%s", string(data))
	}
}

func TestRunConfigInit_GlobalOutputDirIsAbsolute(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}
	want := filepath.Join(home, "podcast-audio")

	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	if err := runConfigInitTo(os.Stdin, dest, true, false, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, _ := os.ReadFile(dest)
	content := string(data)
	if strings.Contains(content, "\n  dir: .\n") {
		t.Error("global config should not have output.dir: .")
	}
	if strings.Contains(content, "~/") {
		t.Error("global config should not contain unexpanded ~/... in output.dir")
	}
	if !strings.Contains(content, want) {
		t.Errorf("global config should contain absolute path %q, got:\n%s", want, content)
	}
}

func TestRunConfigInit_RefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(dest, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err == nil {
		t.Fatal("expected error when file already exists")
	}
}

func TestRunConfigInit_ForceOverwrites(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(dest, []byte("old content"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := runConfigInitTo(os.Stdin, dest, false, false, true); err != nil {
		t.Fatalf("unexpected error with --force: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "old content" {
		t.Error("file was not overwritten with --force")
	}
}

func TestRunConfigInit_CreatesParentDir(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "nested", "dir", "config.yaml")

	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := os.Stat(dest); err != nil {
		t.Errorf("config file not created: %v", err)
	}
}

// TestRunConfigInit_InteractiveTruncatedInputReturnsError verifies that EOF
// before all prompts are answered is treated as a cancellation: the function
// must return an error and must not write the config file.
func TestRunConfigInit_InteractiveTruncatedInputReturnsError(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Provide only 3 of the 11 prompts then close the pipe (EOF).
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("My Show\nA podcast\nJane Doe\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()

	if err == nil {
		t.Fatal("expected error on truncated input, got nil")
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Error("config file must not be written when interactive init is cancelled")
	}
}

func TestRunConfigInit_Interactive(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	inputs := "My Tech Show\nTech stuff I like\nJane Doe\njane@example.com\nen\nhttps://jane.github.io/pod\nhttps://jane.github.io/pod/art.png\nhttp://localhost:9090\n./audio\nmain\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "My Tech Show") {
		t.Error("interactive title not written")
	}
	if !strings.Contains(content, "jane@example.com") {
		t.Error("interactive email not written")
	}
	if !strings.Contains(content, "http://localhost:9090") {
		t.Error("interactive TTS URL not written")
	}
}

func TestRunConfigInit_InteractiveKeepsDefaultOnBlankInput(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Send only newlines — every field should keep its default.
	inputs := strings.Repeat("\n", len(configPrompts))
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	// yaml.Marshal omits quotes for plain strings, so check without them.
	if !strings.Contains(string(data), "My Reading List") {
		t.Error("default title should be preserved when input is blank")
	}
}

// TestRunConfigInit_InteractiveInvalidURLReprompts verifies that entering a
// TTS URL without an http(s) scheme triggers a re-prompt, and that the second
// (valid) answer is recorded correctly.
func TestRunConfigInit_InteractiveInvalidURLReprompts(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// TTS URL prompt is at index 7 (0-based). Supply blanks for prompts 0-6,
	// then an invalid value followed by a valid one, then blanks for 8-9.
	inputs := strings.Repeat("\n", 7) + "not-a-url\nhttp://localhost:9090\n" + strings.Repeat("\n", 2)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.TTS.URL != "http://localhost:9090" {
		t.Errorf("tts.url = %q after invalid+valid input, want %q", cfg.TTS.URL, "http://localhost:9090")
	}
}

// TestRunConfigInit_InteractiveURLMultipleInvalidReprompts verifies that multiple
// invalid TTS URL entries (no http(s) scheme, then ftp scheme) are each rejected
// with a re-prompt, and that the first valid entry is accepted.
func TestRunConfigInit_InteractiveURLMultipleInvalidReprompts(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// TTS URL is at index 7. Blanks for 0-6, then two invalid values, then a
	// valid one, then blanks for 8-9.
	inputs := strings.Repeat("\n", 7) + "not-a-url\nftp://bad\nhttps://tts.example.com\n" + strings.Repeat("\n", 2)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.TTS.URL != "https://tts.example.com" {
		t.Errorf("tts.url = %q, want %q (invalid entries must be rejected)", cfg.TTS.URL, "https://tts.example.com")
	}
}

// TestRunConfigInit_InteractiveSpecialCharacters verifies that YAML-special
// characters in user input (colon, hash, double-quotes) are marshaled safely
// and round-trip through yaml.Unmarshal without data loss or parse errors.
func TestRunConfigInit_InteractiveSpecialCharacters(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	title := "My Podcast: AI Edition"       // colon is a YAML key separator
	description := "Top picks # best reads" // hash starts a YAML comment
	author := `"Ghost" Writer`              // double-quotes need quoting

	// Provide values for: title, description, author, then blank for the rest.
	inputs := title + "\n" + description + "\n" + author + "\n" +
		strings.Repeat("\n", len(configPrompts)-3)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}

	// The generated YAML must be syntactically valid.
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML is not valid: %v\nYAML:\n%s", err, string(data))
	}

	// Values must round-trip exactly — no truncation at : or # boundaries.
	if cfg.Podcast.Title != title {
		t.Errorf("title: got %q, want %q", cfg.Podcast.Title, title)
	}
	if cfg.Podcast.Description != description {
		t.Errorf("description: got %q, want %q", cfg.Podcast.Description, description)
	}
	if cfg.Podcast.Author != author {
		t.Errorf("author: got %q, want %q", cfg.Podcast.Author, author)
	}
}

func TestRunConfigInit_InteractiveNoPlaceholderCollision(t *testing.T) {
	// Setting title to the same string as the TTS URL default must not corrupt
	// either field — each prompt writes to an isolated struct field.
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// title="http://localhost:8080" (same as TTS URL default), all other fields blank.
	inputs := "http://localhost:8080\n" + strings.Repeat("\n", len(configPrompts)-1)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	err = runConfigInitTo(r, dest, false, true, false)
	_ = r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.TTS.URL != "http://localhost:8080" {
		t.Errorf("tts.url = %q; default must be preserved when title matches it", cfg.TTS.URL)
	}
	if cfg.Podcast.Title != "http://localhost:8080" {
		t.Errorf("podcast.title = %q, want %q", cfg.Podcast.Title, "http://localhost:8080")
	}
}

func TestConfigInitDest_LocalReturnsRelativePath(t *testing.T) {
	got, err := configInitDest(false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "config.yaml" {
		t.Errorf("got %q, want %q", got, "config.yaml")
	}
}

func TestConfigInitDest_GlobalReturnsAbsolutePath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}
	want := filepath.Join(home, ".podcast", "config.yaml")

	got, err := configInitDest(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDefaultPodcastConfig_GlobalUsesAbsoluteOutputDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}
	want := filepath.Join(home, "podcast-audio")

	cfg, err := defaultPodcastConfig(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Output.Dir != want {
		t.Errorf("output.dir = %q, want %q", cfg.Output.Dir, want)
	}
	if !filepath.IsAbs(cfg.Output.Dir) {
		t.Errorf("output.dir %q should be absolute for global config", cfg.Output.Dir)
	}
}

func TestDefaultPodcastConfig_LocalUsesDot(t *testing.T) {
	cfg, err := defaultPodcastConfig(false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Output.Dir != "." {
		t.Errorf("output.dir = %q, want %q", cfg.Output.Dir, ".")
	}
}
