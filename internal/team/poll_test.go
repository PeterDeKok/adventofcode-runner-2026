package team_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
)

// aocJSON is invented leaderboard JSON in adventofcode.com's shape.
func aocJSON(stars map[int][]int) []byte {
	members := map[string]any{}
	for id, days := range stars {
		cdl := map[string]any{}
		for _, d := range days {
			cdl[strconv.Itoa(d)] = map[string]any{"1": map[string]any{"get_star_ts": 1000 + d, "star_index": 1}}
		}
		members[strconv.Itoa(id)] = map[string]any{"id": id, "name": "m" + strconv.Itoa(id), "stars": len(days), "local_score": 0, "completion_day_level": cdl}
	}
	b, _ := json.Marshal(map[string]any{"event": "2026", "owner_id": 1, "members": members})
	return b
}

func TestPollCommitsOnlyChangesUnsignedAndRetriesARace(t *testing.T) {
	teamtest.Isolate(t)
	bare := teamtest.NewRepo(t, map[string]string{"team.toml": teamTOML})
	r := newRepo(t, bare)
	ctx := context.Background()
	board := aocJSON(map[int][]int{1: {1, 2}, 2: {1}})
	calls := 0
	at := time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)
	fetch := func(_ context.Context, year int, id string) ([]byte, time.Time, error) {
		calls++
		if year != 2026 || id != "4242" {
			t.Fatalf("fetch %d %s", year, id)
		}
		return board, at, nil
	}

	res, err := team.Poll(ctx, r, fetch, 2026, "", true)
	if err != nil || !res.Changed || !res.Pushed || res.Members != 2 || res.Stars != 3 {
		t.Fatalf("first poll: %+v %v", res, err)
	}
	var snap team.Snapshot
	if err := json.Unmarshal([]byte(teamtest.Read(t, bare, "leaderboard/2026.json")), &snap); err != nil || snap.Schema != 1 || len(snap.Members) != 2 || snap.Members[0].Days["2"]["1"] != 1002 {
		t.Fatalf("pushed snapshot: %+v %v", snap, err)
	}
	// The poller's commit is explicitly unsigned and touches only the snapshot.
	if sig := teamtest.Git(t, bare, "log", "-1", "--format=%G?", "main"); sig != "N" {
		t.Fatalf("signature status %q", sig)
	}
	if files := teamtest.Git(t, bare, "show", "--name-only", "--format=", "main"); files != "leaderboard/2026.json" {
		t.Fatalf("commit touched %q", files)
	}

	// Same data, later fetch time: nothing committed.
	at = at.Add(time.Hour)
	head := teamtest.Git(t, bare, "rev-parse", "main")
	if res, err := team.Poll(ctx, r, fetch, 2026, "", true); err != nil || res.Changed {
		t.Fatalf("unchanged poll: %+v %v", res, err)
	}
	if teamtest.Git(t, bare, "rev-parse", "main") != head {
		t.Fatal("unchanged data was committed")
	}

	// A maintainer pushes meanwhile: our push is rejected, we redo it on top.
	board = aocJSON(map[int][]int{1: {1, 2, 3}, 2: {1}})
	raced := false
	racing := func(ctx context.Context, year int, id string) ([]byte, time.Time, error) {
		if !raced {
			raced = true
			teamtest.Commit(t, bare, "edit members", map[string]string{"NOTES.md": "invented\n"})
		}
		return fetch(ctx, year, id)
	}
	res, err = team.Poll(ctx, r, racing, 2026, "", true)
	if err != nil || !res.Pushed || res.Stars != 4 {
		t.Fatalf("raced poll: %+v %v", res, err)
	}
	if teamtest.Read(t, bare, "NOTES.md") != "invented" || !strings.Contains(teamtest.Read(t, bare, "leaderboard/2026.json"), "1003") {
		t.Fatal("race lost a commit")
	}

	// No leaderboard id anywhere.
	r2 := newRepo(t, teamtest.NewRepo(t, map[string]string{"team.toml": "schema = 1\n"}))
	if _, err := team.Poll(ctx, r2, fetch, 2026, "", true); err == nil || !strings.Contains(err.Error(), "leaderboard id") {
		t.Fatalf("no id: %v", err)
	}
}
