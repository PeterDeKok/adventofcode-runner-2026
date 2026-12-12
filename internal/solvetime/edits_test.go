package solvetime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// Short real timings for the debounce (it is about an editor's bursts);
// the start's moment and every rescan run on the fake clock. Nothing waits
// a fixed time for the watcher: the rig follows its steps (Edits.trace) and
// waits for the one an assertion is about, at most editWait.
const (
	editDebounce = 60 * time.Millisecond
	editWait     = 10 * time.Second
)

const tmplMain = "package main // the template\n"

func put(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// editRig is a year's repo, a data dir and an Edits watcher on a fake clock.
type editRig struct {
	t       *testing.T
	data    string
	repo    string
	clk     *clock.Fake
	e       *Edits
	mu      sync.Mutex
	tmpl    map[int]int // Template calls per day
	started []int
	stop    func()
	steps   []editStep    // every step the watcher finished, in order
	stepped chan struct{} // closed and replaced on each step
}

func newEditRig(t *testing.T, now time.Time, repoExists bool, forcePoll bool) *editRig {
	r := &editRig{t: t, data: t.TempDir(), repo: filepath.Join(t.TempDir(), "adventofcode-2026"), clk: clock.NewFake(now), tmpl: map[int]int{}, stepped: make(chan struct{})}
	if repoExists {
		r.makeRepo()
	}
	r.e = &Edits{
		DataDir: r.data, Year: 2026, Clock: r.clk, Debounce: editDebounce, Rescan: time.Minute,
		Poll: 20 * time.Millisecond, ForcePoll: forcePoll,
		Repo: func() string { return r.repo },
		Template: func(day int) string {
			r.mu.Lock()
			r.tmpl[day]++
			r.mu.Unlock()
			c, err := contract.Find(r.repo)
			if err != nil {
				return ""
			}
			return repofiles.TemplateDayHash(c, day, map[string][]byte{c.DayDir(day) + "/main.go": []byte(tmplMain)})
		},
		Started: func(day int) { r.mu.Lock(); r.started = append(r.started, day); r.mu.Unlock() },
	}
	r.e.trace = func(s editStep) {
		r.mu.Lock()
		r.steps = append(r.steps, s)
		close(r.stepped)
		r.stepped = make(chan struct{})
		r.mu.Unlock()
	}
	return r
}

// mark is where the steps after it start: what a wait looks at.
func (r *editRig) mark() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.steps)
}

// waitStep waits for the first step since mark that ok accepts, and
// returns it and the mark just after it.
func (r *editRig) waitStep(since int, what string, ok func(editStep) bool) (editStep, int) {
	r.t.Helper()
	deadline := time.After(editWait)
	for {
		r.mu.Lock()
		for i := since; i < len(r.steps); i++ {
			if ok(r.steps[i]) {
				s := r.steps[i]
				r.mu.Unlock()
				return s, i + 1
			}
		}
		since = len(r.steps)
		ch := r.stepped
		r.mu.Unlock()
		select {
		case <-ch:
		case <-deadline:
			r.t.Fatalf("the watcher did not get to %s in %s", what, editWait)
		}
	}
}

// waitReady waits for the watcher to finish a scan since mark: its watch is
// set up and the next rescan is on the fake clock. With polling it also
// waits until a change made now would be reported (the poller takes its
// first snapshot after Notify returns). It returns the directories watched
// and the mark after the scan.
func (r *editRig) waitReady(since int) ([]string, int) {
	r.t.Helper()
	s, next := r.waitStep(since, "a finished scan", func(s editStep) bool { return s.kind == editReady })
	if r.e.ForcePoll && len(s.dirs) > 0 {
		next = r.syncPoll(next, s.dirs[0])
	}
	return s.dirs, next
}

// syncPoll writes editor files (noise: never a day's edit, nor hashed) into
// a watched directory until the poller reports one, so its snapshot is
// taken: a file written before it would go unnoticed.
func (r *editRig) syncPoll(since int, dir string) int {
	r.t.Helper()
	deadline := time.Now().Add(editWait)
	for i := 0; time.Now().Before(deadline); i++ {
		rel := fmt.Sprintf("%s/.poll-sync-%d.swp", dir, i)
		put(r.t, r.repo, rel, "sync")
		ctx, cancel := context.WithTimeout(context.Background(), 20*r.e.Poll)
		seen := r.seen(ctx, since, rel)
		cancel()
		if seen {
			return r.mark()
		}
	}
	r.t.Fatalf("the poller reported none of its sync files in %s", editWait)
	return 0
}

