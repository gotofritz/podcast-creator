package cmd

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/user/podcast-creator/internal/joplin"
)

// @openspec note-queue#queue
func TestSelectCmd_AddsTagOnA(t *testing.T) {
	viper.Set("joplin.tag_queued", "podcast:queued")
	t.Cleanup(viper.Reset)

	fakeJoplin := &fakeClient{notes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins"},
	}}
	input := strings.NewReader("a\n")

	err := runSelect(context.Background(), fakeJoplin, input, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	if !fakeJoplin.taggedQueued["n1"] {
		t.Error("note not tagged as queued")
	}
}

// @openspec note-queue#skip
func TestSelectCmd_SkipsOnS(t *testing.T) {
	viper.Set("joplin.tag_queued", "podcast:queued")
	t.Cleanup(viper.Reset)

	fakeJoplin := &fakeClient{notes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins"},
		{ID: "n2", Title: "Go Wins"},
	}}
	// 's' skips n1, 'a' queues n2
	input := strings.NewReader("s\na\n")

	err := runSelect(context.Background(), fakeJoplin, input, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	if fakeJoplin.taggedQueued["n1"] {
		t.Error("n1 should not be tagged (skipped)")
	}
	if !fakeJoplin.taggedQueued["n2"] {
		t.Error("n2 should be tagged as queued")
	}
}

// @openspec note-queue#stop
func TestSelectCmd_QuitsOnQ(t *testing.T) {
	viper.Set("joplin.tag_queued", "podcast:queued")
	t.Cleanup(viper.Reset)

	fakeJoplin := &fakeClient{notes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins"},
		{ID: "n2", Title: "Go Wins"},
	}}
	// 'q' quits before acting on any note
	input := strings.NewReader("q\n")

	err := runSelect(context.Background(), fakeJoplin, input, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	if fakeJoplin.taggedQueued["n1"] {
		t.Error("n1 should not be tagged (quit before acting)")
	}
	if fakeJoplin.taggedQueued["n2"] {
		t.Error("n2 should not be tagged (never reached)")
	}
}

// @openspec note-queue#anything-else
func TestSelectCmd_RetriesOnInvalidInput(t *testing.T) {
	viper.Set("joplin.tag_queued", "podcast:queued")
	t.Cleanup(viper.Reset)

	fakeJoplin := &fakeClient{notes: []joplin.Note{
		{ID: "n1", Title: "Rust Wins"},
	}}
	// blank line and typo are invalid; uppercase A normalises to a and succeeds
	input := strings.NewReader("\nX\nA\n")

	var out strings.Builder
	err := runSelect(context.Background(), fakeJoplin, input, &out)
	if err != nil {
		t.Fatal(err)
	}

	if !fakeJoplin.taggedQueued["n1"] {
		t.Error("note should be tagged after retrying invalid inputs")
	}
	if !strings.Contains(out.String(), "invalid input") {
		t.Error("expected 'invalid input' message for blank/typo inputs")
	}
}

func TestSelectCmd_IsRegisteredWithRoot(t *testing.T) {
	for _, c := range rootCmd.Commands() {
		if c.Use == "select" {
			return
		}
	}
	t.Error("selectCmd is not registered with rootCmd")
}
