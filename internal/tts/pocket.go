package tts

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type execFunc func(ctx context.Context, name string, args ...string) *osexec.Cmd

// defaultTTSTimeout is applied to the http.Client when no explicit Timeout is
// set. It is long enough for any reasonable article but prevents a stalled
// server from hanging the process indefinitely.
const defaultTTSTimeout = 10 * time.Minute

// PocketProvider synthesises speech via a running pocket-tts HTTP server.
type PocketProvider struct {
	BaseURL    string
	Log        io.Writer     // nil = silent; set to os.Stderr for verbose progress
	Timeout    time.Duration // HTTP timeout; 0 uses defaultTTSTimeout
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
		timeout := p.Timeout
		if timeout <= 0 {
			timeout = defaultTTSTimeout
		}
		client = &http.Client{Timeout: timeout}
	}
	exec := p.execCmd
	if exec == nil {
		exec = osexec.CommandContext
	}

	form := url.Values{}
	form.Set("text", text)
	encoded := strings.NewReader(form.Encode())

	endpoint, err := url.JoinPath(p.BaseURL, "tts")
	if err != nil {
		return 0, fmt.Errorf("build tts URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, encoded)
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	p.logf("→ POST %s (%d chars)", endpoint, len(text))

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

	// Stream resp.Body directly into ffmpeg stdin; write MP3 output to a temp
	// file in the same directory as outPath so the final rename is atomic.
	tmp, err := os.CreateTemp(filepath.Dir(outPath), ".tts-*.mp3")
	if err != nil {
		return 0, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()

	ffmpegCmd := exec(ctx, "ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-y", "-i", "pipe:0",
		"-f", "mp3", "pipe:1",
	)
	ffmpegCmd.Stdin = resp.Body
	ffmpegCmd.Stdout = tmp

	runErr := ffmpegCmd.Run()
	fi, _ := tmp.Stat()
	// Close must be checked before Rename: a write failure that only surfaces
	// on flush (e.g. ENOSPC) is reported here, not by ffmpegCmd.Run(). Renaming
	// a partially-written temp file would silently corrupt the MP3.
	closeErr := tmp.Close()
	if runErr != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("ffmpeg convert: %w", runErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("close temp mp3: %w", closeErr)
	}

	if fi != nil {
		p.logf("← %d bytes MP3", fi.Size())
	}

	if err := os.Chmod(tmpPath, 0644); err != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("chmod temp mp3: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("rename mp3: %w", err)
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
