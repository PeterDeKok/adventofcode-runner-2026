// Package gateway is the only component that talks to adventofcode.com.
//
// It caches every response permanently (raw, exactly as fetched), refuses to
// fetch puzzles or inputs before they unlock, throttles every request across
// processes, polls private leaderboards at most every 15 minutes, identifies
// itself with a User-Agent carrying the repo URL and the user's contact
// address, and in test mode refuses the real host entirely.
//
// The session cookie is read here and nowhere else. It is never stored with
// responses, never logged, and only ever sent over HTTPS to adventofcode.com.
// In test mode the real cookie is not even read.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

const (
	// RealBaseURL is adventofcode.com.
	RealBaseURL = "https://adventofcode.com"
	realHost    = "adventofcode.com"
	// RepoURL identifies the tool in the User-Agent.
	RepoURL = "https://github.com/PeterDeKok/adventofcode-runner-2026"
	// LeaderboardInterval is the minimum time between leaderboard polls.
	LeaderboardInterval = 15 * time.Minute
	// DefaultTestCookie is the session cookie used in test mode.
	DefaultTestCookie = "test-session"
	maxBody           = 16 << 20
)

var (
	ErrRealHostRefused = errors.New("gateway: test mode refuses adventofcode.com")
	ErrTargetRefused   = errors.New("gateway: refusing request target")
	ErrLocked          = errors.New("gateway: puzzle has not unlocked yet")
	ErrNoContact       = errors.New("gateway: set `contact` in your profile before contacting adventofcode.com")
	ErrNoCookie        = errors.New("gateway: no session cookie; run `aoc cookie set`")
	ErrTooSoon         = errors.New("gateway: leaderboard polled less than 15 minutes ago")
)

// Options configure a Gateway.
type Options struct {
	BaseURL    string // default RealBaseURL; anything else implies test mode
	TestMode   bool   // forced on under `go test` and for any non-real BaseURL
	TestCookie string // session cookie for test mode (default DefaultTestCookie)
	Contact    string // contact address for the User-Agent; required in real mode
	Secrets    secrets.Secrets
	DataDir    string
	Clock      clock.Clock
	Calendar   calendar.Calendar
	// MinInterval is the minimum time between any two requests, across processes.
	MinInterval time.Duration
	// Transport is the underlying round tripper (default: a clone of http.DefaultTransport).
	Transport http.RoundTripper
}

// Gateway talks to adventofcode.com (or, in test mode, a fake).
type Gateway struct {
	base     *url.URL
	testMode bool
	cookie   func() (string, error)
	ua       string
	Cache
	clock    clock.Clock
	cal      calendar.Calendar
	interval time.Duration
	client   *http.Client
	inflight atomic.Int32
	current  atomic.Value // string: the request being sent
}

// Status is the gateway's rate limiting state, for the dashboard.
type Status struct {
	MinIntervalNS         int64     `json:"min_interval_ns"`         // between any two requests, across processes
	LeaderboardIntervalNS int64     `json:"leaderboard_interval_ns"` // between polls of one leaderboard
	LastRequest           time.Time `json:"last_request,omitzero"`   // by any aoc process
	NextAllowed           time.Time `json:"next_allowed,omitzero"`   // the earliest the next request may go
	Pending               int       `json:"pending"`                 // in this process: waiting for the throttle or in flight
	Current               string    `json:"current,omitempty"`       // the request being sent, e.g. GET /2025/day/3/input
	TestMode              bool      `json:"test_mode"`
}

// Status reads the shared throttle state (no lock: a snapshot).
func (g *Gateway) Status() Status {
	st := Status{MinIntervalNS: int64(g.interval), LeaderboardIntervalNS: int64(LeaderboardInterval),
		Pending: int(g.inflight.Load()), TestMode: g.testMode}
	if v, ok := g.current.Load().(string); ok {
		st.Current = v
	}
	var t throttleState
	if b, err := os.ReadFile(filepath.Join(g.dataDir, "http", "throttle.json")); err == nil && json.Unmarshal(b, &t) == nil && !t.LastRequest.IsZero() {
		st.LastRequest = t.LastRequest
		if next := t.LastRequest.Add(g.interval); next.After(g.clock.Now()) {
			st.NextAllowed = next
		}
	}
	return st
}

