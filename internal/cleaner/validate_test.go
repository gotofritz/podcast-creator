package cleaner

import (
	"errors"
	"strings"
	"testing"
)

// ---- truncateAtParagraph ----

func TestTruncateAtParagraph_shorterThanLimit(t *testing.T) {
	s := "hello world"
	out, cut := truncateAtParagraph(s, 100)
	if cut {
		t.Error("expected cut=false")
	}
	if out != s {
		t.Errorf("got %q, want %q", out, s)
	}
}

func TestTruncateAtParagraph_exactlyAtLimit(t *testing.T) {
	s := "hello"
	out, cut := truncateAtParagraph(s, 5)
	if cut {
		t.Error("expected cut=false")
	}
	if out != s {
		t.Errorf("got %q, want %q", out, s)
	}
}

func TestTruncateAtParagraph_overLimitWithParagraphBreak(t *testing.T) {
	s := "first para\n\nsecond para\n\nthird para"
	// limit=24 covers "first para\n\nsecond para" (23 chars); last \n\n before 24 is at index 10
	out, cut := truncateAtParagraph(s, 24)
	if !cut {
		t.Error("expected cut=true")
	}
	if out != "first para" {
		t.Errorf("got %q, want %q", out, "first para")
	}
}

func TestTruncateAtParagraph_overLimitParagraphBreakOnlyAfterLimit(t *testing.T) {
	s := "abcdefghij\n\nmore text"
	// limit=5; \n\n at index 10, which is after limit
	out, cut := truncateAtParagraph(s, 5)
	if !cut {
		t.Error("expected cut=true")
	}
	if out != "abcde" {
		t.Errorf("got %q, want %q", out, "abcde")
	}
}

func TestTruncateAtParagraph_overLimitNoParagraphBreak(t *testing.T) {
	s := "abcdefghijklmnop"
	out, cut := truncateAtParagraph(s, 5)
	if !cut {
		t.Error("expected cut=true")
	}
	if out != "abcde" {
		t.Errorf("got %q, want %q", out, "abcde")
	}
}

func TestTruncateAtParagraph_multipleParagraphBreaks_usesLast(t *testing.T) {
	// "aa\n\nbb\n\ncc___" — two \n\n at indices 2 and 6, limit=12 covers both
	s := "aa\n\nbb\n\ncc___extra"
	out, cut := truncateAtParagraph(s, 12)
	if !cut {
		t.Error("expected cut=true")
	}
	// last \n\n before 12 is at index 6; cut result = s[:6] = "aa\n\nbb"
	if out != "aa\n\nbb" {
		t.Errorf("got %q, want %q", out, "aa\n\nbb")
	}
}

// ---- NonEmptyValidator ----

func TestNonEmptyValidator_emptyOutput(t *testing.T) {
	var ve *validationError
	err := NonEmptyValidator{}.Validate("input", "")
	if !errors.As(err, &ve) {
		t.Fatalf("expected *validationError, got %T: %v", err, err)
	}
	if ve.Reason != ValidationEmpty {
		t.Errorf("Reason = %q, want %q", ve.Reason, ValidationEmpty)
	}
}

