package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileStore(t *testing.T) {
	s := FileStore{Dir: filepath.Join(t.TempDir(), "secrets")}
	if _, err := s.Get(SessionCookie); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if err := s.Set(SessionCookie, " abc123 \n"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get(SessionCookie); err != nil || v != "abc123" {
		t.Fatalf("got %q %v", v, err)
	}
	st, _ := os.Stat(filepath.Join(s.Dir, SessionCookie))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", st.Mode().Perm())
	}
	dst, _ := os.Stat(s.Dir)
	if dst.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", dst.Mode().Perm())
	}
	os.Chmod(filepath.Join(s.Dir, SessionCookie), 0o644)
	if _, err := s.Get(SessionCookie); err == nil {
		t.Fatal("world-readable secret was accepted")
	}
	if err := s.Set("../escape", "x"); err == nil {
		t.Fatal("path traversal accepted")
	}
	if err := s.Delete(SessionCookie); err != nil {
		t.Fatal(err)
	}
}
