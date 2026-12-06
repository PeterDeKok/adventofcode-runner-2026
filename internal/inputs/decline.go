package inputs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"
)

// Samples go out without being deleted from disk: a declined suggestion, a
// deleted sample and the old text of an edited one keep their directory,
// marked (Answers.Declined, or DeclinedP1/P2 for one part), so Suggest
// never brings them back, their past runs keep their input, and Restore
// undoes it. Answers.Out says whether a sample is out.

// errNotSample refuses an input where a sample is meant.
var errNotSample = errors.New("not a sample")

func stamp(now time.Time) string { return now.UTC().Format(time.RFC3339) }

// declinePart takes part p out on its own, keeping its answer for a restore.
func declinePart(a *Answers, p int, how string, now time.Time) {
	a.SetDeclinedPart(p, &DeclinedPart{How: how, At: stamp(now), Answer: a.Part(p)})
	a.SetPart(p, nil)
}

// sourceOf is where a sample's suggestion came from (part first, else either).
func sourceOf(a *Answers, part int) string {
	for _, p := range []int{part, 1, 2} {
		if x := a.Part(p); x != nil && x.Source != "" {
			return x.Source
		}
	}
	return ""
}

// Decline marks a suggestion as not a sample, remembered so it is never
// suggested again. part 0 declines the whole sample. For part 1 or 2: when
// the other part is a confirmed sample, only this part goes (the sample
// stays for the other one); otherwise the whole sample does, every part.
// It reports whether the whole sample went.
func (s Store) Decline(e Entry, part int, now time.Time) (bool, error) {
	if part < 0 || part > 2 {
		return false, errors.New("part must be 1 or 2 (or 0: every part)")
	}
	whole := false
	err := s.Update(e, func(a *Answers, _ bool) error {
		if a.Kind != KindSample {
			return errNotSample
		}
		if a.Declined != nil {
			return fmt.Errorf("sample %s is already out (%s)", e.Short(), a.Declined.How)
		}
		if part != 0 {
			if a.Part(part) == nil {
				return fmt.Errorf("sample %s has no part %d answer", e.Short(), part)
			}
			if o := a.Part(3 - part); o != nil && o.Provenance == Confirmed {
				declinePart(a, part, HowDeclined, now)
				return nil
			}
		}
		whole = true
		a.Declined = &Decline{How: HowDeclined, At: stamp(now), Source: sourceOf(a, part)}
		return nil
	})
	return whole, err
}

// Delete removes a sample (part 0) or one part's answer, remembered like a
// decline so a suggestion never brings it back. Deleting the last part
// deletes the sample: nothing is left as an entry without answers. It
// reports whether the whole sample went.
func (s Store) Delete(e Entry, part int, now time.Time) (bool, error) {
	if part < 0 || part > 2 {
		return false, errors.New("part must be 1 or 2 (or 0: the whole sample)")
	}
	whole := false
	err := s.Update(e, func(a *Answers, _ bool) error {
		if a.Kind != KindSample {
			return errNotSample
		}
		if a.Declined != nil {
			return fmt.Errorf("sample %s is already out (%s)", e.Short(), a.Declined.How)
		}
		if part != 0 {
			if a.Part(part) == nil {
				return fmt.Errorf("sample %s has no part %d answer", e.Short(), part)
			}
			if a.Part(3-part) != nil {
				declinePart(a, part, HowDeleted, now)
				return nil
			}
		}
		whole = true
		a.Declined = &Decline{How: HowDeleted, At: stamp(now)}
		return nil
	})
	return whole, err
}

