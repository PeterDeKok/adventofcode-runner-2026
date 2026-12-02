package inputs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
)

// Re-reading an old page only adds: content the day already has, in any
// state, is left exactly as it was; a part with a confirmed sample gets none.
func TestSuggestNewOnlyAdds(t *testing.T) {
	s := Store{Root: t.TempDir()}
	sm := func(part int, in, ans string) puzzle.Sample { return puzzle.Sample{Part: part, Input: in, Answer: ans} }
	// The day as it was: a rejected suggestion, a hand-added sample, a
	// suggestion, a confirmed part 1, and the personal input.
	old, err := s.Suggest(2026, 4, []puzzle.Sample{sm(2, "r\n", "1"), sm(2, "s\n", "2")}, "http/old", now)
	if err != nil || len(old) != 2 {
		t.Fatal(old, err)
	}
	if _, err := s.Delete(old[0], 2, now); err != nil {
		t.Fatal(err)
	}
	hand, _ := s.Add(2026, 4, []byte("h\n"), Answers{Kind: KindSample})
	if err := s.Confirm(hand, 1, "9", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(2026, 4, []byte("mine\n"), Answers{Kind: KindInput, Personal: true}); err != nil {
		t.Fatal(err)
	}
	snap := func() map[string]string {
		out := map[string]string{}
		all, _ := s.List(2026, 4)
		for _, e := range all {
			b, _ := os.ReadFile(filepath.Join(e.Dir, "answers.toml"))
			out[e.ID] = string(b)
		}
		return out
	}
	before := snap()

	got, err := s.SuggestNew(2026, 4, []puzzle.Sample{
		sm(2, "r\n", "1"),    // rejected: stays rejected
		sm(2, "s\n", "3"),    // already suggested: not changed
		sm(2, "h\n", "5"),    // hand-added: not given a part 2
		sm(2, "mine\n", "7"), // the personal input: never a sample
		sm(1, "n\n", "4"),    // part 1 has a confirmed sample: none
		sm(2, "n\n", "6"),    // new: suggested
		sm(2, "e\n", ""),     // no answer: nothing
	}, "http/new", now)
	if err != nil || len(got) != 1 || got[0].ID != ID([]byte("n\n")) {
		t.Fatalf("%+v %v", got, err)
	}
	if a := got[0].Answers; a.Kind != KindSample || a.P1 != nil || a.P2 == nil || a.P2.Value != "6" || a.P2.Provenance != Suggested {
		t.Fatalf("%+v", a)
	}
	after := snap()
	for id, b := range before {
		if after[id] != b {
			t.Errorf("%s changed:\n%s\n->\n%s", id[:8], b, after[id])
		}
	}
	if len(after) != len(before)+1 {
		t.Fatalf("%d entries, want %d", len(after), len(before)+1)
	}
	// Twice is once.
	if again, err := s.SuggestNew(2026, 4, []puzzle.Sample{sm(2, "n\n", "6")}, "http/new", now); err != nil || len(again) != 0 {
		t.Fatalf("%+v %v", again, err)
	}
}
