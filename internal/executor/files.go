package executor

import (
	"archive/tar"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Limits on what a run may leave in AOC_OUT. Past them, files are dropped
// (Result.FilesCut).
const (
	MaxFiles      = 1000
	MaxFilesBytes = 64 << 20
)

// GuestOut is AOC_OUT inside a VM: in scratch space, so fresh runs start
// with it empty.
const GuestOut = "/tmp/aoc-out"

// CollectTar unpacks a run's AOC_OUT from a tar stream into dir: regular
// files only (links, devices and the like are skipped), names that stay
// inside dir, within the limits. It reports the files kept and whether any
// were dropped.
func CollectTar(r io.Reader, dir string) (int, bool, error) {
	tr := tar.NewReader(io.LimitReader(r, MaxFilesBytes+(4<<20)))
	n, total, cut := 0, int64(0), false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return n, true, nil // the stream went past the limit
			}
			return n, cut, err
		}
		if h.Typeflag != tar.TypeReg {
			if h.Typeflag != tar.TypeDir {
				cut = true
			}
			continue
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if !filepath.IsLocal(name) || strings.HasPrefix(name, ".aoc") {
			cut = true
			continue
		}
		if n >= MaxFiles || total+h.Size > MaxFilesBytes {
			cut = true
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return n, cut, err
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return n, cut, err
		}
		w, err := io.Copy(f, io.LimitReader(tr, h.Size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return n, cut, err
		}
		n, total = n+1, total+w
	}
	return n, cut, nil
}

// TrimFiles applies the limits to a directory a native run wrote into:
// links and special files go, and files past the limits (in name order).
func TrimFiles(dir string) (int, bool) {
	var files []string
	cut := false
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			os.Remove(p)
			cut = true
			return nil
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	n, total := 0, int64(0)
	for _, p := range files {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if n >= MaxFiles || total+st.Size() > MaxFilesBytes {
			os.Remove(p)
			cut = true
			continue
		}
		n, total = n+1, total+st.Size()
	}
	return n, cut
}
