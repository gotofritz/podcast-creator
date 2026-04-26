package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/joplin"
)

var selectCmd = &cobra.Command{
	Use:   "select",
	Short: "Interactively select Joplin notes to queue as podcast episodes",
	RunE: func(cmd *cobra.Command, args []string) error {
		client := joplin.NewHTTPClient(
			viper.GetString("joplin.api_url"),
			viper.GetString("joplin.api_token"),
			viper.GetString("joplin.tag_queued"),
			viper.GetString("joplin.tag_published"),
		)
		return runSelect(cmd.Context(), client, cmd.InOrStdin(), cmd.OutOrStdout())
	},
}

func init() {
	rootCmd.AddCommand(selectCmd)
}

func runSelect(ctx context.Context, client joplin.Client, in io.Reader, out io.Writer) error {
	notes, err := client.SearchNotes(ctx, 20)
	if err != nil {
		return fmt.Errorf("search notes: %w", err)
	}

	tagQueued := viper.GetString("joplin.tag_queued")
	scanner := bufio.NewScanner(in)

	for _, note := range notes {
		for {
			if _, err := fmt.Fprintf(out, "\n%s\n[a]dd to queue  [s]kip  [q]uit: ", note.Title); err != nil {
				return err
			}
			if !scanner.Scan() {
				return scanner.Err()
			}
			switch strings.ToLower(strings.TrimSpace(scanner.Text())) {
			case "a":
				if err := client.AddTag(ctx, note.ID, tagQueued); err != nil {
					return fmt.Errorf("add tag %s: %w", note.ID, err)
				}
				goto nextNote
			case "s":
				goto nextNote
			case "q":
				return nil
			default:
				if _, err := fmt.Fprintf(out, "invalid input — please enter a, s, or q\n"); err != nil {
					return err
				}
			}
		}
	nextNote:
	}

	return scanner.Err()
}
