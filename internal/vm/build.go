// Package vm runs solution phases in QEMU/KVM virtual machines: a shared,
// pinned kernel; one read-only ext4 image per executor, built from a plain
// Dockerfile with the guest agent injected; a build VM that reaches package
// registries only through the host's allowlisting proxy; and a run VM with no
// network device at all. Code and input go in through the agent; nothing is
// shared with the host's filesystem.
package vm

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

//go:embed files
var files embed.FS

// Manifest describes an executor (files/executors/<name>/manifest.toml).
type Manifest struct {
	Schema   int               `toml:"schema"`
	Name     string            `toml:"name"`
	Allow    []string          `toml:"allow"`     // host:port the build VM may reach
	BuildEnv map[string]string `toml:"build_env"` // build phase environment
	RunEnv   map[string]string `toml:"run_env"`   // run phase environment
}

// Manifests returns the executors this binary knows, by name.
func Manifests() (map[string]Manifest, error) {
	out := map[string]Manifest{}
	dirs, err := fs.ReadDir(files, "files/executors")
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		b, err := files.ReadFile("files/executors/" + d.Name() + "/manifest.toml")
		if err != nil {
			return nil, err
		}
		var m Manifest
		if err := tomlx.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("executor %s: %w", d.Name(), err)
		}
		if m.Schema != 1 || m.Name != d.Name() {
			return nil, fmt.Errorf("executor %s: bad manifest", d.Name())
		}
		out[m.Name] = m
	}
	return out, nil
}

