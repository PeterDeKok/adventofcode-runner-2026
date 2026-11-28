package vm

import (
	"bytes"
	"context"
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

func TestReleaseAssetsRoundTrip(t *testing.T) {
	src := fakeAssets(t)
	out := t.TempDir()
	if err := Pack(src, out); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, n := range ReleaseFileNames() {
		b, err := os.ReadFile(filepath.Join(out, n))
		if err != nil {
			t.Fatal(err)
		}
		files[n] = b
	}
	rs := updatetest.New(t)
	rs.PublishFiles("v1.2.3", files)
	u := &update.Updater{BaseURL: rs.URL, Current: "v1.2.3", Release: true, Keys: update.TrustedKeys()}

	dst := t.TempDir()
	if err := Fetch(context.Background(), u, "v1.2.3", dst, nil); err != nil {
		t.Fatal(err)
	}
	a, err := LoadAssets(dst)
	if err != nil || a.Source != "release" || a.Version != "v1.2.3" {
		t.Fatalf("%+v %v", a, err)
	}
	want, _ := LoadAssets(src)
	if a.Kernel != want.Kernel || a.Cache != want.Cache || len(a.Images) != len(want.Images) {
		t.Fatalf("contents differ: %+v vs %+v", a, want)
	}
	// The cache template stays sparse.
	var st syscall.Stat_t
	syscall.Stat(filepath.Join(dst, "cache-template.ext4"), &st)
	if st.Blocks*512 > 2<<20 {
		t.Fatalf("cache template not sparse: %d bytes allocated", st.Blocks*512)
	}

	// A file changed after signing is refused and never unpacked.
	rs.Tamper("v1.2.3", "aoc-vm_node_amd64.ext4.gz")
	dst2 := t.TempDir()
	err = Fetch(context.Background(), u, "v1.2.3", dst2, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered image: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst2, "images", "node.ext4")); err == nil {
		t.Fatal("tampered image unpacked")
	}
	if _, err := LoadAssets(dst2); err == nil {
		t.Fatal("vm.json written after a failed fetch")
	}
}
