package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

func init() {
	register(&Command{
		Name: "vm", Summary: "VM executor assets: kernel and executor images",
		Usage: "build|status|recipes",
		Sub: []*Command{
			{
				Name: "build", Summary: "build the executor images from their recipes (a source build also builds the kernel with Docker)",
				Usage: "[-agent PATH] [-executor go,node] [-dir DIR] [-keep-kernel] [-kernel-only]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					agentPath := fs.String("agent", "", "the guest agent, aoc-agent (default: the one next to aoc, or the one in the assets)")
					execs := fs.String("executor", "", "only these executors, comma-separated (default: all)")
					dir := fs.String("dir", "", "assets directory (default: the cache dir's vm/)")
					keepKernel := fs.Bool("keep-kernel", false, "keep the kernel that is there (no Docker needed)")
					kernelOnly := fs.Bool("kernel-only", false, "build the kernel only, no images (make dist)")
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						out := *dir
						if out == "" {
							out = a.VMAssets()
						}
						var list []string
						if *execs != "" {
							list = strings.Split(*execs, ",")
						}
						if err := buildVM(c, a, buildVMOptions{dir: out, agent: *agentPath, executors: list, keepKernel: *keepKernel, kernelOnly: *kernelOnly, refresh: true}); err != nil {
							return err
						}
						c.Printf("VM assets in %s\n", out)
						return nil
					}
				},
			},
			{
				Name: "recipes", Summary: "the executor recipes in use and where each comes from",
				Usage: "[-refresh]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					refresh := fs.Bool("refresh", false, "check the latest release's executors.toml first (release binaries)")
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						recipes, notes, err := vmRecipes(c, a, *refresh)
						if err != nil {
							return err
						}
						var names []string
						for n := range recipes {
							names = append(names, n)
						}
						sort.Strings(names)
						for _, n := range names {
							r := recipes[n]
							c.Printf("%-8s %-16s recipe %s  min aoc %s\n", n, r.Origin, r.Recipe.Hash()[:12], r.Recipe.MinAoc)
						}
						for _, n := range notes {
							c.Printf("note: %s\n", n)
						}
						return nil
					}
				},
			},
			{
				Name: "fetch", Summary: "download this release's VM kernel (signature-checked)",
				Usage: "[-tag vX.Y.Z]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					tag := fs.String("tag", "", "release to fetch from (default: this binary's version)")
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						return fetchVM(c, a, *tag)
					}
				},
			},
			{
				Name: "pack", Summary: "internal: write VM assets as release files (make dist)", Hidden: true,
				Usage: "-dir ASSETS -out DIR",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					dir := fs.String("dir", "", "assets directory")
					out := fs.String("out", "", "release directory")
					return func(args []string) error {
						if *dir == "" || *out == "" {
							return usageErr("want -dir and -out")
						}
						return vm.Pack(c, vm.PackOptions{Dir: *dir, Out: *out, Log: c.Stderr})
					}
				},
			},
			{
				Name: "kernel-check", Summary: "compare the pinned guest kernel with kernel.org's newest LTS", Hidden: true,
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						pv, _, err := vm.PinnedKernel()
						if err != nil {
							return err
						}
						lv, lsha, err := vm.LatestLTS(c)
						if err != nil {
							return err
						}
						if pv == lv {
							c.Printf("kernel %s is the newest LTS\n", pv)
							return nil
						}
						c.Printf("pinned %s, newest LTS %s: update internal/vm/files/kernel/Dockerfile to\n  ARG KVER=%s\n  ARG KSHA256=%s\nthen make vm && make test-vm\n", pv, lv, lv, lsha)
						return errors.New("the guest kernel is not the newest LTS")
					}
				},
			},
			{
				Name: "proxy-pipe", Summary: "internal: connect stdin/stdout to a build VM's proxy socket (QEMU runs this)", Hidden: true,
				Usage: "SOCKET",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						if len(args) != 1 {
							return usageErr("want SOCKET")
						}
						return vm.Pipe(args[0], os.Stdin, os.Stdout)
					}
				},
			},
			{
				Name: "bench-mode", Summary: "benchmark mode around jobs (turbo off, performance governor): status and install steps",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						printBenchMode(c, a.BenchModePath)
						return nil
					}
				},
			},
			{
				Name: "perf-helper", Summary: "instruction counts on hosts that restrict perf: status and install steps for aoc-perf",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						if _, err := c.App(); err != nil {
							return err
						}
						printPerfHelper(c)
						return nil
					}
				},
			},
			{
				Name: "warm", Daemon: true, Summary: "boot the daemon's dev VM for a day now (it does so 2 minutes before each unlock)",
				Usage: "[-year Y] [DAY]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						// Only the daemon keeps a VM warm: one booted here
						// would stop when this command ends.
						if c.Env.App == nil {
							return errors.New("no daemon to keep it warm: aoc daemon start (it warms the VM 2 minutes before each unlock)")
						}
						year, err := c.Year()
						if err != nil {
							return err
						}
						day := 0
						if len(args) > 0 {
							if day, err = parseDay(args[0]); err != nil {
								return err
							}
						} else if d, _, ok := a.Calendar.NextUnlock(year, a.Clock.Now()); ok {
							day = d
						} else {
							day = a.Calendar.DaysIn(year)
						}
						if err := a.Calendar.Check(year, day); err != nil {
							return err
						}
						if err := a.WarmDev(c, year, day); err != nil {
							return err
						}
						c.Printf("dev VM warm for day %d\n", day)
						return nil
					}
				},
			},
			{
				Name: "status", Summary: "show the VM assets and whether this machine can run VMs",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						dir := a.VMAssets()
						as, err := vm.LoadAssets(dir)
						if err != nil {
							c.Printf("assets:   none in %s (aoc vm build, or a release downloads them on first use)\n", dir)
						} else {
							c.Printf("assets:   %s, %s %s, built %s\n", dir, as.Source, as.Version, as.BuiltAt.Local().Format("2006-01-02 15:04"))
							recipes, _, _ := vmRecipes(c, a, false)
							var names []string
							for n := range recipes {
								names = append(names, n)
							}
							sort.Strings(names)
							for _, n := range names {
								state := "missing"
								if im, ok := as.Images[n]; ok {
									switch {
									case im.Recipe == "" && as.Source == "release":
										state = "ready (release image)"
									case im.Recipe == "":
										state = "ready (built with Docker by an older aoc; aoc vm build rebuilds it)"
									case im.Recipe != recipes[n].Recipe.Hash():
										state = "built from an older recipe: aoc vm build"
									default:
										state = "ready, recipe " + im.Recipe[:12]
									}
								}
								c.Printf("image:    %-6s %s\n", n, state)
							}
						}
						for _, chk := range vm.HostChecks() {
							c.Printf("%-9s %s\n", chk.Name+":", chk.Status)
						}
						g := vm.CheckGate(2)
						verdict := "passes: VM timings are canonical"
						if !g.OK() {
							verdict = "fails: VM runs are labelled non-canonical, benchmark jobs wait"
						}
						c.Printf("\nbenchmark gate %s\n", verdict)
						for _, chk := range g.Checks {
							mark := "ok  "
							if !chk.OK {
								mark = "FAIL"
							}
							c.Printf("  %s %-9s %s\n", mark, chk.Name, chk.Status)
						}
						return nil
					}
				},
			},
		},
	})
}