func TestNonEmptyValidator_nonEmptyOutput(t *testing.T) {
	v := NonEmptyValidator{}
	if err := v.Validate("input", "some text"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// ---- MinWordsValidator ----

func TestMinWordsValidator_tooFewWords(t *testing.T) {
	words := strings.Repeat("word ", 49)
	var ve *validationError
	err := MinWordsValidator{MinWords: 50}.Validate("", words)
	if !errors.As(err, &ve) {
		t.Fatalf("expected *validationError, got %v", err)
	}
	if ve.Reason != ValidationTooShort {
		t.Errorf("Reason = %q, want %q", ve.Reason, ValidationTooShort)
	}
}

func TestMinWordsValidator_exactlyMinWords(t *testing.T) {
	words := strings.Repeat("word ", 50)
	if err := (MinWordsValidator{MinWords: 50}.Validate("", words)); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestMinWordsValidator_sufficientWordsLongInput(t *testing.T) {
	// 51 words on a 10,000-char input line — ratio check would wrongly reject; count must pass
	output := strings.Repeat("word ", 51)
	input := strings.Repeat("x", 10_000)
	if err := (MinWordsValidator{MinWords: 50}.Validate(input, output)); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestMinWordsValidator_zeroMinWords_usesDefault(t *testing.T) {
	// MinWords=0 should behave like MinOutputWords (50)
	words49 := strings.Repeat("word ", 49)
	var ve *validationError
	err := MinWordsValidator{}.Validate("", words49)
	if !errors.As(err, &ve) {
		t.Fatalf("expected *validationError, got %v", err)
	}
	if ve.Reason != ValidationTooShort {
		t.Errorf("Reason = %q, want %q", ve.Reason, ValidationTooShort)
	}
}

// ---- UnchangedValidator ----

func TestUnchangedValidator_outputEqualsInput(t *testing.T) {
	var ve *validationError
	err := UnchangedValidator{}.Validate("same", "same")
	if !errors.As(err, &ve) {
		t.Fatalf("expected *validationError, got %v", err)
	}
	if ve.Reason != ValidationUnchanged {
		t.Errorf("Reason = %q, want %q", ve.Reason, ValidationUnchanged)
	}
}

func TestUnchangedValidator_outputDiffersFromInput(t *testing.T) {
	v := UnchangedValidator{}
	if err := v.Validate("input", "different output"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// ---- PreambleValidator ----

var preambleCases = []struct {
	name    string
	output  string
	wantErr bool
}{
	{"here is phrase", "Here is the cleaned article:\n\nsome content", true},
	{"here's phrase", "Here's the cleaned version.\n\nsome content", true},
	{"sure phrase", "Sure! Here's the article:\n\nsome content", true},
	{"structural colon heuristic", "Here's your cleaned version:\n\nsome content", true},
	{"opinion heading no colon", "Opinion: Why this matters\n\nsome content", false},
	{"short title with colon", "Breaking:\n\nsome content", false},
	{"normal paragraph", "This is a regular article paragraph about something.", false},
	{"markdown heading", "# Article Title\n\nsome content", false},
	{"below is phrase", "Below is the article:\n\nsome content", true},
	{"certainly phrase", "Certainly, here is the cleaned text.\n\nsome content", true},
}

func TestPreambleValidator_defaultPhrases(t *testing.T) {
	v := PreambleValidator{}
	for _, tc := range preambleCases {
		t.Run(tc.name, func(t *testing.T) {
			err := v.Validate("", tc.output)
			if tc.wantErr {
				var ve *validationError
				if !errors.As(err, &ve) {
					t.Fatalf("expected *validationError, got %T: %v", err, err)
				}
				if ve.Reason != ValidationPreamble {
					t.Errorf("Reason = %q, want %q", ve.Reason, ValidationPreamble)
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
			}
		})
	}
}

func TestPreambleValidator_customPhrases_replacesDefaults(t *testing.T) {
	v := PreambleValidator{Phrases: []string{"bonjour,"}}
	// Custom phrase triggers.
	if err := v.Validate("", "Bonjour, voici l'article.\n\ncontent"); err == nil {
		t.Error("expected error for custom phrase")
	}
	// Built-in phrase does NOT trigger (list replaced). No colon — structural heuristic won't fire.
	if err := v.Validate("", "Here is the article about things.\n\ncontent"); err != nil {
		t.Errorf("built-in phrase should not trigger with custom list, got: %v", err)
	}
}

// ---- runValidators ----

func TestRunValidators_emptySlice(t *testing.T) {
	if err := runValidators(nil, "input", "output"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunValidators_firstFails_stopsEarly(t *testing.T) {
	called := 0
	counter := validatorFunc(func(_, _ string) error {
		called++
		return nil
	})
	alwaysFail := validatorFunc(func(_, _ string) error {
		return &validationError{Reason: ValidationEmpty}
	})
	_ = runValidators([]Validator{alwaysFail, counter}, "in", "out")
	if called != 0 {
		t.Error("second validator should not be called when first fails")
	}
}

func TestRunValidators_allPass(t *testing.T) {
	v := validatorFunc(func(_, _ string) error { return nil })
	if err := runValidators([]Validator{v, v, v}, "in", "out"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// validatorFunc adapts a function to the Validator interface for tests.
type validatorFunc func(input, output string) error

func (f validatorFunc) Validate(input, output string) error { return f(input, output) }
