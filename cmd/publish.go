package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/git"
)

var publishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Commit and push the output directory to the remote git repository",
	RunE: func(cmd *cobra.Command, args []string) error {
		_, err := runPublish(cmd.Context(), viper.GetString("output.dir"), git.DefaultRun)
		return err
	},
}

func init() {
	rootCmd.AddCommand(publishCmd)
}

// runPublish returns commitMade=true when git-commit ran successfully in this
// invocation. The flag is used by runAll to decide whether generated files can
// be safely removed: once a local commit exists, removal would leave the repo
// dirty.
func runPublish(ctx context.Context, outputDir string, run git.RunFunc) (commitMade bool, err error) {
	if outputDir == "" {
		return false, fmt.Errorf("output.dir is not configured")
	}
	msg := fmt.Sprintf("podcast: publish %s", time.Now().UTC().Format("2006-01-02"))
	remote := viper.GetString("publish.remote")
	if remote == "" {
		remote = "origin"
	}
	branch := viper.GetString("publish.branch")
	if branch == "" {
		branch = "main"
	}
	return git.Publish(ctx, outputDir, msg, remote, branch, run)
}
