package vm

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
