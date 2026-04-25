package tts

import (
	"context"
	"fmt"
	"os"
	osexec "os/exec"
	"strconv"
)

type execFunc func(ctx context.Context, name string, args ...string) *osexec.Cmd

// SayProvider synthesises speech using macOS say and converts to MP3 via ffmpeg.
type SayProvider struct {
	Voice   string
	Rate    int
	execCmd execFunc
}

func (p *SayProvider) Synthesise(ctx context.Context, text, outPath string) error {
	exec := p.execCmd
	if exec == nil {
		exec = osexec.CommandContext
	}

	aiff := outPath + ".aiff"
	defer func() { _ = os.Remove(aiff) }()

	if err := exec(ctx, "say", "-v", p.Voice, "-r", strconv.Itoa(p.Rate), "-o", aiff, text).Run(); err != nil {
		return fmt.Errorf("say: %w", err)
	}
	if err := exec(ctx, "ffmpeg", "-i", aiff, "-codec:a", "libmp3lame", outPath).Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}
