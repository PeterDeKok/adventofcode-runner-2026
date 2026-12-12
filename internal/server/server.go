// Package server is `aoc serve`: the dashboard and its JSON API, on loopback
// only, for the user's own browser tab (security invariant 6):
//   - it binds to a loopback address only;
//   - it rejects requests whose Host header is not a loopback name (DNS
//     rebinding) and API requests carrying a foreign Origin;
//   - every API call needs the per-session token, which only the served page
//     knows;
//   - the command bar runs exactly the `aoc` command grammar, never a shell.
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/daycode"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/unlock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// Server serves the dashboard and API.
type Server struct {
	vmImg   vmImageState // the daemon's VM image builder
	outputs outputViews  // recordings dashboards read lately (never pruned meanwhile)

	App   *app.App
	Year  int
	Token string
	// Static is the built dashboard.
	Static fs.FS
	// AutoFetch reports whether the unlock watcher runs in this process.
	AutoFetch bool
	// ReExec restarts the process in place (nil: not offered).
	ReExec func(token string) error
	// UpdateExe overrides the binary the updater replaces (rehearsals).
	UpdateExe string
	// OnTeamNeedsUpdate is called (once) when team.toml asks for a newer aoc.
	OnTeamNeedsUpdate func()

	started time.Time
	// startedApp is the start on the app's clock, for times the app's clock
	// wrote (an update's applied_at): started is wall time, for the status.
	startedApp time.Time

	cmdMu   sync.Mutex  // guards running, watchRuns and the benchmark slot fields
	running *runningCmd // the command in progress; commands run one at a time
	// benchSlot: the benchmark worker holds the slot for a job; slotWaiting
	// counts commands and watch runs waiting for it (they go before the
	// next job); slotCh is closed when the slot changes hands (slot.go).
	benchSlot   bool
	slotWaiting int
	slotCh      chan struct{}
	// watchRuns are the watch runs in progress (watch.go): a command that
	// runs code cancels them first.
	watchRuns map[*watchRun]struct{}
	watches   watchers
	answers   answerStore      // confirmations streamed commands wait on
	files     *filesOrigin     // where runs' AOC_OUT files are served (nil: not started)
	tools     toolUIs          // the pprof / trace web UIs of profile runs (toolui.go)
	watcher   *unlock.Watcher  // the unlock watcher, while auto-fetch runs
	daycode   *daycode.Creator // code before unlock, when the profile asks for it
	edits     editWatchers     // each served year's repo, for a day's first edit (solve times)
	events    broker
	team      teamSyncer
	bench     benchRunner
	// benchEngine builds the worker's engine (nil: App.BenchEngine; tests
	// substitute the machine).
	benchEngine func(log io.Writer) *bench.Engine
	ctx         context.Context // the serve context (nil in tests)

	clientErrs clientErrLimiter // dashboard error reports (clienterror.go)

	fetches fetchQueue  // on-demand fetches of days not stored yet
	origins originCache // repos' origin remotes, for the leaderboard rank
	keeper  keeper      // the session cookie (daemon)
	sched   *scheduler  // scheduled jobs (daemon; nil in tests)
	stop    func()      // ends the daemon
	// DashboardURL is where the dashboard listens ("" until it does).
	DashboardURL string
}

// New returns a server with a fresh session token.
func New(a *app.App, year int, static fs.FS) *Server {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	s := &Server{App: a, Year: year, Token: hex.EncodeToString(b[:]), Static: static,
		started: time.Now(), startedApp: a.Clock.Now()}
	a.AcceptedHook = s.queueSync
	return s
}

// Notify tells connected dashboards that data for a day changed (0: all).
func (s *Server) Notify(day int) { s.events.publish(fmt.Sprintf(`{"kind":"change","day":%d}`, day)) }

