package inputs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// addSample stores an invented sample with a confirmed answer per part
// ("" none).
func addSample(t *testing.T, s Store, text, p1, p2 string) Entry {
	t.Helper()
	e, err := s.Add(2026, 9, []byte(text), Answers{Kind: KindSample})
	if err != nil {
		t.Fatal(err)
	}
	for p, v := range map[int]string{1: p1, 2: p2} {
		if v != "" {
			if err := s.Confirm(e, p, v, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	e, err = s.load(2026, 9, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func reload(t *testing.T, s Store, e Entry) Entry {
	t.Helper()
	e, err := s.load(e.Year, e.Day, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Params round-trip through answers.toml per part, as [pN.params], and the
// ID stays the text's hash.
func TestParamsRoundTrip(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e := addSample(t, s, "..#\n#..\n", "16", "50")
	if err := s.SetParams(e, 1, map[string]string{"steps": "6"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetParams(e, 2, map[string]string{"steps": "10", "size": "11,7"}); err != nil {
		t.Fatal(err)
	}
	got := reload(t, s, e)
	if got.ID != ID([]byte("..#\n#..\n")) {
		t.Fatal("the ID changed")
	}
	if !SameParams(got.Answers.P1.Params, map[string]string{"steps": "6"}) || ParamsText(got.Answers.P2.Params) != "size=11,7 steps=10" {
		t.Fatalf("%+v %+v", got.Answers.P1, got.Answers.P2)
	}
	b, _ := os.ReadFile(filepath.Join(e.Dir, "answers.toml"))
	if !strings.Contains(string(b), "[p1.params]") || !strings.Contains(string(b), `steps = "6"`) || got.Answers.Schema != 1 {
		t.Fatalf("answers.toml:\n%s", b)
	}
	// Clearing removes the table.
	if err := s.SetParams(e, 1, nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(e.Dir, "answers.toml"))
	if strings.Contains(string(b), "[p1.params]") || reload(t, s, e).Answers.P1.Params != nil {
		t.Fatalf("not cleared:\n%s", b)
	}
	// Each change is a history snapshot with the params as they became.
	h, _, err := s.History(e)
	if err != nil || len(h) < 3 {
		t.Fatal(len(h), err)
	}
	last := h[len(h)-1].Answers
	prev := h[len(h)-2].Answers
	if last.P1.Params != nil || prev.P1.Params["steps"] != "6" || prev.P2.Params["size"] != "11,7" {
		t.Fatalf("history: %+v / %+v", prev.P1, last.P1)
	}
	// The same params again writes nothing.
	n := len(h)
	s.SetParams(e, 2, map[string]string{"size": "11,7", "steps": "10"})
	if h, _, _ := s.History(e); len(h) != n {
		t.Fatal("an unchanged write made a snapshot")
	}
}

// Real inputs never carry params: the store refuses them, through any write.
func TestParamsRefusedOnInputs(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e, err := s.Add(2026, 9, []byte("my own input\n"), Answers{Kind: KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Accept(e, 1, "42", "http/x", now)
	if err := s.SetParams(e, 1, map[string]string{"steps": "6"}); err == nil {
		t.Fatal("params set on an input")
	}
	err = s.Update(e, func(a *Answers, _ bool) error {
		a.P1.Params = map[string]string{"steps": "6"}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "samples only") {
		t.Fatalf("Update let params onto an input: %v", err)
	}
	if reload(t, s, e).Answers.P1.Params != nil {
		t.Fatal("stored anyway")
	}
	// A hand edit that put some there does not stop unrelated writes.
	path := filepath.Join(e.Dir, "answers.toml")
	b, _ := os.ReadFile(path)
	os.WriteFile(path, append(b, "\n[p1.params]\nsteps = \"6\"\n"...), 0o644)
	if err := s.Accept(reload(t, s, e), 2, "43", "http/y", now); err != nil {
		t.Fatalf("an accepted answer was refused for a hand edit: %v", err)
	}
}

func TestParamRules(t *testing.T) {
	ok := []map[string]string{
		nil, {}, {"steps": "6"}, {"a": ""}, {"size": "11,7"}, {"x_1": "a b"},
		{strings.Repeat("n", 32): strings.Repeat("v", 256)},
	}
	for _, p := range ok {
		if err := ValidateParams(p); err != nil {
			t.Errorf("%v refused: %v", p, err)
		}
	}
	many := map[string]string{}
	for i := 0; i < 17; i++ {
		many["p"+strings.Repeat("x", i)] = "1"
	}
	bad := []map[string]string{
		{"Steps": "6"}, {"1x": "1"}, {"_x": "1"}, {"st-eps": "1"}, {"": "1"}, {"é": "1"},
		{strings.Repeat("n", 33): "1"}, {"v": strings.Repeat("v", 257)},
		{"v": "a\nb"}, {"v": "a\rb"}, {"v": "a\x00b"}, many,
	}
	for _, p := range bad {
		if err := ValidateParams(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
	s := Store{Root: t.TempDir()}
	e := addSample(t, s, "rules\n", "1", "")
	if err := s.SetParams(e, 1, map[string]string{"Bad": "1"}); err == nil {
		t.Error("SetParams took a bad name")
	}
	if err := s.SetParams(e, 2, map[string]string{"steps": "1"}); err == nil {
		t.Error("params on a part without an answer")
	}
}

// Declining or deleting a part keeps its params with its answer; a
// restore (or confirming it again) brings them back.
func TestParamsKeptThroughDeclineAndRestore(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e := addSample(t, s, "grid\n", "16", "50")
	s.SetParams(e, 1, map[string]string{"steps": "6"})
	s.SetParams(e, 2, map[string]string{"steps": "10"})
	if whole, err := s.Delete(reload(t, s, e), 2, now); err != nil || whole {
		t.Fatal(whole, err)
	}
	got := reload(t, s, e).Answers
	if got.P2 != nil || got.DeclinedP2.Answer.Params["steps"] != "10" {
		t.Fatalf("%+v %+v", got.P2, got.DeclinedP2)
	}
	if err := s.Restore(reload(t, s, e), 2); err != nil {
		t.Fatal(err)
	}
	if p := reload(t, s, e).Answers.P2.Params; p["steps"] != "10" {
		t.Fatalf("restored without params: %v", p)
	}
	// The whole sample out and back.
	if _, err := s.Delete(reload(t, s, e), 0, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(reload(t, s, e), 0); err != nil {
		t.Fatal(err)
	}
	got = reload(t, s, e).Answers
	if got.P1.Params["steps"] != "6" || got.P2.Params["steps"] != "10" {
		t.Fatalf("%+v %+v", got.P1, got.P2)
	}
	// Confirming (with a corrected answer) keeps them too.
	if err := s.Confirm(reload(t, s, e), 1, "17", now); err != nil {
		t.Fatal(err)
	}
	if p := reload(t, s, e).Answers.P1; p.Value != "17" || p.Params["steps"] != "6" {
		t.Fatalf("%+v", p)
	}
	// A part declined, then confirmed again, comes back with its params.
	s.Delete(reload(t, s, e), 2, now)
	if err := s.Confirm(reload(t, s, e), 2, "50", now); err != nil {
		t.Fatal(err)
	}
	if p := reload(t, s, e).Answers.P2; p == nil || p.Params["steps"] != "10" {
		t.Fatalf("%+v", p)
	}
}

// Editing keeps the params (also onto new text); EditParams sets them.
func TestParamsThroughEdit(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e := addSample(t, s, "old text\n", "16", "")
	s.SetParams(e, 1, map[string]string{"steps": "6"})
	ne, err := s.Edit(reload(t, s, e), []byte("new text\n"), [3]string{"", "16", ""}, now)
	if err != nil {
		t.Fatal(err)
	}
	if p := ne.Answers.P1.Params; p["steps"] != "6" {
		t.Fatalf("new text lost the params: %v", p)
	}
	ne, err = s.EditParams(ne, []byte("new text\n"), [3]string{"", "16", "50"}, &[3]map[string]string{1: {"steps": "7"}, 2: {"steps": "10"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if ne.Answers.P1.Params["steps"] != "7" || ne.Answers.P2.Params["steps"] != "10" {
		t.Fatalf("%+v %+v", ne.Answers.P1, ne.Answers.P2)
	}
	if _, err := s.EditParams(ne, []byte("new text\n"), [3]string{"", "16", ""}, &[3]map[string]string{2: {"steps": "10"}}, now); err == nil {
		t.Fatal("params for a part without an answer")
	}
	if _, err := s.EditParams(ne, []byte("new text\n"), [3]string{"", "16", ""}, &[3]map[string]string{1: {"Steps": "1"}}, now); err == nil {
		t.Fatal("a bad name through EditParams")
	}
	// Empty params clear them.
	ne, err = s.EditParams(ne, []byte("new text\n"), [3]string{"", "16", "50"}, &[3]map[string]string{}, now)
	if err != nil || ne.Answers.P1.Params != nil || ne.Answers.P2.Params != nil {
		t.Fatalf("%v %+v", err, ne.Answers)
	}
}
