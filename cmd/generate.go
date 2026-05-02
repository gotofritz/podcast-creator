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
		return runGenerate(cmd.Context(), client, provider, viper.GetString("output.dir"))
	},
}

func init() {
	generateCmd.Flags().BoolP("verbose", "v", false, "Print TTS request/response details to stderr")
	rootCmd.AddCommand(generateCmd)
}

// runGenerateAssets synthesises MP3s and writes meta files for every queued
// note. It returns the Joplin IDs of all processed notes without tagging them,
// so callers that run a longer pipeline (e.g. "all") can defer the tag until
// the full pipeline succeeds.
func runGenerateAssets(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string) ([]string, error) {
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	notes, err := client.ListQueuedNotes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list queued notes: %w", err)
	}

	var processedIDs []string
	for _, note := range notes {
		body, err := client.GetNoteBody(ctx, note.ID)
		if err != nil {
			return nil, fmt.Errorf("get note body %s: %w", note.ID, err)
		}

		article, err := markdown.Parse(body)
		if err != nil {
			return nil, fmt.Errorf("parse markdown %s: %w", note.ID, err)
		}
		if article.Title == "" {
			article.Title = note.Title
		}

		slug, err := episode.Slugify(article.Title)
		if err != nil {
			return nil, fmt.Errorf("slugify %q: %w", article.Title, err)
		}

		outPath := filepath.Join(outputDir, slug+".mp3")
		metaPath := filepath.Join(outputDir, slug+".meta.yaml")
		for _, existing := range []string{outPath, metaPath} {
			if _, err := os.Stat(existing); err == nil {
				return nil, fmt.Errorf("output file already exists: %s — two queued notes may share the same title, or a previous episode used this slug", existing)
			}
		}

		durationSeconds, err := provider.Synthesise(ctx, article.SpeakableText(), outPath)
		if err != nil {
			return nil, fmt.Errorf("synthesise %s: %w", slug, err)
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
			return nil, fmt.Errorf("write meta %s: %w", slug, err)
		}

		processedIDs = append(processedIDs, note.ID)
	}
	return processedIDs, nil
}

// runGenerate is the implementation for the standalone 'generate' command.
// It calls runGenerateAssets and immediately tags every processed note as
// published, which is safe because generate is the final step on its own.
func runGenerate(ctx context.Context, client joplin.Client, provider tts.Provider, outputDir string) error {
	tagPublished := viper.GetString("joplin.tag_published")
	ids, err := runGenerateAssets(ctx, client, provider, outputDir)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := client.AddTag(ctx, id, tagPublished); err != nil {
			return fmt.Errorf("add tag %s: %w", id, err)
		}
	}
	return nil
}
