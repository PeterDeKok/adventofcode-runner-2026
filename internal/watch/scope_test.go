package watch

import (
	"context"
	"os/exec"
	"runtime"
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
	modes := []bool{true}
	if runtime.GOOS == "linux" {
		modes = append(modes, false)
	}
	for _, poll := range modes {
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
			s, err := Start(context.Background(), Settings{Year: 2026, Day: 3, Part: 1, Repo: root}, cycle,
				Options{Debounce: debounce, Idle: time.Minute, Poll: 20 * time.Millisecond, ForcePoll: poll})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Stop()
			count := func() int { mu.Lock(); defer mu.Unlock(); return runs }
			want := func(n int, what string) {
				t.Helper()
				deadline := time.Now().Add(2 * time.Second)
				for count() < n && time.Now().Before(deadline) {
					time.Sleep(10 * time.Millisecond)
				}
				time.Sleep(settle)
				if got := count(); got != n {
					t.Fatalf("%s: %d runs, want %d", what, got, n)
				}
			}
			want(1, "turned on")
			time.Sleep(50 * time.Millisecond) // polling: the first snapshot is taken
			before := repofiles.DayHash(root, 3)
			writeFile(t, root, "lib/grid.go", "package lib // edited\n")
			want(2, "a shared helper")
			if repofiles.DayHash(root, 3) == before {
				t.Fatal("the hash missed the shared helper")
			}
			before = repofiles.DayHash(root, 3)
			writeFile(t, root, "d04/main.go", "package main // another day\n")
			writeFile(t, root, "bin/new", "build output")
			writeFile(t, root, "README.md", "# notes\n")
			want(2, "another day, build output, the README")
			if repofiles.DayHash(root, 3) != before {
				t.Fatal("the hash changed for what the watcher ignores")
			}
			writeFile(t, root, "lib/graph/graph.go", "package graph\n")
			want(3, "a new shared package")
		})
	}
}
