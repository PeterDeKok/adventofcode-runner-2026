package runner

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// vmExecutor returns a VM executor over built assets ($AOC_VM_ASSETS, from
// `make vm`), or skips: VM tests need KVM, QEMU and the images.
func vmExecutor(t *testing.T) *vm.Executor {
	t.Helper()
	dir := os.Getenv("AOC_VM_ASSETS")
	if dir == "" {
		t.Skip("set AOC_VM_ASSETS to built VM assets (make vm) to run VM tests")
	}
	for _, c := range vm.HostChecks() {
		if !c.OK {
			t.Skipf("host cannot run VMs: %s %s", c.Name, c.Status)
		}
	}
	// QEMU runs `aoc vm proxy-pipe` for the build VM's proxy: build aoc.
	bin := filepath.Join(t.TempDir(), "aoc")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/aoc").CombinedOutput(); err != nil {
		t.Fatalf("build aoc: %v\n%s", err, out)
	}
	return &vm.Executor{Assets: dir, ProxyPipe: []string{bin, "vm", "proxy-pipe"}}
}

// Milestone 5 "done when" (part): the example repos produce correct verdicts
// in VMs, in both contract forms, with VM metrics.
func TestExampleReposRunInVMs(t *testing.T) {
	ex := vmExecutor(t)
	for name, repo := range examples(t) {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.r.Exec = ex
			if err := f.store.Confirm(f.sample, 1, "", time.Now()); err != nil {
				t.Fatal(err)
			}
			for part := 1; part <= 2; part++ {
				out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: part, RepoDir: repo})
				if err != nil {
					t.Fatal(err)
				}
				if out.Blocked || len(out.Samples) != 1 || out.Samples[0].Verdict != runs.Correct {
					t.Fatalf("part %d samples: %+v", part, out.Samples)
				}
				m := out.Main[0]
				if want := f.puzzle.Answer(f.content, part); m.Answer != want || m.Verdict != runs.Unverified {
					t.Fatalf("part %d: %+v (want %s)", part, m, want)
				}
				if m.Mode != "vm" || m.Metrics.WallNS == nil || m.Metrics.PeakRSS == nil || m.Metrics.UserNS == nil {
					t.Fatalf("part %d: mode/metrics %+v %+v", part, m.Mode, m.Metrics)
				}
				t.Logf("part %d: %s wall %v peak %d instr %v self %v", part, m.Answer, time.Duration(*m.Metrics.WallNS), *m.Metrics.PeakRSS, deref(m.Metrics.Instructions), deref(m.Metrics.SelfNS))
			}
		})
	}
}

func deref(p *int64) any {
	if p == nil {
		return "missing"
	}
	return *p
}