// Restore brings back what is out: part 0 the whole sample with every part
// that went (a sample left without answers by an old drop gets them back
// from its history, answers.jsonl), part 1 or 2 that part, and the sample
// with it when it was out as a whole.
func (s Store) Restore(e Entry, part int) error {
	if part < 0 || part > 2 {
		return errors.New("part must be 1 or 2 (or 0: every part)")
	}
	hist, _, herr := s.History(e)
	return s.Update(e, func(a *Answers, _ bool) error {
		if a.Kind != KindSample {
			return errNotSample
		}
		parts := []int{1, 2}
		if part != 0 {
			parts = []int{part}
		}
		changed := a.Declined != nil
		a.Declined = nil
		for _, p := range parts {
			if d := a.DeclinedPart(p); d != nil {
				if a.Part(p) == nil {
					a.SetPart(p, d.Answer)
				}
				a.SetDeclinedPart(p, nil)
				changed = true
			}
		}
		if a.P1 == nil && a.P2 == nil {
			// An old drop: the answers it had are in its history.
			if herr != nil && !errors.Is(herr, fs.ErrNotExist) {
				return herr
			}
			for i := len(hist) - 1; i >= 0; i-- {
				h := hist[i].Answers
				if h.P1 != nil || h.P2 != nil {
					for _, p := range parts {
						a.SetPart(p, h.Part(p))
					}
					break
				}
			}
			if a.P1 == nil && a.P2 == nil {
				return fmt.Errorf("sample %s has no answer to restore (aoc samples confirm -part P -answer X gives it one)", e.Short())
			}
			changed = true
		}
		if !changed {
			return fmt.Errorf("sample %s is not out", e.Short())
		}
		return nil
	})
}

// Retired is one thing out of a day's samples, for listing and restoring.
type Retired struct {
	Entry Entry
	Part  int    // 0: the whole sample; 1 or 2: only that part
	How   string // HowDeclined, HowDeleted, HowEdited, HowWithdrawn or HowDropped
	At    string
	// Source is where a declined suggestion came from; ReplacedBy the
	// edited copy's ID.
	Source, ReplacedBy string
}

// Retired lists a day's samples that are out, and parts out on their own
// of samples still in play, in List's order.
func (s Store) Retired(year, day int) ([]Retired, error) {
	all, errs := s.List(year, day)
	var out []Retired
	for _, e := range all {
		a := e.Answers
		if a.Kind != KindSample {
			continue
		}
		switch {
		case a.Declined != nil:
			d := a.Declined
			out = append(out, Retired{Entry: e, How: d.How, At: d.At, Source: d.Source, ReplacedBy: d.ReplacedBy})
		case a.Out():
			r := Retired{Entry: e, How: HowDropped}
			if h, _, err := s.History(e); err == nil && len(h) > 0 {
				r.At = stamp(h[len(h)-1].At)
			}
			out = append(out, r)
		}
		for p := 1; p <= 2; p++ {
			if d := a.DeclinedPart(p); d != nil {
				r := Retired{Entry: e, Part: p, How: d.How, At: d.At}
				if d.Answer != nil {
					r.Source = d.Answer.Source
				}
				out = append(out, r)
			}
		}
	}
	return out, errors.Join(errs...)
}

// SampleText is a sample's text as stored: CRLF made LF, and exactly one
// final newline (the dashboard's blockText; a story block becomes a sample
// the same way). Blank text is refused.
func SampleText(b []byte) ([]byte, error) {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	b = bytes.TrimRight(b, "\n")
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, errors.New("the sample input is empty")
	}
	return append(b, '\n'), nil
}

// Edit changes a sample's text and expected answers (answers[1], answers[2];
// "" means no answer for that part; at least one is needed). The answers are
// confirmed: they are the user's. The ID is the text's hash, so new text
// makes a new sample (label and owner carried over, edited_from the old ID)
// and the old one goes out as edited (replaced_by the new ID), never
// suggested again; its past runs stay as they are. Text equal to another
// sample in play, or to an input, is refused: edit that one instead. Text
// equal to a sample that is out (the text before an edit, say) brings that
// one back with these answers. The same text only changes the answers.
//
// The parts' params stay as they were (carried to new text too); EditParams
// sets them in the same change.
func (s Store) Edit(e Entry, content []byte, answers [3]string, now time.Time) (Entry, error) {
	return s.EditParams(e, content, answers, nil, now)
}

