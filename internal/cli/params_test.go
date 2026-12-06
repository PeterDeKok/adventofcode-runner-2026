package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

// aoc samples add -param and aoc samples params: set, list, remove, clear,
// per part, and the rules (names, values, real inputs).
func TestSamplesParams(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Hour))
	f := filepath.Join(t.TempDir(), "s.txt")
	os.WriteFile(f, []byte("#.#\n.#.\n"), 0o600)
	out, e, code := h.run("samples", "add", "-day", "2", "-part", "1", "-answer", "16", "-param", "steps=6", "-param", "p1:size=11,7", f)
	if code != 0 || !strings.Contains(out, "· size=11,7 steps=6") {
		t.Fatalf("add: %d %s %s", code, out, e)
	}
	id := strings.Fields(strings.TrimPrefix(out, "added sample "))[0]
	for _, bad := range [][]string{
		{"-param", "p2:steps=10"}, {"-param", "Steps=6"}, {"-param", "steps"}, {"-param", "steps="},
	} {
		args := append([]string{"samples", "add", "-day", "2", "-part", "1", "-answer", "1"}, bad...)
		if _, _, code := h.run(append(args, f)...); code == 0 {
			t.Errorf("add took %v", bad)
		}
	}
	list, _, _ := h.run("samples", "2")
	if !strings.Contains(list, "PARAMS") || !strings.Contains(list, "size=11,7 steps=6") {
		t.Fatalf("list:\n%s", list)
	}
	if out, _, _ := h.run("samples", "params", "2", id); out != "sample "+id+" part 1: size=11,7 steps=6\n" {
		t.Fatalf("listing: %q", out)
	}
	// Part 2 of the same text, then its own params.
	if _, e, code := h.run("samples", "add", "-day", "2", "-part", "2", "-answer", "50", f); code != 0 {
		t.Fatal(e)
	}
	if out, e, code := h.run("samples", "params", "-part", "2", "2", id, "steps=10"); code != 0 || !strings.Contains(out, "part 2: steps=10") || strings.Contains(out, "part 1") {
		t.Fatalf("set part 2: %d %q %s", code, out, e)
	}
	// Without -part: every part with an answer; NAME= removes one.
	// Part 2 has no size: removing it from both parts is refused, and
	// nothing changes (part 1 keeps it too).
	if out, e, code := h.run("samples", "params", "2", id, "size="); code == 0 || !strings.Contains(e, "part 2 has no param size") {
		t.Fatalf("remove from both: %d %q %s", code, out, e)
	}
	if out, _, _ := h.run("samples", "params", "-part", "1", "2", id); !strings.Contains(out, "size=11,7") {
		t.Fatalf("a refused change changed something: %q", out)
	}
	if out, e, code := h.run("samples", "params", "2", id, "p1:size="); code != 0 || !strings.Contains(out, "part 1: steps=6") {
		t.Fatalf("remove p1:size: %d %q %s", code, out, e)
	}
	if out, _, _ := h.run("samples", "params", "2", id); out != "sample "+id+" part 1: steps=6\nsample "+id+" part 2: steps=10\n" {
		t.Fatalf("listing both: %q", out)
	}
	if _, _, code := h.run("samples", "params", "2", id, "Bad=1"); code == 0 {
		t.Fatal("a bad name")
	}
	if _, _, code := h.run("samples", "params", "-clear", "2", id, "x=1"); code == 0 {
		t.Fatal("-clear with an assignment")
	}
	if out, e, code := h.run("samples", "params", "-clear", "-part", "1", "2", id); code != 0 || !strings.Contains(out, "part 1: no params") {
		t.Fatalf("clear: %d %q %s", code, out, e)
	}
	if out, _, _ := h.run("samples", "params", "2", id); !strings.Contains(out, "part 1: no params") || !strings.Contains(out, "part 2: steps=10") {
		t.Fatalf("after clear: %q", out)
	}
	// The command bar completes the new subcommand and flag.
	if got := Complete("samples para", CompleteCtx{}); len(got) != 1 || got[0].Text != "samples params " {
		t.Fatalf("completion: %+v", got)
	}
	if got := Complete("samples add -pa", CompleteCtx{}); len(got) == 0 || !strings.Contains(got[0].Text, "-param") {
		t.Fatalf("flag completion: %+v", got)
	}
	// Your own input never has params.
	if _, e, code := h.run("fetch", "2"); code != 0 {
		t.Fatal(e)
	}
	in, ok, err := inputs.Store{Root: h.env["AOC_DATA_DIR"]}.Personal(2026, 2)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, e, code := h.run("samples", "params", "2", in.Short(), "steps=6"); code == 0 || !strings.Contains(e, "not a sample") {
		t.Fatalf("params on an input: %d %s", code, e)
	}
}
