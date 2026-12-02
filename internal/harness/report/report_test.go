package report

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	const tok = "0123abcd"
	cases := []struct {
		raw  string
		want time.Duration
		ok   bool
	}{
		{tok + ":1500\n", 1500, true},
		{tok + ":0", 0, true},
		{"  " + tok + ":42  \n", 42, true},
		{"other:99\n" + tok + ":7\n", 7, true},     // another token is ignored
		{"garbage\n3:x\n" + tok + ":8\n", 8, true}, // so is noise
		{"other:99\n", 0, false},                   // token mismatch only
		{tok + ":-5\n", 0, false},
		{tok + ":12ms\n", 0, false},
		{tok + ":1\n" + tok + ":2\n", 0, false}, // two solve calls reported: invalid
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := Parse([]byte(c.raw), tok)
		if got != c.want || ok != c.ok {
			t.Errorf("Parse(%q) = %v %v, want %v %v", c.raw, got, ok, c.want, c.ok)
		}
	}
	if _, ok := Parse([]byte(":5\n"), ""); ok {
		t.Error("an empty token matched")
	}
}

func TestReportFile(t *testing.T) {
	f, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := os.Stat(f.Name()); !os.IsNotExist(err) {
		t.Fatalf("report file still linked: %v", err)
	}
	f.WriteString(strings.Repeat("x", Max+100))
	if n := len(Read(f)); n != Max {
		t.Fatalf("read %d bytes, want the first %d", n, Max)
	}
	tok := NewToken()
	if len(tok) != 32 || tok == NewToken() {
		t.Fatalf("token %q", tok)
	}
	if EnvVar(tok) != "AOC_HARNESS_REPORT=3:"+tok {
		t.Fatal(EnvVar(tok))
	}
}
