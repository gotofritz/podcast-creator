package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var cfgFile string

var rootCmd = &cobra.Command{
	Use:   "podcast",
	Short: "Turn Joplin articles into podcast episodes",
	Long: `podcast is a CLI tool that pulls articles from Joplin, converts them to
audio using macOS say + ffmpeg, builds an RSS feed, and publishes to GitHub Pages.`,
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
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
		if err := viper.ReadInConfig(); err != nil {
			fmt.Fprintf(os.Stderr, "Error reading config: %v\n", err)
			os.Exit(1)
		}
		return
	}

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
