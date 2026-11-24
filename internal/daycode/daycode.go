// Package daycode creates a day's code before it unlocks (profile
// early_code, managed repos): the daemon does what `aoc new DAY` does a few
// minutes before the day's own unlock, so the editor is ready when the story
// is. The templates hold nothing from the puzzle, so doing it early reveals
// nothing.
//
// It acts only on the game day itself: from Lead before a day's unlock until
// the end of that calendar day in US Eastern time (the next day's unlock).
// A day opened later, another year, or a day whose window passed while the
// daemon was down are never touched. Each creation is announced Grace ahead,
// so it can be skipped from the dashboard; what happened (created, already
// there, skipped, failed) is recorded per day, so a restarted daemon neither
// repeats nor forgets it.
package daycode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

const (
	// Lead is how long before a day's unlock its code is created: early
	// enough to open the editor before the story is in, late enough to be
	// the game day only.
	Lead = 5 * time.Minute
	// Grace is how long a creation is announced before it happens, so the
	// dashboard can skip it.
	Grace = 30 * time.Second
	// step caps every wait: timers stop while the machine sleeps, so a
	// laptop that wakes inside a window acts within a minute.
	step = time.Minute
)

// Record states.
const (
	Created = "created" // files were written
	Exists  = "exists"  // the day had all its files already; nothing written
	Skipped = "skipped" // cancelled from the dashboard
	Failed  = "failed"  // the error says why; not retried (aoc new still works)
)

// Who created a day's code (Record.By).
const (
	ByDaemon = "daemon" // code before unlock; also what a record without by means
	ByNew    = "new"    // aoc new DAY, or n in the dashboard
)

// Schema is the current Record schema. By was added without a bump: it is
// optional, and a reader that ignores it loses only who did it.
const Schema = 1

// Record is what the daemon did for one day, in daycode/<year>/dDD.json.
type Record struct {
	Schema    int       `json:"schema" doc:"format version"`
	Year      int       `json:"year" doc:"event year"`
	Day       int       `json:"day" doc:"puzzle day"`
	State     string    `json:"state" doc:"created | exists (the day had its files; nothing written) | skipped (cancelled in the dashboard) | failed"`
	By        string    `json:"by,omitempty" doc:"who created the code: daemon (code before unlock; also when absent) | new (aoc new or n in the dashboard, which records only when it wrote files)"`
	At        time.Time `json:"at" doc:"when it happened"`
	Repo      string    `json:"repo,omitempty" doc:"the year's solutions repo (absolute path)"`
	Dir       string    `json:"dir,omitempty" doc:"the day's directory, relative to the repo"`
	Files     []string  `json:"files,omitempty" doc:"files created, relative to the repo"`
	RepoFiles []string  `json:"repo_files,omitempty" doc:"the year's repo was started first: its files (aoc.toml, ...)"`
	GitInit   bool      `json:"git_init,omitempty" doc:"git init ran on the new repo"`
	Error     string    `json:"error,omitempty" doc:"failed: why"`
}

func init() {
	formats.Register(formats.Format{
		Name: "day-code", Path: "daycode/<year>/d<DD>.json", Encoding: "JSON", Schema: Schema,
		Doc: "What the daemon did about a day's code before its unlock (profile early_code): created it, found it there, " +
			"was told to skip it, or failed; or that aoc new created it first (by = new). One file per day, written once and " +
			"never replaced; it makes a restarted daemon leave the day alone and gives the dashboard the time and the files.",
		Example: Record{},
	})
}

// Path is a day's record file.
func Path(dataDir string, year, day int) string {
	return filepath.Join(dataDir, "daycode", fmt.Sprint(year), fmt.Sprintf("d%02d.json", day))
}

// Read reads a day's record (false: none).
func Read(dataDir string, year, day int) (Record, bool, error) {
	p := Path(dataDir, year, day)
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return Record{}, false, fmt.Errorf("%s: %w", p, err)
	}
	if err := store.CheckSchema(p, r.Schema, Schema); err != nil {
		return Record{}, false, err
	}
	return r, true, nil
}

