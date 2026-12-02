package inputs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
)

func sm(part int, in, ans string) puzzle.Sample {
	return puzzle.Sample{Part: part, Input: in, Answer: ans}
}

func ids(es []Entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.ID[:6])
	}
	return strings.Join(out, " ")
}

// A declined suggestion stays declined: the part 2 fetch (Suggest) and a
// re-read of old pages (SuggestNew) skip it for every part.
func TestDeclineIsRemembered(t *testing.T) {
	s := Store{Root: t.TempDir()}
	got, err := s.Suggest(2026, 5, []puzzle.Sample{sm(1, "diagram\n", "7"), sm(1, "real\n", "3")}, "http/p1", now)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	diagram := got[0]
	whole, err := s.Decline(diagram, 1, now)
	if err != nil || !whole {
		t.Fatal(whole, err)
	}
	if list, _ := s.Samples(2026, 5); ids(list) != ID([]byte("real\n"))[:6] {
		t.Fatalf("samples after decline: %s", ids(list))
	}
	// Part 1 again, then the part 2 fetch suggesting it for part 2.
	again, err := s.Suggest(2026, 5, []puzzle.Sample{sm(1, "diagram\n", "7"), sm(2, "diagram\n", "9")}, "http/p2", now)
	if err != nil || len(again) != 0 {
		t.Fatalf("came back: %+v %v", again, err)
	}
	if fresh, err := s.SuggestNew(2026, 5, []puzzle.Sample{sm(2, "diagram\n", "9")}, "http/p2", now); err != nil || len(fresh) != 0 {
		t.Fatalf("SuggestNew brought it back: %+v %v", fresh, err)
	}
	e, _ := s.Find(2026, 5, diagram.ID)
	a := e.Answers
	if a.Declined == nil || a.Declined.How != HowDeclined || a.Declined.At == "" || a.Declined.Source != "http/p1" || a.P2 != nil || a.P1 == nil {
		t.Fatalf("%+v %+v", a, a.Declined)
	}
	out, err := s.Retired(2026, 5)
	if err != nil || len(out) != 1 || out[0].Entry.ID != diagram.ID || out[0].Part != 0 || out[0].How != HowDeclined {
		t.Fatalf("%+v %v", out, err)
	}
	// Restore undoes it: the suggestion is back as it was.
	if err := s.Restore(e, 0); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Samples(2026, 5); len(list) != 2 {
		t.Fatalf("after restore: %s", ids(list))
	}
	if err := s.Restore(e, 0); err == nil {
		t.Fatal("restoring a sample in play should say it is not out")
	}
}

// Declining a part whose other part is a confirmed sample takes only that
// part out, remembered for that part.
func TestDeclineOnePart(t *testing.T) {
	s := Store{Root: t.TempDir()}
	got, _ := s.Suggest(2026, 6, []puzzle.Sample{sm(1, "x\n", "1"), sm(2, "x\n", "2")}, "http/p", now)
	e := got[0]
	if err := s.Confirm(e, 1, "", now); err != nil {
		t.Fatal(err)
	}
	whole, err := s.Decline(e, 2, now)
	if err != nil || whole {
		t.Fatal(whole, err)
	}
	list, _ := s.Samples(2026, 6)
	if len(list) != 1 || list[0].Answers.P2 != nil || list[0].Answers.P1.Provenance != Confirmed {
		t.Fatalf("%+v", list)
	}
	if d := list[0].Answers.DeclinedP2; d == nil || d.How != HowDeclined || d.Answer.Value != "2" || d.Answer.Source != "http/p" {
		t.Fatalf("%+v", d)
	}
	if again, _ := s.Suggest(2026, 6, []puzzle.Sample{sm(2, "x\n", "2")}, "http/p", now); len(again) != 0 {
		t.Fatalf("part 2 came back: %+v", again)
	}
	out, _ := s.Retired(2026, 6)
	if len(out) != 1 || out[0].Part != 2 || out[0].Source != "http/p" {
		t.Fatalf("%+v", out)
	}
	if err := s.Restore(list[0], 2); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Find(2026, 6, e.ID)
	if e.Answers.P2 == nil || e.Answers.P2.Provenance != Suggested || e.Answers.DeclinedP2 != nil {
		t.Fatalf("%+v", e.Answers)
	}
	// With the other part only suggested, declining one part declines the sample.
	if whole, err := s.Decline(e, 1, now); err != nil || !whole {
		t.Fatal(whole, err)
	}
}

