// Package inputs is the content-addressed input store:
//
//	inputs/<year>/d<DD>/<sha256>/input.txt
//	inputs/<year>/d<DD>/<sha256>/answers.toml
//
// Inputs are not owned by a person. The tool only ever fetches the user's own
// input; anything else in the directory was placed there by hand and is picked
// up as-is. Samples use the same shape with kind = "sample".
package inputs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

// AnswersSchema is the current answers.toml schema.
const AnswersSchema = 1

// Kinds.
const (
	KindInput  = "input"
	KindSample = "sample"
)

// Provenances. accepted and attested are proven answers (inputs); suggested
// and confirmed apply to samples.
const (
	Accepted  = "accepted"  // AoC accepted the user's submission of this answer
	Attested  = "attested"  // supplied with a shared input by its owner
	Suggested = "suggested" // scraped from the puzzle page; not yet confirmed
	Confirmed = "confirmed" // confirmed by the user; gates personal runs
)

// Answers is answers.toml.
type Answers struct {
	Schema   int     `toml:"schema" json:"schema" doc:"format version"`
	Kind     string  `toml:"kind" json:"kind" doc:"input | sample"`
	Personal bool    `toml:"personal,omitempty" json:"personal,omitempty" doc:"true for the user's own input, fetched by the gateway"`
	Owner    string  `toml:"owner,omitempty" json:"owner,omitempty" doc:"optional free-form label for who the input belongs to"`
	Label    string  `toml:"label,omitempty" json:"label,omitempty" doc:"optional free-form name for the input itself, shown in the dashboard (set there or by hand)"`
	P1       *Answer `toml:"p1,omitempty" json:"p1,omitempty" doc:"part 1 answer, if known"`
	P2       *Answer `toml:"p2,omitempty" json:"p2,omitempty" doc:"part 2 answer, if known"`
	// Samples only, all optional (files without them read as before).
	EditedFrom string   `toml:"edited_from,omitempty" json:"edited_from,omitempty" doc:"samples: the ID of the sample this one is an edited copy of (its text finds the story block the sample came from)"`
	Declined   *Decline `toml:"declined,omitempty" json:"declined,omitempty" doc:"samples: set when the whole sample is out: not run, not listed, never suggested again (p1/p2 stay, for a restore)"`
	// One part out while the other stays: the part's answer moves here,
	// so a restore can put it back.
	DeclinedP1 *DeclinedPart `toml:"declined_p1,omitempty" json:"declined_p1,omitempty" doc:"samples: part 1 is out on its own (the other part stays); never suggested again for part 1"`
	DeclinedP2 *DeclinedPart `toml:"declined_p2,omitempty" json:"declined_p2,omitempty" doc:"samples: part 2 is out on its own; never suggested again for part 2"`
}

// How a sample went out (Decline.How, DeclinedPart.How).
const (
	HowDeclined = "declined" // a suggestion that is not a sample
	HowDeleted  = "deleted"  // removed by the user (delete, drop, reject)
	HowEdited   = "edited"   // replaced by an edited copy (ReplacedBy)
	// HowWithdrawn is a suggestion the parser no longer makes (aoc samples
	// suggest -refresh): out like a decline, but not the user's doing.
	HowWithdrawn = "withdrawn"
	// HowDropped is a sample left without answers by a drop from before
	// declines were remembered: out all the same, never written as such.
	HowDropped = "dropped"
)

// Decline records why and when a whole sample went out.
type Decline struct {
	How        string `toml:"how" json:"how" doc:"declined (a suggestion that is not a sample) | deleted (removed) | edited (replaced by an edited copy) | withdrawn (a suggestion a newer parser no longer makes)"`
	At         string `toml:"at,omitempty" json:"at,omitempty" doc:"when (RFC 3339)"`
	Source     string `toml:"source,omitempty" json:"source,omitempty" doc:"declined, withdrawn: the raw AoC response the suggestion came from, relative to the data dir"`
	ReplacedBy string `toml:"replaced_by,omitempty" json:"replaced_by,omitempty" doc:"edited: the ID of the sample with the edited text"`
}

