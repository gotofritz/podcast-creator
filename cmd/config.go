package cmd

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// configTemplate is the scaffold written by `podcast config init` in
// non-interactive mode. It is kept as a raw string so inline YAML comments are
// preserved. output.dir defaults to "." so that when config.yaml lives in the
// root of the GitHub Pages repo generate/feed/publish all operate on that repo
// directly. Global configs substitute a named path (see runConfigInitTo).
const configTemplate = `podcast:
  title: "My Reading List"
  description: "Articles I found interesting"
  author: "Your Name"
  email: "you@example.com"
  language: "en"
  base_url: "https://yourname.github.io/your-podcast"
  image_url: "https://yourname.github.io/your-podcast/artwork.png"

tts:
  provider: pocket-tts   # run: uvx pocket-tts serve
  url: http://localhost:8000

output:
  dir: .

publish:
  branch: main

joplin:
  api_url: "http://localhost:41184"
  api_token: ""       # set via JOPLIN_API_TOKEN env var instead of hardcoding
  tag_queued: "podcast:queued"
  tag_published: "podcast:published"

cleaner:
  cleaned_tag: "podcast:cleaned"        # tag applied after a successful clean
  raw_backup_tag: "podcast:raw-backup"  # tag applied to raw-body backup notes

# cleaner (LLM — optional):
#   endpoint: "http://localhost:8080"   # llama-server default port; set to enable
#   model: ""                           # leave empty for llama-server; required for Ollama
#   timeout_secs: 60
#   max_input_chars: 120000             # 0 or omit to use the built-in default

fetcher:
  enabled: true                       # fetch HTML from note source URL for cleaning rules
  timeout_secs: 30                    # HTTP fetch timeout; 0 = use built-in default (30s)
  user_agent: ""                      # "" = "podcast-creator/1.0"
`

// scaffoldGlobalOutputDir returns the absolute output path to embed in a global
// config scaffold. Computing it from os.UserHomeDir() at scaffold time ensures
// the generated file contains a real absolute path that filesystem operations
// can use directly — a bare ~ is never expanded by Go or the OS.
func scaffoldGlobalOutputDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir for output.dir: %w", err)
	}
	return filepath.Join(home, "podcast-audio"), nil
}

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage podcast-creator configuration",
}

var configInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Scaffold a config.yaml file in the current directory",
	Long: `Create a config.yaml file with sensible defaults.

By default the file is created in the current directory, making the config
local to whichever podcast output repository you are working in. Run this
command from inside your podcast audio repository.

Use --global to write to ~/.podcast/config.yaml instead (useful as a fallback
for settings shared across multiple podcasts).

Use --interactive to be prompted for the most-used settings (podcast
metadata, pocket-tts server URL, output directory, publish branch). Advanced
fields such as joplin.* are written with their defaults and can be edited
in the generated file afterwards.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		global, _ := cmd.Flags().GetBool("global")
		interactive, _ := cmd.Flags().GetBool("interactive")
		force, _ := cmd.Flags().GetBool("force")
		dest, err := configInitDest(global)
		if err != nil {
			return err
		}
		return runConfigInitTo(os.Stdin, dest, global, interactive, force)
	},
}

var configDoctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Validate the loaded configuration and report problems",
	Long: `Check that all required configuration values are present and that the
output directory exists. Exits with a non-zero status if any critical
issue is found so it can be used in scripts.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runConfigDoctor(cmd.OutOrStdout())
	},
}

func init() {
	configInitCmd.Flags().Bool("global", false, "Write to ~/.podcast/config.yaml instead of ./config.yaml")
	configInitCmd.Flags().BoolP("interactive", "i", false, "Prompt for common config values; advanced fields use defaults")
	configInitCmd.Flags().Bool("force", false, "Overwrite an existing config file")
	configCmd.AddCommand(configInitCmd)
	configCmd.AddCommand(configDoctorCmd)
	rootCmd.AddCommand(configCmd)
}