// Deleting a sample's last part deletes the sample: no entry is left
// without answers, and it is not suggested again.
func TestDeleteLeavesNoHusk(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e, _ := s.Add(2026, 7, []byte("mine\n"), Answers{Kind: KindSample})
	if err := s.Confirm(e, 1, "5", now); err != nil {
		t.Fatal(err)
	}
	if err := s.Confirm(e, 2, "6", now); err != nil {
		t.Fatal(err)
	}
	if whole, err := s.Delete(e, 2, now); err != nil || whole {
		t.Fatal(whole, err)
	}
	if whole, err := s.Delete(e, 1, now); err != nil || !whole {
		t.Fatal(whole, err)
	}
	if list, _ := s.Samples(2026, 7); len(list) != 0 {
		t.Fatalf("%s", ids(list))
	}
	e, _ = s.Find(2026, 7, e.ID)
	if e.Answers.Declined == nil || e.Answers.Declined.How != HowDeleted || e.Answers.P1 == nil {
		t.Fatalf("%+v", e.Answers)
	}
	if again, _ := s.Suggest(2026, 7, []puzzle.Sample{sm(1, "mine\n", "5")}, "http/p", now); len(again) != 0 {
		t.Fatalf("%+v", again)
	}
	out, _ := s.Retired(2026, 7)
	if len(out) != 2 { // the sample, and its part 2 deleted before
		t.Fatalf("%+v", out)
	}
	if err := s.Restore(e, 0); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Find(2026, 7, e.ID)
	if e.Answers.Out() || e.Answers.P1.Value != "5" || e.Answers.P2.Value != "6" || e.Answers.DeclinedP2 != nil {
		t.Fatalf("%+v", e.Answers)
	}
}

