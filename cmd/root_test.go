package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

func TestExpandAndResolveDir_TildeSlash(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}
	got := expandAndResolveDir("~/podcast-audio", "")
	want := filepath.Join(home, "podcast-audio")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExpandAndResolveDir_TildeAlone(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}
	got := expandAndResolveDir("~", "")
	if got != home {
		t.Errorf("got %q, want %q", got, home)
	}
}

func TestExpandAndResolveDir_RelativeResolvedAgainstConfigDir(t *testing.T) {
	configFile := "/some/repo/config.yaml"
	got := expandAndResolveDir(".", configFile)
	if got != "/some/repo" {
		t.Errorf("got %q, want %q", got, "/some/repo")
	}
}

func TestExpandAndResolveDir_RelativeSubdirResolvedAgainstConfigDir(t *testing.T) {
	configFile := "/some/repo/config.yaml"
	got := expandAndResolveDir("./output", configFile)
	want := "/some/repo/output"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExpandAndResolveDir_AbsolutePathUnchanged(t *testing.T) {
	abs := "/absolute/path/to/repo"
	got := expandAndResolveDir(abs, "/does/not/matter/config.yaml")
	if got != abs {
		t.Errorf("got %q, want %q", got, abs)
	}
}

func TestExpandAndResolveDir_RelativeWithNoConfigFileUnchanged(t *testing.T) {
	got := expandAndResolveDir("./output", "")
	if got != "./output" {
		t.Errorf("got %q, want %q", got, "./output")
	}
}

func TestExpandAndResolveDir_TildeExpandedEvenWithoutConfigFile(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}
	got := expandAndResolveDir("~/repos/pod", "")
	want := filepath.Join(home, "repos/pod")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestNormalizeOutputDir_WiresGlobalTilde is the regression test for manually-
// written global configs that use ~/podcast-audio: the tilde must be expanded
// to the absolute home path after the config is loaded.
func TestNormalizeOutputDir_WiresGlobalTilde(t *testing.T) {
	t.Cleanup(viper.Reset)

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home dir")
	}

	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("output:\n  dir: ~/podcast-audio\n"), 0644); err != nil {
		t.Fatal(err)
	}

	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	normalizeOutputDir()

	want := filepath.Join(home, "podcast-audio")
	got := viper.GetString("output.dir")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestNormalizeOutputDir_ResolvesAgainstConfigDirNotCwd is the regression test
// for `podcast --config /repo/config.yaml <cmd>` invoked from an unrelated
// working directory. output.dir: . must resolve to the repo root that owns the
// config file, not to the caller's CWD.
func TestNormalizeOutputDir_ResolvesAgainstConfigDirNotCwd(t *testing.T) {
	t.Cleanup(viper.Reset)

	// Config lives in a temp directory (the "podcast audio repo").
	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("output:\n  dir: .\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// The test process's working directory (the cmd/ package dir) is different
	// from configDir — exactly the "invoked from elsewhere" scenario.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if cwd == configDir {
		t.Skip("CWD happens to equal config dir; test would be inconclusive")
	}

	// Mirror what initConfig does for the --config flag path.
	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	normalizeOutputDir()

	got := viper.GetString("output.dir")
	if got == cwd {
		t.Errorf("output.dir resolved to caller CWD %q; want config dir %q", cwd, configDir)
	}
	if got != configDir {
		t.Errorf("got %q, want %q", got, configDir)
	}
}

// TestNormalizeOutputDir_WiresIntoViper verifies that normalizeOutputDir reads
// from and writes back to Viper, exercising the real config-file wiring.
func TestNormalizeOutputDir_WiresIntoViper(t *testing.T) {
	t.Cleanup(viper.Reset)

	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("output:\n  dir: .\n"), 0644); err != nil {
		t.Fatal(err)
	}

	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	normalizeOutputDir()

	got := viper.GetString("output.dir")
	if got != configDir {
		t.Errorf("got %q, want %q", got, configDir)
	}
}
