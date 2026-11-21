package team

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// FetchFunc returns a private leaderboard's JSON and when AoC served it
// (the gateway, which limits polling to once every 15 minutes).
type FetchFunc func(ctx context.Context, year int, id string) ([]byte, time.Time, error)

// PollResult is what one poll did.
type PollResult struct {
	Year        int
	Leaderboard string
	Changed     bool   // a new snapshot was committed
	Pushed      bool   // and pushed
	Commit      string // the snapshot commit
	Members     int
	Stars       int
}

// Poll is the leaderboard poller: it syncs the stats repo, fetches the
// leaderboard named in team.toml (fallback: the given id), and commits and
// pushes a new snapshot when the data changed. Its commits are explicitly
// unsigned (owner's decision: it runs unattended) and contain only
// leaderboard/<year>.json. It needs nothing but the stats repo, the
// gateway and git credentials, so it can run anywhere (timer, CI).
func Poll(ctx context.Context, r *Repo, fetch FetchFunc, year int, fallbackID string, push bool) (PollResult, error) {
	res := PollResult{Year: year}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := r.Sync(ctx); err != nil {
			return res, err
		}
		f, err := ReadFile(r.Dir())
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return res, errors.New("the stats repo has no team.toml")
			}
			return res, err
		}
		id := f.Leaderboard
		if id == "" {
			id = fallbackID
		}
		if id == "" {
			return res, errors.New("no leaderboard id: set leaderboard in team.toml")
		}
		res.Leaderboard = id
		body, at, err := fetch(ctx, year, id)
		if err != nil {
			return res, err
		}
		snap, err := Normalise(body, year, id, at)
		if err != nil {
			return res, err
		}
		res.Members = len(snap.Members)
		res.Stars = 0
		for _, m := range snap.Members {
			res.Stars += m.Stars
		}
		old, ok, err := ReadSnapshot(r.Dir(), year)
		if err != nil && !errors.Is(err, store.ErrNewerSchema) {
			return res, err
		} else if err != nil {
			return res, fmt.Errorf("%w: refusing to overwrite it", err)
		}
		if ok && old.SameData(snap) {
			return res, nil
		}
		commit, err := r.commitSnapshot(ctx, snap, res)
		if err != nil {
			return res, err
		}
		res.Changed, res.Commit = true, commit
		if !push {
			return res, nil
		}
		if lastErr = r.push(ctx); lastErr == nil {
			res.Pushed = true
			return res, nil
		}
		// Rejected (someone pushed meanwhile): sync, which drops our
		// commit, and redo it once on top.
		res.Changed, res.Commit = false, ""
	}
	return res, fmt.Errorf("pushing the snapshot: %w", lastErr)
}

func (r *Repo) commitSnapshot(ctx context.Context, snap Snapshot, res PollResult) (string, error) {
	dir := r.Dir()
	path := SnapshotPath(dir, snap.Year)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := store.WriteFileAtomic(path, snap.Encode()); err != nil {
		return "", err
	}
	rel, _ := filepath.Rel(dir, path)
	if _, err := r.Git(ctx, dir, "add", "--", filepath.ToSlash(rel)); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("leaderboard %d: %d stars, %d members\n\nSnapshot by `aoc team poll` of AoC data fetched %s.",
		snap.Year, res.Stars, res.Members, snap.FetchedAt.Format(time.RFC3339))
	if _, err := r.Git(ctx, dir, "-c", "commit.gpgsign=false", "commit", "--quiet", "--no-verify", "-m", msg, "--", filepath.ToSlash(rel)); err != nil {
		return "", err
	}
	return r.Git(ctx, dir, "rev-parse", "HEAD")
}

// Push pushes HEAD to the followed branch.
func (r *Repo) Push(ctx context.Context) error { return r.push(ctx) }

func (r *Repo) push(ctx context.Context) error {
	branch := r.Branch
	if branch == "" {
		ref, err := r.Git(ctx, r.Dir(), "rev-parse", "--abbrev-ref", "origin/HEAD")
		if err != nil {
			return err
		}
		branch = strings.TrimPrefix(ref, "origin/")
	}
	_, err := r.Git(ctx, r.Dir(), "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)
	return err
}
