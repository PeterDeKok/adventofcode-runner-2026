package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
	"github.com/PeterDeKok/adventofcode-runner-2026/web"
)

type daemonOpts struct {
	addr     string
	noFetch  bool
	notifyFD int // detached start: report readiness on this descriptor
}

func daemonFlags(fs *flag.FlagSet, o *daemonOpts) {
	fs.StringVar(&o.addr, "addr", "127.0.0.1:8026", "dashboard address (loopback only)")
	fs.BoolVar(&o.noFetch, "no-fetch", false, "do not fetch puzzle data automatically")
}

func init() {
	version.Dashboard = func() bool {
		_, err := fs.Stat(web.Dist(), "index.html")
		return err == nil
	}
	cli.Register(&cli.Command{
		Name:    "serve",
		Summary: "run the daemon in the foreground: dashboard, automatic fetching, scheduled jobs (aoc daemon start runs it in the background)",
		Usage:   "[-year Y] [-addr 127.0.0.1:8026] [-no-fetch]",
		Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
			var o daemonOpts
			daemonFlags(fs, &o)
			return func(args []string) error { return runDaemon(c, o) }
		},
	})
	cli.Register(&cli.Command{
		Name: "daemon", Summary: "the background process: holds the session cookie, fetches, schedules jobs, serves the dashboard",
		Usage: "start|stop|restart|status|unlock|run|enable|disable",
		Sub: []*cli.Command{
			{
				Name: "start", Summary: "start the daemon in the background (your SSH agent asks to approve, for the agent store)",
				Usage: "[-year Y] [-addr 127.0.0.1:8026] [-no-fetch]",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					var o daemonOpts
					daemonFlags(fs, &o)
					return func(args []string) error { return startDaemon(c, o) }
				},
			},
			{
				Name: "run", Summary: "run the daemon in the foreground (as aoc serve; what the login service runs)",
				Usage: "[-year Y] [-addr 127.0.0.1:8026] [-no-fetch]",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					var o daemonOpts
					daemonFlags(fs, &o)
					fs.IntVar(&o.notifyFD, "notify-fd", 0, "internal: report readiness on this descriptor")
					return func(args []string) error { return runDaemon(c, o) }
				},
			},
			{
				Name: "status", Summary: "whether the daemon runs, its cookie state and its jobs",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					return func(args []string) error {
						var st DaemonStatus
						ok, err := cli.DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &st, 5*time.Second)
						if !ok {
							c.Printf("daemon: not running (aoc daemon start)\n")
							return nil
						}
						if err != nil {
							return err
						}
						printStatus(c, st)
						return nil
					}
				},
			},
			{
				Name: "unlock", Summary: "ask the daemon to read the cookie again (after aoc cookie set, or a refused agent approval)",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					return func(args []string) error {
						var st DaemonStatus
						ok, err := cli.DaemonCall(c.Getenv, "POST", "/api/daemon/unlock", nil, &st, 3*time.Minute)
						if !ok {
							return errors.New("the daemon is not running (aoc daemon start)")
						}
						if err != nil {
							return err
						}
						printStatus(c, st)
						return nil
					}
				},
			},
			{
				Name: "stop", Summary: "stop the daemon (it forgets the cookie)",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					return func(args []string) error {
						ok, err := cli.DaemonCall(c.Getenv, "POST", "/api/daemon/stop", nil, nil, 5*time.Second)
						if !ok {
							c.Printf("daemon: not running\n")
							return nil
						}
						if err == nil {
							c.Printf("daemon: stopping\n")
						}
						return err
					}
				},
			},
			{
				Name: "restart", Summary: "restart the daemon in place with this binary (e.g. after make install); the cookie is handed over",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					return func(args []string) error {
						// The old image keeps answering while it stops its
						// benchmark worker and VMs (up to reExecGrace each), so "it answers" is
						// not "it restarted": wait for a newer start time.
						var before DaemonStatus
						cli.DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &before, 5*time.Second)
						if before.Bench != "" {
							c.Printf("a benchmark is running (%s); it goes back in the queue\n", before.Bench)
						}
						ok, err := cli.DaemonCall(c.Getenv, "POST", "/api/daemon/restart", nil, nil, 5*time.Second)
						if !ok {
							return errors.New("the daemon is not running (aoc daemon start)")
						}
						if err != nil {
							return err
						}
						for deadline := time.Now().Add(2*reExecGrace + 20*time.Second); time.Now().Before(deadline); {
							time.Sleep(200 * time.Millisecond)
							var st DaemonStatus
							if ok, err := cli.DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &st, time.Second); ok && err == nil && st.Started.After(before.Started) {
								printStatus(c, st)
								return nil
							}
						}
						return errors.New("the daemon did not come back; see its log: " + daemonLog(c))
					}
				},
			},
			{
				Name: "enable", Summary: "start the daemon when you log in (systemd user service)",
				Usage: "[-print]",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					show := fs.Bool("print", false, "print the unit instead of installing it")
					return func(args []string) error {
						unit, err := cli.DaemonServiceUnit(c)
						if err != nil {
							return err
						}
						return cli.InstallUserService(c, cli.DaemonService, unit, false, *show)
					}
				},
			},
			{
				Name: "disable", Summary: "no longer start the daemon at login",
				Flags: func(fs *flag.FlagSet, c *cli.Ctx) func([]string) error {
					return func(args []string) error { return cli.InstallUserService(c, cli.DaemonService, "", true, false) }
				},
			},
		},
	})
}

