package watch

import (
	"context"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// The watcher looks at exactly what the day's code hash covers: a shared
// helper anywhere outside other days' directories runs the day again (and
// changes the hash); another day's code, ignored build output and the
// top-level README do neither. A new directory of shared code is picked up.
func TestWatchCoversSharedCode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, poll := range watchModes() {
		name := map[bool]string{true: "polling", false: "inotify"}[poll]
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"true\"\n")
			writeFile(t, root, ".gitignore", "bin/\n")
			writeFile(t, root, "d03/main.go", "package main\n")
			writeFile(t, root, "d04/main.go", "package main\n")
			writeFile(t, root, "lib/grid.go", "package lib\n")
			writeFile(t, root, "bin/old", "x")
			if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			c, _ := contract.Load(root)
			skip := repofiles.WatchSkip(c, 3)
			for dir, want := range map[string]bool{"d04": true, "bin": true, "lib": false, "d03": false, "nothing-yet": false} {
				if got := skip(dir); got != want {
					t.Errorf("skip(%q) = %v, want %v", dir, got, want)
				}
			}

			var mu sync.Mutex
			runs := 0
			cycle := func(context.Context, Settings, func(string)) (Result, bool) {
				mu.Lock()
				runs++
				mu.Unlock()
				return Result{}, true
			}
			tr := newTracer()
			s, err := Start(context.Background(), Settings{Year: 2026, Day: 3, Part: 1, Repo: root}, cycle,
				Options{Debounce: debounce, Idle: time.Minute, Poll: 20 * time.Millisecond, ForcePoll: poll, trace: tr.trace})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Stop()
			count := func() int { mu.Lock(); defer mu.Unlock(); return runs }
			want := func(n int, what string) {
				t.Helper()
				if got := count(); got != n {
					t.Fatalf("%s: %d runs, want %d", what, got, n)
				}
			}
			m := tr.waitKicked(t, 0)
			want(1, "turned on")
			before := repofiles.DayHash(root, 3)
			writeFile(t, root, "lib/grid.go", "package lib // edited\n")
			m = tr.waitSaved(t, m, "lib/grid.go")
			want(2, "a shared helper")
			if repofiles.DayHash(root, 3) == before {
				t.Fatal("the hash missed the shared helper")
			}
			before = repofiles.DayHash(root, 3)
			writeFile(t, root, "d04/main.go", "package main // another day\n")
			writeFile(t, root, "bin/new", "build output")
			writeFile(t, root, "README.md", "# notes\n")
			m = tr.sync(t, root, "lib") // the watcher has seen these, or never will
			want(2, "another day, build output, the README")
			if repofiles.DayHash(root, 3) != before {
				t.Fatal("the hash changed for what the watcher ignores")
			}
			writeFile(t, root, "lib/graph/graph.go", "package graph\n")
			tr.waitSaved(t, m, "lib/graph/graph.go")
			want(3, "a new shared package")
		})
	}
}
