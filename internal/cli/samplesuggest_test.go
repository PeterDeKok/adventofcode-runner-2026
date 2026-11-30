package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// aoc samples suggest re-reads cached stories and only adds: a day whose
// suggestions are all there already gets nothing new, a rejected one stays
// rejected, and nothing is requested.
func TestSamplesSuggestOnlyAdds(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Hour))
	if _, e, code := h.run("fetch", "2"); code != 0 {
		t.Fatalf("fetch: %s", e)
	}
	before, _, _ := h.run("samples", "2")
	if !strings.Contains(before, "suggested") {
		t.Fatalf("samples:\n%s", before)
	}
	id := strings.Fields(strings.Split(before, "\n")[1])[0]
	if _, e, code := h.run("samples", "reject", "-day", "2", "-part", "1", id); code != 0 {
		t.Fatalf("reject: %s", e)
	}
	rejected, _, _ := h.run("samples", "2")
	reqs := len(h.srv.Requests())
	if out, e, code := h.run("samples", "suggest", "-dry-run"); code != 0 || !strings.Contains(out, "0 sample suggestions for 2026 would be added") {
		t.Fatalf("dry run: %d %s %s", code, out, e)
	}
	out, e, code := h.run("samples", "suggest")
	if code != 0 || !strings.Contains(out, "0 new sample suggestions for 2026") {
		t.Fatalf("suggest: %d %s %s", code, out, e)
	}
	if after, _, _ := h.run("samples", "2"); after != rejected {
		t.Fatalf("samples changed:\n%s\n->\n%s", rejected, after)
	}
	if n := len(h.srv.Requests()); n != reqs {
		t.Fatalf("suggest made %d requests", n-reqs)
	}
	if _, e, code := h.run("samples", "suggest", "-day", "9"); code == 0 || !strings.Contains(e, "not fetched") {
		t.Fatalf("an unfetched day: %d %s", code, e)
	}
}