// seen reports whether a change of rel is taken in since mark before ctx ends.
func (r *editRig) seen(ctx context.Context, since int, rel string) bool {
	for {
		r.mu.Lock()
		for i := since; i < len(r.steps); i++ {
			if r.steps[i].kind == editChange && r.steps[i].path == rel {
				r.mu.Unlock()
				return true
			}
		}
		since = len(r.steps)
		ch := r.stepped
		r.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		}
	}
}

// waitChange waits for the watcher to take in a change of rel since mark.
func (r *editRig) waitChange(since int, rel string) {
	r.t.Helper()
	r.waitStep(since, "the change of "+rel, func(s editStep) bool { return s.kind == editChange && s.path == rel })
}

// waitLooked waits for the watcher to look at day as its files are now
// (their hash, which is what a look compares), since mark, and returns
// that look.
func (r *editRig) waitLooked(since int, day int) editStep {
	r.t.Helper()
	own := r.ownHash(day)
	s, _ := r.waitStep(since, fmt.Sprintf("a look at day %d as it is now", day), func(s editStep) bool {
		return s.kind == editChecked && s.day == day && s.own == own
	})
	return s
}

// ownHash is the day's own files' hash, as a look takes it.
func (r *editRig) ownHash(day int) string {
	r.t.Helper()
	c, err := contract.Find(r.repo)
	if err != nil {
		r.t.Fatal(err)
	}
	own, _, ok := dayHashes(c, day)
	if !ok {
		r.t.Fatalf("day %d has no files", day)
	}
	return own
}

// looks are the looks at day between two marks.
func (r *editRig) looks(from, to, day int) []editStep {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []editStep
	for _, s := range r.steps[from:to] {
		if s.kind == editChecked && s.day == day {
			out = append(out, s)
		}
	}
	return out
}

func (r *editRig) makeRepo() {
	put(r.t, r.repo, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir} {input}\"\n")
	put(r.t, r.repo, "go.mod", "module x\n")
	put(r.t, r.repo, "lib/grid.go", "package lib\n")
}

// run starts the watcher and waits for its first scan to finish (it then
// waits on the fake clock). It returns the directories watched and the
// mark after the scan.
func (r *editRig) run() ([]string, int) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m := r.mark()
	go func() { r.e.Run(ctx); close(done) }()
	r.stop = func() { cancel(); <-done }
	r.t.Cleanup(r.stop)
	return r.waitReady(m)
}

// rescan moves the fake clock by d and waits for the scan it causes.
func (r *editRig) rescan(d time.Duration) ([]string, int) {
	m := r.mark()
	r.clk.Advance(d)
	return r.waitReady(m)
}

func (r *editRig) start(day int) (Record, bool) {
	rec, ok, err := Read(r.data, 2026, day)
	if err != nil {
		r.t.Fatal(err)
	}
	return rec, ok
}

func (r *editRig) templateCalls(day int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tmpl[day]
}

