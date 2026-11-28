package vm

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update/updatetest"
)

// fakeAssets writes small stand-in assets (the real ones are huge).
func fakeAssets(t *testing.T) string {
	dir := t.TempDir()
	write := func(rel string, b []byte) {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(rel)), 0o755)
		os.WriteFile(filepath.Join(dir, rel), b, 0o644)
	}
	write("kernel/bzImage", []byte("kernel"))
	if err := InstallAgent(dir, []byte("\x7fELF an invented agent")); err != nil {
		t.Fatal(err)
	}
	images := map[string]Image{}
	for _, n := range Executors() {
		write("images/"+n+"-built.ext2", bytes.Repeat([]byte(n), 1000))
		images[n] = Image{File: n + "-built.ext2", Recipe: "r", Key: "k"}
	}
	cache := make([]byte, 8<<20) // mostly zeros, like the real template
	copy(cache[1<<20:], "superblock")
	write("cache-template.ext4", cache)
	if err := WriteAssets(dir, "local", "v0.0.0", images); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A release carries the kernel and its source, no images. Fetching takes
// the kernel only (signature-checked), makes the cache image here and keeps
// the images built here.
func TestReleaseAssetsRoundTrip(t *testing.T) {
	src := fakeAssets(t)
	out := t.TempDir()
	linux := []byte("an invented kernel.org tarball")
	h := sha256.Sum256(linux)
	ks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(linux) }))
	defer ks.Close()
	source := &KernelSource{Version: "6.18.64", URL: ks.URL + "/linux-6.18.64.tar.xz", SHA256: hex.EncodeToString(h[:])}
	if err := Pack(context.Background(), PackOptions{Dir: src, Out: out, Source: source}); err != nil {
		t.Fatal(err)
	}
	names, _ := os.ReadDir(out)
	if len(names) != 3 {
		t.Fatalf("release files %v", names)
	}
	files := map[string][]byte{}
	for _, n := range ReleaseFileNames() {
		b, err := os.ReadFile(filepath.Join(out, n))
		if err != nil {
			t.Fatal(err)
		}
		files[n] = b
	}
	got := map[string][]byte{}
	tr := tar.NewReader(bytes.NewReader(files[ReleaseKernelSource]))
	for {
		hd, err := tr.Next()
		if err != nil {
			break
		}
		got[hd.Name], _ = io.ReadAll(tr)
	}
	if !bytes.Equal(got["linux-6.18.64.tar.xz"], linux) || !strings.Contains(string(got["Dockerfile"]), "KVER") || len(got["aoc.config"]) == 0 || !strings.Contains(string(got["README"]), "GPL-2.0") {
		t.Fatalf("kernel source holds %d files", len(got))
	}
	// A source tarball that does not match its pin is refused.
	bad := *source
	bad.SHA256 = strings.Repeat("0", 64)
	if err := Pack(context.Background(), PackOptions{Dir: src, Out: t.TempDir(), Source: &bad, Downloads: t.TempDir()}); err == nil {
		t.Fatal("unpinned kernel source accepted")
	}

	rs := updatetest.New(t)
	rs.PublishFiles("v1.2.3", files)
	u := &update.Updater{BaseURL: rs.URL, Current: "v1.2.3", Release: true, Keys: update.TrustedKeys()}

	dst := t.TempDir()
	os.MkdirAll(filepath.Join(dst, "images"), 0o755)
	os.WriteFile(filepath.Join(dst, "images", "go-k.ext2"), []byte("built here"), 0o644)
	os.WriteFile(filepath.Join(dst, "vm.json"), []byte(`{"schema":2,"images":{"go":{"file":"go-k.ext2","recipe":"r"}}}`), 0o644)
	if err := Fetch(context.Background(), u, "v1.2.3", dst, nil); err != nil {
		t.Fatal(err)
	}
	a, err := LoadAssets(dst)
	if err != nil || a.Source != "release" || a.Version != "v1.2.3" {
		t.Fatalf("%+v %v", a, err)
	}
	want, _ := LoadAssets(src)
	if a.Kernel != want.Kernel || a.Agent != want.Agent || a.Agent == "" || a.Images["go"].File != "go-k.ext2" || len(a.Images) != 1 {
		t.Fatalf("contents: %+v", a)
	}
	if _, err := os.Stat(AgentDiskPath(dst)); err != nil {
		t.Fatalf("no agent boot disk: %v", err)
	}
	// The cache template is made here, sparse.
	var st syscall.Stat_t
	syscall.Stat(filepath.Join(dst, "cache-template.ext4"), &st)
	if st.Blocks*512 > 64<<20 {
		t.Fatalf("cache template not sparse: %d bytes allocated", st.Blocks*512)
	}

	// A kernel changed after signing is refused and never unpacked.
	rs.Tamper("v1.2.3", ReleaseKernel)
	dst2 := t.TempDir()
	err = Fetch(context.Background(), u, "v1.2.3", dst2, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered kernel: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst2, "kernel", "bzImage")); err == nil {
		t.Fatal("tampered kernel unpacked")
	}
	if _, err := LoadAssets(dst2); err == nil {
		t.Fatal("vm.json written after a failed fetch")
	}
}