// Busy reports whether a request is waiting for the throttle or in flight.
func (g *Gateway) Busy() bool { return g.inflight.Load() > 0 }

// New validates the options and builds a gateway.
func New(o Options) (*Gateway, error) {
	if o.BaseURL == "" {
		o.BaseURL = RealBaseURL
	}
	base, err := url.Parse(strings.TrimRight(o.BaseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("gateway: base URL: %w", err)
	}
	testMode := o.TestMode || testing.Testing() || o.BaseURL != RealBaseURL
	if err := checkTarget(base, testMode); err != nil {
		return nil, err
	}
	if o.DataDir == "" {
		return nil, errors.New("gateway: no data dir")
	}
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	contact := strings.TrimSpace(o.Contact)
	if contact == "" {
		if !testMode {
			return nil, ErrNoContact
		}
		contact = "tests@invalid"
	}
	g := &Gateway{
		base: base, testMode: testMode, Cache: Cache{dataDir: o.DataDir}, clock: o.Clock, cal: o.Calendar,
		interval: o.MinInterval,
		ua:       fmt.Sprintf("%s by %s", RepoURL, contact),
	}
	if testMode {
		c := o.TestCookie
		if c == "" {
			c = DefaultTestCookie
		}
		g.cookie = func() (string, error) { return c, nil }
	} else {
		sec := o.Secrets
		g.cookie = func() (string, error) {
			if sec == nil {
				return "", ErrNoCookie
			}
			c, err := sec.Get(secrets.SessionCookie)
			if errors.Is(err, secrets.ErrNotFound) {
				return "", ErrNoCookie
			}
			if errors.Is(err, secrets.ErrDisabled) {
				return "", fmt.Errorf("%w: %v", ErrNoCookie, err)
			}
			return c, err
		}
	}
	rt := o.Transport
	if rt == nil {
		rt = http.DefaultTransport.(*http.Transport).Clone()
	}
	g.client = &http.Client{
		Transport: guard{rt: rt, testMode: testMode},
		Timeout:   60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return g, nil
}

// TestMode reports whether the gateway refuses the real host.
func (g *Gateway) TestMode() bool { return g.testMode }

// BaseURL returns the server the gateway talks to.
func (g *Gateway) BaseURL() string { return g.base.String() }

// guard checks every request target before it reaches the network, including
// any request a future change might issue outside the gateway's own methods.
type guard struct {
	rt       http.RoundTripper
	testMode bool
}

func (g guard) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := checkTarget(r.URL, g.testMode); err != nil {
		return nil, err
	}
	return g.rt.RoundTrip(r)
}

func isRealHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	return h == realHost || strings.HasSuffix(h, "."+realHost)
}

