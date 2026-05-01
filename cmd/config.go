package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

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
  dir: ./output

publish:
  branch: main

joplin:
  api_url: "http://localhost:41184"
  api_token: ""       # set via JOPLIN_API_TOKEN env var instead of hardcoding
  tag_queued: "podcast:queued"
  tag_published: "podcast:published"
`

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
		return runConfigInitTo(os.Stdin, dest, interactive, force)
	},
}

func init() {
	configInitCmd.Flags().Bool("global", false, "Write to ~/.podcast/config.yaml instead of ./config.yaml")
	configInitCmd.Flags().BoolP("interactive", "i", false, "Prompt for each config value")
	configInitCmd.Flags().Bool("force", false, "Overwrite an existing config file")
	configCmd.AddCommand(configInitCmd)
	rootCmd.AddCommand(configCmd)
}

func runConfigInitTo(stdin *os.File, dest string, interactive, force bool) error {
	if !force {
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", dest)
		}
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	content := configTemplate
	if interactive {
		var err error
		content, err = buildConfigInteractive(stdin, content)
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

// configFields describes each interactive prompt in document order.
var configFields = []struct {
	placeholder string // value to replace in configTemplate
	prompt      string
}{
	{`"My Reading List"`, "Podcast title"},
	{`"Articles I found interesting"`, "Podcast description"},
	{`"Your Name"`, "Author name"},
	{`"you@example.com"`, "Author email"},
	{`"en"`, "Language code (e.g. en, de, fr)"},
	{`"https://yourname.github.io/your-podcast"`, "Base URL"},
	{`"https://yourname.github.io/your-podcast/artwork.png"`, "Image URL"},
	{`Ava`, "TTS voice (run `say -v ?` for a list)"},
	{`175`, "TTS rate (words per minute)"},
	{`./output`, "Output directory (path to your GitHub Pages repo)"},
	{`main`, "Publish branch"},
}

func buildConfigInteractive(stdin *os.File, template string) (string, error) {
	scanner := bufio.NewScanner(stdin)
	result := template
	for _, f := range configFields {
		fmt.Printf("%s [%s]: ", f.prompt, f.placeholder)
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}
		result = strings.Replace(result, f.placeholder, input, 1)
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	return result, nil
}
