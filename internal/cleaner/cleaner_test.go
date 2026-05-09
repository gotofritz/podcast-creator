package cleaner

import (
	"context"
	"testing"
)

func TestNew_noEndpoint_returnsNoOpCleaner(t *testing.T) {
	c := New(Config{})
	if _, ok := c.(NoOpCleaner); !ok {
		t.Fatalf("got %T, want NoOpCleaner", c)
	}
}

func TestNew_withEndpoint_returnsLLMCleaner(t *testing.T) {
	c := New(Config{Endpoint: "http://x"})
	if _, ok := c.(*LLMCleaner); !ok {
		t.Fatalf("got %T, want *LLMCleaner", c)
	}
}

func TestNoOpCleaner_Clean_returnsInputUnchanged(t *testing.T) {
	input := "# Hello\n\nThis is text."
	c := NoOpCleaner{}
	result, err := c.Clean(context.Background(), input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Output != input {
		t.Errorf("Output = %q, want %q", result.Output, input)
	}
	if result.UsedFallback {
		t.Error("UsedFallback should be false for NoOpCleaner")
	}
	if result.Truncated {
		t.Error("Truncated should be false for NoOpCleaner")
	}
	if result.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0", result.RetryCount)
	}
}
