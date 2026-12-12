package team_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
)

// Invented team: ada is on the leaderboard, bob has no AoC id, cy's id is not
// on the leaderboard; the leaderboard also has someone outside team.toml.
const teamTOML = `schema = 1
name = "Invented Team"
leaderboard = "4242"
time_limit = "5s"

[[members]]
handle = "ada"
name = "Ada"
aoc_id = 1
repo = "https://example.invalid/ada/aoc"

[[members]]
handle = "bob"

[[members]]
handle = "cy"
aoc_id = 3

[years.2026]
days = 12
`

func snapshotJSON(t *testing.T) string {
	s := team.Snapshot{Schema: 1, Year: 2026, Leaderboard: "4242", FetchedAt: time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC),
		Members: []team.BoardMember{
			{AocID: 1, Name: "Ada", Stars: 3, LocalScore: 9, Days: map[string]map[string]int64{"1": {"1": 1, "2": 2}, "2": {"1": 3}}},
			{AocID: 7, Name: "", Stars: 1, Days: map[string]map[string]int64{"1": {"1": 4}}},
		}}
	return string(s.Encode())
}

func benchJSON(day int, verdicts ...string) string {
	bd := team.BenchDay{Schema: 1, Machine: "m1", Year: 2026, Day: day, Member: "ada", Commit: "abc123", At: time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)}
	for i, v := range verdicts {
		bd.Results = append(bd.Results, team.BenchResult{Part: 1, Input: strings.Repeat(string(rune('a'+i)), 64), Verdict: v, WallNS: []int64{30, 10, 20}})
	}
	b, _ := json.Marshal(bd)
	return string(b)
}

func newRepo(t *testing.T, url string) *team.Repo {
	return &team.Repo{URL: url, Root: filepath.Join(t.TempDir(), "team")}
}

var dec3 = calendar.Unlock(2026, 3).Add(time.Hour)

func TestPartialDataIsShownWithEveryGapExplicit(t *testing.T) {
	teamtest.Isolate(t)
	bare := teamtest.NewRepo(t, map[string]string{
		"team.toml":                    teamTOML,
		"leaderboard/2026.json":        snapshotJSON(t),
		"bench/m1/2026/ada/d01.json":   benchJSON(1, "correct", "correct"),
		"bench/m1/2026/ada/d02.json":   benchJSON(2, "correct", "wrong"),
		"bench/m1/2026/ghost/d01.json": benchJSON(1, "correct"), // member says ada: misplaced
		"bench/m1/2026/ada/notes.txt":  "ignored",
	})
	r := newRepo(t, bare)
	if v := team.Build(r, 2026, 25, dec3, "v1.0.0"); !v.Configured || v.HasData || v.Sync.State != "" {
		t.Fatalf("before the first sync: %+v", v)
	}
	st, err := r.Sync(context.Background())
	if err != nil || st.State != team.StateOK || len(st.Head) != 40 {
		t.Fatalf("sync: %+v %v", st, err)
	}
	v := team.Build(r, 2026, 25, dec3, "v1.0.0")
	if !v.HasData || v.Stale || v.Name != "Invented Team" || v.Days != 12 || v.Unlocked != 3 || v.TimeLimit != int64(5*time.Second) || !v.Attested {
		t.Fatalf("view: %+v", v)
	}
	if v.Board == nil || v.Board.ID != "4242" {
		t.Fatalf("board: %+v", v.Board)
	}
	got := map[string]team.MemberView{}
	for _, m := range v.Members {
		got[m.Handle] = m
	}
	if a := got["ada"]; a.Board != "on" || a.Stars != 3 || len(a.DayStars) != 12 || a.DayStars[0] != 2 || a.DayStars[1] != 1 || a.DayStars[2] != 0 {
		t.Fatalf("ada: %+v", a)
	}
	if got["bob"].Board != "no_id" || got["bob"].DayStars != nil || got["bob"].Name != "bob" {
		t.Fatalf("bob: %+v", got["bob"])
	}
	if got["cy"].Board != "absent" {
		t.Fatalf("cy: %+v", got["cy"])
	}
	if len(v.Others) != 1 || v.Others[0].AocID != 7 || !strings.Contains(v.Others[0].Name, "anonymous") {
		t.Fatalf("others: %+v", v.Others)
	}
	if v.Bench == nil || v.Bench.Machine != "m1" {
		t.Fatalf("bench: %+v", v.Bench)
	}
	b := got["ada"].Bench
	if len(b) != 2 || b[0].Day != 1 || b[0].Parts[0].Verdict != "correct" || b[0].Parts[0].Correct != 2 || b[0].Parts[0].MedianNS != 20 ||
		b[1].Parts[0].Verdict != "wrong" || b[1].Parts[0].Correct != 1 || b[1].Parts[0].Inputs != 2 {
		t.Fatalf("ada bench: %+v", b)
	}
	if p := b[0].Parts[0]; p.MinNS != 10 || p.MaxNS != 30 || p.Runs != 6 || !b[0].Canonical {
		t.Fatalf("spread: %+v", b[0])
	}
	if len(got["bob"].Bench) != 0 {
		t.Fatalf("bob has no results: %+v", got["bob"].Bench)
	}
	if len(v.Problems) != 1 || !strings.Contains(v.Problems[0], "ghost/d01.json") {
		t.Fatalf("problems: %q", v.Problems)
	}

	// A year with no snapshot: members listed, every board state explicit.
	v = team.Build(r, 2025, 25, dec3, "v1.0.0")
	if v.Board != nil || v.Bench != nil || got["ada"].Handle == "" || v.Members[0].Board != "no_snapshot" || v.Unlocked != 25 {
		t.Fatalf("2025: %+v", v)
	}
}