// Handler returns the full HTTP handler with the security checks applied.
func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/state", s.handleState)
	api.HandleFunc("GET /api/year", s.handleYear)
	api.HandleFunc("GET /api/day/{day}", s.handleDay)
	api.HandleFunc("GET /api/day/{day}/runs/{id}/output", s.handleRunOutput)
	api.HandleFunc("GET /api/day/{day}/runs/{id}/files", s.handleRunFiles)
	api.HandleFunc("GET /api/day/{day}/runs/{id}/file", s.handleRunFile)
	api.HandleFunc("POST /api/day/{day}/runs/{id}/tool", s.handleRunTool)
	api.HandleFunc("GET /api/day/{day}/preview", s.handlePreview)
	api.HandleFunc("GET /api/day/{day}/commit", s.handleCommitPlan)
	api.HandleFunc("GET /api/commit/all", s.handleCatchUpPlan)
	api.HandleFunc("POST /api/day/{day}/samples", s.handleAddSample)
	api.HandleFunc("GET /api/day/{day}/inputs/{id}", s.handleInput)
	api.HandleFunc("GET /api/day/{day}/inputs/{id}/raw", s.handleInputRaw)
	api.HandleFunc("POST /api/day/{day}/inputs/{id}/names", s.handleInputNames)
	api.HandleFunc("POST /api/day/{day}/inputs/{id}/edit", s.handleEditSample)
	api.HandleFunc("POST /api/day/{day}/fetch", s.handleFetchDay)
	api.HandleFunc("POST /api/day/{day}/code/skip", s.handleSkipCode)
	api.HandleFunc("POST /api/day/{day}/start", s.handleStart)
	api.HandleFunc("GET /api/gateway", s.handleGateway)
	api.HandleFunc("POST /api/command", s.handleCommand)
	api.HandleFunc("POST /api/command/answer", s.handleAnswer)
	api.HandleFunc("POST /api/cancel", s.handleCancel)
	api.HandleFunc("GET /api/complete", s.handleComplete)
	api.HandleFunc("GET /api/events", s.handleEvents)
	api.HandleFunc("GET /api/update", s.handleUpdate)
	api.HandleFunc("POST /api/update/check", s.handleUpdateCheck)
	api.HandleFunc("POST /api/update/apply", s.handleUpdateApply)
	api.HandleFunc("POST /api/restart", s.handleRestart)
	api.HandleFunc("GET /api/daemon", s.handleDaemon)
	api.HandleFunc("GET /api/upcoming", s.handleUpcoming)
	api.HandleFunc("POST /api/daemon/unlock", s.handleDaemonUnlock)
	api.HandleFunc("POST /api/daemon/stop", s.handleDaemonStop)
	api.HandleFunc("POST /api/daemon/restart", s.handleDaemonRestart)
	api.HandleFunc("GET /api/team", s.handleTeam)
	api.HandleFunc("GET /api/bench", s.handleBench)
	api.HandleFunc("POST /api/bench/jobs", s.handleBenchJob)
	api.HandleFunc("GET /api/bench/stale", s.handleBenchStale)
	api.HandleFunc("POST /api/bench/jobs/{id}/cancel", s.handleBenchCancel)
	api.HandleFunc("POST /api/team/sync", s.handleTeamSync)
	api.HandleFunc("POST /api/watch", s.handleWatch)
	api.HandleFunc("POST /api/watch/follow", s.handleWatchFollow)
	api.HandleFunc("GET /api/settings", s.handleSettings)
	api.HandleFunc("PUT /api/settings", s.handleSaveSettings)
	api.HandleFunc("POST /api/client-error", s.handleClientError)

	root := http.NewServeMux()
	root.Handle("/api/", s.requireToken(api))
	root.HandleFunc("/", s.handleStatic)
	return s.checkHost(root)
}

// ---- security --------------------------------------------------------------

