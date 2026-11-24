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
// (Result.Dropped).
const (
	MaxFiles      = 1000
	MaxFilesBytes = 64 << 20
)

// GuestOut is AOC_OUT inside a VM: in scratch space, so fresh runs start
// with it empty.
const GuestOut = "/tmp/aoc-out"

// Dropped says what a run left in AOC_OUT that was not kept: how many
// files, their bytes (counted, never stored), and why.
type Dropped struct {
	Files int
	Bytes int64
	// Why names the limits that dropped them, in a fixed order: the
	// file count, the size, and files that are not regular (links).
	Why []string
}

// Reasons in Dropped.Why.
const (
	WhyCount   = "1000-file limit"
	WhySize    = "64 MiB limit"
	WhyIrregul = "not regular files"
)

func (d *Dropped) add(size int64, why string) {
	d.Files++
	d.Bytes += max(size, 0)
	for _, w := range d.Why {
		if w == why {
			return
		}
	}
	d.Why = append(d.Why, why)
	order := map[string]int{WhyCount: 0, WhySize: 1, WhyIrregul: 2}
	sort.Slice(d.Why, func(i, j int) bool { return order[d.Why[i]] < order[d.Why[j]] })
}

// CollectTar unpacks a run's AOC_OUT from a tar stream into dir: regular
// files only (links, devices and the like are skipped), names that stay
// inside dir, within the limits. It reports the files kept and what was
// dropped; files past the limits are read through and counted, not kept.
func CollectTar(r io.Reader, dir string) (int, Dropped, error) {
	tr := tar.NewReader(r)
	n, total := 0, int64(0)
	var d Dropped
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				d.add(0, WhySize) // a torn stream: something was lost
				return n, d, nil
			}
			return n, d, err
		}
		if h.Typeflag != tar.TypeReg {
			if h.Typeflag != tar.TypeDir {
				d.add(0, WhyIrregul)
			}
			continue
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if !filepath.IsLocal(name) || strings.HasPrefix(name, ".aoc") {
			d.add(h.Size, WhyIrregul)
			continue
		}
		switch {
		case n >= MaxFiles:
			d.add(h.Size, WhyCount)
			continue
		case total+h.Size > MaxFilesBytes:
			d.add(h.Size, WhySize)
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return n, d, err
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return n, d, err
		}
		w, err := io.Copy(f, io.LimitReader(tr, h.Size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return n, d, err
		}
		n, total = n+1, total+w
	}
	return n, d, nil
}

// TrimFiles applies the limits to a directory a native run wrote into:
// links and special files go, and files past the limits (in name order).
// It reports the files kept and what was dropped.
func TrimFiles(dir string) (int, Dropped) {
	var files []string
	var d Dropped
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		if e.Type()&fs.ModeSymlink != 0 || (!e.IsDir() && !e.Type().IsRegular()) {
			os.Remove(p)
			d.add(0, WhyIrregul)
			return nil
		}
		if !e.IsDir() {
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
		switch {
		case n >= MaxFiles:
			os.Remove(p)
			d.add(st.Size(), WhyCount)
			continue
		case total+st.Size() > MaxFilesBytes:
			os.Remove(p)
			d.add(st.Size(), WhySize)
			continue
		}
		n, total = n+1, total+st.Size()
	}
	return n, d
}
