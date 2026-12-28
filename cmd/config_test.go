package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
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

// @openspec configuration#in-the-podcast-s-folder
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

// @openspec configuration#in-the-podcast-s-folder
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

// @openspec configuration#for-every-podcast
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

// @openspec configuration#already-there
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

// @openspec configuration#with-force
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

// @openspec configuration#folder-not-there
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

// @openspec configuration#input-ends-early
//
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

// @openspec configuration#answers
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

// @openspec configuration#blank-answer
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

// @openspec configuration#invalid-address
//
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

// @openspec configuration#invalid-address
//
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

// @openspec configuration#invalid-address
//
// TestRunConfigInit_InteractiveSchemeOnlyURLIsRejected verifies that a URL with
// a valid scheme but no host (e.g. "http://") is re-prompted rather than accepted.
func TestRunConfigInit_InteractiveSchemeOnlyURLIsRejected(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// TTS URL is at index 7. Supply "http://" (passes old prefix check, fails
	// validateHTTPURL), then a valid URL.
	inputs := strings.Repeat("\n", 7) + "http://\nhttp://localhost:8000\n" + strings.Repeat("\n", 2)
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
	if cfg.TTS.URL != "http://localhost:8000" {
		t.Errorf("tts.url = %q; scheme-only URL must be rejected and re-prompted", cfg.TTS.URL)
	}
}

// @openspec configuration#answers
//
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

// @openspec configuration#answers
func TestRunConfigInit_InteractiveNoPlaceholderCollision(t *testing.T) {
	// Setting title to the same string as the TTS URL default must not corrupt
	// either field — each prompt writes to an isolated struct field.
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// title="http://localhost:8000" (same as TTS URL default), all other fields blank.
	inputs := "http://localhost:8000\n" + strings.Repeat("\n", len(configPrompts)-1)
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
	if cfg.TTS.URL != "http://localhost:8000" {
		t.Errorf("tts.url = %q; default must be preserved when title matches it", cfg.TTS.URL)
	}
	if cfg.Podcast.Title != "http://localhost:8000" {
		t.Errorf("podcast.title = %q, want %q", cfg.Podcast.Title, "http://localhost:8000")
	}
}

// @openspec configuration#in-the-podcast-s-folder
func TestConfigInitDest_LocalReturnsRelativePath(t *testing.T) {
	got, err := configInitDest(false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "config.yaml" {
		t.Errorf("got %q, want %q", got, "config.yaml")
	}
}

// @openspec configuration#for-every-podcast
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

// ── config doctor ──────────────────────────────────────────────────────────

func TestConfigDoctorCmd_IsRegisteredWithConfig(t *testing.T) {
	var found bool
	for _, c := range rootCmd.Commands() {
		if c.Use == "config" {
			for _, sub := range c.Commands() {
				if sub.Use == "doctor" {
					found = true
					break
				}
			}
			break
		}
	}
	if !found {
		t.Error("configDoctorCmd is not registered under configCmd")
	}
}

// @openspec configuration#no-token
func TestRunConfigDoctor_TokenMissingReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	// joplin.api_token intentionally absent

	var out strings.Builder
	err := runConfigDoctor(&out)
	if err == nil {
		t.Fatal("expected error when token is missing, got nil")
	}
	if !strings.Contains(out.String(), "JOPLIN_API_TOKEN") {
		t.Errorf("output should mention JOPLIN_API_TOKEN, got:\n%s", out.String())
	}
}

// @openspec configuration#all-in-order
func TestRunConfigDoctor_TokenSetReturnsNil(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_token", "test-secret-token")

	var out strings.Builder
	if err := runConfigDoctor(&out); err != nil {
		t.Errorf("expected no error when token is set, got: %v", err)
	}
}

// @openspec configuration#token-set
func TestRunConfigDoctor_MasksToken(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_token", "super-secret-token-value")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if strings.Contains(out.String(), "super-secret-token-value") {
		t.Error("output must not print the literal token value")
	}
}

// @openspec configuration#token-set
func TestRunConfigDoctor_TokenPrefixNotPrinted(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_token", "super-secret-token-value")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	// The first 8 bytes are "super-se" — none of them should appear.
	if strings.Contains(out.String(), "super-se") {
		t.Errorf("output must not expose any prefix bytes of the token, got:\n%s", out.String())
	}
}

