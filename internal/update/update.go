// Package update keeps a release binary current: it checks GitHub for a newer
// release at most once a day, verifies the release's signed SHA256SUMS
// against the release keys embedded in this binary, smoke-tests the new
// binary and swaps it in atomically, keeping the previous one for rollback.
// Binaries built from source never replace themselves.
//
// It talks only to GitHub (never adventofcode.com) and sends no personal
// data: the User-Agent is "aoc/<version>".
package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// ReleasesURL is where releases live.
const ReleasesURL = "https://github.com/PeterDeKok/adventofcode-runner-2026/releases"

// Interval is the minimum time between automatic checks.
const Interval = 24 * time.Hour

const (
	maxArchive = 64 << 20
	maxBinary  = 128 << 20
	maxSmall   = 64 << 10
)

var (
	ErrSourceBuild = errors.New("this aoc was built from source; update with `git pull && make install`")
	ErrNoUpdate    = errors.New("already up to date")
)

// StateSchema is the current update.json schema.
const StateSchema = 1

// State is update.json in the data dir, shared by every aoc process.
type State struct {
	Schema      int       `json:"schema" doc:"format version"`
	CheckedAt   time.Time `json:"checked_at,omitzero" doc:"last check for a new release"`
	Current     string    `json:"current,omitempty" doc:"version that made the last check"`
	Latest      string    `json:"latest,omitempty" doc:"latest release found"`
	Major       bool      `json:"major,omitempty" doc:"the latest release is a new major version (installed only after confirmation)"`
	Error       string    `json:"error,omitempty" doc:"last check or install error"`
	AppliedAt   time.Time `json:"applied_at,omitzero" doc:"when an update was last installed"`
	AppliedFrom string    `json:"applied_from,omitempty" doc:"version replaced by the last install"`
	AppliedTo   string    `json:"applied_to,omitempty" doc:"version installed by the last install"`
	Skip        string    `json:"skip,omitempty" doc:"version rolled back from; not installed automatically again"`
	FailedTag   string    `json:"failed_tag,omitempty" doc:"release whose install last failed; retried automatically after a day"`
	FailedAt    time.Time `json:"failed_at,omitzero" doc:"when that install failed"`
	SeenVersion string    `json:"seen_version,omitempty" doc:"last version that ran, to announce a new one once"`
	Langs       []string  `json:"langs,omitempty" doc:"template languages that version had, to announce new ones"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "update-state",
		Path:     "update.json",
		Encoding: "JSON",
		Schema:   StateSchema,
		Doc: `Self-update bookkeeping for release binaries: when GitHub was last checked, what it
offered, and what was installed or rolled back. Shared by every aoc process (held under flock).`,
		Example: State{},
	})
}

// Updater checks for and installs releases.
type Updater struct {
	BaseURL string // releases URL (default ReleasesURL)
	Current string // this binary's version
	Release bool   // this binary came from a release
	Keys    []ed25519.PublicKey
	Exe     string // binary to replace (default: the running executable)
	DataDir string
	Clock   clock.Clock
	Policy  Policy
	Client  *http.Client
	GOOS    string
	GOARCH  string
}

func (u *Updater) defaults() {
	if u.BaseURL == "" {
		u.BaseURL = ReleasesURL
	}
	if u.Clock == nil {
		u.Clock = clock.Real{}
	}
	if u.GOOS == "" {
		u.GOOS, u.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	if u.Client == nil {
		u.Client = &http.Client{Timeout: 2 * time.Minute}
	}
}

func (u *Updater) statePath() string { return filepath.Join(u.DataDir, "update.json") }

// Load reads update.json.
func (u *Updater) Load() (State, error) {
	var st State
	b, err := os.ReadFile(u.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return State{Schema: StateSchema}, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil || st.Schema < 1 || st.Schema > StateSchema {
		return State{Schema: StateSchema}, nil // torn or newer: start over
	}
	return st, nil
}

// modify read-modify-writes update.json under its lock.
func (u *Updater) modify(fn func(*State) error) (State, error) {
	lock, err := store.LockFile(u.statePath())
	if err != nil {
		return State{}, err
	}
	defer lock.Unlock()
	st, err := u.Load()
	if err != nil {
		return st, err
	}
	ferr := fn(&st)
	st.Schema = StateSchema
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := store.WriteFileAtomic(u.statePath(), append(b, '\n')); err != nil {
		return st, err
	}
	return st, ferr
}

// Note records something in update.json (best effort).
func (u *Updater) Note(fn func(*State)) {
	u.modify(func(st *State) error { fn(st); return nil })
}

// Available reports whether st offers a version newer than the current one.
func (u *Updater) Available(st State) bool {
	latest, err1 := ParseSemver(st.Latest)
	cur, err2 := ParseSemver(u.Current)
	return err1 == nil && err2 == nil && cur.Less(latest)
}

// Due reports whether an automatic check is due.
func (u *Updater) Due(st State) bool {
	u.defaults()
	return st.CheckedAt.IsZero() || u.Clock.Now().Sub(st.CheckedAt) >= Interval || st.Current != u.Current
}

// Check asks GitHub for the latest release (at most once per Interval unless
// force) and records the answer.
func (u *Updater) Check(ctx context.Context, force bool) (State, error) {
	u.defaults()
	return u.modify(func(st *State) error {
		if !force && !u.Due(*st) {
			return nil
		}
		st.CheckedAt, st.Current = u.Clock.Now().UTC(), u.Current
		tag, err := u.latestTag(ctx)
		if err != nil {
			st.Error = err.Error()
			return err
		}
		st.Latest, st.Error = tag, ""
		latest, _ := ParseSemver(tag)
		cur, err := ParseSemver(u.Current)
		st.Major = err == nil && latest.Major > cur.Major
		return nil
	})
}

// LatestTag returns the latest release's tag (no state is recorded).
func (u *Updater) LatestTag(ctx context.Context) (string, error) {
	u.defaults()
	return u.latestTag(ctx)
}

// latestTag follows releases/latest one hop: GitHub redirects it to
// releases/tag/<tag>. Pre-releases are never "latest" on GitHub.
func (u *Updater) latestTag(ctx context.Context) (string, error) {
	req, err := u.request(ctx, http.MethodHead, u.BaseURL+"/latest")
	if err != nil {
		return "", err
	}
	c := *u.Client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("checking for updates: %w", err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode/100 != 3 || loc == "" {
		return "", fmt.Errorf("checking for updates: %s/latest answered HTTP %d without a redirect (no release yet?)", u.BaseURL, resp.StatusCode)
	}
	lu, err := url.Parse(loc)
	if err != nil {
		return "", err
	}
	tag := path.Base(lu.Path)
	v, err := ParseSemver(tag)
	if err != nil {
		return "", fmt.Errorf("latest release tag: %w", err)
	}
	if v.Pre != "" {
		return "", fmt.Errorf("latest release %s is a pre-release; ignoring it", tag)
	}
	return tag, nil
}

func (u *Updater) request(ctx context.Context, method, raw string) (*http.Request, error) {
	ru, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if err := allowed(ru); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aoc/"+u.Current)
	return req, nil
}

// allowed: https only; under `go test`, loopback only (tests never reach
// GitHub, just as they never reach adventofcode.com).
func allowed(u *url.URL) error {
	host := u.Hostname()
	loop := host == "localhost"
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		loop = true
	}
	switch {
	case testing.Testing() && !loop:
		return fmt.Errorf("update: tests may only reach loopback hosts, not %q", host)
	case u.Scheme != "https" && !loop:
		return fmt.Errorf("update: refusing non-https URL %s", u.Redacted())
	}
	return nil
}

func (u *Updater) get(ctx context.Context, tag, file string, limit int64) ([]byte, error) {
	req, err := u.request(ctx, http.MethodGet, fmt.Sprintf("%s/download/%s/%s", u.BaseURL, tag, file))
	if err != nil {
		return nil, err
	}
	c := *u.Client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return allowed(r.URL) // GitHub redirects downloads to its object store
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", file, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: HTTP %d", file, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", file, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("downloading %s: larger than %d bytes", file, limit)
	}
	return b, nil
}

// Asset is this platform's archive name.
func (u *Updater) Asset() string {
	u.defaults()
	return fmt.Sprintf("aoc_%s_%s.tar.gz", u.GOOS, u.GOARCH)
}

// Apply installs the given release tag: signature, checksum, smoke test,
// atomic swap. The previous binary is kept as <exe>.prev.
func (u *Updater) Apply(ctx context.Context, tag string) (State, error) {
	u.defaults()
	if !u.Release {
		st, _ := u.Load()
		return st, ErrSourceBuild
	}
	want, err := ParseSemver(tag)
	if err != nil {
		st, _ := u.Load()
		return st, err
	}
	if cur, err := ParseSemver(u.Current); err == nil && !cur.Less(want) {
		st, _ := u.Load()
		return st, ErrNoUpdate
	}
	exe := u.Exe
	if exe == "" {
		if exe, err = os.Executable(); err != nil {
			return State{}, err
		}
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return State{}, err
	}
	err = u.install(ctx, tag, exe)
	return u.modify(func(st *State) error {
		if err != nil {
			st.Error, st.FailedTag, st.FailedAt = err.Error(), tag, u.Clock.Now().UTC()
			return err
		}
		st.Error, st.FailedTag, st.FailedAt = "", "", time.Time{}
		st.AppliedAt, st.AppliedFrom, st.AppliedTo = u.Clock.Now().UTC(), u.Current, tag
		return nil
	})
}

func (u *Updater) install(ctx context.Context, tag, exe string) error {
	asset := u.Asset()
	sums, err := u.get(ctx, tag, "SHA256SUMS", maxSmall)
	if err != nil {
		return err
	}
	sig, err := u.get(ctx, tag, "SHA256SUMS.sig", maxSmall)
	if err != nil {
		return fmt.Errorf("%w (release %s has no signature)", ErrUnsigned, tag)
	}
	if _, err := Verify(u.Keys, sums, sig); err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("release %s has no %s", tag, asset)
	}
	archive, err := u.get(ctx, tag, asset, maxArchive)
	if err != nil {
		return err
	}
	if got := sha256.Sum256(archive); hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("checksum mismatch for %s; not installing", asset)
	}
	bin, err := extract(archive)
	if err != nil {
		return err
	}

	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".aoc-update-*")
	if err != nil {
		return fmt.Errorf("cannot write next to %s: %w", exe, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once renamed
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Smoke test: the new binary runs and is the version we asked for.
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(sctx, tmpName, "version")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "aoc "+tag+" ") {
		return fmt.Errorf("new binary failed its smoke test (%v): %q", err, strings.TrimSpace(string(out)))
	}
	prev := exe + ".prev"
	os.Remove(prev)
	if err := os.Link(exe, prev); err != nil {
		if err := copyFile(exe, prev); err != nil {
			return fmt.Errorf("keeping the previous binary: %w", err)
		}
	}
	return os.Rename(tmpName, exe)
}

// Rollback swaps the previous binary back in and marks the version rolled
// back from as skipped (not installed automatically again).
func (u *Updater) Rollback() (State, error) {
	u.defaults()
	exe := u.Exe
	var err error
	if exe == "" {
		if exe, err = os.Executable(); err != nil {
			return State{}, err
		}
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return State{}, err
	}
	prev := exe + ".prev"
	if _, err := os.Stat(prev); err != nil {
		st, _ := u.Load()
		return st, fmt.Errorf("no previous binary at %s", prev)
	}
	swap := exe + ".rollback"
	os.Remove(swap)
	if err := os.Link(exe, swap); err != nil {
		if err := copyFile(exe, swap); err != nil {
			return State{}, err
		}
	}
	if err := os.Rename(prev, exe); err != nil {
		os.Remove(swap)
		return State{}, err
	}
	if err := os.Rename(swap, prev); err != nil {
		return State{}, err
	}
	return u.modify(func(st *State) error {
		st.Skip = u.Current
		st.AppliedAt, st.AppliedFrom, st.AppliedTo = u.Clock.Now().UTC(), u.Current, "previous binary"
		return nil
	})
}

// Decision says what an automatic pass should do now.
type Decision struct {
	Install bool
	Tag     string
	Reason  string // why not, when not installing
}

// Decide applies the policy to a state: auto mode, a newer non-major
// version not rolled back from, outside every quiet window, nothing busy.
func (u *Updater) Decide(st State, busy bool) Decision {
	u.defaults()
	d := Decision{Tag: st.Latest}
	switch {
	case !u.Release:
		d.Reason = "built from source"
	case u.Policy.Mode != ModeAuto:
		d.Reason = "update mode is " + string(u.Policy.Mode)
	case !u.Available(st):
		d.Reason = "up to date"
	case st.Latest == st.Skip:
		d.Reason = st.Latest + " was rolled back; install it with `aoc update`"
	case st.Major:
		d.Reason = st.Latest + " is a new major version; install it with `aoc update`"
	case st.Latest == st.FailedTag && u.Clock.Now().Sub(st.FailedAt) < Interval:
		d.Reason = "installing " + st.Latest + " failed (" + st.Error + "); retrying after a day, or `aoc update`"
	case busy:
		d.Reason = "a command is running"
	default:
		if w, ok := u.Policy.Quiet(u.Clock.Now()); ok {
			d.Reason = "quiet window " + w.String()
		} else {
			d.Install = true
		}
	}
	return d
}

// Auto runs one automatic pass: check if due (not in "off" mode), then
// install if the policy allows. It returns the state and whether it
// installed something.
func (u *Updater) Auto(ctx context.Context, busy func() bool) (State, bool, error) {
	u.defaults()
	st, err := u.Load()
	if err != nil {
		return st, false, err
	}
	if u.Policy.Mode == ModeOff || !u.Release {
		return st, false, nil
	}
	if u.Due(st) {
		if st, err = u.Check(ctx, false); err != nil {
			return st, false, err
		}
	}
	d := u.Decide(st, busy != nil && busy())
	if !d.Install {
		return st, false, nil
	}
	st, err = u.Apply(ctx, d.Tag)
	return st, err == nil, err
}

func extract(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, errors.New("archive has no aoc binary")
		}
		if err != nil {
			return nil, err
		}
		if h.Name == "aoc" && h.Typeflag == tar.TypeReg {
			if h.Size > maxBinary {
				return nil, errors.New("aoc binary in the archive is too large")
			}
			return io.ReadAll(io.LimitReader(tr, maxBinary))
		}
	}
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}

// MaxAsset bounds a large release asset (VM images).
const MaxAsset = 4 << 30

// DownloadVerified streams one file of release tag into w, checking it
// against the release's SHA256SUMS, whose signature must verify against the
// embedded keys. w receives unverified bytes as they arrive: callers write
// to a temporary file and use it only when this returns nil.
func (u *Updater) DownloadVerified(ctx context.Context, tag, file string, w io.Writer) error {
	u.defaults()
	sums, err := u.get(ctx, tag, "SHA256SUMS", maxSmall)
	if err != nil {
		return err
	}
	sig, err := u.get(ctx, tag, "SHA256SUMS.sig", maxSmall)
	if err != nil {
		return fmt.Errorf("%w (release %s has no signature)", ErrUnsigned, tag)
	}
	if _, err := Verify(u.Keys, sums, sig); err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == file {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("release %s has no %s", tag, file)
	}
	req, err := u.request(ctx, http.MethodGet, fmt.Sprintf("%s/download/%s/%s", u.BaseURL, tag, file))
	if err != nil {
		return err
	}
	c := *u.Client
	c.Timeout = 0 // large files: the context bounds it
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return allowed(r.URL)
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", file, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading %s: HTTP %d", file, resp.StatusCode)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(resp.Body, MaxAsset+1))
	if err != nil {
		return fmt.Errorf("downloading %s: %w", file, err)
	}
	if n > MaxAsset {
		return fmt.Errorf("downloading %s: larger than %d bytes", file, int64(MaxAsset))
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return fmt.Errorf("checksum mismatch for %s; not using it", file)
	}
	return nil
}
