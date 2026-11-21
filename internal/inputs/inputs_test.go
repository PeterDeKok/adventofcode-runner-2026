package inputs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-2026/internal/puzzle"
)

var now = time.Date(2026, 12, 1, 5, 0, 5, 0, time.UTC)

func TestAddIsContentAddressedAndIdempotent(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e, err := s.Add(2026, 1, []byte("1\n2\n"), Answers{Kind: KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != ID([]byte("1\n2\n")) || !strings.HasSuffix(e.Dir, filepath.Join("inputs", "2026", "d01", e.ID)) {
		t.Fatalf("%+v", e)
	}
	if err := s.Accept(e, 1, "3", "http/x", now); err != nil {
		t.Fatal(err)
	}
	// Re-adding never clobbers known answers.
	e2, err := s.Add(2026, 1, []byte("1\n2\n"), Answers{Kind: KindInput})
	if err != nil || !e2.Answers.P1.Proven() || !e2.Answers.Personal {
		t.Fatalf("%+v %v", e2.Answers, err)
	}
	p, ok, err := s.Personal(2026, 1)
	if !ok || err != nil || p.ID != e.ID {
		t.Fatal("personal not found")
	}
	b, _ := os.ReadFile(filepath.Join(e.Dir, "answers.toml"))
	if !strings.Contains(string(b), "schema = 1") {
		t.Fatalf("answers.toml without schema:\n%s", b)
	}
}

func TestHandPlacedInputIsPickedUp(t *testing.T) {
	s := Store{Root: t.TempDir()}
	content := []byte("shared by a teammate\n")
	dir := filepath.Join(s.Root, "inputs", "2026", "d02", ID(content))
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "input.txt"), content, 0o600)
	os.WriteFile(filepath.Join(dir, "answers.toml"), []byte("schema = 1\nkind = \"input\"\nowner = \"alice\"\n[p1]\nvalue = \"9\"\nprovenance = \"attested\"\n"), 0o600)
	all, errs := s.List(2026, 2)
	if len(errs) != 0 || len(all) != 1 || all[0].Answers.Owner != "alice" || !all[0].Answers.P1.Proven() {
		t.Fatalf("%+v %v", all, errs)
	}
	if _, err := s.Find(2026, 2, all[0].ID[:6]); err != nil {
		t.Fatal(err)
	}
}

func TestSuggestConfirmReject(t *testing.T) {
	s := Store{Root: t.TempDir()}
	samples := []puzzle.Sample{{Part: 1, Input: "a\n", Answer: "1"}, {Part: 2, Input: "a\n", Answer: "2"}}
	got, err := s.Suggest(2026, 3, samples, "src", now)
	if err != nil || len(got) != 2 || got[1].Answers.P2.Provenance != Suggested {
		t.Fatalf("%+v %v", got, err)
	}
	e := got[0]
	if err := s.Confirm(e, 1, "", now); err != nil {
		t.Fatal(err)
	}
	// A re-scrape with a different suggestion leaves confirmed parts alone.
	if _, err := s.Suggest(2026, 3, []puzzle.Sample{{Part: 1, Input: "b\n", Answer: "5"}}, "src", now); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Samples(2026, 3)
	if len(all) != 1 || all[0].Answers.P1.Value != "1" || all[0].Answers.P1.Provenance != Confirmed {
		t.Fatalf("%+v", all)
	}
	if err := s.Confirm(all[0], 2, "20", now); err != nil {
		t.Fatal(err)
	}
	all, _ = s.Samples(2026, 3)
	if all[0].Answers.P2.Value != "20" {
		t.Fatal("override not applied")
	}
	if err := s.Reject(all[0], 2); err != nil {
		t.Fatal(err)
	}
	all, _ = s.Samples(2026, 3)
	if all[0].Answers.P2 != nil {
		t.Fatal("reject failed")
	}
}
