package tts

import (
	"context"
	"fmt"
	"math"
	"os"
	osexec "os/exec"
	"strconv"
	"strings"
)

type execFunc func(ctx context.Context, name string, args ...string) *osexec.Cmd

// SayProvider synthesises speech using macOS say and converts to MP3 via ffmpeg.
type SayProvider struct {
	Voice   string
	Rate    int
	execCmd execFunc
}

func (p *SayProvider) Synthesise(ctx context.Context, text, outPath string) (dur int, outErr error) {
	exec := p.execCmd
	if exec == nil {
		exec = osexec.CommandContext
	}

	aiff := outPath + ".aiff"
	defer func() { _ = os.Remove(aiff) }()

	if err := exec(ctx, "say", "-v", p.Voice, "-r", strconv.Itoa(p.Rate), "-o", aiff, text).Run(); err != nil {
		return 0, fmt.Errorf("say: %w", err)
	}
	if err := exec(ctx, "ffmpeg", "-i", aiff, "-codec:a", "libmp3lame", outPath).Run(); err != nil {
		return 0, fmt.Errorf("ffmpeg: %w", err)
	}

	// outPath now exists. If anything below fails, remove it so a retry is not
	// blocked by the stale MP3 (ffmpeg refuses to overwrite without -y).
	defer func() {
		if outErr != nil {
			_ = os.Remove(outPath)
		}
	}()

	out, err := exec(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "csv=p=0",
		outPath).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, fmt.Errorf("parse duration %q: %w", strings.TrimSpace(string(out)), err)
	}
	return int(math.Round(secs)), nil
}
