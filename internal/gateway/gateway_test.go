package gateway

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
)

func setup(t *testing.T, at time.Time, interval time.Duration) (*Gateway, *fakeaoc.Server, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(at)
	srv := fakeaoc.New(2026, 12, clk)
	fake := httptest.NewServer(srv)
	t.Cleanup(fake.Close)
	g, err := New(Options{BaseURL: fake.URL, DataDir: t.TempDir(), Clock: clk, MinInterval: interval})
	if err != nil {
		t.Fatal(err)
	}
	return g, srv, clk
}

func TestPuzzleAndInputAreCachedPermanently(t *testing.T) {
	g, srv, _ := setup(t, calendar.Unlock(2026, 3), 0)
	ctx := context.Background()
	p1, err := g.Puzzle(ctx, 2026, 3)
	if err != nil || !strings.Contains(string(p1.BodyBytes), "Invented Puzzle 3") {
		t.Fatalf("puzzle: %v", err)
	}
	in1, _, err := g.Input(ctx, 2026, 3)
	if err != nil || len(in1) == 0 {
		t.Fatalf("input: %v", err)
	}
	p2, _ := g.Puzzle(ctx, 2026, 3)
	in2, _, _ := g.Input(ctx, 2026, 3)
	if string(p1.BodyBytes) != string(p2.BodyBytes) || string(in1) != string(in2) {
		t.Fatal("cache returned different content")
	}
	if n := len(srv.Requests()); n != 2 {
		t.Fatalf("want 2 requests, got %d", n)
	}
	// A fresh gateway over the same data dir also serves from cache.
	g2, _ := New(Options{BaseURL: g.BaseURL(), DataDir: g.dataDir, Clock: g.clock})
	if _, _, err := g2.Input(ctx, 2026, 3); err != nil || len(srv.Requests()) != 2 {
		t.Fatalf("second process refetched: %v", err)
	}
}

func TestFailedFetchIsStoredButNotCached(t *testing.T) {
	g, srv, _ := setup(t, calendar.Unlock(2026, 1), 0)
	srv.Sessions = map[string]fakeaoc.Member{} // our cookie is now invalid
	if _, _, err := g.Input(context.Background(), 2026, 1); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("want HTTP 400, got %v", err)
	}
	h, _ := g.History("input", 2026, 1)
	if len(h) != 1 || h[0].Status != 400 {
		t.Fatalf("history %+v", h)
	}
	if _, ok, _ := g.Cached("input", 2026, 1); ok {
		t.Fatal("failed response treated as cached")
	}
}

func TestThrottleSpacesRequests(t *testing.T) {
	g, srv, clk := setup(t, calendar.Unlock(2026, 1), 5*time.Second)
	ctx := context.Background()
	if _, err := g.Puzzle(ctx, 2026, 1); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := g.Input(ctx, 2026, 1); done <- err }()
	if !clk.BlockUntil(1, 2*time.Second) {
		t.Fatal("second request did not wait for the throttle")
	}
	if n := len(srv.Requests()); n != 1 {
		t.Fatalf("second request sent early (%d requests)", n)
	}
	clk.Advance(5 * time.Second)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	reqs := srv.Requests()
	if gap := reqs[1].At.Sub(reqs[0].At); gap < 5*time.Second {
		t.Fatalf("gap %v", gap)
	}
}

func TestLeaderboardPolledAtMostEvery15Minutes(t *testing.T) {
	g, srv, clk := setup(t, calendar.Unlock(2026, 1), 0)
	ctx := context.Background()
	if _, err := g.Leaderboard(ctx, 2026, srv.LeaderboardID); err != nil {
		t.Fatal(err)
	}
	clk.Advance(14 * time.Minute)
	if _, err := g.Leaderboard(ctx, 2026, srv.LeaderboardID); err != nil {
		t.Fatal(err)
	}
	if n := len(srv.Requests()); n != 1 {
		t.Fatalf("polled %d times within 15 minutes", n)
	}
	clk.Advance(time.Minute)
	if _, err := g.Leaderboard(ctx, 2026, srv.LeaderboardID); err != nil {
		t.Fatal(err)
	}
	if n := len(srv.Requests()); n != 2 {
		t.Fatalf("want a new poll after 15 minutes, got %d requests", n)
	}
	if _, err := g.Leaderboard(ctx, 2026, "../x"); err == nil {
		t.Fatal("invalid id accepted")
	}
	// A failing poll also starts the 15-minute window.
	clk.Advance(15 * time.Minute)
	if _, err := g.Leaderboard(ctx, 2026, "999"); err == nil {
		t.Fatal("unknown board should 404")
	}
	if _, err := g.Leaderboard(ctx, 2026, "999"); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("want ErrTooSoon, got %v", err)
	}
}
