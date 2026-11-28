package vm

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

// vm.json of schema 1 (images built with Docker by an older aoc) still
// loads, its images at images/<executor>.ext4.
func TestAssetsSchema1(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vm.json"), []byte(`{"schema":1,"source":"local","protocol":3,"images":{"go":"abc"}}`), 0o644)
	a, err := LoadAssets(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := a.ImagePath(dir, "go"); !ok || p != filepath.Join(dir, "images", "go.ext4") || a.Images["go"].SHA256 != "abc" {
		t.Fatalf("%+v %s", a.Images, p)
	}
}

// Building prunes the image files vm.json no longer names, and nothing else.
func TestPruneImages(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "images"), 0o755)
	for _, n := range []string{"go-new.ext2", "go-old.ext2", "node.ext4", ".image-123", "notes.txt"} {
		os.WriteFile(filepath.Join(dir, "images", n), nil, 0o644)
	}
	if err := pruneImages(dir, map[string]Image{"go": {File: "go-new.ext2"}}, io.Discard); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "images"))
	var left []string
	for _, e := range ents {
		left = append(left, e.Name())
	}
	if strings.Join(left, " ") != ".image-123 go-new.ext2 notes.txt" {
		t.Fatalf("left %v", left)
	}
}

// An image's VMs follow the recipe it was built from; an image without one
// (release, Docker-built) the built-in recipe.
func TestManifestFromImageRecipe(t *testing.T) {
	a := Assets{Images: map[string]Image{
		"zig": {File: "zig-1.ext2", Spec: &vmimage.Recipe{Name: "zig", Allow: []string{"ziglang.org:443"}, RunEnv: map[string]string{"A": "1"}}},
		"go":  {File: "go.ext4"},
	}}
	if m, ok := a.Manifest("zig"); !ok || m.Allow[0] != "ziglang.org:443" || m.RunEnv["A"] != "1" {
		t.Fatalf("zig %+v", m)
	}
	if m, ok := a.Manifest("go"); !ok || len(m.Allow) == 0 || m.Allow[0] != "proxy.golang.org:443" {
		t.Fatalf("go %+v", m)
	}
	if _, ok := a.Manifest("node"); ok {
		t.Fatal("no node image, but a manifest")
	}
}

// What a first run (or a changed recipe or CA bundle) builds before use.
func TestStale(t *testing.T) {
	dir := t.TempDir()
	recipes, _ := vmimage.Resolve(vmimage.Builtin(), nil, nil, "dev")
	if st := Stale(dir, recipes, "ca"); st["go"] != "no image yet" || st["node"] != "no image yet" {
		t.Fatalf("empty: %v", st)
	}
	os.MkdirAll(filepath.Join(dir, "images"), 0o755)
	os.MkdirAll(filepath.Join(dir, "kernel"), 0o755)
	os.WriteFile(filepath.Join(dir, "kernel", "bzImage"), []byte("k"), 0o644)
	os.WriteFile(filepath.Join(dir, "cache-template.ext4"), []byte("c"), 0o644)
	images := map[string]Image{}
	for n, r := range recipes {
		os.WriteFile(filepath.Join(dir, "images", n+".ext2"), []byte(n), 0o644)
		images[n] = Image{File: n + ".ext2", Recipe: r.Recipe.Hash(), CA: "ca", Key: vmimage.ImageKey(r.Recipe.Hash(), "ca")}
	}
	images["node"] = Image{File: "node.ext2", Recipe: "older", CA: "ca"}
	if err := WriteAssets(dir, "local", "dev", images); err != nil {
		t.Fatal(err)
	}
	st := Stale(dir, recipes, "ca")
	if len(st) != 1 || st["node"] != "its recipe changed" {
		t.Fatalf("recipe: %v", st)
	}
	if st := Stale(dir, recipes, "other-ca"); st["go"] != "the host CA bundle changed" {
		t.Fatalf("ca: %v", st)
	}
	images["go"] = Image{File: "go.ext2", Recipe: recipes["go"].Recipe.Hash(), CA: "ca", Key: "from an older builder"}
	WriteAssets(dir, "local", "dev", images)
	if st := Stale(dir, recipes, "ca"); st["go"] != "the image builder changed" {
		t.Fatalf("builder: %v", st)
	}
	images["go"] = Image{File: "go.ext2", Recipe: recipes["go"].Recipe.Hash(), CA: "ca", Key: vmimage.ImageKey(recipes["go"].Recipe.Hash(), "ca")}
	WriteAssets(dir, "local", "dev", images)
	os.Remove(filepath.Join(dir, "images", "go.ext2"))
	if st := Stale(dir, recipes, "ca"); st["go"] != "its file is missing" {
		t.Fatalf("file: %v", st)
	}
}
