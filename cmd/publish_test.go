package cmd

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestPublishCmd_RejectsEmptyOutputDir(t *testing.T) {
	err := runPublish(context.Background(), "", func(ctx context.Context, dir, name string, args ...string) error {
		t.Fatal("run should not be called with empty outputDir")
		return nil
	})
	if err == nil {
		t.Fatal("expected error for empty outputDir, got nil")
	}
}

func TestPublishCmd_UsesConfigKeys(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/.git", 0755); err != nil {
		t.Fatal(err)
	}

	viper.Set("publish.branch", "gh-pages")
	viper.Set("publish.remote", "upstream")
	t.Cleanup(func() {
		viper.Set("publish.branch", "")
		viper.Set("publish.remote", "")
	})

	var pushArgs []string
	fakeRun := func(ctx context.Context, d, name string, args ...string) error {
		if name == "git" && len(args) > 0 && args[0] == "push" {
			pushArgs = args
		}
		return nil
	}
	if err := runPublish(context.Background(), dir, fakeRun); err != nil {
		t.Fatal(err)
	}
	if len(pushArgs) < 3 || pushArgs[1] != "upstream" || pushArgs[2] != "HEAD:gh-pages" {
		t.Errorf("push args = %v, want [push upstream HEAD:gh-pages]", pushArgs)
	}
}

func TestPublishCmd_RunsGit(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/.git", 0755); err != nil {
		t.Fatal(err)
	}

	var ran []string
	fakeRun := func(ctx context.Context, d, name string, args ...string) error {
		ran = append(ran, strings.Join(append([]string{name}, args...), " "))
		return nil
	}
	err := runPublish(context.Background(), dir, fakeRun)
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 3 {
		t.Fatalf("got %v", ran)
	}
}
