package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
	"github.com/user/podcast-creator/internal/git"
	"github.com/user/podcast-creator/internal/joplin"
	"github.com/user/podcast-creator/internal/tts"
)

// allRunner bundles the four steps executed by "podcast all".
// generateAssets synthesises MP3s/metas and returns the IDs of processed notes.
// tag is called only after feed and publish both succeed, so Joplin notes are
// never marked published when the downstream pipeline has not yet landed.
type allRunner struct {
	generateAssets func() ([]string, error)
	feed           func() error
	publish        func() error
	tag            func(ids []string) error
}

var allCmd = &cobra.Command{
	Use:   "all",
	Short: "Run generate, feed, and publish in sequence",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()

		client := joplin.NewHTTPClient(
			viper.GetString("joplin.api_url"),
			viper.GetString("joplin.api_token"),
			viper.GetString("joplin.tag_queued"),
			viper.GetString("joplin.tag_published"),
		)
		provider := &tts.SayProvider{
			Voice: viper.GetString("tts.voice"),
			Rate:  viper.GetInt("tts.rate"),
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
			generateAssets: func() ([]string, error) {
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
	rootCmd.AddCommand(allCmd)
}

// runAll executes the pipeline: generate assets → build feed → publish → tag.
// Tagging is the last step so that Joplin notes are only marked published once
// the site is live; a failure in feed or publish leaves notes in the queue for
// the next run.
func runAll(r allRunner) error {
	ids, err := r.generateAssets()
	if err != nil {
		return err
	}
	if err := r.feed(); err != nil {
		return err
	}
	if err := r.publish(); err != nil {
		return err
	}
	return r.tag(ids)
}
