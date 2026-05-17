// Package cleaner contains the LLM-based article cleaner and its supporting
// types (Cleaner interface, StatsCollector, validators). It is dormant: no
// command currently wires it into a pipeline. It is preserved as a building
// block for a future region-summarisation feature (e.g. compressing code
// blocks that TTS reads poorly). Do not import from cmd/ or
// internal/articlecleaner.
package cleaner