// A sample left without answers by a drop from before declines were
// remembered is out without being rewritten: not listed, not suggested
// again, listed as dropped, and a restore finds its answers in its history.
func TestOldHuskIsOut(t *testing.T) {
	s := Store{Root: t.TempDir()}
	got, _ := s.Suggest(2026, 8, []puzzle.Sample{sm(1, "block\n", "4")}, "http/p1", now)
	e := got[0]
	// The old reject: the part's answer removed, nothing else.
	if err := s.Update(e, func(a *Answers, _ bool) error { a.P1 = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.Dir, "answers.toml")
	before, _ := os.ReadFile(path)
	if list, _ := s.Samples(2026, 8); len(list) != 0 {
		t.Fatalf("husk listed: %s", ids(list))
	}
	if again, _ := s.Suggest(2026, 8, []puzzle.Sample{sm(2, "block\n", "8")}, "http/p2", now); len(again) != 0 {
		t.Fatalf("husk suggested again: %+v", again)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("husk rewritten:\n%s", after)
	}
	out, _ := s.Retired(2026, 8)
	if len(out) != 1 || out[0].How != HowDropped || out[0].At == "" {
		t.Fatalf("%+v", out)
	}
	if err := s.Restore(e, 0); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Find(2026, 8, e.ID)
	if e.Answers.P1 == nil || e.Answers.P1.Value != "4" || e.Answers.P1.Provenance != Suggested {
		t.Fatalf("%+v", e.Answers)
	}
}

// Editing the text makes a new, confirmed sample linked to the old one,
// which goes out as edited and is never suggested again.
func TestEditMakesANewSample(t *testing.T) {
	s := Store{Root: t.TempDir()}
	got, _ := s.Suggest(2026, 9, []puzzle.Sample{sm(1, "a b\n", "3"), sm(1, "other\n", "1")}, "http/p1", now)
	orig := got[0]
	if err := s.SetNames(orig, "the first", ""); err != nil {
		t.Fatal(err)
	}
	orig, _ = s.Find(2026, 9, orig.ID)
	ne, err := s.Edit(orig, []byte("a\r\nb\n\n\n"), [3]string{"", "2", ""}, now)
	if err != nil {
		t.Fatal(err)
	}
	if ne.ID != ID([]byte("a\nb\n")) {
		t.Fatalf("text not normalized: %s", ne.ID[:6])
	}
	if a := ne.Answers; a.EditedFrom != orig.ID || a.Label != "the first" || a.P1 == nil || a.P1.Value != "2" || a.P1.Provenance != Confirmed || a.P2 != nil {
		t.Fatalf("%+v", a)
	}
	old, _ := s.Find(2026, 9, orig.ID)
	if d := old.Answers.Declined; d == nil || d.How != HowEdited || d.ReplacedBy != ne.ID {
		t.Fatalf("%+v", d)
	}
	if again, _ := s.Suggest(2026, 9, []puzzle.Sample{sm(1, "a b\n", "3"), sm(2, "a b\n", "5")}, "http/p2", now); len(again) != 0 {
		t.Fatalf("the old text came back: %+v", again)
	}
	if o, ok := s.Origin(ne); !ok || o.ID != orig.ID {
		t.Fatalf("origin %v %v", o.ID, ok)
	}
	// Edited again: the origin is still the first text.
	ne2, err := s.Edit(ne, []byte("a\nc"), [3]string{"", "2", "4"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := s.Origin(ne2); !ok || o.ID != orig.ID {
		t.Fatalf("origin of the second edit: %v %v", o.ID[:6], ok)
	}
	if list, _ := s.Samples(2026, 9); len(list) != 2 {
		t.Fatalf("%s", ids(list))
	}

	// Text of another sample in play, or of an input: refused.
	if _, err := s.Edit(ne2, []byte("other\n"), [3]string{"", "1", ""}, now); err == nil || !strings.Contains(err.Error(), "already sample") {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := s.Add(2026, 9, []byte("mine\n"), Answers{Kind: KindInput, Personal: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Edit(ne2, []byte("mine"), [3]string{"", "1", ""}, now); err == nil || !strings.Contains(err.Error(), "input") {
		t.Fatalf("input: %v", err)
	}
	if _, err := s.Edit(ne2, []byte("x\n"), [3]string{}, now); err == nil {
		t.Fatal("an edit without any answer should be refused")
	}
	if _, err := s.Edit(ne2, []byte("\n\n"), [3]string{"", "1", ""}, now); err == nil {
		t.Fatal("blank text should be refused")
	}

	// The same text: only the answers change; an empty one takes that part out.
	same, err := s.Edit(ne2, []byte("a\nc\n"), [3]string{"", "7", ""}, now)
	if err != nil || same.ID != ne2.ID || same.Answers.P1.Value != "7" || same.Answers.P2 != nil || same.Answers.DeclinedP2 == nil {
		t.Fatalf("%+v %v", same.Answers, err)
	}

	// Back to the first text: that sample comes back with these answers.
	back, err := s.Edit(same, []byte("a b\n"), [3]string{"", "3", ""}, now)
	if err != nil || back.ID != orig.ID || back.Answers.Out() || back.Answers.P1.Value != "3" || back.Answers.P1.Provenance != Confirmed {
		t.Fatalf("%+v %v", back.Answers, err)
	}
	if o, ok := s.Origin(back); ok {
		t.Fatalf("the first text has no origin, got %s", o.ID[:6])
	}
	list, _ := s.Samples(2026, 9)
	if len(list) != 2 { // the first text, and "other"
		t.Fatalf("%s", ids(list))
	}
}
