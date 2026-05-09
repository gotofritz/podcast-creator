package cleaner

import (
	"context"
	"sync"
	"testing"
	"time"
)

// fixedCleaner returns a predetermined Result and error.
type fixedCleaner struct {
	result Result
	err    error
}

func (f fixedCleaner) Clean(_ context.Context, _ string) (Result, error) {
	return f.result, f.err
}

func TestStatsCollector_zeroCalls(t *testing.T) {
	sc := NewStatsCollector(NoOpCleaner{})
	s := sc.Stats()
	if s.Requests != 0 {
		t.Errorf("Requests = %d, want 0", s.Requests)
	}
	if s.AvgLatency() != 0 {
		t.Errorf("AvgLatency = %v, want 0", s.AvgLatency())
	}
	if len(s.ValidationFailures) != 0 {
		t.Errorf("ValidationFailures non-empty on zero calls")
	}
}

func TestStatsCollector_singleSuccessfulCall(t *testing.T) {
	d := 50 * time.Millisecond
	sc := NewStatsCollector(fixedCleaner{result: Result{Output: "x", Duration: d}})
	_, _ = sc.Clean(context.Background(), "input")
	s := sc.Stats()
	if s.Requests != 1 {
		t.Errorf("Requests = %d, want 1", s.Requests)
	}
	if s.Fallbacks != 0 {
		t.Errorf("Fallbacks = %d, want 0", s.Fallbacks)
	}
	if s.Retries != 0 {
		t.Errorf("Retries = %d, want 0", s.Retries)
	}
	if s.AvgLatency() != d {
		t.Errorf("AvgLatency = %v, want %v", s.AvgLatency(), d)
	}
}

func TestStatsCollector_fallbackWithValidationReason(t *testing.T) {
	sc := NewStatsCollector(fixedCleaner{result: Result{
		Output:        "original",
		UsedFallback:  true,
		FailureReason: ValidationTooShort,
	}})
	_, _ = sc.Clean(context.Background(), "original")
	s := sc.Stats()
	if s.Fallbacks != 1 {
		t.Errorf("Fallbacks = %d, want 1", s.Fallbacks)
	}
	if s.ValidationFailures[ValidationTooShort] != 1 {
		t.Errorf("ValidationFailures[too_short] = %d, want 1", s.ValidationFailures[ValidationTooShort])
	}
}

func TestStatsCollector_truncated(t *testing.T) {
	sc := NewStatsCollector(fixedCleaner{result: Result{Output: "x", Truncated: true}})
	_, _ = sc.Clean(context.Background(), "input")
	s := sc.Stats()
	if s.Truncated != 1 {
		t.Errorf("Truncated = %d, want 1", s.Truncated)
	}
}

func TestStatsCollector_retryCount(t *testing.T) {
	sc := NewStatsCollector(fixedCleaner{result: Result{Output: "x", RetryCount: 1}})
	_, _ = sc.Clean(context.Background(), "input")
	s := sc.Stats()
	if s.Retries != 1 {
		t.Errorf("Retries = %d, want 1", s.Retries)
	}
}

func TestStatsCollector_multipleCalls_accumulate(t *testing.T) {
	d := 10 * time.Millisecond
	sc := NewStatsCollector(fixedCleaner{result: Result{Output: "x", Duration: d}})
	for range 3 {
		_, _ = sc.Clean(context.Background(), "input")
	}
	s := sc.Stats()
	if s.Requests != 3 {
		t.Errorf("Requests = %d, want 3", s.Requests)
	}
	if s.AvgLatency() != d {
		t.Errorf("AvgLatency = %v, want %v", s.AvgLatency(), d)
	}
}

func TestStatsCollector_concurrent_noRace(t *testing.T) {
	sc := NewStatsCollector(NoOpCleaner{})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = sc.Clean(context.Background(), "md")
		}()
	}
	wg.Wait()
	s := sc.Stats()
	if s.Requests != 20 {
		t.Errorf("Requests = %d, want 20", s.Requests)
	}
}

func TestStatsCollector_Stats_returnsIndependentSnapshot(t *testing.T) {
	sc := NewStatsCollector(fixedCleaner{result: Result{
		Output:        "original",
		UsedFallback:  true,
		FailureReason: ValidationEmpty,
	}})
	_, _ = sc.Clean(context.Background(), "input")
	snap := sc.Stats()
	// Mutate the snapshot.
	snap.ValidationFailures[ValidationEmpty] = 999
	// Internal state must be unchanged.
	snap2 := sc.Stats()
	if snap2.ValidationFailures[ValidationEmpty] != 1 {
		t.Errorf("internal map mutated by snapshot modification")
	}
}
