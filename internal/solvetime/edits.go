package solvetime

import (
	"context"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

// Edit detection defaults.
const (
	// DefaultEditDebounce folds an editor's save (write, rename, chmod), a
	// formatter on save or "save all" into one look at the day's code.
	DefaultEditDebounce = time.Second
	// DefaultEditRescan is how often the set of waiting days and their
	// directories is looked at again while any day waits: a start recorded
	// elsewhere, a day directory or the repo itself appearing. A day
	// directory made by hand is noticed this late at most (aoc new records
	// its own start).
	DefaultEditRescan = time.Minute
)

// Edits starts a day when its code changes from the untouched template:
// writing code is working on the day, even before the first run. The
// daemon runs one per year it serves, over that year's solutions repo.
//
// It only looks at unlocked days without a start or a star (Waiting), so a
// day costs nothing once it has a start, and a year with none waiting
// sleeps until its next unlock. A changed path is the day's when it is
// under the day's or its solutions' directories (the contract's layout);
// shared code, the module files and other days are never a day's edit.
// Saves are debounced, and only then is the day hashed: its own files
// first, against what they were when last looked at (a save of the same
// bytes, or a day that was already edited before its unlock and saved
// unchanged, starts nothing), then the day's code hash (repofiles, as runs
// record it) against the template's (app.TemplateDayHash: aoc new, n and
// the daemon's code before unlock write exactly that, and a save that
// leaves it so is not an edit). The start is the moment the change was
// noticed: file times are never read.
type Edits struct {
	DataDir  string
	Year     int
	Calendar calendar.Calendar
	Clock    clock.Clock
	// Repo is the year's solutions repo, asked on every rescan: it may not
	// exist yet (aoc new creates it).
	Repo func() string
	// Template is the day's code hash with the day as aoc new leaves it
	// ("" without templates: any change of the day's files is an edit).
	Template func(day int) string
	// Started, if set, is told about each day an edit started.
	Started func(day int)
	Log     *slog.Logger

	Debounce, Rescan, Poll time.Duration
	ForcePoll              bool

	// trace, if set, is told each step of the loop as it finishes; tests
	// wait on it instead of sleeping. Nil outside tests.
	trace func(editStep)
}

// editStep is one finished step of the loop, for trace.
type editStep struct {
	kind editStepKind
	// dirs are the directories watched from now on (editReady).
	dirs []string
	// path is the change received (editChange).
	path string
	// day was looked at (editChecked): own is its own files' hash then
	// ("" when it was not waiting or had no files), started whether the
	// look recorded its start.
	day     int
	own     string
	started bool
}

type editStepKind int

const (
	// editReady: a scan is done, its watch is set up and its appeared days
	// checked, and the next rescan is set on the clock.
	editReady editStepKind = iota
	// editChange: a change from the watch was taken in.
	editChange
	// editChecked: a day was looked at.
	editChecked
)

func (e *Edits) step(s editStep) {
	if e.trace != nil {
		e.trace(s)
	}
}

// Run watches until ctx ends, or until every day of the year has a start,
// a star or no unlock left to wait for.
func (e *Edits) Run(ctx context.Context) {
	if e.Debounce <= 0 {
		e.Debounce = DefaultEditDebounce
	}
	if e.Rescan <= 0 {
		e.Rescan = DefaultEditRescan
	}
	if e.Log == nil {
		e.Log = slog.New(slog.DiscardHandler)
	}
	var (
		spec    watch.Spec
		changes <-chan string
		stop    = context.CancelFunc(func() {})
	)
	defer func() { stop() }()
	// base is each waiting day's own files' hash when last looked at ("":
	// the day had no files).
	base := map[int]string{}
	pending := map[int]bool{}
	debounce := time.NewTimer(time.Hour)
	debounce.Stop()
	defer debounce.Stop()
	for {
		sc, ok := e.scan(base)
		if !ok {
			return
		}
		if !slices.Equal(sc.spec.Dirs, spec.Dirs) || sc.spec.Root != spec.Root {
			stop()
			spec, changes, stop = sc.spec, nil, func() {}
			if len(spec.Dirs) > 0 {
				nctx, cancel := context.WithCancel(ctx)
				ch, _, err := watch.Notify(nctx, spec, e.Poll, e.ForcePoll)
				if err != nil {
					cancel()
					e.Log.Warn("watching the solutions repo for the first edit", "year", e.Year, "err", err)
					spec = watch.Spec{}
				} else {
					changes, stop = ch, cancel
				}
			}
		}
		for _, d := range sc.appeared {
			e.check(d, base)
		}
		rescan := e.Clock.After(sc.next)
		if e.trace != nil {
			e.step(editStep{kind: editReady, dirs: slices.Clone(spec.Dirs)})
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case p, ok := <-changes:
				if !ok {
					changes, spec = nil, watch.Spec{} // restarted on the rescan
					break wait
				}
				if p == watch.Overflow {
					for d := range sc.dirs {
						pending[d] = true
					}
				} else if d := sc.dayOf(p); d > 0 && !watch.Noise(path.Base(p)) {
					pending[d] = true
				}
				if len(pending) > 0 {
					debounce.Reset(e.Debounce)
				}
				e.step(editStep{kind: editChange, path: p})
			case <-debounce.C:
				started := false
				for d := range pending {
					started = e.check(d, base) || started
				}
				clear(pending)
				if started {
					break wait // its directories are not watched any more
				}
			case <-rescan:
				break wait
			}
		}
	}
}

// editScan is what one look at the year says to watch.
type editScan struct {
	spec watch.Spec
	// dirs are each waiting day's directories, relative to the repo.
	dirs map[int][]string
	// appeared are waiting days whose files appeared since the last scan:
	// they are checked at once.
	appeared []int
	// next is when to scan again.
	next time.Duration
}

