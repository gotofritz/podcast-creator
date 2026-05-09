package cleaner

import "context"

// LLMCleaner POSTs to an OpenAI-compatible /v1/chat/completions endpoint.
// Constructed via New; has no exported fields.
type LLMCleaner struct {
	cfg Config
}

// Clean is implemented in full in Task B; stub satisfies the Cleaner interface.
func (l *LLMCleaner) Clean(_ context.Context, markdown string) (Result, error) {
	return Result{Output: markdown}, nil
}