// DeclinedPart is one part out on its own, with its answer as it was.
type DeclinedPart struct {
	How    string  `toml:"how" json:"how" doc:"declined | deleted | withdrawn"`
	At     string  `toml:"at,omitempty" json:"at,omitempty" doc:"when (RFC 3339)"`
	Answer *Answer `toml:"answer,omitempty" json:"answer,omitempty" doc:"the part's answer as it was (its source: where a suggestion came from)"`
}

// Answer is the expected answer for one part.
type Answer struct {
	Value      string `toml:"value" json:"value" doc:"the answer, exactly as submitted or expected"`
	Provenance string `toml:"provenance" json:"provenance" doc:"accepted | attested (inputs); suggested | confirmed (samples)"`
	At         string `toml:"at,omitempty" json:"at,omitempty" doc:"when the provenance was recorded (RFC 3339)"`
	Source     string `toml:"source,omitempty" json:"source,omitempty" doc:"raw AoC response it came from, relative to the data dir"`
	// Params are samples' only: the example's constants for this part.
	Params map[string]string `toml:"params,omitempty" json:"params,omitempty" doc:"samples only: the example's own constants for this part ([p1.params] steps = \"6\"), passed to its runs as AOC_PARAM_<NAME upper-cased>; names [a-z][a-z0-9_]* (at most 32 characters, 16 per part), values one line of at most 256 bytes; refused on kind = \"input\""`
}

// Proven reports whether a runs's output can be judged against this answer.
// Whether attested answers count in rankings is a team setting, not decided here.
func (a *Answer) Proven() bool {
	return a != nil && (a.Provenance == Accepted || a.Provenance == Attested)
}

func init() {
	formats.Register(formats.Format{
		Name:     "answers",
		Path:     "inputs/<year>/d<DD>/<sha256 of input.txt>/answers.toml (next to input.txt)",
		Encoding: "TOML",
		Schema:   AnswersSchema,
		Doc: `Inputs are content-addressed: the directory name is the sha256 of input.txt, which never
changes. answers.toml records what is known about it. Only accepted (and, per team setting,
attested) answers make a run "correct"; there is no consensus fallback. Samples use the same
layout with kind = "sample" and only gate personal runs once confirmed. Hand-placed inputs
(e.g. shared privately by a teammate) are picked up as they are.
A sample is never deleted from disk: declining, deleting or editing its text marks it out
([declined], or [declined_p1]/[declined_p2] for one part), so it is not run, not listed and
never suggested again, and aoc samples restore brings it back. Edited text is a new
directory (its own hash) with edited_from; the old one gets declined.replaced_by. A sample
left without p1 and p2 (a drop before declines were remembered) counts as out as it is.
aoc samples suggest -refresh re-reads the page with the current parser: a part still
"suggested" gets the answer the parser now gives, or goes out with how = "withdrawn" when
the parser no longer suggests that text for that part (the whole sample when nothing of it
is left in play); withdrawn is out like declined, and restorable the same way. When a later
parser run (a refresh, a fetch, aoc samples suggest) suggests a withdrawn part again, it
goes back to "suggested" on its own, never to confirmed, with a history note; declined and
deleted ones never come back that way.
A sample part may carry params ([p1.params], [p2.params]): the example's own constants
("after 6 steps"), passed to that part's runs as AOC_PARAM_<NAME>; changing them is an update
of the same sample (its ID stays the text's hash), and earlier runs with other params show as
stale. Inputs never have params.
All of these keys are optional: older files read as before.`,
		Example: Answers{},
	})
	formats.Register(formats.Format{
		Name:     "answers-history",
		Path:     "inputs/<year>/d<DD>/<sha256 of input.txt>/answers.jsonl (next to answers.toml)",
		Encoding: "JSON Lines, append-only",
		Schema:   HistorySchema,
		Doc: `Every change to answers.toml, as a full snapshot of the new contents. answers.toml is the
last snapshot, so sample confirmations and rejections, suggestions and accepted answers stay
replayable even though answers.toml is rewritten in place. A hand edit of answers.toml shows
up as the difference between one snapshot and the next.`,
		Example: Snapshot{},
	})
}

// HistorySchema is the current answers.jsonl schema.
const HistorySchema = 1

