package vmimage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update/updatetest"
)

// releaseRecipes is an invented executors.toml: go with another Go pin and a
// new executor that needs a newer aoc.
func releaseRecipes(goPin, minAoc string) []byte {
	return []byte(`schema = 1
[[executor]]
name = "go"
min_aoc = "v0.0.0"
  [[executor.download]]
  kind = "oci"
  url = "oci://registry.example/library/base"
  sha256 = "` + strings.Repeat("0", 64) + `"
  [[executor.download]]
  kind = "tar.gz"
  url = "https://example.invalid/go.tar.gz"
  sha256 = "` + goPin + `"
  to = "/usr/local"
[[executor]]
name = "zig"
min_aoc = "` + minAoc + `"
  [[executor.download]]
  kind = "oci"
  url = "oci://registry.example/library/base"
  sha256 = "` + strings.Repeat("0", 64) + `"
`)
}

func TestReleaseRecipes(t *testing.T) {
	rs := updatetest.New(t)
	u := &update.Updater{BaseURL: rs.URL, Current: "v1.2.0", Release: true, Keys: update.TrustedKeys()}
	data := t.TempDir()
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	pinA, pinB := strings.Repeat("a", 64), strings.Repeat("b", 64)

	rs.PublishFiles("v1.3.0", map[string][]byte{ReleaseRecipesFile: releaseRecipes(pinA, "v1.3.0")})
	rs.SetLatest("v1.3.0")
	rel, note, err := RefreshRelease(ctx, u, data, now)
	if err != nil || note != "" || rel == nil || rel.Tag != "v1.3.0" {
		t.Fatalf("refresh: %+v %q %v", rel, note, err)
	}
	got, notes := Resolve(Builtin(), rel, nil, "v1.2.0")
	if got["go"].Origin != "release v1.3.0" || got["go"].Recipe.Download[1].SHA256 != pinA || got["node"].Origin != "built-in" {
		t.Fatalf("resolved %+v", got)
	}
	// zig needs aoc v1.3.0: passed over, with the reason.
	if _, ok := got["zig"]; ok || len(notes) != 1 || !strings.Contains(notes[0], "needs aoc >= v1.3.0") || !strings.Contains(notes[0], "aoc update") {
		t.Fatalf("zig: %v", notes)
	}
	if got, _ := Resolve(Builtin(), rel, nil, "v1.3.0"); got["zig"].Origin != "release v1.3.0" {
		t.Fatal("zig not taken by a new enough aoc")
	}
	// A binary newer than the release keeps its own recipes.
	if got, _ := Resolve(Builtin(), rel, nil, "v1.4.0"); got["go"].Origin != "built-in" {
		t.Fatal("an older release's recipe replaced a newer aoc's")
	}

	// The latest release moves back to an older one: refused, v1.3.0 kept.
	rs.PublishFiles("v1.1.0", map[string][]byte{ReleaseRecipesFile: releaseRecipes(pinB, "v0.0.0")})
	rs.SetLatest("v1.1.0")
	rel, note, err = RefreshRelease(ctx, u, data, now)
	if err != nil || rel.Tag != "v1.3.0" || !strings.Contains(note, "older than v1.3.0") {
		t.Fatalf("rollback: %+v %q %v", rel, note, err)
	}

	// A newer release whose file was changed after signing: refused, kept.
	rs.PublishFiles("v1.4.0", map[string][]byte{ReleaseRecipesFile: releaseRecipes(pinB, "v0.0.0")})
	rs.Tamper("v1.4.0", ReleaseRecipesFile)
	rs.SetLatest("v1.4.0")
	rel, note, err = RefreshRelease(ctx, u, data, now)
	if err != nil || rel.Tag != "v1.3.0" || !strings.Contains(note, "checksum mismatch") {
		t.Fatalf("tampered: %+v %q %v", rel, note, err)
	}

	// Offline: what was kept, with a note.
	off := &update.Updater{BaseURL: "http://127.0.0.1:1/releases", Current: "v1.2.0", Release: true, Keys: update.TrustedKeys()}
	rel, note, err = RefreshRelease(ctx, off, data, now)
	if err != nil || rel.Tag != "v1.3.0" || !strings.Contains(note, "could not check") {
		t.Fatalf("offline: %+v %q %v", rel, note, err)
	}
	if kept, err := KeptRelease(data); err != nil || kept.Tag != "v1.3.0" {
		t.Fatalf("kept %+v %v", kept, err)
	}
}

func TestLocalRecipes(t *testing.T) {
	cfg := t.TempDir()
	if local, err := LoadLocal(cfg); err != nil || local != nil {
		t.Fatalf("no file: %v %v", local, err)
	}
	// zig is new; go would replace the built-in one and is passed over.
	os.WriteFile(filepath.Join(cfg, LocalRecipesFile), releaseRecipes(strings.Repeat("c", 64), "v0.0.0"), 0o644)
	local, err := LoadLocal(cfg)
	if err != nil || len(local) != 2 {
		t.Fatalf("load: %v %v", local, err)
	}
	got, notes := Resolve(Builtin(), nil, local, "v1.0.0")
	if got["zig"].Origin != "local" || got["go"].Origin != "built-in" {
		t.Fatalf("resolved %+v", got)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], `local recipe "go" is not used`) || !strings.Contains(notes[0], "built-in") {
		t.Fatalf("notes %v", notes)
	}
	// Nor does it replace a release recipe.
	rel := &ReleaseRecipes{Tag: "v1.1.0", Recipes: local[1:]}
	if got, notes := Resolve(Builtin(), rel, local, "v1.0.0"); got["zig"].Origin != "release v1.1.0" || len(notes) != 2 {
		t.Fatalf("release zig: %+v %v", got["zig"], notes)
	}
	os.WriteFile(filepath.Join(cfg, LocalRecipesFile), []byte("schema = 1\n[[executor]]\nname = \"Bad Name\"\n"), 0o644)
	if _, err := LoadLocal(cfg); err == nil || !strings.Contains(err.Error(), "bad name") {
		t.Fatalf("bad local: %v", err)
	}
}
