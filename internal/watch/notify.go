// Package watch re-runs a day's solution when its code is saved: it notices
// saves (inotify on Linux, polling elsewhere), folds bursts of them into one,
// cancels a run that a newer save made stale, and stops after a while
// without saves. What a run does is the caller's (the daemon and `aoc run
// -watch` both run the samples, then the personal input).
package watch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Spec is what to watch, relative to Root: directories with everything
// below them, and single files directly in Root (the contract and module
// files; the rest of Root, such as build output, is never watched).
type Spec struct {
	Root  string
	Dirs  []string
	Files []string
}

// Overflow is sent instead of a path when changes were lost (the kernel's
// queue overflowed): the receiver should look at everything again.
const Overflow = ""

// errNoInotify means this platform has no inotify; polling takes over.
var errNoInotify = errors.New("inotify is not available here")

// Notify sends the relative path of each file that may have changed under
// spec until ctx ends. It uses inotify where it can, else polls every poll;
// how says which. Paths can repeat and include files that are not code
// (editor swap files): callers filter.
func Notify(ctx context.Context, spec Spec, poll time.Duration, forcePoll bool) (ch <-chan string, how string, err error) {
	if !forcePoll {
		if ch, err := inotifyWatch(ctx, spec); err == nil {
			return ch, "inotify", nil
		} else if !errors.Is(err, errNoInotify) {
			return nil, "", err
		}
	}
	return pollWatch(ctx, spec, poll), "polling", nil
}

// skipDir leaves out directories that are never solution code: hidden ones
// (.git, editor state) and node_modules, which can be huge.
func skipDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == "node_modules"
}

// walkDirs calls fn for every directory at or below the spec's directories
// (relative, slash-separated), skipping the ones skipDir names.
func walkDirs(root string, rel string, fn func(rel string)) {
	filepath.WalkDir(filepath.Join(root, filepath.FromSlash(rel)), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		r, _ := filepath.Rel(root, p)
		r = filepath.ToSlash(r)
		if r != rel && skipDir(d.Name()) {
			return filepath.SkipDir
		}
		fn(r)
		return nil
	})
}

// fileState is what polling compares.
type fileState struct {
	mod  time.Time
	size int64
	mode fs.FileMode
}

// snapshot lists the watched files with their state.
func snapshot(spec Spec) map[string]fileState {
	out := map[string]fileState{}
	add := func(rel string) {
		if st, err := os.Lstat(filepath.Join(spec.Root, filepath.FromSlash(rel))); err == nil && !st.IsDir() {
			out[rel] = fileState{st.ModTime(), st.Size(), st.Mode()}
		}
	}
	for _, f := range spec.Files {
		add(f)
	}
	for _, d := range spec.Dirs {
		walkDirs(spec.Root, d, func(dir string) {
			ents, _ := os.ReadDir(filepath.Join(spec.Root, filepath.FromSlash(dir)))
			for _, e := range ents {
				if !e.IsDir() {
					add(dir + "/" + e.Name())
				}
			}
		})
	}
	return out
}

// pollWatch compares modification times, sizes and modes every interval:
// small, portable, and enough for a few directories of code.
func pollWatch(ctx context.Context, spec Spec, every time.Duration) <-chan string {
	if every <= 0 {
		every = 500 * time.Millisecond
	}
	ch := make(chan string, 64)
	go func() {
		defer close(ch)
		prev := snapshot(spec)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			cur := snapshot(spec)
			var changed []string
			for p, st := range cur {
				if old, ok := prev[p]; !ok || old != st {
					changed = append(changed, p)
				}
			}
			for p := range prev {
				if _, ok := cur[p]; !ok {
					changed = append(changed, p)
				}
			}
			prev = cur
			for _, p := range changed {
				select {
				case ch <- p:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return ch
}
