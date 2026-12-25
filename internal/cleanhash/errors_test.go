package cleanhash_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/user/podcast-creator/internal/cleanhash"
)

// TestStore_UnreadableFile_ReturnsError verifies that every method reports a
// backing file it cannot use, rather than treating it as empty: an empty store
// would pass every check and lose the hashes on the next Set.
func TestStore_UnreadableFile_ReturnsError(t *testing.T) {
	files := map[string]func(t *testing.T, path string){
		"not a hash map": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("n1: [a, b]\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a directory": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}
	methods := map[string]func(s *cleanhash.Store) error{
		"Set":          func(s *cleanhash.Store) error { return s.Set("n1", "body", "") },
		"Has":          func(s *cleanhash.Store) error { _, err := s.Has("n1"); return err },
		"Verify":       func(s *cleanhash.Store) error { _, err := s.Verify("n1", "body"); return err },
		"VerifySource": func(s *cleanhash.Store) error { _, err := s.VerifySource("n1", ""); return err },
	}
	for file, create := range files {
		for method, call := range methods {
			t.Run(file+"/"+method, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "hashes.yaml")
				create(t, path)
				if err := call(cleanhash.NewStore(path)); err == nil {
					t.Error("expected an error, got nil")
				}
			})
		}
	}
}
