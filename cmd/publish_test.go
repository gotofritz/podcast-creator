package cmd

import (
	"context"
	"os"
	"strings"
	"testing"
)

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
