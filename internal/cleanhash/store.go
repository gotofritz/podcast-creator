package cleanhash

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

// Store maps note IDs to the SHA-256 hex of their cleaned body.
// The backing YAML file is lazily loaded on first access and saved on each Set.
type Store struct {
	path   string
	mu     sync.Mutex
	hashes map[string]string // noteID → sha256hex
	loaded bool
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

// Set records sha256(body) for noteID and persists to disk.
func (s *Store) Set(noteID, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	s.hashes[noteID] = hex(body)
	return s.save()
}

// Has reports whether a fingerprint is stored for noteID.
func (s *Store) Has(noteID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return false, err
	}
	_, ok := s.hashes[noteID]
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
	stored, ok := s.hashes[noteID]
	if !ok {
		return true, nil // no record: backward-compat pass
	}
	return stored == hex(body), nil
}

func (s *Store) load() error {
	if s.loaded {
		return nil
	}
	s.hashes = make(map[string]string)
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		s.loaded = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("read clean-hashes: %w", err)
	}
	if err := yaml.Unmarshal(data, &s.hashes); err != nil {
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
	data, err := yaml.Marshal(s.hashes)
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
	committed = true
	return nil
}
