package submit

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// Warning is something about an answer that makes it likely wrong without
// proving it: a refusal stops a submission, a warning only asks for one
// more acknowledgement (the dashboard's "⚠ submit anyway", the CLI's extra
// question). Hints use the same shape and ask for nothing.
type Warning struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Warning codes. They are stable: the dashboard passes the ones it showed
// back as `aoc submit -ack`, so a warning that appears between the preview
// and the submission is asked about again instead of slipping through.
const (
	WarnSamePart1        = "same_as_part1"    // a part 2 answer equals the accepted part 1 answer
	WarnSample           = "sample_answer"    // equals a sample's answer, expected or printed
	WarnCodeChanged      = "code_changed"     // the run that produced it ran code that changed since
	WarnUnclean          = "unclean_run"      // that run failed, or its code's samples did not all pass
	WarnTyped            = "typed_differs"    // typed by hand; the current code printed something else
	WarnNondeterministic = "nondeterministic" // the same code gave different answers on your input
	HintZero             = "zero"             // the answer is 0
	HintNegative         = "negative"         // the answer is below 0
	HintKind             = "unusual_kind"     // text where the year's answers are numbers, or the reverse
)

var numberRe = regexp.MustCompile(`^-?[0-9]+$`)

// source is where an answer came from: the run that printed it (nil when
// typed), with its #N within the day as the dashboard numbers runs.
type source struct {
	run *runs.Record
	seq int
}

// warn adds the warnings and hints for an answer Preview would submit. Each
// is a known way to lose a minute to the wrong-answer cooldown: a sample's
// answer pasted by mistake, a run of code since edited, a run whose samples
// failed. Data that cannot be read just means fewer warnings: they advise,
// the refusals protect.
func (s *Submitter) warn(p *Preview, recs []submissions.Record, all []runs.Record, src source) {
	year, day, part, answer := p.Year, p.Day, p.Part, p.Answer

	if part == 2 {
		p1, ok := s.Inputs.Solved(year, day, 1)
		if !ok {
			if r, found := acceptedFor(recs, day, 1); found {
				p1, ok = r, true
			}
		}
		if ok && p1 == answer {
			p.Warnings = append(p.Warnings, Warning{WarnSamePart1, "same as your accepted part 1 answer"})
		}
	}

	samples, _ := s.Inputs.Samples(year, day)
	sort.Slice(samples, func(i, j int) bool { return samples[i].ID < samples[j].ID })
	label := map[string]string{}
	for i, e := range samples {
		label[e.ID] = fmt.Sprintf("sample %d", i+1)
	}
	if w := sampleMatch(samples, label, all, part, answer); w != "" {
		p.Warnings = append(p.Warnings, Warning{WarnSample, w})
	}

	code := ""
	if s.CodeHash != nil {
		code = s.CodeHash(year, day)
	}
	if r := src.run; r != nil {
		if code != "" && r.Code != "" && r.Code != code {
			p.Warnings = append(p.Warnings, Warning{WarnCodeChanged, fmt.Sprintf("from run #%d: the code changed since", src.seq)})
		}
		if why := unclean(*r, samples, label, all); len(why) > 0 {
			p.Warnings = append(p.Warnings, Warning{WarnUnclean, fmt.Sprintf("run #%d is not clean: %s", src.seq, strings.Join(why, "; "))})
		}
	} else {
		// The latest answer of the current code, as the submit box's default
		// takes it (runs from before code hashes count as current).
		for i := len(all) - 1; i >= 0; i-- {
			r := all[i]
			if !r.Personal || r.Part != part || r.Answer == "" || !(code == "" || r.Code == "" || r.Code == code) {
				continue
			}
			if r.Answer != answer {
				p.Warnings = append(p.Warnings, Warning{WarnTyped, fmt.Sprintf("typed by hand: run #%d of the current code says %q", i+1, r.Answer)})
			}
			break
		}
	}

	if w := s.nondeterministic(year, day, part, code, all, src); w != "" {
		p.Warnings = append(p.Warnings, Warning{WarnNondeterministic, w})
	}

	if numberRe.MatchString(answer) {
		switch strings.TrimLeft(strings.TrimPrefix(answer, "-"), "0") {
		case "":
			p.Hints = append(p.Hints, Warning{HintZero, "the answer is 0"})
		default:
			if strings.HasPrefix(answer, "-") {
				p.Hints = append(p.Hints, Warning{HintNegative, "the answer is negative"})
			}
		}
	}
	if h := s.kindHint(recs, year, day, part, answer); h != "" {
		p.Hints = append(p.Hints, Warning{HintKind, h})
	}
}

// nondeterministic says when the code behind the answer gave different
// answers on your input, in runs or in a benchmark's runs: then this
// answer is one of several the code can print, and AoC's verdict on it
// would be luck. The code is the source run's (with its solution); for a
// typed answer, the current code's, any solution. Runs without a code hash
// are never compared. Nothing is re-run to find out: the check only reads
// what was printed anyway, and says nothing when the answers agree.
func (s *Submitter) nondeterministic(year, day, part int, code string, all []runs.Record, src source) string {
	match := func(g runs.Group) bool { return false }
	switch r := src.run; {
	case r != nil && r.Code != "":
		want := runs.Group{Code: r.Code, Input: r.Input, Solution: r.Solution, Part: part}
		match = func(g runs.Group) bool { return g == want }
	case r == nil && code != "":
		match = func(g runs.Group) bool { return g.Code == code && g.Part == part }
	default:
		return ""
	}
	seen := runs.Sightings(all)
	if s.Benchmarks != nil {
		seen = append(seen, s.Benchmarks(year, day)...)
	}
	var personal []runs.Sighting
	for _, x := range seen {
		if x.Personal {
			personal = append(personal, x)
		}
	}
	var found []runs.Disagreement
	for g, d := range runs.Disagreements(personal) {
		if match(g) {
			found = append(found, d)
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Solution < found[j].Solution })
	var texts []string
	for _, d := range found {
		t := d.Text(", ")
		if len(found) > 1 {
			sol := d.Solution
			if sol == "" {
				sol = "main"
			}
			t = sol + ": " + t
		}
		texts = append(texts, t)
	}
	return fmt.Sprintf("this code gave different answers on your input (%s)", strings.Join(texts, "; "))
}

