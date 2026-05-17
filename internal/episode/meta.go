package episode

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

type Meta struct {
	Title           string    `yaml:"title"`
	Slug            string    `yaml:"slug"`
	JoplinID        string    `yaml:"joplin_id"`
	SourceURL       string    `yaml:"source_url,omitempty"`
	PublishedAt     time.Time `yaml:"published_at"`
	DurationSeconds int       `yaml:"duration_seconds"`
	FileSizeBytes   int64     `yaml:"file_size_bytes"`
	Description     string    `yaml:"description,omitempty"`
	BodyHash        string    `yaml:"body_hash,omitempty"`
	HashVersion     string    `yaml:"hash_version,omitempty"` // "v2" = SHA-256 of Joplin body; absent = legacy pipeline
}

func (m *Meta) WriteTo(dir string) error {
	if err := validateSlug(m.Slug); err != nil {
		return err
	}
	data, err := yaml.Marshal(m)
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}

	// Write to a temp file in the same directory so the final rename is
	// atomic (same filesystem) and the destination is never partially written.
	tmp, err := os.CreateTemp(dir, ".meta-*.yaml")
	if err != nil {
		return fmt.Errorf("create temp meta: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp meta: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp meta: %w", err)
	}

	if err := os.Chmod(tmpPath, 0644); err != nil {
		return fmt.Errorf("chmod temp meta: %w", err)
	}
	finalPath := filepath.Join(dir, m.Slug+".meta.yaml")
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return fmt.Errorf("rename meta: %w", err)
	}
	return nil
}

func validateSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("slug must not be empty")
	}
	if slug != filepath.Base(slug) || filepath.IsAbs(slug) {
		return fmt.Errorf("slug %q contains path separators or traversal", slug)
	}
	return nil
}

func ReadMeta(path string) (*Meta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read meta: %w", err)
	}
	var m Meta
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("unmarshal meta: %w", err)
	}
	return &m, nil
}