// LoopbackHost reports whether a Host header names this machine.
func LoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isTrusted(r) && !LoopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// Run files (images, pages) come from the files origin only.
		files, frames := "", " 'none'"
		if s.files != nil {
			files = fmt.Sprintf(" http://127.0.0.1:%d http://localhost:%d", s.files.port, s.files.port)
			frames = files
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:"+files+"; frame-src"+frames+"; style-src 'self' 'unsafe-inline'; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isTrusted(r) { // the control socket: this user's processes only
			next.ServeHTTP(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			// A same-origin request from our page carries our own origin.
			if host := strings.TrimPrefix(strings.TrimPrefix(o, "http://"), "https://"); host != r.Host {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		tok := r.Header.Get("X-AOC-Token")
		if tok == "" && r.URL.Path == "/api/events" {
			tok = r.URL.Query().Get("token") // EventSource cannot set headers
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.Token)) != 1 {
			http.Error(w, "missing or wrong session token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// ---- static ----------------------------------------------------------------

const tokenPlaceholder = "<!--AOC_SESSION-->"

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p != "" && !strings.HasSuffix(p, "/") {
		if f, err := s.Static.Open(p); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFileFS(w, r, s.Static, p)
				return
			}
		}
	}
	// Single-page app: every other path gets index.html with the session
	// token. Other sites cannot read this response (no CORS), and DNS
	// rebinding is refused by the Host check.
	b, err := fs.ReadFile(s.Static, "index.html")
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "The dashboard is not built into this binary. Run `make web build` (needs Node) or use the CLI.")
		return
	}
	// The version rides along for the crash screen, which must not need the API.
	meta := fmt.Sprintf(`<meta name="aoc-session" content="%s"><meta name="aoc-version" content="%s">`,
		s.Token, html.EscapeString(version.String()))
	b = bytes.Replace(b, []byte(tokenPlaceholder), []byte(meta), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// ---- API helpers -------------------------------------------------------------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func apiError(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (s *Server) year(r *http.Request) int {
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y > 0 {
		return y
	}
	return s.Year
}

// ---- command bar -------------------------------------------------------------

// Commands the dashboard may not run: they block or need a terminal.
var notFromDashboard = map[string]string{
	"serve":        "the daemon is already running",
	"daemon":       "manage the daemon from a terminal",
	"dev":          "developer tools are CLI-only",
	"setup":        "it asks questions and writes the profile; run it in a terminal",
	"import":       "it reads files from your disk; run it in a terminal",
	"samples add":  "it reads a file from your disk; run it in a terminal",
	"samples edit": "it reads a file from your disk; the inputs drawer's [edit] does it here",
	// Two-word keys refuse one subcommand.
}

// refused returns why args may not run from the dashboard.
func refused(args []string) (string, string, bool) {
	if args[0] == "run" && cli.HasWatchFlag(args[1:]) {
		return "run -watch", "the runs section's watch toggle (w) does it here", true
	}
	if len(args) > 1 {
		if why, bad := notFromDashboard[args[0]+" "+args[1]]; bad {
			return args[0] + " " + args[1], why, true
		}
	}
	why, bad := notFromDashboard[args[0]]
	return args[0], why, bad
}

type commandRequest struct {
	Line string   `json:"line"`
	Args []string `json:"args,omitempty"` // instead of Line (the CLI forwarding a command)
	// Stream answers with NDJSON events as the command writes (stream.go).
	// Only a streamed command can ask a confirmation; without a stream, a
	// command that needs one fails.
	Stream bool `json:"stream,omitempty"`
}

type commandResponse struct {
	Code    int      `json:"code"`
	Busy    bool     `json:"busy,omitempty"`      // refused: another command is running
	Cancel  bool     `json:"cancelled,omitempty"` // stopped by /api/cancel
	Stdout  string   `json:"stdout"`
	Stderr  string   `json:"stderr"`
	Args    []string `json:"args"`
	Took    int64    `json:"took_ns"`
	Changed bool     `json:"changed"`
}

type confirmAsk struct {
	Prompt string `json:"prompt"`
	Nonce  string `json:"nonce"`
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	var req commandRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	args := req.Args
	if args == nil {
		var err error
		if args, err = cli.Split(req.Line); err != nil {
			apiError(w, http.StatusBadRequest, err)
			return
		}
	}
	if len(args) == 0 {
		apiError(w, http.StatusBadRequest, errors.New("empty command"))
		return
	}
	// Command words in full (a unique prefix runs its command); a line that
	// does not resolve runs as typed, so the CLI says why.
	if full, err := cli.Resolve(args); err == nil {
		args = full
	}
	if name, why, bad := refused(args); bad {
		apiError(w, http.StatusBadRequest, fmt.Errorf("`%s` is not available here: %s", name, why))
		return
	}
	if req.Stream {
		s.streamCommand(w, r, args)
		return
	}
	resp := s.RunCommand(r.Context(), args)
	writeJSON(w, resp)
}

// runningCmd is the command in progress.
type runningCmd struct {
	Args    []string  `json:"args"`
	Started time.Time `json:"started"`
	// cancel ends the command's context with why (runs.CancelledBy), which
	// a run it interrupts records.
	cancel  context.CancelCauseFunc
	stopped bool
}

// Running returns the command in progress, if any.
func (s *Server) Running() *runningCmd {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	if s.running == nil {
		return nil
	}
	c := *s.running
	return &c
}

// Cancel stops the command in progress (its context is cancelled, which kills
// a running solution's process group). It reports what was cancelled.
func (s *Server) Cancel() ([]string, bool) {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	if s.running == nil {
		return nil, false
	}
	s.running.stopped = true
	s.running.cancel(runs.CancelledBy(runs.ReasonCancelButton))
	return s.running.Args, true
}

// stopRuns cancels whatever runs code with cause (the daemon stopping:
// runs.ReasonShutdown): the command in progress and the watch runs. It
// waits a moment for them to record their interrupted runs.
func (s *Server) stopRuns(cause error) {
	s.cmdMu.Lock()
	if s.running != nil {
		s.running.stopped = true
		s.running.cancel(cause)
	}
	var wr []*watchRun
	for r := range s.watchRuns {
		wr = append(wr, r)
		r.cancel(cause)
	}
	s.cmdMu.Unlock()
	deadline := time.After(2 * time.Second)
	for _, r := range wr {
		select {
		case <-r.done:
		case <-deadline:
			return
		}
	}
	for s.Running() != nil {
		select {
		case <-deadline:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	args, ok := s.Cancel()
	writeJSON(w, map[string]any{"cancelled": ok, "args": args})
}

// RunCommand runs one command line through the CLI with the shared app,
// without a way to ask for confirmation (streamCommand has one). Commands run
// one at a time: while one runs, another is refused at once (Busy) instead of
// queueing behind it. A benchmark job is different: a command that runs code
// waits for the job and goes before the next one (slot.go).
func (s *Server) RunCommand(ctx context.Context, args []string) commandResponse {
	return s.runCommand(ctx, args, cmdIO{})
}

// cmdOut is one stream of a command's output. Nobody following it live: it
// is kept whole for the final response. Followed live (a streamed
// command): it is only passed on, so a run printing hundreds of MiB costs
// no memory here, and the final response holds only what was not
// streamed; its end is kept for the cancelled check.
type cmdOut struct {
	live  io.Writer
	whole bytes.Buffer
	end   []byte
}

// cmdOutEnd is how much of a live stream's end cmdOut keeps.
const cmdOutEnd = 4 << 10

func (o *cmdOut) Write(p []byte) (int, error) {
	if o.live == nil {
		return o.whole.Write(p)
	}
	o.live.Write(p)
	if len(p) >= cmdOutEnd {
		o.end = append(o.end[:0], p[len(p)-cmdOutEnd:]...)
	} else {
		o.end = append(o.end, p...)
		if len(o.end) > 2*cmdOutEnd {
			o.end = append(o.end[:0], o.end[len(o.end)-cmdOutEnd:]...)
		}
	}
	return len(p), nil
}

// String is the whole stream when it was kept ("" when it went live).
func (o *cmdOut) String() string { return o.whole.String() }

// endsWith reports whether s is in the stream's last few KiB (kept or live).
func (o *cmdOut) endsWith(s string) bool {
	if o.live == nil {
		b := o.whole.Bytes()
		return bytes.Contains(b[max(0, len(b)-cmdOutEnd):], []byte(s))
	}
	return bytes.Contains(o.end, []byte(s))
}

// cmdIO is how a running command talks back besides its final response.
type cmdIO struct {
	stdout, stderr io.Writer // live copies of the output (streaming); nil: none
	// ask asks a confirmation while the command waits (streaming); nil: the
	// command cannot ask, and one that needs to fails.
	ask func(ctx context.Context, prompt string) (bool, error)
}

func (s *Server) runCommand(ctx context.Context, args []string, cio cmdIO) commandResponse {
	// The request's context ends when its client goes away; the command's
	// gets that as its cause, unless something said why first (the cancel
	// button, the daemon stopping), so an interrupted run records why.
	req := ctx
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(req))
	defer cancel(nil)
	defer context.AfterFunc(req, func() { cancel(runs.CancelledBy(runs.ReasonClientGone)) })()
	if queuesBench(args) {
		// It queues a benchmark and follows it: the worker takes the slot
		// for the job, so holding it here would wait on itself.
		resp := s.runLocked(ctx, &runningCmd{Args: args, Started: time.Now(), cancel: cancel}, args, cio)
		s.Notify(0)
		return resp
	}
	s.cmdMu.Lock()
	if cur := s.running; cur != nil {
		s.cmdMu.Unlock()
		return commandResponse{Code: 1, Busy: true, Args: args, Stderr: fmt.Sprintf(
			"busy: `%s` has been running for %s; press x (or ctrl-c) to cancel it\n",
			strings.Join(cur.Args, " "), time.Since(cur.Started).Round(time.Second))}
	}
	if s.benchSlot && waitsForBench(args) {
		if err := s.waitBenchJobLocked(ctx, cio); err != nil {
			s.cmdMu.Unlock()
			return commandResponse{Code: 130, Cancel: true, Args: args, Stderr: "cancelled while waiting for the benchmark job\n"}
		}
	}
	cur := &runningCmd{Args: args, Started: time.Now(), cancel: cancel}
	s.running = cur
	s.cmdMu.Unlock()
	if cli.RunsCode(args) {
		s.preemptWatchRuns() // it runs the code anyway; the watcher waits for it
	}
	return s.runClaimed(ctx, cur, args, cio)
}

// claim takes the command slot for something that is not a command (a
// settings save); false when a command runs. release frees it.
func (s *Server) claim(args []string) bool {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	if s.running != nil {
		return false
	}
	s.running = &runningCmd{Args: args, Started: time.Now(), cancel: func(error) {}}
	return true
}

func (s *Server) release() {
	s.cmdMu.Lock()
	s.running = nil
	s.slotChangedLocked()
	s.cmdMu.Unlock()
}

func (s *Server) runClaimed(ctx context.Context, cur *runningCmd, args []string, cio cmdIO) commandResponse {
	s.events.publish(`{"kind":"running","day":0}`)
	resp := s.runLocked(ctx, cur, args, cio)
	s.cmdMu.Lock()
	s.running = nil
	s.slotChangedLocked()
	s.cmdMu.Unlock()
	s.Notify(0) // after the slot is free, so reloading dashboards see it idle
	return resp
}

func (s *Server) runLocked(ctx context.Context, cur *runningCmd, args []string, cio cmdIO) (resp commandResponse) {
	defer func() {
		if p := recover(); p != nil {
			resp = commandResponse{Code: 1, Args: args, Stderr: fmt.Sprintf("internal error: %v\n", p)}
		}
	}()
	out, errb := &cmdOut{live: cio.stdout}, &cmdOut{live: cio.stderr}
	env := cli.Env{
		Stdout: out, Stderr: errb, Getenv: func(string) string { return "" },
		Clock: s.App.Clock, App: s.App,
	}
	if cio.ask != nil {
		env.Confirm = func(prompt string) (bool, error) { return cio.ask(ctx, prompt) }
	}
	start := time.Now()
	code := cli.Run(ctx, env, args)
	resp = commandResponse{Code: code, Stdout: out.String(), Stderr: errb.String(), Args: args, Took: int64(time.Since(start))}
	s.cmdMu.Lock()
	stopped := cur.stopped
	s.cmdMu.Unlock()
	if stopped {
		resp.Cancel, resp.Code = true, 130
		if !strings.Contains(resp.Stderr, "cancelled") && !errb.endsWith("cancelled") {
			resp.Stderr += "cancelled\n"
		}
	}
	resp.Changed = true
	return resp
}

func (s *Server) handleComplete(w http.ResponseWriter, r *http.Request) {
	day, _ := strconv.Atoi(r.URL.Query().Get("day"))
	items := cli.Complete(r.URL.Query().Get("line"), cli.CompleteCtx{Day: day})
	var out []cli.Completion
	for _, c := range items {
		first := strings.Fields(c.Text)
		if len(first) > 0 {
			if _, _, bad := refused(first); bad {
				continue
			}
		}
		out = append(out, c)
	}
	if out == nil {
		out = []cli.Completion{}
	}
	writeJSON(w, map[string]any{"items": out})
}

// ---- events ------------------------------------------------------------------

type broker struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func (b *broker) subscribe() chan string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[chan string]struct{}{}
	}
	ch := make(chan string, 16)
	b.subs[ch] = struct{}{}
	return ch
}

func (b *broker) unsubscribe(ch chan string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.subs, ch)
}

func (b *broker) publish(msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- msg:
		default: // slow client: it refreshes on the next event or tick
		}
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ch := s.events.subscribe()
	defer s.events.unsubscribe(ch)
	fmt.Fprint(w, "retry: 3000\n\n")
	fl.Flush()
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
		case <-tick.C:
			// A message the page sees (a comment would not reach its
			// code): with none for a while, it replaces the stream.
			fmt.Fprint(w, "data: {\"kind\":\"ping\",\"day\":0}\n\n")
		}
		fl.Flush()
	}
}
