// Package team reads and maintains the team's stats repo: a git repo holding
// team.toml, private-leaderboard snapshots and (from milestone 7) benchmark
// results. Members only read it; maintainers' pollers and benchmark jobs push.
//
// Nothing in the stats repo is puzzle data: no inputs, no puzzle text and no
// answers ever go there (security invariant 4).
package team

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

// FileSchema is the current team.toml schema.
const FileSchema = 1

// File is team.toml, at the root of the stats repo.
type File struct {
	Schema      int                 `toml:"schema" doc:"format version"`
	Name        string              `toml:"name,omitempty" doc:"team name shown in the Team view"`
	Leaderboard string              `toml:"leaderboard,omitempty" doc:"private leaderboard id the poller snapshots"`
	Attested    *bool               `toml:"attested,omitempty" doc:"whether attested answers count in rankings (default true)"`
	TimeLimit   string              `toml:"time_limit,omitempty" doc:"benchmark time limit per run, Go duration (default 10s)"`
	MinVersion  string              `toml:"min_version,omitempty" doc:"oldest aoc version the team's files need; older tools check for an update"`
	BenchHost   string              `toml:"bench_machine,omitempty" doc:"fingerprint of the benchmark machine whose results count (default: the only one present)"`
	Members     []Member            `toml:"members" doc:"team members"`
	Years       map[string]YearFile `toml:"years,omitempty" doc:"per-year settings, keyed by year"`
}

// Member is one [[members]] entry.
type Member struct {
	Handle string `toml:"handle" doc:"stable id, used in paths (bench/<fp>/<year>/<handle>/): lowercase letters, digits, . _ -"`
	Name   string `toml:"name,omitempty" doc:"display name (default: the handle)"`
	AocID  int    `toml:"aoc_id,omitempty" doc:"adventofcode.com user id, to match the leaderboard"`
	Repo   string `toml:"repo,omitempty" doc:"public code repo URL (benchmarked from milestone 7)"`
}

// YearFile is a [years.<year>] entry.
type YearFile struct {
	Days      int    `toml:"days,omitempty" doc:"number of puzzle days that year"`
	TimeLimit string `toml:"time_limit,omitempty" doc:"overrides time_limit for the year"`
}

// DefaultTimeLimit applies when team.toml names none.
const DefaultTimeLimit = 10 * time.Second

func init() {
	formats.Register(formats.Format{
		Name:     "team",
		Path:     "<stats repo>/team.toml (local clone: team/repo/team.toml)",
		Encoding: "TOML",
		Schema:   FileSchema,
		Doc:      "The team: members, their AoC ids and code repos, leaderboard id and year settings. Maintainers edit it in the stats repo; aoc never rewrites it.",
		Example:  File{Members: []Member{{}}},
	})
}

var handleRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ParseFile parses and checks team.toml. A newer schema is an error wrapping
// store.ErrNewerSchema.
func ParseFile(path string, b []byte) (File, error) {
	var f File
	if err := tomlx.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("%s: %w", path, err)
	}
	if err := store.CheckSchema(path, f.Schema, FileSchema); err != nil {
		return f, err
	}
	seen := map[string]bool{}
	for i, m := range f.Members {
		if !handleRe.MatchString(m.Handle) || m.Handle == "." || m.Handle == ".." {
			return f, fmt.Errorf("%s: members[%d]: handle %q: use lowercase letters, digits, '.', '_' or '-'", path, i, m.Handle)
		}
		if seen[m.Handle] {
			return f, fmt.Errorf("%s: members[%d]: duplicate handle %q", path, i, m.Handle)
		}
		seen[m.Handle] = true
	}
	if f.Leaderboard != "" {
		if _, err := strconv.ParseUint(f.Leaderboard, 10, 64); err != nil {
			return f, fmt.Errorf("%s: leaderboard %q: not a numeric id", path, f.Leaderboard)
		}
	}
	for k, y := range f.Years {
		if _, err := strconv.Atoi(k); err != nil {
			return f, fmt.Errorf("%s: years.%s: not a year", path, k)
		}
		if _, err := parseLimit(y.TimeLimit); err != nil {
			return f, fmt.Errorf("%s: years.%s.time_limit: %w", path, k, err)
		}
	}
	if _, err := parseLimit(f.TimeLimit); err != nil {
		return f, fmt.Errorf("%s: time_limit: %w", path, err)
	}
	return f, nil
}

// ReadFile reads team.toml from a stats repo checkout.
func ReadFile(dir string) (File, error) {
	p := dir + "/team.toml"
	b, err := os.ReadFile(p)
	if err != nil {
		return File{}, err
	}
	return ParseFile("team.toml", b)
}

func parseLimit(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err == nil && d <= 0 {
		err = fmt.Errorf("must be positive")
	}
	return d, err
}

// AttestedCount reports whether attested answers count (default true).
func (f File) AttestedCount() bool { return f.Attested == nil || *f.Attested }

// Limit is the time limit for a year.
func (f File) Limit(year int) time.Duration {
	if y, ok := f.Years[strconv.Itoa(year)]; ok {
		if d, _ := parseLimit(y.TimeLimit); d > 0 {
			return d
		}
	}
	if d, _ := parseLimit(f.TimeLimit); d > 0 {
		return d
	}
	return DefaultTimeLimit
}

// Days is the year's day count from team.toml (0: not set).
func (f File) Days(year int) int { return f.Years[strconv.Itoa(year)].Days }

// Display is the member's display name.
func (m Member) Display() string {
	if m.Name != "" {
		return m.Name
	}
	return m.Handle
}
