package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
)

// commitTree is the tree a planned commit leaves: HEAD's files with the
// files of this and every earlier commit of the plan as the working tree
// has them, and every other changed file as HEAD has it. Its day hashes
// are what runs of that tree would record, so the commit's stats table
// shows only times of code the commit holds.
type commitTree struct {
	c       *contract.Contract
	files   map[string]bool          // the tree's files, relative to the contract's directory
	changed map[string]bool          // differ between HEAD and the working tree
	taken   map[string]bool          // taken by this or an earlier commit
	head    map[string]repofiles.Sum // HEAD's version of the changed files it has
	work    map[string]repofiles.Sum // the working tree's, read once
	names   []string                 // files, sorted (nil: to sort again)
	hashes  map[int]string           // day hashes of the current tree
}

func newCommitTree(ctx context.Context, rs *repoState) (*commitTree, error) {
	modes, err := rs.g.HeadTree(ctx)
	if err != nil {
		return nil, err
	}
	t := &commitTree{c: rs.c, files: map[string]bool{}, changed: map[string]bool{}, taken: map[string]bool{},
		head: map[string]repofiles.Sum{}, work: map[string]repofiles.Sum{}}
	for p := range modes {
		t.files[p] = true
	}
	for _, ch := range rs.st.Changes {
		if ch.Outside {
			continue
		}
		t.changed[ch.Path] = true
		if mode, ok := modes[ch.Path]; ok {
			t.head[ch.Path] = rs.g.HeadSum(ctx, ch.Path, mode)
		}
	}
	return t, nil
}

// take applies a commit's files.
func (t *commitTree) take(fs []commit.File) {
	for _, f := range fs {
		t.taken[f.Path] = true
		if f.Status == "deleted" {
			delete(t.files, f.Path)
		} else {
			t.files[f.Path] = true
		}
	}
	t.names, t.hashes = nil, nil
}

// dayHash is the day's code hash in the tree (repofiles.DayScope, Hash).
func (t *commitTree) dayHash(day int) string {
	if h, ok := t.hashes[day]; ok {
		return h
	}
	if t.names == nil {
		t.names = make([]string, 0, len(t.files))
		for f := range t.files {
			t.names = append(t.names, f)
		}
		sort.Strings(t.names)
	}
	var sums []repofiles.Sum
	for _, f := range repofiles.DayScope(t.c, day, t.names) {
		if t.changed[f] && !t.taken[f] {
			sums = append(sums, t.head[f])
			continue
		}
		s, ok := t.work[f]
		if !ok {
			s = repofiles.SumOf(t.c.Dir, f)
			t.work[f] = s
		}
		sums = append(sums, s)
	}
	h := repofiles.HashSums(sums)
	if t.hashes == nil {
		t.hashes = map[int]string{}
	}
	t.hashes[day] = h
	return h
}

// statsPerCommit gives each commit of the plan the README with the stats
// table of its own tree (commit.AttachStats), when the profile keeps the
// table.
func (a *App) statsPerCommit(ctx context.Context, rs *repoState, year int, f commit.Facts, p *commit.Plan, exclude []string) {
	if !a.Config.Profile.ReadmeStats || rs.readme == "" || len(p.Commits) == 0 {
		return
	}
	rd := commit.Readme{Path: rs.readme}
	rd.Head, rd.HeadOK = rs.g.HeadFile(ctx, rs.readme)
	if b, err := os.ReadFile(filepath.Join(rs.c.Dir, filepath.FromSlash(rs.readme))); err == nil {
		rd.Work, rd.WorkOK = string(b), true
	}
	tree, err := newCommitTree(ctx, rs)
	if err != nil {
		return
	}
	tables := make([]string, len(p.Commits))
	for i, c := range p.Commits {
		tree.take(c.Files)
		if c.Type != commit.TypeMeasure {
			tables[i] = a.ReadmeTableFor(year, tree.dayHash)
		}
	}
	commit.AttachStats(p, f, rd, tables, exclude)
}

// staleOffer tells the commit dialog how many parts a stale re-bench
// would measure first, when the plan commits shared code (exclusion 6
// applies: only days whose own code is as HEAD has it).
func (a *App) staleOffer(year int, f commit.Facts, p *commit.Plan) {
	if !p.SharedCode(f) {
		return
	}
	st, err := a.StaleBench(year, stale.Options{Commit: true})
	if err != nil || st.Parts == 0 {
		return
	}
	p.Stale, p.StaleSummary = st.Parts, st.Summary+", "+EstimateText(st.Estimate)
}

// restoreReadme puts the working tree's README back after the commits
// wrote theirs into it (commit.Git.Make): as it was, with the stats table
// of the last commit that carried one; removed again when it was not
// there.
func restoreReadme(path string, orig []byte, origOK bool, table string) error {
	if !origOK {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	content := string(orig)
	if table != "" {
		if s, err := commit.SpliceStats(content, table); err == nil {
			content = s
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
