package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	osexec "os/exec"
	"strconv"
	"strings"
)

type execFunc func(ctx context.Context, name string, args ...string) *osexec.Cmd

// PocketProvider synthesises speech via a running pocket-tts HTTP server.
type PocketProvider struct {
	BaseURL    string
	httpClient *http.Client
	execCmd    execFunc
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

	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return 0, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/tts", bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("tts request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(resp.Body)
		return 0, fmt.Errorf("tts server: status %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	audio, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("read response: %w", err)
	}

	if err := os.WriteFile(outPath, audio, 0644); err != nil {
		return 0, fmt.Errorf("write audio: %w", err)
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
