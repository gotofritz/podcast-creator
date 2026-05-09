package cleaner

import "context"

// NoOpCleaner returns the markdown unchanged.
type NoOpCleaner struct{}

func (NoOpCleaner) Clean(_ context.Context, markdown string) (Result, error) {
	return Result{Output: markdown}, nil
}
