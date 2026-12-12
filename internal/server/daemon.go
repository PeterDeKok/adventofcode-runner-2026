package server

// The daemon is the one long-running aoc process: it holds the session
// cookie (unlocked once, by an interactive start), owns the gateway, runs
// every scheduled job (unlock watcher, stats repo sync, leaderboard poll,
// benchmarks, self-update), serves the dashboard on loopback and a control
// socket for the CLI. Nothing else holds the cookie or schedules work.
//
// Threat model of the cookie in memory: the same as any process that sends
// a request, for longer. It never leaves the process through the API (the
// API performs actions, it never returns the cookie); the process is not
// dumpable (no core files, no ptrace or /proc/<pid>/mem by other processes
// of the user); the control socket is private to the user and checks the
// peer's uid. A restart hands the cookie to the daemon's own executable
// over an inherited pipe (see handOver).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/paths"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Cookie states, as the daemon sees them.
const (
	CookieUnlocked = "unlocked" // held in memory
	CookieLocked   = "locked"   // stored, but the SSH agent did not open it (yet)
	CookieMissing  = "missing"  // the store holds none: aoc cookie set
	CookieOff      = "off"      // [secrets] store = none
)

// ErrLocked is what requests get while the cookie is locked.
var ErrLocked = errors.New("the daemon's session cookie is locked: approve it in your SSH agent with `aoc daemon unlock` (or the dashboard)")

// keeper holds the cookie for the gateway (a secrets.Secrets).
type keeper struct {
	// unlocking serialises unlocks (each may ask the agent for an approval
	// and wait up to two minutes for it): never two requests at once.
	unlocking sync.Mutex
	mu        sync.Mutex
	value     string
	state     string
	why       string // last unlock failure
	store     string
	at        time.Time

	// trace, if set, is told the unlock steps tests wait on instead of
	// sleeping. Nil outside tests.
	trace func(unlockStep)
}

// unlockStep is a step of Unlock or unlockWhenAgentUp, for keeper.trace.
type unlockStep struct {
	kind unlockStepKind
	// err is why the agent could not be asked (agentNotYet).
	err error
}

type unlockStepKind int

const (
	// unlockAsks: an Unlock has its turn and reads the cookie (from the
	// agent store: asks for an approval).
	unlockAsks unlockStepKind = iota
	// unlockWaits: an Unlock found another in flight and waits for it.
	unlockWaits
	// agentBusy: unlockWhenAgentUp skipped a pass, an unlock in flight.
	agentBusy
	// agentNotYet: unlockWhenAgentUp asked the agent for its keys and
	// goes on waiting: the agent is not up (err), or does not offer the
	// key.
	agentNotYet
)

func (k *keeper) step(s unlockStep) {
	if k.trace != nil {
		k.trace(s)
	}
}

func (k *keeper) Get(name string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if name != secrets.SessionCookie {
		return "", secrets.ErrNotFound
	}
	switch k.state {
	case CookieUnlocked:
		return k.value, nil
	case CookieOff:
		return "", secrets.ErrDisabled
	case CookieLocked:
		return "", ErrLocked
	}
	return "", secrets.ErrNotFound
}

func (k *keeper) Has(name string) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return name == secrets.SessionCookie && (k.state == CookieUnlocked || k.state == CookieLocked), nil
}

func (k *keeper) Set(string, string) error {
	return errors.New("the daemon keeps the cookie; use aoc cookie set")
}
func (k *keeper) Delete(string) error {
	return errors.New("the daemon keeps the cookie; use aoc cookie delete")
}

func (k *keeper) set(state, value, why string) {
	k.mu.Lock()
	k.state, k.value, k.why, k.at = state, value, why, time.Now()
	k.mu.Unlock()
}

// State reports the cookie state and the last failure.
func (k *keeper) snapshot() (state, why, store string, at time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state, k.why, k.store, k.at
}