// @openspec configuration#token-set
func TestRunConfigDoctor_TokenShowsRedacted(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_token", "any-token")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "[redacted]") {
		t.Errorf("output should show [redacted] for the token, got:\n%s", out.String())
	}
}

func TestRunConfigDoctor_ShowsSetWhenTokenPresent(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_token", "any-token")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "set") {
		t.Errorf("output should say 'set' for the token, got:\n%s", out.String())
	}
}

// @openspec configuration#no-token
func TestRunConfigDoctor_ShowsNotSetWhenTokenAbsent(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_token", "")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "not set") {
		t.Errorf("output should say 'not set' for missing token, got:\n%s", out.String())
	}
}

func TestRunConfigDoctor_OutputDirExistsShowsOK(t *testing.T) {
	validDoctorConfig(t)
	dir := viper.GetString("output.dir")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), dir) {
		t.Errorf("output should include output.dir path, got:\n%s", out.String())
	}
}

// @openspec configuration#unusable-output-folder
func TestRunConfigDoctor_OutputDirMissingReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("output.dir", "/nonexistent/path/for/testing")

	var out strings.Builder
	err := runConfigDoctor(&out)
	if err == nil {
		t.Fatalf("missing output.dir must be a fatal error (publish needs a pre-existing git repo), got nil")
	}
	combined := out.String() + err.Error()
	if !strings.Contains(combined, "/nonexistent/path/for/testing") {
		t.Errorf("error should mention the missing path, got:\n%s\n%v", out.String(), err)
	}
}

// @openspec configuration#all-in-order
func TestRunConfigDoctor_ShowsJoplinURL(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_url", "http://localhost:41184")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "http://localhost:41184") {
		t.Errorf("output should include joplin.api_url, got:\n%s", out.String())
	}
}

// @openspec configuration#all-in-order
func TestRunConfigDoctor_ShowsTTSURL(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("tts.url", "http://localhost:8000")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "http://localhost:8000") {
		t.Errorf("output should include tts.url, got:\n%s", out.String())
	}
}

// validDoctorConfig sets all required fields so individual tests can override
// exactly the one field they are exercising. The output.dir is a temp directory
// with a .git subdirectory so the git-repo check passes.
func validDoctorConfig(t *testing.T) {
	t.Helper()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatalf("create .git in temp dir: %v", err)
	}
	viper.Set("joplin.api_token", "tok")
	viper.Set("joplin.api_url", "http://localhost:41184")
	viper.Set("joplin.tag_queued", "podcast:queued")
	viper.Set("joplin.tag_published", "podcast:published")
	viper.Set("tts.url", "http://localhost:8000")
	viper.Set("output.dir", dir)
}

// @openspec configuration#wrong-address
func TestRunConfigDoctor_EmptyJoplinURLReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_url", "")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for empty joplin.api_url, got nil")
	}
}

// @openspec configuration#wrong-address
func TestRunConfigDoctor_MalformedJoplinURLReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.api_url", "not-a-url")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for malformed joplin.api_url, got nil")
	}
}

// @openspec configuration#wrong-address
func TestRunConfigDoctor_EmptyTTSURLReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("tts.url", "")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for empty tts.url, got nil")
	}
}

// @openspec configuration#address-of-the-speech-server-with-a-path
func TestRunConfigDoctor_TTSURLWithPathReturnsError(t *testing.T) {
	// http://localhost:8000/tts would become /tts/tts at runtime because
	// PocketProvider always appends /tts itself.
	validDoctorConfig(t)
	viper.Set("tts.url", "http://localhost:8000/tts")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for tts.url with a non-root path, got nil")
	}
}

// @openspec configuration#wrong-address
func TestRunConfigDoctor_MalformedTTSURLReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("tts.url", "localhost:8000") // missing scheme

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for malformed tts.url, got nil")
	}
}

// @openspec configuration#unusable-output-folder
func TestRunConfigDoctor_EmptyOutputDirReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("output.dir", "")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for empty output.dir, got nil")
	}
}

// @openspec configuration#unusable-output-folder
func TestRunConfigDoctor_OutputDirIsFileReturnsError(t *testing.T) {
	validDoctorConfig(t)
	f, err := os.CreateTemp(t.TempDir(), "*.mp3")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	viper.Set("output.dir", f.Name())

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatalf("expected error when output.dir is a regular file, got nil")
	}
}

