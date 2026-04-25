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

// echoCmd returns a Cmd that prints s to stdout and exits 0.
// Used to fake ffprobe output in tests.
func echoCmd(ctx context.Context, s string) *osexec.Cmd {
	return osexec.CommandContext(ctx, "sh", "-c", "echo "+s)
}

func TestSayProvider_CallsCorrectCommands(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	aiffPath := outPath + ".aiff"

	var cmds [][]string
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		cmds = append(cmds, append([]string{name}, args...))
		if name == "ffprobe" {
			return echoCmd(ctx, "3.5")
		}
		return osexec.CommandContext(ctx, "true")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	dur, err := p.Synthesise(context.Background(), "Hello world.", outPath)
	if err != nil {
		t.Fatal(err)
	}

	if len(cmds) != 3 {
		t.Fatalf("expected 3 commands (say, ffmpeg, ffprobe), got %d: %v", len(cmds), cmds)
	}

	wantSay := []string{"say", "-v", "Ava", "-r", "175", "-o", aiffPath, "Hello world."}
	wantFFmpeg := []string{"ffmpeg", "-i", aiffPath, "-codec:a", "libmp3lame", outPath}
	wantFFprobe := []string{"ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", outPath}

	if !slices.Equal(cmds[0], wantSay) {
		t.Errorf("say args:\n got  %v\n want %v", cmds[0], wantSay)
	}
	if !slices.Equal(cmds[1], wantFFmpeg) {
		t.Errorf("ffmpeg args:\n got  %v\n want %v", cmds[1], wantFFmpeg)
	}
	if !slices.Equal(cmds[2], wantFFprobe) {
		t.Errorf("ffprobe args:\n got  %v\n want %v", cmds[2], wantFFprobe)
	}

	if dur != 4 { // math.Round(3.5) == 4
		t.Errorf("expected duration 4, got %d", dur)
	}
}

func TestSayProvider_ReturnsDuration(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")

	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		if name == "ffprobe" {
			return echoCmd(ctx, "125.7")
		}
		return osexec.CommandContext(ctx, "true")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	dur, err := p.Synthesise(context.Background(), "text", outPath)
	if err != nil {
		t.Fatal(err)
	}
	if dur != 126 { // math.Round(125.7)
		t.Errorf("expected 126, got %d", dur)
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
	_, err := p.Synthesise(context.Background(), "Hello world.", filepath.Join(dir, "out.mp3"))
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

func TestSayProvider_FFmpegFailure(t *testing.T) {
	dir := t.TempDir()
	var cmds []string
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		cmds = append(cmds, name)
		if name == "say" {
			return osexec.CommandContext(ctx, "true")
		}
		return osexec.CommandContext(ctx, "false")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	_, err := p.Synthesise(context.Background(), "Hello world.", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.HasPrefix(err.Error(), "ffmpeg:") {
		t.Errorf("error should start with 'ffmpeg:', got %v", err)
	}
	if !slices.Equal(cmds, []string{"say", "ffmpeg"}) {
		t.Errorf("expected say then ffmpeg, got %v", cmds)
	}
}

func TestSayProvider_FFprobeFailure(t *testing.T) {
	dir := t.TempDir()
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		if name == "ffprobe" {
			return osexec.CommandContext(ctx, "false")
		}
		return osexec.CommandContext(ctx, "true")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error when ffprobe fails, got nil")
	}
	if !strings.HasPrefix(err.Error(), "ffprobe:") {
		t.Errorf("error should start with 'ffprobe:', got %v", err)
	}
}

func TestSayProvider_FFprobeInvalidOutput(t *testing.T) {
	dir := t.TempDir()
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		if name == "ffprobe" {
			return echoCmd(ctx, "not-a-number")
		}
		return osexec.CommandContext(ctx, "true")
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}
	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error for non-numeric ffprobe output, got nil")
	}
	if !strings.HasPrefix(err.Error(), "parse duration") {
		t.Errorf("error should start with 'parse duration', got %v", err)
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
	if _, err := p.Synthesise(context.Background(), "Hello world.", outPath); err == nil {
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
	if _, err := p.Synthesise(context.Background(), "Hello world.", outPath); err == nil {
		t.Fatal("expected error from ffmpeg failure, got nil")
	}

	if _, err := os.Stat(aiffPath); !errors.Is(err, os.ErrNotExist) {
		t.Error("aiff temp file should have been removed after ffmpeg failure")
	}
}

func TestSayProvider_CleanupOnFFprobeFailure(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")

	probeAttempt := 0
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		switch name {
		case "ffmpeg":
			// Simulate ffmpeg writing the MP3.
			if err := os.WriteFile(outPath, []byte("fake mp3"), 0644); err != nil {
				t.Fatalf("could not create fixture MP3: %v", err)
			}
			return osexec.CommandContext(ctx, "true")
		case "ffprobe":
			probeAttempt++
			if probeAttempt == 1 {
				return osexec.CommandContext(ctx, "false") // first attempt fails
			}
			return echoCmd(ctx, "3.5") // retry succeeds
		default:
			return osexec.CommandContext(ctx, "true")
		}
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}

	// First call: ffprobe fails → outPath must be removed.
	if _, err := p.Synthesise(context.Background(), "text", outPath); err == nil {
		t.Fatal("expected error on first call, got nil")
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("outPath must be removed after ffprobe failure so a retry is not blocked")
	}

	// Second call: no stale file present, ffprobe now succeeds → must not fail.
	if _, err := p.Synthesise(context.Background(), "text", outPath); err != nil {
		t.Fatalf("retry returned unexpected error: %v", err)
	}
}

func TestSayProvider_CleanupOnParseFailure(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")

	probeAttempt := 0
	fakeExec := func(ctx context.Context, name string, args ...string) *osexec.Cmd {
		switch name {
		case "ffmpeg":
			if err := os.WriteFile(outPath, []byte("fake mp3"), 0644); err != nil {
				t.Fatalf("could not create fixture MP3: %v", err)
			}
			return osexec.CommandContext(ctx, "true")
		case "ffprobe":
			probeAttempt++
			if probeAttempt == 1 {
				return echoCmd(ctx, "not-a-number") // first attempt: unparseable
			}
			return echoCmd(ctx, "5.0") // retry succeeds
		default:
			return osexec.CommandContext(ctx, "true")
		}
	}

	p := &SayProvider{Voice: "Ava", Rate: 175, execCmd: fakeExec}

	// First call: ParseFloat fails → outPath must be removed.
	if _, err := p.Synthesise(context.Background(), "text", outPath); err == nil {
		t.Fatal("expected parse error on first call, got nil")
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("outPath must be removed after parse failure so a retry is not blocked")
	}

	// Second call: no stale file, probe returns valid output → must succeed.
	if _, err := p.Synthesise(context.Background(), "text", outPath); err != nil {
		t.Fatalf("retry returned unexpected error: %v", err)
	}
}
