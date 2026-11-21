package submit

import (
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/realpages"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// Review item 5: every real answer response in the owner's cache must be
// classified (opt-in; skips without them).
func TestRealAnswerPages(t *testing.T) {
	counts := map[string]int{}
	for _, pg := range realpages.Load(t, "answer") {
		r := Classify(pg.Body)
		counts[r.Outcome]++
		if r.Outcome == submissions.Unknown {
			t.Errorf("%s: response not recognised", pg.Path)
		}
	}
	t.Logf("outcomes: %v", counts)
}
