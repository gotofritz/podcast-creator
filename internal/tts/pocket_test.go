package tts

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// errTransport is an http.RoundTripper that always returns an error.
type errTransport struct{ err error }

func (e errTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, e.err
}

// echoCmd returns a Cmd that prints s to stdout and exits 0.
// Used to fake ffprobe output in tests.
func echoCmd(ctx context.Context, s string) *osexec.Cmd {
	return osexec.CommandContext(ctx, "sh", "-c", "echo "+s)
}

// @openspec speech#speech-made
func TestPocketProvider_PostsTextToTTSEndpoint(t *testing.T) {
	var gotMethod, gotPath, gotContentType, gotText string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotText = r.FormValue("text")
		if _, err := w.Write([]byte("fake audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "3.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "Hello world.", filepath.Join(dir, "out.mp3")); err != nil {
		t.Fatal(err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("method: got %q, want POST", gotMethod)
	}
	if gotPath != "/tts" {
		t.Errorf("path: got %q, want /tts", gotPath)
	}
	if gotContentType != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type: got %q, want application/x-www-form-urlencoded", gotContentType)
	}
	if gotText != "Hello world." {
		t.Errorf("form text: got %q, want %q", gotText, "Hello world.")
	}
}

// @openspec speech#slash-at-the-end
func TestPocketProvider_TrailingSlashInBaseURLSendsCorrectPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	p := &PocketProvider{
		BaseURL: srv.URL + "/", // trailing slash
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "3.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "text", filepath.Join(t.TempDir(), "out.mp3")); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/tts" {
		t.Errorf("path: got %q, want /tts (trailing slash in BaseURL must not produce //tts)", gotPath)
	}
}

// @openspec speech#speech-made
func TestPocketProvider_WritesResponseBodyToOutPath(t *testing.T) {
	audioData := []byte("fake mp3 audio bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write(audioData); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "5.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "text", outPath); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(audioData) {
		t.Errorf("outPath content: got %q, want %q", data, audioData)
	}
}

// @openspec speech#speech-made
func TestPocketProvider_ReturnsDuration(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "125.7")
		},
	}

	dur, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	if dur != 126 { // math.Round(125.7)
		t.Errorf("expected 126, got %d", dur)
	}
}

// TestPocketProvider_DefaultClientAppliesTimeout verifies that when httpClient
// is nil (production path), Synthesise uses an http.Client with a configured
// timeout rather than http.DefaultClient (which has none). A stalled server
// would otherwise hang podcast generate/all indefinitely.
// The test sets Timeout to 50 ms and uses a server that never responds; it
// expects a return well under 2 s. A context with a 5 s deadline acts as a
// safety net so the test never hangs regardless of the fix's state.
func TestPocketProvider_DefaultClientAppliesTimeout(t *testing.T) {
	blocked := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-blocked // never responds until test cleanup
	}))
	t.Cleanup(func() {
		close(blocked)
		srv.Close()
	})

	p := &PocketProvider{
		BaseURL: srv.URL,
		Timeout: 50 * time.Millisecond,
		// httpClient intentionally nil — exercises the default-client path
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			return osexec.CommandContext(ctx, "cat")
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	_, err := p.Synthesise(ctx, "text", filepath.Join(t.TempDir(), "out.mp3"))
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected error from blocking server, got nil")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("Synthesise blocked for %v — provider timeout not applied (expected < 500ms)", elapsed)
	}
}

// @openspec speech#server-fails
func TestPocketProvider_HTTPRequestError(t *testing.T) {
	p := &PocketProvider{
		BaseURL: "http://127.0.0.1:1",
		httpClient: &http.Client{
			Transport: errTransport{err: errors.New("connection refused")},
		},
	}

	dir := t.TempDir()
	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error for HTTP failure, got nil")
	}
	if !strings.Contains(err.Error(), "tts request:") {
		t.Errorf("error should contain 'tts request:', got %v", err)
	}
}

// @openspec speech#server-fails
func TestPocketProvider_NonOKStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	dir := t.TempDir()
	p := &PocketProvider{BaseURL: srv.URL}
	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error for non-OK status, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should mention status 500, got %v", err)
	}
}

// @openspec speech#server-fails
func TestPocketProvider_NonOKStatusIncludesBody(t *testing.T) {
	// The response body (e.g. FastAPI 422 JSON) must appear in the error so
	// the caller can diagnose what the server rejected.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		if _, err := w.Write([]byte(`{"detail":"text too long"}`)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	p := &PocketProvider{BaseURL: srv.URL}
	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error for 422, got nil")
	}
	if !strings.Contains(err.Error(), "text too long") {
		t.Errorf("error should include response body, got: %v", err)
	}
}

