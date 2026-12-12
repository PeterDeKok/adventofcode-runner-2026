package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/daycode"
)

// earlyRig is a rig whose profile manages a repo that does not exist yet,
// with code before unlock on and the daemon's creator running. The days
// before day are done (their calendar day may not be over yet: the
// creator would act on them first).
func earlyRig(t *testing.T, day int, start time.Time) (*rig, string) {
	r := newRig(t, start)
	for d := 1; d < day; d++ {
		daycode.Write(r.s.App.DataDir(), daycode.Record{Year: 2026, Day: d, State: daycode.Skipped, At: start})
	}
	repo := filepath.Join(t.TempDir(), "adventofcode-2026")
	p := &r.s.App.Config.Profile
	p.Level, p.Lang, p.Repo, p.EarlyCode = "managed", "go", repo, true
	r.s.daycode = r.s.newCreator(2026)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.s.daycode.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return r, repo
}

// waitFor polls the day view until ok (the creator works in the background).
func (r *rig) waitFor(day int, ok func(dayView) bool) dayView {
	r.t.Helper()
	var dv dayView
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		r.api("GET", "/api/day/"+itoa(day), nil, &dv)
		if ok(dv) {
			return dv
		}
	}
	r.t.Fatalf("day %d: %+v", day, dv.EarlyCode)
	return dv
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestCodeBeforeUnlockStartsTheRepoAndTheDay(t *testing.T) {
	r, repo := earlyRig(t, 2, calendar.Unlock(2026, 2).Add(-time.Hour))
	dv := r.waitFor(2, func(dv dayView) bool { return dv.EarlyCode != nil })
	if e := dv.EarlyCode; e.State != "waiting" || !e.At.Equal(calendar.Unlock(2026, 2).Add(-daycode.Lead)) || e.Dir != "d02" {
		t.Fatalf("planned: %+v", e)
	}
	// Announced 30 s ahead: the day view and the banner say so.
	r.clk.BlockUntil(1, 5*time.Second)
	r.clk.Advance(time.Hour - daycode.Lead - daycode.Grace)
	dv = r.waitFor(2, func(dv dayView) bool { return dv.EarlyCode.State == "pending" })
	var st stateView
	r.api("GET", "/api/state", nil, &st)
	if st.EarlyCode == nil || st.EarlyCode.Day != 2 || st.EarlyCode.Dir != "d02" || !st.EarlyCode.At.Equal(dv.EarlyCode.At) {
		t.Fatalf("banner: %+v", st.EarlyCode)
	}
	if _, err := os.Stat(repo); err == nil {
		t.Fatal("created during the grace period")
	}
	r.clk.BlockUntil(1, 5*time.Second)
	r.clk.Advance(daycode.Grace)
	dv = r.waitFor(2, func(dv dayView) bool { return dv.EarlyCode.State == daycode.Created })
	e := dv.EarlyCode
	if e.Repo != repo || e.By != daycode.ByDaemon || strings.Join(e.Files, ",") != "d02/main.go,d02/main_test.go" || len(e.RepoFiles) == 0 || !dv.Code || dv.CodeDir != "d02" {
		t.Fatalf("created: %+v (code %v)", e, dv.Code)
	}
	for _, f := range []string{"aoc.toml", "go.mod", ".gitignore", "d02/main.go"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil && insideGitAvailable() {
		t.Error("the new repo was not git-initialised")
	}
	r.api("GET", "/api/state", nil, &st)
	if st.EarlyCode != nil {
		t.Fatal("banner after the creation")
	}
	// Skipping is over once it happened.
	if w := r.do("POST", "/api/day/2/code/skip", "127.0.0.1:8026", "", r.s.Token, nil); w.Code != http.StatusConflict {
		t.Fatalf("skip after creation: %d", w.Code)
	}
}

func insideGitAvailable() bool {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "git")); err == nil {
			return true
		}
	}
	return false
}

func TestCodeBeforeUnlockNeverOverwrites(t *testing.T) {
	r, repo := earlyRig(t, 3, calendar.Unlock(2026, 3).Add(-daycode.Lead-time.Minute))
	// The repo and part of the day are there already, with your edits.
	if _, err := r.s.App.NewDay(2026, 1, "", ""); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(repo, "d03"), 0o755)
	os.WriteFile(filepath.Join(repo, "d03", "main.go"), []byte("package main // mine\n"), 0o644)
	r.clk.BlockUntil(1, 5*time.Second)
	r.clk.Advance(time.Minute - daycode.Grace)
	r.waitFor(3, func(dv dayView) bool { return dv.EarlyCode.State == "pending" })
	r.clk.BlockUntil(1, 5*time.Second)
	r.clk.Advance(daycode.Grace)
	dv := r.waitFor(3, func(dv dayView) bool { return dv.EarlyCode.State == daycode.Created })
	if strings.Join(dv.EarlyCode.Files, ",") != "d03/main_test.go" || len(dv.EarlyCode.RepoFiles) != 0 {
		t.Fatalf("%+v", dv.EarlyCode)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "d03", "main.go")); string(b) != "package main // mine\n" {
		t.Fatalf("overwritten: %s", b)
	}
}

func TestSkipCodeBeforeUnlock(t *testing.T) {
	r, repo := earlyRig(t, 2, calendar.Unlock(2026, 2).Add(-daycode.Lead-10*time.Second))
	r.waitFor(2, func(dv dayView) bool { return dv.EarlyCode.State == "pending" })
	// Authenticated like the rest of the API.
	if w := r.do("POST", "/api/day/2/code/skip", "127.0.0.1:8026", "", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
	r.api("POST", "/api/day/2/code/skip", nil, nil)
	dv := r.waitFor(2, func(dv dayView) bool { return dv.EarlyCode.State == daycode.Skipped })
	if dv.EarlyCode.At.IsZero() {
		t.Fatal("no time")
	}
	r.clk.BlockUntil(1, 5*time.Second)
	r.clk.Advance(time.Hour)
	if _, err := os.Stat(repo); err == nil {
		t.Fatal("a skipped day was created")
	}
	if w := r.do("POST", "/api/day/2/code/skip?year=2015", "127.0.0.1:8026", "", r.s.Token, nil); w.Code != http.StatusConflict {
		t.Fatalf("another year: %d", w.Code)
	}
}

func TestCodeBeforeUnlockOff(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(-time.Hour))
	p := &r.s.App.Config.Profile
	p.Level, p.Lang = "managed", "go"
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	if dv.EarlyCode == nil || dv.EarlyCode.State != "off" {
		t.Fatalf("locked day, setting off: %+v", dv.EarlyCode)
	}
	r.api("GET", "/api/day/1", nil, &dv)
	if dv.EarlyCode != nil {
		t.Fatalf("unlocked day without a record: %+v", dv.EarlyCode)
	}
	if w := r.do("POST", "/api/day/2/code/skip", "127.0.0.1:8026", "", r.s.Token, nil); w.Code != http.StatusConflict {
		t.Fatalf("skip with the setting off: %d", w.Code)
	}
	p.Level = "byo"
	r.api("GET", "/api/day/2", nil, &dv)
	if dv.EarlyCode != nil {
		t.Fatal("byo repos have no templates")
	}
}