// Unlock (re)reads the cookie from the configured store: a file read, or
// for the agent store one signature request (the person approves it).
// Unlocks take turns: one that had to wait for another (the button pressed
// while the daemon's own attempt waits for approval) returns its result
// when that unlocked the cookie, instead of asking a second time.
func (s *Server) Unlock() string {
	if !s.keeper.unlocking.TryLock() {
		s.keeper.step(unlockStep{kind: unlockWaits})
		s.keeper.unlocking.Lock()
		if state, _, _, _ := s.keeper.snapshot(); state == CookieUnlocked {
			s.keeper.unlocking.Unlock()
			return state
		}
	}
	defer s.keeper.unlocking.Unlock()
	s.keeper.step(unlockStep{kind: unlockAsks})
	return s.unlock()
}

// unlock does the work of Unlock; the caller holds keeper.unlocking.
func (s *Server) unlock() string {
	a := s.App
	s.keeper.mu.Lock()
	s.keeper.store = a.Config.SecretStore()
	s.keeper.mu.Unlock()
	if a.BaseURL != "" { // the fake server takes the test cookie
		s.keeper.set(CookieUnlocked, "", "")
		return CookieUnlocked
	}
	st := app.OpenSecrets(a.Config, a.Getenv)
	if a.Config.SecretStore() == secrets.KindNone {
		s.keeper.set(CookieOff, "", "")
		return CookieOff
	}
	if has, err := secrets.Has(st, secrets.SessionCookie); err != nil || !has {
		why := ""
		if err != nil {
			why = err.Error()
		}
		s.keeper.set(CookieMissing, "", why)
		return CookieMissing
	}
	v, err := st.Get(secrets.SessionCookie)
	if err != nil {
		s.keeper.set(CookieLocked, "", err.Error())
		a.Log.Warn("session cookie locked", "err", err)
		return CookieLocked
	}
	s.keeper.set(CookieUnlocked, v, "")
	a.Cache().ClearAuth() // a fresh unlock resumes fetching paused on a rejection
	return CookieUnlocked
}

// ---- control socket ---------------------------------------------------------

type trustedKey struct{}

// isTrusted reports whether a request came over the control socket from
// this user.
func isTrusted(r *http.Request) bool { v, _ := r.Context().Value(trustedKey{}).(bool); return v }

// ListenControl opens the control socket (removing a stale one) in a
// directory private to the user.
func ListenControl(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// The directory must be ours alone: another user could otherwise have
	// created it (under /tmp) and catch the socket.
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || !ownedByUs(st) {
		return nil, fmt.Errorf("%s is not a directory owned by you; refusing to put the daemon's socket there", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, fmt.Errorf("a daemon is already running (%s)", path)
	}
	os.Remove(path) // stale
	old := syscall.Umask(0o177)
	ln, err := net.Listen("unix", path)
	syscall.Umask(old)
	return ln, err
}

// controlServer serves the API on the control socket: requests from
// processes of this user skip the session token (the socket is private and
// the peer's uid is checked); anything else is refused.
func (s *Server) controlServer() *http.Server {
	return &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, trustedKey{}, peerIsUs(c))
		},
	}
}

// ---- daemon API -------------------------------------------------------------

// DaemonStatus is GET /api/daemon.
type DaemonStatus struct {
	PID       int        `json:"pid"`
	Version   string     `json:"version"`
	Started   time.Time  `json:"started"`
	Store     string     `json:"store"`
	Cookie    string     `json:"cookie"`
	CookieWhy string     `json:"cookie_why,omitempty"`
	Dashboard string     `json:"dashboard"`
	Jobs      []JobState `json:"jobs"`
	// Bench names the benchmark job in progress ("" none), e.g. "2015 day 1".
	Bench string `json:"bench,omitempty"`
}

func (s *Server) daemonStatus() DaemonStatus {
	st, why, store, _ := s.keeper.snapshot()
	return DaemonStatus{PID: os.Getpid(), Version: version.String(), Started: s.started, Store: store, Cookie: st, CookieWhy: why,
		Dashboard: s.DashboardURL, Jobs: s.sched.states(), Bench: s.runningBench()}
}

func (s *Server) handleDaemon(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.daemonStatus()) }

func (s *Server) handleDaemonUnlock(w http.ResponseWriter, r *http.Request) {
	s.Unlock()
	s.events.publish(`{"kind":"change","day":0}`)
	writeJSON(w, s.daemonStatus())
}

func (s *Server) handleDaemonStop(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"stopping": true})
	if s.stop != nil {
		go func() { time.Sleep(100 * time.Millisecond); s.stop() }()
	}
}

