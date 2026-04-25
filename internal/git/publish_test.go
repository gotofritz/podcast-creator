package git

import (
	"strings"
	"testing"
)

func TestPublish_RunsGitCommands(t *testing.T) {
	var ran []string
	fakeRun := func(dir, name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil
	}

	err := Publish("/fake/output", "podcast: publish 2026-04-19", fakeRun)
	if err != nil {
		t.Fatal(err)
	}

	if len(ran) != 3 {
		t.Fatalf("expected 3 git commands, got %v", ran)
	}
	if !strings.Contains(ran[0], "add") {
		t.Error("missing git add")
	}
	if !strings.Contains(ran[1], "commit") {
		t.Error("missing git commit")
	}
	if !strings.Contains(ran[2], "push") {
		t.Error("missing git push")
	}
}
