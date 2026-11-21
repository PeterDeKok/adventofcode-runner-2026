package vm

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// releaseFiles maps release file names to paths in an assets directory.
// VM assets exist for linux/amd64 hosts (KVM) only.
func releaseFiles(dir string) map[string]string {
	m := map[string]string{
		"aoc-vm_kernel_amd64.gz":     "kernel/bzImage",
		"aoc-vm_cache_amd64.ext4.gz": "cache-template.ext4",
	}
	for _, n := range Executors() {
		m["aoc-vm_"+n+"_amd64.ext4.gz"] = "images/" + n + ".ext4"
	}
	return m
}

// ReleaseFileNames lists the VM files a release carries.
func ReleaseFileNames() []string {
	var out []string
	for n := range releaseFiles("") {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Pack writes the release files for the assets in dir into out (make dist):
// gzip without names or times, so equal assets give equal files.
func Pack(dir, out string) error {
	for name, rel := range releaseFiles(dir) {
		in, err := os.Open(filepath.Join(dir, rel))
		if err != nil {
			return fmt.Errorf("%s: %w (build the assets first: make vm)", rel, err)
		}
		f, err := os.Create(filepath.Join(out, name))
		if err != nil {
			in.Close()
			return err
		}
		zw, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
		_, err = io.Copy(zw, in)
		in.Close()
		if cerr := zw.Close(); err == nil {
			err = cerr
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Downloader fetches signature-checked release files (update.Updater).
type Downloader interface {
	DownloadVerified(ctx context.Context, tag, file string, w io.Writer) error
}

// Fetch downloads release tag's VM assets into dir, each checked against the
// release's signed SHA256SUMS before it is unpacked, then writes vm.json.
func Fetch(ctx context.Context, d Downloader, tag, dir string, log io.Writer) error {
	if log == nil {
		log = io.Discard
	}
	for _, name := range ReleaseFileNames() {
		rel := releaseFiles(dir)[name]
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		fmt.Fprintf(log, "downloading %s\n", name)
		gz, err := os.CreateTemp(dir, ".download-*")
		if err != nil {
			return err
		}
		err = func() error {
			defer os.Remove(gz.Name())
			defer gz.Close()
			if err := d.DownloadVerified(ctx, tag, name, gz); err != nil {
				return err
			}
			if _, err := gz.Seek(0, io.SeekStart); err != nil {
				return err
			}
			zr, err := gzip.NewReader(gz)
			if err != nil {
				return err
			}
			return sparseWrite(zr, dst)
		}()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return WriteAssets(dir, "release", tag)
}

// sparseWrite writes r to dst (via a temporary file), leaving zero blocks as
// holes: the cache template is gigabytes of mostly nothing.
func sparseWrite(r io.Reader, dst string) error {
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	zero := make([]byte, len(buf))
	var off int64
	for {
		n, rerr := io.ReadFull(r, buf)
		if n > 0 {
			if !bytes.Equal(buf[:n], zero[:n]) {
				if _, err := out.WriteAt(buf[:n], off); err != nil {
					out.Close()
					return err
				}
			}
			off += int64(n)
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}
		if rerr != nil {
			out.Close()
			return rerr
		}
	}
	if err := out.Truncate(off); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
