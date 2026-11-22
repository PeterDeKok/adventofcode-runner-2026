package tui

import (
	"errors"
	"strings"
	"testing"
)

func TestDecoder(t *testing.T) {
	var d decoder
	got := d.feed([]byte("a\x1b[A\x1b[B\r\x7f\x1b[3~\x1b[200~pasted\ntext\x1b[201~é\x03"))
	want := []Key{{Kind: KeyRune, Rune: 'a'}, {Kind: KeyUp}, {Kind: KeyDown}, {Kind: KeyEnter}, {Kind: KeyBackspace}, {Kind: KeyDelete},
		{Kind: KeyPaste, Text: "pasted\ntext"}, {Kind: KeyRune, Rune: 'é'}, {Kind: KeyCtrlC}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("key %d: %+v want %+v", i, got[i], want[i])
		}
	}
	// A sequence split across reads, and a paste split across reads.
	if k := d.feed([]byte("\x1b[")); len(k) != 0 {
		t.Fatalf("partial: %+v", k)
	}
	if k := d.feed([]byte("C")); len(k) != 1 || k[0].Kind != KeyRight {
		t.Fatalf("completed: %+v", k)
	}
	d.feed([]byte("\x1b[200~ab"))
	d.feed([]byte("cd\x1b[20"))
	if k := d.feed([]byte("1~")); len(k) != 1 || k[0].Text != "abcd" {
		t.Fatalf("split paste: %+v", k)
	}
	// A lone ESC is an ESC after the pause.
	if k := d.feed([]byte("\x1b")); len(k) != 0 || !d.pending() {
		t.Fatal("lone esc decided too early")
	}
	if k := d.flush(); len(k) != 1 || k[0].Kind != KeyEsc {
		t.Fatalf("flush: %+v", k)
	}
	// A multi-byte rune split across reads.
	e := []byte("é")
	if k := d.feed(e[:1]); len(k) != 0 {
		t.Fatal("half a rune")
	}
	if k := d.feed(e[1:]); len(k) != 1 || k[0].Rune != 'é' {
		t.Fatalf("rune: %+v", k)
	}
}

func TestSelect(t *testing.T) {
	f := NewFake().Press(KeyDown, KeyDown, KeyUp, KeyEnter)
	opts := []Option{{"a", "alpha", "first"}, {"b", "beta", "second"}, {"c", "gamma", "third"}}
	v, nav, err := Select(f, Style{}, Page{Title: "T", Heading: "Pick", Help: "help text"}, opts, "a")
	if err != nil || nav != NavNext || v != "b" {
		t.Fatalf("%q %v %v", v, nav, err)
	}
	if !strings.Contains(f.Frames[0], "› alpha") || !strings.Contains(f.Frames[0], "help text") {
		t.Fatalf("frame:\n%s", f.Frames[0])
	}
	f = NewFake().Press(KeyEsc)
	if v, nav, _ := Select(f, Style{}, Page{}, opts, "c"); nav != NavBack || v != "c" {
		t.Fatalf("esc: %q %v", v, nav)
	}
	f = NewFake().Press(KeyCtrlC)
	if _, _, err := Select(f, Style{}, Page{}, opts, "a"); !errors.Is(err, ErrAborted) {
		t.Fatalf("ctrl-c: %v", err)
	}
}

func TestInput(t *testing.T) {
	notEmpty := func(s string) error {
		if s == "" {
			return errors.New("required")
		}
		return nil
	}
	f := NewFake().Press(KeyEnter).Type("helo").Press(KeyLeft).Type("l").Press(KeyEnd).Type("!").Press(KeyBackspace, KeyEnter)
	v, nav, err := Input(f, Style{}, Page{}, InputOptions{Validate: notEmpty})
	if err != nil || nav != NavNext || v != "hello" {
		t.Fatalf("%q %v %v", v, nav, err)
	}
	if !f.Saw("✗ required") {
		t.Fatal("validation error not shown")
	}
	// Secrets are never drawn; pasting works.
	f = NewFake().Paste("s3cr3t-value\n").Press(KeyEnter)
	v, _, _ = Input(f, Style{}, Page{}, InputOptions{Secret: true})
	if v != "s3cr3t-value" || f.Saw("s3cr3t") || !f.Saw("hidden: 12 characters") {
		t.Fatalf("secret: %q\n%s", v, f.Last())
	}
}

func TestList(t *testing.T) {
	rows := []Row{{Label: "General", Header: true}, {Label: "Contact", Value: "me@x"}, {Label: "Repo", Value: "~/r", Status: "ok"},
		{Label: "Team", Header: true}, {Label: "Stats repo", Value: "-"}}
	f := NewFake().Press(KeyDown, KeyDown, KeyEnter)
	a, err := List(f, Style{}, Page{Title: "settings"}, rows, 0, "sc", "hint")
	if err != nil || a.Kind != ListEdit || a.Index != 4 { // skips the header
		t.Fatalf("%+v %v", a, err)
	}
	f = NewFake().Type("s")
	if a, _ := List(f, Style{}, Page{}, rows, 1, "sc", ""); a.Kind != ListKey || a.Rune != 's' || a.Index != 1 {
		t.Fatalf("key: %+v", a)
	}
	if !strings.Contains(f.Last(), "GENERAL") || !strings.Contains(f.Last(), "› Contact") {
		t.Fatalf("frame:\n%s", f.Last())
	}
	f = NewFake().Type("q")
	if a, _ := List(f, Style{}, Page{}, rows, 1, "", ""); a.Kind != ListQuit {
		t.Fatalf("quit: %+v", a)
	}
}

func TestStyleOff(t *testing.T) {
	if NewStyle(func(string) string { return "1" }).Red("x") != "x" {
		t.Fatal("NO_COLOR ignored")
	}
	if StripANSI(Style{on: true}.Bold(Style{on: true}.Red("x"))) != "x" || Width(Style{on: true}.Green("abc")) != 3 {
		t.Fatal("strip/width")
	}
}

func TestTruncateKeepsStyles(t *testing.T) {
	st := Style{on: true}
	s := st.Green("✓") + " " + st.Dim("a long dim explanation")
	got := Truncate(s, 8)
	if Width(got) != 8 || StripANSI(got) != "✓ a lon…" || !strings.HasSuffix(got, "\x1b[0m") {
		t.Fatalf("%q (width %d)", got, Width(got))
	}
	if Truncate("short", 8) != "short" {
		t.Fatal("short text changed")
	}
}