// An edit of a waiting day's code starts it at the moment it is noticed;
// the template, a save of the same bytes, shared code, editor files and a
// day that has a start already do not, and are not even compared with the
// template.
func TestEditStartsTheDay(t *testing.T) {
	for _, poll := range []bool{false, true} {
		t.Run(map[bool]string{false: "notify", true: "poll"}[poll], func(t *testing.T) {
			r := newEditRig(t, unlock2.Add(time.Minute), true, poll)
			put(t, r.repo, "d01/main.go", "package main // day 1, worked on\n")
			put(t, r.repo, "d02/main.go", tmplMain)
			if _, wrote, _ := Start(r.data, 2026, 1, Run, "", unlock2); !wrote {
				t.Fatal("day 1's start")
			}
			dirs, m := r.run()
			// Shared code and a started day are not watched at all.
			if !slices.Equal(dirs, []string{"d02"}) {
				t.Fatalf("watched: %v", dirs)
			}

			put(t, r.repo, "d02/main.go", tmplMain) // saved, unchanged
			put(t, r.repo, "lib/grid.go", "package lib // shared, changed\n")
			put(t, r.repo, "d01/main.go", "package main // day 1, more\n")
			put(t, r.repo, "d02/.main.go.swp", "editor state")
			r.waitChange(m, "d02/.main.go.swp")
			if l := r.waitLooked(m, 2); l.started {
				t.Fatal("the unchanged save started the day")
			}
			if rec, ok := r.start(2); ok {
				t.Fatalf("started by a non-edit: %+v", rec)
			}
			if n := r.templateCalls(2); n != 0 {
				t.Fatalf("day 2 compared with the template %d times for unchanged bytes", n)
			}
			if n := r.templateCalls(1); n != 0 {
				t.Fatal("day 1 has a start: never compared")
			}

			r.clk.Advance(17 * time.Second) // not a rescan: the moment is the clock's
			noticed := r.clk.Now()
			m = r.mark()
			put(t, r.repo, "d02/main.go", "package main // day 2: parsing\n")
			if l := r.waitLooked(m, 2); !l.started {
				t.Fatal("the edit did not start the day")
			}
			rec, ok := r.start(2)
			if !ok || rec.Trigger != Edit || !rec.At.Equal(noticed) || rec.Command != "" {
				t.Fatalf("edit: %+v %v (noticed %s)", rec, ok, noticed)
			}
			r.mu.Lock()
			started := r.started
			r.mu.Unlock()
			if len(started) != 1 || started[0] != 2 {
				t.Fatalf("Started: %v", started)
			}
			// Started: further edits cost nothing, its directory is not
			// watched any more.
			if dirs, _ := r.waitReady(m); len(dirs) != 0 {
				t.Fatalf("still watched after the start: %v", dirs)
			}
			calls := r.templateCalls(2)
			put(t, r.repo, "d02/main.go", "package main // day 2: part 1\n")
			if r.templateCalls(2) != calls {
				t.Fatal("a started day is still compared")
			}
			if again, _ := r.start(2); !again.At.Equal(noticed) {
				t.Fatalf("first start overwritten: %+v", again)
			}
		})
	}
}

// A burst of saves within the debounce is one look at the day, after the
// last of them. The gaps between saves are a fifth of the debounce, which
// is long here so a loaded machine does not stretch a gap past it.
func TestEditDebounce(t *testing.T) {
	const debounce = 500 * time.Millisecond
	r := newEditRig(t, unlock2.Add(time.Minute), true, false)
	r.e.Debounce = debounce
	put(t, r.repo, "d02/main.go", "package main // before the daemon looked\n")
	_, m := r.run()
	for i := range 5 {
		if i > 0 {
			time.Sleep(debounce / 5) // the burst itself, not a wait for the watcher
		}
		put(t, r.repo, "d02/main.go", tmplMain+string(rune('a'+i)))
	}
	last := r.ownHash(2)
	r.waitStep(m, "day 2's start", func(s editStep) bool { return s.kind == editChecked && s.day == 2 && s.started })
	_, end := r.waitReady(m) // after the start: nothing of day 2 is pending
	looks := r.looks(m, end, 2)
	if len(looks) != 1 || looks[0].own != last {
		t.Fatalf("%d looks for one burst (the last save's: %v)", len(looks), len(looks) == 1 && looks[0].own == last)
	}
	if n := r.templateCalls(2); n != 1 {
		t.Fatalf("%d template compares for one burst", n)
	}
	if rec, ok := r.start(2); !ok || rec.Trigger != Edit {
		t.Fatalf("burst: %+v %v", rec, ok)
	}
}

// Changes are the day's by path: a file under another waiting day's
// directory starts that day, not this one; a solution directory is the
// day's too.
func TestEditAttributionByPath(t *testing.T) {
	r := newEditRig(t, calendar.Unlock(2026, 12).Add(time.Minute), true, false)
	for _, d := range []string{"d01", "d10", "d11"} {
		put(t, r.repo, d+"/main.go", tmplMain)
	}
	put(t, r.repo, "d11/aoc.toml", "[solution.fast]\n")
	put(t, r.repo, "d11/fast/main.go", tmplMain)
	_, m := r.run()
	put(t, r.repo, "d10/main.go", "package main // ten\n")
	if l := r.waitLooked(m, 10); !l.started {
		t.Fatal("day 10 edited")
	}
	if _, ok := r.start(10); !ok {
		t.Fatal("day 10's start")
	}
	_, end := r.waitReady(m) // every day the edit made pending was looked at
	for _, d := range []int{1, 11} {
		if l := r.looks(m, end, d); len(l) != 0 {
			t.Fatalf("day %d looked at for day 10's edit: %+v", d, l)
		}
		if _, ok := r.start(d); ok {
			t.Fatalf("day %d started by day 10's edit", d)
		}
	}
	m = end
	put(t, r.repo, "d11/fast/main.go", "package main // faster\n")
	if l := r.waitLooked(m, 11); !l.started {
		t.Fatal("a solution's file is the day's")
	}
	if rec, ok := r.start(11); !ok || rec.Trigger != Edit {
		t.Fatalf("a solution's file is the day's: %+v %v", rec, ok)
	}
	_, end = r.waitReady(m)
	if l := r.looks(m, end, 1); len(l) != 0 {
		t.Fatalf("day 1 looked at for day 11's edit: %+v", l)
	}
	if _, ok := r.start(1); ok {
		t.Fatal("day 1 untouched")
	}
}

