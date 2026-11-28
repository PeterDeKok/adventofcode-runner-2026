package cli

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update/updatetest"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

// The update check carries the release recipes along; a new release's
// recipes ask the daemon's image builder to look, the same ones do not.
func TestRefreshRecipesKicksTheBuilder(t *testing.T) {
	rs := updatetest.New(t)
	recipes := []byte("schema = 1\n[[executor]]\nname = \"zig\"\nmin_aoc = \"v0.0.0\"\n  [[executor.download]]\n  kind = \"oci\"\n  url = \"oci://registry.example/library/base\"\n  sha256 = \"" + string(make64('0')) + "\"\n")
	rs.PublishFiles("v1.2.0", map[string][]byte{vmimage.ReleaseRecipesFile: recipes})
	rs.SetLatest("v1.2.0")
	u := &update.Updater{BaseURL: rs.URL, Current: "v1.2.0", Release: true, Keys: update.TrustedKeys()}
	kicks := 0
	DaemonBuildVM = func() { kicks++ }
	t.Cleanup(func() { DaemonBuildVM = nil })
	data := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	refreshRecipes(context.Background(), data, time.Now(), log, u)
	refreshRecipes(context.Background(), data, time.Now(), log, u)
	if kicks != 1 {
		t.Fatalf("%d kicks, want 1", kicks)
	}
	if kept, _ := vmimage.KeptRelease(data); kept == nil || kept.Tag != "v1.2.0" {
		t.Fatalf("kept %+v", kept)
	}
}

func make64(c byte) []byte {
	b := make([]byte, 64)
	for i := range b {
		b[i] = c
	}
	return b
}