// runConfigDoctor writes a human-readable summary of the resolved config and
// returns an error if any required value is missing or invalid.
func runConfigDoctor(out io.Writer) error {
	var errs []string

	addErr := func(msg string) { errs = append(errs, msg) }

	// Config file
	if cf := viper.ConfigFileUsed(); cf != "" {
		fmt.Fprintf(out, "Config file: %s\n", cf) //nolint:errcheck
	} else {
		fmt.Fprintln(out, "Config file: (none loaded — using defaults and env vars)") //nolint:errcheck
	}
	fmt.Fprintln(out) //nolint:errcheck

	// Joplin section
	fmt.Fprintln(out, "Joplin:") //nolint:errcheck
	joplinURL := viper.GetString("joplin.api_url")
	if err := validateHTTPURL(joplinURL); err != nil {
		fmt.Fprintf(out, "  api_url:      %s  [ERROR]\n", joplinURL) //nolint:errcheck
		addErr("joplin.api_url " + err.Error())
	} else {
		fmt.Fprintf(out, "  api_url:      %s  [OK]\n", joplinURL) //nolint:errcheck
	}
	if tq := viper.GetString("joplin.tag_queued"); tq != "" {
		fmt.Fprintf(out, "  tag_queued:   %s  [OK]\n", tq) //nolint:errcheck
	} else {
		fmt.Fprintln(out, "  tag_queued:   (not set)  [ERROR]") //nolint:errcheck
		addErr("joplin.tag_queued is not set")
	}
	if tp := viper.GetString("joplin.tag_published"); tp != "" {
		fmt.Fprintf(out, "  tag_published:%s  [OK]\n", tp) //nolint:errcheck
	} else {
		fmt.Fprintln(out, "  tag_published:(not set)  [ERROR]") //nolint:errcheck
		addErr("joplin.tag_published is not set")
	}
	if token := viper.GetString("joplin.api_token"); token != "" {
		fmt.Fprintf(out, "  api_token:    set ([redacted], %d chars)\n", len(token)) //nolint:errcheck
	} else {
		fmt.Fprintln(out, "  api_token:    not set  [ERROR]") //nolint:errcheck
		addErr("joplin.api_token is not set — export JOPLIN_API_TOKEN=<token> in your shell and run: source ~/.zshrc (or ~/.bash_profile)")
	}

	// TTS section
	fmt.Fprintln(out)         //nolint:errcheck
	fmt.Fprintln(out, "TTS:") //nolint:errcheck
	ttsURL := viper.GetString("tts.url")
	if err := validateTTSBaseURL(ttsURL); err != nil {
		fmt.Fprintf(out, "  url: %s  [ERROR]\n", ttsURL) //nolint:errcheck
		msg := "tts.url " + err.Error()
		if viper.GetString("tts.voice") != "" || viper.GetInt("tts.rate") != 0 {
			msg += " — legacy tts.voice/tts.rate config detected; replace with tts.url: http://localhost:8000"
		}
		addErr(msg)
	} else {
		fmt.Fprintf(out, "  url: %s  [OK]\n", ttsURL) //nolint:errcheck
	}

	// Output section
	fmt.Fprintln(out)            //nolint:errcheck
	fmt.Fprintln(out, "Output:") //nolint:errcheck
	dir := viper.GetString("output.dir")
	if dir == "" {
		fmt.Fprintln(out, "  dir: (not set)  [ERROR]") //nolint:errcheck
		addErr("output.dir is not set")
	} else if fi, err := os.Stat(dir); err == nil && !fi.IsDir() {
		fmt.Fprintf(out, "  dir: %s  [ERROR: not a directory]\n", dir) //nolint:errcheck
		addErr(fmt.Sprintf("output.dir %q exists but is not a directory", dir))
	} else if err == nil {
		if _, gitErr := os.Stat(filepath.Join(dir, ".git")); gitErr != nil {
			fmt.Fprintf(out, "  dir: %s  [ERROR: not a git repository]\n", dir) //nolint:errcheck
			addErr(fmt.Sprintf("output.dir %q exists but contains no .git — publish requires a git repository root", dir))
		} else {
			fmt.Fprintf(out, "  dir: %s  [OK]\n", dir) //nolint:errcheck
		}
	} else {
		fmt.Fprintf(out, "  dir: %s  [ERROR: not found]\n", dir) //nolint:errcheck
		addErr(fmt.Sprintf("output.dir %q does not exist — initialise a git repository there first (git init && git remote add origin <url>)", dir))
	}

	// Cleaner section (only when endpoint is configured)
	if endpoint := viper.GetString("cleaner.endpoint"); endpoint != "" {
		fmt.Fprintln(out)             //nolint:errcheck
		fmt.Fprintln(out, "Cleaner:") //nolint:errcheck
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get(endpoint + "/health") //nolint:noctx
		if err != nil {
			fmt.Fprintf(out, "  endpoint: %s  [WARNING: unreachable — %v]\n", endpoint, err) //nolint:errcheck
		} else {
			_ = resp.Body.Close()
			fmt.Fprintf(out, "  endpoint: %s  [OK]\n", endpoint) //nolint:errcheck
		}
		if viper.GetString("cleaner.model") == "" {
			fmt.Fprintln(out, "  model:    (not set) — required for Ollama; leave empty for llama-server") //nolint:errcheck
		}
	}

	// Summary
	if len(errs) > 0 {
		fmt.Fprintln(out) //nolint:errcheck
		for _, e := range errs {
			fmt.Fprintf(out, "ERROR: %s\n", e) //nolint:errcheck
		}
		return fmt.Errorf("%d issue(s) found", len(errs))
	}
	return nil
}

