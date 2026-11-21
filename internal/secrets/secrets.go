// Package secrets stores credentials such as the AoC session cookie.
//
// Only the gateway reads the session cookie (security invariant 1). The
// system-keyring backend is pending review; until then FileStore is the only
// implementation.
package secrets

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// SessionCookie is the name under which the adventofcode.com session cookie is stored.
const SessionCookie = "aoc-session"

// ErrNotFound is returned when a secret is not set.
var ErrNotFound = errors.New("secret not set")

// Secrets is a minimal credential store.
type Secrets interface {
	Get(name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
}

// FileStore keeps each secret in its own 0600 file in a 0700 directory. It is a
// development store: it refuses to read secrets that other users could read.
type FileStore struct{ Dir string }

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func (s FileStore) path(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", fmt.Errorf("secrets: invalid name %q", name)
	}
	return filepath.Join(s.Dir, name), nil
}

func (s FileStore) Get(name string) (string, error) {
	p, err := s.path(name)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("secrets: %s is accessible by other users (mode %v); chmod 600 it", p, st.Mode().Perm())
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", ErrNotFound
	}
	return v, nil
}

func (s FileStore) Set(name, value string) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return errors.New("secrets: empty or multi-line value")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		return err
	}
	return store.WriteFileAtomic(p, []byte(value+"\n"))
}

func (s FileStore) Delete(name string) error {
	p, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