type buildVMOptions struct {
	dir        string
	agent      string // agent binary path; "" for this aoc
	executors  []string
	keepKernel bool
	kernelOnly bool
	refresh    bool // check the latest release's recipes first (aoc vm build)
}

// buildVM builds the executor images from the resolved recipes. A release
// binary takes its kernel from its release (fetched when missing); a source
// build makes it with Docker unless keepKernel.
func buildVM(c *Ctx, a *app.App, o buildVMOptions) error {
	bin, err := agentBinary(o.agent)
	if err != nil {
		return err
	}
	if version.Release() && !o.kernelOnly {
		o.keepKernel = true
		_, kerr := os.Stat(filepath.Join(o.dir, "kernel", "bzImage"))
		_, aerr := os.Stat(vm.AgentPath(o.dir))
		if kerr != nil || aerr != nil {
			if err := fetchVMTo(c, a, "", o.dir); err != nil {
				return err
			}
		}
	}
	recipes, notes, err := vmRecipes(c, a, o.refresh)
	if err != nil {
		return err
	}
	for _, n := range notes {
		fmt.Fprintln(c.Stderr, "note:", n)
	}
	return vm.Build(c, vm.BuildOptions{Dir: o.dir, Agent: bin, Executors: o.executors, Log: c.Stderr, Version: version.Version,
		NoKernel: o.keepKernel, KernelOnly: o.kernelOnly, Recipes: recipes})
}

