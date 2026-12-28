package cmd

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// simulateStagedChanges returns a *exec.ExitError with exit code 1, matching
// what `git diff --cached --quiet` produces when staged changes are present.
func simulateStagedChanges() error {
	cmd := exec.CommandContext(context.Background(), "sh", "-c", "exit 1")
	return cmd.Run()
}

// @openspec publishing#not-set
func TestPublishCmd_RejectsEmptyOutputDir(t *testing.T) {
	_, err := runPublish(context.Background(), "", func(ctx context.Context, dir, name string, args ...string) error {
		t.Fatal("run should not be called with empty outputDir")
		return nil
	})
	if err == nil {
		t.Fatal("expected error for empty outputDir, got nil")
	}
}

// @openspec publishing#another-branch
func TestPublishCmd_UsesConfigKeys(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/.git", 0755); err != nil {
		t.Fatal(err)
	}

	viper.Reset()
	viper.Set("publish.branch", "gh-pages")
	viper.Set("publish.remote", "upstream")
	t.Cleanup(viper.Reset)

	var pushArgs []string
	fakeRun := func(ctx context.Context, d, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			return simulateStagedChanges()
		}
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushArgs = args
		}
		return nil
	}
	if _, err := runPublish(context.Background(), dir, fakeRun); err != nil {
		t.Fatal(err)
	}
	if len(pushArgs) < 3 || pushArgs[1] != "upstream" || pushArgs[2] != "HEAD:gh-pages" {
		t.Errorf("push args = %v, want [push upstream HEAD:gh-pages]", pushArgs)
	}
}

// @openspec publishing#published
func TestPublishCmd_RunsGit(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/.git", 0755); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(ctx context.Context, d, name string, args ...string) error {
		ran = append(ran, strings.Join(append([]string{name}, args...), " "))
		if name == "git" && len(args) > 0 && args[0] == "diff" {
			return simulateStagedChanges()
		}
		return nil
	}
	_, err := runPublish(context.Background(), dir, fakeRun)
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 4 {
		t.Fatalf("expected 4 git commands (add, diff, commit, push), got %v", ran)
	}
}

// @openspec publishing#no-changes
func TestPublishCmd_SkipsCommitWhenClean(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/.git", 0755); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(ctx context.Context, d, name string, args ...string) error {
		ran = append(ran, strings.Join(append([]string{name}, args...), " "))
		return nil // diff exits 0 = nothing staged
	}
	if _, err := runPublish(context.Background(), dir, fakeRun); err != nil {
		t.Fatalf("expected nil for clean tree, got %v", err)
	}
	// commit must be absent; push must still be present.
	for _, cmd := range ran {
		if strings.Contains(cmd, "commit") {
			t.Errorf("commit must not run on a clean tree, but ran: %v", ran)
		}
	}
	var pushed bool
	for _, cmd := range ran {
		if strings.Contains(cmd, "push") {
			pushed = true
		}
	}
	if !pushed {
		t.Errorf("push must still run on a clean tree, but ran: %v", ran)
	}
}
