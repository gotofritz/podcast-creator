package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/joplin"
	"github.com/user/podcast-creator/internal/tts"
)

var cfgFile string

// newJoplinClient reads Joplin config from Viper and returns a ready-to-use client.
// Returns an error immediately when joplin.api_token is empty so callers get a
// clear diagnosis instead of a cryptic 403 from the Joplin server.
func newJoplinClient() (*joplin.HTTPClient, error) {
	token := viper.GetString("joplin.api_token")
	if token == "" {
		return nil, fmt.Errorf("joplin API token is not set — export JOPLIN_API_TOKEN=<token> in your shell profile and run: source ~/.zshrc (or ~/.bash_profile)")
	}
	c := joplin.NewHTTPClient(
		viper.GetString("joplin.api_url"),
		token,
		viper.GetString("joplin.tag_queued"),
		viper.GetString("joplin.tag_published"),
	)
	c.SetRawBackupTag(viper.GetString("cleaner.raw_backup_tag"))
	return c, nil
}

// newTTSProvider reads TTS config from Viper and returns a ready-to-use provider.
// Returns a descriptive error when tts.url is missing or invalid, including a
// migration hint when legacy tts.voice/tts.rate keys are detected.
func newTTSProvider() (*tts.PocketProvider, error) {
	rawURL := viper.GetString("tts.url")
	if rawURL == "" {
		if viper.GetString("tts.voice") != "" || viper.GetInt("tts.rate") != 0 {
			return nil, fmt.Errorf(
				"tts.url is not set — your config uses the old tts.voice/tts.rate shape\n" +
					"  Add to your config.yaml:\n" +
					"    tts:\n" +
					"      provider: pocket-tts\n" +
					"      url: http://localhost:8000\n" +
					"  then remove tts.voice and tts.rate",
			)
		}
		return nil, fmt.Errorf("tts.url is not set — add 'tts.url: http://localhost:8000' to your config.yaml")
	}
	if err := validateTTSBaseURL(rawURL); err != nil {
		return nil, fmt.Errorf("tts.url %w", err)
	}
	return &tts.PocketProvider{BaseURL: strings.TrimRight(rawURL, "/")}, nil
}

var rootCmd = &cobra.Command{
	Use:   "podcast",
	Short: "Turn Joplin articles into podcast episodes",
	Long: `podcast is a CLI tool that pulls articles from Joplin, converts them to
audio using pocket-tts + ffmpeg, builds an RSS feed, and publishes to GitHub Pages.`,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func SetVersion(v string) {
	rootCmd.Version = v
}

func init() {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: config.yaml or ~/.podcast/config.yaml)")
}

func initConfig() {
	viper.SetDefault("cleaner.timeout_secs", 60)
	viper.SetDefault("cleaner.raw_backup_tag", "podcast:raw-backup")
	viper.SetDefault("cleaner.cleaned_tag", "podcast:cleaned")
	viper.SetDefault("fetcher.enabled", true)
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
		if err := viper.ReadInConfig(); err != nil {
			fmt.Fprintf(os.Stderr, "Error reading config: %v\n", err)
			os.Exit(1)
		}
	} else {
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
		viper.AddConfigPath(".")
		viper.AddConfigPath("$HOME/.podcast")

		// base config — missing is fine (defaults or env vars may suffice)
		_ = viper.ReadInConfig()

		// Merge config.local.yaml only from the same directory as the base config.
		// Using MergeInConfig() with the existing search paths would pick up an
		// unrelated config.local.yaml from the cwd when the base config came from
		// ~/.podcast/, silently overriding it.
		if used := viper.ConfigFileUsed(); used != "" {
			viper.SetConfigFile(filepath.Join(filepath.Dir(used), "config.local.yaml"))
			_ = viper.MergeInConfig()
		}
	}

	normalizeOutputDir()
	normalizeCleanerRulesDir()
}

// normalizeOutputDir expands ~ and resolves a relative output.dir against the
// directory of the config file that was loaded.  This ensures "output.dir: ."
// always means the repo root where config.yaml lives, regardless of the
// caller's working directory.
//
// Exception: when output.dir is supplied via an environment variable the
// caller controls where it points, so a relative value is left as-is (it will
// resolve against the caller's CWD at runtime, as the user intended).
func normalizeOutputDir() {
	dir := viper.GetString("output.dir")
	if dir == "" {
		return
	}
	// Only rebase against the config file's directory when the value actually
	// came from the config file.  An env-var override is relative to the
	// caller's CWD, not to where config.yaml lives.
	configFile := viper.ConfigFileUsed()
	if isEnvOverride("output.dir") {
		configFile = ""
	}
	viper.Set("output.dir", expandAndResolveDir(dir, configFile))
}

// normalizeCleanerRulesDir expands ~ and resolves a relative cleaner.rules_dir
// against the config file's directory. Env-var overrides are left as-is so they
// resolve against the caller's CWD, matching the behaviour of output.dir.
func normalizeCleanerRulesDir() {
	dir := viper.GetString("cleaner.rules_dir")
	if dir == "" {
		return
	}
	configFile := viper.ConfigFileUsed()
	if isEnvOverride("cleaner.rules_dir") {
		configFile = ""
	}
	viper.Set("cleaner.rules_dir", expandAndResolveDir(dir, configFile))
}

// isEnvOverride reports whether key is currently set via a non-empty
// environment variable.  It mirrors the AutomaticEnv wiring in initConfig:
// dots become underscores and the result is upper-cased
// (e.g. "output.dir" → "OUTPUT_DIR").
//
// Empty values are intentionally excluded: Viper falls back to the config-file
// value when an env var is set but empty, so an empty OUTPUT_DIR must not be
// treated as an active override.
func isEnvOverride(key string) bool {
	envKey := strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
	val, ok := os.LookupEnv(envKey)
	return ok && val != ""
}

// expandAndResolveDir expands a leading ~ to the user home directory and
// resolves a relative dir against the directory that contains configFile.
// If configFile is empty and dir is still relative after ~ expansion, dir is
// returned unchanged — it will resolve against the caller's CWD at runtime,
// which is the only sensible behaviour when no config file was loaded.
func expandAndResolveDir(dir, configFile string) string {
	switch {
	case dir == "~":
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	case strings.HasPrefix(dir, "~/"):
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, dir[2:])
		}
	}

	if !filepath.IsAbs(dir) && configFile != "" {
		return filepath.Join(filepath.Dir(configFile), dir)
	}
	return dir
}
