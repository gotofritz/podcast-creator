package cleaner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultSystemPrompt is the English instruction used when Config.SystemPrompt is empty.
const DefaultSystemPrompt = `Your task is extraction, not rewriting.

The user will provide a markdown document clipped from a web page. It may
contain navigation links, social sharing buttons, comment sections, footers,
advertisements, and other page chrome that is not part of the article body.

Rules:
1. Preserve the original wording exactly.
2. Remove only non-article content: navigation, menus, footers, ads, sharing
   buttons, comment sections, and repeated boilerplate.
3. Do not summarize, paraphrase, explain, or reformat.
4. Preserve markdown headings, lists, blockquotes, and paragraphs that belong
   to the article.
5. Output only the cleaned markdown. Do not add preamble, commentary, or
   any text that was not in the original article.`

// LLMCleaner POSTs to an OpenAI-compatible /v1/chat/completions endpoint.
// Constructed via New; has no exported fields.
type LLMCleaner struct {
	cfg Config
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Stream   bool          `json:"stream"`
	Messages []chatMessage `json:"messages"`
}

type chatResponse struct {
	Choices []chatChoice `json:"choices"`
}

type chatChoice struct {
	Message *chatMessage `json:"message"`
}

// httpStatusError carries a non-2xx HTTP status code.
type httpStatusError struct {
	statusCode int
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("HTTP %d", e.statusCode)
}

func (l *LLMCleaner) Clean(ctx context.Context, markdown string) (Result, error) {
	start := time.Now()
	reqID := start.UnixNano()

	maxChars := l.cfg.MaxInputChars
	if maxChars == 0 {
		maxChars = DefaultMaxInputChars
	}
	input, truncated := truncateAtParagraph(markdown, maxChars)
	if truncated {
		l.logf("cleaner[%d]: input truncated original=%d truncated=%d\n", reqID, len(markdown), len(input))
	}

	validators := l.cfg.Validators
	if len(validators) == 0 {
		validators = defaultValidators()
	}

	timeout := l.cfg.TimeoutSecs
	if timeout == 0 {
		timeout = 60
	}
	client := &http.Client{Timeout: time.Duration(timeout) * time.Second}

	var lastErr error
	var attempts int
	for i := 0; i < 2; i++ {
		attempts = i + 1
		l.logf("→ cleaner[%d]: attempt=%d input=%d chars\n", reqID, attempts, len(input))

		output, err := l.doRequest(ctx, client, reqID, input)
		if err != nil {
			// Propagate only when the caller's context is done; Client.Timeout
			// also wraps context.DeadlineExceeded but ctx.Err() stays nil.
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			var hse *httpStatusError
			if errors.As(err, &hse) && hse.statusCode >= 400 && hse.statusCode < 500 {
				l.logf("cleaner[%d]: 4xx status=%d, no retry\n", reqID, hse.statusCode)
				lastErr = err
				break
			}
			l.logf("cleaner[%d]: request error=%v attempt=%d\n", reqID, err, attempts)
			lastErr = err
			continue
		}

		if verr := runValidators(validators, markdown, output); verr != nil {
			var ve *validationError
			errors.As(verr, &ve)
			l.logf("cleaner[%d]: validation failed reason=%s attempt=%d\n", reqID, ve.Reason, attempts)
			lastErr = verr
			continue
		}

		return Result{
			Output:     output,
			Truncated:  truncated,
			RetryCount: i,
			Duration:   time.Since(start),
		}, nil
	}

	var ve *validationError
	var reason ValidationReason
	if errors.As(lastErr, &ve) {
		reason = ve.Reason
	}
	l.logf("cleaner[%d]: fallback reason=%s\n", reqID, reason)
	return Result{
		Output:        markdown,
		Truncated:     truncated,
		UsedFallback:  true,
		FailureReason: reason,
		RetryCount:    attempts - 1,
		Duration:      time.Since(start),
	}, nil
}

func (l *LLMCleaner) doRequest(ctx context.Context, client *http.Client, reqID int64, input string) (string, error) {
	prompt := l.cfg.SystemPrompt
	if prompt == "" {
		prompt = DefaultSystemPrompt
	}
	model := l.cfg.Model
	if model == "" {
		model = "default"
	}

	body := chatRequest{
		Model:  model,
		Stream: false,
		Messages: []chatMessage{
			{Role: "system", Content: prompt},
			{Role: "user", Content: input},
		},
	}

	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	url := l.cfg.Endpoint + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	l.logf("← cleaner[%d]: status=%d size=%d\n", reqID, resp.StatusCode, len(respBody))

	if resp.StatusCode != http.StatusOK {
		return "", &httpStatusError{statusCode: resp.StatusCode}
	}

	var chatResp chatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return "", fmt.Errorf("parse response: %w", err)
	}
	if chatResp.Choices == nil {
		return "", fmt.Errorf("response has null choices")
	}
	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("response has empty choices")
	}
	if chatResp.Choices[0].Message == nil {
		return "", fmt.Errorf("response choices[0].message is null")
	}

	return strings.TrimSpace(chatResp.Choices[0].Message.Content), nil
}

func (l *LLMCleaner) logf(format string, args ...any) {
	if l.cfg.Log != nil {
		_, _ = fmt.Fprintf(l.cfg.Log, format, args...)
	}
}