// Nothing before the unlock counts: an edit then is not watched at all,
// and what the day holds at the unlock is the baseline. The next change
// after it starts the day.
func TestEditBeforeAndAtUnlock(t *testing.T) {
	r := newEditRig(t, unlock2.Add(-2*time.Minute), true, false)
	put(t, r.repo, "d01/main.go", tmplMain)
	put(t, r.repo, "d02/main.go", tmplMain)
	if _, wrote, _ := Start(r.data, 2026, 1, Command, "story", calendar.Unlock(2026, 1)); !wrote {
		t.Fatal("day 1's start")
	}
	if dirs, _ := r.run(); len(dirs) != 0 {
		t.Fatalf("watched before the unlock: %v", dirs)
	}
	put(t, r.repo, "d02/main.go", "package main // early\n")
	if _, ok := r.start(2); ok {
		t.Fatal("an edit before unlock started the day")
	}
	dirs, m := r.rescan(2 * time.Minute) // the unlock: its scan takes the baseline
	if !slices.Equal(dirs, []string{"d02"}) {
		t.Fatalf("watched at the unlock: %v", dirs)
	}
	if _, ok := r.start(2); ok {
		t.Fatal("the unlock's scan started the day for the pre-unlock edit")
	}
	put(t, r.repo, "d02/main.go", "package main // early\n") // the same bytes again
	if l := r.waitLooked(m, 2); l.started {
		t.Fatal("saving the pre-unlock edit unchanged started the day")
	}
	if _, ok := r.start(2); ok {
		t.Fatal("saving the pre-unlock edit unchanged started the day")
	}
	r.clk.Advance(5 * time.Second)
	m = r.mark()
	put(t, r.repo, "d02/main.go", "package main // after unlock\n")
	r.waitLooked(m, 2)
	if rec, ok := r.start(2); !ok || !rec.At.Equal(unlock2.Add(5*time.Second)) {
		t.Fatalf("at unlock: %+v %v", rec, ok)
	}
}

// The repo and the day's directory may appear while the day waits (aoc
// new): the template written then is no edit; a change after it is.
func TestEditRepoAppearsLater(t *testing.T) {
	r := newEditRig(t, unlock2.Add(time.Minute), false, false)
	if _, wrote, _ := Start(r.data, 2026, 1, Command, "story", calendar.Unlock(2026, 1)); !wrote {
		t.Fatal("day 1's start")
	}
	r.run()
	r.makeRepo()
	put(t, r.repo, "d02/main.go", tmplMain) // aoc new, by another process
	m := r.mark()
	_, end := r.rescan(time.Minute) // the appeared day is looked at in the scan
	if l := r.looks(m, end, 2); len(l) != 1 || l[0].own != r.ownHash(2) || l[0].started {
		t.Fatalf("the appeared day's looks in the scan: %+v", l)
	}
	if rec, ok := r.start(2); ok {
		t.Fatalf("the template started the day: %+v", rec)
	}
	if r.templateCalls(2) != 1 {
		t.Fatalf("the appeared day was compared %d times", r.templateCalls(2))
	}
	put(t, r.repo, "d02/main.go", "package main // mine\n")
	r.waitLooked(end, 2)
	if rec, ok := r.start(2); !ok || rec.Trigger != Edit {
		t.Fatalf("edit after the repo appeared: %+v %v", rec, ok)
	}
}

// With every unlocked day started or solved, the watcher waits for the
// next unlock without watching anything; with none left, it ends.
func TestEditNothingWaiting(t *testing.T) {
	last := calendar.Unlock(2026, 12)
	r := newEditRig(t, last.Add(time.Hour), true, false)
	for d := 1; d <= 12; d++ {
		if _, wrote, _ := Start(r.data, 2026, d, Run, "", last.Add(time.Minute)); !wrote {
			t.Fatal(d)
		}
	}
	done := make(chan struct{})
	go func() { r.e.Run(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a year with nothing left to start keeps watching")
	}
}
