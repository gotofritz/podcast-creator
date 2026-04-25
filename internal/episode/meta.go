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
}

func (m *Meta) WriteTo(dir string) error {
	if err := validateSlug(m.Slug); err != nil {
		return err
	}
	data, err := yaml.Marshal(m)
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}
	path := filepath.Join(dir, m.Slug+".meta.yaml")
	return os.WriteFile(path, data, 0644)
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
