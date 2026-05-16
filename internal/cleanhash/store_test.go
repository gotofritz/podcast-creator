package cleanhash_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/user/podcast-creator/internal/cleanhash"
)

func TestStore_VerifyNoRecord_ReturnsTrue(t *testing.T) {
	s := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	ok, err := s.Verify("n1", "some body")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Error("Verify with no stored record must return true for backward compat")
	}
}

func TestStore_SetAndVerify_Match(t *testing.T) {
	s := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	if err := s.Set("n1", "cleaned body"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	ok, err := s.Verify("n1", "cleaned body")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Error("Verify must return true when body matches stored hash")
	}
}

func TestStore_SetAndVerify_Mismatch(t *testing.T) {
	s := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	if err := s.Set("n1", "cleaned body"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	ok, err := s.Verify("n1", "edited body")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if ok {
		t.Error("Verify must return false when body does not match stored hash")
	}
}

func TestStore_PersistsAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hashes.yaml")
	s1 := cleanhash.NewStore(path)
	if err := s1.Set("n1", "body"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	s2 := cleanhash.NewStore(path)
	ok, err := s2.Verify("n1", "body")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Error("Verify must return true after reload from disk")
	}
}

func TestStore_MissingDir_CreatedOnSet(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "path")
	s := cleanhash.NewStore(filepath.Join(dir, "hashes.yaml"))
	if err := s.Set("n1", "body"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("directory not created: %v", err)
	}
}

func TestStore_Has_ReturnsFalseWhenNoRecord(t *testing.T) {
	s := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	has, err := s.Has("n1")
	if err != nil {
		t.Fatalf("Has: %v", err)
	}
	if has {
		t.Error("Has must return false when no record exists")
	}
}

func TestStore_Has_ReturnsTrueAfterSet(t *testing.T) {
	s := cleanhash.NewStore(filepath.Join(t.TempDir(), "hashes.yaml"))
	if err := s.Set("n1", "body"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	has, err := s.Has("n1")
	if err != nil {
		t.Fatalf("Has: %v", err)
	}
	if !has {
		t.Error("Has must return true after Set")
	}
}
