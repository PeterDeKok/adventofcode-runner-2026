package puzzle

import (
	"regexp"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/realpages"
)

// Review item 5: the parser checked against real pages from the owner's own
// cache (opt-in; skips without them). Only structural facts are asserted, so
// no puzzle content needs to live in the repo.
func TestRealPuzzlePages(t *testing.T) {
	pages := realpages.Load(t, "puzzle")
	withSample, parts := 0, 0
	for _, pg := range pages {
		raw := string(pg.Body)
		p := Parse(pg.Body)
		if !strings.Contains(raw, `<article class="day-desc">`) {
			continue // not a puzzle page (e.g. an error response that was cached)
		}
		if p.Title == "" {
			t.Errorf("%s: no title", pg.Path)
		}
		wantParts := 1
		if strings.Contains(raw, "--- Part Two ---") {
			wantParts = 2
		}
		if p.Parts() != wantParts {
			t.Errorf("%s: %d parts, page shows %d", pg.Path, p.Parts(), wantParts)
		}
		if want := strings.Count(raw, "Your puzzle answer was"); len(p.Answers) != want || len(p.Answers) > p.Parts() {
			t.Errorf("%s: %d shown answers, page has %d (parts %d)", pg.Path, len(p.Answers), want, p.Parts())
		}
		if strings.TrimSpace(p.StoryText()) == "" {
			t.Errorf("%s: empty story text", pg.Path)
		}
		for i, a := range p.Articles {
			html := SanitizeHTML(a, "https://adventofcode.com")
			if strings.TrimSpace(html) == "" || regexp.MustCompile(`(?i)<script|\son\w+=`).MatchString(html) {
				t.Errorf("%s: article %d sanitized badly", pg.Path, i+1)
			}
		}
		for _, s := range p.Samples() {
			parts++
			if s.Input != "" && s.Answer != "" {
				withSample++
			} else {
				t.Logf("%s: part %d: no complete sample suggestion (input %d bytes, answer %q)", pg.Path, s.Part, len(s.Input), s.Answer)
			}
		}
	}
	t.Logf("%d pages; %d of %d parts got a sample input and answer", len(pages), withSample, parts)
	// The heuristic may miss unusual days; it must not miss most of them.
	if parts > 0 && withSample*4 < parts*3 {
		t.Errorf("samples suggested for only %d of %d parts", withSample, parts)
	}
}
