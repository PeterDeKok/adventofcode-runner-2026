// Package app wires configuration, stores and the gateway together. The CLI
// and (later) `aoc serve` share it, so both see the same data the same way.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runner"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/unlock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// App is the shared core.
type App struct {
	Config      config.Config
	Clock       clock.Clock
	Calendar    calendar.Calendar
	Secrets     secrets.Secrets
	Inputs      inputs.Store
	Submissions submissions.Log
	Runs        runs.Log
	Log         *slog.Logger

	// Getenv is how this app reads its environment (tests replace it).
	Getenv func(string) string

	// BaseURL, when set (AOC_BASE_URL), points the gateway at a fake server
	// and puts it in test mode.
	BaseURL string
	// UpdateURL, when set (AOC_UPDATE_URL), points the self-updater at
	// another releases URL (a fake one in tests and rehearsals).
	UpdateURL string

	// BenchModePath is the aoc-bench-mode helper (AOC_BENCH_MODE overrides).
	BenchModePath string

	// GitEnv is the environment git runs with for the stats repo (nil: the
	// process environment).
	GitEnv []string

	// AcceptedHook, when set (the daemon), takes over what an accepted
	// answer starts: fetching the part 2 story. The daemon queues it, so it
	// neither holds up the submit nor ends with the request that sent it (a
	// refresh of the page while the gateway spaced the request out used to
	// cancel it, and the part 2 story was never fetched).
	AcceptedHook func(year, day int)

	home   string
	gwOnce sync.Once
	gw     *gateway.Gateway
	gwErr  error

	devOnce sync.Once
	dev     *vm.Dev
}

// Options for Open.
type Options struct {
	Getenv func(string) string
	Clock  clock.Clock
	Log    *slog.Logger
}

