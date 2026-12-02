package inputs

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
)

// dayFiles reads every file under a day's directory, for "nothing changed".
func dayFiles(t *testing.T, s Store, year, day int) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(s.dayDir(year, day), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			out[p] = string(b)
		}
		return nil
	})
	return out
}

func sameFiles(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Errorf("%d files, was %d", len(after), len(before))
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s changed:\n%s\n->\n%s", p, b, after[p])
		}
	}
}

// What an older parser left behind: suggestions with a wrong answer, a text
// the parser no longer takes for an example, and samples the user acted on.
func refreshDay(t *testing.T, s Store) (map[string]Entry, []puzzle.Sample) {
	t.Helper()
	old, err := s.Suggest(2026, 7, []puzzle.Sample{
		sm(1, "wrong\n", "1"), sm(2, "wrong\n", "2"), // part 1 answer fixed, part 2 kept
		sm(1, "gone\n", "5"), sm(2, "gone\n", "6"), // not an example any more: out as a whole
		sm(1, "half\n", "7"), sm(2, "half\n", "8"), // part 2 no longer: only that part goes
		sm(1, "conf\n", "3"), sm(2, "conf\n", "4"), // part 1 confirmed by the user
		sm(1, "decl\n", "9"),   // declined by the user
		sm(1, "pure\n", "13"),  // the parser now also gives it a part 2
		sm(1, "edsrc\n", "12"), // edited below
	}, "http/old", now)
	if err != nil || len(old) != 11 {
		t.Fatal(old, err)
	}
	by := map[string]Entry{}
	for _, e := range old {
		b, _ := os.ReadFile(e.InputPath())
		by[string(b)] = e
	}
	if err := s.Confirm(by["conf\n"], 1, "", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decline(by["decl\n"], 0, now); err != nil {
		t.Fatal(err)
	}
	hand, _ := s.Add(2026, 7, []byte("hand\n"), Answers{Kind: KindSample})
	if err := s.Confirm(hand, 1, "11", now); err != nil {
		t.Fatal(err)
	}
	by["hand\n"] = hand
	// An edited copy (edited_from set); the text it was edited from is out.
	edited, err := s.Edit(by["edsrc\n"], []byte("edited\n"), [3]string{"", "12", ""}, now)
	if err != nil {
		t.Fatal(err)
	}
	by["edited\n"] = edited

	// What the current parser reads from the page.
	page := []puzzle.Sample{
		sm(1, "wrong\n", "100"), sm(2, "wrong\n", "2"),
		sm(1, "half\n", "7"),
		sm(1, "conf\n", "30"), sm(2, "conf\n", "40"), // part 2 still only suggested: updated
		sm(1, "decl\n", "90"),
		sm(1, "hand\n", "110"), sm(2, "hand\n", "111"),
		sm(1, "edited\n", "120"), sm(1, "edsrc\n", "121"),
		sm(1, "pure\n", "13"), sm(2, "pure\n", "14"),
		sm(2, "new\n", "15"),
	}
	return by, page
}

func TestRefresh(t *testing.T) {
	s := Store{Root: t.TempDir()}
	by, page := refreshDay(t, s)
	later := now.Add(time.Hour)

	before := dayFiles(t, s, 2026, 7)
	dry, err := s.Refresh(2026, 7, page, "http/new", later, true)
	if err != nil {
		t.Fatal(err)
	}
	sameFiles(t, before, dayFiles(t, s, 2026, 7))

	res, err := s.Refresh(2026, 7, page, "http/new", later, false)
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		text string
		part int
	}
	text := map[string]string{}
	for txt, e := range by {
		text[e.ID] = txt
	}
	summary := func(r Refreshed) map[key]RefreshChange {
		m := map[key]RefreshChange{}
		for _, c := range r.Changes {
			k := key{text[c.Entry.ID], c.Part}
			c.Entry = Entry{}
			m[k] = c
		}
		return m
	}
	got := summary(res)
	want := map[key]RefreshChange{
		{"wrong\n", 1}: {Part: 1, What: RefreshUpdated, Old: "1", New: "100"},
		{"gone\n", 1}:  {Part: 1, What: RefreshWithdrawn, Old: "5", Whole: true},
		{"gone\n", 2}:  {Part: 2, What: RefreshWithdrawn, Old: "6", Whole: true},
		{"half\n", 2}:  {Part: 2, What: RefreshWithdrawn, Old: "8"},
		{"conf\n", 2}:  {Part: 2, What: RefreshUpdated, Old: "4", New: "40"},
		{"pure\n", 2}:  {Part: 2, What: RefreshAdded, New: "14"},
	}
	if len(got) != len(want) {
		t.Errorf("changes: %+v", got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%q part %d: %+v, want %+v", k.text, k.part, got[k], w)
		}
	}
	if dg := summary(dry); len(dg) != len(got) {
		t.Errorf("dry run said %+v", dg)
	} else {
		for k, c := range got {
			if dg[k] != c {
				t.Errorf("dry run %q part %d: %+v, want %+v", k.text, k.part, dg[k], c)
			}
		}
	}
	if len(res.NewSamples) != 1 || len(res.New) != 1 || res.New[0].ID != ID([]byte("new\n")) || len(dry.NewSamples) != 1 || len(dry.New) != 0 {
		t.Fatalf("new: %+v %+v / dry %+v", res.NewSamples, res.New, dry)
	}

	load := func(txt string) Answers {
		e, err := s.load(2026, 7, ID([]byte(txt)))
		if err != nil {
			t.Fatal(err)
		}
		return e.Answers
	}
	if a := load("wrong\n"); a.P1.Value != "100" || a.P1.Provenance != Suggested || a.P1.Source != "http/new" || a.P1.At != stamp(later) || a.P2.Source != "http/old" {
		t.Errorf("wrong: %+v %+v", a.P1, a.P2)
	}
	if a := load("gone\n"); a.Declined == nil || a.Declined.How != HowWithdrawn || a.Declined.Source != "http/old" || a.P1.Value != "5" || a.P2.Value != "6" {
		t.Errorf("gone: %+v", a)
	}
	if a := load("half\n"); a.Declined != nil || a.P2 != nil || a.DeclinedP2 == nil || a.DeclinedP2.How != HowWithdrawn || a.DeclinedP2.Answer.Value != "8" || a.P1.Value != "7" {
		t.Errorf("half: %+v", a)
	}
	// Left alone: the confirmed part, the declined, hand-added and edited samples.
	if a := load("conf\n"); a.P1.Value != "3" || a.P1.Provenance != Confirmed || a.P2.Value != "40" {
		t.Errorf("conf: %+v %+v", a.P1, a.P2)
	}
	for _, txt := range []string{"decl\n", "hand\n", "edited\n", "edsrc\n"} {
		p := filepath.Join(by[txt].Dir, "answers.toml")
		if after := dayFiles(t, s, 2026, 7)[p]; after != before[p] {
			t.Errorf("%q changed:\n%s\n->\n%s", txt, before[p], after)
		}
	}
	// History: every write appended.
	if h, _, _ := s.History(by["wrong\n"]); len(h) < 2 || h[len(h)-1].Answers.P1.Value != "100" {
		t.Errorf("history: %+v", h)
	}
	// The listing: withdrawn ones are out, restorable.
	out, _ := s.Retired(2026, 7)
	hows := map[key]string{}
	for _, r := range out {
		hows[key{text[r.Entry.ID], r.Part}] = r.How
	}
	if hows[key{"gone\n", 0}] != HowWithdrawn || hows[key{"half\n", 2}] != HowWithdrawn || hows[key{"decl\n", 0}] != HowDeclined {
		t.Errorf("retired: %+v", hows)
	}

	// Not suggested again: another refresh, Suggest and SuggestNew leave it.
	again, err := s.Refresh(2026, 7, page, "http/new", later, false)
	if err != nil || len(again.Changes) != 0 || len(again.NewSamples) != 0 {
		t.Fatalf("second refresh: %+v %v", again, err)
	}
	back := []puzzle.Sample{sm(1, "gone\n", "5"), sm(2, "half\n", "8")}
	if got, err := s.Suggest(2026, 7, back, "http/x", later); err != nil || len(got) != 0 {
		t.Fatalf("Suggest brought it back: %+v %v", got, err)
	}
	if got, err := s.SuggestNew(2026, 7, back, "http/x", later); err != nil || len(got) != 0 {
		t.Fatalf("SuggestNew brought it back: %+v %v", got, err)
	}

	// Restore: as it was before the withdrawal.
	if err := s.Restore(by["gone\n"], 0); err != nil {
		t.Fatal(err)
	}
	if a := load("gone\n"); a.Out() || a.P1.Value != "5" || a.P2.Value != "6" || a.P1.Provenance != Suggested {
		t.Errorf("gone restored: %+v", a)
	}
	if err := s.Restore(by["half\n"], 2); err != nil {
		t.Fatal(err)
	}
	if a := load("half\n"); a.DeclinedP2 != nil || a.P2 == nil || a.P2.Value != "8" {
		t.Errorf("half restored: %+v", a)
	}
}

// Without suggestions left to compare, a day is untouched, and a refresh of
// an empty day is nothing.
func TestRefreshNothing(t *testing.T) {
	s := Store{Root: t.TempDir()}
	if res, err := s.Refresh(2026, 8, []puzzle.Sample{sm(1, "x\n", "1")}, "http/p", now, true); err != nil || len(res.Changes) != 0 || len(res.NewSamples) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(s.dayDir(2026, 8)); !os.IsNotExist(err) {
		t.Fatalf("a dry run made the day: %v", err)
	}
}
