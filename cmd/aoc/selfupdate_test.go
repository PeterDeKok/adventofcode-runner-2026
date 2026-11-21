package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// copyTree copies the module (without build output, node_modules and .git)
// so a test can build it with a different embedded release key.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() && (rel == "bin" || rel == ".git" || rel == filepath.Join("web", "node_modules")) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func buildRelease(t *testing.T, dir, v string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "aoc")
	m := "github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-X "+m+".Version="+v+" -X "+m+".Channel=release", "-o", out, "./cmd/aoc")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", v, err, b)
	}
	b, _ := os.ReadFile(out)
	return b
}

// A real release binary replaces itself with a signed newer release and can
// roll back; nothing but the loopback release server is contacted.
func TestReleaseBinaryUpdatesItself(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two release binaries")
	}
	privFile, pubLine, _ := update.GenerateKey("e2e")
	priv, _ := update.ParsePrivateKey(privFile)
	src := filepath.Join(t.TempDir(), "src")
	copyTree(t, "../..", src)
	os.WriteFile(filepath.Join(src, "internal", "update", "release.pub"), pubLine, 0o644)
	old := buildRelease(t, src, "v0.1.0")
	next := buildRelease(t, src, "v0.2.0")

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "aoc", Mode: 0o755, Size: int64(len(next)), Typeflag: tar.TypeReg})
	tw.Write(next)
	tw.Close()
	gz.Close()
	asset := fmt.Sprintf("aoc_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(buf.Bytes())
	sums := []byte(fmt.Sprintf("%x  %s\n", sum, asset))
	files := map[string][]byte{
		"releases/download/v0.2.0/" + asset:       buf.Bytes(),
		"releases/download/v0.2.0/SHA256SUMS":     sums,
		"releases/download/v0.2.0/SHA256SUMS.sig": update.Sign(priv, sums),
	}
	srv := serve(t, files)
	latest := serveLatest(t, srv, "v0.2.0")

	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin", "aoc")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	os.WriteFile(bin, old, 0o755)
	env := freshEnv(t, home, "AOC_UPDATE_URL="+latest)
	run := func(args ...string) string {
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("aoc %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	if out := run("version"); !strings.HasPrefix(out, "aoc v0.1.0 ") {
		t.Fatalf("installed: %s", out)
	}
	if out := run("update", "-yes"); !strings.Contains(out, "installed v0.2.0") {
		t.Fatalf("update: %s", out)
	}
	if out := run("version"); !strings.HasPrefix(out, "aoc v0.2.0 ") {
		t.Fatalf("after update: %s", out)
	}
	run("update", "-rollback")
	if out := run("version"); !strings.HasPrefix(out, "aoc v0.1.0 ") {
		t.Fatalf("after rollback: %s", out)
	}
}
