// Package tts defines the Provider interface and provides a macOS say implementation.
package tts

import "context"

// Provider converts text to an MP3 file at outPath.
type Provider interface {
	Synthesise(ctx context.Context, text string, outPath string) error
}
