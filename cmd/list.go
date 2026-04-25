package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List generated episodes",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runList(viper.GetString("output.dir"), os.Stdout)
	},
}

func init() {
	rootCmd.AddCommand(listCmd)
}

func runList(outputDir string, w io.Writer) error {
	metas, err := feed.ScanMetas(outputDir)
	if err != nil {
		return err
	}
	for _, m := range metas {
		_, err := fmt.Fprintf(w, "%s  %s  %ds  %d bytes\n",
			m.PublishedAt.Format("2006-01-02"),
			m.Title,
			m.DurationSeconds,
			m.FileSizeBytes,
		)
		if err != nil {
			return err
		}
	}
	return nil
}