func printStatus(c *cli.Ctx, st DaemonStatus) {
	c.Printf("daemon:    running (pid %d, %s, since %s)\n", st.PID, st.Version, st.Started.Local().Format("2006-01-02 15:04"))
	cookie := st.Cookie
	switch st.Cookie {
	case CookieLocked:
		cookie = "locked: " + st.CookieWhy + " (aoc daemon unlock)"
	case CookieMissing:
		cookie = "none stored (aoc cookie set)"
	case CookieOff:
		cookie = "off by choice: no requests"
	}
	c.Printf("cookie:    %s (store: %s)\n", cookie, st.Store)
	if st.Dashboard != "" {
		c.Printf("dashboard: %s\n", st.Dashboard)
	}
	if st.Bench != "" {
		c.Printf("benchmark: %s (running)\n", st.Bench)
	}
	for _, j := range st.Jobs {
		next := "on demand"
		if !j.NextRun.IsZero() {
			next = "next " + j.NextRun.Local().Format("15:04")
		}
		state := ""
		if j.Running {
			state = " (running)"
		}
		if j.LastErr != "" {
			state += " last error: " + j.LastErr
		}
		c.Printf("job:       %-14s every %-8s %s%s\n", j.Name, orDash(j.Every), next, state)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// startDaemon starts `aoc daemon run` detached and waits until it reports
// whether it holds the cookie (the agent asks the person now, while they
// are here).
// daemonLog is where the daemon's log is: the journal for the systemd user
// service, else daemon.log in the data dir (aoc daemon start).
func daemonLog(c *cli.Ctx) string {
	if cli.ServiceInstalled(c) {
		return "journalctl --user -u " + cli.DaemonService
	}
	return "daemon.log in the data dir"
}

func startDaemon(c *cli.Ctx, o daemonOpts) error {
	var st DaemonStatus
	if ok, err := cli.DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &st, 2*time.Second); ok && err == nil {
		c.Printf("already running\n")
		printStatus(c, st)
		return nil
	}
	a, err := c.App()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logPath := filepath.Join(a.DataDir(), "daemon.log")
	if err := os.MkdirAll(a.DataDir(), 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	args := []string{"daemon", "run", "-addr", o.addr, "-notify-fd", "3"}
	if o.noFetch {
		args = append(args, "-no-fetch")
	}
	if y := c.YearFlag(); y != 0 {
		args = append(args, "-year", strconv.Itoa(y))
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = daemonEnv(c)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.ExtraFiles = []*os.File{w}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	w.Close()
	cmd.Process.Release()
	c.Printf("starting the daemon (log: %s)...\n", logPath)
	if a.Config.SecretStore() == secrets.KindAgent {
		c.Printf("approve the signature request in your SSH agent\n")
	}
	done := make(chan string, 1)
	go func() {
		buf := make([]byte, 512)
		n, _ := r.Read(buf)
		done <- strings.TrimSpace(string(buf[:n]))
	}()
	select {
	case line := <-done:
		if line == "" {
			return fmt.Errorf("the daemon stopped while starting; see %s", logPath)
		}
	case <-time.After(3 * time.Minute):
		return fmt.Errorf("the daemon did not report back; see %s", logPath)
	}
	if ok, err := cli.DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &st, 5*time.Second); ok && err == nil {
		printStatus(c, st)
		if st.Cookie == CookieLocked {
			fmt.Fprintf(c.Stderr, "warning: the cookie is locked (%s); fetching waits until `aoc daemon unlock`\n", st.CookieWhy)
		}
	}
	return nil
}

// daemonEnv is the environment for a detached daemon: the process's own,
// with this command's AOC_* view (tests and scratch data dirs) on top.
func daemonEnv(c *cli.Ctx) []string {
	env := os.Environ()
	for _, k := range []string{"AOC_CONFIG_DIR", "AOC_DATA_DIR", "AOC_CACHE_DIR", "AOC_BASE_URL", "AOC_FAKE_NOW", "AOC_UPDATE_URL", "AOC_PERF_HELPER", "AOC_BENCH_MODE", "HOME", "XDG_RUNTIME_DIR", "SSH_AUTH_SOCK"} {
		if v := c.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// runDaemon is the daemon.
func runDaemon(c *cli.Ctx, o daemonOpts) error {
	host, _, err := net.SplitHostPort(o.addr)
	if err != nil {
		return cli.UsageErr("-addr: %v", err)
	}
	if !LoopbackHost(host) {
		return errors.New("the dashboard only listens on loopback addresses")
	}
	if !testing.Testing() { // tests run the daemon inside the test process
		if err := harden(); err != nil {
			fmt.Fprintf(c.Stderr, "warning: could not harden the process: %v\n", err)
		}
	}
	a, err := c.App()
	if err != nil {
		return err
	}
	year, err := c.Year()
	if err != nil {
		return err
	}
	s := New(a, year, web.Dist())
	// After an in-place restart the dashboard keeps its token.
	if t := os.Getenv("AOC_SERVE_TOKEN"); len(t) == len(s.Token) {
		s.Token = t
	}
	os.Unsetenv("AOC_SERVE_TOKEN")
	if a.UpdateURL != "" {
		s.UpdateExe = c.Getenv("AOC_UPDATE_EXE")
	}
	// The daemon's context ends when it is stopped (a signal, aoc daemon
	// stop) with the shutdown cause, so the runs it interrupts record why.
	shutdown := runs.CancelledBy(runs.ReasonShutdown)
	sig, stopSig := signal.NotifyContext(c, syscall.SIGINT, syscall.SIGTERM)
	defer stopSig()
	ctx, stopCtx := context.WithCancelCause(c)
	stop := func() { stopCtx(shutdown) }
	defer stop()
	context.AfterFunc(sig, stop)
	s.ctx, s.stop = ctx, stop

	// The control socket first: a second daemon for this data dir refuses.
	sock := controlSocket(a)
	cln, err := ListenControl(sock)
	if err != nil {
		return err
	}
	defer os.Remove(sock)

	// The cookie: handed over by the previous daemon, else read now.
	if v, ok := takeHandOver(); ok {
		s.keeper.store = a.Config.SecretStore()
		s.keeper.set(CookieUnlocked, v, "")
	} else {
		if a.Config.SecretStore() == secrets.KindAgent && a.BaseURL == "" && o.notifyFD == 0 {
			c.Printf("unlocking the session cookie: approve the request in your SSH agent\n")
		}
		if s.Unlock() == CookieLocked {
			// At login the agent may not be up yet: try again when it is.
			// Every 30 s for 5 minutes: later than that, something is wrong;
			// [unlock] is there for a quicker or later start.
			go s.unlockWhenAgentUp(ctx, 30*time.Second, 5*time.Minute)
		}
	}
	a.Secrets = &s.keeper // from here on, only the daemon's keeper holds the cookie
	s.ReExec = func(token string) error { return reExec(s, token) }

	s.sched = newScheduler(a.DataDir(), a.Clock)
	s.addJobs(ctx, year)
	// Whatever way the daemon ends, its benchmark job goes back in the
	// queue and benchmark mode goes off; what an ending it did not see
	// left running is put back now.
	defer s.stopBench(errDaemonStop, reExecGrace)
	if len(s.recoverBench()) > 0 {
		s.sched.RunNow(ctx, "bench")
	}
	cli.DaemonKick = func(job string) { s.sched.RunNow(ctx, job) }
	cli.DaemonBenchWait = s.waitBench
	go s.sched.loop(ctx, 30*time.Second)
	go s.vmImages(ctx, c, year)
	go s.prewarm(ctx, c, year)
	go s.pruneOutputs(ctx)
	cli.OutputBusy = s.OutputBusy
	if earlyCodeOn(a.Config.Profile) {
		s.daycode = s.newCreator(year)
		go s.daycode.Run(ctx)
	}
	s.watchEdits(year)
	go cli.AutoUpdate(ctx, c, a, func() bool {
		gw, err := a.Gateway()
		return s.Running() != nil || (err == nil && gw.Busy())
	}, func(update.State) { s.events.publish(`{"kind":"update","day":0}`) })
	s.OnTeamNeedsUpdate = func() {
		go func() {
			u, err := a.Updater()
			if err != nil || !u.Release || u.Policy.Mode == update.ModeOff {
				return
			}
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if _, err := u.Check(cctx, true); err == nil {
				s.events.publish(`{"kind":"update","day":0}`)
			}
		}()
	}
	if !o.noFetch {
		w, err := a.Watcher(year)
		if err != nil {
			a.Log.Warn("auto-fetch disabled", "err", err)
		} else {
			s.AutoFetch = true
			s.watcher = w
			w.OnChange = s.Notify
			go func() {
				if err := w.Run(ctx); err != nil && ctx.Err() == nil {
					a.Log.Error("auto-fetch stopped", "err", err)
				}
			}()
		}
	}

	ln, err := net.Listen("tcp", o.addr)
	if err != nil {
		return err
	}
	s.DashboardURL = "http://" + ln.Addr().String() + "/"
	if err := s.StartFiles(ctx); err != nil {
		a.Log.Error("files origin", "err", err) // run files cannot be shown; everything else works
	}
	hs := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	cs := s.controlServer()
	go cs.Serve(cln)
	shut := make(chan struct{})
	go func() {
		defer close(shut)
		<-ctx.Done()
		// The command in progress and the watch runs first: they record
		// their interrupted runs (cancelled: shutdown) before the
		// connections close.
		s.stopRuns(shutdown)
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
		cs.Shutdown(sctx)
		s.tools.closeAll() // the pprof / trace web UIs (toolui.go)
	}()
	state, why, _, _ := s.keeper.snapshot()
	if o.notifyFD > 0 {
		f := os.NewFile(uintptr(o.notifyFD), "notify")
		fmt.Fprintf(f, "ready %s\n", state)
		f.Close()
	}
	c.Printf("aoc dashboard: %s\n", s.DashboardURL)
	switch state {
	case CookieLocked:
		fmt.Fprintf(c.Stderr, "warning: the session cookie is locked (%s): `aoc daemon unlock` or the dashboard retries\n", why)
	case CookieMissing:
		fmt.Fprintf(c.Stderr, "note: no session cookie stored; nothing is fetched until `aoc cookie set`\n")
	}
	if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-shut // Serve returns at once on Shutdown: let the runs and connections finish
	return nil
}

// reExecGrace is how long the dev VMs get to shut down cleanly before a
// restart kills them (a run in progress holds its VM until it ends).
const reExecGrace = 10 * time.Second

// execSelf replaces the process (tests stand in for it).
var execSelf = syscall.Exec

// reExec restarts the daemon in place with the current executable, handing
// over the cookie and the dashboard's token.
func reExec(s *Server, token string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, HandOverEnv+"=") && !strings.HasPrefix(kv, "AOC_SERVE_TOKEN=") {
			env = append(env, kv)
		}
	}
	env = append(env, "AOC_SERVE_TOKEN="+token)
	extra, keep, err := s.handOver()
	if err != nil {
		return err
	}
	env = append(env, extra...)
	// The readiness descriptor of a detached start was closed long ago.
	var args []string
	for i := 0; i < len(os.Args); i++ {
		if os.Args[i] == "-notify-fd" {
			i++
			continue
		}
		args = append(args, os.Args[i])
	}
	// The benchmark worker first: its job goes back in the queue (the new
	// image starts it again) and benchmark mode goes off.
	s.stopBench(errDaemonRestart, reExecGrace)
	// No VM may outlive this image: the new one does not know them, so
	// each would stay a defunct child once it exits (see vm.StopAll).
	allowVMs := vm.StopAll(s.App.Close, reExecGrace)
	os.Remove(controlSocket(s.App))
	err = execSelf(exe, args, env)
	// Only reached when the exec failed; until then keep held the pipe open.
	allowVMs()
	if keep != nil {
		keep.Close()
	}
	return err
}

// addJobs registers the scheduled jobs this profile asks for.
func (s *Server) addJobs(ctx context.Context, year int) {
	a := s.App
	if a.Config.Profile.Team.Repo != "" {
		if every, _ := a.Config.TeamSync(); every > 0 {
			s.sched.add(Job{Name: "team-sync", Every: func(time.Time) time.Duration { return every },
				Run: func(ctx context.Context) error { s.SyncTeam(ctx); return nil }})
		}
	}
	// The benchmark worker: team jobs and benchmarks of your own code.
	s.sched.add(Job{Name: "bench", Every: func(time.Time) time.Duration { return 5 * time.Minute }, Run: s.workBench})
	if a.Config.Profile.Team.Poll {
		s.sched.add(Job{Name: "leaderboard", Every: func(now time.Time) time.Duration {
			if now.UTC().Month() == time.December {
				return 15 * time.Minute
			}
			return 24 * time.Hour
		}, Run: s.pollLeaderboard})
	}
	if a.Config.Profile.Bench.Schedule && a.Config.Profile.Team.Repo != "" {
		s.sched.add(Job{Name: "bench-commits", Every: func(time.Time) time.Duration { return 30 * time.Minute }, Run: func(ctx context.Context) error {
			st := a.Team()
			if _, err := st.Sync(ctx); err != nil {
				return err
			}
			queued, problems, err := bench.QueueNewCommits(ctx, a.BenchQueue(), st.Dir(), a.DataDir(), a.Config.DefaultYear(a.Clock.Now()), a.Clock.Now(), a.GitEnv)
			for _, p := range problems {
				a.Log.Info("bench: commit poll", "problem", p)
			}
			if len(queued) > 0 {
				s.sched.RunNow(ctx, "bench")
			}
			return err
		}})
		s.sched.add(Job{Name: "bench-full", Every: func(time.Time) time.Duration { return 24 * time.Hour }, Run: func(ctx context.Context) error {
			if _, err := a.BenchQueue().Add(bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerTimer, Year: a.Config.DefaultYear(a.Clock.Now())}); err != nil {
				return err
			}
			s.sched.RunNow(ctx, "bench")
			return nil
		}})
	}
	_ = year
}

// pollLeaderboard is the maintainers' leaderboard poller, run by the daemon.
func (s *Server) pollLeaderboard(ctx context.Context) error {
	a := s.App
	gw, err := a.Gateway()
	if err != nil {
		return err
	}
	fetch := func(ctx context.Context, year int, id string) ([]byte, time.Time, error) {
		r, err := gw.Leaderboard(ctx, year, id)
		return r.BodyBytes, r.FetchedAt, err
	}
	_, err = team.Poll(ctx, a.Team(), fetch, a.Config.DefaultYear(a.Clock.Now()), a.Config.Profile.Leaderboard, true)
	s.events.publish(`{"kind":"team","day":0}`)
	return err
}
