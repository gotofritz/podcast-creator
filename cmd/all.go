package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
	"github.com/user/podcast-creator/internal/git"
)

// allRunner bundles the four steps executed by "podcast all".
// generateAssets synthesises MP3s/metas and returns the IDs of processed notes
// and, per note, the paths of every file it created. feed returns the path of
// the feed.xml it wrote so runAll can roll it back if needed. publish returns
// commitMade=true when a local git commit was created so runAll can decide
// whether rollback is safe.
type allRunner struct {
	generateAssets func() ([]string, [][]string, error)
	feed           func() (feedPath string, err error)
	publish        func() (commitMade bool, err error)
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
			generateAssets: func() ([]string, [][]string, error) {
				return runGenerateAssets(ctx, client, provider, outputDir)
			},
			feed: func() (string, error) {
				if err := runFeed(outputDir, feedCfg); err != nil {
					return "", err
				}
				return filepath.Join(outputDir, "feed.xml"), nil
			},
			publish: func() (bool, error) {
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
// Generated files are rolled back on feed failure and on publish failures that
// occur before a local commit is created (e.g. missing .git, git-add error).
// If publish succeeds in committing but then fails on push (commitMade=true),
// files are preserved: they are already in the local history and removing them
// would leave the repo dirty. Tag failures always preserve files.
func runAll(r allRunner) error {
	ids, noteFiles, err := r.generateAssets()
	if err != nil {
		return err
	}

	removeAll := func() {
		for _, files := range noteFiles {
			for _, f := range files {
				_ = os.Remove(f)
			}
		}
	}

	feedPath, err := r.feed()
	if err != nil {
		// No git operations have occurred — safe to remove generated files.
		removeAll()
		return err
	}

	commitMade, err := r.publish()
	if err != nil {
		if !commitMade {
			// No local commit was created in this invocation — removing the
			// generated files and feed.xml is safe and lets the batch be retried
			// cleanly. feed.xml must also be removed: a stale feed that references
			// rolled-back episodes would be pushed by a subsequent 'podcast publish'.
			if feedPath != "" {
				_ = os.Remove(feedPath)
			}
			removeAll()
		}
		// commitMade=true means git-commit ran before the push failed; files
		// are already in the local history and must not be removed.
		return err
	}
	return r.tag(ids)
}
