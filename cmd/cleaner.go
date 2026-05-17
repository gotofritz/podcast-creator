package cmd

import (
	"fmt"
	"io"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/fetcher"
)

// buildFetcher constructs a Fetcher from Viper config.
// Returns NoOpFetcher when fetcher.enabled is false or unset.
func buildFetcher(log io.Writer) fetcher.Fetcher {
	if !viper.GetBool("fetcher.enabled") {
		return fetcher.NoOpFetcher{}
	}
	cfg := fetcher.Config{
		TimeoutSecs: viper.GetInt("fetcher.timeout_secs"),
		UserAgent:   viper.GetString("fetcher.user_agent"),
	}
	if log != nil {
		_, _ = fmt.Fprintf(log, "fetcher: enabled (timeout=%ds)\n", cfg.TimeoutSecs)
	}
	return fetcher.New(cfg)
}