// Snapshot is one answers.jsonl line: answers.toml as it became at At.
type Snapshot struct {
	Schema  int       `json:"schema" doc:"format version"`
	At      time.Time `json:"at" doc:"when answers.toml was written"`
	Answers Answers   `json:"answers" doc:"the full new contents of answers.toml"`
	Note    string    `json:"note,omitempty" doc:"why aoc made the change, when it says (suggested again by parser <version>: a withdrawn suggestion the parser made again); absent: no note"`
}

// History returns an entry's answers.toml snapshots, oldest first.
func (s Store) History(e Entry) ([]Snapshot, []store.Issue, error) {
	return store.ReadJSONL[Snapshot](filepath.Join(e.Dir, "answers.jsonl"), HistorySchema)
}

// Part returns the answer for part 1 or 2.
func (a *Answers) Part(n int) *Answer {
	switch n {
	case 1:
		return a.P1
	case 2:
		return a.P2
	}
	return nil
}

// SetPart sets the answer for part 1 or 2.
func (a *Answers) SetPart(n int, v *Answer) {
	switch n {
	case 1:
		a.P1 = v
	case 2:
		a.P2 = v
	}
}

// DeclinedPart returns part 1 or 2's decline, if that part is out on its own.
func (a *Answers) DeclinedPart(n int) *DeclinedPart {
	switch n {
	case 1:
		return a.DeclinedP1
	case 2:
		return a.DeclinedP2
	}
	return nil
}

// SetDeclinedPart sets part 1 or 2's decline.
func (a *Answers) SetDeclinedPart(n int, v *DeclinedPart) {
	switch n {
	case 1:
		a.DeclinedP1 = v
	case 2:
		a.DeclinedP2 = v
	}
}

// Out reports whether a sample is out of play: declined, deleted, replaced
// by an edit, or left without any answer (a drop from before declines were
// remembered). It is not run, not listed as a sample and never suggested
// again; Restore brings it back.
func (a *Answers) Out() bool {
	return a.Kind == KindSample && (a.Declined != nil || (a.P1 == nil && a.P2 == nil))
}

// Entry is one stored input.
type Entry struct {
	Year, Day int
	ID        string // sha256 hex
	Dir       string
	Answers   Answers
}

// InputPath is the path of input.txt.
func (e Entry) InputPath() string { return filepath.Join(e.Dir, "input.txt") }

// Short is the abbreviated ID shown to users.
func (e Entry) Short() string { return e.ID[:10] }

// Store is rooted at the data dir.
type Store struct{ Root string }

func (s Store) dayDir(year, day int) string {
	return filepath.Join(s.Root, "inputs", fmt.Sprint(year), fmt.Sprintf("d%02d", day))
}

