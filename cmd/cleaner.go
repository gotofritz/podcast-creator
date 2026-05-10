package cmd

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/cleaner"
	"github.com/user/podcast-creator/internal/fetcher"
	"github.com/user/podcast-creator/internal/markdown"
)

// cleanerAdapter bridges cleaner.Cleaner (Result-based) to markdown.Cleaner
// (string-based). It logs fallback and truncation events to log when non-nil.
type cleanerAdapter struct {
	inner cleaner.Cleaner
	log   io.Writer
}

func (a cleanerAdapter) Clean(ctx context.Context, md string) (string, error) {
	result, err := a.inner.Clean(ctx, md)
	if err != nil {
		return md, err
	}
	if a.log != nil {
		if result.Truncated {
			_, _ = fmt.Fprintf(a.log, "cleaner: input truncated before send\n")
		}
		if result.UsedFallback {
			reason := "network_or_parse"
			if result.FailureReason != "" {
				reason = string(result.FailureReason)
			}
			_, _ = fmt.Fprintf(a.log, "cleaner: fallback to original (reason=%s retries=%d duration=%s)\n",
				reason, result.RetryCount, result.Duration)
		}
	}
	return result.Output, nil
}

// buildCleaner constructs a markdown.Cleaner from Viper config.
// noClean=true forces NoOpCleaner regardless of config.
// log receives fallback/truncation warnings; verboseLog receives LLM request detail.
// Returns the adapter and the StatsCollector (nil when cleaning is disabled).
func buildCleaner(noClean bool, log io.Writer, verboseLog io.Writer) (markdown.Cleaner, *cleaner.StatsCollector) {
	if noClean || viper.GetString("cleaner.endpoint") == "" {
		return cleanerAdapter{inner: cleaner.NoOpCleaner{}, log: log}, nil
	}

	cfg := cleaner.Config{
		Endpoint:      viper.GetString("cleaner.endpoint"),
		Model:         viper.GetString("cleaner.model"),
		TimeoutSecs:   viper.GetInt("cleaner.timeout_secs"),
		MaxInputChars: viper.GetInt("cleaner.max_input_chars"),
		Log:           verboseLog,
	}
	base := cleaner.New(cfg)
	coll := cleaner.NewStatsCollector(base)
	return cleanerAdapter{inner: coll, log: log}, coll
}

// printCleanerStats writes aggregated cleaner stats to w.
func printCleanerStats(w io.Writer, stats cleaner.CleanerStats) {
	_, _ = fmt.Fprintf(w, "cleaner stats: requests=%d fallbacks=%d retries=%d truncated=%d avg_latency=%dms\n",
		stats.Requests, stats.Fallbacks, stats.Retries, stats.Truncated,
		stats.AvgLatency().Milliseconds())
	if len(stats.ValidationFailures) > 0 {
		_, _ = fmt.Fprintf(w, "cleaner validation failures: empty=%d too_short=%d unchanged=%d preamble=%d\n",
			stats.ValidationFailures[cleaner.ValidationEmpty],
			stats.ValidationFailures[cleaner.ValidationTooShort],
			stats.ValidationFailures[cleaner.ValidationUnchanged],
			stats.ValidationFailures[cleaner.ValidationPreamble])
	}
}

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
