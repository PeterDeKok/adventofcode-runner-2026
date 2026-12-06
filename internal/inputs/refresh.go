package inputs

import (
	"errors"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
)

// Refreshing treats the suggestions nobody has acted on as if the current
// parser made them (aoc samples suggest -refresh): a part whose provenance
// is still "suggested" follows what the parser now reads from the page. A
// confirmed part, a part or sample that is out (declined, deleted, edited,
// withdrawn), and an edited copy are never touched; samples added by hand
// are confirmed, so they are not either.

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