// @openspec configuration#old-speech-settings
func TestRunConfigDoctor_LegacyTTSVoiceFieldSuggestsMigration(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("tts.url", "")      // no url — legacy config
	viper.Set("tts.voice", "Ava") // old shape

	var out strings.Builder
	err := runConfigDoctor(&out)
	if err == nil {
		t.Fatal("expected error for legacy tts config, got nil")
	}
	combined := out.String() + err.Error()
	// Must detect the old key and tell the user what to change.
	if !strings.Contains(combined, "tts.voice") {
		t.Errorf("output should mention the legacy tts.voice key to guide migration, got:\n%s\n%v", out.String(), err)
	}
}

// @openspec configuration#tag-not-set
func TestRunConfigDoctor_EmptyTagQueuedReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.tag_queued", "")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for empty joplin.tag_queued, got nil")
	}
}

// @openspec configuration#tag-not-set
func TestRunConfigDoctor_EmptyTagPublishedReturnsError(t *testing.T) {
	validDoctorConfig(t)
	viper.Set("joplin.tag_published", "")

	var out strings.Builder
	if err := runConfigDoctor(&out); err == nil {
		t.Fatal("expected error for empty joplin.tag_published, got nil")
	}
}

// @openspec configuration#unusable-output-folder
func TestRunConfigDoctor_OutputDirNotGitRepoReturnsError(t *testing.T) {
	validDoctorConfig(t)
	// Replace output.dir with a plain directory that has no .git inside.
	plainDir := t.TempDir()
	viper.Set("output.dir", plainDir)

	var out strings.Builder
	err := runConfigDoctor(&out)
	if err == nil {
		t.Fatal("expected error when output.dir exists but contains no .git, got nil")
	}
	combined := out.String() + err.Error()
	if !strings.Contains(combined, ".git") {
		t.Errorf("error should mention .git, got:\n%s\n%v", out.String(), err)
	}
}

// @openspec configuration#all-in-order
func TestRunConfigDoctor_OutputDirIsGitRepoShowsOK(t *testing.T) {
	validDoctorConfig(t)
	// validDoctorConfig creates a temp dir with .git, so this should pass cleanly.

	var out strings.Builder
	if err := runConfigDoctor(&out); err != nil {
		t.Errorf("expected no error for valid git repo output.dir, got: %v\noutput:\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "[OK]") {
		t.Errorf("expected [OK] for output.dir, got:\n%s", out.String())
	}
}

// ── cleaner doctor checks ────────────────────────────────────────────────────

func TestRunConfigDoctor_CleanerEndpointReachable_NoWarning(t *testing.T) {
	validDoctorConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	viper.Set("cleaner.endpoint", srv.URL)

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if strings.Contains(out.String(), "cleaner") && strings.Contains(out.String(), "unreachable") {
		t.Errorf("should not warn about reachable endpoint, got:\n%s", out.String())
	}
}

func TestRunConfigDoctor_CleanerEndpoint4xx_NoWarning(t *testing.T) {
	// Any HTTP response (including 4xx) counts as reachable.
	validDoctorConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	viper.Set("cleaner.endpoint", srv.URL)

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if strings.Contains(out.String(), "unreachable") {
		t.Errorf("404 response should count as reachable, got:\n%s", out.String())
	}
}

// @openspec configuration#language-model-does-not-answer
func TestRunConfigDoctor_CleanerEndpointUnreachable_PrintsWarning(t *testing.T) {
	validDoctorConfig(t)
	// Port 1 is reserved and will refuse connections on any reasonable system.
	viper.Set("cleaner.endpoint", "http://127.0.0.1:1")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "unreachable") {
		t.Errorf("expected unreachable warning for refused connection, got:\n%s", out.String())
	}
}

// @openspec configuration#language-model-does-not-answer
func TestRunConfigDoctor_CleanerEndpointTimeout_PrintsWarning(t *testing.T) {
	validDoctorConfig(t)
	// Server accepts connection but never responds.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Second)
	}))
	defer srv.Close()
	viper.Set("cleaner.endpoint", srv.URL)

	start := time.Now()
	var out strings.Builder
	_ = runConfigDoctor(&out)
	elapsed := time.Since(start)

	if !strings.Contains(out.String(), "unreachable") {
		t.Errorf("expected unreachable warning for timeout, got:\n%s", out.String())
	}
	// Should time out well before 10s.
	if elapsed > 8*time.Second {
		t.Errorf("doctor took %v, expected ~3s timeout", elapsed)
	}
}