// Write stores a day's record unless the day has one already, and reports
// whether it wrote. A record is never replaced: the first word on a day is
// the one that counts (the daemon leaves a recorded day alone, and the
// card's "created" time is when the files appeared). The lock makes the
// check and the write one step against aoc new in another process.
func Write(dataDir string, r Record) (bool, error) {
	p := Path(dataDir, r.Year, r.Day)
	l, err := store.LockFile(p)
	if err != nil {
		return false, err
	}
	defer l.Unlock()
	if _, ok, err := Read(dataDir, r.Year, r.Day); ok || err != nil {
		return false, err
	}
	r.Schema = Schema
	r.At = r.At.UTC()
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return false, err
	}
	return true, store.WriteFileAtomic(p, append(b, '\n'))
}

// RecordNew records that aoc new created a day's code by hand, so the card
// shows when (and the daemon leaves the day alone if its window is still
// ahead). Nothing is recorded when it wrote no files, or when the day has a
// record already: false then.
func RecordNew(dataDir string, year, day int, res Result, at time.Time) (bool, error) {
	if len(res.Files) == 0 {
		return false, nil
	}
	return Write(dataDir, Record{Year: year, Day: day, State: Created, By: ByNew, At: at, Repo: res.Repo, Dir: res.Dir,
		Files: res.Files, RepoFiles: res.RepoFiles, GitInit: res.GitInit})
}

// Window is when the daemon may create a day's code: from Lead before its
// unlock to the end of its calendar day (US Eastern), which is the next
// day's unlock.
func Window(year, day int) (from, to time.Time) {
	return calendar.Unlock(year, day).Add(-Lead), calendar.Unlock(year, day+1)
}

// Next is the first day of the year whose window has not ended at now
// (false: the year is over).
func Next(cal calendar.Calendar, year int, now time.Time) (int, bool) {
	for d := 1; d <= cal.DaysIn(year); d++ {
		if _, to := Window(year, d); now.Before(to) {
			return d, true
		}
	}
	return 0, false
}

// Result is what creating a day's code did (app.NewDay).
type Result struct {
	Repo, Dir string
	Files     []string
	RepoFiles []string
	GitInit   bool
}

// Pending is an announced creation.
type Pending struct {
	Day int       `json:"day"`
	At  time.Time `json:"at"` // when it happens unless skipped
}

// Creator is the daemon's loop for one event year.
type Creator struct {
	Year     int
	Calendar calendar.Calendar
	Clock    clock.Clock
	DataDir  string
	// Create makes the day's code: exactly aoc new DAY.
	Create func(day int) (Result, error)
	// OnChange, if set, is called when a creation is announced, happens or
	// is skipped.
	OnChange func(day int)
	Log      *slog.Logger

	mu      sync.Mutex // one record write at a time: skip against create
	pending *Pending
	skip    chan struct{} // closed when the pending day is skipped
}

func (c *Creator) changed(day int) {
	if c.OnChange != nil {
		c.OnChange(day)
	}
}

func (c *Creator) log() *slog.Logger {
	if c.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return c.Log
}

// Pending is the announced creation, if any.
func (c *Creator) Pending() (Pending, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		return Pending{}, false
	}
	return *c.pending, true
}

// Planned is when the creator will create a day's code: false when the
// day's window is over (or the day is not of this year). A record, if the
// day has one, says it already acted.
func (c *Creator) Planned(day int, now time.Time) (time.Time, bool) {
	if c.Calendar.Check(c.Year, day) != nil {
		return time.Time{}, false
	}
	if p, ok := c.Pending(); ok && p.Day == day {
		return p.At, true
	}
	from, to := Window(c.Year, day)
	if !now.Before(to) {
		return time.Time{}, false
	}
	if now.After(from) {
		return now.Add(Grace), true // starting late: announced at the next look
	}
	return from, true
}