func TestSyncFollowsTheRemoteAndKeepsDataWhenAccessIsLost(t *testing.T) {
	teamtest.Isolate(t)
	bare := teamtest.NewRepo(t, map[string]string{"team.toml": teamTOML})
	r := newRepo(t, bare)
	ctx := context.Background()
	st1, err := r.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A maintainer pushes; a stray local file is cleaned away on sync.
	head := teamtest.Commit(t, bare, "snapshot", map[string]string{"leaderboard/2026.json": snapshotJSON(t)})
	os.WriteFile(filepath.Join(r.Dir(), "stray.txt"), []byte("x"), 0o644)
	st2, err := r.Sync(ctx)
	if err != nil || st2.Head != head || st2.Head == st1.Head {
		t.Fatalf("second sync: %+v %v (want %s)", st2, err, head)
	}
	if _, err := os.Stat(filepath.Join(r.Dir(), "stray.txt")); !os.IsNotExist(err) {
		t.Fatal("stray file kept")
	}

	// Access lost: the state says so, the last data stays visible as stale.
	os.Rename(bare, bare+".gone")
	st3, err := r.Sync(ctx)
	if err == nil || st3.State != team.StateNoAccess || st3.SyncedAt != st2.SyncedAt || st3.Head != head {
		t.Fatalf("after losing access: %+v %v", st3, err)
	}
	v := team.Build(r, 2026, 25, dec3, "")
	if !v.HasData || !v.Stale || v.Board == nil || len(v.Members) != 3 {
		t.Fatalf("stale view: %+v", v)
	}
	// Access back.
	os.Rename(bare+".gone", bare)
	if st, err := r.Sync(ctx); err != nil || st.State != team.StateOK {
		t.Fatalf("access back: %+v %v", st, err)
	}

	// Another stats repo configured: the old clone is not mixed in.
	other := teamtest.NewRepo(t, map[string]string{"team.toml": "schema = 1\nname = \"Other\"\n"})
	r2 := &team.Repo{URL: other, Root: r.Root}
	if v := team.Build(r2, 2026, 25, dec3, ""); v.HasData {
		t.Fatalf("data of the old URL shown for the new one: %+v", v)
	}
	if _, err := r2.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v := team.Build(r2, 2026, 25, dec3, ""); v.Name != "Other" {
		t.Fatalf("after switching: %+v", v)
	}
}

func TestNeverSyncedWithoutAccess(t *testing.T) {
	teamtest.Isolate(t)
	r := newRepo(t, filepath.Join(t.TempDir(), "missing.git"))
	st, err := r.Sync(context.Background())
	if err == nil || st.State != team.StateNoAccess {
		t.Fatalf("%+v %v", st, err)
	}
	v := team.Build(r, 2026, 25, dec3, "")
	if !v.Configured || v.HasData || v.Sync.State != team.StateNoAccess || len(v.Members) != 0 {
		t.Fatalf("%+v", v)
	}
	if !strings.Contains(team.Describe(v.Sync), "no access") {
		t.Fatal(team.Describe(v.Sync))
	}
}

// fakeSSH makes git's ssh transport print msg and fail, as ssh would. No
// network is involved.
func fakeSSH(t *testing.T, msg string) {
	dir := t.TempDir()
	p := filepath.Join(dir, "ssh")
	os.WriteFile(p, []byte("#!/bin/sh\necho '"+msg+"' >&2\nexit 255\n"), 0o755)
	t.Setenv("GIT_SSH_COMMAND", p)
}

func TestGitFailuresAreClassifiedWithoutPrompting(t *testing.T) {
	teamtest.Isolate(t)
	for _, c := range []struct{ msg, want string }{
		{"git@example.invalid: Permission denied (publickey).", team.StateNoAccess},
		{"ssh: Could not resolve hostname example.invalid: Name or service not known", team.StateOffline},
		{"Host key verification failed.", team.StateNoAccess},
		{"something odd", team.StateError},
	} {
		fakeSSH(t, c.msg)
		r := newRepo(t, "ssh://git@example.invalid/team/stats.git")
		st, err := r.Sync(context.Background())
		if err == nil || st.State != c.want {
			t.Errorf("%q: got %+v %v, want %s", c.msg, st, err, c.want)
		}
	}
}

