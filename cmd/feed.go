package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
)

var feedCmd = &cobra.Command{
	Use:   "feed",
	Short: "Build the RSS feed from generated episodes",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := feed.Config{
			Title:       viper.GetString("podcast.title"),
			Description: viper.GetString("podcast.description"),
			Author:      viper.GetString("podcast.author"),
			Email:       viper.GetString("podcast.email"),
			Language:    viper.GetString("podcast.language"),
			BaseURL:     viper.GetString("podcast.base_url"),
			ImageURL:    viper.GetString("podcast.image_url"),
		}
		return runFeed(viper.GetString("output.dir"), cfg)
	},
}

func init() {
	rootCmd.AddCommand(feedCmd)
}

func runFeed(outputDir string, cfg feed.Config) error {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")

	metas, err := feed.ScanMetas(outputDir)
	if err != nil {
		return fmt.Errorf("scan metas: %w", err)
	}

	xml, err := feed.Build(cfg, metas)
	if err != nil {
		return fmt.Errorf("build feed: %w", err)
	}

	// Write to a temp file in the same directory so the final rename is
	// atomic (same filesystem) and the existing feed.xml is never partially
	// overwritten if the write fails.
	tmp, err := os.CreateTemp(outputDir, ".feed-*.xml")
	if err != nil {
		return fmt.Errorf("create temp feed: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() // no-op after a successful rename

	if _, err := tmp.Write([]byte(xml)); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp feed: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp feed: %w", err)
	}

	if err := os.Chmod(tmpPath, 0644); err != nil {
		return fmt.Errorf("chmod temp feed: %w", err)
	}
	dest := filepath.Join(outputDir, "feed.xml")
	if err := os.Rename(tmpPath, dest); err != nil {
		return fmt.Errorf("rename feed.xml: %w", err)
	}
	return nil
}