// checkTarget enforces: test mode talks only to loopback hosts and never to
// adventofcode.com; real mode talks only to https://adventofcode.com.
func checkTarget(u *url.URL, testMode bool) error {
	host := u.Hostname()
	if testMode {
		if isRealHost(host) {
			return ErrRealHostRefused
		}
		if !isLoopback(host) {
			return fmt.Errorf("%w: test mode only talks to loopback hosts, not %q", ErrTargetRefused, host)
		}
		return nil
	}
	if u.Scheme != "https" || strings.ToLower(host) != realHost || u.Port() != "" || u.User != nil {
		return fmt.Errorf("%w: %s", ErrTargetRefused, u.Redacted())
	}
	return nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Meta describes one stored raw response. The request's headers (and so the
// session cookie) are deliberately not part of it.
type Meta struct {
	Schema    int       `json:"schema" doc:"format version"`
	Kind      string    `json:"kind" doc:"puzzle | input | answer | leaderboard-<id>"`
	Year      int       `json:"year" doc:"event year"`
	Day       int       `json:"day,omitempty" doc:"puzzle day (absent for leaderboards)"`
	Method    string    `json:"method" doc:"HTTP method"`
	URL       string    `json:"url" doc:"request URL"`
	Status    int       `json:"status" doc:"HTTP status code (0 when the request failed)"`
	FetchedAt time.Time `json:"fetched_at" doc:"when the response arrived"`
	Body      string    `json:"body" doc:"body file, relative to the data dir"`
	Error     string    `json:"error,omitempty" doc:"transport error, if the request failed"`
	Imported  string    `json:"imported,omitempty" doc:"set when the body came from aoc import (a page saved before), not a request: the source file's name"`
}

// MetaSchema is the current Meta schema version.
const MetaSchema = 1

func init() {
	formats.Register(formats.Format{
		Name:     "http-response",
		Path:     "http/<year>/d<DD>/<timestamp>-<kind>.meta.json (+ body file); http/<year>/leaderboard/...",
		Encoding: "JSON (meta) + raw body",
		Schema:   MetaSchema,
		Doc: `Every response from adventofcode.com, exactly as fetched, kept forever. Derived data
(story, samples, submission outcomes) is parsed from these files and can be re-derived.
Request headers are not stored. Kinds: puzzle (HTML), input (text), answer (HTML response
to a submission), leaderboard (JSON).`,
		Example: Meta{},
	})
	formats.Register(formats.Format{
		Name:     "gateway-throttle",
		Path:     "http/throttle.json",
		Encoding: "JSON",
		Schema:   1,
		Doc:      "Time of the last request to adventofcode.com, shared by every aoc process (held under flock).",
		Example:  throttleState{},
	})
}

// Response is a stored raw response.
type Response struct {
	Meta
	BodyBytes []byte
}

// ---- public operations ---------------------------------------------------

// Puzzle returns the cached puzzle page, fetching it if it was never fetched.
func (g *Gateway) Puzzle(ctx context.Context, year, day int) (Response, error) {
	if r, ok, err := g.Cached("puzzle", year, day); err != nil || ok {
		return r, err
	}
	return g.RefreshPuzzle(ctx, year, day)
}

// RefreshPuzzle fetches the puzzle page again (e.g. after part 1 is accepted,
// when the part 2 story appears).
func (g *Gateway) RefreshPuzzle(ctx context.Context, year, day int) (Response, error) {
	if err := g.unlocked(year, day); err != nil {
		return Response{}, err
	}
	return g.do(ctx, "puzzle", year, day, http.MethodGet, fmt.Sprintf("/%d/day/%d", year, day), nil)
}

// Input returns the user's input, fetching it once; inputs never change.
func (g *Gateway) Input(ctx context.Context, year, day int) ([]byte, Response, error) {
	if r, ok, err := g.Cached("input", year, day); err != nil || ok {
		return r.BodyBytes, r, err
	}
	if err := g.unlocked(year, day); err != nil {
		return nil, Response{}, err
	}
	r, err := g.do(ctx, "input", year, day, http.MethodGet, fmt.Sprintf("/%d/day/%d/input", year, day), nil)
	return r.BodyBytes, r, err
}

// Submit posts an answer. It never decides whether to submit: callers confirm
// with the user and check cooldowns first. The raw response is stored and
// returned; a non-200 status is an error.
func (g *Gateway) Submit(ctx context.Context, year, day, part int, answer string) (Response, error) {
	if err := g.unlocked(year, day); err != nil {
		return Response{}, err
	}
	if part != 1 && part != 2 {
		return Response{}, fmt.Errorf("gateway: part must be 1 or 2, not %d", part)
	}
	answer = strings.TrimSpace(answer)
	if answer == "" || strings.ContainsAny(answer, "\r\n") {
		return Response{}, errors.New("gateway: empty or multi-line answer")
	}
	form := url.Values{"level": {fmt.Sprint(part)}, "answer": {answer}}
	return g.do(ctx, "answer", year, day, http.MethodPost, fmt.Sprintf("/%d/day/%d/answer", year, day), form)
}

// Leaderboard returns a private leaderboard, polling adventofcode.com at most
// once every 15 minutes; within that window it returns the cached copy (or
// ErrTooSoon if the last poll failed).
func (g *Gateway) Leaderboard(ctx context.Context, year int, id string) (Response, error) {
	if !validID(id) {
		return Response{}, fmt.Errorf("gateway: invalid leaderboard id %q", id)
	}
	kind := "leaderboard-" + id
	metas, err := g.list(kind, year, 0)
	if err != nil {
		return Response{}, err
	}
	if n := len(metas); n > 0 && g.clock.Now().Sub(metas[n-1].FetchedAt) < LeaderboardInterval {
		for i := n - 1; i >= 0; i-- {
			if metas[i].Status == http.StatusOK {
				return g.load(metas[i])
			}
		}
		return Response{}, ErrTooSoon
	}
	return g.do(ctx, kind, year, 0, http.MethodGet, fmt.Sprintf("/%d/leaderboard/private/view/%s.json", year, id), nil)
}

func validID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Cached returns the latest successful response of a kind without contacting
// anything.
func (g Cache) Cached(kind string, year, day int) (Response, bool, error) {
	metas, err := g.list(kind, year, day)
	if err != nil {
		return Response{}, false, err
	}
	for i := len(metas) - 1; i >= 0; i-- {
		if metas[i].Status == http.StatusOK {
			r, err := g.load(metas[i])
			return r, err == nil, err
		}
	}
	return Response{}, false, nil
}

// History returns every stored response of a kind, oldest first.
func (g Cache) History(kind string, year, day int) ([]Meta, error) {
	return g.list(kind, year, day)
}

// Load reads a stored response by its meta.
func (g Cache) Load(m Meta) (Response, error) { return g.load(m) }

func (g *Gateway) unlocked(year, day int) error {
	if err := g.cal.Check(year, day); err != nil {
		return fmt.Errorf("gateway: %w", err)
	}
	if !calendar.Unlocked(year, day, g.clock.Now()) {
		return fmt.Errorf("%w: %d day %d unlocks at %s", ErrLocked, year, day, calendar.Unlock(year, day).Format(time.RFC3339))
	}
	return nil
}

// ---- requests ------------------------------------------------------------

func (g *Gateway) do(ctx context.Context, kind string, year, day int, method, path string, form url.Values) (Response, error) {
	cookie, err := g.cookie()
	if err != nil {
		return Response{}, err
	}
	u := *g.base
	u.Path = g.base.Path + path
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("User-Agent", g.ua)
	req.AddCookie(&http.Cookie{Name: "session", Value: cookie})
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	g.inflight.Add(1)
	defer g.inflight.Add(-1)
	release, err := g.throttle(ctx)
	if err != nil {
		return Response{}, err
	}
	g.current.Store(method + " " + path)
	defer g.current.Store("")
	resp, rerr := g.client.Do(req)
	var data []byte
	status := 0
	if rerr == nil {
		status = resp.StatusCode
		g.noteDate(resp.Header, g.clock.Now())
		data, rerr = io.ReadAll(io.LimitReader(resp.Body, maxBody))
		resp.Body.Close()
	}
	release()
	if errors.Is(rerr, ErrRealHostRefused) || errors.Is(rerr, ErrTargetRefused) {
		return Response{}, rerr
	}

	m := Meta{
		Schema: MetaSchema, Kind: kind, Year: year, Day: day, Method: method,
		URL: u.String(), Status: status, FetchedAt: g.clock.Now().UTC(),
	}
	if rerr != nil {
		m.Error = scrub(rerr.Error(), cookie)
	}
	r, serr := g.save(m, data)
	if rerr != nil {
		return r, fmt.Errorf("gateway: %s %s: %s", method, u.String(), m.Error)
	}
	if serr != nil {
		return r, serr
	}
	if err := g.noteAuth(m, cookie, data); err != nil {
		return r, err
	}
	if status != http.StatusOK {
		return r, fmt.Errorf("gateway: %s %s: HTTP %d: %s", method, u.String(), status, snippet(data))
	}
	return r, nil
}

func scrub(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[redacted]")
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

type throttleState struct {
	Schema      int       `json:"schema" doc:"format version"`
	LastRequest time.Time `json:"last_request" doc:"when the last request was sent"`
}

// throttle waits until MinInterval has passed since the last request by any
// process, then records this request. The returned release must be called
// when the request completes; the lock is held until then, so requests from
// concurrent processes are serialised.
func (g *Gateway) throttle(ctx context.Context) (func(), error) {
	path := filepath.Join(g.dataDir, "http", "throttle.json")
	lock, err := store.LockFile(path)
	if err != nil {
		return nil, err
	}
	var st throttleState
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if wait := st.LastRequest.Add(g.interval).Sub(g.clock.Now()); wait > 0 && g.interval > 0 {
		select {
		case <-g.clock.After(wait):
		case <-ctx.Done():
			lock.Unlock()
			return nil, ctx.Err()
		}
	}
	st = throttleState{Schema: 1, LastRequest: g.clock.Now().UTC()}
	b, _ := json.Marshal(st)
	if err := store.WriteFileAtomic(path, b); err != nil {
		lock.Unlock()
		return nil, err
	}
	return func() { lock.Unlock() }, nil
}

// ---- raw response cache --------------------------------------------------

// Cache reads stored responses. It never contacts anything, so it works
// without a profile, cookie or network.
type Cache struct{ dataDir string }

// NewCache returns a read-only view of the stored responses under dataDir.
func NewCache(dataDir string) Cache { return Cache{dataDir: dataDir} }

func (g Cache) dir(kind string, year, day int) string {
	if day == 0 {
		return filepath.Join(g.dataDir, "http", fmt.Sprint(year), "leaderboard")
	}
	return filepath.Join(g.dataDir, "http", fmt.Sprint(year), fmt.Sprintf("d%02d", day))
}

func bodyExt(kind string) string {
	switch {
	case kind == "input":
		return ".txt"
	case strings.HasPrefix(kind, "leaderboard"):
		return ".json"
	default:
		return ".html"
	}
}

func (g Cache) save(m Meta, body []byte) (Response, error) {
	dir := g.dir(m.Kind, m.Year, m.Day)
	stem := m.FetchedAt.Format("20060102T150405.000000000Z") + "-" + m.Kind
	bodyPath := filepath.Join(dir, stem+bodyExt(m.Kind))
	rel, _ := filepath.Rel(g.dataDir, bodyPath)
	m.Body = filepath.ToSlash(rel)
	if err := store.WriteFileAtomic(bodyPath, body); err != nil {
		return Response{}, err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Response{}, err
	}
	if err := store.WriteFileAtomic(filepath.Join(dir, stem+".meta.json"), append(b, '\n')); err != nil {
		return Response{}, err
	}
	return Response{Meta: m, BodyBytes: body}, nil
}

// Import stores a page that was saved before (aoc import) as a cached
// response, exactly as if fetched at `at`, marked with its source file name.
// It contacts nothing.
func (g Cache) Import(kind string, year, day int, at time.Time, from string, body []byte) (Response, error) {
	if kind != "puzzle" {
		return Response{}, fmt.Errorf("gateway: cannot import %s responses", kind)
	}
	m := Meta{
		Schema: MetaSchema, Kind: kind, Year: year, Day: day, Method: http.MethodGet,
		URL: fmt.Sprintf("%s/%d/day/%d", RealBaseURL, year, day), Status: http.StatusOK,
		FetchedAt: at.UTC(), Imported: from,
	}
	return g.save(m, body)
}

func (g Cache) list(kind string, year, day int) ([]Meta, error) {
	dir := g.dir(kind, year, day)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Meta
	suffix := "-" + kind + ".meta.json"
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var m Meta
		if err := json.Unmarshal(b, &m); err != nil || m.Schema < 1 || m.Schema > MetaSchema {
			continue // torn or newer files are skipped
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FetchedAt.Before(out[j].FetchedAt) })
	return out, nil
}

func (g Cache) load(m Meta) (Response, error) {
	b, err := os.ReadFile(filepath.Join(g.dataDir, filepath.FromSlash(m.Body)))
	if err != nil {
		return Response{}, err
	}
	return Response{Meta: m, BodyBytes: b}, nil
}
