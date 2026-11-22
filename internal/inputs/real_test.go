package inputs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
)

// TestRealSampleSuggestions measures the sample heuristic against the
// owner's hand-confirmed samples (opt-in: AOC_REAL_DATA is a data dir with
// both the cached puzzle pages and confirmed samples; skips without it).
// Only counts and reasons are logged, never puzzle content.
//
// A confirmed sample counts as found when a suggestion for its part has the
// same input and answer. The floor guards against regressions; raise it when
// the heuristic improves.
func TestRealSampleSuggestions(t *testing.T) {
	root := os.Getenv("AOC_REAL_DATA")
	if root == "" {
		t.Skip("set AOC_REAL_DATA to a data dir with real pages and confirmed samples")
	}
	s := Store{Root: root}
	years, _ := filepath.Glob(filepath.Join(root, "http", "[0-9][0-9][0-9][0-9]"))
	found, total, suggested, wasted := 0, 0, 0, 0
	reasons := map[string]int{}
	for _, yd := range years {
		var year int
		fmt.Sscan(filepath.Base(yd), &year)
		for day := 1; day <= 25; day++ {
			page, ok := latestPage(filepath.Join(yd, fmt.Sprintf("d%02d", day)))
			if !ok {
				continue
			}
			sugg := page.Samples()
			samples, _ := s.Samples(year, day)
			used := make([]bool, len(sugg))
			for _, e := range samples {
				in, err := os.ReadFile(e.InputPath())
				if err != nil {
					continue
				}
				for p := 1; p <= 2; p++ {
					a := e.Answers.Part(p)
					if a == nil || a.Provenance != Confirmed {
						continue
					}
					total++
					why := "no suggestion for the part"
					for i, sg := range sugg {
						if sg.Part != p {
							continue
						}
						sameIn, sameAns := norm(sg.Input) == norm(string(in)), sg.Answer == a.Value
						switch {
						case sameIn && sameAns:
							why, used[i] = "", true
						case sameIn && why != "":
							why = "right input, other answer"
						case sameAns && why == "no suggestion for the part":
							why = "right answer, other input"
						case why == "no suggestion for the part":
							why = "other input and answer"
						}
						if why == "" {
							break
						}
					}
					if why == "" {
						found++
					} else {
						reasons[why]++
						t.Logf("%d day %d part %d: %s (%d suggestion(s))", year, day, p, why, len(sugg))
					}
				}
			}
			suggested += len(sugg)
			for _, u := range used {
				if !u {
					wasted++
				}
			}
		}
	}
	if total == 0 {
		t.Skip("no confirmed samples next to the pages")
	}
	var rs []string
	for k, v := range reasons {
		rs = append(rs, fmt.Sprintf("%s: %d", k, v))
	}
	sort.Strings(rs)
	t.Logf("found %d of %d confirmed samples; %d suggestions, %d matching none (%s)", found, total, suggested, wasted, strings.Join(rs, ", "))
	if found < 44 {
		t.Errorf("found %d of %d confirmed samples, fewer than before (44)", found, total)
	}
}

func norm(s string) string { return strings.TrimRight(s, "\n ") }

// latestPage is the day's most complete cached puzzle page (most parts,
// then newest).
func latestPage(dir string) (puzzle.Page, bool) {
	files, _ := filepath.Glob(filepath.Join(dir, "*-puzzle.html"))
	sort.Strings(files)
	var best puzzle.Page
	ok := false
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if p := puzzle.Parse(b); p.Parts() > 0 && p.Parts() >= best.Parts() {
			best, ok = p, true
		}
	}
	return best, ok
}
