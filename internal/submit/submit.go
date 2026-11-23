// Package submit implements answer submission: never automatic, always after
// the user confirmed; it tracks the wrong-answer cooldown, refuses answers
// already known to be wrong, and turns accepted answers into proven answers.
package submit

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// Submitter submits answers.
type Submitter struct {
	Gateway     *gateway.Gateway
	Submissions submissions.Log
	Inputs      inputs.Store
	Clock       clock.Clock
	// Runs and CodeHash feed the warnings: where an answer came from, and
	// whether the code changed since. Without them those warnings are not
	// given (the refusals do not need them).
	Runs     runs.Log
	CodeHash func(year, day int) string // the day's code as it is now ("" unknown)
	// Benchmarks are the answers your benchmarks of the day printed
	// (bench.Sightings), for the nondeterministic warning; nil: runs only.
	Benchmarks func(year, day int) []runs.Sighting
	// AfterAccept, if set, runs after an accepted answer was recorded (the
	// watcher re-fetches the story so part 2 appears).
	AfterAccept func(ctx context.Context, year, day, part int)
}

// Preview is everything the user should see before confirming.
type Preview struct {
	Year          int                  `json:"year"`
	Day           int                  `json:"day"`
	Part          int                  `json:"part"`
	Answer        string               `json:"answer"`
	CooldownUntil time.Time            `json:"cooldown_until"` // zero if none
	Wrong         []submissions.Record `json:"wrong"`
	Bounds        string               `json:"bounds,omitempty"` // e.g. "> 120 and < 300", from AoC's too high/low hints
	// Refusal is set when the tool will not submit; the reason is shown.
	Refusal string `json:"refusal,omitempty"`
	// RunID is the run the answer came from ("": typed by hand, or a run
	// that printed something else). RunSeq is its #N within the day.
	RunID  string `json:"run_id,omitempty"`
	RunSeq int    `json:"run_seq,omitempty"`
	// Warnings need one more acknowledgement before the usual confirmation;
	// hints are only shown. Neither is given for a refused answer.
	Warnings []Warning `json:"warnings,omitempty"`
	Hints    []Warning `json:"hints,omitempty"`
}

// CanSubmit reports whether Submit would send the answer.
func (p Preview) CanSubmit() bool { return p.Refusal == "" }

// Preview checks an answer against everything known locally. runID is the
// run the answer was taken from, "" when it was typed: the warnings differ.
func (s *Submitter) Preview(year, day, part int, answer, runID string) (Preview, error) {
	p := Preview{Year: year, Day: day, Part: part, Answer: strings.TrimSpace(answer)}
	if part != 1 && part != 2 {
		return p, errors.New("part must be 1 or 2")
	}
	var all []runs.Record
	if s.Runs.Root != "" {
		all, _, _ = s.Runs.Read(year, day)
	}
	var src source
	if runID != "" {
		found := false
		for i := range all {
			if all[i].ID != runID {
				continue
			}
			found = true
			// A run counts as the source only of what it printed, for this
			// part, on your input; anything else was typed.
			if r := all[i]; r.Personal && r.Part == part && r.Answer == p.Answer {
				src = source{run: &all[i], seq: i + 1}
				p.RunID, p.RunSeq = r.ID, i+1
			}
			break
		}
		if !found {
			return p, fmt.Errorf("no run %q for %d day %d", runID, year, day)
		}
	}
	recs, _, err := s.Submissions.Read(year)
	if err != nil {
		return p, err
	}
	now := s.Clock.Now()
	for _, r := range recs {
		if r.WaitSecs > 0 {
			if until := r.At.Add(time.Duration(r.WaitSecs) * time.Second); until.After(p.CooldownUntil) {
				p.CooldownUntil = until
			}
		}
		if r.Day == day && r.Part == part && r.Outcome == submissions.Accepted && p.Refusal == "" {
			p.Refusal = fmt.Sprintf("part %d is already solved (accepted %q)", part, r.Answer)
		}
	}
	known := KnownFor(recs, day, part)
	p.Wrong = known.Wrong
	if v, ok := s.Inputs.Solved(year, day, part); ok && p.Refusal == "" {
		p.Refusal = fmt.Sprintf("part %d is already solved (accepted %q)", part, v)
	}
	if !p.CooldownUntil.After(now) {
		p.CooldownUntil = time.Time{}
	}
	p.Bounds = known.Bounds()

	switch {
	case p.Refusal != "":
	case p.Answer == "":
		p.Refusal = "no answer"
	case strings.ContainsAny(p.Answer, "\r\n"):
		p.Refusal = "answer spans multiple lines"
	case known.Refuses(p.Answer) == KnownWrong:
		p.Refusal = fmt.Sprintf("%q was already submitted and was wrong", p.Answer)
	case known.Refuses(p.Answer) == OutOfBounds:
		p.Refusal = fmt.Sprintf("%q is known to be wrong: AoC said the answer is %s", p.Answer, p.Bounds)
	case !p.CooldownUntil.IsZero():
		p.Refusal = fmt.Sprintf("wrong-answer cooldown: wait %s (until %s)", p.CooldownUntil.Sub(now).Round(time.Second), p.CooldownUntil.Local().Format("15:04:05"))
	}
	if p.Refusal == "" {
		s.warn(&p, recs, all, src)
	}
	return p, nil
}