func (s *Server) handleDaemonRestart(w http.ResponseWriter, r *http.Request) {
	if s.ReExec == nil {
		apiError(w, http.StatusConflict, errors.New("this daemon cannot restart in place"))
		return
	}
	writeJSON(w, map[string]bool{"restarting": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		if err := s.ReExec(s.Token); err != nil {
			s.App.Log.Error("restart", "err", err)
		}
	}()
}

// ---- hand-over on restart -----------------------------------------------------

// HandOverEnv names the inherited descriptor carrying the cookie to the
// restarted daemon. Only the number travels in the environment.
const HandOverEnv = "AOC_DAEMON_HANDOVER_FD"

// handOver prepares an exec of the daemon's own executable: the unlocked
// cookie goes into a pipe whose read end the new process inherits. It
// returns the environment addition (nil when there is nothing to hand over)
// and the read end, which the caller must keep open until the exec: once
// it is collected, its finalizer closes the descriptor, which by then may
// be a different file.
func (s *Server) handOver() ([]string, *os.File, error) {
	st, _, _, _ := s.keeper.snapshot()
	if st != CookieUnlocked || s.App.BaseURL != "" {
		return nil, nil, nil
	}
	v, _ := s.keeper.Get(secrets.SessionCookie)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	if _, err := io.WriteString(w, v); err != nil {
		r.Close()
		w.Close()
		return nil, nil, err
	}
	w.Close()
	fd := int(r.Fd())
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0); e != 0 { // keep it across exec
		r.Close()
		return nil, nil, e
	}
	return []string{HandOverEnv + "=" + strconv.Itoa(fd)}, r, nil
}

// takeHandOver reads a cookie handed over by the previous daemon, if any.
func takeHandOver() (string, bool) {
	n, err := strconv.Atoi(os.Getenv(HandOverEnv))
	os.Unsetenv(HandOverEnv)
	if err != nil || n < 3 {
		return "", false
	}
	f := os.NewFile(uintptr(n), "handover")
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil || len(b) == 0 {
		return "", false
	}
	return string(b), true
}

// controlSocket is this data dir's control socket path.
func controlSocket(a *app.App) string { return paths.DaemonSocket(a.DataDir(), a.Getenv) }

func writeLine(w io.Writer, v any) {
	b, _ := json.Marshal(v)
	w.Write(append(b, '\n'))
}

func ownedByUs(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(sys.Uid) == os.Getuid()
}

// unlockWhenAgentUp covers a daemon that starts before the SSH agent can
// open the cookie: at login Bitwarden may not have opened its socket yet,
// and its vault is usually locked, so the agent lists no keys. While the
// cookie is locked it asks the agent for its key list every few seconds
// (nothing to approve), and once the vault's key is listed it unlocks once,
// which asks for one approval. A refused approval is not retried:
// [unlock] / aoc daemon unlock do that, any time, also while this waits
// (the two never ask at the same time).
func (s *Server) unlockWhenAgentUp(ctx context.Context, every, giveUp time.Duration) {
	a := s.App
	if a.Config.SecretStore() != secrets.KindAgent {
		return
	}
	st, ok := app.OpenSecrets(a.Config, a.Getenv).(*secrets.AgentStore)
	if !ok {
		return
	}
	deadline := time.Now().Add(giveUp)
	t := time.NewTicker(every)
	defer t.Stop()
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if state, _, _, _ := s.keeper.snapshot(); state != CookieLocked {
			return // unlocked by hand meanwhile
		}
		if !s.keeper.unlocking.TryLock() {
			s.keeper.step(unlockStep{kind: agentBusy})
			continue // an unlock is in flight ([unlock] pressed): never ask twice
		}
		if state, _, _, _ := s.keeper.snapshot(); state != CookieLocked {
			s.keeper.unlocking.Unlock()
			return
		}
		if offered, err := st.Offered(); err != nil || !offered {
			s.keeper.unlocking.Unlock()
			s.keeper.step(unlockStep{kind: agentNotYet, err: err})
			continue // the agent is not up, or its vault is still locked
		}
		if s.unlock() == CookieUnlocked {
			a.Log.Info("session cookie unlocked once the SSH agent offered the key")
		}
		s.keeper.unlocking.Unlock()
		s.Notify(0)
		return
	}
}
