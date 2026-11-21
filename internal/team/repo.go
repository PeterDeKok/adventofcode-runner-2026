package team

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// Sync states.
const (
	StateOK       = "ok"        // the clone matches the remote
	StateNoAccess = "no_access" // the remote refused us, or does not exist for us
	StateOffline  = "offline"   // the remote could not be reached
	StateError    = "error"     // anything else (see Error)
)

// SyncSchema is the current team/sync.json schema.
const SyncSchema = 1

// SyncState is team/sync.json in the data dir: the outcome of the last sync.
type SyncState struct {
	Schema    int       `json:"schema" doc:"format version"`
	URL       string    `json:"url" doc:"stats repo the state is about"`
	State     string    `json:"state" doc:"ok | no_access | offline | error"`
	Error     string    `json:"error,omitempty" doc:"git's message when the last attempt failed"`
	AttemptAt time.Time `json:"attempt_at" doc:"last sync attempt"`
	SyncedAt  time.Time `json:"synced_at,omitzero" doc:"last successful sync"`
	Head      string    `json:"head,omitempty" doc:"commit of the local clone after the last successful sync"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "team-sync",
		Path:     "team/sync.json (the clone itself: team/repo/)",
		Encoding: "JSON",
		Schema:   SyncSchema,
		Doc:      "Outcome of the last stats repo sync. team/repo/ is a read-only clone made with the git binary and the user's own credentials; it can be deleted at any time.",
		Example:  SyncState{},
	})
}

// Repo is the local clone of the team's stats repo.
type Repo struct {
	URL    string // remote, as git understands it
	Branch string // "" for the remote's default branch
	Root   string // <data>/team: holds repo/ and sync.json
	// Env is the environment git runs with (default os.Environ()). Prompts
	// are always disabled: syncs run unattended.
	Env     []string
	Clock   clock.Clock
	Timeout time.Duration // per git command (default 2 minutes)
	// Untrusted hardens git for repos whose content is not ours (members'
	// code): no hooks, symlinks checked out as plain files, no LFS or other
	// filters, no submodules, no fsmonitor.
	Untrusted bool
}

// untrustedConfig are the -c options for Untrusted repos.
var untrustedConfig = []string{
	"-c", "core.hooksPath=/dev/null", "-c", "core.symlinks=false", "-c", "core.fsmonitor=false",
	"-c", "filter.lfs.smudge=", "-c", "filter.lfs.process=", "-c", "filter.lfs.required=false",
	"-c", "submodule.recurse=false", "-c", "protocol.ext.allow=never",
}

// Dir is the checkout.
func (r *Repo) Dir() string { return filepath.Join(r.Root, "repo") }

func (r *Repo) statePath() string { return filepath.Join(r.Root, "sync.json") }

func (r *Repo) now() time.Time {
	if r.Clock == nil {
		return time.Now().UTC()
	}
	return r.Clock.Now().UTC()
}

// State reads the last sync outcome (zero State when never synced, or when
// the state is about another URL).
func (r *Repo) State() SyncState {
	var st SyncState
	b, err := os.ReadFile(r.statePath())
	if err != nil || json.Unmarshal(b, &st) != nil || st.Schema < 1 || st.Schema > SyncSchema || st.URL != r.URL {
		return SyncState{}
	}
	return st
}

// HasClone reports whether a checkout of this URL exists.
func (r *Repo) HasClone() bool {
	_, err := os.Stat(filepath.Join(r.Dir(), ".git"))
	return err == nil && r.State().URL == r.URL && !r.State().SyncedAt.IsZero()
}

// GitError is a failed git command, classified.
type GitError struct {
	State string // StateNoAccess, StateOffline or StateError
	Msg   string
}

func (e *GitError) Error() string { return e.Msg }

// Sync brings the clone up to date with the remote: clone when missing (or
// when the URL changed), else fetch and reset hard. The outcome is recorded
// in sync.json and returned; on failure the previous checkout stays.
func (r *Repo) Sync(ctx context.Context) (SyncState, error) {
	if r.URL == "" {
		return SyncState{}, errors.New("no stats repo configured ([team] repo in the profile)")
	}
	if err := os.MkdirAll(r.Root, 0o755); err != nil {
		return SyncState{}, err
	}
	lock, err := store.LockFile(filepath.Join(r.Root, "sync.lock"))
	if err != nil {
		return SyncState{}, err
	}
	defer lock.Unlock()

	prev := r.State()
	st := prev
	st.Schema, st.URL, st.AttemptAt = SyncSchema, r.URL, r.now()
	head, err := r.sync(ctx, prev)
	if err != nil {
		st.State, st.Error = StateError, err.Error()
		var ge *GitError
		if errors.As(err, &ge) {
			st.State = ge.State
		}
	} else {
		st.State, st.Error, st.SyncedAt, st.Head = StateOK, "", st.AttemptAt, head
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if werr := store.WriteFileAtomic(r.statePath(), append(b, '\n')); werr != nil && err == nil {
		err = werr
	}
	return st, err
}

func (r *Repo) sync(ctx context.Context, prev SyncState) (string, error) {
	dir := r.Dir()
	_, statErr := os.Stat(filepath.Join(dir, ".git"))
	if statErr == nil && prev.URL != r.URL {
		// Another stats repo was configured before: start over. The
		// directory is ours; nothing in it is the user's.
		if err := os.RemoveAll(dir); err != nil {
			return "", err
		}
		statErr = fs.ErrNotExist
	}
	if statErr != nil {
		tmp := dir + ".clone"
		if err := os.RemoveAll(tmp); err != nil {
			return "", err
		}
		args := []string{"clone", "--quiet", "--no-tags", "--single-branch"}
		if r.Branch != "" {
			args = append(args, "--branch", r.Branch)
		}
		if _, err := r.Git(ctx, "", append(args, "--", r.URL, tmp)...); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
		if err := os.RemoveAll(dir); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, dir); err != nil {
			return "", err
		}
	} else if _, err := r.Git(ctx, dir, "fetch", "--quiet", "--no-tags", "--prune", "origin"); err != nil {
		return "", err
	}
	ref := "origin/HEAD"
	if r.Branch != "" {
		ref = "origin/" + r.Branch
	}
	if _, err := r.Git(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
		return "", &GitError{StateError, "the stats repo has no commits yet: a maintainer adds team.toml first"}
	}
	if _, err := r.Git(ctx, dir, "reset", "--quiet", "--hard", ref); err != nil {
		return "", err
	}
	if _, err := r.Git(ctx, dir, "clean", "--quiet", "-ffdx"); err != nil {
		return "", err
	}
	return r.Git(ctx, dir, "rev-parse", "HEAD")
}

// Git runs git in dir ("" for the current directory) without any prompt and
// returns its trimmed stdout. Failures are *GitError.
func (r *Repo) Git(ctx context.Context, dir string, args ...string) (string, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	full := args
	if r.Untrusted {
		full = append(append([]string(nil), untrustedConfig...), args...)
	}
	cmd := exec.CommandContext(ctx, "git", full...)
	env := r.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(append([]string(nil), env...),
		"GIT_TERMINAL_PROMPT=0",     // no username/password prompts
		"SSH_ASKPASS_REQUIRE=never", // no passphrase dialogs
		"GCM_INTERACTIVE=never",     // Git Credential Manager
		"LC_ALL=C", "LANGUAGE=",     // English messages, for classification
	)
	// A new session has no controlling terminal, so ssh cannot ask for a
	// passphrase or a host key either: it fails, and we report it.
	cmd.SysProcAttr = procAttr()
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return "", &GitError{StateError, "git is not installed"}
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		if ctx.Err() != nil {
			return "", &GitError{StateOffline, "git " + args[firstVerb(args)] + " timed out: " + msg}
		}
		return "", &GitError{classify(msg), "git " + args[firstVerb(args)] + ": " + msg}
	}
	return strings.TrimSpace(out.String()), nil
}

func firstVerb(args []string) int {
	if len(args) > 2 && args[0] == "-C" {
		return 2
	}
	return 0
}

var (
	noAccessHints = []string{
		"repository not found", "permission denied", "authentication failed", "could not read username",
		"could not read password", "access denied", "error: 401", "error: 403", "does not appear to be a git repository",
		"host key verification failed", "terminal prompts disabled", "does not exist", "requested url returned error: 404",
	}
	offlineHints = []string{
		"could not resolve host", "network is unreachable", "connection timed out", "connection refused",
		"operation timed out", "temporary failure in name resolution", "no route to host", "could not resolve hostname",
	}
)

func classify(msg string) string {
	m := strings.ToLower(msg)
	for _, h := range offlineHints {
		if strings.Contains(m, h) {
			return StateOffline
		}
	}
	for _, h := range noAccessHints {
		if strings.Contains(m, h) {
			return StateNoAccess
		}
	}
	return StateError
}

// Describe renders a sync state for people.
func Describe(st SyncState) string {
	switch st.State {
	case StateOK:
		return "synced " + st.SyncedAt.Format(time.RFC3339)
	case StateNoAccess:
		return "no access to the stats repo (git uses your own credentials): " + st.Error
	case StateOffline:
		return "stats repo unreachable: " + st.Error
	case StateError:
		return "sync failed: " + st.Error
	}
	return "not synced yet"
}
