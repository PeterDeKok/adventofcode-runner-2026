package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
)

func containsEntry(es []inputs.Entry, id string) bool {
	for _, e := range es {
		if e.ID == id {
			return true
		}
	}
	return false
}

// aoc samples suggest -refresh: a suggestion an older parser got wrong gets
// the answer the page gives now, one the page no longer has is withdrawn
// (listed as out, restorable, not suggested again); -dry-run writes nothing.
func TestSamplesSuggestRefresh(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 3).Add(time.Hour))
	if _, e, code := h.run("fetch", "2"); code != 0 {
		t.Fatalf("fetch: %s", e)
	}
	s := inputs.Store{Root: h.env["AOC_DATA_DIR"]}
	list, err := s.Samples(2026, 2)
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	// What an older parser would have left: a wrong answer, and a text
	// that is no example at all.
	sample := list[0]
	part, right := 1, ""
	if sample.Answers.P1 == nil {
		part = 2
	}
	err = s.Update(sample, func(a *inputs.Answers, _ bool) error {
		right = a.Part(part).Value
		a.Part(part).Value = "999999"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stray, err := s.Suggest(2026, 2, []puzzle.Sample{{Part: part, Input: "not an example\n", Answer: "5"}}, "http/old", time.Now())
	if err != nil || len(stray) != 1 {
		t.Fatal(stray, err)
	}
	files := func() map[string]string {
		out := map[string]string{}
		filepath.WalkDir(filepath.Join(h.env["AOC_DATA_DIR"], "inputs"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				out[p] = string(b)
			}
			return nil
		})
		return out
	}
	before := files()

	updated := "day 2 part " + string(rune('0'+part)) + ": sample " + sample.Short() + " answer 999999 → " + right
	withdrawn := "sample " + stray[0].Short() + " withdrawn (was 5) (nothing of it left: the sample is out)"
	out, e, code := h.run("samples", "suggest", "-refresh", "-dry-run")
	if code != 0 || !strings.Contains(out, updated) || !strings.Contains(out, withdrawn) ||
		!strings.Contains(out, "2026: 1 would be updated, 1 withdrawn, 0 added (dry run: nothing changed)") {
		t.Fatalf("dry run: %d %s %s", code, out, e)
	}
	after := files()
	if len(after) != len(before) {
		t.Fatalf("dry run: %d files, was %d", len(after), len(before))
	}
	for p, b := range before {
		if after[p] != b {
			t.Fatalf("dry run changed %s", p)
		}
	}

	out, e, code = h.run("samples", "suggest", "-refresh", "-day", "2")
	if code != 0 || !strings.Contains(out, updated) || !strings.Contains(out, "2026: 1 updated, 1 withdrawn, 0 added; withdrawn ones are out") {
		t.Fatalf("refresh: %d %s %s", code, out, e)
	}
	all, _, _ := h.run("samples", "-all", "2")
	if !strings.Contains(all, stray[0].Short()) || !strings.Contains(all, "out: withdrawn") || !strings.Contains(all, right) || strings.Contains(all, "999999") {
		t.Fatalf("-all:\n%s", all)
	}
	// Nothing more to do, and plain suggest does not bring it back.
	if out, e, code := h.run("samples", "suggest", "-refresh"); code != 0 || !strings.Contains(out, "2026: 0 updated, 0 withdrawn, 0 added") {
		t.Fatalf("again: %d %s %s", code, out, e)
	}
	if out, e, code := h.run("samples", "suggest"); code != 0 || !strings.Contains(out, "0 new sample suggestions") {
		t.Fatalf("suggest: %d %s %s", code, out, e)
	}
	// A withdrawn suggestion the page has after all (a newer parser):
	// suggested again, never confirmed.
	if err := s.Update(sample, func(a *inputs.Answers, _ bool) error {
		a.Declined = &inputs.Decline{How: inputs.HowWithdrawn}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again := "day 2 part " + string(rune('0'+part)) + ": sample " + sample.Short() + " suggested again → " + right + " (was withdrawn)"
	if out, e, code := h.run("samples", "suggest", "-refresh"); code != 0 || !strings.Contains(out, again) || !strings.Contains(out, ", 1 suggested again") {
		t.Fatalf("suggested again: %d %s %s", code, out, e)
	}
	if list, _ := s.Samples(2026, 2); !containsEntry(list, sample.ID) {
		t.Fatalf("not back in play: %+v", list)
	}
	if _, e, code := h.run("samples", "restore", "-day", "2", stray[0].Short()); code != 0 {
		t.Fatalf("restore: %s", e)
	}
	if list, _, _ := h.run("samples", "2"); !strings.Contains(list, stray[0].Short()) {
		t.Fatalf("after restore:\n%s", list)
	}
}