// dayOf is the waiting day a changed path belongs to (0: none).
func (s editScan) dayOf(p string) int {
	for d, dirs := range s.dirs {
		if under(p, dirs) {
			return d
		}
	}
	return 0
}

// scan lists the waiting days and their directories, takes the baseline of
// days that just started waiting, and says when to look again. ok is false
// when there is nothing left to wait for this year.
func (e *Edits) scan(base map[int]string) (sc editScan, ok bool) {
	now := e.Clock.Now()
	sc.next = e.Rescan
	_, unlock, more := e.Calendar.NextUnlock(e.Year, now)
	if more && unlock.Sub(now) < sc.next {
		sc.next = unlock.Sub(now)
	}
	waiting := e.waiting(now)
	for d := range base {
		if !slices.Contains(waiting, d) {
			delete(base, d)
		}
	}
	if len(waiting) == 0 {
		if !more {
			return sc, false
		}
		sc.next = unlock.Sub(now) // nothing to watch until then
		return sc, true
	}
	repo := e.Repo()
	if _, err := os.Stat(repo); err != nil {
		// No repo yet: the waiting days have no files, so whatever they
		// hold once it appears is compared with the template.
		for _, d := range waiting {
			if _, known := base[d]; !known {
				base[d] = ""
			}
		}
		return sc, true
	}
	c, err := contract.Find(repo)
	if err != nil {
		return sc, true
	}
	sc.spec.Root = c.Dir
	sc.dirs = map[int][]string{}
	for _, d := range waiting {
		dirs := repofiles.DayDirs(c, d)
		sc.dirs[d] = dirs
		exists := false
		for _, dir := range dirs {
			if st, err := os.Stat(filepath.Join(c.Dir, filepath.FromSlash(dir))); err == nil && st.IsDir() {
				sc.spec.Dirs = append(sc.spec.Dirs, dir)
				exists = true
			}
		}
		old, known := base[d]
		switch {
		case !known:
			// Started waiting (unlocked, or the daemon just started): what
			// is there now is the baseline, whatever it is. An edit made
			// before the unlock, or while the daemon was not looking, has
			// no moment to record.
			base[d], _, _ = dayHashes(c, d)
		case old == "" && exists:
			sc.appeared = append(sc.appeared, d)
		}
	}
	slices.Sort(sc.spec.Dirs)
	return sc, true
}

// waiting lists the year's days Waiting would report, reading the
// submissions log once.
func (e *Edits) waiting(now time.Time) []int {
	subs, _, err := submissions.Log{Root: e.DataDir}.Read(e.Year)
	if err != nil {
		return nil
	}
	var out []int
	for d := 1; d <= e.Calendar.DaysIn(e.Year); d++ {
		if !calendar.Unlocked(e.Year, d, now) {
			break
		}
		if _, ok, err := Read(e.DataDir, e.Year, d); ok || err != nil {
			continue
		}
		_, s1 := submissions.AcceptedAt(subs, d, 1)
		_, s2 := submissions.AcceptedAt(subs, d, 2)
		if !s1 && !s2 {
			out = append(out, d)
		}
	}
	return out
}

// check looks at a day after its files changed, and starts it when its code
// is new: different from when last looked at and from the template. It
// reports whether it recorded a start.
func (e *Edits) check(day int, base map[int]string) bool {
	own, wrote := e.look(day, base)
	e.step(editStep{kind: editChecked, day: day, own: own, started: wrote})
	return wrote
}

// look is check without the trace; own is the day's own files' hash it
// looked at ("" when it did not get that far).
func (e *Edits) look(day int, base map[int]string) (own string, wrote bool) {
	now := e.Clock.Now()
	if !Waiting(e.DataDir, e.Year, day, now) {
		delete(base, day)
		return "", false
	}
	c, err := contract.Find(e.Repo())
	if err != nil {
		return "", false
	}
	own, full, ok := dayHashes(c, day)
	if own == base[day] {
		return own, false // the same bytes as before: no change
	}
	base[day] = own
	if !ok {
		return own, false // the day's files went away: nothing written
	}
	if t := e.template(day); t != "" && full == t {
		return own, false // the untouched template: written, not worked on
	}
	_, wrote, err = Start(e.DataDir, e.Year, day, Edit, "", now)
	if err != nil {
		e.Log.Warn("recording the day's start", "year", e.Year, "day", day, "err", err)
	}
	if wrote && e.Started != nil {
		e.Started(day)
	}
	return own, wrote
}

// dayHashes hashes a day's code: own, its own directories' files only (""
// when it has none, and then ok is false), and full, the day's code hash
// as runs record it (repofiles), which is what the template's compares
// with. Editor files in the day's directories (watch.Noise) are left out
// of both, even where .gitignore misses them: opening a file in vim is
// not changing it.
func dayHashes(c *contract.Contract, day int) (own, full string, ok bool) {
	files, err := repofiles.List(c.Dir)
	if err != nil {
		return "", "", false
	}
	dirs := repofiles.DayDirs(c, day)
	var mine, scope []string
	for _, f := range repofiles.DayScope(c, day, files) {
		if !under(f, dirs) {
			scope = append(scope, f)
		} else if !watch.Noise(path.Base(f)) {
			mine = append(mine, f)
			scope = append(scope, f)
		}
	}
	if len(mine) == 0 {
		return "", "", false
	}
	return repofiles.Hash(c.Dir, mine), repofiles.Hash(c.Dir, scope), true
}

func under(f string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(f, d+"/") {
			return true
		}
	}
	return false
}

func (e *Edits) template(day int) string {
	if e.Template == nil {
		return ""
	}
	return e.Template(day)
}