// Known is what a part's wrong submissions say about other answers: the
// answers themselves, and the bounds AoC's "too high" / "too low" hints set.
type Known struct {
	Wrong  []submissions.Record
	lo, hi *big.Int
}

// What Known.Refuses says about an answer.
const (
	KnownWrong  = "known wrong"   // submitted before and wrong
	OutOfBounds = "out of bounds" // outside what AoC's too high/low hints allow
)

// KnownFor collects a part's wrong submissions from a year's log.
func KnownFor(recs []submissions.Record, day, part int) Known {
	var k Known
	for _, r := range recs {
		if r.Day != day || r.Part != part || r.Outcome != submissions.Wrong {
			continue
		}
		k.Wrong = append(k.Wrong, r)
		if v, ok := new(big.Int).SetString(r.Answer, 10); ok {
			switch r.Hint {
			case "too_high":
				if k.hi == nil || v.Cmp(k.hi) < 0 {
					k.hi = v
				}
			case "too_low":
				if k.lo == nil || v.Cmp(k.lo) > 0 {
					k.lo = v
				}
			}
		}
	}
	return k
}

// Bounds is e.g. "> 120 and < 300" ("" without hints).
func (k Known) Bounds() string {
	var bounds []string
	if k.lo != nil {
		bounds = append(bounds, "> "+k.lo.String())
	}
	if k.hi != nil {
		bounds = append(bounds, "< "+k.hi.String())
	}
	return strings.Join(bounds, " and ")
}

// Refuses says why Preview would refuse an answer as wrong (KnownWrong,
// OutOfBounds), or "": the run list marks such runs before anyone opens
// the submit card.
func (k Known) Refuses(answer string) string {
	answer = strings.TrimSpace(answer)
	for _, r := range k.Wrong {
		if r.Answer == answer {
			return KnownWrong
		}
	}
	if v, ok := new(big.Int).SetString(answer, 10); ok {
		if (k.lo != nil && v.Cmp(k.lo) <= 0) || (k.hi != nil && v.Cmp(k.hi) >= 0) {
			return OutOfBounds
		}
	}
	return ""
}

// ErrRefused wraps a preview refusal.
var ErrRefused = errors.New("submission refused")

// ErrNewWarning: a warning appeared after the user acknowledged the
// preview's (the code was saved while the question was open, say).
var ErrNewWarning = errors.New("a new warning since the preview")

