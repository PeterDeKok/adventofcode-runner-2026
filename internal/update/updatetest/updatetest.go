// Package updatetest is a fake GitHub releases endpoint for tests: a
// signing key, releases with stand-in binaries, and request counting.
package updatetest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// Server serves /releases/latest and /releases/download/<tag>/<file>.
type Server struct {
	URL  string // releases URL, for AOC_UPDATE_URL
	Key  ed25519.PrivateKey
	mu   sync.Mutex
	tag  string
	file map[string][]byte
}

// New starts a server and makes its key the trusted one.
func New(t *testing.T) *Server {
	t.Helper()
	priv, line, err := update.GenerateKey("test")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{file: map[string][]byte{}, Key: priv}
	pub, _ := update.ParsePublicKey(line)
	update.SetTestKeys([]ed25519.PublicKey{pub})
	t.Cleanup(func() { update.SetTestKeys(nil) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.URL.Path == "/releases/latest" && s.tag != "" {
			http.Redirect(w, r, "/releases/tag/"+s.tag, http.StatusFound)
			return
		}
		if b, ok := s.file[strings.TrimPrefix(r.URL.Path, "/releases/download/")]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	s.URL = srv.URL + "/releases"
	return s
}

// StandIn is a shell script that answers `version` like aoc vX would.
func StandIn(v string) []byte {
	return []byte("#!/bin/sh\necho \"aoc " + v + " (test, x/y, dashboard embedded)\"\n")
}

// Exe writes a stand-in binary for version v and returns its path.
func Exe(t *testing.T, v string) string {
	p := filepath.Join(t.TempDir(), "aoc")
	if err := os.WriteFile(p, StandIn(v), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// PublishFiles adds files to release tag and re-signs its SHA256SUMS.
func (s *Server) PublishFiles(tag string, files map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, b := range files {
		s.file[tag+"/"+name] = b
	}
	var sums strings.Builder
	for key, b := range s.file {
		name, ok := strings.CutPrefix(key, tag+"/")
		if !ok || name == "SHA256SUMS" || name == "SHA256SUMS.sig" {
			continue
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), name)
	}
	s.file[tag+"/SHA256SUMS"] = []byte(sums.String())
	s.file[tag+"/SHA256SUMS.sig"] = update.Sign(s.Key, []byte(sums.String()))
}

// Tamper changes a published file after signing.
func (s *Server) Tamper(tag, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file[tag+"/"+name] = append(s.file[tag+"/"+name], 0)
}

// Publish makes tag the latest release, with a signed SHA256SUMS and a
// stand-in binary for this platform.
func (s *Server) Publish(tag string) {
	bin := StandIn(tag)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "aoc", Mode: 0o755, Size: int64(len(bin)), Typeflag: tar.TypeReg})
	tw.Write(bin)
	tw.Close()
	gz.Close()
	asset := fmt.Sprintf("aoc_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(buf.Bytes())
	sums := []byte(fmt.Sprintf("%x  %s\n", sum, asset))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file[tag+"/"+asset] = buf.Bytes()
	s.file[tag+"/SHA256SUMS"] = sums
	s.file[tag+"/SHA256SUMS.sig"] = update.Sign(s.Key, sums)
	s.tag = tag
}

// SetLatest makes tag the latest release without publishing anything.
func (s *Server) SetLatest(tag string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tag = tag
}
