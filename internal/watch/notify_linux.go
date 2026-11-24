package watch

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"unsafe"

	"golang.org/x/sys/unix"
)

// What counts as a save: a file written and closed, moved in or out
// (editors that write a copy and rename it over the original), created or
// deleted. Plain modifications are left out: a save ends in a close.
const inMask = unix.IN_CLOSE_WRITE | unix.IN_MOVED_TO | unix.IN_MOVED_FROM | unix.IN_CREATE | unix.IN_DELETE | unix.IN_ATTRIB | unix.IN_DELETE_SELF

// inotifyWatch watches the spec's directories (each directory below them
// too, including ones created later) and the root for its named files.
func inotifyWatch(ctx context.Context, spec Spec) (<-chan string, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, errNoInotify
	}
	w := &inotify{fd: fd, spec: spec, root: spec.Root, dirs: map[int32]string{}, files: map[string]bool{}}
	for _, f := range spec.Files {
		w.files[f] = true
	}
	w.rootAll = slices.Contains(spec.Dirs, "")
	if len(spec.Files) > 0 && !w.rootAll {
		if err := w.add(""); err != nil {
			unix.Close(fd)
			return nil, err
		}
	}
	for _, d := range spec.Dirs {
		walkDirs(spec, d, func(rel string) { w.add(rel) })
	}
	ch := make(chan string, 64)
	go w.loop(ctx, ch)
	return ch, nil
}

type inotify struct {
	fd   int
	spec Spec
	// rootAll: the root is watched whole, not only for its named files.
	rootAll bool
	root    string
	dirs    map[int32]string // watch descriptor → directory, relative ("" is the root)
	files   map[string]bool  // root files to report
}

func (w *inotify) add(rel string) error {
	wd, err := unix.InotifyAddWatch(w.fd, filepath.Join(w.root, filepath.FromSlash(rel)), inMask|unix.IN_ONLYDIR)
	if err != nil {
		return err
	}
	w.dirs[int32(wd)] = rel
	return nil
}

// loop reads events until ctx ends. The descriptor is non-blocking and
// polled with a timeout, so ending ctx is noticed within a quarter second.
func (w *inotify) loop(ctx context.Context, ch chan<- string) {
	defer close(ch)
	defer unix.Close(w.fd)
	buf := make([]byte, 64<<10)
	send := func(p string) bool {
		select {
		case ch <- p:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for ctx.Err() == nil {
		pfd := []unix.PollFd{{Fd: int32(w.fd), Events: unix.POLLIN}}
		if n, err := unix.Poll(pfd, 250); err != nil || n == 0 {
			continue
		}
		n, err := unix.Read(w.fd, buf)
		if err != nil || n <= 0 {
			continue
		}
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off]))
			nameBytes := buf[off+unix.SizeofInotifyEvent : off+unix.SizeofInotifyEvent+int(ev.Len)]
			off += unix.SizeofInotifyEvent + int(ev.Len)
			name := cstring(nameBytes)
			if ev.Mask&unix.IN_Q_OVERFLOW != 0 {
				if !send(Overflow) {
					return
				}
				continue
			}
			dir, ok := w.dirs[ev.Wd]
			if !ok {
				continue
			}
			if ev.Mask&unix.IN_IGNORED != 0 {
				delete(w.dirs, ev.Wd) // the directory went away
				continue
			}
			if name == "" {
				continue // an event on the directory itself
			}
			rel := path.Join(dir, name)
			if dir == "" && !w.rootAll {
				if ev.Mask&unix.IN_ISDIR != 0 || !w.files[name] {
					continue // the root: only its named files
				}
			} else if ev.Mask&unix.IN_ISDIR != 0 {
				if ev.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 && !w.spec.skips(rel) {
					// A new directory: watch it and everything below, and
					// report what is already in it (written before the
					// watch existed).
					walkDirs(w.spec, rel, func(sub string) {
						w.add(sub)
						ents, _ := os.ReadDir(filepath.Join(w.root, filepath.FromSlash(sub)))
						for _, e := range ents {
							if !e.IsDir() && !send(path.Join(sub, e.Name())) {
								return
							}
						}
					})
				} else if ev.Mask&(unix.IN_DELETE|unix.IN_MOVED_FROM) != 0 && !send(Overflow) {
					return // a directory went: its files sent no events of their own
				}
				continue
			}
			if !send(rel) {
				return
			}
		}
	}
}

func cstring(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
