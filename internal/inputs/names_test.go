package inputs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
)

// FORMATS.md (generated from the struct tags) documents the label.
func TestFormatsDocumentsLabel(t *testing.T) {
	if md := formats.Markdown(); !strings.Contains(md, "`label`") {
		t.Fatal("answers.toml label missing from FORMATS.md")
	}
}

func TestSetNames(t *testing.T) {
	s := Store{Root: t.TempDir()}
	e, err := s.Add(2026, 3, []byte("a\nb\n"), Answers{Kind: KindSample})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNames(e, "  tiny one ", "bob"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Find(2026, 3, e.ID[:8])
	if got.Answers.Label != "tiny one" || got.Answers.Owner != "bob" || got.Answers.Kind != KindSample || got.Answers.Schema != AnswersSchema {
		t.Fatalf("%+v", got.Answers)
	}
	b, _ := os.ReadFile(filepath.Join(e.Dir, "answers.toml"))
	if !strings.Contains(string(b), `label = "tiny one"`) || !strings.Contains(string(b), "schema = 1") {
		t.Fatalf("answers.toml:\n%s", b)
	}
	if h, _, _ := s.History(e); len(h) == 0 || h[len(h)-1].Answers.Label != "tiny one" {
		t.Fatalf("history %+v", h)
	}
	for _, bad := range []string{"two\nlines", "c\rr", strings.Repeat("x", MaxName+1)} {
		if err := s.SetNames(e, bad, ""); err == nil {
			t.Errorf("label %q accepted", bad)
		}
		if err := s.SetNames(e, "", bad); err == nil {
			t.Errorf("owner %q accepted", bad)
		}
	}
	if err := s.SetNames(e, "", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Find(2026, 3, e.ID[:8]); got.Answers.Label != "" || got.Answers.Owner != "" {
		t.Fatalf("not cleared: %+v", got.Answers)
	}

	// A hand-placed input with no answers.toml gets one, as an input.
	content := []byte("placed\n")
	dir := filepath.Join(s.Root, "inputs", "2026", "d03", ID(content))
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "input.txt"), content, 0o600)
	h, err := s.Find(2026, 3, ID(content)[:8])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNames(h, "carol's", "carol"); err != nil {
		t.Fatal(err)
	}
	if h, _ = s.Find(2026, 3, ID(content)[:8]); h.Answers.Kind != KindInput || h.Answers.Label != "carol's" || h.Answers.Owner != "carol" {
		t.Fatalf("%+v", h.Answers)
	}
}

// An answers.toml written before the label field existed still reads.
func TestAnswersWithoutLabelRead(t *testing.T) {
	s := Store{Root: t.TempDir()}
	content := []byte("old\n")
	dir := filepath.Join(s.Root, "inputs", "2026", "d04", ID(content))
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "input.txt"), content, 0o600)
	os.WriteFile(filepath.Join(dir, "answers.toml"), []byte("schema = 1\nkind = \"input\"\nowner = \"dan\"\n"), 0o600)
	e, err := s.Find(2026, 4, ID(content)[:8])
	if err != nil || e.Answers.Label != "" || e.Answers.Owner != "dan" {
		t.Fatalf("%+v %v", e.Answers, err)
	}
}
