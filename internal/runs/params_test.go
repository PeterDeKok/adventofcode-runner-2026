package runs

import (
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

// Two runs of the same code on the same sample with other params answered
// different questions: not compared. With the same params they are.
func TestParamsSplitDeterminismGroups(t *testing.T) {
	sample := func(n int, answer string, params map[string]string) Record {
		r := rec(n, "c1", answer, Correct)
		r.Personal, r.InputKind, r.Params = false, inputs.KindSample, params
		return r
	}
	log := []Record{
		sample(1, "16", map[string]string{"steps": "6"}),
		sample(2, "50", map[string]string{"steps": "10"}),
		sample(3, "16", map[string]string{"steps": "6"}),
	}
	if ds := Disagreements(Sightings(log)); len(ds) != 0 {
		t.Fatalf("runs with other params compared: %+v", ds)
	}
	log = append(log, sample(4, "17", map[string]string{"steps": "6"}))
	ds := Disagreements(Sightings(log))
	d, ok := ds[Group{Code: "c1", Input: "in", Part: 1, Params: "steps=6"}]
	if len(ds) != 1 || !ok || d.Text(" · ") != "#1 #3 16 · #4 17" {
		t.Fatalf("%+v", ds)
	}
}

func TestLabel(t *testing.T) {
	if got := Label("sample 3", map[string]string{"steps": "6", "size": "11,7"}); got != "sample 3 · size=11,7 steps=6" {
		t.Fatal(got)
	}
	if got := Label("sample 3", nil); got != "sample 3" {
		t.Fatal(got)
	}
}