// @openspec speech#length-not-measured
func TestPocketProvider_FFprobeFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat") // pass WAV through as fake MP3
			}
			return osexec.CommandContext(ctx, "false") // ffprobe fails
		},
	}

	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error when ffprobe fails, got nil")
	}
	if !strings.HasPrefix(err.Error(), "ffprobe:") {
		t.Errorf("error should start with 'ffprobe:', got %v", err)
	}
}

// @openspec speech#conversion-fails
func TestPocketProvider_FFmpegFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "false") // conversion fails
			}
			return echoCmd(ctx, "3.0")
		},
	}

	_, err := p.Synthesise(context.Background(), "text", filepath.Join(dir, "out.mp3"))
	if err == nil {
		t.Fatal("expected error when ffmpeg fails, got nil")
	}
	if !strings.HasPrefix(err.Error(), "ffmpeg convert:") {
		t.Errorf("error should start with 'ffmpeg convert:', got: %v", err)
	}
}

// @openspec speech#length-not-measured
func TestPocketProvider_CleanupOnFFprobeFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")

	probeAttempt := 0
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			probeAttempt++
			if probeAttempt == 1 {
				return osexec.CommandContext(ctx, "false")
			}
			return echoCmd(ctx, "3.5")
		},
	}

	// First call: ffprobe fails → outPath must be removed.
	if _, err := p.Synthesise(context.Background(), "text", outPath); err == nil {
		t.Fatal("expected error on first call, got nil")
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("outPath must be removed after ffprobe failure so a retry is not blocked")
	}

	// Second call: no stale file, ffprobe succeeds → must not fail.
	if _, err := p.Synthesise(context.Background(), "text", outPath); err != nil {
		t.Fatalf("retry returned unexpected error: %v", err)
	}
}

// TestPocketProvider_OutputMode verifies that the synthesised MP3 has mode 0644.
// os.CreateTemp creates files with mode 0600; without an explicit Chmod the
// final file inherits the restricted mode.
func TestPocketProvider_OutputMode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.mp3")
	p := &PocketProvider{
		BaseURL: srv.URL,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "3.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "text", outPath); err != nil {
		t.Fatal(err)
	}

	fi, err := os.Stat(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0644 {
		t.Errorf("MP3 mode = %04o, want 0644", got)
	}
}

// @openspec speech#verbose
func TestPocketProvider_VerboseLogsRequestLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	var buf bytes.Buffer
	p := &PocketProvider{
		BaseURL: srv.URL,
		Log:     &buf,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "3.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "hello world", filepath.Join(t.TempDir(), "out.mp3")); err != nil {
		t.Fatal(err)
	}

	got := buf.String()
	if !strings.Contains(got, "POST") {
		t.Errorf("log should mention POST, got: %q", got)
	}
	if !strings.Contains(got, "/tts") {
		t.Errorf("log should mention /tts, got: %q", got)
	}
	if !strings.Contains(got, "11") { // len("hello world") == 11
		t.Errorf("log should mention text length 11, got: %q", got)
	}
}

// @openspec speech#verbose
func TestPocketProvider_VerboseLogsResponseStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("audio")); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	var buf bytes.Buffer
	p := &PocketProvider{
		BaseURL: srv.URL,
		Log:     &buf,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "3.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "text", filepath.Join(t.TempDir(), "out.mp3")); err != nil {
		t.Fatal(err)
	}

	got := buf.String()
	if !strings.Contains(got, "200") {
		t.Errorf("log should mention response status 200, got: %q", got)
	}
}

// @openspec speech#verbose
func TestPocketProvider_VerboseLogsBytesReceived(t *testing.T) {
	// cat passes the 1024 WAV bytes through unchanged, so the MP3 output is
	// also 1024 bytes — that size should appear in the verbose log.
	audioData := bytes.Repeat([]byte("x"), 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write(audioData); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	var buf bytes.Buffer
	p := &PocketProvider{
		BaseURL: srv.URL,
		Log:     &buf,
		execCmd: func(ctx context.Context, name string, args ...string) *osexec.Cmd {
			if name == "ffmpeg" {
				return osexec.CommandContext(ctx, "cat")
			}
			return echoCmd(ctx, "3.0")
		},
	}

	if _, err := p.Synthesise(context.Background(), "text", filepath.Join(t.TempDir(), "out.mp3")); err != nil {
		t.Fatal(err)
	}

	got := buf.String()
	if !strings.Contains(got, "1024") {
		t.Errorf("log should mention 1024 bytes (MP3 output size), got: %q", got)
	}
}
