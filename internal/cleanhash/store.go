package cleanhash

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

// entry holds the body hash and the source URL hash for one note.
// Source URL is stored so that a change to source_url (e.g. added after the
// first clean) is detected at skip time and triggers a re-clean.
type entry struct {
	Hash      string `yaml:"hash"`
	SourceURL string `yaml:"source_url,omitempty"`
}

// UnmarshalYAML accepts both the legacy plain-string format (hash only) and
// the current struct format so that existing clean-hashes.yaml files are
// migrated transparently on the next write.
func (e *entry) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		e.Hash = value.Value
		return nil
	}
	type alias struct {
		Hash      string `yaml:"hash"`
		SourceURL string `yaml:"source_url"`
	}
	var a alias
	if err := value.Decode(&a); err != nil {
		return err
	}
	e.Hash = a.Hash
	e.SourceURL = a.SourceURL
	return nil
}

// Store maps note IDs to the SHA-256 hex of their cleaned body and source URL.
// The backing YAML file is lazily loaded on first access and saved on each Set.
type Store struct {
	path    string
	mu      sync.Mutex
	entries map[string]entry // noteID → entry
	loaded  bool
}

// NewStore returns a Store backed by the YAML file at path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// hex returns the SHA-256 hex digest of s.
func hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", sum)
}

// Set records sha256(body) and sourceURL for noteID and persists to disk.
func (s *Store) Set(noteID, body, sourceURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	s.entries[noteID] = entry{Hash: hex(body), SourceURL: sourceURL}
	return s.save()
}

// Has reports whether a fingerprint is stored for noteID.
func (s *Store) Has(noteID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return false, err
	}
	_, ok := s.entries[noteID]
	return ok, nil
}

// Verify reports whether sha256(body) matches the stored fingerprint for noteID.
// When no fingerprint is stored for noteID, Verify returns (true, nil) so that
// notes cleaned before this feature was introduced are not incorrectly rejected.
func (s *Store) Verify(noteID, body string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return false, err
	}
	e, ok := s.entries[noteID]
	if !ok {
		return true, nil // no record: backward-compat pass
	}
	return e.Hash == hex(body), nil
}

// VerifySource reports whether the stored source URL matches currentSourceURL.
// Returns (true, nil) when no entry exists (backward compat) or when both the
// stored and current source URLs are empty (manually authored note, no URL).
// Returns (false, nil) when the URL changed or transitioned between empty and
// non-empty, signalling that a re-clean against the new source is needed.
func (s *Store) VerifySource(noteID, currentSourceURL string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return false, err
	}
	e, ok := s.entries[noteID]
	if !ok {
		return true, nil // no record: backward-compat pass
	}
	return e.SourceURL == currentSourceURL, nil
}

func (s *Store) load() error {
	if s.loaded {
		return nil
	}
	s.entries = make(map[string]entry)
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		s.loaded = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("read clean-hashes: %w", err)
	}
	if err := yaml.Unmarshal(data, &s.entries); err != nil {
		return fmt.Errorf("parse clean-hashes: %w", err)
	}
	s.loaded = true
	return nil
}

func (s *Store) save() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create clean-hashes dir: %w", err)
	}
	data, err := yaml.Marshal(s.entries)
	if err != nil {
		return fmt.Errorf("marshal clean-hashes: %w", err)
	}
	// Write to a temp file in the same directory then rename into place so the
	// update is atomic. A direct WriteFile would leave a truncated/corrupt file
	// on crash; rename is guaranteed atomic on POSIX when src and dst are on the
	// same filesystem (same directory satisfies this).
	tmp, err := os.CreateTemp(dir, ".clean-hashes-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp clean-hashes: %w", err)
	}
	tmpName := tmp.Name()
	// Always remove the temp file on any failure path so no orphan is left.
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write temp clean-hashes: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temp clean-hashes: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp clean-hashes: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("chmod temp clean-hashes: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("rename clean-hashes into place: %w", err)
	}
	// Sync the parent directory so the renamed entry is flushed to disk. Without
	// this, a crash between Rename and the directory flush can lose the file even
	// though Rename itself is atomic on POSIX.
	dirFd, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("sync clean-hashes dir: open: %w", err)
	}
	syncErr := dirFd.Sync()
	closeErr := dirFd.Close()
	if syncErr != nil {
		return fmt.Errorf("sync clean-hashes dir: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close clean-hashes dir: %w", closeErr)
	}
	committed = true
	return nil
}
