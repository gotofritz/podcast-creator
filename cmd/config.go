package cmd

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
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
  provider: say       # future: elevenlabs, azure
  voice: Ava          # run ` + "`say -v ?`" + ` to list available voices
  rate: 175           # words per minute

output:
  dir: .

publish:
  branch: main

joplin:
  api_url: "http://localhost:41184"
  api_token: ""       # set via JOPLIN_API_TOKEN env var instead of hardcoding
  tag_queued: "podcast:queued"
  tag_published: "podcast:published"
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

Use --interactive to be prompted for each value.`,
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

func init() {
	configInitCmd.Flags().Bool("global", false, "Write to ~/.podcast/config.yaml instead of ./config.yaml")
	configInitCmd.Flags().BoolP("interactive", "i", false, "Prompt for each config value")
	configInitCmd.Flags().Bool("force", false, "Overwrite an existing config file")
	configCmd.AddCommand(configInitCmd)
	rootCmd.AddCommand(configCmd)
}

func runConfigInitTo(stdin *os.File, dest string, global, interactive, force bool) error {
	if !force {
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", dest)
		}
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	var content string
	if interactive {
		var err error
		content, err = buildConfigInteractive(stdin, global)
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
			content = strings.Replace(content, "\n  dir: .", "\n  dir: "+outputDir, 1)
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
	Podcast podcastFields `yaml:"podcast"`
	TTS     ttsFields     `yaml:"tts"`
	Output  outputFields  `yaml:"output"`
	Publish publishFields `yaml:"publish"`
	Joplin  joplinFields  `yaml:"joplin"`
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
	Voice    string `yaml:"voice"`
	Rate     int    `yaml:"rate"`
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
	label string
	get   func(*podcastConfig) string
	set   func(*podcastConfig, string)
}

// configPrompts lists every field shown during `podcast config init --interactive`.
var configPrompts = []configPrompt{
	{
		"Podcast title",
		func(c *podcastConfig) string { return c.Podcast.Title },
		func(c *podcastConfig, v string) { c.Podcast.Title = v },
	},
	{
		"Podcast description",
		func(c *podcastConfig) string { return c.Podcast.Description },
		func(c *podcastConfig, v string) { c.Podcast.Description = v },
	},
	{
		"Author name",
		func(c *podcastConfig) string { return c.Podcast.Author },
		func(c *podcastConfig, v string) { c.Podcast.Author = v },
	},
	{
		"Author email",
		func(c *podcastConfig) string { return c.Podcast.Email },
		func(c *podcastConfig, v string) { c.Podcast.Email = v },
	},
	{
		"Language code (e.g. en, de, fr)",
		func(c *podcastConfig) string { return c.Podcast.Language },
		func(c *podcastConfig, v string) { c.Podcast.Language = v },
	},
	{
		"Base URL",
		func(c *podcastConfig) string { return c.Podcast.BaseURL },
		func(c *podcastConfig, v string) { c.Podcast.BaseURL = v },
	},
	{
		"Image URL",
		func(c *podcastConfig) string { return c.Podcast.ImageURL },
		func(c *podcastConfig, v string) { c.Podcast.ImageURL = v },
	},
	{
		"TTS voice (run `say -v ?` for a list)",
		func(c *podcastConfig) string { return c.TTS.Voice },
		func(c *podcastConfig, v string) { c.TTS.Voice = v },
	},
	{
		"TTS rate (words per minute)",
		func(c *podcastConfig) string { return strconv.Itoa(c.TTS.Rate) },
		func(c *podcastConfig, v string) {
			if n, err := strconv.Atoi(v); err == nil {
				c.TTS.Rate = n
			}
		},
	},
	{
		"Output directory (path to your GitHub Pages repo)",
		func(c *podcastConfig) string { return c.Output.Dir },
		func(c *podcastConfig, v string) { c.Output.Dir = v },
	},
	{
		"Publish branch",
		func(c *podcastConfig) string { return c.Publish.Branch },
		func(c *podcastConfig, v string) { c.Publish.Branch = v },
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
		TTS: ttsFields{Provider: "say", Voice: "Ava", Rate: 175},
		Output:  outputFields{Dir: outputDir},
		Publish: publishFields{Branch: "main"},
		Joplin: joplinFields{
			APIURL:       "http://localhost:41184",
			APIToken:     "",
			TagQueued:    "podcast:queued",
			TagPublished: "podcast:published",
		},
	}, nil
}

// buildConfigInteractive prompts for each field and marshals the result to YAML.
// Using a typed struct means each answer writes to a dedicated field — no answer
// can collide with a later field's default value.
func buildConfigInteractive(stdin *os.File, global bool) (string, error) {
	cfg, err := defaultPodcastConfig(global)
	if err != nil {
		return "", err
	}
	scanner := bufio.NewScanner(stdin)
	for _, p := range configPrompts {
		fmt.Printf("%s [%s]: ", p.label, p.get(&cfg))
		if !scanner.Scan() {
			break
		}
		if v := strings.TrimSpace(scanner.Text()); v != "" {
			p.set(&cfg, v)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	return marshalConfig(cfg)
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