// Submit sends a previewed answer. The caller must have shown the preview,
// had its warnings acknowledged, and obtained the user's confirmation; the
// checks are repeated here, and a warning the preview did not have stops it.
func (s *Submitter) Submit(ctx context.Context, confirmed Preview) (submissions.Record, error) {
	p, err := s.Preview(confirmed.Year, confirmed.Day, confirmed.Part, confirmed.Answer, confirmed.RunID)
	if err != nil {
		return submissions.Record{}, err
	}
	if !p.CanSubmit() {
		return submissions.Record{}, fmt.Errorf("%w: %s", ErrRefused, p.Refusal)
	}
	if fresh := unacknowledged(p.Warnings, confirmed.Warnings); len(fresh) > 0 {
		return submissions.Record{}, fmt.Errorf("%w: %s; nothing was sent", ErrNewWarning, fresh[0].Text)
	}
	resp, err := s.Gateway.Submit(ctx, p.Year, p.Day, p.Part, p.Answer)
	if err != nil {
		return submissions.Record{}, err
	}
	rec := Classify(resp.BodyBytes)
	rec.Year, rec.Day, rec.Part, rec.Answer = p.Year, p.Day, p.Part, p.Answer
	rec.At, rec.Response = resp.FetchedAt, resp.Body
	if err := s.Submissions.Append(rec); err != nil {
		return rec, err
	}
	if rec.Outcome == submissions.Accepted {
		e, ok, err := s.Inputs.Personal(p.Year, p.Day)
		if err != nil {
			return rec, err
		}
		if ok {
			if err := s.Inputs.Accept(e, p.Part, p.Answer, resp.Body, rec.At); err != nil {
				return rec, err
			}
		}
		if s.AfterAccept != nil {
			s.AfterAccept(ctx, p.Year, p.Day, p.Part)
		}
	}
	return rec, nil
}

var (
	rightRe     = regexp.MustCompile(`That's the right answer`)
	wrongRe     = regexp.MustCompile(`That's not the right answer`)
	tooSoonRe   = regexp.MustCompile(`You gave an answer too recently`)
	leftRe      = regexp.MustCompile(`You have (?:(\d+)m )?(\d+)s left to wait`)
	levelRe     = regexp.MustCompile(`You don't seem to be solving the right level`)
	waitRe      = regexp.MustCompile(`(?i)wait (one|\d+) minutes? before trying again`)
	tooHighRe   = regexp.MustCompile(`your answer is too high`)
	tooLowRe    = regexp.MustCompile(`your answer is too low`)
	otherRe     = regexp.MustCompile(`right answer for someone else`)
	minutesWord = map[string]int{"one": 1}
)

// Classify derives the outcome from a raw submission response. It can be
// re-run over stored responses if it improves.
func Classify(body []byte) submissions.Record {
	s := string(body)
	var r submissions.Record
	switch {
	case rightRe.MatchString(s):
		r.Outcome = submissions.Accepted
	case wrongRe.MatchString(s):
		r.Outcome = submissions.Wrong
		r.WaitSecs = 60
		if m := waitRe.FindStringSubmatch(s); m != nil {
			n, ok := minutesWord[strings.ToLower(m[1])]
			if !ok {
				n, _ = strconv.Atoi(m[1])
			}
			r.WaitSecs = n * 60
		}
		switch {
		case otherRe.MatchString(s):
			// "Curiously, it's the right answer for someone else": another
			// account's input, or (small answer spaces) just unlucky.
			r.Hint = "someone_else"
		case tooHighRe.MatchString(s):
			r.Hint = "too_high"
		case tooLowRe.MatchString(s):
			r.Hint = "too_low"
		}
	case tooSoonRe.MatchString(s):
		r.Outcome = submissions.TooSoon
		if m := leftRe.FindStringSubmatch(s); m != nil {
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.Atoi(m[2])
			r.WaitSecs = min*60 + sec
		}
	case levelRe.MatchString(s):
		r.Outcome = submissions.WrongLevel
	default:
		r.Outcome = submissions.Unknown
	}
	return r
}
