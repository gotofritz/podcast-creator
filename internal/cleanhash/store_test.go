package cleanhash_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/user/podcast-creator/internal/cleanhash"
)

// TestStore_Set_AtomicWrite verifies that Set writes atomically: a read-only
// target file must be replaceable (os.Rename checks directory permissions, not
// file permissions), while a direct os.WriteFile would fail with EACCES.
// Skipped when running as root, where file permissions are not enforced.
func TestStore_Set_AtomicWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root: file permissions not enforced, test not meaningful")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "hashes.yaml")

	// Create the file with initial data, then make it read-only.
	s1 := cleanhash.NewStore(path)
	if err := s1.Set("n1", "initial body"); err != nil {
		t.Fatalf("initial Set: %v", err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

	// Set must succeed via atomic temp+rename even though the target is read-only.
	// Direct os.WriteFile would return EACCES here.
	s2 := cleanhash.NewStore(path)
	if err := s2.Set("n2", "new body"); err != nil {
		t.Fatalf("Set on read-only target failed (non-atomic write): %v", err)
	}

	s3 := cleanhash.NewStore(path)
	has, err := s3.Has("n2")
	if err != nil {
		t.Fatalf("Has: %v", err)
	}
	if !has {
		t.Error("n2 must be persisted after atomic write over read-only target")
	}
}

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

// TestStore_Set_NoTempFileLeaks verifies that no temporary files are left in
// the store directory after a successful Set. The atomic write creates a temp
// file and renames it; a failure to rename would leave an orphan.
func TestStore_Set_NoTempFileLeaks(t *testing.T) {
	dir := t.TempDir()
	s := cleanhash.NewStore(filepath.Join(dir, "hashes.yaml"))
	for i := range 5 {
		if err := s.Set(fmt.Sprintf("n%d", i), "body"); err != nil {
			t.Fatalf("Set %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "hashes.yaml" {
			t.Errorf("unexpected file left in dir: %s (temp file leaked?)", e.Name())
		}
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
