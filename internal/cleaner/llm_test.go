package cleaner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---- helpers ----

func okBody(content string) string {
	b, _ := json.Marshal(content)
	return fmt.Sprintf(`{"choices":[{"message":{"content":%s}}]}`, b)
}

// sequentialServer returns responses in order; blocks on a channel when block != nil.
func sequentialServer(t *testing.T, responses []struct {
	code int
	body string
}) (srv *httptest.Server, reqCount func() int) {
	t.Helper()
	var count int
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idx := count
		count++
		if idx >= len(responses) {
			http.Error(w, "unexpected request", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(responses[idx].code)
		_, _ = fmt.Fprint(w, responses[idx].body)
	}))
	t.Cleanup(srv.Close)
	return srv, func() int { return count }
}

func happyServer(t *testing.T, content string) *httptest.Server {
	t.Helper()
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, okBody(content)},
		{http.StatusOK, okBody(content)},
	})
	return srv
}

func cleanerFor(t *testing.T, srv *httptest.Server, overrides ...func(*Config)) *LLMCleaner {
	t.Helper()
	cfg := Config{Endpoint: srv.URL}
	for _, fn := range overrides {
		fn(&cfg)
	}
	c := New(cfg)
	lc, ok := c.(*LLMCleaner)
	if !ok {
		t.Fatalf("New returned %T, want *LLMCleaner", c)
	}
	return lc
}

// sufficientOutput returns a string with enough words to pass MinWordsValidator.
func sufficientOutput() string { return strings.Repeat("word ", 60) }

// ---- happy path ----

func TestLLMCleaner_happyPath(t *testing.T) {
	cleaned := sufficientOutput() + "extra"
	srv := happyServer(t, cleaned)
	c := cleanerFor(t, srv)

	result, err := c.Clean(context.Background(), "raw input here")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Output != strings.TrimSpace(cleaned) {
		t.Errorf("Output = %q, want %q", result.Output, strings.TrimSpace(cleaned))
	}
	if result.UsedFallback {
		t.Error("UsedFallback should be false")
	}
	if result.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0", result.RetryCount)
	}
	if result.Duration == 0 {
		t.Error("Duration should be > 0")
	}
}

func TestLLMCleaner_whitespaceStrippedFromContent(t *testing.T) {
	content := "  \n" + sufficientOutput() + "\n  "
	srv := happyServer(t, content)
	c := cleanerFor(t, srv)

	result, err := c.Clean(context.Background(), "raw")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.HasPrefix(result.Output, " ") || strings.HasSuffix(result.Output, " ") {
		t.Errorf("Output has surrounding whitespace: %q", result.Output)
	}
}

// ---- fallback cases ----

func TestLLMCleaner_5xxBothAttempts_fallback(t *testing.T) {
	srv, count := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusInternalServerError, "err"},
		{http.StatusInternalServerError, "err"},
	})
	c := cleanerFor(t, srv)

	input := "original"
	result, err := c.Clean(context.Background(), input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
	if result.Output != input {
		t.Errorf("Output = %q, want %q", result.Output, input)
	}
	if result.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", result.RetryCount)
	}
	if count() != 2 {
		t.Errorf("server hit %d times, want 2", count())
	}
}

func TestLLMCleaner_malformedJSON_fallback(t *testing.T) {
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, "not json{{"},
		{http.StatusOK, "not json{{"},
	})
	c := cleanerFor(t, srv)

	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
}

func TestLLMCleaner_nullChoices_fallback(t *testing.T) {
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, `{"choices":null}`},
		{http.StatusOK, `{"choices":null}`},
	})
	c := cleanerFor(t, srv)
	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
}

func TestLLMCleaner_emptyChoices_fallback(t *testing.T) {
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, `{"choices":[]}`},
		{http.StatusOK, `{"choices":[]}`},
	})
	c := cleanerFor(t, srv)
	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
}

func TestLLMCleaner_nullMessage_fallback(t *testing.T) {
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, `{"choices":[{"message":null}]}`},
		{http.StatusOK, `{"choices":[{"message":null}]}`},
	})
	c := cleanerFor(t, srv)
	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
}

func TestLLMCleaner_emptyContent_validationEmpty(t *testing.T) {
	// Empty string content passes response parsing but fails NonEmptyValidator.
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, `{"choices":[{"message":{"content":""}}]}`},
		{http.StatusOK, `{"choices":[{"message":{"content":""}}]}`},
	})
	c := cleanerFor(t, srv)
	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
	if result.FailureReason != ValidationEmpty {
		t.Errorf("FailureReason = %q, want %q", result.FailureReason, ValidationEmpty)
	}
}

// ---- retry behaviour ----