// A bench file with no results still has parts, as an array: the dashboard
// maps over every cell's parts.
func TestBenchCellWithoutResultsHasNoParts(t *testing.T) {
	teamtest.Isolate(t)
	r := newRepo(t, teamtest.NewRepo(t, map[string]string{
		"team.toml":                  teamTOML,
		"bench/m1/2026/ada/d01.json": benchJSON(1),
	}))
	if _, err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	v := team.Build(r, 2026, 25, dec3, "v1.0.0")
	if v.Bench == nil {
		t.Fatalf("bench: %+v", v)
	}
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), `"parts":[]`) || strings.Contains(string(b), `"parts":null`) {
		t.Fatalf("parts: %s", b)
	}
}

// A stats repo without bench/ (or with an empty one) lists no machines as an
// array: the dashboard maps over bench.machines.
func TestNoBenchMachinesSerialiseAsEmptyArray(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no bench dir":    {},
		"empty bench dir": {"bench/.keep": ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, body := range files {
				p := filepath.Join(dir, rel)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ms, err := team.Machines(dir)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(team.BenchInfo{Machine: "m1", Machines: ms})
			if !strings.Contains(string(b), `"machines":[]`) {
				t.Fatalf("machines: %s", b)
			}
		})
	}
}

func TestEmptyStatsRepo(t *testing.T) {
	teamtest.Isolate(t)
	r := newRepo(t, teamtest.NewRepo(t, nil))
	if st, err := r.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "no commits") {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestNewerFilesAskForAnUpdate(t *testing.T) {
	teamtest.Isolate(t)
	r := newRepo(t, teamtest.NewRepo(t, map[string]string{"team.toml": "schema = 99\n"}))
	if _, err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	v := team.Build(r, 2026, 25, dec3, "v1.0.0")
	if v.NeedUpdate == "" || len(v.Problems) != 1 || !strings.Contains(v.Problems[0], "newer aoc") {
		t.Fatalf("%+v", v)
	}

	r = newRepo(t, teamtest.NewRepo(t, map[string]string{"team.toml": "schema = 1\nmin_version = \"v1.2.0\"\n"}))
	r.Sync(context.Background())
	if v := team.Build(r, 2026, 25, dec3, "v1.1.9"); v.NeedUpdate != "v1.2.0" {
		t.Fatalf("min_version: %+v", v)
	}
	if v := team.Build(r, 2026, 25, dec3, "v1.2.0"); v.NeedUpdate != "" {
		t.Fatalf("min_version met: %+v", v)
	}
	if v := team.Build(r, 2026, 25, dec3, "dev"); v.NeedUpdate != "" {
		t.Fatalf("dev build: %+v", v)
	}
}

func TestTeamFileValidation(t *testing.T) {
	for _, bad := range []string{
		"schema = 1\n[[members]]\nhandle = \"../x\"\n",
		"schema = 1\n[[members]]\nhandle = \"Ada\"\n",
		"schema = 1\n[[members]]\nhandle = \"a\"\n[[members]]\nhandle = \"a\"\n",
		"schema = 1\nleaderboard = \"../1\"\n",
		"schema = 1\ntime_limit = \"-1s\"\n",
		"name = \"no schema\"\n",
	} {
		if _, err := team.ParseFile("team.toml", []byte(bad)); err == nil {
			t.Errorf("accepted:\n%s", bad)
		}
	}
	if _, err := team.ParseFile("team.toml", []byte("schema = 2\n")); !errors.Is(err, store.ErrNewerSchema) {
		t.Errorf("newer schema: %v", err)
	}
	f, err := team.ParseFile("team.toml", []byte(teamTOML))
	if err != nil || f.Limit(2026) != 5*time.Second || f.Limit(2025) != 5*time.Second || f.Days(2026) != 12 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestLeaderboardRanks(t *testing.T) {
	s := team.Snapshot{Members: []team.BoardMember{
		{AocID: 1, Days: map[string]map[string]int64{"1": {"1": 100, "2": 300}, "2": {"1": 500}}},
		{AocID: 2, Days: map[string]map[string]int64{"1": {"1": 50, "2": 300}, "2": {"1": 400, "2": 900}}},
		{AocID: 3, Days: map[string]map[string]int64{"1": {"1": 90}}},
		{AocID: 4},
	}}
	r, ok := s.Ranks(1)
	want := map[[2]int]int{{1, 1}: 3, {1, 2}: 1, {2, 1}: 2} // a tie shares the place
	if !ok || len(r) != len(want) {
		t.Fatalf("ranks %v %v", r, ok)
	}
	for k, v := range want {
		if r[k] != v {
			t.Errorf("day %d part %d: rank %d, want %d", k[0], k[1], r[k], v)
		}
	}
	if r, ok := s.Ranks(4); !ok || len(r) != 0 {
		t.Errorf("no stars: %v %v", r, ok)
	}
	if _, ok := s.Ranks(9); ok {
		t.Error("not on the leaderboard")
	}
}