// validateHTTPURL returns an error if rawURL is empty or not a valid http/https URL.
func validateHTTPURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("is not set")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not a valid http/https URL", rawURL)
	}
	return nil
}

// validateTTSBaseURL extends validateHTTPURL with a check that the URL has no
// path, query string, or fragment. PocketProvider always appends /tts itself,
// so a URL like http://localhost:8000/tts would become /tts/tts at runtime.
func validateTTSBaseURL(rawURL string) error {
	if err := validateHTTPURL(rawURL); err != nil {
		return err
	}
	u, _ := url.Parse(rawURL)
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("%q must not include a path — set tts.url to the server root, e.g. http://localhost:8000", rawURL)
	}
	if u.RawQuery != "" {
		return fmt.Errorf("%q must not include a query string", rawURL)
	}
	if u.Fragment != "" {
		return fmt.Errorf("%q must not include a fragment", rawURL)
	}
	return nil
}

func runConfigInitTo(stdin *os.File, dest string, global, interactive, force bool) error {
	if !force && !interactive {
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite, or -i to update interactively)", dest)
		}
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	var content string
	if interactive {
		// Load existing config as defaults so the user can update individual
		// fields without losing values that are not prompted for.
		var existing *podcastConfig
		if data, err := os.ReadFile(dest); err == nil {
			var cfg podcastConfig
			if yaml.Unmarshal(data, &cfg) == nil {
				existing = &cfg
			}
		}
		var err error
		content, err = buildConfigInteractive(stdin, global, existing)
		if err != nil {
			return err
		}
	} else {
		content = configTemplate
		if global {
			outputDir, err := scaffoldGlobalOutputDir()
			if err != nil {
				return err
			}
			// Marshal through the YAML encoder so a path that contains
			// YAML-significant characters (e.g. ': ' or ' #') is quoted
			// correctly rather than being injected as a raw string.
			dirYAML, err := yaml.Marshal(outputDir)
			if err != nil {
				return fmt.Errorf("marshal output.dir: %w", err)
			}
			content = strings.Replace(content, "\n  dir: .",
				"\n  dir: "+strings.TrimSuffix(string(dirYAML), "\n"), 1)
		}
	}

	if err := os.WriteFile(dest, []byte(content), 0644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	fmt.Printf("Config written to %s\n", dest)
	fmt.Println("Edit it to fill in your details, then set JOPLIN_API_TOKEN in your shell.")
	return nil
}

