package cmd

import (
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/feed"
	"github.com/user/podcast-creator/internal/git"
	"github.com/user/podcast-creator/internal/joplin"
	"github.com/user/podcast-creator/internal/tts"
)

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

		return runAll(func(step string) error {
			switch step {
			case "generate":
				return runGenerate(ctx, client, provider, outputDir)
			case "feed":
				return runFeed(outputDir, feedCfg)
			case "publish":
				return runPublish(ctx, outputDir, git.DefaultRun)
			}
			return nil
		})
	},
}

func init() {
	rootCmd.AddCommand(allCmd)
}

func runAll(step func(string) error) error {
	for _, name := range []string{"generate", "feed", "publish"} {
		if err := step(name); err != nil {
			return err
		}
	}
	return nil
}
