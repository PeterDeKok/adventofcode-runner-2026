package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

func init() {
	register(&Command{
		Name: "vm", Summary: "VM executor assets: kernel and executor images",
		Usage: "build|status",
		Sub: []*Command{
			{
				Name: "build", Summary: "build the kernel and executor images locally (needs Docker)",
				Usage: "-agent PATH [-executor go,node] [-dir DIR]",
				Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
					agentPath := fs.String("agent", "", "the aoc-agent binary (make vm builds it into bin/vm/aoc-agent)")
					execs := fs.String("executor", "", "only these executors, comma-separated (default: all)")
					dir := fs.String("dir", "", "assets directory (default: the cache dir's vm/)")
					return func(args []string) error {
						a, err := c.App()
						if err != nil {
							return err
						}
						if *agentPath == "" {
							return usageErr("-agent is required")
						}
						bin, err := os.ReadFile(*agentPath)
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
						if err := vm.Build(c, vm.BuildOptions{Dir: out, Agent: bin, Executors: list, Log: c.Stderr, Version: version.Version}); err != nil {
							return err
						}
						c.Printf("VM assets in %s\n", out)
						return nil
					}
				},
			},
			{
				Name: "fetch", Summary: "download this release's VM kernel and images (signature-checked)",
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
						return vm.Pack(*dir, *out)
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
							for _, n := range vm.Executors() {
								state := "missing"
								if _, ok := as.Images[n]; ok {
									state = "ready"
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

// fetchVM downloads a release's VM assets into the cache dir.
func fetchVM(c *Ctx, a *app.App, tag string) error {
	u, err := updaterFor(c, a)
	if err != nil {
		return err
	}
	if tag == "" {
		if !u.Release {
			return errors.New("this aoc was built from source: build the VM assets with `make vm` (needs Docker), or pass -tag")
		}
		tag = u.Current
	}
	dir := a.VMAssets()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fmt.Fprintf(c.Stderr, "fetching VM assets of %s (kernel and executor images, a few hundred MB)\n", tag)
	if err := vm.Fetch(c, u, tag, dir, c.Stderr); err != nil {
		return err
	}
	c.Printf("VM assets of %s in %s\n", tag, dir)
	return nil
}

// ensureVM makes sure VM assets exist and fit this binary: a release binary
// fetches its own release's assets when they are missing or from another
// version; a source build needs `make vm`.
func ensureVM(c *Ctx, a *app.App) error {
	as, err := vm.LoadAssets(a.VMAssets())
	ok := err == nil && as.Protocol == agent.Version
	if ok && (!version.Release() || as.Source == "local" || as.Version == version.Version) {
		return nil
	}
	if !version.Release() {
		if err == nil {
			return fmt.Errorf("the VM images speak agent protocol %d, this aoc %d: rebuild them with `make vm`", as.Protocol, agent.Version)
		}
		return errors.New("no VM assets: build them with `make vm` (needs Docker)")
	}
	return fetchVM(c, a, "")
}
