// Package vm runs solution phases in QEMU/KVM virtual machines: a shared,
// pinned kernel; one read-only ext2 image per executor, built by aoc from
// the executor's recipe with the guest agent injected (internal/vmimage); a build VM that reaches package
// registries only through the host's allowlisting proxy; and a run VM with no
// network device at all. Code and input go in through the agent; nothing is
// shared with the host's filesystem.
package vm

import (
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
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

//go:embed files
var files embed.FS

// Manifest is what an executor's VMs may do: the network the build VM may
// reach and the phase environments, from its recipe (internal/vmimage).
type Manifest struct {
	Name      string
	Allow     []string          // host:port the build VM may reach
	BuildEnv  map[string]string // build phase environment
	RunEnv    map[string]string // run phase environment
	Profilers []string          // what aoc profile may use (vmimage.ProfilerPprof)
}

// Manifests returns the executors built into this binary, by name.
func Manifests() (map[string]Manifest, error) {
	out := map[string]Manifest{}
	for name := range vmimage.Builtin() {
		out[name], _ = builtinManifest(name)
	}
	return out, nil
}

func builtinManifest(name string) (Manifest, bool) {
	r, ok := vmimage.Builtin()[name]
	if !ok {
		return Manifest{}, false
	}
	return Manifest{Name: name, Allow: r.Allow, BuildEnv: r.BuildEnv, RunEnv: r.RunEnv, Profilers: r.Profilers}, true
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

// AssetsSchema is the current vm.json schema. 2: images are records (file,
// hash, recipe, key) instead of a hash per executor.
const AssetsSchema = 2

// Assets is vm.json: what is in an assets directory.
type Assets struct {
	Schema   int              `json:"schema" doc:"format version"`
	Source   string           `json:"source" doc:"local (built here) or release (downloaded, signature-checked)"`
	Version  string           `json:"version" doc:"aoc version that built or downloaded them"`
	BuiltAt  time.Time        `json:"built_at" doc:"when"`
	Protocol int              `json:"protocol" doc:"guest agent protocol version"`
	Kernel   string           `json:"kernel" doc:"sha256 of kernel/bzImage"`
	Images   map[string]Image `json:"images" doc:"executor name -> its image (fields below)"`
	Cache    string           `json:"cache" doc:"sha256 of cache-template.ext4 (empty dependency cache)"`
	Agent    string           `json:"agent,omitempty" doc:"sha256 of the guest agent, agent/aoc-agent; VMs boot it from agent/disk.ext2 and it switches to the executor image (absent: images with the agent inside, booted directly)"`
}

// Image is one executor's root filesystem image.
type Image struct {
	File   string          `json:"file" doc:"the image file under images/"`
	SHA256 string          `json:"sha256" doc:"sha256 of the image file"`
	Recipe string          `json:"recipe,omitempty" doc:"hash of the executor recipe it was built from (empty: a release image)"`
	Key    string          `json:"key,omitempty" doc:"hash of everything it was built from: recipe, guest agent, host CA bundle, builder version"`
	Origin string          `json:"origin,omitempty" doc:"where the recipe came from: built-in, release vX.Y.Z or local"`
	CA     string          `json:"ca,omitempty" doc:"sha256 of the host CA bundle it carries"`
	Spec   *vmimage.Recipe `json:"spec,omitempty" doc:"the recipe itself: its VMs' network allowlist and environments come from here"`
}

// Manifest is what an executor's VMs may do, from the recipe its image was
// built from (built-in for images without one).
func (a Assets) Manifest(name string) (Manifest, bool) {
	im, ok := a.Images[name]
	if !ok {
		return Manifest{}, false
	}
	if im.Spec != nil {
		r := im.Spec
		return Manifest{Name: name, Allow: r.Allow, BuildEnv: r.BuildEnv, RunEnv: r.RunEnv, Profilers: r.Profilers}, true
	}
	m, ok := builtinManifest(name)
	return m, ok
}

// UnmarshalJSON also reads schema 1, where an image was its hash alone.
func (im *Image) UnmarshalJSON(b []byte) error {
	var sum string
	if json.Unmarshal(b, &sum) == nil {
		*im = Image{SHA256: sum}
		return nil
	}
	type plain Image
	return json.Unmarshal(b, (*plain)(im))
}

func init() {
	formats.Register(formats.Format{
		Name:     "vm-assets",
		Path:     "~/.cache/aoc/vm/vm.json (with kernel/bzImage, agent/aoc-agent, agent/disk.ext2, images/<executor>-<key>.ext2, cache-template.ext4, caches/<executor>.ext4, downloads/)",
		Encoding: "JSON",
		Schema:   AssetsSchema,
		Doc: `The VM executor's kernel and executor images. aoc vm build makes the images itself from
the executor recipes (see executor-recipes; downloads/ keeps the verified downloads by sha256)
and the kernel with Docker, or takes the kernel from the release (checked against its signed
SHA256SUMS); releases carry no images.
An image is named by its key, so a changed recipe or host CA bundle builds a new one and the
old one is removed. The guest agent is not in the images: VMs boot it from its own small disk
and it switches to the image as its root, so a new agent rebuilds nothing. caches/ holds the build VMs' writable dependency caches (Go
modules, npm); everything here can be deleted and rebuilt or re-downloaded.`,
		Example: Assets{},
	})
}

// BuildOptions configure Build.
type BuildOptions struct {
	Dir       string    // assets directory to write
	Agent     []byte    // the aoc-agent binary (linux/amd64, static)
	Executors []string  // default: all
	Docker    string    // docker binary (default "docker"), for the kernel
	Log       io.Writer // progress
	Version   string
	CacheMB   int    // size of the empty dependency cache image (default 4096)
	Downloads string // download cache (default Dir/downloads)
	NoKernel  bool   // keep the kernel that is there (no Docker)
	// KernelOnly builds the kernel (and cache image) but no executor images
	// (make dist: releases carry no images).
	KernelOnly bool
	// Recipes to build from (vmimage.Resolve); default: the built-in ones.
	Recipes map[string]vmimage.Resolved
}

// Build makes the VM assets: the kernel (with Docker), the executor images
// (built by aoc itself from their recipes: no Docker, no root) and the empty
// cache image. An image whose key has not changed is kept; images no longer
// in vm.json are removed.
func Build(ctx context.Context, o BuildOptions) error {
	if o.Docker == "" {
		o.Docker = "docker"
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.CacheMB == 0 {
		o.CacheMB = 4096
	}
	if o.Downloads == "" {
		o.Downloads = filepath.Join(o.Dir, "downloads")
	}
	recipes := o.Recipes
	if recipes == nil {
		recipes, _ = vmimage.Resolve(vmimage.Builtin(), nil, nil, o.Version)
	}
	var known []string
	for n := range recipes {
		known = append(known, n)
	}
	sort.Strings(known)
	if len(o.Executors) == 0 {
		o.Executors = known
	}
	for _, n := range o.Executors {
		r, ok := recipes[n]
		if !ok {
			return fmt.Errorf("unknown executor %q (have %s)", n, strings.Join(known, ", "))
		}
		if err := r.Recipe.CheckVersion(o.Version); err != nil {
			return err
		}
	}
	caPath, ca, err := vmimage.HostCABundle()
	if err != nil {
		return err
	}
	for _, d := range []string{"kernel", "images"} {
		if err := os.MkdirAll(filepath.Join(o.Dir, d), 0o755); err != nil {
			return err
		}
	}
	// One build at a time per assets directory (the daemon and a command
	// may both start one); the second finds the first's images up to date.
	lock, err := store.LockFile(filepath.Join(o.Dir, ".build.lock"))
	if err != nil {
		return err
	}
	defer lock.Unlock()

	if len(o.Agent) > 0 {
		if err := InstallAgent(o.Dir, o.Agent); err != nil {
			return err
		}
	}
	if _, err := os.Stat(AgentPath(o.Dir)); err != nil {
		return errors.New("no guest agent in the assets (make vm builds bin/vm/aoc-agent; pass -agent)")
	}
	if o.NoKernel {
		if _, err := os.Stat(filepath.Join(o.Dir, "kernel", "bzImage")); err != nil {
			return fmt.Errorf("no kernel to keep: %w", err)
		}
	} else if err := buildKernel(ctx, o); err != nil {
		return err
	}

	if o.KernelOnly {
		if err := ensureCacheTemplate(o.Dir, o.CacheMB); err != nil {
			return err
		}
		return WriteAssets(o.Dir, "local", o.Version, keptImages(o.Dir))
	}
	images := keptImages(o.Dir)
	cache := &vmimage.Cache{Dir: o.Downloads, Log: o.Log}
	fmt.Fprintf(o.Log, "CA bundle: %s\n", caPath)
	for _, name := range o.Executors {
		r := recipes[name].Recipe
		key := vmimage.ImageKey(r.Hash(), vmimage.CAHash(ca))
		if im, ok := images[name]; ok && im.Key == key && im.Spec != nil {
			fmt.Fprintf(o.Log, "image %s: up to date\n", name)
			continue
		}
		fmt.Fprintf(o.Log, "image %s: building from its %s recipe\n", name, recipes[name].Origin)
		file := name + "-" + key[:16] + ".ext2"
		if _, err := vmimage.Build(ctx, vmimage.BuildOptions{Cache: cache, Recipe: r, CA: ca, Out: filepath.Join(o.Dir, "images", file), Log: o.Log}); err != nil {
			return fmt.Errorf("image %s: %w", name, err)
		}
		sum, err := fileHash(filepath.Join(o.Dir, "images", file))
		if err != nil {
			return err
		}
		images[name] = Image{File: file, SHA256: sum, Recipe: r.Hash(), Key: key, Origin: recipes[name].Origin, Spec: &r, CA: vmimage.CAHash(ca)}
	}
	if err := ensureCacheTemplate(o.Dir, o.CacheMB); err != nil {
		return err
	}
	if err := WriteAssets(o.Dir, "local", o.Version, images); err != nil {
		return err
	}
	return pruneImages(o.Dir, images, o.Log)
}

// Stale lists the executors whose image must be (re)built before use, with
// why: no image, built from another recipe, carrying another CA bundle, or
// by another image builder. caHash is vmimage.CAHash of the host bundle.
func Stale(dir string, recipes map[string]vmimage.Resolved, caHash string) map[string]string {
	out := map[string]string{}
	a, err := LoadAssets(dir)
	for name, r := range recipes {
		im, ok := a.Images[name]
		switch {
		case err != nil || !ok:
			out[name] = "no image yet"
		case im.Recipe != r.Recipe.Hash():
			out[name] = "its recipe changed"
		case im.CA != caHash:
			out[name] = "the host CA bundle changed"
		case im.Key != vmimage.ImageKey(im.Recipe, caHash):
			out[name] = "the image builder changed"
		default:
			if _, serr := os.Stat(filepath.Join(dir, "images", im.File)); serr != nil {
				out[name] = "its file is missing"
			}
		}
	}
	return out
}

// AgentPath is the guest agent in an assets directory; AgentDiskPath is
// the small disk the VM boots it from.
func AgentPath(dir string) string     { return filepath.Join(dir, "agent", "aoc-agent") }
func AgentDiskPath(dir string) string { return filepath.Join(dir, "agent", "disk.ext2") }

// InstallAgent puts the guest agent into an assets directory, with its boot
// disk. The images do not change: the agent is not in them.
func InstallAgent(dir string, bin []byte) error {
	if len(bin) < 4 || string(bin[:4]) != "\x7fELF" {
		return errors.New("the guest agent is not an ELF binary (a linux/amd64 aoc-agent)")
	}
	if err := os.MkdirAll(filepath.Dir(AgentPath(dir)), 0o755); err != nil {
		return err
	}
	if err := store.WriteFileAtomic(AgentPath(dir), bin); err != nil {
		return err
	}
	if err := os.Chmod(AgentPath(dir), 0o755); err != nil {
		return err
	}
	return vmimage.WriteAgentDisk(AgentDiskPath(dir), bin)
}

// AgentSync is what SyncAgent did.
type AgentSync int

const (
	AgentCurrent   AgentSync = iota // the assets already have this agent (and its boot disk)
	AgentRefreshed                  // the agent and its boot disk were replaced
	AgentBusy                       // a build holds the assets' build lock: nothing changed, try again later
)

// SyncAgent makes bin the assets' guest agent (agent/aoc-agent and its
// boot disk agent/disk.ext2) when the one there differs, as aoc vm build
// does, and records it in vm.json when there is one.
//
// It takes the assets' build lock without waiting, so it never races a
// build (which installs the agent itself); a held lock is AgentBusy.
// Guests that are running are never affected: both files are replaced by
// rename, and QEMU holds the disk it booted from open, so a running VM
// keeps reading the old one to its end. Only VMs booted afterwards get the
// new agent; the warm dev VM is replaced between runs (Dev notices the new
// disk).
func SyncAgent(dir string, bin []byte) (AgentSync, error) {
	if agentCurrent(dir, bin) {
		return AgentCurrent, nil
	}
	lock, err := store.TryLockFile(filepath.Join(dir, ".build.lock"))
	if err != nil {
		return AgentCurrent, err
	}
	if lock == nil {
		return AgentBusy, nil
	}
	defer lock.Unlock()
	if agentCurrent(dir, bin) { // another aoc synced it meanwhile
		return AgentCurrent, nil
	}
	if err := InstallAgent(dir, bin); err != nil {
		return AgentCurrent, err
	}
	if as, err := LoadAssets(dir); err == nil {
		if err := WriteAssets(dir, as.Source, as.Version, as.Images); err != nil {
			return AgentRefreshed, err
		}
	}
	return AgentRefreshed, nil
}

// agentCurrent: the assets' agent is bin and its boot disk is there.
func agentCurrent(dir string, bin []byte) bool {
	cur, err := os.ReadFile(AgentPath(dir))
	if err != nil || !bytes.Equal(cur, bin) {
		return false
	}
	_, err = os.Stat(AgentDiskPath(dir))
	return err == nil
}

// Building reports whether an image build holds dir's build lock now.
func Building(dir string) bool {
	lock, err := store.TryLockFile(filepath.Join(dir, ".build.lock"))
	if err != nil || lock == nil {
		return err == nil
	}
	lock.Unlock()
	return false
}

// keptImages are the images vm.json in dir names whose files are there.
func keptImages(dir string) map[string]Image {
	images := map[string]Image{}
	if old, err := LoadAssets(dir); err == nil {
		for n, im := range old.Images {
			if _, err := os.Stat(filepath.Join(dir, "images", im.File)); err == nil {
				images[n] = im
			}
		}
	}
	return images
}

// ensureCacheTemplate writes the empty dependency cache image (sparse, ext2)
// of mb MiB (0: 4096) unless one of that size is there.
func ensureCacheTemplate(dir string, mb int) error {
	if mb == 0 {
		mb = 4096
	}
	p := filepath.Join(dir, "cache-template.ext4")
	if fi, err := os.Stat(p); err == nil && fi.Size() == int64(mb)<<20 {
		return nil
	}
	if err := vmimage.WriteEmpty(p, "aoc-cache", int64(mb)<<20); err != nil {
		return fmt.Errorf("cache template: %w", err)
	}
	return nil
}

// buildKernel builds the pinned guest kernel with Docker.
func buildKernel(ctx context.Context, o BuildOptions) error {
	ctxDir, err := os.MkdirTemp("", "aoc-vm-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ctxDir)
	if err := os.CopyFS(ctxDir, mustSub(files, "files")); err != nil {
		return err
	}
	d := docker{bin: o.Docker, log: o.Log}
	fmt.Fprintln(o.Log, "kernel: building with Docker (pinned Linux LTS; the first build takes a few minutes)")
	kout := filepath.Join(ctxDir, "kernel-out")
	if err := d.run(ctx, nil, nil, "build", "-q", "-o", kout, filepath.Join(ctxDir, "kernel")); err != nil {
		return fmt.Errorf("kernel: %w", err)
	}
	return copyFile(filepath.Join(kout, "bzImage"), filepath.Join(o.Dir, "kernel", "bzImage"))
}

// pruneImages removes image files vm.json no longer names. A VM still
// running from one keeps its open file.
func pruneImages(dir string, keep map[string]Image, log io.Writer) error {
	names := map[string]bool{}
	for _, im := range keep {
		names[im.File] = true
	}
	ents, err := os.ReadDir(filepath.Join(dir, "images"))
	if err != nil {
		return err
	}
	for _, e := range ents {
		n := e.Name()
		if names[n] || e.IsDir() || strings.HasPrefix(n, ".") {
			continue
		}
		if !strings.HasSuffix(n, ".ext2") && !strings.HasSuffix(n, ".ext4") {
			continue
		}
		fmt.Fprintf(log, "removing old image %s\n", n)
		if err := os.Remove(filepath.Join(dir, "images", n)); err != nil {
			return err
		}
	}
	return nil
}

// WriteAssets hashes the kernel and cache template in dir and writes
// vm.json with the given images.
func WriteAssets(dir, source, version string, images map[string]Image) error {
	a := Assets{Schema: AssetsSchema, Source: source, Version: version, BuiltAt: time.Now().UTC(), Protocol: agent.Version, Images: images}
	if a.Images == nil {
		a.Images = map[string]Image{}
	}
	var err error
	if a.Kernel, err = fileHash(filepath.Join(dir, "kernel", "bzImage")); err != nil {
		return err
	}
	if a.Cache, err = fileHash(filepath.Join(dir, "cache-template.ext4")); err != nil {
		return err
	}
	if _, serr := os.Stat(AgentDiskPath(dir)); serr == nil {
		if a.Agent, err = fileHash(AgentPath(dir)); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(a, "", "  ")
	return store.WriteFileAtomic(filepath.Join(dir, "vm.json"), append(b, '\n'))
}

// LoadAssets reads vm.json (schema 1 or 2).
func LoadAssets(dir string) (Assets, error) {
	var a Assets
	b, err := os.ReadFile(filepath.Join(dir, "vm.json"))
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return a, err
	}
	for n, im := range a.Images {
		if im.File == "" { // schema 1: images/<executor>.ext4
			im.File = n + ".ext4"
			a.Images[n] = im
		}
	}
	return a, store.CheckSchema(filepath.Join(dir, "vm.json"), a.Schema, AssetsSchema)
}

// ImagePath is the image file of an executor in an assets directory.
func (a Assets) ImagePath(dir, name string) (string, bool) {
	im, ok := a.Images[name]
	if !ok {
		return "", false
	}
	return filepath.Join(dir, "images", im.File), true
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
