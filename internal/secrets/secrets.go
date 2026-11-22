// Package secrets stores credentials such as the AoC session cookie.
//
// Only the gateway reads the session cookie (security invariant 1). The
// user picks the store ([secrets] store in the profile):
//   - agent: AgentStore, encrypted with a key derived from an SSH agent;
//   - file:  FileStore, plain text readable by the user alone (opt-in);
//   - none:  None, no cookie at all, so aoc makes no requests.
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

// ErrDisabled is returned by None: secrets are off by choice.
var ErrDisabled = errors.New("no secrets by choice ([secrets] store = \"none\"): aoc makes no requests that need the cookie; run `aoc setup` to change it")

// Store kinds ([secrets] store in the profile).
const (
	KindAgent = "agent"
	KindFile  = "file"
	KindNone  = "none"
)

// Haser is implemented by stores that can tell whether a secret exists
// without opening it (the agent store would otherwise ask the agent).
type Haser interface {
	Has(name string) (bool, error)
}

// Has reports whether a secret is stored, without decrypting it where the
// store allows.
func Has(s Secrets, name string) (bool, error) {
	if h, ok := s.(Haser); ok {
		return h.Has(name)
	}
	_, err := s.Get(name)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrDisabled) {
		return false, nil
	}
	return err == nil, err
}

// None stores nothing: with it, aoc has no cookie and requests nothing that
// needs one.
type None struct{}

func (None) Get(string) (string, error) { return "", ErrDisabled }
func (None) Set(string, string) error   { return ErrDisabled }
func (None) Delete(string) error        { return nil }
func (None) Has(string) (bool, error)   { return false, nil }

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

// Has reports whether the secret file exists.
func (s FileStore) Has(name string) (bool, error) {
	p, err := s.path(name)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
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
