package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// @openspec configuration#home-folder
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

// @openspec configuration#home-folder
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

// @openspec configuration#relative-to-the-config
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

// @openspec configuration#absolute-path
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

// @openspec configuration#home-folder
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

// @openspec configuration#empty-variable
//
// TestNormalizeOutputDir_EmptyEnvVarIsNotAnOverride verifies that OUTPUT_DIR=""
// (exported but empty) does not prevent normalizeOutputDir from resolving
// output.dir: . against the config file's directory.  Viper falls back to the
// config-file value when the env var is empty, so isEnvOverride must do the same.
func TestNormalizeOutputDir_EmptyEnvVarIsNotAnOverride(t *testing.T) {
	t.Cleanup(viper.Reset)
	t.Setenv("OUTPUT_DIR", "") // exported-but-empty must NOT be treated as an override

	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("output:\n  dir: .\n"), 0644); err != nil {
		t.Fatal(err)
	}

	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()
	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	normalizeOutputDir()

	got := viper.GetString("output.dir")
	// output.dir: . must be resolved to configDir, not left relative to CWD.
	if got != configDir {
		t.Errorf("got %q, want %q (empty OUTPUT_DIR should not suppress config-dir resolution)", got, configDir)
	}
}

// @openspec configuration#home-folder
//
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

// @openspec configuration#relative-to-the-config
//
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

// @openspec configuration#from-the-environment
//
// TestNormalizeOutputDir_EnvVarNotRebasedAgainstConfigDir is the regression
// test for OUTPUT_DIR overrides: a relative env-var value must stay relative to
// the caller's CWD, not be rebased to the directory that holds config.yaml.
func TestNormalizeOutputDir_EnvVarNotRebasedAgainstConfigDir(t *testing.T) {
	t.Cleanup(viper.Reset)
	t.Setenv("OUTPUT_DIR", "../scratch")

	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("output:\n  dir: .\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Mirror what initConfig does so Viper picks up OUTPUT_DIR.
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()
	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	normalizeOutputDir()

	got := viper.GetString("output.dir")
	// The env var supplies a relative path; it must NOT be rebased against
	// configDir.  The caller's CWD resolves it at runtime.
	if got != "../scratch" {
		t.Errorf("got %q, want %q (env-var relative path must not be rebased to config dir)", got, "../scratch")
	}
}

// @openspec configuration#malformed-address-of-the-speech-server
func TestNewTTSProvider_MalformedURLReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("tts.url", "localhost:8000") // missing scheme

	_, err := newTTSProvider()
	if err == nil {
		t.Fatal("expected error for malformed tts.url, got nil")
	}
	if !strings.Contains(err.Error(), "tts.url") {
		t.Errorf("error should mention tts.url, got: %v", err)
	}
}

// @openspec speech#slash-at-the-end
func TestNewTTSProvider_TrailingSlashIsStripped(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("tts.url", "http://localhost:8000/")

	p, err := newTTSProvider()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.HasSuffix(p.BaseURL, "/") {
		t.Errorf("BaseURL should not have trailing slash, got %q", p.BaseURL)
	}
}

// @openspec configuration#address-of-the-speech-server-with-a-path
func TestNewTTSProvider_PathInURLReturnsError(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Set("tts.url", "http://localhost:8000/tts") // /tts/tts at runtime

	_, err := newTTSProvider()
	if err == nil {
		t.Fatal("expected error for tts.url with a non-root path, got nil")
	}
	if !strings.Contains(err.Error(), "tts.url") {
		t.Errorf("error should mention tts.url, got: %v", err)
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

// @openspec configuration#relative-to-the-config
//
// TestNormalizeCleanerRulesDir_ResolvesAgainstConfigDir verifies that a relative
// cleaner.rules_dir from a config file is resolved against the config file's
// directory, not the caller's CWD.
func TestNormalizeCleanerRulesDir_ResolvesAgainstConfigDir(t *testing.T) {
	t.Cleanup(viper.Reset)

	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("cleaner:\n  rules_dir: rules\n"), 0644); err != nil {
		t.Fatal(err)
	}

	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	normalizeCleanerRulesDir()

	got := viper.GetString("cleaner.rules_dir")
	want := filepath.Join(configDir, "rules")
	if got != want {
		t.Errorf("got %q, want %q (relative rules_dir must resolve against config dir)", got, want)
	}
}

// @openspec configuration#from-the-environment
//
// TestNormalizeCleanerRulesDir_EnvVarNotRebased verifies that a relative path
// supplied via CLEANER_RULES_DIR is left unchanged (caller's CWD resolves it).
func TestNormalizeCleanerRulesDir_EnvVarNotRebased(t *testing.T) {
	t.Cleanup(viper.Reset)
	t.Setenv("CLEANER_RULES_DIR", "../rules")

	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("cleaner:\n  rules_dir: config-rules\n"), 0644); err != nil {
		t.Fatal(err)
	}

	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()
	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	normalizeCleanerRulesDir()

	got := viper.GetString("cleaner.rules_dir")
	if got != "../rules" {
		t.Errorf("got %q, want %q (env-var relative path must not be rebased)", got, "../rules")
	}
}

// TestNormalizeCleanerRulesDir_EmptyIsNoOp verifies that an unset rules_dir
// leaves viper unchanged (no panic, no empty string written).
func TestNormalizeCleanerRulesDir_EmptyIsNoOp(t *testing.T) {
	t.Cleanup(viper.Reset)
	normalizeCleanerRulesDir()
	if got := viper.GetString("cleaner.rules_dir"); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

// @openspec configuration#absolute-path
//
// TestNormalizeCleanerRulesDir_AbsolutePathUnchanged verifies that an absolute
// cleaner.rules_dir is not modified.
func TestNormalizeCleanerRulesDir_AbsolutePathUnchanged(t *testing.T) {
	t.Cleanup(viper.Reset)

	abs := t.TempDir() // already absolute
	configDir := t.TempDir()
	configFile := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFile, []byte("cleaner:\n  rules_dir: "+abs+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	viper.SetConfigFile(configFile)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	normalizeCleanerRulesDir()

	if got := viper.GetString("cleaner.rules_dir"); got != abs {
		t.Errorf("got %q, want %q (absolute path must not be modified)", got, abs)
	}
}

// @openspec article-cleaning#not-in-the-config
//
// TestInitConfig_SetsCleanedTagDefault verifies that initConfig registers
// "podcast:cleaned" as the default for cleaner.cleaned_tag. Without this
// default the generate gate is silently disabled on installs that have not
// explicitly added the key to their config file.
func TestInitConfig_SetsCleanedTagDefault(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	initConfig()
	if got := viper.GetString("cleaner.cleaned_tag"); got != "podcast:cleaned" {
		t.Errorf("cleaner.cleaned_tag default = %q, want %q", got, "podcast:cleaned")
	}
}