// Skip cancels a day's creation (that day only; aoc new still works). It
// can be skipped while announced or any time before, but not once done.
func (c *Creator) Skip(day int) error {
	if err := c.Calendar.Check(c.Year, day); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Clock.Now()
	if _, to := Window(c.Year, day); !now.Before(to) {
		return fmt.Errorf("day %d is past: its code is never created by itself", day)
	}
	if r, ok, err := Read(c.DataDir, c.Year, day); err != nil {
		return err
	} else if ok {
		return fmt.Errorf("day %d: already %s", day, r.State)
	}
	if ok, err := Write(c.DataDir, Record{Year: c.Year, Day: day, State: Skipped, At: now}); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("day %d: already acted on", day)
	}
	if c.pending != nil && c.pending.Day == day {
		close(c.skip)
		c.pending = nil
	}
	c.log().Info("code before unlock: skipped", "year", c.Year, "day", day)
	go c.changed(day)
	return nil
}

// Run acts on each game day until the year is over or ctx is done.
func (c *Creator) Run(ctx context.Context) {
	for ctx.Err() == nil {
		now := c.Clock.Now()
		first, ok := Next(c.Calendar, c.Year, now)
		if !ok {
			return
		}
		// Windows overlap by Lead (the next one opens before this calendar
		// day ends): the first open one the creator has not acted on yet.
		day := first
		for ; day <= c.Calendar.DaysIn(c.Year); day++ {
			_, done, err := Read(c.DataDir, c.Year, day)
			if err != nil {
				c.log().Warn("code before unlock: unreadable record; leaving the day alone", "day", day, "err", err)
			}
			if !done && err == nil {
				break
			}
		}
		if day > c.Calendar.DaysIn(c.Year) {
			_, to := Window(c.Year, first)
			c.sleep(ctx, to, nil)
			continue
		}
		from, to := Window(c.Year, day)
		if now.Before(from.Add(-Grace)) {
			c.sleep(ctx, from.Add(-Grace), nil)
			continue
		}
		at := from
		if late := now.Add(Grace); late.After(at) {
			at = late
		}
		if !at.Before(to) {
			c.sleep(ctx, to, nil)
			continue
		}
		skip := c.announce(day, at)
		c.changed(day)
		if !c.sleep(ctx, at, skip) {
			c.mu.Lock()
			if c.pending != nil && c.pending.Day == day {
				c.pending = nil
			}
			c.mu.Unlock()
			continue // skipped, or done
		}
		c.create(day)
	}
}

func (c *Creator) announce(day int, at time.Time) chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = &Pending{Day: day, At: at}
	c.skip = make(chan struct{})
	c.log().Info("code before unlock: announced", "year", c.Year, "day", day, "at", at)
	return c.skip
}

// sleep waits until t in steps of at most step, and reports whether it got
// there (false: ctx is done or skip was closed).
func (c *Creator) sleep(ctx context.Context, t time.Time, skip chan struct{}) bool {
	for {
		d := t.Sub(c.Clock.Now())
		if d <= 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-skip:
			return false
		case <-c.Clock.After(min(d, step)):
		}
	}
}

// create makes the day's code and records what happened, unless the day
// has a record by now or its window ended meanwhile.
func (c *Creator) create(day int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = nil
	if _, done, err := Read(c.DataDir, c.Year, day); done || err != nil {
		return
	}
	now := c.Clock.Now()
	if _, to := Window(c.Year, day); !now.Before(to) {
		return
	}
	res, err := c.Create(day)
	r := Record{Year: c.Year, Day: day, By: ByDaemon, At: now, Repo: res.Repo, Dir: res.Dir, Files: res.Files,
		RepoFiles: res.RepoFiles, GitInit: res.GitInit}
	switch {
	case err != nil:
		r.State, r.Error = Failed, err.Error()
		c.log().Warn("code before unlock: failed", "year", c.Year, "day", day, "err", err)
	case len(res.Files) == 0:
		r.State = Exists
	default:
		r.State = Created
		c.log().Info("code before unlock: created", "year", c.Year, "day", day, "files", res.Files)
	}
	if _, err := Write(c.DataDir, r); err != nil {
		c.log().Error("code before unlock: recording", "day", day, "err", err)
	}
	go c.changed(day)
}