// ID returns the content address of an input.
func ID(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

var idRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Add stores content (once) and creates answers.toml from a if none exists.
// It returns the entry as stored.
func (s Store) Add(year, day int, content []byte, a Answers) (Entry, error) {
	id := ID(content)
	dir := filepath.Join(s.dayDir(year, day), id)
	e := Entry{Year: year, Day: day, ID: id, Dir: dir}
	if _, err := store.WriteFileOnce(e.InputPath(), content); err != nil {
		return e, err
	}
	err := s.Update(e, func(cur *Answers, exists bool) error {
		if exists {
			// Never downgrade: an existing file wins, but a personal fetch
			// marks a hand-placed copy of the same input as personal.
			if a.Personal {
				cur.Personal = true
			}
			return nil
		}
		*cur = a
		return nil
	})
	if err != nil {
		return e, err
	}
	return s.load(year, day, id)
}

// Update read-modify-writes an entry's answers.toml under a lock.
func (s Store) Update(e Entry, fn func(a *Answers, exists bool) error) error {
	return s.UpdateNote(e, "", fn)
}

// UpdateNote is Update with a note on the history snapshot it appends
// (answers.jsonl): why aoc made the change, when it says.
func (s Store) UpdateNote(e Entry, note string, fn func(a *Answers, exists bool) error) error {
	path := filepath.Join(e.Dir, "answers.toml")
	lock, err := store.LockFile(path)
	if err != nil {
		return err
	}
	defer lock.Unlock()
	var a Answers
	exists := false
	if b, err := os.ReadFile(path); err == nil {
		if err := tomlx.Unmarshal(b, &a); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := store.CheckSchema(path, a.Schema, AnswersSchema); err != nil {
			return err
		}
		exists = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	before, _ := tomlx.Marshal(a)
	params := a.paramsKey()
	if err := fn(&a, exists); err != nil {
		return err
	}
	// Params are checked when a change touches them, so a hand edit that
	// broke the rules does not stop unrelated writes (an accepted answer).
	if a.paramsKey() != params {
		if err := a.checkParams(); err != nil {
			return err
		}
	}
	a.Schema = AnswersSchema
	after, err := tomlx.Marshal(a)
	if err != nil {
		return err
	}
	if exists && string(before) == string(after) {
		return nil
	}
	// History first: a crash between the two leaves a snapshot that
	// answers.toml lacks, never a change the history lacks.
	if err := store.AppendJSON(filepath.Join(e.Dir, "answers.jsonl"),
		Snapshot{Schema: HistorySchema, At: time.Now().UTC(), Answers: a, Note: note}); err != nil {
		return err
	}
	return store.WriteFileAtomic(path, after)
}

func (s Store) load(year, day int, id string) (Entry, error) {
	dir := filepath.Join(s.dayDir(year, day), id)
	e := Entry{Year: year, Day: day, ID: id, Dir: dir}
	if _, err := os.Stat(e.InputPath()); err != nil {
		return e, err
	}
	path := filepath.Join(dir, "answers.toml")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// Hand-placed input without answers: an input with nothing known.
		e.Answers = Answers{Schema: AnswersSchema, Kind: KindInput}
		return e, nil
	}
	if err != nil {
		return e, err
	}
	if err := tomlx.Unmarshal(b, &e.Answers); err != nil {
		return e, fmt.Errorf("%s: %w", path, err)
	}
	return e, store.CheckSchema(path, e.Answers.Schema, AnswersSchema)
}

// List returns every input of a day, personal input first, then by kind and
// ID. Unreadable entries are reported, not fatal.
func (s Store) List(year, day int) ([]Entry, []error) {
	dirs, err := os.ReadDir(s.dayDir(year, day))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{err}
	}
	var out []Entry
	var errs []error
	for _, d := range dirs {
		if !d.IsDir() || !idRe.MatchString(d.Name()) {
			continue
		}
		e, err := s.load(year, day, d.Name())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Answers, out[j].Answers
		if a.Personal != b.Personal {
			return a.Personal
		}
		if a.Kind != b.Kind {
			return a.Kind == KindInput
		}
		return out[i].ID < out[j].ID
	})
	return out, errs
}

// Find returns the entry whose ID starts with prefix (at least 4 characters).
func (s Store) Find(year, day int, prefix string) (Entry, error) {
	prefix = strings.ToLower(prefix)
	if len(prefix) < 4 {
		return Entry{}, errors.New("id prefix must be at least 4 characters")
	}
	all, _ := s.List(year, day)
	var hit []Entry
	for _, e := range all {
		if strings.HasPrefix(e.ID, prefix) {
			hit = append(hit, e)
		}
	}
	switch len(hit) {
	case 0:
		return Entry{}, fmt.Errorf("no input %q for %d day %d", prefix, year, day)
	case 1:
		return hit[0], nil
	}
	return Entry{}, fmt.Errorf("id prefix %q is ambiguous", prefix)
}

// Personal returns the user's own input for a day.
func (s Store) Personal(year, day int) (Entry, bool, error) {
	all, errs := s.List(year, day)
	for _, e := range all {
		if e.Answers.Personal && e.Answers.Kind == KindInput {
			return e, true, nil
		}
	}
	return Entry{}, false, errors.Join(errs...)
}

// Samples returns the day's samples in play: the ones that run. Declined,
// deleted and replaced ones are left out (Answers.Out; Retired lists them).
func (s Store) Samples(year, day int) ([]Entry, error) {
	all, errs := s.List(year, day)
	var out []Entry
	for _, e := range all {
		if e.Answers.Kind == KindSample && !e.Answers.Out() {
			out = append(out, e)
		}
	}
	return out, errors.Join(errs...)
}

