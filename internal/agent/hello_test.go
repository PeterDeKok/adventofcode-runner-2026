package agent

import (
	"encoding/json"
	"testing"
)

// The hello stays compatible both ways: an agent from before capabilities
// (no caps, no build) decodes as having none, so the host can say so; a
// newer agent's unknown capabilities are ignored by Has.
func TestHelloCapsCompat(t *testing.T) {
	var old Msg
	if err := json.Unmarshal([]byte(`{"kind":"hello","hello":{"protocol":3,"kernel":"6.6","cpus":2,"memory_kb":1024,"perf":false}}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Hello.Protocol != Version || old.Hello.Has(CapReport) || old.Hello.BuildName() != "an older aoc" {
		t.Fatalf("old hello: %+v", old.Hello)
	}
	b, _ := json.Marshal(Msg{Kind: "hello", Hello: &Hello{Protocol: Version, Caps: append([]string{"from-the-future"}, Caps...), Build: "aoc v9.9.9"}})
	var cur Msg
	if err := json.Unmarshal(b, &cur); err != nil {
		t.Fatal(err)
	}
	if !cur.Hello.Has(CapReport) || cur.Hello.Has("nope") || cur.Hello.BuildName() != "aoc v9.9.9" {
		t.Fatalf("hello: %+v", cur.Hello)
	}
	if old.Hello.StreamLimit() != 16<<20 || cur.Hello.StreamLimit() != 256<<20 {
		t.Fatalf("stream limits: old %d, current %d", old.Hello.StreamLimit(), cur.Hello.StreamLimit())
	}
}
