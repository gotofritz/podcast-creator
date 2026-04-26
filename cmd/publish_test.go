package cmd

import (
	"context"
	"os"
	"strings"
	"testing"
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