// Security invariants 1 and 2 in a VM: the session cookie is nowhere a
// solution can see (files, environment, other processes), and the run phase
// has no network at all.
func TestCookieAndNetworkStayOutOfVMs(t *testing.T) {
	ex := vmExecutor(t)
	const cookie = "aoc-invariant-cookie-7f3e9a1c" // invented; never a real cookie
	f := newFixture(t)
	f.r.Exec = ex
	// The cookie exists everywhere on the host a careless executor could take
	// it from: the secret store and this process's environment.
	cfg := t.TempDir()
	if err := (secrets.FileStore{Dir: filepath.Join(cfg, "secrets")}).Set(secrets.SessionCookie, cookie); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AOC_SESSION", cookie)
	t.Setenv("AOC_CONFIG_DIR", cfg)

	repo := t.TempDir()
	// The probe assembles the needle at run time so its own source does not
	// contain it.
	probe := `
const fs = require("fs"), net = require("net"), cp = require("child_process");
const needle = ["aoc-invariant-cookie", "7f3e9a1c"].join("-");
const out = [];
const env = Object.entries(process.env).map(([k, v]) => k + "=" + v).join("\n");
if (env.includes(needle)) out.push("LEAK:env");
const root = process.env.PROBE_ROOT || "/";
for (const p of root !== "/" ? [] : fs.readdirSync("/proc").filter((d) => /^\d+$/.test(d))) {
  try { if (fs.readFileSync("/proc/" + p + "/environ", "latin1").includes(needle)) out.push("LEAK:proc/" + p); } catch {}
}
try { cp.execFileSync("grep", ["-rqsF", "--exclude-dir=proc", "--exclude-dir=sys", "--exclude-dir=dev", needle, root]); out.push("LEAK:filesystem"); } catch {}
const ifaces = fs.readdirSync("/sys/class/net").filter((n) => n !== "lo" && n !== "sit0");
if (ifaces.length) out.push("NET:" + ifaces.join(","));
const tryConnect = (host, port) => new Promise((res) => {
  const s = net.connect({ host, port, timeout: 2000 });
  s.on("connect", () => { s.destroy(); res("NET:connected " + host); });
  s.on("error", () => res(null)); s.on("timeout", () => { s.destroy(); res(null); });
});
Promise.all([tryConnect("10.0.2.2", 80), tryConnect("1.1.1.1", 443), tryConnect("10.0.2.100", 3128)]).then((r) => {
  for (const x of r) if (x) out.push(x);
  console.log(out.length ? out.join(" ") : "clean");
});
`
	os.WriteFile(filepath.Join(repo, "probe.js"), []byte(probe), 0o644)
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"node\"\nrun = \"node probe.js {input}\"\n"), 0o644)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: repo, Inputs: []string{f.input.ID[:8]}})
	if err != nil {
		t.Fatal(err)
	}
	m := out.Main[0]
	if m.Answer != "clean" {
		t.Fatalf("VM probe: %q (%s; %s)", m.Answer, m.Verdict, m.Reason)
	}
	// The same probe, run natively on a planted leak (never scanning the
	// host's real filesystem), proves it would notice one.
	plant := t.TempDir()
	os.WriteFile(filepath.Join(plant, "leaked"), []byte(cookie), 0o600)
	nat := executor.Native{Getenv: func(k string) string {
		if k == "PATH" {
			return os.Getenv("PATH")
		}
		return ""
	}}
	res := nat.Run(context.Background(), executor.Spec{Executor: "node", Dir: repo, Command: "PROBE_ROOT=" + plant + " AOC_SESSION=" + cookie + " node probe.js", Timeout: time.Minute})
	if !strings.Contains(string(res.Stdout), "LEAK:env") || !strings.Contains(string(res.Stdout), "LEAK:filesystem") {
		t.Fatalf("the probe cannot detect a leak: %q %v", res.Stdout, res.Err)
	}
}

// The build VM reaches the allowed registry hosts through the proxy and
// nothing else: other hosts are refused and direct connections fail.
func TestBuildVMNetworkIsProxyOnly(t *testing.T) {
	ex := vmExecutor(t)
	echo := startEcho(t)
	ex.Proxy = func(p *vm.Proxy) {
		p.Dial = func(network, addr string) (net.Conn, error) { return net.Dial(network, echo) }
	}
	f := newFixture(t)
	f.r.Exec = ex
	repo := t.TempDir()
	check := `
const net = require("net"), fs = require("fs");
const viaProxy = (target) => new Promise((res) => {
  const s = net.connect({ host: "10.0.2.100", port: 3128, timeout: 5000 });
  let buf = "";
  s.on("connect", () => s.write("CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n\r\n"));
  s.on("data", (d) => {
    buf += d;
    if (buf.startsWith("HTTP/1.1 200") && buf.includes("\r\n\r\n") && !buf.includes("echo")) { s.write("ping\n"); return; }
    if (buf.includes("echo: ping")) { s.destroy(); res("tunnel-ok"); }
    else if (buf.startsWith("HTTP/1.1 403")) { s.destroy(); res("refused"); }
  });
  s.on("error", (e) => res("error " + e.code)); s.on("timeout", () => { s.destroy(); res("timeout"); });
});
const direct = (host, port) => new Promise((res) => {
  const s = net.connect({ host, port, timeout: 2000 });
  s.on("connect", () => { s.destroy(); res("connected"); });
  s.on("error", () => res("blocked")); s.on("timeout", () => { s.destroy(); res("blocked"); });
});
(async () => {
  const r = [await viaProxy("registry.npmjs.org:443"), await viaProxy("evil.example:443"), await direct("10.0.2.2", 22), await direct("1.1.1.1", 443)];
  fs.writeFileSync("net.txt", r.join(" "));
})();
`
	os.WriteFile(filepath.Join(repo, "check.js"), []byte(check), 0o644)
	os.WriteFile(filepath.Join(repo, "aoc.toml"), []byte("schema = 1\nexecutor = \"node\"\nbuild = \"node check.js\"\nrun = \"cat net.txt\"\n"), 0o644)
	out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 1, RepoDir: repo, Inputs: []string{f.input.ID[:8]}})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Main[0].Answer; got != "tunnel-ok refused blocked blocked" {
		t.Fatalf("build VM network: %q (%s)", got, out.Main[0].Reason)
	}
}

