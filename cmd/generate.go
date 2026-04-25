package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/episode"
	"github.com/user/podcast-creator/internal/joplin"
	"github.com/user/podcast-creator/internal/markdown"
	"github.com/user/podcast-creator/internal/tts"
)

var generateCmd = &cobra.Command{
	Use:   "generate",
	Short: "Generate podcast episodes from Joplin notes",
	RunE: func(cmd *cobra.Command, args []string) error {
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
		return runGenerate(cmd.Context(), client, provider, viper.GetString("output.dir"))
	},
}

func init() {
	rootCmd.AddCommand(generateCmd)
}

func runGenerate(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string) error {
	notes, err := client.ListQueuedNotes(ctx)
	if err != nil {
		return fmt.Errorf("list queued notes: %w", err)
	}

	tagPublished := viper.GetString("joplin.tag_published")

	for _, note := range notes {
		body, err := client.GetNoteBody(ctx, note.ID)
		if err != nil {
			return fmt.Errorf("get note body %s: %w", note.ID, err)
		}

		article, err := markdown.Parse(body)
		if err != nil {
			return fmt.Errorf("parse markdown %s: %w", note.ID, err)
		}
		if article.Title == "" {
			article.Title = note.Title
		}

		slug, err := episode.Slugify(article.Title)
		if err != nil {
			return fmt.Errorf("slugify %q: %w", article.Title, err)
		}

		outPath := filepath.Join(outputDir, slug+".mp3")
		durationSeconds, err := provider.Synthesise(ctx, article.SpeakableText(), outPath)
		if err != nil {
			return fmt.Errorf("synthesise %s: %w", slug, err)
		}

		var fileSize int64
		if info, err := os.Stat(outPath); err == nil {
			fileSize = info.Size()
		}

		meta := &episode.Meta{
			Title:           article.Title,
			Slug:            slug,
			JoplinID:        note.ID,
			SourceURL:       note.SourceURL,
			PublishedAt:     time.Now().UTC(),
			DurationSeconds: durationSeconds,
			FileSizeBytes:   fileSize,
			Description:     article.Description,
		}
		if err := meta.WriteTo(outputDir); err != nil {
			return fmt.Errorf("write meta %s: %w", slug, err)
		}

		if err := client.AddTag(ctx, note.ID, tagPublished); err != nil {
			return fmt.Errorf("add tag %s: %w", note.ID, err)
		}
	}
	return nil
}
