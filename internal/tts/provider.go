// Package tts defines the Provider interface and provides a macOS say implementation.
package tts

import "context"

// Provider converts text to an MP3 file at outPath and returns the audio
// duration in whole seconds.
type Provider interface {
	Synthesise(ctx context.Context, text string, outPath string) (durationSeconds int, err error)
}
