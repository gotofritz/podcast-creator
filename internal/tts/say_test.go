package tts

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSayProvider_CallsCorrectCommands(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	aiffPath := outPath + ".aiff"

	var cmds [][]string
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		cmds = append(cmds, append([]string{name}, args...))
		return osexec.CommandContext(ctx, "true")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	if err := p.Synthesise(context.Background(), "Hello world.", outPath); err != nil {
		t.Fatal(err)
	}

	if len(cmds) != 2 {
		t.Fatalf("expected 2 commands, got %d", len(cmds))
	}

	wantSay := []string{"say", "-v", "Ava", "-r", "175", "-o", aiffPath, "Hello world."}
	wantFFmpeg := []string{"ffmpeg", "-i", aiffPath, "-codec:a", "libmp3lame", outPath}

	if !slices.Equal(cmds[0], wantSay) {
		t.Errorf("say args:\n got  %v\n want %v", cmds[0], wantSay)
	}
	if !slices.Equal(cmds[1], wantFFmpeg) {
		t.Errorf("ffmpeg args:\n got  %v\n want %v", cmds[1], wantFFmpeg)
	}
}

func TestSayProvider_SayFailure(t *testing.T) {
	dir := t.TempDir()
	var cmds []string
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		cmds = append(cmds, name)
		return osexec.CommandContext(ctx, "false")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	err := p.Synthesise(context.Background(), "Hello world.", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.HasPrefix(err.Error(), "say:") {
		t.Errorf("error should start with 'say:', got %v", err)
	}
	if !slices.Equal(cmds, []string{"say"}) {
		t.Errorf("expected only say to run, got %v", cmds)
	}
}

func TestSayProvider_CleanupOnSayFailure(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	aiffPath := outPath + ".aiff"

	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		if err := os.WriteFile(aiffPath, []byte("fake aiff"), 0644); err != nil {
			t.Fatalf("could not create fixture AIFF: %v", err)
		}
		return osexec.CommandContext(ctx, "false")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	if err := p.Synthesise(context.Background(), "Hello world.", outPath); err == nil {
		t.Fatal("expected error from say failure, got nil")
	}

	if _, err := os.Stat(aiffPath); !errors.Is(err, os.ErrNotExist) {
		t.Error("aiff temp file should have been removed after say failure")
	}
}

func TestSayProvider_CleanupOnFFmpegFailure(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	aiffPath := outPath + ".aiff"

	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		if name == "say" {
			if err := os.WriteFile(aiffPath, []byte("fake aiff"), 0644); err != nil {
				t.Fatalf("could not create fixture AIFF: %v", err)
			}
			return osexec.CommandContext(ctx, "true")
		}
		return osexec.CommandContext(ctx, "false")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	if err := p.Synthesise(context.Background(), "Hello world.", outPath); err == nil {
		t.Fatal("expected error from ffmpeg failure, got nil")
	}

	if _, err := os.Stat(aiffPath); !errors.Is(err, os.ErrNotExist) {
		t.Error("aiff temp file should have been removed after ffmpeg failure")
	}
}
