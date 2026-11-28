package bench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// Results record the recipe an image was built from: the same on every
// machine, unlike the image's own hash (it carries the host's CA bundle).
func TestVMMachineRecipe(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vm.json"), []byte(`{"schema":2,"kernel":"k","images":{"go":{"file":"go-1.ext2","sha256":"img","recipe":"rcp"}}}`), 0o644)
	m := VMMachine{&vm.Executor{Assets: dir}}
	if got := recipeOf(m, "go"); got != "rcp" {
		t.Fatalf("recipe %q", got)
	}
	if got := recipeOf(m, "node"); got != "" {
		t.Fatalf("node recipe %q", got)
	}
	if got := recipeOf(struct{}{}, "go"); got != "" {
		t.Fatal("a machine without recipes gave one")
	}
}