func TestRunConfigDoctor_CleanerEndpointSet_EmptyModel_PrintsNote(t *testing.T) {
	validDoctorConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	viper.Set("cleaner.endpoint", srv.URL)
	viper.Set("cleaner.model", "")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if !strings.Contains(out.String(), "model") || !strings.Contains(out.String(), "Ollama") {
		t.Errorf("expected note about empty model for Ollama, got:\n%s", out.String())
	}
}

func TestRunConfigDoctor_NoCleanerEndpoint_NoCleanerSection(t *testing.T) {
	validDoctorConfig(t)
	// No cleaner.endpoint set — cleaner section should not appear.
	viper.Set("cleaner.endpoint", "")

	var out strings.Builder
	_ = runConfigDoctor(&out)
	if strings.Contains(out.String(), "Cleaner:") {
		t.Errorf("cleaner section should not appear when endpoint not set, got:\n%s", out.String())
	}
}

// ── config init cleaner prompts ──────────────────────────────────────────────

func TestRunConfigInit_NonInteractive_HasCommentedCleanerBlock(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(dest)
	if !strings.Contains(string(data), "# cleaner (LLM — optional):") {
		t.Errorf("non-interactive config should include commented LLM cleaner block, got:\n%s", string(data))
	}
	if !strings.Contains(string(data), "cleaned_tag:") {
		t.Errorf("non-interactive config should include cleaner.cleaned_tag, got:\n%s", string(data))
	}
}

func TestRunConfigInit_InteractiveCleaner_EmptyEndpoint_OmitsSection(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// 10 blanks for main prompts, 1 blank for cleaner endpoint (skip).
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	content := string(data)
	if strings.Contains(content, "endpoint:") {
		t.Errorf("cleaner.endpoint should be absent when skipped, got:\n%s", content)
	}
	if !strings.Contains(content, "cleaned_tag:") {
		t.Errorf("cleaner.cleaned_tag should always be present, got:\n%s", content)
	}
}

// TestRunConfigInit_InteractiveCleaner_InvalidThenSkip_PreservesTagFields
// verifies that entering an invalid endpoint URL and then pressing Enter to
// skip produces the same output as skipping the endpoint on the first try.
// The retry path previously returned nil, losing cleaned_tag / raw_backup_tag.
func TestRunConfigInit_InteractiveCleaner_InvalidThenSkip_PreservesTagFields(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// 10 blanks for main prompts, invalid URL, then blank to skip.
	inputs := strings.Repeat("\n", len(configPrompts)) + "not-a-valid-url\n\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	content := string(data)
	if strings.Contains(content, "endpoint:") {
		t.Errorf("cleaner.endpoint must be absent after invalid+skip, got:\n%s", content)
	}
	if !strings.Contains(content, "cleaned_tag:") {
		t.Errorf("cleaner.cleaned_tag must be present after invalid+skip (same as direct skip), got:\n%s", content)
	}
}

func TestRunConfigInit_InteractiveCleaner_WithEndpoint_WritesEndpoint(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// 10 blanks for main prompts, endpoint, blank for model (keep empty).
	inputs := strings.Repeat("\n", len(configPrompts)) + "http://localhost:8080\n\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	content := string(data)
	if !strings.Contains(content, "http://localhost:8080") {
		t.Errorf("cleaner.endpoint should be written, got:\n%s", content)
	}
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Cleaner == nil {
		t.Fatal("cfg.Cleaner should not be nil when endpoint was provided")
	}
	if cfg.Cleaner.Endpoint != "http://localhost:8080" {
		t.Errorf("cleaner.endpoint = %q, want %q", cfg.Cleaner.Endpoint, "http://localhost:8080")
	}
	if cfg.Cleaner.Model != "" {
		t.Errorf("cleaner.model should be empty when user pressed Enter, got %q", cfg.Cleaner.Model)
	}
}

func TestRunConfigInit_InteractiveCleaner_WithEndpointAndModel_WritesBoth(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	inputs := strings.Repeat("\n", len(configPrompts)) + "http://localhost:11434\nllama3\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Cleaner == nil {
		t.Fatal("cfg.Cleaner should not be nil")
	}
	if cfg.Cleaner.Endpoint != "http://localhost:11434" {
		t.Errorf("cleaner.endpoint = %q, want %q", cfg.Cleaner.Endpoint, "http://localhost:11434")
	}
	if cfg.Cleaner.Model != "llama3" {
		t.Errorf("cleaner.model = %q, want %q", cfg.Cleaner.Model, "llama3")
	}
}

