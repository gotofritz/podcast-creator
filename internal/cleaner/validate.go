package cleaner

import (
	"strings"
)

// MinOutputWords is the minimum word count for a valid cleaning result.
// Word count is input-independent to avoid wrongly rejecting valid output
// on heavily noisy pages where the article body is a small fraction of input.
const MinOutputWords = 50

// validationError is the internal error type returned by Validator.Validate.
// Unexported: callers read Result.FailureReason directly.
type validationError struct {
	Reason ValidationReason
}

func (e *validationError) Error() string {
	return "cleaner: validation failed: " + string(e.Reason)
}

// Validator checks one property of the LLM output.
// Returns &validationError{Reason: ...} on failure, nil on success.
type Validator interface {
	Validate(input, output string) error
}

// NonEmptyValidator rejects blank output.
type NonEmptyValidator struct{}

func (NonEmptyValidator) Validate(_, output string) error {
	if strings.TrimSpace(output) == "" {
		return &validationError{Reason: ValidationEmpty}
	}
	return nil
}

// MinWordsValidator rejects output below a word-count threshold.
// MinWords == 0 uses MinOutputWords.
type MinWordsValidator struct{ MinWords int }

func (v MinWordsValidator) Validate(_, output string) error {
	min := v.MinWords
	if min == 0 {
		min = MinOutputWords
	}
	if len(strings.Fields(output)) < min {
		return &validationError{Reason: ValidationTooShort}
	}
	return nil
}

// UnchangedValidator rejects output identical to the input.
type UnchangedValidator struct{}

func (UnchangedValidator) Validate(input, output string) error {
	if output == input {
		return &validationError{Reason: ValidationUnchanged}
	}
	return nil
}

var defaultPreamblePhrases = []string{
	"here is", "here's", "below is", "below you",
	"sure!", "sure,", "certainly", "of course",
	"i've cleaned", "the following is", "the cleaned",
}

// PreambleValidator rejects output that begins with a conversational preamble.
// Phrases is the case-insensitive prefix list; nil uses the built-in defaults.
// The structural colon heuristic always runs regardless of Phrases.
type PreambleValidator struct{ Phrases []string }

func (v PreambleValidator) Validate(_, output string) error {
	firstLine := ""
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) != "" {
			firstLine = line
			break
		}
	}
	if firstLine == "" {
		return nil
	}

	lower := strings.ToLower(firstLine)

	phrases := v.Phrases
	if phrases == nil {
		phrases = defaultPreamblePhrases
	}
	for _, p := range phrases {
		if strings.HasPrefix(lower, p) {
			return &validationError{Reason: ValidationPreamble}
		}
	}

	// Structural colon heuristic: first line ends with ":" and has < 12 words
	// and does not look like a short title/label.
	trimmed := strings.TrimSpace(firstLine)
	if strings.HasSuffix(trimmed, ":") {
		words := strings.Fields(trimmed)
		if len(words) < 12 && !looksLikeTitle(firstLine) {
			return &validationError{Reason: ValidationPreamble}
		}
	}

	return nil
}

// looksLikeTitle returns true when the line has 3 or fewer words.
func looksLikeTitle(line string) bool {
	return len(strings.Fields(line)) <= 3
}

// defaultValidators returns the standard validation pipeline.
func defaultValidators() []Validator {
	return []Validator{
		NonEmptyValidator{},
		MinWordsValidator{MinWords: MinOutputWords},
		UnchangedValidator{},
		PreambleValidator{},
	}
}

// runValidators executes validators in order and returns the first failure.
func runValidators(validators []Validator, input, output string) error {
	for _, v := range validators {
		if err := v.Validate(input, output); err != nil {
			return err
		}
	}
	return nil
}

// truncateAtParagraph truncates s at the last paragraph break (\n\n) before maxChars.
// Falls back to exactly maxChars when no paragraph break exists within the limit.
// Returns the (possibly truncated) string and whether truncation occurred.
func truncateAtParagraph(s string, maxChars int) (string, bool) {
	if len(s) <= maxChars {
		return s, false
	}
	if idx := strings.LastIndex(s[:maxChars], "\n\n"); idx >= 0 {
		return s[:idx], true
	}
	return s[:maxChars], true
}
