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
// publish both succeed. Generated files are rolled back only on feed failure;
// once publish starts, git side effects (local commit) may have occurred and
// removing files would leave the repo in a corrupt state.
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
// Only a feed failure rolls back the generated files. At that point no git
// operations have occurred, so removal is safe and lets the batch be retried
// from scratch. Once publish starts, git.Publish may create a local commit
// before the push; deleting files after that would leave the repo dirty
// (committed files absent from the working tree) and make retries dangerous.
// Tag failures also preserve files for the same reason as runGenerate.
func runAll(r allRunner) error {
	ids, createdFiles, err := r.generateAssets()
	if err != nil {
		return err
	}

	if err := r.feed(); err != nil {
		// No git operations have occurred — safe to remove generated files.
		for _, f := range createdFiles {
			_ = os.Remove(f)
		}
		return err
	}

	// Do not remove files after this point: publish may have created a local
	// git commit, and tag may have already marked some notes as published.
	if err := r.publish(); err != nil {
		return err
	}
	return r.tag(ids)
}