// Open loads configuration and prepares the stores. It does not contact
// anything; the gateway is built on first use.
func Open(o Options) (*App, error) {
	if o.Getenv == nil {
		o.Getenv = os.Getenv
	}
	cfg, err := config.Load(o.Getenv)
	if err != nil {
		return nil, err
	}
	cal, _ := cfg.Calendar()
	clk := o.Clock
	if clk == nil {
		clk = clock.Real{}
	}
	if v := o.Getenv("AOC_FAKE_NOW"); v != "" {
		off, _, err := clock.ParseFakeNow(v)
		if err != nil {
			return nil, fmt.Errorf("AOC_FAKE_NOW: %w", err)
		}
		if o.Getenv("AOC_BASE_URL") == "" {
			return nil, fmt.Errorf("AOC_FAKE_NOW only works together with AOC_BASE_URL (a fake server)")
		}
		clk = off
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	a := &App{
		Config:      cfg,
		Clock:       clk,
		Calendar:    cal,
		Secrets:     OpenSecrets(cfg, o.Getenv),
		Inputs:      inputs.Store{Root: cfg.Dirs.Data},
		Submissions: submissions.Log{Root: cfg.Dirs.Data},
		Runs:        runs.Log{Root: cfg.Dirs.Data},
		Log:         log,
		BaseURL:     o.Getenv("AOC_BASE_URL"),
		UpdateURL:   o.Getenv("AOC_UPDATE_URL"),
		home:        o.Getenv("HOME"),
		Getenv:      o.Getenv,
	}
	a.BenchModePath = bench.DefaultModePath
	if p := o.Getenv("AOC_BENCH_MODE"); p != "" {
		a.BenchModePath = p
	}
	if p := o.Getenv("AOC_PERF_HELPER"); p != "" {
		vm.PerfHelper = p
	}
	return a, nil
}

// OpenSecrets builds the configured secrets store. The agent socket comes
// from the profile, else from getenv("SSH_AUTH_SOCK"), never from the
// process environment directly (tests must not reach a real agent).
func OpenSecrets(cfg config.Config, getenv func(string) string) secrets.Secrets {
	switch cfg.SecretStore() {
	case secrets.KindAgent:
		sock := cfg.Profile.Secret.AgentSocket
		if sock == "" && getenv != nil {
			sock = getenv("SSH_AUTH_SOCK")
		}
		return &secrets.AgentStore{Dir: cfg.SecretsDir(), KeyID: cfg.Profile.Secret.AgentKey, Socket: sock}
	case secrets.KindNone:
		return secrets.None{}
	}
	return secrets.FileStore{Dir: cfg.SecretsDir()}
}

// DataDir is the data directory.
func (a *App) DataDir() string { return a.Config.Dirs.Data }

// WriteFormats (re)generates FORMATS.md in the data dir when it changed.
func (a *App) WriteFormats() error {
	path := filepath.Join(a.DataDir(), "FORMATS.md")
	want := formats.Markdown()
	if b, err := os.ReadFile(path); err == nil && string(b) == want {
		return nil
	}
	return store.WriteFileAtomic(path, []byte(want))
}

// Cache reads stored AoC responses without contacting anything.
func (a *App) Cache() gateway.Cache { return gateway.NewCache(a.DataDir()) }

// Gateway returns the gateway, building it on first use.
func (a *App) Gateway() (*gateway.Gateway, error) {
	a.gwOnce.Do(func() {
		interval, err := a.Config.MinInterval(a.BaseURL != "")
		if err != nil {
			a.gwErr = err
			return
		}
		if err := a.WriteFormats(); err != nil {
			a.gwErr = err
			return
		}
		a.gw, a.gwErr = gateway.New(gateway.Options{
			BaseURL:     a.BaseURL,
			Contact:     a.Config.Profile.Contact,
			Secrets:     a.Secrets,
			DataDir:     a.DataDir(),
			Clock:       a.Clock,
			Calendar:    a.Calendar,
			MinInterval: interval,
		})
	})
	return a.gw, a.gwErr
}

// Run modes (profile run_mode, or AOC_RUN_MODE for tests).
const (
	RunDev    = "vm-dev" // the default: a warm VM per repo
	RunNative = "native" // the host's toolchain (opt-in)
)

// RunMode is the executor aoc run and aoc test use by default.
func (a *App) RunMode() string {
	m := a.Getenv("AOC_RUN_MODE")
	if m == "" {
		m = a.Config.Profile.RunMode
	}
	if m == RunNative {
		return RunNative
	}
	return RunDev
}

// DevIdle is how long a dev VM stays up unused.
const DevIdle = 30 * time.Minute

// Dev is this process's dev VM executor (warm VMs live as long as the
// process, or DevIdle unused; Close shuts them down).
func (a *App) Dev() *vm.Dev {
	a.devOnce.Do(func() { a.dev = &vm.Dev{Assets: a.VMAssets(), Idle: DevIdle} })
	return a.dev
}

// DayCode is the year's contract and whether the day has its code there:
// in a managed repo the day's directory, otherwise any contract (its
// commands decide what a day is). Nil: the year has no repo yet.
func (a *App) DayCode(year, day int) (*contract.Contract, bool) {
	c, err := contract.Find(a.Config.RepoFor(year, "", a.home))
	if err != nil {
		return nil, false
	}
	if p := a.Config.Profile; p.Level == "" || p.Level == config.LevelManaged {
		_, err := os.Stat(filepath.Join(c.Dir, filepath.FromSlash(p.DayDir(day))))
		return c, err == nil
	}
	return c, true
}

// ErrNoDevVM: runs are native here (or the dev VM cannot run on this
// machine); there is no dev VM to warm.
var ErrNoDevVM = errors.New("runs are native here")

// WarmDev boots the dev VM a day's main solution would run in: the year's
// repo and the executor its main solution declares. The daemon does it
// before each unlock (and on request, aoc vm warm); the VM then stops after
// DevIdle unused, like any other.
func (a *App) WarmDev(ctx context.Context, year, day int) error {
	if a.RunMode() != RunDev || vm.Platform() != nil {
		return ErrNoDevVM
	}
	c, err := contract.Find(a.Config.RepoFor(year, "", a.home))
	if err != nil {
		return err
	}
	plan, err := c.Resolve(day, 1, contract.Main, vm.GuestInput, "")
	if err != nil && plan.Executor == "" {
		return err
	}
	return a.Dev().Warm(ctx, plan.Executor, c.Dir)
}

// Close shuts down what this app started (dev VMs).
func (a *App) Close() {
	if a.dev != nil {
		a.dev.Close()
	}
}

// Runner builds the runner with the native executor; callers pick another
// (RunExecutor in the CLI).
func (a *App) Runner(timeout time.Duration, progress func(string, ...any)) *runner.Runner {
	return &runner.Runner{
		Inputs: a.Inputs, Runs: a.Runs, Exec: executor.Native{}, Clock: a.Clock,
		DataDir: a.DataDir(), Timeout: timeout, Progress: progress,
		OutputMax: runs.OutputCap(a.Config.Profile.OutputCap), Log: a.Log,
	}
}

// VMExecutor runs phases in VMs with the assets in the cache dir.
func (a *App) VMExecutor(log io.Writer) *vm.Executor {
	return &vm.Executor{Assets: a.VMAssets(), Log: log}
}

// VMAssets is where the VM kernel and images live.
func (a *App) VMAssets() string { return filepath.Join(a.Config.Dirs.Cache, "vm") }

// Submitter builds the submitter; accepted answers re-sync the day so the
// part 2 story is fetched (in the daemon: queued, AcceptedHook).
func (a *App) Submitter() (*submit.Submitter, error) {
	gw, err := a.Gateway()
	if err != nil {
		return nil, err
	}
	return &submit.Submitter{
		Gateway: gw, Submissions: a.Submissions, Inputs: a.Inputs, Clock: a.Clock,
		Runs: a.Runs, CodeHash: a.DayCodeHash, Benchmarks: a.BenchSightings,
		AfterAccept: func(ctx context.Context, year, day, part int) {
			if a.AcceptedHook != nil {
				a.AcceptedHook(year, day)
				return
			}
			w, err := a.Watcher(year)
			if err != nil {
				return
			}
			// Without a daemon: here and now, but not cut short with the
			// command (the answer is in; the story should follow).
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			if _, err := w.Sync(ctx, day); err != nil {
				a.Log.Warn("re-fetching the story after acceptance failed", "day", day, "err", err)
			}
		},
	}, nil
}

// DayCodeHash is the hash of a day's code as it is now in the year's
// configured repo, as the dashboard's day view computes it: "" without a
// contract, or (managed profiles) before the day's directory exists. The
// submit warnings compare the run an answer came from with it.
func (a *App) DayCodeHash(year, day int) string {
	home, _ := os.UserHomeDir()
	c, err := contract.Find(a.Config.RepoFor(year, "", home))
	if err != nil {
		return ""
	}
	if p := a.Config.Profile; p.Level == "" || p.Level == config.LevelManaged {
		if _, err := os.Stat(filepath.Join(c.Dir, filepath.FromSlash(p.DayDir(day)))); err != nil {
			return ""
		}
	}
	return repofiles.ContractDayHash(c, day)
}

// RunCodeHasher gives each day's code hash in the year's configured repo
// as a run of it now would record it (runs.Record.Code; "" without a
// contract): the code whose times count (besttime.Part). The contract is
// found and the repo's files listed once, on the first call, for views
// that need every day's (the year overview, the calendar, the README).
func (a *App) RunCodeHasher(year int) func(day int) string {
	var c *contract.Contract
	var files []string
	loaded := false
	return func(day int) string {
		if !loaded {
			loaded = true
			home, _ := os.UserHomeDir()
			if found, err := contract.Find(a.Config.RepoFor(year, "", home)); err == nil {
				if fs, err := repofiles.List(found.Dir); err == nil {
					c, files = found, fs
				}
			}
		}
		if c == nil {
			return ""
		}
		return repofiles.Hash(c.Dir, repofiles.DayScope(c, day, files))
	}
}

// BenchSightings are the answers your benchmarks of a day printed, for the
// determinism check beside the runs' (bench.Sightings; none when the log
// cannot be read).
func (a *App) BenchSightings(year, day int) []runs.Sighting {
	rs, err := bench.ReadLocal(a.DataDir(), year, day)
	if err != nil {
		return nil
	}
	return bench.Sightings(rs)
}

// Watcher builds the unlock watcher for a year.
func (a *App) Watcher(year int) (*unlock.Watcher, error) {
	gw, err := a.Gateway()
	if err != nil {
		return nil, err
	}
	delay, err := a.Config.FetchDelay()
	if err != nil {
		return nil, err
	}
	return &unlock.Watcher{
		Year: year, Calendar: a.Calendar, Clock: a.Clock, Gateway: gw,
		Inputs: a.Inputs, Submissions: a.Submissions, Log: a.Log, Delay: delay,
		DelayFn: func() time.Duration { return a.Cache().FetchDelay(a.Clock.Now()) },
	}, nil
}

// Team returns the stats repo clone (URL empty when no team is configured).
func (a *App) Team() *team.Repo {
	url := a.Config.Profile.Team.Repo
	if url == "~" || strings.HasPrefix(url, "~/") {
		url = filepath.Join(a.home, strings.TrimPrefix(url, "~"))
	}
	return &team.Repo{
		URL: url, Branch: a.Config.Profile.Team.Branch,
		Root: filepath.Join(a.DataDir(), "team"), Clock: a.Clock, Env: a.GitEnv,
	}
}

// BenchEngine builds the benchmark engine: teammates' code runs only in
// VMs of the fixed benchmark profile.
func (a *App) BenchEngine(log io.Writer) *bench.Engine {
	x := a.VMExecutor(log)
	x.RunCPUs, x.RunMemMB = bench.Profile.CPUs, bench.Profile.MemoryMB
	return &bench.Engine{
		Stats: a.Team(), Inputs: a.Inputs, Machine: bench.VMMachine{Executor: x},
		MachineID: bench.Fingerprint(a.Config.Profile.Bench.Machine), Profile: bench.Profile.String(),
		ReposRoot: filepath.Join(a.Config.Dirs.Cache, "bench", "repos"), GitEnv: a.GitEnv,
		Calendar: a.Calendar, Clock: a.Clock, Log: log,
		Warmups: bench.DefaultWarmups, Reps: bench.DefaultReps,
		Mode: bench.WithMode(a.BenchModePath), LocalRoot: a.DataDir(),
	}
}

// BenchQueue is the job queue.
func (a *App) BenchQueue() bench.Queue { return bench.Queue{Root: filepath.Join(a.DataDir(), "jobs")} }

// Updater returns the self-updater for this binary.
func (a *App) Updater() (*update.Updater, error) {
	pol, err := a.Config.UpdatePolicy()
	if err != nil {
		return nil, err
	}
	return &update.Updater{
		BaseURL: a.UpdateURL, Current: version.Version, Release: version.Release(),
		Keys: update.TrustedKeys(), DataDir: a.DataDir(), Clock: a.Clock, Policy: pol,
	}, nil
}