// EditParams is Edit that also sets the params of each part with an answer
// (params[1], params[2]; nil or empty: none). A nil params keeps them as
// they were, as Edit does. Params for a part without an answer are refused.
func (s Store) EditParams(e Entry, content []byte, answers [3]string, params *[3]map[string]string, now time.Time) (Entry, error) {
	if e.Answers.Kind != KindSample {
		return e, errNotSample
	}
	body, err := SampleText(content)
	if err != nil {
		return e, err
	}
	has := false
	for p := 1; p <= 2; p++ {
		answers[p] = strings.TrimSpace(answers[p])
		if strings.ContainsAny(answers[p], "\r\n") {
			return e, fmt.Errorf("the part %d answer must be one line", p)
		}
		has = has || answers[p] != ""
	}
	if !has {
		return e, errors.New("give at least one expected answer (a sample without any is not run: delete it instead)")
	}
	if params != nil {
		for p := 1; p <= 2; p++ {
			if len(params[p]) > 0 && answers[p] == "" {
				return e, fmt.Errorf("part %d has params but no expected answer", p)
			}
			if err := ValidateParams(params[p]); err != nil {
				return e, fmt.Errorf("part %d: %w", p, err)
			}
		}
	}
	// The params a part keeps: the ones given, else the ones it had (in
	// this entry, or in the one being edited when the text is new).
	keep := func(cur *Answer, p int) map[string]string {
		switch {
		case params != nil:
			return cloneParams(params[p])
		case cur != nil:
			return cloneParams(cur.Params)
		case e.Answers.Part(p) != nil:
			return cloneParams(e.Answers.Part(p).Params)
		}
		return nil
	}
	set := func(a *Answers) {
		for p := 1; p <= 2; p++ {
			cur := a.Part(p)
			switch {
			case answers[p] == "" && cur != nil:
				declinePart(a, p, HowDeleted, now)
			case answers[p] != "" && (cur == nil || cur.Value != answers[p] || cur.Provenance != Confirmed):
				a.SetPart(p, &Answer{Value: answers[p], Provenance: Confirmed, At: stamp(now), Params: keep(cur, p)})
				a.SetDeclinedPart(p, nil)
			case answers[p] != "":
				if !SameParams(cur.Params, keep(cur, p)) {
					x := *cur
					x.Params = keep(cur, p)
					a.SetPart(p, &x)
				}
				a.SetDeclinedPart(p, nil)
			}
		}
	}
	id := ID(body)
	if id == e.ID {
		err := s.Update(e, func(a *Answers, _ bool) error {
			a.Declined = nil
			set(a)
			return nil
		})
		if err != nil {
			return e, err
		}
		return s.load(e.Year, e.Day, id)
	}
	if other, err := s.load(e.Year, e.Day, id); err == nil {
		switch {
		case other.Answers.Kind != KindSample:
			return e, fmt.Errorf("that text is stored as an input (%s), not a sample", other.Short())
		case !other.Answers.Out():
			return e, fmt.Errorf("that text is already sample %s for this day: edit or delete that one instead", other.Short())
		}
		// Out (the text before an edit, a declined suggestion): back, with these answers.
		err = s.Update(other, func(a *Answers, _ bool) error {
			a.Declined = nil
			a.P1, a.P2 = nil, nil
			set(a)
			return nil
		})
		if err != nil {
			return e, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return e, err
	} else {
		ne, err := s.Add(e.Year, e.Day, body, Answers{Kind: KindSample, Label: e.Answers.Label, Owner: e.Answers.Owner, EditedFrom: e.ID})
		if err != nil {
			return e, err
		}
		if err := s.Update(ne, func(a *Answers, _ bool) error { set(a); return nil }); err != nil {
			return e, err
		}
	}
	// The new one first: a crash between the two leaves both in play, not neither.
	err = s.Update(e, func(a *Answers, _ bool) error {
		a.Declined = &Decline{How: HowEdited, At: stamp(now), ReplacedBy: id}
		return nil
	})
	if err != nil {
		return e, err
	}
	return s.load(e.Year, e.Day, id)
}

// Origin is the sample an edited one was first made from (following
// edited_from), so the story still finds the block it came from; ok is
// false when e is not an edited copy or the original is gone.
func (s Store) Origin(e Entry) (Entry, bool) {
	cur, ok := e, false
	seen := map[string]bool{e.ID: true}
	for range 50 {
		from := cur.Answers.EditedFrom
		if from == "" || seen[from] || !idRe.MatchString(from) {
			break
		}
		seen[from] = true
		next, err := s.load(e.Year, e.Day, from)
		if err != nil {
			break
		}
		cur, ok = next, true
	}
	return cur, ok
}