func TestLLMCleaner_5xxFirstThenSuccess_retryCount1(t *testing.T) {
	cleaned := sufficientOutput()
	srv, count := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusInternalServerError, "err"},
		{http.StatusOK, okBody(cleaned)},
	})
	c := cleanerFor(t, srv)

	result, err := c.Clean(context.Background(), "raw")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.UsedFallback {
		t.Error("expected UsedFallback=false")
	}
	if result.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", result.RetryCount)
	}
	if count() != 2 {
		t.Errorf("server hit %d times, want 2", count())
	}
}

func TestLLMCleaner_400_immediateFallback_noRetry(t *testing.T) {
	srv, count := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusBadRequest, "bad request"},
		{http.StatusBadRequest, "bad request"},
	})
	c := cleanerFor(t, srv)

	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
	if count() != 1 {
		t.Errorf("server hit %d times, want 1 (no retry on 4xx)", count())
	}
}

func TestLLMCleaner_404_immediateFallback_noRetry(t *testing.T) {
	srv, count := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusNotFound, "not found"},
	})
	c := cleanerFor(t, srv)

	result, err := c.Clean(context.Background(), "original")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
	if count() != 1 {
		t.Errorf("server hit %d times, want 1", count())
	}
}

// ---- context and timeout ----

func TestLLMCleaner_contextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, TimeoutSecs: 10}}

	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	result, err := c.Clean(ctx, "input")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got err=%v result=%+v", err, result)
	}
	if result.Output != "" {
		t.Errorf("expected empty Result on cancellation, got Output=%q", result.Output)
	}
}

func TestLLMCleaner_clientTimeout_fallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(3 * time.Second) // longer than TimeoutSecs
	}))
	defer srv.Close()

	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, TimeoutSecs: 1}}
	start := time.Now()
	result, err := c.Clean(context.Background(), "input")
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true after timeout")
	}
	if elapsed < time.Second {
		t.Errorf("elapsed %v < 1s, timeout not applied", elapsed)
	}
}

func TestLLMCleaner_timeoutZero_defaults60(t *testing.T) {
	// TimeoutSecs=0 must not panic or use zero timeout; verify Clean completes normally.
	srv := happyServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, TimeoutSecs: 0}}
	_, err := c.Clean(context.Background(), "input")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ---- request shape ----

func capturingServer(t *testing.T, content string) (srv *httptest.Server, getBody func() chatRequest) {
	t.Helper()
	var captured chatRequest
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		_, _ = fmt.Fprint(w, okBody(content))
	}))
	t.Cleanup(srv.Close)
	return srv, func() chatRequest { return captured }
}

func TestLLMCleaner_emptyModel_sendsDefault(t *testing.T) {
	srv, getBody := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, Model: ""}}
	_, _ = c.Clean(context.Background(), "input")
	if getBody().Model != "default" {
		t.Errorf("Model = %q, want %q", getBody().Model, "default")
	}
}

func TestLLMCleaner_customModel_sent(t *testing.T) {
	srv, getBody := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, Model: "llama3"}}
	_, _ = c.Clean(context.Background(), "input")
	if getBody().Model != "llama3" {
		t.Errorf("Model = %q, want %q", getBody().Model, "llama3")
	}
}

func TestLLMCleaner_streamAlwaysFalse(t *testing.T) {
	srv, getBody := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL}}
	_, _ = c.Clean(context.Background(), "input")
	if getBody().Stream {
		t.Error("Stream should be false")
	}
}

func TestLLMCleaner_emptySystemPrompt_usesDefault(t *testing.T) {
	srv, getBody := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, SystemPrompt: ""}}
	_, _ = c.Clean(context.Background(), "input")
	msgs := getBody().Messages
	if len(msgs) == 0 || msgs[0].Content != DefaultSystemPrompt {
		t.Errorf("system message = %q, want DefaultSystemPrompt", msgs[0].Content)
	}
}

func TestLLMCleaner_customSystemPrompt_used(t *testing.T) {
	srv, getBody := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, SystemPrompt: "custom prompt"}}
	_, _ = c.Clean(context.Background(), "input")
	msgs := getBody().Messages
	if len(msgs) == 0 || msgs[0].Content != "custom prompt" {
		t.Errorf("system message = %q, want %q", msgs[0].Content, "custom prompt")
	}
}

// ---- logging ----

func TestLLMCleaner_logging_bufferReceivesOutput(t *testing.T) {
	var buf bytes.Buffer
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusInternalServerError, "err"},
		{http.StatusOK, okBody(sufficientOutput())},
	})
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, Log: &buf}}
	_, _ = c.Clean(context.Background(), "input")
	if buf.Len() == 0 {
		t.Error("expected log output, got none")
	}
}

// ---- duration ----