// Executors lists the executor names, sorted.
func Executors() []string {
	ms, _ := Manifests()
	var names []string
	for n := range ms {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// AssetsSchema is the current vm.json schema.
const AssetsSchema = 1

// Assets is vm.json: what is in an assets directory.
type Assets struct {
	Schema   int               `json:"schema" doc:"format version"`
	Source   string            `json:"source" doc:"local (built here with Docker) or release (downloaded, signature-checked)"`
	Version  string            `json:"version" doc:"aoc version that built or downloaded them"`
	BuiltAt  time.Time         `json:"built_at" doc:"when"`
	Protocol int               `json:"protocol" doc:"guest agent protocol version"`
	Kernel   string            `json:"kernel" doc:"sha256 of kernel/bzImage"`
	Images   map[string]string `json:"images" doc:"executor name -> sha256 of images/<name>.ext4"`
	Cache    string            `json:"cache" doc:"sha256 of cache-template.ext4 (empty dependency cache)"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "vm-assets",
		Path:     "~/.cache/aoc/vm/vm.json (with kernel/bzImage, images/<executor>.ext4, cache-template.ext4, caches/<executor>.ext4)",
		Encoding: "JSON",
		Schema:   AssetsSchema,
		Doc: `The VM executor's kernel and executor images, built locally (aoc vm build, needs Docker)
or downloaded from the release and checked against its signed SHA256SUMS. caches/ holds the
build VMs' writable dependency caches (Go modules, npm); everything here can be deleted and
rebuilt or re-downloaded.`,
		Example: Assets{},
	})
}

// BuildOptions configure Build.
type BuildOptions struct {
	Dir       string    // assets directory to write
	Agent     []byte    // the aoc-agent binary (linux/amd64, static)
	Executors []string  // default: all
	Docker    string    // docker binary (default "docker")
	Log       io.Writer // progress
	Version   string
	CacheMB   int // size of the empty dependency cache image (default 4096)
}

// Build runs the image pipeline: kernel, executor images (Dockerfile ->
// exported filesystem + agent -> read-only ext4) and the empty cache image.
// Only Docker is needed; nothing runs as root on the host.
func Build(ctx context.Context, o BuildOptions) error {
	if len(o.Agent) == 0 {
		return errors.New("no agent binary (build cmd/aoc-agent first: make vm)")
	}
	if o.Docker == "" {
		o.Docker = "docker"
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.CacheMB == 0 {
		o.CacheMB = 4096
	}
	all, err := Manifests()
	if err != nil {
		return err
	}
	if len(o.Executors) == 0 {
		o.Executors = Executors()
	}
	for _, n := range o.Executors {
		if _, ok := all[n]; !ok {
			return fmt.Errorf("unknown executor %q (have %s)", n, strings.Join(Executors(), ", "))
		}
	}
	ctxDir, err := os.MkdirTemp("", "aoc-vm-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ctxDir)
	if err := os.CopyFS(ctxDir, mustSub(files, "files")); err != nil {
		return err
	}
	for _, d := range []string{"kernel", "images"} {
		if err := os.MkdirAll(filepath.Join(o.Dir, d), 0o755); err != nil {
			return err
		}
	}
	d := docker{bin: o.Docker, log: o.Log}

	fmt.Fprintln(o.Log, "kernel: building (pinned Linux LTS; the first build takes a few minutes)")
	kout := filepath.Join(ctxDir, "kernel-out")
	if err := d.run(ctx, nil, nil, "build", "-q", "-o", kout, filepath.Join(ctxDir, "kernel")); err != nil {
		return fmt.Errorf("kernel: %w", err)
	}
	if err := copyFile(filepath.Join(kout, "bzImage"), filepath.Join(o.Dir, "kernel", "bzImage")); err != nil {
		return err
	}

	packTag := "aoc-vm-pack:" + treeHash(ctxDir, "pack")
	if err := d.run(ctx, nil, nil, "build", "-q", "-t", packTag, filepath.Join(ctxDir, "pack")); err != nil {
		return fmt.Errorf("pack image: %w", err)
	}
	owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	outDir, err := filepath.Abs(o.Dir)
	if err != nil {
		return err
	}
	pack := func(stdin io.Reader, args ...string) error {
		a := append([]string{"run", "--rm", "-i", "--network", "none", "-e", "OWNER=" + owner, "-v", outDir + ":/out", packTag}, args...)
		return d.run(ctx, stdin, nil, a...)
	}

	for _, name := range o.Executors {
		fmt.Fprintf(o.Log, "image %s: docker build\n", name)
		tag := "aoc-vm-" + name + ":" + treeHash(ctxDir, "executors/"+name)
		if err := d.run(ctx, nil, nil, "build", "-q", "-t", tag, filepath.Join(ctxDir, "executors", name)); err != nil {
			return fmt.Errorf("image %s: %w", name, err)
		}
		var envOut bytes.Buffer
		if err := d.run(ctx, nil, &envOut, "image", "inspect", "--format", "{{json .Config.Env}}", tag); err != nil {
			return err
		}
		var cid bytes.Buffer
		if err := d.run(ctx, nil, &cid, "create", tag); err != nil {
			return err
		}
		id := strings.TrimSpace(cid.String())
		fmt.Fprintf(o.Log, "image %s: export + agent -> ext4\n", name)
		err := func() error {
			defer d.run(context.Background(), nil, nil, "rm", id)
			pr, pw := io.Pipe()
			export := exec.CommandContext(ctx, o.Docker, "export", id)
			exported, err := export.StdoutPipe()
			if err != nil {
				return err
			}
			export.Stderr = o.Log
			if err := export.Start(); err != nil {
				return err
			}
			go func() {
				pw.CloseWithError(inject(exported, pw, o.Agent, envOut.Bytes(), name))
			}()
			perr := pack(pr, "rootfs", "images/"+name+".ext4.tmp")
			pr.CloseWithError(io.ErrClosedPipe)
			if werr := export.Wait(); werr != nil && perr == nil {
				perr = werr
			}
			return perr
		}()
		if err != nil {
			os.Remove(filepath.Join(o.Dir, "images", name+".ext4.tmp"))
			return fmt.Errorf("image %s: %w", name, err)
		}
		if err := os.Rename(filepath.Join(o.Dir, "images", name+".ext4.tmp"), filepath.Join(o.Dir, "images", name+".ext4")); err != nil {
			return err
		}
	}
	fmt.Fprintln(o.Log, "cache template: empty ext4")
	if err := pack(nil, "empty", "cache-template.ext4", fmt.Sprint(o.CacheMB)); err != nil {
		return fmt.Errorf("cache template: %w", err)
	}
	return WriteAssets(o.Dir, "local", o.Version)
}

// WriteAssets hashes what is in dir and writes vm.json.
func WriteAssets(dir, source, version string) error {
	a := Assets{Schema: AssetsSchema, Source: source, Version: version, BuiltAt: time.Now().UTC(), Protocol: agent.Version, Images: map[string]string{}}
	var err error
	if a.Kernel, err = fileHash(filepath.Join(dir, "kernel", "bzImage")); err != nil {
		return err
	}
	if a.Cache, err = fileHash(filepath.Join(dir, "cache-template.ext4")); err != nil {
		return err
	}
	imgs, _ := filepath.Glob(filepath.Join(dir, "images", "*.ext4"))
	for _, p := range imgs {
		if a.Images[strings.TrimSuffix(filepath.Base(p), ".ext4")], err = fileHash(p); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(a, "", "  ")
	return store.WriteFileAtomic(filepath.Join(dir, "vm.json"), append(b, '\n'))
}

// LoadAssets reads vm.json.
func LoadAssets(dir string) (Assets, error) {
	var a Assets
	b, err := os.ReadFile(filepath.Join(dir, "vm.json"))
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return a, err
	}
	return a, store.CheckSchema(filepath.Join(dir, "vm.json"), a.Schema, AssetsSchema)
}

// inject copies the exported container filesystem, adding the agent at
// /aoc/agent, the image's environment at /aoc/env.json and the executor
// name at /aoc/executor.
func inject(src io.Reader, dst io.Writer, agentBin, envJSON []byte, name string) error {
	tr := tar.NewReader(src)
	tw := tar.NewWriter(dst)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if p := path.Clean("/" + h.Name); p == "/aoc" || strings.HasPrefix(p, "/aoc/") {
			continue
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
	add := func(name string, mode int64, b []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(b)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
			return err
		}
		_, err := tw.Write(b)
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: "aoc/", Mode: 0o755, Typeflag: tar.TypeDir, ModTime: time.Unix(0, 0)}); err != nil {
		return err
	}
	if err := add("aoc/agent", 0o755, agentBin); err != nil {
		return err
	}
	if err := add("aoc/env.json", 0o644, bytes.TrimSpace(envJSON)); err != nil {
		return err
	}
	if err := add("aoc/executor", 0o644, []byte(name+"\n")); err != nil {
		return err
	}
	return tw.Close()
}

type docker struct {
	bin string
	log io.Writer
}

func (d docker) run(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, d.bin, args...)
	cmd.Stdin = stdin
	var errb bytes.Buffer
	cmd.Stderr = io.MultiWriter(&errb, d.log)
	if stdout == nil {
		stdout = d.log
	}
	cmd.Stdout = stdout
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %s: %w: %s", args[0], err, lastLine(errb.String()))
	}
	return nil
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return l[len(l)-1]
}

// treeHash identifies the embedded build context of one directory, so image
// tags change when the Dockerfile or its files do.
func treeHash(root, rel string) string {
	h := sha256.New()
	filepath.WalkDir(filepath.Join(root, rel), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			fmt.Fprintf(h, "%s\x00%d\x00", filepath.Base(p), len(b))
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func mustSub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}