func acceptedFor(recs []submissions.Record, day, part int) (string, bool) {
	for _, r := range recs {
		if r.Day == day && r.Part == part && r.Outcome == submissions.Accepted {
			return r.Answer, true
		}
	}
	return "", false
}

// sampleMatch says which sample the answer belongs to, if any: a sample's
// expected answer first, else what some run printed for one.
func sampleMatch(samples []inputs.Entry, label map[string]string, all []runs.Record, part int, answer string) string {
	for _, e := range samples {
		if x := e.Answers.Part(part); x != nil && x.Value == answer {
			return fmt.Sprintf("equals the answer of %s", label[e.ID])
		}
	}
	for i := len(all) - 1; i >= 0; i-- {
		r := all[i]
		if r.InputKind == inputs.KindSample && r.Part == part && r.Answer == answer {
			l := label[r.Input]
			if l == "" {
				l = "a sample"
			}
			return fmt.Sprintf("equals what run #%d printed for %s", i+1, l)
		}
	}
	return ""
}

// unclean lists what makes a run's answer doubtful besides the answer
// itself: the run failed or timed out, or its code (same hash, same
// solution) did not pass every sample that has an answer for the part. A
// sample without a run of that code is unverified, and so is a part with
// no sample answers at all. Runs from before code hashes cannot be tied to
// their samples and are only judged by their own verdict.
func unclean(r runs.Record, samples []inputs.Entry, label map[string]string, all []runs.Record) []string {
	var why []string
	switch r.Verdict {
	case runs.Failed:
		why = append(why, "it failed")
	case runs.TimedOut:
		why = append(why, "it timed out")
	}
	if r.Code == "" {
		return why
	}
	checked := 0
	var bad []string
	for _, e := range samples {
		x := e.Answers.Part(r.Part)
		if x == nil {
			continue
		}
		checked++
		var last *runs.Record
		for i := len(all) - 1; i >= 0; i-- {
			s := all[i]
			if s.Input == e.ID && s.Part == r.Part && s.Code == r.Code && s.Solution == r.Solution && !s.Cancelled() {
				last = &all[i]
				break
			}
		}
		switch {
		case last == nil:
			bad = append(bad, label[e.ID]+" not run (unverified)")
		case last.Verdict == runs.Failed:
			bad = append(bad, label[e.ID]+" failed")
		case last.Verdict == runs.TimedOut:
			bad = append(bad, label[e.ID]+" timed out")
		case last.Answer != x.Value:
			// Judged against the sample's answer as it is now: a corrected
			// suggestion counts, not the one the run saw.
			bad = append(bad, label[e.ID]+" wrong")
		}
	}
	if checked == 0 {
		why = append(why, "no sample answer checks its code (unverified)")
	} else if len(bad) > 0 {
		why = append(why, "samples of its code: "+strings.Join(bad, ", "))
	}
	return why
}

// kindHint: text where every other answer this year is a number, or a
// number where every other is text. Two answers make a habit; one does not.
func (s *Submitter) kindHint(recs []submissions.Record, year, day, part int, answer string) string {
	seen := map[[2]int]string{}
	for _, r := range recs {
		if r.Outcome == submissions.Accepted {
			seen[[2]int{r.Day, r.Part}] = r.Answer
		}
	}
	for d := 1; d <= 25; d++ {
		for pt := 1; pt <= 2; pt++ {
			if v, ok := s.Inputs.Solved(year, d, pt); ok {
				seen[[2]int{d, pt}] = v
			}
		}
	}
	delete(seen, [2]int{day, part})
	nums, texts := 0, 0
	for _, v := range seen {
		if numberRe.MatchString(v) {
			nums++
		} else {
			texts++
		}
	}
	isNum := numberRe.MatchString(answer)
	switch {
	case !isNum && texts == 0 && nums >= 2:
		return fmt.Sprintf("text, where this year's other %d answers are numbers", nums)
	case isNum && nums == 0 && texts >= 2:
		return fmt.Sprintf("a number, where this year's other %d answers are text", texts)
	}
	return ""
}

// unacknowledged returns the warnings whose codes are not in acked.
func unacknowledged(ws []Warning, acked []Warning) []Warning {
	ok := map[string]bool{}
	for _, w := range acked {
		ok[w.Code] = true
	}
	var out []Warning
	for _, w := range ws {
		if !ok[w.Code] {
			out = append(out, w)
		}
	}
	return out
}

// Unacknowledged is the warnings of p whose codes are not in codes: what
// still needs an acknowledgement after another view (the dashboard) showed
// those.
func (p Preview) Unacknowledged(codes []string) []Warning {
	var acked []Warning
	for _, c := range codes {
		acked = append(acked, Warning{Code: c})
	}
	return unacknowledged(p.Warnings, acked)
}