func configInitDest(global bool) (string, error) {
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("get home dir: %w", err)
		}
		return filepath.Join(home, ".podcast", "config.yaml"), nil
	}
	return "config.yaml", nil
}

// podcastConfig is the typed representation of config.yaml used when building
// the file interactively. Each prompt writes to an isolated struct field, so
// no answer can accidentally overwrite another field's value.
type podcastConfig struct {
	Podcast podcastFields  `yaml:"podcast"`
	TTS     ttsFields      `yaml:"tts"`
	Output  outputFields   `yaml:"output"`
	Publish publishFields  `yaml:"publish"`
	Joplin  joplinFields   `yaml:"joplin"`
	Cleaner *cleanerFields `yaml:"cleaner,omitempty"`
	Fetcher *fetcherFields `yaml:"fetcher,omitempty"`
}

type fetcherFields struct {
	Enabled     bool   `yaml:"enabled"`
	TimeoutSecs int    `yaml:"timeout_secs,omitempty"`
	UserAgent   string `yaml:"user_agent,omitempty"`
}

type cleanerFields struct {
	Endpoint      string `yaml:"endpoint,omitempty"`
	Model         string `yaml:"model,omitempty"`
	TimeoutSecs   int    `yaml:"timeout_secs,omitempty"`
	MaxInputChars int    `yaml:"max_input_chars,omitempty"`
	CleanedTag    string `yaml:"cleaned_tag,omitempty"`
	RawBackupTag  string `yaml:"raw_backup_tag,omitempty"`
}

type podcastFields struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Author      string `yaml:"author"`
	Email       string `yaml:"email"`
	Language    string `yaml:"language"`
	BaseURL     string `yaml:"base_url"`
	ImageURL    string `yaml:"image_url"`
}

type ttsFields struct {
	Provider string `yaml:"provider"`
	URL      string `yaml:"url"`
}

type outputFields struct {
	Dir string `yaml:"dir"`
}

type publishFields struct {
	Branch string `yaml:"branch"`
}

type joplinFields struct {
	APIURL       string `yaml:"api_url"`
	APIToken     string `yaml:"api_token"`
	TagQueued    string `yaml:"tag_queued"`
	TagPublished string `yaml:"tag_published"`
}

// configPrompt describes one user-facing field in interactive mode.
type configPrompt struct {
	label    string
	get      func(*podcastConfig) string
	set      func(*podcastConfig, string)
	validate func(string) error // nil means any non-empty string is accepted
}

// configPrompts lists the common fields prompted during `podcast config init --interactive`.
// Advanced settings (tts.provider, joplin.*) are not prompted and keep their defaults.
var configPrompts = []configPrompt{
	{
		label: "Podcast title",
		get:   func(c *podcastConfig) string { return c.Podcast.Title },
		set:   func(c *podcastConfig, v string) { c.Podcast.Title = v },
	},
	{
		label: "Podcast description",
		get:   func(c *podcastConfig) string { return c.Podcast.Description },
		set:   func(c *podcastConfig, v string) { c.Podcast.Description = v },
	},
	{
		label: "Author name",
		get:   func(c *podcastConfig) string { return c.Podcast.Author },
		set:   func(c *podcastConfig, v string) { c.Podcast.Author = v },
	},
	{
		label: "Author email",
		get:   func(c *podcastConfig) string { return c.Podcast.Email },
		set:   func(c *podcastConfig, v string) { c.Podcast.Email = v },
	},
	{
		label: "Language code (e.g. en, de, fr)",
		get:   func(c *podcastConfig) string { return c.Podcast.Language },
		set:   func(c *podcastConfig, v string) { c.Podcast.Language = v },
	},
	{
		label: "Base URL",
		get:   func(c *podcastConfig) string { return c.Podcast.BaseURL },
		set:   func(c *podcastConfig, v string) { c.Podcast.BaseURL = v },
	},
	{
		label: "Image URL",
		get:   func(c *podcastConfig) string { return c.Podcast.ImageURL },
		set:   func(c *podcastConfig, v string) { c.Podcast.ImageURL = v },
	},
	{
		label: "Pocket TTS server URL",
		get:   func(c *podcastConfig) string { return c.TTS.URL },
		set:   func(c *podcastConfig, v string) { c.TTS.URL = v },
		validate: func(v string) error {
			return validateTTSBaseURL(v)
		},
	},
	{
		label: "Output directory (path to your GitHub Pages repo)",
		get:   func(c *podcastConfig) string { return c.Output.Dir },
		set:   func(c *podcastConfig, v string) { c.Output.Dir = v },
	},
	{
		label: "Publish branch",
		get:   func(c *podcastConfig) string { return c.Publish.Branch },
		set:   func(c *podcastConfig, v string) { c.Publish.Branch = v },
	},
}

