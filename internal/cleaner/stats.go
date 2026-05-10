package cleaner

import (
	"context"
	"sync"
	"time"
)

// CleanerStats accumulates counters and timing across multiple Clean calls.
type CleanerStats struct {
	Requests           int
	Retries            int
	Fallbacks          int
	Truncated          int
	ValidationFailures map[ValidationReason]int
	TotalDuration      time.Duration
}

// AvgLatency returns the mean duration per Clean call.
func (s CleanerStats) AvgLatency() time.Duration {
	if s.Requests == 0 {
		return 0
	}
	return s.TotalDuration / time.Duration(s.Requests)
}

// StatsCollector wraps any Cleaner and accumulates CleanerStats across calls.
// It satisfies the Cleaner interface and is safe for concurrent use.
type StatsCollector struct {
	inner Cleaner
	mu    sync.Mutex
	stats CleanerStats
}

// NewStatsCollector wraps c in a StatsCollector.
func NewStatsCollector(c Cleaner) *StatsCollector {
	return &StatsCollector{
		inner: c,
		stats: CleanerStats{ValidationFailures: make(map[ValidationReason]int)},
	}
}

func (s *StatsCollector) Clean(ctx context.Context, md string) (Result, error) {
	result, err := s.inner.Clean(ctx, md)
	s.mu.Lock()
	s.stats.Requests++
	s.stats.Retries += result.RetryCount
	s.stats.TotalDuration += result.Duration
	if result.Truncated {
		s.stats.Truncated++
	}
	if result.UsedFallback {
		s.stats.Fallbacks++
		if result.FailureReason != "" {
			s.stats.ValidationFailures[result.FailureReason]++
		}
	}
	s.mu.Unlock()
	return result, err
}

// Stats returns a snapshot of the accumulated statistics.
func (s *StatsCollector) Stats() CleanerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.stats
	snap.ValidationFailures = make(map[ValidationReason]int, len(s.stats.ValidationFailures))
	for k, v := range s.stats.ValidationFailures {
		snap.ValidationFailures[k] = v
	}
	return snap
}
