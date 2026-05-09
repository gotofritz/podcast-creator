package cleaner

import (
	"context"
	"io"
	"time"
)

// ValidationReason identifies which sanity check caused a cleaning fallback.
// String values appear verbatim in logs and metric tags.
type ValidationReason string

const (
	ValidationEmpty     ValidationReason = "empty"
	ValidationTooShort  ValidationReason = "too_short"
	ValidationUnchanged ValidationReason = "unchanged"
	ValidationPreamble  ValidationReason = "preamble"
)

// DefaultMaxInputChars is the character limit applied to input before sending
// to the LLM. Truncation occurs at the last paragraph break before this limit.
// Override via Config.MaxInputChars.
const DefaultMaxInputChars = 120_000

// Result carries structured metadata about a cleaning attempt.
// Output is always a usable string: either the cleaned article body, or the
// original input when the cleaner fell back. error from Clean is reserved for
// unrecoverable failures (context cancellation); all degraded-but-usable
// outcomes are signalled via the Result fields, not via error.
type Result struct {
	Output        string
	Truncated     bool             // true when input was truncated before sending
	UsedFallback  bool             // true when the original input was returned
	FailureReason ValidationReason // non-zero when UsedFallback && a sanity check triggered it
	RetryCount    int              // retries beyond the first attempt
	Duration      time.Duration    // wall time for the entire Clean call
}

// Cleaner removes noise from a web-clipped markdown article.
type Cleaner interface {
	Clean(ctx context.Context, markdown string) (Result, error)
}

// Config holds all parameters needed to construct a Cleaner.
// Passed as a plain struct so the package has no Viper dependency.
// All configuration — including logging — is fixed at construction.
type Config struct {
	Endpoint      string // e.g. "http://localhost:8080"
	Model         string // required for Ollama; ignored by llama-server
	TimeoutSecs   int
	MaxInputChars int         // 0 = use DefaultMaxInputChars
	Log           io.Writer   // nil = silent; set to os.Stderr for --verbose
	Validators    []Validator // nil = use defaultValidators()
	SystemPrompt  string      // empty = use DefaultSystemPrompt (English)
}

// New returns an LLMCleaner when cfg.Endpoint is non-empty,
// otherwise a NoOpCleaner.
func New(cfg Config) Cleaner {
	if cfg.Endpoint == "" {
		return NoOpCleaner{}
	}
	return &LLMCleaner{cfg: cfg}
}
