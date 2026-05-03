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
// and, per note, the paths of every file it created. feed returns newPath (the
// written feed.xml) and prevPath (a backup of the pre-run feed.xml, empty if
// none existed) so runAll can restore the previous feed on rollback. publish
// returns commitMade=true when a local git commit was created so runAll can
// decide whether rollback is safe.
type allRunner struct {
	generateAssets func() ([]string, [][]string, error)
	feed           func() (newPath, prevPath string, err error)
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
			feed: func() (string, string, error) {
				feedXML := filepath.Join(outputDir, "feed.xml")
				// Back up existing feed.xml so it can be restored on rollback.
				var prevPath string
				if _, err := os.Stat(feedXML); err == nil {
					tmp, err := os.CreateTemp(outputDir, ".feed-prev-*.xml")
					if err != nil {
						return "", "", fmt.Errorf("backup feed.xml: %w", err)
					}
					_ = tmp.Close()
					if err := os.Rename(feedXML, tmp.Name()); err != nil {
						_ = os.Remove(tmp.Name())
						return "", "", fmt.Errorf("backup feed.xml: %w", err)
					}
					prevPath = tmp.Name()
				}
				if err := runFeed(outputDir, feedCfg); err != nil {
					// Restore the backed-up feed before surfacing the error.
					if prevPath != "" {
						_ = os.Rename(prevPath, feedXML)
					}
					return "", "", err
				}
				return feedXML, prevPath, nil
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

	newFeedPath, prevFeedPath, err := r.feed()
	if err != nil {
		// No git operations have occurred — safe to remove generated files.
		removeAll()
		return err
	}
	defer func() {
		// prevFeedPath is a temp backup; clean it up when no longer needed
		// (success path or after rename-back on rollback).
		if prevFeedPath != "" {
			_ = os.Remove(prevFeedPath)
		}
	}()

	commitMade, err := r.publish()
	if err != nil {
		if !commitMade {
			// No local commit was created — restore or remove feed.xml and
			// remove the note files so the batch can be retried cleanly.
			if prevFeedPath != "" {
				_ = os.Rename(prevFeedPath, newFeedPath) // restore previous feed
			} else if newFeedPath != "" {
				_ = os.Remove(newFeedPath) // no previous feed — remove new one
			}
			removeAll()
		}
		// commitMade=true: files are already in local git history; must not remove.
		return err
	}
	return r.tag(ids)
}
