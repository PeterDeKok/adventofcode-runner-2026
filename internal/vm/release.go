package vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

// A release carries the guest kernel (the only GPL binary aoc ships), its
// corresponding source and the guest agent; no executor images: aoc builds
// those itself from their recipes, downloading the parts from upstream.
const (
	ReleaseKernel       = "aoc-vm_kernel_amd64.gz"
	ReleaseKernelSource = "aoc-vm_kernel-source.tar"
	ReleaseAgent        = "aoc-vm_agent_amd64.gz"
)

// ReleaseFileNames lists the VM files a release carries.
func ReleaseFileNames() []string {
	return []string{ReleaseAgent, ReleaseKernel, ReleaseKernelSource}
}

// KernelSource is the upstream tarball the kernel is built from.
type KernelSource struct {
	Version, URL, SHA256 string
}

// PinnedKernelSource is the kernel.org tarball of the pinned kernel.
func PinnedKernelSource() (KernelSource, error) {
	v, sha, err := PinnedKernel()
	if err != nil {
		return KernelSource{}, err
	}
	major, _, _ := strings.Cut(v, ".")
	return KernelSource{Version: v, SHA256: sha, URL: "https://cdn.kernel.org/pub/linux/kernel/v" + major + ".x/linux-" + v + ".tar.xz"}, nil
}

// PackOptions configure Pack.
type PackOptions struct {
	Dir       string        // assets with the built kernel
	Out       string        // release directory
	Downloads string        // download cache for the kernel source (default Dir/downloads)
	Source    *KernelSource // default: PinnedKernelSource
	Log       io.Writer
}

// Pack writes the release's VM files (make dist): the kernel, gzipped
// without names or times so equal kernels give equal files, and its source:
// a tar of the verbatim kernel.org tarball (checked against the pin) with
// the config and build recipe it was built with.
func Pack(ctx context.Context, o PackOptions) error {
	if o.Downloads == "" {
		o.Downloads = filepath.Join(o.Dir, "downloads")
	}
	src := o.Source
	if src == nil {
		s, err := PinnedKernelSource()
		if err != nil {
			return err
		}
		src = &s
	}
	in, err := os.Open(filepath.Join(o.Dir, "kernel", "bzImage"))
	if err != nil {
		return fmt.Errorf("%w (build the kernel first: make vm)", err)
	}
	defer in.Close()
	if err := writeGzip(in, filepath.Join(o.Out, ReleaseKernel)); err != nil {
		return err
	}
	ag, err := os.Open(AgentPath(o.Dir))
	if err != nil {
		return fmt.Errorf("%w (the guest agent: make vm)", err)
	}
	defer ag.Close()
	if err := writeGzip(ag, filepath.Join(o.Out, ReleaseAgent)); err != nil {
		return err
	}
	cache := &vmimage.Cache{Dir: o.Downloads, Log: o.Log}
	tarball, err := cache.Get(ctx, src.URL, src.SHA256)
	if err != nil {
		return fmt.Errorf("kernel source: %w", err)
	}
	return writeKernelSource(filepath.Join(o.Out, ReleaseKernelSource), tarball, *src)
}

func writeGzip(in io.Reader, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	zw, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	_, err = io.Copy(zw, in)
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// writeKernelSource writes the kernel's corresponding source as one tar.
func writeKernelSource(out, tarball string, src KernelSource) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(f)
	add := func(name string, b []byte, r io.Reader, size int64) error {
		if r == nil {
			r, size = bytes.NewReader(b), int64(len(b))
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: size, Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0), Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := io.Copy(tw, r)
		return err
	}
	err = func() error {
		readme := fmt.Sprintf(`aoc guest kernel: corresponding source

linux-%[1]s.tar.xz  the unmodified kernel.org release (sha256 %[2]s,
                    from %[3]s)
Dockerfile          how the released bzImage was built (docker build -o OUT .)
aoc.config          the configuration merged into tinyconfig

The kernel is GPL-2.0 (see COPYING in the tarball). aoc runs it in its VMs;
nothing else in aoc's release is derived from it.
`, src.Version, src.SHA256, src.URL)
		if err := add("README", []byte(readme), nil, 0); err != nil {
			return err
		}
		for _, n := range []string{"Dockerfile", "aoc.config"} {
			b, err := files.ReadFile("files/kernel/" + n)
			if err != nil {
				return err
			}
			if err := add(n, b, nil, 0); err != nil {
				return err
			}
		}
		t, err := os.Open(tarball)
		if err != nil {
			return err
		}
		defer t.Close()
		fi, err := t.Stat()
		if err != nil {
			return err
		}
		return add("linux-"+src.Version+".tar.xz", nil, t, fi.Size())
	}()
	if cerr := tw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Downloader fetches signature-checked release files (update.Updater).
type Downloader interface {
	DownloadVerified(ctx context.Context, tag, file string, w io.Writer) error
}

// Fetch downloads release tag's kernel and guest agent into dir, each
// checked against the release's signed SHA256SUMS before it is used, writes
// the agent's boot disk and the empty cache image locally and writes
// vm.json, keeping the images built here (they hold no agent).
func Fetch(ctx context.Context, d Downloader, tag, dir string, log io.Writer) error {
	if log == nil {
		log = io.Discard
	}
	get := func(name, dst string) error {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		fmt.Fprintf(log, "downloading %s\n", name)
		gz, err := os.CreateTemp(dir, ".download-*")
		if err != nil {
			return err
		}
		defer os.Remove(gz.Name())
		defer gz.Close()
		if err := d.DownloadVerified(ctx, tag, name, gz); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := gz.Seek(0, io.SeekStart); err != nil {
			return err
		}
		zr, err := gzip.NewReader(gz)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return sparseWrite(zr, dst)
	}
	agentTmp := filepath.Join(dir, ".agent-download")
	defer os.Remove(agentTmp)
	if err := get(ReleaseAgent, agentTmp); err != nil {
		return err
	}
	if err := get(ReleaseKernel, filepath.Join(dir, "kernel", "bzImage")); err != nil {
		return err
	}
	bin, err := os.ReadFile(agentTmp)
	if err != nil {
		return err
	}
	if err := InstallAgent(dir, bin); err != nil {
		return err
	}
	if err := ensureCacheTemplate(dir, 0); err != nil {
		return err
	}
	return WriteAssets(dir, "release", tag, keptImages(dir))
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
