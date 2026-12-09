package runs

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)

// rec is a personal part 1 run of code c on input "in", n minutes after t0.
func rec(n int, code, answer, verdict string) Record {
	return Record{At: t0.Add(time.Duration(n) * time.Minute), Part: 1, Input: "in", Personal: true, Code: code, Answer: answer, Verdict: verdict}
}

func TestSameCodeDifferentAnswersDisagree(t *testing.T) {
	log := []Record{
		rec(1, "c1", "1", Unverified),
		rec(2, "c1", "7291", Unverified), // #2
		rec(3, "c2", "5", Unverified),
		rec(4, "c1", "7290", Unverified), // #4
		rec(5, "c1", "7291", Unverified), // #5
	}
	log[0].Code = "" // before code hashes: never compared, even though "1" differs
	ds := Disagreements(Sightings(log))
	if len(ds) != 1 {
		t.Fatalf("%+v", ds)
	}
	d, ok := ds[Group{Code: "c1", Input: "in", Part: 1}]
	if !ok {
		t.Fatalf("%+v", ds)
	}
	if got := d.Text(" · "); got != "#2 #5 7291 · #4 7290" {
		t.Fatalf("%q", got)
	}
}

// Different code giving different answers is just a code change.
func TestDifferentCodeIsNotADisagreement(t *testing.T) {
	log := []Record{rec(1, "c1", "7291", Unverified), rec(2, "c2", "7290", Unverified)}
	if ds := Disagreements(Sightings(log)); len(ds) != 0 {
		t.Fatalf("%+v", ds)
	}
}

// Failed and timed-out runs have no answer to compare; a failure's partial
// output is not an answer either.
func TestFailedRunsAreNotCompared(t *testing.T) {
	log := []Record{rec(1, "c1", "7291", Unverified), rec(2, "c1", "12", Failed), rec(3, "c1", "", TimedOut), rec(4, "c1", "13", TimedOut),
		rec(5, "c1", "14", Cancelled)}
	if ds := Disagreements(Sightings(log)); len(ds) != 0 {
		t.Fatalf("%+v", ds)
	}
	// A wrong run did answer: it is compared.
	log = append(log, rec(6, "c1", "7290", Wrong))
	if ds := Disagreements(Sightings(log)); len(ds) != 1 {
		t.Fatalf("%+v", ds)
	}
}

// Each input, part and solution is its own comparison; samples too.
func TestGroupsAreSeparate(t *testing.T) {
	a, b := rec(1, "c1", "7", Correct), rec(2, "c1", "8", Unverified)
	b.Input = "sample"
	c := rec(3, "c1", "9", Unverified)
	c.Part = 2
	d := rec(4, "c1", "10", Unverified)
	d.Solution = "fast"
	if ds := Disagreements(Sightings([]Record{a, b, c, d})); len(ds) != 0 {
		t.Fatalf("%+v", ds)
	}
	s1, s2 := rec(5, "c1", "3", Correct), rec(6, "c1", "4", Wrong)
	s1.Input, s2.Input, s1.Personal, s2.Personal = "sample", "sample", false, false
	ds := Disagreements(Sightings([]Record{a, b, c, d, s1, s2}))
	if got := ds[Group{Code: "c1", Input: "sample", Part: 1}].Text(", "); got != "#2 8, #5 3, #6 4" {
		t.Fatalf("%q", got)
	}
}

// A benchmark's runs count like runs, and are named by how many printed
// each answer.
func TestBenchSightingsAndRefCap(t *testing.T) {
	var ss []Sighting
	for i := 1; i <= 5; i++ {
		ss = append(ss, Sighting{Code: "c1", Input: "in", Part: 1, Answer: "7291", At: t0.Add(time.Duration(i) * time.Minute), Seq: i, Count: 1})
	}
	// A benchmark measured before the runs still comes after them: the
	// order is the sightings', not the clock's.
	ss = append(ss,
		Sighting{Code: "c1", Input: "in", Part: 1, Answer: "7290", At: t0, Count: 8},
		Sighting{Code: "c1", Input: "in", Part: 1, Answer: "7291", At: t0, Count: 5})
	d := Disagreements(ss)[Group{Code: "c1", Input: "in", Part: 1}]
	if got := d.Text(" · "); got != "#1 #2 #3 +2 bench×5 7291 · bench×8 7290" {
		t.Fatalf("%q", got)
	}
}

// Modes are compared with each other (debug code must not change the
// answer), and where they differ each run says its mode; runs without one
// ran as speed. Within one mode nothing extra is said.
func TestDisagreementsAcrossModes(t *testing.T) {
	log := []Record{
		rec(1, "c1", "8305", Unverified), // #1, before modes: speed
		rec(2, "c1", "8305", Unverified), // #2
		rec(3, "c1", "8306", Unverified), // #3
		rec(4, "c1", "8305", Unverified), // #4
	}
	log[1].Variant, log[2].Variant, log[3].Variant = "speed", "debug", "draw"
	d := Disagreements(Sightings(log))[Group{Code: "c1", Input: "in", Part: 1}]
	if got := d.Text(" · "); got != "#1 #2 speed #4 draw 8305 · #3 debug 8306" {
		t.Fatalf("%q", got)
	}
	log[2].Variant, log[3].Variant = "", ""
	d = Disagreements(Sightings(log))[Group{Code: "c1", Input: "in", Part: 1}]
	if got := d.Text(" · "); got != "#1 #2 #4 8305 · #3 8306" {
		t.Fatalf("one mode: %q", got)
	}
	// A benchmark is speed: a debug run beside it is labelled.
	ss := []Sighting{{Code: "c1", Input: "in", Part: 1, Answer: "1", Seq: 6, Count: 1, Variant: "debug"},
		{Code: "c1", Input: "in", Part: 1, Answer: "2", Count: 3, Variant: "speed"}}
	if got := Disagreements(ss)[Group{Code: "c1", Input: "in", Part: 1}].Text(", "); got != "#6 debug 1, bench×3 2" {
		t.Fatalf("with a benchmark: %q", got)
	}
}

// Profile runs never take part in the determinism check: they print the
// answer of a loop of solve calls (checked by the harness itself).
func TestSightingsLeaveProfileRunsOut(t *testing.T) {
	recs := []Record{
		{Code: "c", Input: "i", Part: 1, Answer: "1", Verdict: Correct, Variant: "speed"},
		{Code: "c", Input: "i", Part: 1, Answer: "2", Verdict: Unverified, Variant: VariantProfile},
	}
	ss := Sightings(recs)
	if len(ss) != 1 || ss[0].Answer != "1" {
		t.Fatalf("sightings %+v", ss)
	}
	if d := Disagreements(ss); len(d) != 0 {
		t.Fatalf("disagreements %+v", d)
	}
	if !recs[1].Profiled() || recs[0].Profiled() {
		t.Fatal("Profiled")
	}
}