// agentBinary reads the guest agent: the given file, else the aoc-agent
// that came with this aoc (localAgent); nil when there is none, so the one
// in the assets stays.
func agentBinary(p string) ([]byte, error) {
	if p == "" {
		p = localAgent()
	}
	if p == "" {
		return nil, nil
	}
	return os.ReadFile(p)
}

// localAgent is the aoc-agent next to this aoc (make install puts it there)
// or in vm/ beside it (a source tree's bin/aoc and bin/vm/aoc-agent); "" if
// neither exists. Release binaries fetch theirs with the kernel instead.
func localAgent() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	for _, p := range []string{filepath.Join(filepath.Dir(exe), "aoc-agent"), filepath.Join(filepath.Dir(exe), "vm", "aoc-agent")} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// syncAgent installs the local aoc-agent (source builds: the one make
// install put next to aoc) into the assets when it differs from the one
// there: a cheap boot disk, no image changes (vm.SyncAgent, which never
// races a build and never touches a running guest's disk). Every path to
// a VM comes through here (prepareVM): commands before they boot one, the
// daemon's image builder at start and every minute, watch runs; so a new
// aoc-agent reaches the VMs without `aoc vm build`. A build holding the
// lock leaves it for the next look.
func syncAgent(dir string) error {
	p := localAgent()
	if p == "" {
		if _, err := os.Stat(vm.AgentPath(dir)); err != nil {
			return errors.New("no guest agent: `make vm` builds bin/vm/aoc-agent, `make install` puts aoc-agent next to aoc")
		}
		return nil
	}
	bin, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	_, err = vm.SyncAgent(dir, bin)
	return err
}

// fetchVM downloads a release's VM kernel into the cache dir.
func fetchVM(c *Ctx, a *app.App, tag string) error {
	return fetchVMTo(c, a, tag, a.VMAssets())
}

func fetchVMTo(c *Ctx, a *app.App, tag, dir string) error {
	if err := vm.Platform(); err != nil {
		return err
	}
	u, err := updaterFor(c, a)
	if err != nil {
		return err
	}
	if tag == "" {
		if !u.Release {
			return errors.New("this aoc was built from source: build the VM assets with `make vm` (Docker for the kernel), or pass -tag")
		}
		tag = u.Current
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fmt.Fprintf(c.Stderr, "fetching the VM kernel of %s\n", tag)
	if err := vm.Fetch(c, u, tag, dir, c.Stderr); err != nil {
		return err
	}
	fmt.Fprintf(c.Stderr, "VM kernel of %s in %s; aoc builds the executor images from their recipes (aoc vm build)\n", tag, dir)
	return nil
}

// ensureVM makes sure the VM assets fit this binary before a VM runs. The
// kernel and agent: a release binary fetches its own release's when they
// are missing or from another release; a source build needs `make vm`
// (Docker) for the kernel and takes the aoc-agent beside it. The images:
// any executor without an up-to-date image (none yet, another recipe,
// another host CA bundle, another image builder) is built here and now from
// its recipe, with its progress on stderr (the first time downloads a few
// hundred MB from upstream and takes a minute or two).
func ensureVM(c *Ctx, a *app.App) error {
	_, err := prepareVM(c, a, true)
	return err
}

// EnsureVM is ensureVM for the daemon's background builder; progress goes
// to c.Stderr.
func EnsureVM(c *Ctx, a *app.App) error { return ensureVM(c, a) }

// VMStale says what ensureVM would do, without doing it (no network, no
// build): executor -> why its image needs building, plus "kernel" when the
// kernel or agent must be fetched first. An error means VMs cannot run
// here or need the user (make vm).
func VMStale(a *app.App) (map[string]string, error) { return prepareVM(nil, a, false) }

// StaleText lists stale images with why, sorted: "go (its recipe changed)".
func StaleText(stale map[string]string) string {
	var names, out []string
	for n := range stale {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, n+" ("+stale[n]+")")
	}
	return strings.Join(out, ", ")
}