func TestRunConfigInit_InteractiveCleaner_InvalidURL_Reprompts(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// 10 blanks, invalid URL, valid URL, blank model.
	inputs := strings.Repeat("\n", len(configPrompts)) + "not-a-url\nhttp://localhost:8080\n\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Cleaner == nil || cfg.Cleaner.Endpoint != "http://localhost:8080" {
		t.Errorf("cleaner.endpoint = %v, want http://localhost:8080 after invalid+valid input", cfg.Cleaner)
	}
}

// ── config init interactive update (existing file) ───────────────────────────

// @openspec configuration#updating-a-config
//
// TestRunConfigInit_InteractiveDoesNotRefuseExistingFile verifies that
// --interactive does not require --force when config.yaml already exists.
func TestRunConfigInit_InteractiveDoesNotRefuseExistingFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(dest, []byte("podcast:\n  title: Old Title\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// All blanks — just accept defaults.
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n"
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
		t.Fatalf("interactive mode must not refuse existing file, got: %v", err)
	}
}

// @openspec configuration#updating-a-config
//
// TestRunConfigInit_InteractiveLoadsExistingValuesAsDefaults verifies that
// values from an existing config.yaml are shown as defaults in interactive mode.
func TestRunConfigInit_InteractiveLoadsExistingValuesAsDefaults(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Seed with a custom title.
	existing := `podcast:
  title: Existing Podcast
  description: Old description
  author: Old Author
  email: old@example.com
  language: de
  base_url: https://old.example.com/pod
  image_url: https://old.example.com/pod/art.png
tts:
  provider: pocket-tts
  url: http://localhost:9000
output:
  dir: ./audio
publish:
  branch: gh-pages
joplin:
  api_url: http://localhost:41184
  api_token: ""
  tag_queued: podcast:queued
  tag_published: podcast:published
`
	if err := os.WriteFile(dest, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	// All blanks — user accepts all defaults.
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n"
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
	if cfg.Podcast.Title != "Existing Podcast" {
		t.Errorf("title = %q, want existing value %q", cfg.Podcast.Title, "Existing Podcast")
	}
	if cfg.TTS.URL != "http://localhost:9000" {
		t.Errorf("tts.url = %q, want existing value %q", cfg.TTS.URL, "http://localhost:9000")
	}
	if cfg.Output.Dir != "./audio" {
		t.Errorf("output.dir = %q, want existing value %q", cfg.Output.Dir, "./audio")
	}
}

// @openspec configuration#updating-a-config
//
// TestRunConfigInit_InteractiveCanOverrideExistingValues verifies that a user
// can change individual fields while leaving others at the existing values.
func TestRunConfigInit_InteractiveCanOverrideExistingValues(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	existing := `podcast:
  title: Old Title
  description: Old Desc
  author: Old Author
  email: old@example.com
  language: en
  base_url: https://old.example.com
  image_url: https://old.example.com/art.png
tts:
  provider: pocket-tts
  url: http://localhost:8000
output:
  dir: .
publish:
  branch: main
joplin:
  api_url: http://localhost:41184
  api_token: ""
  tag_queued: podcast:queued
  tag_published: podcast:published
`
	if err := os.WriteFile(dest, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	// Change only the title (first prompt); accept defaults for the rest.
	inputs := "New Title\n" + strings.Repeat("\n", len(configPrompts)-1) + "\n"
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
	if cfg.Podcast.Title != "New Title" {
		t.Errorf("title = %q, want %q", cfg.Podcast.Title, "New Title")
	}
	if cfg.Podcast.Description != "Old Desc" {
		t.Errorf("description = %q; unchanged field should keep existing value", cfg.Podcast.Description)
	}
}

// TestRunConfigInit_InteractiveExistingCleanerKeptOnBlankInput verifies that
// an existing cleaner endpoint is preserved when the user presses Enter.
func TestRunConfigInit_InteractiveExistingCleanerKeptOnBlankInput(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	existing := `podcast:
  title: My Pod
  description: Desc
  author: Auth
  email: a@b.com
  language: en
  base_url: https://example.com
  image_url: https://example.com/art.png
tts:
  provider: pocket-tts
  url: http://localhost:8000
output:
  dir: .
publish:
  branch: main
joplin:
  api_url: http://localhost:41184
  api_token: ""
  tag_queued: podcast:queued
  tag_published: podcast:published
cleaner:
  endpoint: http://localhost:8080
  model: llama3
`
	if err := os.WriteFile(dest, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	// All blanks including cleaner prompts — should keep existing cleaner values.
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n\n"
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
	if cfg.Cleaner == nil {
		t.Fatal("cleaner should be preserved when user presses Enter")
	}
	if cfg.Cleaner.Endpoint != "http://localhost:8080" {
		t.Errorf("cleaner.endpoint = %q, want existing value", cfg.Cleaner.Endpoint)
	}
	if cfg.Cleaner.Model != "llama3" {
		t.Errorf("cleaner.model = %q, want existing value", cfg.Cleaner.Model)
	}
}

// @openspec configuration#already-there
//
// TestRunConfigInit_NonInteractiveStillRefusesExistingFile verifies that
// non-interactive mode still requires --force when config.yaml exists.
func TestRunConfigInit_NonInteractiveStillRefusesExistingFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(dest, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err == nil {
		t.Fatal("non-interactive mode must refuse existing file without --force")
	}
}

// ── config init fetcher prompts ──────────────────────────────────────────────

// @openspec configuration#fetching-is-on
func TestRunConfigInit_NonInteractive_HasFetcherEnabledByDefault(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := runConfigInitTo(os.Stdin, dest, false, false, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(dest)
	if !strings.Contains(string(data), "fetcher:") {
		t.Errorf("non-interactive config should include fetcher section, got:\n%s", string(data))
	}
	if !strings.Contains(string(data), "enabled: true") {
		t.Errorf("non-interactive config should have fetcher.enabled: true by default, got:\n%s", string(data))
	}
}

// @openspec configuration#settings-not-asked-for
func TestRunConfigInit_Interactive_PreservesCleanerAdvancedFields(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	existing := "podcast:\n  title: T\n  description: D\n  author: A\n  email: e@e.com\n  language: en\n  base_url: http://x.com\n  image_url: http://x.com/img.png\ntts:\n  provider: pocket-tts\n  url: http://localhost:8000\noutput:\n  dir: .\npublish:\n  branch: main\njoplin:\n  api_url: http://localhost:41184\n  api_token: \"\"\n  tag_queued: podcast:queued\n  tag_published: podcast:published\ncleaner:\n  endpoint: http://127.0.0.1:8080\n  timeout_secs: 600\n  max_input_chars: 40000\n"
	if err := os.WriteFile(dest, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	// Blanks for all prompts + blank for cleaner endpoint (keep existing).
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Cleaner == nil {
		t.Fatal("cleaner section should be preserved")
	}
	if cfg.Cleaner.TimeoutSecs != 600 {
		t.Errorf("cleaner.timeout_secs = %d, want 600", cfg.Cleaner.TimeoutSecs)
	}
	if cfg.Cleaner.MaxInputChars != 40000 {
		t.Errorf("cleaner.max_input_chars = %d, want 40000", cfg.Cleaner.MaxInputChars)
	}
}

func TestRunConfigInit_Interactive_PreservesFetcherWhenEnabled(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Write existing config with fetcher enabled.
	existing := "podcast:\n  title: T\n  description: D\n  author: A\n  email: e@e.com\n  language: en\n  base_url: http://x.com\n  image_url: http://x.com/img.png\ntts:\n  provider: pocket-tts\n  url: http://localhost:8000\noutput:\n  dir: .\npublish:\n  branch: main\njoplin:\n  api_url: http://localhost:41184\n  api_token: \"\"\n  tag_queued: podcast:queued\n  tag_published: podcast:published\nfetcher:\n  enabled: true\n  timeout_secs: 45\n"
	if err := os.WriteFile(dest, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	// Blanks for all prompts + cleaner (skip) + fetcher (EOF).
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Fetcher == nil {
		t.Fatal("fetcher section should be preserved when it existed in config")
	}
	if !cfg.Fetcher.Enabled {
		t.Error("fetcher.enabled should be preserved as true")
	}
	if cfg.Fetcher.TimeoutSecs != 45 {
		t.Errorf("fetcher.timeout_secs = %d, want 45", cfg.Fetcher.TimeoutSecs)
	}
}

func TestRunConfigInit_Interactive_FetcherEnabled_WritesSection(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Blanks for main prompts, blank for cleaner endpoint, "y" for fetcher.
	inputs := strings.Repeat("\n", len(configPrompts)) + "\ny\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Fetcher == nil {
		t.Fatal("fetcher section should be present when user enabled it")
	}
	if !cfg.Fetcher.Enabled {
		t.Error("fetcher.enabled should be true")
	}
}

// @openspec configuration#fetching-declined
//
// TestRunConfigInit_Interactive_FetcherDeclined_WritesDisabled verifies that
// answering "n" to the fetcher prompt writes an explicit fetcher: enabled: false
// block rather than omitting the section. Without this the viper default of true
// silently re-enables fetching at runtime for users who explicitly declined it.
func TestRunConfigInit_Interactive_FetcherDeclined_WritesDisabled(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Blanks for main prompts, blank for cleaner endpoint, "n" for fetcher.
	inputs := strings.Repeat("\n", len(configPrompts)) + "\nn\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	if !strings.Contains(string(data), "fetcher:") {
		t.Errorf("fetcher section must be present when user declined, got:\n%s", string(data))
	}
	if !strings.Contains(string(data), "enabled: false") {
		t.Errorf("fetcher.enabled must be false when user declined, got:\n%s", string(data))
	}
}

// TestRunConfigInit_Interactive_FreshConfig_FetcherDefaultsToEnabled verifies
// that on a fresh (no existing) config, pressing Enter at the fetcher prompt
// writes fetcher.enabled: true. The interactive default must align with the
// runtime default (viper + config template both default to true), so a user
// who accepts all defaults gets a consistent result.
func TestRunConfigInit_Interactive_FreshConfig_FetcherDefaultsToEnabled(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Blanks for all prompts including fetcher — accept every default.
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Fetcher == nil {
		t.Fatal("fetcher section must be present when default is accepted on fresh config")
	}
	if !cfg.Fetcher.Enabled {
		t.Error("fetcher.enabled must be true when user accepts default on fresh config; got false")
	}
}

// @openspec configuration#settings-not-asked-for
//
// TestRunConfigInit_Interactive_PreservesExistingFetcherFieldsWhenDisabled verifies
// that accepting the default (keep disabled) on an existing config with
// fetcher.enabled: false preserves timeout_secs and user_agent. Rewriting only
// {enabled: false} on a no-op refresh silently drops settings the user expects
// to survive for later re-enablement.
func TestRunConfigInit_Interactive_PreservesExistingFetcherFieldsWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	existing := "podcast:\n  title: T\n  description: D\n  author: A\n  email: e@e.com\n  language: en\n  base_url: http://x.com\n  image_url: http://x.com/img.png\ntts:\n  provider: pocket-tts\n  url: http://localhost:8000\noutput:\n  dir: .\npublish:\n  branch: main\njoplin:\n  api_url: http://localhost:41184\n  api_token: \"\"\n  tag_queued: podcast:queued\n  tag_published: podcast:published\nfetcher:\n  enabled: false\n  timeout_secs: 30\n  user_agent: MyBot/1.0\n"
	if err := os.WriteFile(dest, []byte(existing), 0644); err != nil {
		t.Fatal(err)
	}

	// Blanks for all prompts + cleaner (skip) + fetcher (accept default N → keep disabled).
	inputs := strings.Repeat("\n", len(configPrompts)) + "\n\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	if err := runConfigInitTo(r, dest, false, true, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = r.Close()

	data, _ := os.ReadFile(dest)
	var cfg podcastConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("generated YAML invalid: %v", err)
	}
	if cfg.Fetcher == nil {
		t.Fatal("fetcher section must be preserved")
	}
	if cfg.Fetcher.Enabled {
		t.Error("fetcher.enabled must stay false")
	}
	if cfg.Fetcher.TimeoutSecs != 30 {
		t.Errorf("timeout_secs = %d, want 30 (must be preserved)", cfg.Fetcher.TimeoutSecs)
	}
	if cfg.Fetcher.UserAgent != "MyBot/1.0" {
		t.Errorf("user_agent = %q, want \"MyBot/1.0\" (must be preserved)", cfg.Fetcher.UserAgent)
	}
}
