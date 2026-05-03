package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
	"github.com/user/podcast-creator/internal/git"
)

// allRunner bundles the four steps executed by "podcast all".
// generateAssets synthesises MP3s/metas and returns the IDs of processed notes
// and the paths of every file it created. tag is called only after feed and
// publish both succeed; on feed/publish failure the created files are rolled
// back so the batch can be retried without hitting stale-file conflicts.
type allRunner struct {
	generateAssets func() ([]string, []string, error)
	feed           func() error
	publish        func() error
	tag            func(ids []string) error
}

var allCmd = &cobra.Command{
	Use:   "all",
	Short: "Run generate, feed, and publish in sequence",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()

		provider, err := newTTSProvider()
		if err != nil {
			return err
		}
		verbose, _ := cmd.Flags().GetBool("verbose")
		if verbose {
			provider.Log = cmd.ErrOrStderr()
		}
		client, err := newJoplinClient()
		if err != nil {
			return err
		}
		feedCfg := feed.Config{
			Title:       viper.GetString("podcast.title"),
			Description: viper.GetString("podcast.description"),
			Author:      viper.GetString("podcast.author"),
			Email:       viper.GetString("podcast.email"),
			Language:    viper.GetString("podcast.language"),
			BaseURL:     viper.GetString("podcast.base_url"),
			ImageURL:    viper.GetString("podcast.image_url"),
		}
		outputDir := viper.GetString("output.dir")
		tagPublished := viper.GetString("joplin.tag_published")

		return runAll(allRunner{
			generateAssets: func() ([]string, []string, error) {
				return runGenerateAssets(ctx, client, provider, outputDir)
			},
			feed: func() error {
				return runFeed(outputDir, feedCfg)
			},
			publish: func() error {
				return runPublish(ctx, outputDir, git.DefaultRun)
			},
			tag: func(ids []string) error {
				for _, id := range ids {
					if err := client.AddTag(ctx, id, tagPublished); err != nil {
						return fmt.Errorf("add tag %s: %w", id, err)
					}
				}
				return nil
			},
		})
	},
}

func init() {
	allCmd.Flags().BoolP("verbose", "v", false, "Print TTS request/response details to stderr")
	rootCmd.AddCommand(allCmd)
}

// runAll executes the pipeline: generate assets → build feed → publish → tag.
// Tagging is the last step so that Joplin notes are only marked published once
// the site is live.
//
// Feed and publish failures roll back generated files so the batch can be
// retried cleanly — no note has been tagged yet at those points, so removal is
// safe. Tag failures do NOT roll back: some notes may already be marked
// published in Joplin and will no longer appear in ListQueuedNotes, so deleting
// their files would lose those episodes permanently.
func runAll(r allRunner) error {
	ids, createdFiles, err := r.generateAssets()
	if err != nil {
		return err
	}

	rollback := func() {
		for _, f := range createdFiles {
			_ = os.Remove(f)
		}
	}

	if err := r.feed(); err != nil {
		rollback()
		return err
	}
	if err := r.publish(); err != nil {
		rollback()
		return err
	}
	return r.tag(ids)
}
