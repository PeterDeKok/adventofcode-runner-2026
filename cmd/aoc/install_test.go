package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
)

// release builds the aoc binary and packs it the way `make dist` does:
// aoc_<os>_<arch>.tar.gz plus SHA256SUMS.
func release(t *testing.T) map[string][]byte {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "aoc")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags",
		"-X github.com/PeterDeKok/adventofcode-runner-2026/internal/version.Version=v0.0.0-test", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	exe, _ := os.ReadFile(bin)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "aoc", Mode: 0o755, Size: int64(len(exe))})
	tw.Write(exe)
	tw.Close()
	gz.Close()
	asset := fmt.Sprintf("aoc_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(buf.Bytes())
	return map[string][]byte{
		asset:        buf.Bytes(),
		"SHA256SUMS": []byte(fmt.Sprintf("%x  %s\n", sum, asset)),
	}
}

// serveLatest adds the releases/latest redirect GitHub answers with, on a
// second server in front of srv (which serves the download paths).
func serveLatest(t *testing.T, srv, tag string) string {
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
			return
		}
		http.Redirect(w, r, srv+r.URL.Path, http.StatusFound) // like GitHub's object store
	}))
	t.Cleanup(front.Close)
	return front.URL + "/releases"
}

func serve(t *testing.T, files map[string][]byte) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// freshEnv is a machine with nothing configured: an empty HOME (so the XDG
// defaults apply), a minimal PATH with only the system tools and the Go
// toolchain, and nothing else from the developer's environment.
func freshEnv(t *testing.T, home string, extra ...string) []string {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not installed")
	}
	env := []string{
		"HOME=" + home,
		"PATH=" + filepath.Join(home, ".local", "bin") + ":" + filepath.Dir(goBin) + ":/usr/bin:/bin",
		"GOCACHE=" + os.Getenv("GOCACHE"), "GOMODCACHE=" + os.Getenv("GOMODCACHE"), "GOFLAGS=-mod=mod",
		"GOTOOLCHAIN=local",
	}
	if os.Getenv("GOCACHE") == "" {
		out, _ := exec.Command("go", "env", "GOCACHE").Output()
		env[2] = "GOCACHE=" + strings.TrimSpace(string(out))
	}
	return append(env, extra...)
}

// Milestone 4 "done when": a fresh machine goes from install to a
// scaffolded, runnable day with one command (the install script, which runs
// `aoc setup`). AoC is the fake server; nothing contacts adventofcode.com.
func TestFreshMachineToRunnableDayWithOneCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a release binary")
	}
	files := release(t)
	url := serve(t, files)
	home := t.TempDir()

	start := calendar.Unlock(2026, 2).Add(time.Minute)
	off, anchored, _ := clock.ParseFakeNow(start.Format(time.RFC3339))
	fake := httptest.NewServer(fakeaoc.New(2026, 12, off))
	t.Cleanup(fake.Close)
	env := freshEnv(t, home,
		"AOC_INSTALL_URL="+url,
		"AOC_SETUP_ARGS=-yes -contact me@example.invalid -lang go",
		"AOC_BASE_URL="+fake.URL, "AOC_FAKE_NOW="+anchored, "AOC_RUN_MODE=native",
	)

	// The one command.
	cmd := exec.Command("sh", "../../scripts/install.sh")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	for _, want := range []string{"installed aoc v0.0.0-test", "created .gitignore, README.md, aoc.toml, go.mod", "d02/main.go", "fetched: day 2", "next: aoc run 2"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("install output lacks %q:\n%s", want, out)
		}
	}
	for _, p := range []string{
		".local/bin/aoc", ".config/aoc/profile.toml", "adventofcode-2026/aoc.toml", "adventofcode-2026/d02/main.go",
	} {
		if _, err := os.Stat(filepath.Join(home, p)); err != nil {
			t.Errorf("missing ~/%s", p)
		}
	}
	if st, err := os.Stat(filepath.Join(home, ".config/aoc/profile.toml")); err == nil && st.Mode().Perm() != 0o600 {
		t.Errorf("profile mode %v", st.Mode().Perm())
	}

	// The scaffolded day builds and runs as it is, and says it is not solved yet.
	run := exec.Command(filepath.Join(home, ".local/bin/aoc"), "run", "2")
	run.Env = env
	run.Dir = home
	out, err = run.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "day 2 part 1: -  [failed]") || !strings.Contains(string(out), "not solved yet") {
		t.Fatalf("aoc run 2: %v\n%s", err, out)
	}
}

// The install script refuses an archive that does not match SHA256SUMS.
func TestInstallRefusesATamperedArchive(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a release binary")
	}
	files := release(t)
	for name, b := range files {
		if strings.HasSuffix(name, ".tar.gz") {
			files[name] = append(b, 0)
		}
	}
	home := t.TempDir()
	cmd := exec.Command("sh", "../../scripts/install.sh")
	cmd.Env = freshEnv(t, home, "AOC_INSTALL_URL="+serve(t, files), "AOC_NO_SETUP=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "checksum mismatch") {
		t.Fatalf("tampered archive: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, ".local/bin/aoc")); err == nil {
		t.Fatal("tampered binary installed")
	}
}
