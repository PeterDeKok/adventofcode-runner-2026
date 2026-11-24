package runs

import (
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

func sampleRun(answer, verdict, expected, prov string) Record {
	return Record{Part: 1, Input: "s", InputKind: inputs.KindSample, Answer: answer, Verdict: verdict, Expected: expected, ExpectedProvenance: prov}
}

func sampleAnswers(p1 *inputs.Answer) inputs.Answers {
	return inputs.Answers{Kind: inputs.KindSample, P1: p1}
}

// A sample's expected answer corrected on the dashboard (samples confirm
// -answer) re-judges its past runs; a dropped one leaves them as recorded.
func TestRejudgeFollowsCorrectedSampleAnswer(t *testing.T) {
	fixed := sampleAnswers(&inputs.Answer{Value: "a b", Provenance: inputs.Confirmed})
	for _, c := range []struct {
		name     string
		r        Record
		a        inputs.Answers
		verdict  string
		expected string
	}{
		{"wrong becomes correct", sampleRun("a b", Wrong, "a c", inputs.Confirmed), fixed, Correct, "a b"},
		{"correct becomes wrong", sampleRun("a c", Correct, "a c", inputs.Confirmed), fixed, Wrong, "a b"},
		{"suggestion confirmed as is", sampleRun("a b", Correct, "a b", inputs.Suggested), fixed, Correct, "a b"},
		{"unverified gets judged", sampleRun("a b", Unverified, "", ""), fixed, Correct, "a b"},
		{"dropped answer keeps verdict", sampleRun("a c", Correct, "a c", inputs.Confirmed), sampleAnswers(nil), Correct, "a c"},
		{"failed stays failed", sampleRun("a b", Failed, "a c", inputs.Confirmed), fixed, Failed, "a c"},
	} {
		got := Rejudge(c.r, c.a)
		if got.Verdict != c.verdict || got.Expected != c.expected {
			t.Errorf("%s: %s against %q", c.name, got.Verdict, got.Expected)
		}
		if c.name == "suggestion confirmed as is" && got.ExpectedProvenance != inputs.Confirmed {
			t.Errorf("%s: provenance %s", c.name, got.ExpectedProvenance)
		}
	}
	// An input's verdict, once given, is never revisited.
	in := Record{Part: 1, InputKind: inputs.KindInput, Answer: "5", Verdict: Wrong, Expected: "4", ExpectedProvenance: inputs.Accepted}
	if got := Rejudge(in, inputs.Answers{Kind: inputs.KindInput, P1: &inputs.Answer{Value: "5", Provenance: inputs.Accepted}}); got.Verdict != Wrong {
		t.Errorf("input re-judged: %+v", got)
	}
}
