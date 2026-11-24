package watch

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

func watchModes() []bool {
	modes := []bool{true}
	if runtime.GOOS == "linux" {
		modes = append(modes, false)
	}
	return modes
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// The repo can be reached through a symlink (a profile's repo path linking
// to the real checkout): saves made through the link are seen, reported
// relative to the root as given.
func TestNotifySymlinkedRoot(t *testing.T) {
	for _, poll := range watchModes() {
		name := map[bool]string{true: "polling", false: "inotify"}[poll]
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			real := filepath.Join(tmp, "repo")
			writeFile(t, real, "aoc.toml", "a")
			writeFile(t, real, "d01/answer", "a")
			root := filepath.Join(tmp, "repo-2026")
			symlink(t, real, root)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch, how, err := Notify(ctx, Spec{Root: root, Dirs: []string{""}}, 20*time.Millisecond, poll)
			if err != nil || how != name {
				t.Fatalf("%s %v", how, err)
			}
			time.Sleep(50 * time.Millisecond) // polling: the first snapshot is taken
			writeFile(t, root, "d01/answer", "bb")
			writeFile(t, root, "lib/new.go", "x")
			got := collect(ch, 300*time.Millisecond)
			for _, want := range []string{"d01/answer", "lib/new.go"} {
				if !got[want] {
					t.Errorf("missed %s (got %v)", want, got)
				}
			}
			cancel()
			for range ch {
			}
		})
	}
}

// A symlink inside the repo is code the way the hash and the VM's repo tar
// see it: a link (its target is what counts), not the files it points to.
// Retargeting it is a save; editing what it points at is not, and is not
// watched (outside the repo it may be anything, however large).
func TestNotifySymlinkInsideRepo(t *testing.T) {
	for _, poll := range watchModes() {
		name := map[bool]string{true: "polling", false: "inotify"}[poll]
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			root := filepath.Join(tmp, "repo")
			writeFile(t, root, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"true\"\n")
			writeFile(t, root, "d01/main.go", "a")
			writeFile(t, tmp, "shared-a/x.go", "a")
			writeFile(t, tmp, "shared-b/x.go", "b")
			symlink(t, filepath.Join(tmp, "shared-a"), filepath.Join(root, "lib"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch, _, err := Notify(ctx, Spec{Root: root, Dirs: []string{""}}, 20*time.Millisecond, poll)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond)
			writeFile(t, tmp, "shared-a/x.go", "edited")
			if got := collect(ch, 300*time.Millisecond); len(got) != 0 {
				t.Errorf("followed the link: %v", got)
			}
			before := repofiles.DayHash(root, 1)
			tmpLink := filepath.Join(root, "lib.new")
			symlink(t, filepath.Join(tmp, "shared-b"), tmpLink)
			if err := os.Rename(tmpLink, filepath.Join(root, "lib")); err != nil {
				t.Fatal(err)
			}
			if got := collect(ch, 300*time.Millisecond); !got["lib"] {
				t.Errorf("missed the retargeted link: %v", got)
			}
			if repofiles.DayHash(root, 1) == before {
				t.Error("the hash missed the retargeted link")
			}
			cancel()
			for range ch {
			}
		})
	}
}

// A session on a repo reached through a symlink runs on a save made through
// the link, and records it as the last save.
func TestSessionSymlinkedRoot(t *testing.T) {
	for _, poll := range watchModes() {
		name := map[bool]string{true: "polling", false: "inotify"}[poll]
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			real := filepath.Join(tmp, "repo")
			writeFile(t, real, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"true\"\n")
			writeFile(t, real, "d01/main.go", "package main\n")
			root := filepath.Join(tmp, "repo-2026")
			symlink(t, real, root)
			var mu sync.Mutex
			runs := 0
			cycle := func(context.Context, Settings, func(string)) (Result, bool) {
				mu.Lock()
				runs++
				mu.Unlock()
				return Result{}, true
			}
			s, err := Start(context.Background(), Settings{Year: 2026, Day: 1, Part: 1, Repo: root}, cycle,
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
			time.Sleep(50 * time.Millisecond)
			writeFile(t, root, "d01/main.go", "package main // edited\n")
			want(2, "a save through the link")
			if st := s.Status(); st.LastSave == nil {
				t.Fatalf("no last save: %+v", st)
			}
		})
	}
}
