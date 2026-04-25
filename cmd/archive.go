package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
)

// ArchiveOptions controls which episodes are removed.
type ArchiveOptions struct {
	OlderThan time.Duration
	MaxSize   int64
	Slug      string
	DryRun    bool
}

var archiveCmd = &cobra.Command{
	Use:   "archive",
	Short: "Remove old episode files from the output directory",
	RunE: func(cmd *cobra.Command, args []string) error {
		olderThan, _ := cmd.Flags().GetDuration("older-than")
		slug, _ := cmd.Flags().GetString("slug")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		return runArchive(viper.GetString("output.dir"), ArchiveOptions{
			OlderThan: olderThan,
			Slug:      slug,
			DryRun:    dryRun,
		})
	},
}

func init() {
	archiveCmd.Flags().Duration("older-than", 0, "Remove episodes older than this duration (e.g. 2160h for 90 days)")
	archiveCmd.Flags().String("slug", "", "Remove only the episode with this slug")
	archiveCmd.Flags().Bool("dry-run", false, "Print what would be removed without deleting")
	rootCmd.AddCommand(archiveCmd)
}

func runArchive(outputDir string, opts ArchiveOptions) error {
	metas, err := feed.ScanMetas(outputDir)
	if err != nil {
		return fmt.Errorf("scan metas: %w", err)
	}

	cutoff := time.Now().Add(-opts.OlderThan)

	for _, m := range metas {
		if !matches(m.Slug, m.PublishedAt, opts, cutoff) {
			continue
		}
		mp3 := filepath.Join(outputDir, m.Slug+".mp3")
		meta := filepath.Join(outputDir, m.Slug+".meta.yaml")
		if opts.DryRun {
			fmt.Printf("would remove %s\n", m.Slug)
			continue
		}
		if err := os.Remove(mp3); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", mp3, err)
		}
		if err := os.Remove(meta); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", meta, err)
		}
	}
	return nil
}

func matches(slug string, publishedAt time.Time, opts ArchiveOptions, cutoff time.Time) bool {
	if opts.Slug != "" {
		return slug == opts.Slug
	}
	if opts.OlderThan > 0 {
		return publishedAt.Before(cutoff)
	}
	return false
}