// SyncVMAgent refreshes the assets' guest agent from the aoc-agent next to
// aoc (syncAgent) where the assets are this machine's own (source builds
// with VM assets): for the daemon's benchmark worker, which boots VMs
// without a command's ensureVM.
func SyncVMAgent(a *app.App) error {
	if version.Release() || vm.Platform() != nil {
		return nil
	}
	if _, err := vm.LoadAssets(a.VMAssets()); err != nil {
		return nil
	}
	return syncAgent(a.VMAssets())
}

// DaemonBuildVM asks the daemon's image builder to look now (set by the
// daemon; nil elsewhere).
var DaemonBuildVM func()

const staleKernel = "kernel"

func prepareVM(c *Ctx, a *app.App, build bool) (map[string]string, error) {
	if err := vm.Platform(); err != nil {
		return nil, err
	}
	dir := a.VMAssets()
	as, err := vm.LoadAssets(dir)
	_, kerr := os.Stat(filepath.Join(dir, "kernel", "bzImage"))
	stale := map[string]string{}
	switch {
	case version.Release() && (kerr != nil || err != nil || as.Agent == "" || (as.Source == "release" && as.Version != version.Version)):
		if !build {
			stale[staleKernel] = "this release's kernel and agent are not fetched yet"
			break
		}
		if err := fetchVM(c, a, ""); err != nil {
			return nil, err
		}
	case !version.Release() && kerr != nil:
		return nil, errors.New("no VM kernel: build it with `make vm` (Docker for the kernel; aoc then builds the images itself)")
	case !version.Release() && err == nil:
		// Also when only looking (VMStale: the daemon every minute, watch
		// runs): refreshing the agent is local and cheap, and a stale one
		// would quietly cost every harness run its solve time. Looking
		// never fails on it; ensureVM does.
		if err := syncAgent(dir); err != nil && build {
			return nil, err
		}
	}
	recipes, notes, err := vmRecipes(nil, a, false)
	if err != nil {
		return nil, err
	}
	_, ca, err := vmimage.HostCABundle()
	if err != nil {
		return nil, err
	}
	for n, why := range vm.Stale(dir, recipes, vmimage.CAHash(ca)) {
		stale[n] = why
	}
	if len(stale) == 0 || !build {
		return stale, nil
	}
	for _, n := range notes {
		fmt.Fprintln(c.Stderr, "note:", n)
	}
	var names []string
	for n := range stale {
		if n != staleKernel {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	fmt.Fprintf(c.Stderr, "building VM images first: %s; the first build downloads a few hundred MB from upstream\n", StaleText(stale))
	if err := buildVM(c, a, buildVMOptions{dir: dir, executors: names, keepKernel: true}); err != nil {
		return nil, fmt.Errorf("building the VM images: %w", err)
	}
	fmt.Fprintln(c.Stderr, "VM images ready")
	return nil, nil
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// printPerfHelper explains host-side instruction counting and the aoc-perf
// helper. aoc never runs sudo itself: the owner runs the printed commands.
func printPerfHelper(c *Ctx) {
	level := "unknown"
	if b, err := os.ReadFile(vm.ParanoidPath); err == nil {
		level = strings.TrimSpace(string(b))
	}
	c.Printf("kernel.perf_event_paranoid: %s\n", level)
	st := vm.PerfHelperStatus()
	if st == "" {
		c.Printf("aoc-perf:  %s, ready\n", vm.PerfHelper)
	} else {
		c.Printf("aoc-perf:  %s, %s\n", vm.PerfHelper, st)
	}
	c.Printf(`
When a VM has no instruction counters of its own (hybrid Intel CPUs), aoc
counts from the host. With perf_event_paranoid at 2 or lower it does so
itself; above that (Ubuntu's default is 4) it asks aoc-perf, a small helper
that holds only CAP_PERFMON and opens counters on aoc's own QEMU processes.
aoc's self-update never touches it; aoc tells you when it needs a newer one.

To install it, from a release archive (aoc-perf next to aoc) or a source
build (make perf-helper, then bin/aoc-perf):

  sudo install -D -o root -g root -m 0755 %[1]s %[2]s
  sudo setcap cap_perfmon+ep %[2]s

To remove it: sudo rm %[2]s
`, helperSource(), vm.PerfHelper)
}

// helperSource guesses where the aoc-perf to install is.
func helperSource() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "aoc-perf")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "./aoc-perf"
}

// printBenchMode explains the bench-mode helper. aoc never runs sudo to
// install anything: the owner runs the printed commands.
func printBenchMode(c *Ctx, path string) {
	state, problem := bench.ModeStatus(c, path)
	switch {
	case problem != "":
		c.Printf("aoc-bench-mode: %s, %s\n", path, problem)
	default:
		c.Printf("aoc-bench-mode: %s, ready (benchmark mode is %s)\n", path, state)
		if src := scriptSource("aoc-bench-mode"); !sameFile(src, path) {
			c.Printf("note: the installed script differs from %s (this aoc's version): reinstall it with the first command below\n", src)
		}
	}
	g := vm.CheckGate(bench.Profile.CPUs)
	if g.OK() {
		c.Printf("benchmark gate: passes\n")
	} else {
		c.Printf("benchmark gate: fails: %s\n", g.Failures())
	}
	who := "$USER"
	if u, err := user.Current(); err == nil {
		who = u.Username
	}
	c.Printf(`
Benchmark jobs need turbo off and the performance governor (and mains power).
aoc-bench-mode switches exactly that on while jobs run and restores the
previous settings afterwards. It is a small root-owned script with fixed
paths that reads no environment; one sudoers rule (NOSETENV) lets %[3]s run
it with on, off or status and nothing else.

To install it (from a release archive, or this repo's scripts/). The
sudoers rule is checked by visudo before it is installed, straight from the
text: no temporary file.

  rule='%[3]s ALL=(root) NOPASSWD:NOSETENV: %[2]s on, %[2]s off, %[2]s status'
  sudo install -D -o root -g root -m 0755 %[1]s %[2]s \
    && printf '%%s\n' "$rule" | visudo -cf - \
    && printf '%%s\n' "$rule" | sudo install -o root -g root -m 0440 /dev/stdin /etc/sudoers.d/aoc-bench-mode

The installed copy is what runs as root: after aoc ships a new version of
the script, run the first command again (aoc vm bench-mode says when).

To remove it: sudo rm %[2]s /etc/sudoers.d/aoc-bench-mode
`, scriptSource("aoc-bench-mode"), path, who)
}

// scriptSource guesses where a shipped script is: next to aoc (release
// archives) or in the repo's scripts/ (source builds: bin/aoc).
func scriptSource(name string) string {
	if exe, err := os.Executable(); err == nil {
		for _, p := range []string{filepath.Join(filepath.Dir(exe), name), filepath.Join(filepath.Dir(exe), "..", "scripts", name)} {
			if _, err := os.Stat(p); err == nil {
				abs, _ := filepath.Abs(p)
				return abs
			}
		}
	}
	return "./" + name
}

// sameFile reports whether two files have the same content.
func sameFile(a, b string) bool {
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// vmRecipes resolves the executor recipes: built in, replaced by the latest
// release's signed executors.toml for release binaries (refresh checks
// GitHub first; otherwise what was kept; source builds use their own), plus
// the user's local recipes from the config dir under names of their own.
func vmRecipes(c *Ctx, a *app.App, refresh bool) (map[string]vmimage.Resolved, []string, error) {
	var rel *vmimage.ReleaseRecipes
	var notes []string
	if version.Release() {
		var err error
		if refresh && c != nil {
			u, uerr := updaterFor(c, a)
			if uerr != nil {
				return nil, nil, uerr
			}
			var note string
			rel, note, err = vmimage.RefreshRelease(c, u, a.DataDir(), a.Clock.Now())
			if note != "" {
				notes = append(notes, note)
			}
		} else {
			rel, err = vmimage.KeptRelease(a.DataDir())
		}
		if err != nil {
			return nil, nil, err
		}
	}
	local, err := vmimage.LoadLocal(a.Config.Dirs.Config)
	if err != nil {
		return nil, nil, err
	}
	res, more := vmimage.Resolve(vmimage.Builtin(), rel, local, version.Version)
	return res, append(notes, more...), nil
}
