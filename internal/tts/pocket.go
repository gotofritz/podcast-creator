package tts

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	osexec "os/exec"
	"strconv"
	"strings"
)

type execFunc func(ctx context.Context, name string, args ...string) *osexec.Cmd

// PocketProvider synthesises speech via a running pocket-tts HTTP server.
type PocketProvider struct {
	BaseURL    string
	Log        io.Writer // nil = silent; set to os.Stderr for verbose progress
	httpClient *http.Client
	execCmd    execFunc
}

// logf writes a formatted line to p.Log when it is non-nil.
func (p *PocketProvider) logf(format string, args ...any) {
	if p.Log != nil {
		fmt.Fprintf(p.Log, format+"\n", args...) //nolint:errcheck
	}
}

// Synthesise posts text to the pocket-tts server, writes the returned audio
// to outPath, and returns the duration in whole seconds via ffprobe.
func (p *PocketProvider) Synthesise(ctx context.Context, text, outPath string) (dur int, outErr error) {
	client := p.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	exec := p.execCmd
	if exec == nil {
		exec = osexec.CommandContext
	}

	form := url.Values{}
	form.Set("text", text)
	encoded := strings.NewReader(form.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/tts", encoded)
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	p.logf("→ POST %s/tts (%d chars)", p.BaseURL, len(text))

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("tts request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	p.logf("← %s", resp.Status)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(resp.Body)
		return 0, fmt.Errorf("tts server: status %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	wavData, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("read response: %w", err)
	}
	p.logf("← %d bytes received (WAV)", len(wavData))

	ffmpegCmd := exec(ctx, "ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-y", "-i", "pipe:0",
		"-f", "mp3", "pipe:1",
	)
	ffmpegCmd.Stdin = bytes.NewReader(wavData)
	mp3Data, err := ffmpegCmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffmpeg convert: %w", err)
	}

	if err := os.WriteFile(outPath, mp3Data, 0644); err != nil {
		return 0, fmt.Errorf("write mp3: %w", err)
	}

	// outPath now exists; remove it on any subsequent failure so a retry is
	// not blocked by a stale MP3.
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