// Suggest records scraped samples as suggestions. It never touches a part
// that already has a confirmed sample, and never brings back what the user
// took out: a sample declined, deleted or replaced by an edit is skipped
// for every part, and a part declined on its own for that part. A withdrawn
// suggestion the parser makes again comes back as suggested (Resuggest).
func (s Store) Suggest(year, day int, samples []puzzle.Sample, source string, now time.Time) ([]Entry, error) {
	all, errs := s.List(year, day)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	known := map[string]Answers{}
	confirmedParts := map[int]bool{}
	for _, e := range all {
		known[e.ID] = e.Answers
		if e.Answers.Kind != KindSample || e.Answers.Out() {
			continue
		}
		for p := 1; p <= 2; p++ {
			if a := e.Answers.Part(p); a != nil && a.Provenance == Confirmed {
				confirmedParts[p] = true
			}
		}
	}
	var out []Entry
	for _, sm := range samples {
		if sm.Answer == "" || confirmedParts[sm.Part] {
			continue
		}
		if a, ok := known[ID([]byte(sm.Input))]; ok && a.Kind == KindSample && (a.Out() || a.DeclinedPart(sm.Part) != nil) {
			continue
		}
		e, err := s.Add(year, day, []byte(sm.Input), Answers{Kind: KindSample})
		if err != nil {
			return out, err
		}
		err = s.Update(e, func(a *Answers, _ bool) error {
			if a.Kind != KindSample || a.Declined != nil || a.DeclinedPart(sm.Part) != nil {
				return nil // identical to a real input, or out; leave it alone
			}
			if cur := a.Part(sm.Part); cur == nil || cur.Provenance == Suggested {
				a.SetPart(sm.Part, &Answer{Value: sm.Answer, Provenance: Suggested, At: now.UTC().Format(time.RFC3339), Source: source})
			}
			return nil
		})
		if err != nil {
			return out, err
		}
		if e, err = s.load(year, day, e.ID); err == nil {
			out = append(out, e)
		}
	}
	return s.resuggested(out, year, day, samples, source, now)
}

// resuggested is out with the entries Resuggest brought back added.
func (s Store) resuggested(out []Entry, year, day int, samples []puzzle.Sample, source string, now time.Time) ([]Entry, error) {
	back, err := s.Resuggest(year, day, samples, source, now, false)
	seen := map[string]bool{}
	for _, e := range out {
		seen[e.ID] = true
	}
	for _, c := range back {
		if !seen[c.Entry.ID] {
			seen[c.Entry.ID] = true
			out = append(out, c.Entry)
		}
	}
	return out, err
}

// SuggestNew records scraped samples as suggestions only where they are new:
// for re-reading pages fetched before the parser learnt to see them (aoc
// samples suggest). A sample whose content the day already has, as a sample
// or an input in whatever state (suggested, confirmed, declined, deleted,
// edited, added by hand), is left alone, so nothing there changes or comes back; as in
// Suggest, a part that already has a confirmed sample gets none. It only
// creates entries, each with unconfirmed suggestions (NewSamples says which),
// and brings back withdrawn suggestions the parser makes again (Resuggest).
func (s Store) SuggestNew(year, day int, samples []puzzle.Sample, source string, now time.Time) ([]Entry, error) {
	fresh, err := s.NewSamples(year, day, samples)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, sm := range fresh {
		e, err := s.Add(year, day, []byte(sm.Input), Answers{Kind: KindSample})
		if err != nil {
			return out, err
		}
		err = s.Update(e, func(a *Answers, _ bool) error {
			if a.Kind == KindSample && a.Part(sm.Part) == nil {
				a.SetPart(sm.Part, &Answer{Value: sm.Answer, Provenance: Suggested, At: now.UTC().Format(time.RFC3339), Source: source})
			}
			return nil
		})
		if err != nil {
			return out, err
		}
		if e, err = s.load(year, day, e.ID); err == nil {
			out = append(out, e)
		}
	}
	return s.resuggested(out, year, day, samples, source, now)
}

