package inputs

import (
	"errors"
	"slices"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Refreshing treats the suggestions nobody has acted on as if the current
// parser made them (aoc samples suggest -refresh): a part whose provenance
// is still "suggested" follows what the parser now reads from the page. A
// confirmed part, a part or sample that is out (declined, deleted, edited),
// and an edited copy are never touched; samples added by hand are
// confirmed, so they are not either. A withdrawn part the parser suggests
// again goes back to suggested (Resuggest, also on Suggest and SuggestNew).

// RefreshChange is one change Refresh makes (or would make) to a sample.
type RefreshChange struct {
	Entry Entry
	Part  int
	// What happened to the part: updated (Old → New), withdrawn (Old went;
	// Whole when the sample went with it, nothing of it left in play) or
	// added (New, a part the sample did not have).
	What     string
	Old, New string
	Whole    bool
}

// RefreshChange.What values.
const (
	RefreshUpdated   = "updated"
	RefreshWithdrawn = "withdrawn"
	RefreshAdded     = "added"
	// RefreshResuggested: a withdrawn part the parser suggests again, back
	// as suggested (Old the answer it had, New the parser's).
	RefreshResuggested = "suggested again"
)

// suggestedBy is what the parser suggests: each (text, part) with an answer,
// the last one winning as in Suggest.
func suggestedBy(samples []puzzle.Sample) map[string]map[int]string {
	want := map[string]map[int]string{}
	for _, sm := range samples {
		if sm.Answer == "" || (sm.Part != 1 && sm.Part != 2) {
			continue
		}
		id := ID([]byte(sm.Input))
		if want[id] == nil {
			want[id] = map[int]string{}
		}
		want[id][sm.Part] = sm.Answer
	}
	return want
}

// refreshable says whether refresh looks at a sample at all: one in play
// that is not an edited copy.
func refreshable(a *Answers) bool {
	return a.Kind == KindSample && !a.Out() && a.EditedFrom == ""
}

// refreshAnswers brings a's suggested parts in line with want (the parser's
// answers for this text). It changes a in place, replacing pointers rather
// than writing through them, so a copy of an Answers can be refreshed to
// see what would change. confirmed are the parts some sample of the day has
// confirmed: a missing part is only added where none is, as Suggest does.
func refreshAnswers(a *Answers, want map[int]string, confirmed map[int]bool, source string, now time.Time) []RefreshChange {
	if !refreshable(a) {
		return nil
	}
	// A sample made only of suggestions (none of it confirmed or out) is
	// what a fresh suggestion would be: it also gets the parts the parser
	// now gives it.
	pure := a.DeclinedP1 == nil && a.DeclinedP2 == nil
	for p := 1; p <= 2; p++ {
		if x := a.Part(p); x != nil && x.Provenance != Suggested {
			pure = false
		}
	}
	var out, withdrawn []RefreshChange
	inPlay := 0
	for p := 1; p <= 2; p++ {
		cur := a.Part(p)
		v, ok := want[p]
		switch {
		case a.DeclinedPart(p) != nil:
		case cur == nil:
			if pure && ok && !confirmed[p] {
				a.SetPart(p, &Answer{Value: v, Provenance: Suggested, At: stamp(now), Source: source})
				out = append(out, RefreshChange{Part: p, What: RefreshAdded, New: v})
				inPlay++
			}
		case cur.Provenance != Suggested:
			inPlay++
		case !ok:
			withdrawn = append(withdrawn, RefreshChange{Part: p, What: RefreshWithdrawn, Old: cur.Value})
		case v != cur.Value:
			a.SetPart(p, &Answer{Value: v, Provenance: Suggested, At: stamp(now), Source: source, Params: cloneParams(cur.Params)})
			out = append(out, RefreshChange{Part: p, What: RefreshUpdated, Old: cur.Value, New: v})
			inPlay++
		default:
			inPlay++
		}
	}
	if len(withdrawn) == 0 {
		return out
	}
	if inPlay == 0 {
		// Nothing left in play: the whole sample goes, its answers kept
		// as they were for a restore.
		a.Declined = &Decline{How: HowWithdrawn, At: stamp(now), Source: sourceOf(a, withdrawn[0].Part)}
		for i := range withdrawn {
			withdrawn[i].Whole = true
		}
	} else {
		for _, w := range withdrawn {
			declinePart(a, w.Part, HowWithdrawn, now)
		}
	}
	return append(out, withdrawn...)
}

// resuggestAnswers brings back what a's text had withdrawn (HowWithdrawn)
// where the parser suggests it again (want): such a part goes back to
// suggested with the parser's answer, never to confirmed. A sample
// withdrawn as a whole comes back for those parts; its other parts, which
// the parser still does not suggest, stay out on their own (withdrawn). A
// part some sample of the day has confirmed (confirmed) gets nothing, as in
// Suggest. What the user declined or deleted, and edited copies, are left
// alone. It changes a in place like refreshAnswers.
func resuggestAnswers(a *Answers, want map[int]string, confirmed map[int]bool, source string, now time.Time) []RefreshChange {
	if a.Kind != KindSample || a.EditedFrom != "" {
		return nil
	}
	whole := a.Declined != nil && a.Declined.How == HowWithdrawn
	if a.Declined != nil && !whole {
		return nil
	}
	var back []int
	for p := 1; p <= 2; p++ {
		if _, ok := want[p]; !ok || confirmed[p] {
			continue
		}
		d := a.DeclinedPart(p)
		if (d != nil && d.How == HowWithdrawn) || (d == nil && whole && a.Part(p) != nil) {
			back = append(back, p)
		}
	}
	if len(back) == 0 {
		return nil
	}
	if whole {
		a.Declined = nil
		for q := 1; q <= 2; q++ {
			if a.Part(q) != nil && !slices.Contains(back, q) {
				declinePart(a, q, HowWithdrawn, now)
			}
		}
	}
	var out []RefreshChange
	for _, p := range back {
		was := a.Part(p)
		if d := a.DeclinedPart(p); d != nil {
			was = d.Answer
			a.SetDeclinedPart(p, nil)
		}
		x := &Answer{Value: want[p], Provenance: Suggested, At: stamp(now), Source: source}
		c := RefreshChange{Part: p, What: RefreshResuggested, New: want[p]}
		if was != nil {
			x.Params, c.Old = cloneParams(was.Params), was.Value
		}
		a.SetPart(p, x)
		out = append(out, c)
	}
	return out
}

// ResuggestNote is the history note (answers.jsonl) of a withdrawn
// suggestion the parser made again.
func ResuggestNote() string { return "suggested again by parser " + version.Version }

// Resuggest brings back the day's withdrawn suggestions that the parser
// suggests again (resuggestAnswers), each write with ResuggestNote in the
// history. Every parser run does it: Suggest (a fetch, an import),
// SuggestNew (aoc samples suggest) and Refresh. With dry set it writes
// nothing and reports what it would do.
func (s Store) Resuggest(year, day int, samples []puzzle.Sample, source string, now time.Time, dry bool) ([]RefreshChange, error) {
	all, errs := s.List(year, day)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	confirmed := map[int]bool{}
	for _, e := range all {
		if e.Answers.Kind != KindSample || e.Answers.Out() {
			continue
		}
		for p := 1; p <= 2; p++ {
			if x := e.Answers.Part(p); x != nil && x.Provenance == Confirmed {
				confirmed[p] = true
			}
		}
	}
	want := suggestedBy(samples)
	var out []RefreshChange
	for _, e := range all {
		w := want[e.ID]
		if len(w) == 0 || e.Answers.Kind != KindSample {
			continue
		}
		var changes []RefreshChange
		if dry {
			a := e.Answers
			changes = resuggestAnswers(&a, w, confirmed, source, now)
		} else {
			err := s.UpdateNote(e, ResuggestNote(), func(a *Answers, _ bool) error {
				changes = resuggestAnswers(a, w, confirmed, source, now)
				return nil
			})
			if err != nil {
				return out, err
			}
			if len(changes) > 0 {
				if ne, err := s.load(year, day, e.ID); err == nil {
					e = ne
				}
			}
		}
		for _, c := range changes {
			c.Entry = e
			out = append(out, c)
		}
	}
	return out, nil
}

// Refreshed is what Refresh did (or would do) for a day.
type Refreshed struct {
	Changes []RefreshChange // to samples the day had
	// NewSamples are the new samples SuggestNew adds (or would add), New
	// the entries it made (none in a dry run).
	NewSamples []puzzle.Sample
	New        []Entry
}

// Refresh re-suggests a day's unconfirmed suggestions from the current
// parser's samples, then adds new ones as SuggestNew does: a suggested part
// gets the answer the parser now gives its text for that part, or is
// withdrawn (out as HowWithdrawn: remembered, so not suggested again, and
// restorable) when the parser no longer suggests it; a sample left with
// nothing in play is withdrawn as a whole. A sample made only of suggestions
// also gets a part the parser now gives it, where no sample of the day has
// that part confirmed. Confirmed parts, edited copies and everything out
// are left alone. With dry set it writes nothing and reports what it would
// do.
func (s Store) Refresh(year, day int, samples []puzzle.Sample, source string, now time.Time, dry bool) (Refreshed, error) {
	var res Refreshed
	// Withdrawn suggestions the parser makes again come back first, so
	// the rest of the refresh sees them in play.
	back, err := s.Resuggest(year, day, samples, source, now, dry)
	res.Changes = back
	if err != nil {
		return res, err
	}
	all, errs := s.List(year, day)
	if err := errors.Join(errs...); err != nil {
		return res, err // an unreadable entry might be one of these
	}
	confirmed := map[int]bool{}
	for _, e := range all {
		if e.Answers.Kind != KindSample || e.Answers.Out() {
			continue
		}
		for p := 1; p <= 2; p++ {
			if x := e.Answers.Part(p); x != nil && x.Provenance == Confirmed {
				confirmed[p] = true
			}
		}
	}
	want := suggestedBy(samples)
	for _, e := range all {
		if !refreshable(&e.Answers) {
			continue
		}
		var changes []RefreshChange
		if dry {
			a := e.Answers
			changes = refreshAnswers(&a, want[e.ID], confirmed, source, now)
		} else {
			err := s.Update(e, func(a *Answers, _ bool) error {
				changes = refreshAnswers(a, want[e.ID], confirmed, source, now)
				return nil
			})
			if err != nil {
				return res, err
			}
			if len(changes) > 0 {
				if ne, err := s.load(year, day, e.ID); err == nil {
					e = ne
				}
			}
		}
		for _, c := range changes {
			c.Entry = e
			res.Changes = append(res.Changes, c)
		}
	}
	// Refresh neither adds nor removes entries nor confirms a part, so
	// what is new is the same before and after it.
	fresh, err := s.NewSamples(year, day, samples)
	if err != nil {
		return res, err
	}
	res.NewSamples = fresh
	if dry {
		return res, nil
	}
	res.New, err = s.SuggestNew(year, day, samples, source, now)
	return res, err
}
