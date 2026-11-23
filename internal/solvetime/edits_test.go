package solvetime

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// Short real timings for the debounce (it is about an editor's bursts);
// the start's moment and every rescan run on the fake clock.
const (
	editDebounce = 60 * time.Millisecond
	editSettle   = 400 * time.Millisecond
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
}

func newEditRig(t *testing.T, now time.Time, repoExists bool, forcePoll bool) *editRig {
	r := &editRig{t: t, data: t.TempDir(), repo: filepath.Join(t.TempDir(), "adventofcode-2026"), clk: clock.NewFake(now), tmpl: map[int]int{}}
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
	return r
}

func (r *editRig) makeRepo() {
	put(r.t, r.repo, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"go run ./{dir} {input}\"\n")
	put(r.t, r.repo, "go.mod", "module x\n")
	put(r.t, r.repo, "lib/grid.go", "package lib\n")
}

// run starts the watcher and waits for its first scan to finish (it then
// waits on the fake clock).
func (r *editRig) run() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.e.Run(ctx); close(done) }()
	r.stop = func() { cancel(); <-done }
	r.t.Cleanup(r.stop)
	r.waitScan()
}

func (r *editRig) waitScan() {
	if !r.clk.BlockUntil(1, 2*time.Second) {
		r.t.Fatal("the watcher did not wait for its next scan")
	}
	if r.e.ForcePoll {
		time.Sleep(60 * time.Millisecond) // polling takes its first snapshot
	}
}

// rescan moves the fake clock by d and waits for the scan it causes.
func (r *editRig) rescan(d time.Duration) {
	r.clk.Advance(d)
	r.waitScan()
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
			r.run()

			put(t, r.repo, "d02/main.go", tmplMain) // saved, unchanged
			put(t, r.repo, "lib/grid.go", "package lib // shared, changed\n")
			put(t, r.repo, "d01/main.go", "package main // day 1, more\n")
			put(t, r.repo, "d02/.main.go.swp", "editor state")
			time.Sleep(editSettle)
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
			put(t, r.repo, "d02/main.go", "package main // day 2: parsing\n")
			time.Sleep(editSettle)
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
			// Started: further edits cost nothing.
			calls := r.templateCalls(2)
			put(t, r.repo, "d02/main.go", "package main // day 2: part 1\n")
			time.Sleep(editSettle)
			if r.templateCalls(2) != calls {
				t.Fatal("a started day is still compared")
			}
			if again, _ := r.start(2); !again.At.Equal(noticed) {
				t.Fatalf("first start overwritten: %+v", again)
			}
		})
	}
}

// A burst of saves within the debounce is one look at the day.
func TestEditDebounce(t *testing.T) {
	r := newEditRig(t, unlock2.Add(time.Minute), true, false)
	put(t, r.repo, "d02/main.go", "package main // before the daemon looked\n")
	r.run()
	for i := range 5 {
		put(t, r.repo, "d02/main.go", tmplMain+string(rune('a'+i)))
		time.Sleep(editDebounce / 5)
	}
	time.Sleep(editSettle)
	if n := r.templateCalls(2); n != 1 {
		t.Fatalf("%d looks for one burst", n)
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
	r.run()
	put(t, r.repo, "d10/main.go", "package main // ten\n")
	time.Sleep(editSettle)
	if _, ok := r.start(10); !ok {
		t.Fatal("day 10 edited")
	}
	for _, d := range []int{1, 11} {
		if _, ok := r.start(d); ok {
			t.Fatalf("day %d started by day 10's edit", d)
		}
	}
	put(t, r.repo, "d11/fast/main.go", "package main // faster\n")
	time.Sleep(editSettle)
	if rec, ok := r.start(11); !ok || rec.Trigger != Edit {
		t.Fatalf("a solution's file is the day's: %+v %v", rec, ok)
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
	r.run()
	put(t, r.repo, "d02/main.go", "package main // early\n")
	time.Sleep(editSettle)
	if _, ok := r.start(2); ok {
		t.Fatal("an edit before unlock started the day")
	}
	r.rescan(2 * time.Minute)                                // the unlock
	put(t, r.repo, "d02/main.go", "package main // early\n") // the same bytes again
	time.Sleep(editSettle)
	if _, ok := r.start(2); ok {
		t.Fatal("saving the pre-unlock edit unchanged started the day")
	}
	r.clk.Advance(5 * time.Second)
	put(t, r.repo, "d02/main.go", "package main // after unlock\n")
	time.Sleep(editSettle)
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
	r.rescan(time.Minute)
	time.Sleep(editSettle)
	if rec, ok := r.start(2); ok {
		t.Fatalf("the template started the day: %+v", rec)
	}
	if r.templateCalls(2) != 1 {
		t.Fatalf("the appeared day was compared %d times", r.templateCalls(2))
	}
	put(t, r.repo, "d02/main.go", "package main // mine\n")
	time.Sleep(editSettle)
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