func TestLLMCleaner_durationPositive_onSuccess(t *testing.T) {
	srv := happyServer(t, sufficientOutput())
	c := cleanerFor(t, srv)
	result, _ := c.Clean(context.Background(), "input")
	if result.Duration <= 0 {
		t.Errorf("Duration = %v, want > 0", result.Duration)
	}
}

func TestLLMCleaner_durationPositive_onFallback(t *testing.T) {
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusInternalServerError, "err"},
		{http.StatusInternalServerError, "err"},
	})
	c := cleanerFor(t, srv)
	result, _ := c.Clean(context.Background(), "input")
	if result.Duration <= 0 {
		t.Errorf("Duration = %v, want > 0", result.Duration)
	}
}

// ---- truncation ----

func TestLLMCleaner_inputShorterThanMax_notTruncated(t *testing.T) {
	srv, getBody := capturingServer(t, sufficientOutput())
	input := "short input"
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, MaxInputChars: 1000}}
	result, _ := c.Clean(context.Background(), input)
	if result.Truncated {
		t.Error("Truncated should be false")
	}
	userMsg := getBody().Messages[1].Content
	if userMsg != input {
		t.Errorf("request body has %q, want full input %q", userMsg, input)
	}
}

func TestLLMCleaner_inputLongerThanMax_truncatedAtParagraph(t *testing.T) {
	// Build input: two paragraphs; first fits within limit, second does not.
	first := strings.Repeat("a", 50)
	second := strings.Repeat("b", 50)
	input := first + "\n\n" + second // total 104 chars; set max=60 (after first para)
	srv, getBody := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, MaxInputChars: 60}}
	result, _ := c.Clean(context.Background(), input)
	if !result.Truncated {
		t.Error("expected Truncated=true")
	}
	userMsg := getBody().Messages[1].Content
	if userMsg != first {
		t.Errorf("request body = %q, want %q", userMsg, first)
	}
}

func TestLLMCleaner_maxInputCharsZero_usesDefault(t *testing.T) {
	// Input just over DefaultMaxInputChars; MaxInputChars=0 should trigger truncation.
	input := strings.Repeat("x", DefaultMaxInputChars+1)
	srv, _ := capturingServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, MaxInputChars: 0}}
	result, _ := c.Clean(context.Background(), input)
	if !result.Truncated {
		t.Error("expected Truncated=true when input exceeds DefaultMaxInputChars")
	}
}

func TestLLMCleaner_truncatedInput_happyPath_truncatedTrue(t *testing.T) {
	first := strings.Repeat("a", 50)
	second := strings.Repeat("b", 50)
	input := first + "\n\n" + second
	srv := happyServer(t, sufficientOutput())
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, MaxInputChars: 60}}
	result, err := c.Clean(context.Background(), input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Truncated {
		t.Error("expected Truncated=true")
	}
	if result.UsedFallback {
		t.Error("expected UsedFallback=false")
	}
}

func TestLLMCleaner_truncatedInput_validationFails_bothFlagsSet(t *testing.T) {
	first := strings.Repeat("a", 50)
	second := strings.Repeat("b", 50)
	input := first + "\n\n" + second
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusInternalServerError, "err"},
		{http.StatusInternalServerError, "err"},
	})
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, MaxInputChars: 60}}
	result, _ := c.Clean(context.Background(), input)
	if !result.Truncated {
		t.Error("expected Truncated=true")
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true")
	}
}

// ---- custom validators ----

func TestLLMCleaner_customValidators_used(t *testing.T) {
	srv := happyServer(t, sufficientOutput())
	alwaysFail := validatorFunc(func(_, _ string) error {
		return &validationError{Reason: ValidationPreamble}
	})
	c := &LLMCleaner{cfg: Config{
		Endpoint:   srv.URL,
		Validators: []Validator{alwaysFail},
	}}
	result, err := c.Clean(context.Background(), "input")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.UsedFallback {
		t.Error("expected UsedFallback=true from custom validator")
	}
	if result.FailureReason != ValidationPreamble {
		t.Errorf("FailureReason = %q, want %q", result.FailureReason, ValidationPreamble)
	}
}

func TestLLMCleaner_nilValidators_usesDefault(t *testing.T) {
	// Default pipeline includes NonEmptyValidator. Empty content triggers it.
	srv, _ := sequentialServer(t, []struct {
		code int
		body string
	}{
		{http.StatusOK, `{"choices":[{"message":{"content":""}}]}`},
		{http.StatusOK, `{"choices":[{"message":{"content":""}}]}`},
	})
	c := &LLMCleaner{cfg: Config{Endpoint: srv.URL, Validators: nil}}
	result, _ := c.Clean(context.Background(), "original")
	if result.FailureReason != ValidationEmpty {
		t.Errorf("FailureReason = %q, want %q", result.FailureReason, ValidationEmpty)
	}
}
