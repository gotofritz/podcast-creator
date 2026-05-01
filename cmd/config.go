package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

// configTemplate is the scaffold written by `podcast config init`.
// output.dir defaults to "." so that when config.yaml lives in the root of the
// GitHub Pages repo, generate/feed/publish all operate on that repo directly.
// Global configs substitute a named path (see runConfigInitTo).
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

// globalOutputDir replaces the local "." default when writing a global config,
// so the user sees a clear placeholder to fill in.
const globalOutputDir = "~/podcast-audio"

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

	tpl := configTemplate
	if global {
		tpl = strings.Replace(tpl, "\n  dir: .", "\n  dir: "+globalOutputDir, 1)
	}

	content := tpl
	if interactive {
		var err error
		content, err = buildConfigInteractive(stdin, tpl, global)
		if err != nil {
			return err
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

// configField describes one interactive prompt.
//
// match is the substring located in the template.
// prefix is prepended to user input when writing back; the displayed default is
// match with prefix stripped.  For most fields prefix is empty, meaning the
// match IS the full value (e.g. `"My Reading List"`).  For output.dir the
// match includes the YAML key ("  dir: .") so the short value "." is never
// ambiguously matched against other dots in the document.
type configField struct {
	match  string
	prefix string
	prompt string
}

// configFieldsFor returns the interactive-prompt descriptors for a local or
// global scaffold. The output.dir match/default differs between the two.
func configFieldsFor(global bool) []configField {
	outputDirMatch := "  dir: ."
	outputDirPrefix := "  dir: "
	if global {
		outputDirMatch = "  dir: " + globalOutputDir
	}
	return []configField{
		{`"My Reading List"`, "", "Podcast title"},
		{`"Articles I found interesting"`, "", "Podcast description"},
		{`"Your Name"`, "", "Author name"},
		{`"you@example.com"`, "", "Author email"},
		{`"en"`, "", "Language code (e.g. en, de, fr)"},
		{`"https://yourname.github.io/your-podcast"`, "", "Base URL"},
		{`"https://yourname.github.io/your-podcast/artwork.png"`, "", "Image URL"},
		{`Ava`, "", "TTS voice (run `say -v ?` for a list)"},
		{`175`, "", "TTS rate (words per minute)"},
		{outputDirMatch, outputDirPrefix, "Output directory (path to your GitHub Pages repo)"},
		{`main`, "", "Publish branch"},
	}
}

func buildConfigInteractive(stdin *os.File, template string, global bool) (string, error) {
	scanner := bufio.NewScanner(stdin)
	result := template
	for _, f := range configFieldsFor(global) {
		shown := strings.TrimPrefix(f.match, f.prefix)
		fmt.Printf("%s [%s]: ", f.prompt, shown)
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}
		result = strings.Replace(result, f.match, f.prefix+input, 1)
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	return result, nil
}
