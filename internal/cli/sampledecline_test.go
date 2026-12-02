package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// aoc samples decline, -all, restore and edit: a declined suggestion leaves
// the list (shown with -all, marked out), comes back with restore, and an
// edit with new text lists the new sample in place of the old one.
func TestSamplesDeclineRestoreEdit(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Hour))
	if _, e, code := h.run("fetch", "2"); code != 0 {
		t.Fatalf("fetch: %s", e)
	}
	before, _, _ := h.run("samples", "2")
	id := strings.Fields(strings.Split(before, "\n")[1])[0]
	out, e, code := h.run("samples", "decline", "-day", "2", id)
	if code != 0 || !strings.Contains(out, "declined sample "+id) {
		t.Fatalf("decline: %d %s %s", code, out, e)
	}
	list, _, _ := h.run("samples", "2")
	if strings.Contains(list, id+" ") || !strings.Contains(list, "1 out (declined, deleted or edited)") {
		t.Fatalf("after decline:\n%s", list)
	}
	all, _, _ := h.run("samples", "-all", "2")
	if !strings.Contains(all, id) || !strings.Contains(all, "out: declined") {
		t.Fatalf("-all:\n%s", all)
	}
	if out, e, code := h.run("samples", "suggest", "-day", "2"); code != 0 || !strings.Contains(out, "0 new sample suggestions") {
		t.Fatalf("suggest: %d %s %s", code, out, e)
	}
	if _, e, code := h.run("samples", "restore", "-day", "2", id); code != 0 {
		t.Fatalf("restore: %s", e)
	}
	if after, _, _ := h.run("samples", "2"); after != before {
		t.Fatalf("after restore:\n%s\nwant\n%s", after, before)
	}

	f := filepath.Join(t.TempDir(), "s.txt")
	os.WriteFile(f, []byte("edited\ntext\n"), 0o600)
	out, e, code = h.run("samples", "edit", "-day", "2", "-input", f, "-part", "1", "-answer", "42", id)
	if code != 0 || !strings.Contains(out, "is out, past runs stay") {
		t.Fatalf("edit: %d %s %s", code, out, e)
	}
	list, _, _ = h.run("samples", "2")
	if strings.Contains(list, id+" ") || !strings.Contains(list, "42") || !strings.Contains(list, "edited⏎text") {
		t.Fatalf("after edit:\n%s", list)
	}
	if _, e, code := h.run("samples", "edit", "-day", "2", id); code == 0 || !strings.Contains(e, "nothing to change") {
		t.Fatalf("edit without changes: %d %s", code, e)
	}
}
