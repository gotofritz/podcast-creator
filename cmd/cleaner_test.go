package cmd

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/fetcher"
)

// TestBuildFetcher_DefaultEnabled verifies that buildFetcher returns a real
// fetcher when fetcher.enabled is true (the production default set by
// initConfig). Without a viper.SetDefault the key is unset, which causes
// viper.GetBool to return false and buildFetcher to return NoOpFetcher,
// silently disabling HTML fetching for any existing config that omits the key.
func TestBuildFetcher_DefaultEnabled(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.SetDefault("fetcher.enabled", true)

	f := buildFetcher(nil)
	if _, ok := f.(fetcher.NoOpFetcher); ok {
		t.Error("buildFetcher must return a real fetcher when fetcher.enabled defaults to true")
	}
}

// TestBuildFetcher_ExplicitlyDisabled verifies that buildFetcher returns
// NoOpFetcher when fetcher.enabled is explicitly set to false in config.
func TestBuildFetcher_ExplicitlyDisabled(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("fetcher.enabled", false)

	f := buildFetcher(nil)
	if _, ok := f.(fetcher.NoOpFetcher); !ok {
		t.Error("buildFetcher must return NoOpFetcher when fetcher.enabled is false")
	}
}