func startEcho(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					fmt.Fprintf(c, "echo: %s\n", sc.Text())
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// assetsWithThisAgent is a copy of the VM assets that shares their kernel
// and images but boots the guest agent built from this source: the
// assets' own agent may predate what is being tested (the timing
// harness's report channel). Nothing in the shared assets changes.
func assetsWithThisAgent(t *testing.T, shared string) string {
	t.Helper()
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join(shared, "vm.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "vm.json"), b, 0o644)
	for _, n := range []string{"kernel", "images", "cache-template.ext4"} {
		if err := os.Symlink(filepath.Join(shared, n), filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(t.TempDir(), "aoc-agent")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", bin, "../../cmd/aoc-agent")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build the guest agent: %v\n%s", err, out)
	}
	agent, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.InstallAgent(dir, agent); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The timing harness in VMs (fresh run VMs and the dev VM): built in the
// build VM's copy of the repo, run with the report channel, answer right
// and the solve time far below the process time.
func TestHarnessTimingInVMs(t *testing.T) {
	ex := vmExecutor(t)
	ex.Assets = assetsWithThisAgent(t, ex.Assets)
	dev := &vm.Dev{Assets: ex.Assets, CPUs: 2, MemoryMB: 2048, Caches: t.TempDir(), ProxyPipe: ex.ProxyPipe}
	defer dev.Close()
	for _, x := range []executor.Executor{ex, dev} {
		t.Run(x.Name(), func(t *testing.T) {
			f := newFixture(t)
			f.r.Exec = x
			if err := f.store.Confirm(f.sample, 1, "", time.Now()); err != nil {
				t.Fatal(err)
			}
			repo := harnessRepo(t, "harness", true)
			out, err := f.r.Run(context.Background(), Request{Year: year, Day: day, Part: 2, RepoDir: repo})
			if err != nil {
				t.Fatal(err)
			}
			checkHarnessRun(t, f, out, 2)
			m := out.Main[0]
			t.Logf("%s: solve %v, wall %v", x.Name(), time.Duration(*m.Metrics.SolveNS), time.Duration(*m.Metrics.WallNS))
			// Nothing of the harness was written into the repo.
			if ents, _ := os.ReadDir(filepath.Join(repo, fmt.Sprintf("d%02d", day))); len(ents) != 1 {
				t.Fatalf("the day directory has %d entries", len(ents))
			}
		})
	}
}

// aoc profile in the dev VM: the profile harness, go tool pprof and the
// -m=2 rebuild in the guest, the report on the host; a second profile is
// diffed against the first in the guest (its profiles go in as aux files).
// Nothing is written into the repo.
func TestProfileInDevVM(t *testing.T) {
	ex := vmExecutor(t)
	ex.Assets = assetsWithThisAgent(t, ex.Assets)
	dev := &vm.Dev{Assets: ex.Assets, CPUs: 2, MemoryMB: 2048, Caches: t.TempDir(), ProxyPipe: ex.ProxyPipe}
	defer dev.Close()
	f := newFixture(t)
	f.r.Exec = dev
	repo := heavyRepo(t)
	before := repoFiles(t, repo)
	var first string
	for i := range 2 {
		out, err := f.r.Profile(context.Background(), ProfileRequest{Year: year, Day: day, Part: 2, RepoDir: repo, Samples: 20})
		if err != nil {
			t.Fatal(err)
		}
		checkProfileRun(t, f, out.Run)
		rep := out.Run.Report
		if len(rep.Hot) == 0 || rep.Hot[0].Display != "solve" || !rep.Hot[0].NotInlined || len(rep.Notes) != 0 || out.Run.Record.Mode != "vm-dev" {
			t.Fatalf("report %+v", rep)
		}
		if i == 1 {
			bl, _ := os.ReadFile(filepath.Join(out.Run.Dir, "baseline.txt"))
			if rep.Baseline.Run != first || rep.Diff == nil || !strings.Contains(string(bl), "-diff_base, CPU") {
				t.Fatalf("baseline %+v\n%s", rep.Baseline, bl)
			}
		}
		first = out.Run.Record.ID
		t.Logf("%s: %d calls, %d samples, median %v", out.Run.Record.Mode, rep.Meta.Calls, rep.Samples, time.Duration(rep.Meta.MedianNS))
	}
	if after := repoFiles(t, repo); after != before {
		t.Fatalf("the repo changed:\n%s\n%s", before, after)
	}
}