// NewSamples is what SuggestNew would add: the samples with an answer whose
// content the day does not have yet, for parts without a confirmed sample.
// It writes nothing.
func (s Store) NewSamples(year, day int, samples []puzzle.Sample) ([]puzzle.Sample, error) {
	all, errs := s.List(year, day)
	if err := errors.Join(errs...); err != nil {
		return nil, err // an unreadable entry might be one of these
	}
	have := map[string]bool{}
	confirmedParts := map[int]bool{}
	for _, e := range all {
		have[e.ID] = true
		if e.Answers.Kind != KindSample || e.Answers.Out() {
			continue
		}
		for p := 1; p <= 2; p++ {
			if a := e.Answers.Part(p); a != nil && a.Provenance == Confirmed {
				confirmedParts[p] = true
			}
		}
	}
	var out []puzzle.Sample
	for _, sm := range samples {
		if sm.Answer != "" && !confirmedParts[sm.Part] && !have[ID([]byte(sm.Input))] {
			out = append(out, sm)
		}
	}
	return out, nil
}

// Confirm confirms a sample's expected answer for a part; value overrides the
// suggestion when non-empty. A sample that was out comes back.
func (s Store) Confirm(e Entry, part int, value string, now time.Time) error {
	if part != 1 && part != 2 {
		return fmt.Errorf("part must be 1 or 2")
	}
	return s.Update(e, func(a *Answers, _ bool) error {
		if a.Kind != KindSample {
			return errors.New("only samples are confirmed; inputs get answers from accepted submissions")
		}
		cur := a.Part(part)
		v := strings.TrimSpace(value)
		if v == "" {
			if cur == nil {
				return fmt.Errorf("no suggested answer for part %d; pass one", part)
			}
			v = cur.Value
		}
		// The params stay: confirming is about the answer (a part coming
		// back from out brings the params it had).
		params := map[string]string(nil)
		if cur != nil {
			params = cur.Params
		} else if d := a.DeclinedPart(part); d != nil && d.Answer != nil {
			params = d.Answer.Params
		}
		a.SetPart(part, &Answer{Value: v, Provenance: Confirmed, At: now.UTC().Format(time.RFC3339), Params: cloneParams(params)})
		// Confirming (or adding the same text again) is wanting it: a
		// sample that was out is back in play.
		a.Declined = nil
		a.SetDeclinedPart(part, nil)
		return nil
	})
}

// MaxName bounds a label or owner.
const MaxName = 80

// SetNames sets an entry's label and owner (empty clears one). Both are
// one-line free text; samples and inputs alike can carry them.
func (s Store) SetNames(e Entry, label, owner string) error {
	label, owner = strings.TrimSpace(label), strings.TrimSpace(owner)
	for _, f := range []struct{ what, v string }{{"label", label}, {"owner", owner}} {
		if strings.ContainsAny(f.v, "\r\n") {
			return fmt.Errorf("the %s must be one line", f.what)
		}
		if utf8.RuneCountInString(f.v) > MaxName {
			return fmt.Errorf("the %s is longer than %d characters", f.what, MaxName)
		}
	}
	return s.Update(e, func(a *Answers, exists bool) error {
		if !exists {
			// A hand-placed input without answers.toml: what load assumes.
			a.Kind = KindInput
		}
		a.Label, a.Owner = label, owner
		return nil
	})
}

// Solved returns the accepted answer of the personal input for a part, from
// whatever source: a submission through aoc, a puzzle page showing it (solved
// in the browser), or aoc import.
func (s Store) Solved(year, day, part int) (string, bool) {
	e, ok, err := s.Personal(year, day)
	if err != nil || !ok {
		return "", false
	}
	if a := e.Answers.Part(part); a != nil && a.Provenance == Accepted {
		return a.Value, true
	}
	return "", false
}

// Accept records an answer AoC accepted for the user's personal input.
func (s Store) Accept(e Entry, part int, value, source string, now time.Time) error {
	return s.Update(e, func(a *Answers, _ bool) error {
		a.SetPart(part, &Answer{Value: value, Provenance: Accepted, At: now.UTC().Format(time.RFC3339), Source: source})
		return nil
	})
}
