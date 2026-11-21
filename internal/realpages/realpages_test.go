package realpages

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Real pages are puzzle text: they must never be tracked.
func TestRealPagesAreNeverTracked(t *testing.T) {
	dir := Dir()
	out, err := exec.Command("git", "-C", filepath.Dir(filepath.Dir(dir)), "ls-files", "--", "testdata/real").Output()
	if err != nil {
		t.Skipf("not a git checkout: %v", err)
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		t.Fatalf("real AoC pages are tracked by git; remove them:\n%s", s)
	}
	ign, err := exec.Command("git", "-C", filepath.Dir(filepath.Dir(dir)), "check-ignore", "-q", "testdata/real/x-puzzle.html").CombinedOutput()
	if err != nil {
		t.Fatalf("testdata/real is not gitignored: %v %s", err, ign)
	}
}