func defaultPodcastConfig(global bool) (podcastConfig, error) {
	outputDir := "."
	if global {
		var err error
		outputDir, err = scaffoldGlobalOutputDir()
		if err != nil {
			return podcastConfig{}, err
		}
	}
	return podcastConfig{
		Podcast: podcastFields{
			Title:       "My Reading List",
			Description: "Articles I found interesting",
			Author:      "Your Name",
			Email:       "you@example.com",
			Language:    "en",
			BaseURL:     "https://yourname.github.io/your-podcast",
			ImageURL:    "https://yourname.github.io/your-podcast/artwork.png",
		},
		TTS:     ttsFields{Provider: "pocket-tts", URL: "http://localhost:8000"},
		Output:  outputFields{Dir: outputDir},
		Publish: publishFields{Branch: "main"},
		Joplin: joplinFields{
			APIURL:       "http://localhost:41184",
			APIToken:     "",
			TagQueued:    "podcast:queued",
			TagPublished: "podcast:published",
		},
		Cleaner: &cleanerFields{
			CleanedTag:   "podcast:cleaned",
			RawBackupTag: "podcast:raw-backup",
		},
	}, nil
}

// buildConfigInteractive prompts for each field and marshals the result to YAML.
// Using a typed struct means each answer writes to a dedicated field — no answer
// can collide with a later field's default value. When existing is non-nil its
// values are used as prompt defaults, allowing in-place config updates.
func buildConfigInteractive(stdin *os.File, global bool, existing *podcastConfig) (string, error) {
	var cfg podcastConfig
	if existing != nil {
		cfg = *existing
	} else {
		var err error
		cfg, err = defaultPodcastConfig(global)
		if err != nil {
			return "", err
		}
	}
	scanner := bufio.NewScanner(stdin)
	interrupted := false
outer:
	for _, p := range configPrompts {
		for {
			fmt.Printf("%s [%s]: ", p.label, p.get(&cfg))
			if !scanner.Scan() {
				interrupted = true
				break outer
			}
			v := strings.TrimSpace(scanner.Text())
			if v == "" {
				break // keep default (existing or built-in)
			}
			if p.validate != nil {
				if err := p.validate(v); err != nil {
					fmt.Fprintf(os.Stderr, "  %v — enter a new value or press Enter to keep the default\n", err)
					continue
				}
			}
			p.set(&cfg, v)
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	if interrupted {
		return "", fmt.Errorf("interactive init cancelled before all prompts were answered")
	}
	// Cleaner prompts are optional; EOF here means "skip" rather than an error.
	cfg.Cleaner = promptCleanerConfig(scanner, cfg.Cleaner)
	// Fetcher prompts are optional; EOF means "keep existing / skip".
	cfg.Fetcher = promptFetcherConfig(scanner, cfg.Fetcher)
	return marshalConfig(cfg)
}

// promptCleanerConfig asks for the optional LLM cleaner endpoint and model.
// existing is shown as the default when non-nil. EOF during these prompts is
// treated as "keep existing / skip" so that callers who pipe in exactly enough
// input for the required prompts do not see an error.
func promptCleanerConfig(scanner *bufio.Scanner, existing *cleanerFields) *cleanerFields {
	defaultEndpoint := ""
	if existing != nil {
		defaultEndpoint = existing.Endpoint
	}
	fmt.Printf("LLM cleaner endpoint [%s]: ", defaultEndpoint)
	if !scanner.Scan() {
		return existing // EOF → keep existing
	}
	endpoint := strings.TrimSpace(scanner.Text())
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	if endpoint == "" {
		// No LLM endpoint — keep tag fields so they appear in the output.
		if existing != nil && (existing.CleanedTag != "" || existing.RawBackupTag != "") {
			return &cleanerFields{CleanedTag: existing.CleanedTag, RawBackupTag: existing.RawBackupTag}
		}
		return nil
	}
	for {
		if err := validateHTTPURL(endpoint); err == nil {
			break
		} else {
			fmt.Fprintf(os.Stderr, "  %v — enter a valid URL or press Enter to keep/skip\n", err)
		}
		fmt.Printf("LLM cleaner endpoint: ")
		if !scanner.Scan() {
			return existing
		}
		endpoint = strings.TrimSpace(scanner.Text())
		if endpoint == "" {
			endpoint = defaultEndpoint
		}
		if endpoint == "" {
			// No endpoint after retry — same tag-preserving logic as first empty check.
			if existing != nil && (existing.CleanedTag != "" || existing.RawBackupTag != "") {
				return &cleanerFields{CleanedTag: existing.CleanedTag, RawBackupTag: existing.RawBackupTag}
			}
			return nil
		}
	}
	defaultModel := ""
	if existing != nil {
		defaultModel = existing.Model
	}
	fmt.Printf("LLM cleaner model [%s] (leave empty for llama-server, required for Ollama): ", defaultModel)
	model := defaultModel
	if scanner.Scan() {
		if v := strings.TrimSpace(scanner.Text()); v != "" {
			model = v
		}
	}
	f := &cleanerFields{Endpoint: endpoint, Model: model}
	if existing != nil {
		f.TimeoutSecs = existing.TimeoutSecs
		f.MaxInputChars = existing.MaxInputChars
		f.CleanedTag = existing.CleanedTag
		f.RawBackupTag = existing.RawBackupTag
	}
	return f
}

// promptFetcherConfig asks whether to enable source-URL fetching.
// existing is shown as the default when non-nil. EOF is treated as "keep
// existing / skip" so callers that pipe only enough input for earlier prompts
// do not see an error.
func promptFetcherConfig(scanner *bufio.Scanner, existing *fetcherFields) *fetcherFields {
	// Default to enabled when no existing config: aligns with the runtime default
	// (viper SetDefault + config template both use true) so pressing Enter on a
	// fresh config gives the same result as the non-interactive path.
	defaultVal := "y"
	if existing != nil && !existing.Enabled {
		defaultVal = "N"
	}
	hint := "y/N"
	if strings.ToLower(defaultVal) == "y" {
		hint = "Y/n"
	}
	fmt.Printf("Enable source URL fetching? (%s) [%s]: ", hint, defaultVal)
	if !scanner.Scan() {
		return existing // EOF → keep existing
	}
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	if answer == "" {
		answer = strings.ToLower(defaultVal)
	}
	if answer == "y" {
		f := &fetcherFields{Enabled: true}
		if existing != nil {
			f.TimeoutSecs = existing.TimeoutSecs
			f.UserAgent = existing.UserAgent
		}
		return f
	}
	// Disabled: preserve existing non-enabled fields so a no-op refresh does
	// not silently drop timeout_secs / user_agent the user may want to keep.
	f := &fetcherFields{Enabled: false}
	if existing != nil {
		f.TimeoutSecs = existing.TimeoutSecs
		f.UserAgent = existing.UserAgent
	}
	return f
}

func marshalConfig(cfg podcastConfig) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return "", fmt.Errorf("marshal config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("marshal config: %w", err)
	}
	return buf.String(), nil
}
