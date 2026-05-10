package cmd

import (
	"errors"
	"fmt"
	"io"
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
		noClean, _ := cmd.Flags().GetBool("noclean")
		saveArtifacts, _ := cmd.Flags().GetBool("save-artifacts")
		if saveArtifacts {
			viper.Set("cleaner.save_artifacts", true)
		}
		var verboseLog io.Writer
		if verbose {
			verboseLog = cmd.ErrOrStderr()
		}
		c, collector := buildCleaner(noClean, cmd.ErrOrStderr(), verboseLog)
		f := buildFetcher(verboseLog)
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

		err = runAll(allRunner{
			generateAssets: func() ([]string, [][]string, error) {
				return runGenerateAssets(ctx, client, provider, outputDir, c, f)
			},
			feed: func() (string, string, error) {
				feedXML := filepath.Join(outputDir, "feed.xml")
				// Copy existing feed.xml to a backup outside outputDir so that
				// git add -A (run by publish) never stages the rollback-only temp
				// file. Copying instead of renaming keeps feed.xml in place, so a
				// crash between backup and the new write never leaves the output
				// directory without a valid feed.
				var prevPath string
				if _, err := os.Stat(feedXML); err == nil {
					backupPath, err := backupFeed(feedXML, os.TempDir())
					if err != nil {
						return "", "", err
					}
					prevPath = backupPath
				}
				if err := runFeed(outputDir, feedCfg); err != nil {
					// feedXML was never renamed away; remove the unused backup.
					if prevPath != "" {
						_ = os.Remove(prevPath)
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
		if verbose && collector != nil {
			printCleanerStats(cmd.ErrOrStderr(), collector.Stats())
		}
		return err
	},
}

func init() {
	allCmd.Flags().BoolP("verbose", "v", false, "Print TTS request/response details to stderr")
	allCmd.Flags().Bool("noclean", false, "Skip LLM cleaning even when cleaner.endpoint is configured")
	allCmd.Flags().Bool("save-artifacts", false, "Save raw.md and cleaned.md alongside each episode")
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
		// prevFeedPath is a temp backup. Clean it up only when the backup is no
		// longer the sole intact copy of the previous feed: on the success path
		// (new feed is live) or after a successful restore (backup content is
		// back in feed.xml). A failed restore zeros prevFeedPath before returning
		// so the defer is a no-op — keeping the backup available for manual
		// recovery.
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
				if restoreErr := restoreFeed(prevFeedPath, newFeedPath); restoreErr != nil {
					// Restore failed: feed.xml still references the episodes, so
					// deleting them would break the feed. Preserve episode files and
					// keep the backup — it is the only intact copy of the previous
					// feed and must remain available for manual recovery.
					prevFeedPath = "" // prevent defer from deleting the intact backup
					err = errors.Join(err, restoreErr)
				} else {
					// feed.xml restored to previous state — safe to remove episode
					// files. Explicitly remove the backup now and zero prevFeedPath
					// so the defer does not attempt a redundant second removal.
					removeAll()
					_ = os.Remove(prevFeedPath)
					prevFeedPath = ""
				}
			} else if newFeedPath != "" {
				_ = os.Remove(newFeedPath) // no previous feed — remove new one
				removeAll()
			} else {
				removeAll()
			}
		}
		// commitMade=true: files are already in local git history; must not remove.
		return err
	}
	return r.tag(ids)
}

// restoreFeed writes the content of prevPath back to newPath via an atomic
// temp-file-plus-rename. The temp file is created inside the same directory as
// newPath so that the rename is always on the same filesystem (no EXDEV).
// Using rename means newPath is never truncated on a partial write failure,
// unlike os.WriteFile which opens and truncates the destination immediately.
func restoreFeed(prevPath, newPath string) error {
	data, err := os.ReadFile(prevPath)
	if err != nil {
		return fmt.Errorf("read feed backup for restore: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(newPath), ".feed-restore-*.xml")
	if err != nil {
		return fmt.Errorf("create restore temp: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write restore temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close restore temp: %w", err)
	}
	// os.CreateTemp creates files with mode 0600. Set 0644 before rename so
	// the restored feed.xml has the same permissions as a freshly written one.
	if err := os.Chmod(tmpPath, 0644); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod restore temp: %w", err)
	}
	if err := os.Rename(tmpPath, newPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename restore temp: %w", err)
	}
	return nil
}

// backupFeed copies src to a new temp file in dir and returns its path.
// The original src is left untouched, so a crash between backup and the
// subsequent write never leaves the directory without a valid feed.xml.
func backupFeed(src, dir string) (string, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("read feed for backup: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".feed-prev-*.xml")
	if err != nil {
		return "", fmt.Errorf("create backup temp: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("write backup: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("close backup: %w", err)
	}
	if err := os.Chmod(tmpPath, 0644); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("chmod backup: %w", err)
	}
	return tmpPath, nil
}
