package gateway

// Security invariants, written before the gateway:
//   1. The session cookie stays in the gateway: never stored with responses,
//      never sent anywhere but the real host, and the real cookie is never
//      read in test mode.
//   5. Tests never contact adventofcode.com: test mode refuses the real host
//      (and every non-loopback host) before any connection is made.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
)

const realCookie = "REAL-SESSION-COOKIE-53cr3t"

type dialRecorder struct{ dialed []string }

func (d *dialRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	d.dialed = append(d.dialed, r.URL.String())
	return nil, errors.New("network must not be reached")
}

func TestTestModeRefusesRealHost(t *testing.T) {
	for _, base := range []string{
		"https://adventofcode.com",
		"http://adventofcode.com",
		"https://www.adventofcode.com",
		"https://ADVENTOFCODE.COM.",
	} {
		rec := &dialRecorder{}
		g, err := New(Options{
			BaseURL: base, Contact: "x", DataDir: t.TempDir(),
			Clock:     clock.NewFake(calendar.Unlock(2026, 1).Add(time.Hour)),
			Transport: rec,
		})
		if err == nil {
			_, err = g.Puzzle(context.Background(), 2026, 1)
		}
		if !errors.Is(err, ErrRealHostRefused) {
			t.Errorf("%s: want ErrRealHostRefused, got %v", base, err)
		}
		if len(rec.dialed) != 0 {
			t.Errorf("%s: transport reached: %v", base, rec.dialed)
		}
	}
}

func TestTestModeRefusesNonLoopbackHosts(t *testing.T) {
	for _, base := range []string{"https://example.com", "http://10.0.0.1:8080", "http://localhost.evil.test"} {
		_, err := New(Options{BaseURL: base, DataDir: t.TempDir(), Clock: clock.Real{}})
		if !errors.Is(err, ErrTargetRefused) {
			t.Errorf("%s: want ErrTargetRefused, got %v", base, err)
		}
	}
}

func TestTestModeIsForcedUnderGoTest(t *testing.T) {
	// Even asking for real mode explicitly, a test binary stays in test mode.
	if err := checkTarget(mustURL("https://adventofcode.com/2026/day/1"), true); !errors.Is(err, ErrRealHostRefused) {
		t.Fatalf("got %v", err)
	}
	g, err := New(Options{BaseURL: "http://127.0.0.1:1", DataDir: t.TempDir(), Clock: clock.Real{}})
	if err != nil || !g.TestMode() {
		t.Fatalf("test mode not forced: %v", err)
	}
}

func TestRealModeOnlyTalksHTTPSToRealHost(t *testing.T) {
	ok := []string{"https://adventofcode.com/2026/day/1/input"}
	bad := []string{
		"http://adventofcode.com/2026/day/1/input",
		"https://adventofcode.com.evil.test/",
		"https://evil.test/adventofcode.com",
		"https://adventofcode.com:8443/",
		"https://user@adventofcode.com/",
	}
	for _, u := range ok {
		if err := checkTarget(mustURL(u), false); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	for _, u := range bad {
		if err := checkTarget(mustURL(u), false); err == nil {
			t.Errorf("%s allowed in real mode", u)
		}
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://adventofcode.com/2026/day/1", http.StatusFound)
	}))
	defer fake.Close()
	g := newTestGateway(t, fake.URL, clock.NewFake(calendar.Unlock(2026, 1).Add(time.Hour)), nil)
	_, err := g.Puzzle(context.Background(), 2026, 1)
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("want an error for the redirect, got %v", err)
	}
}

func TestRealCookieNeverLeavesTheGatewayInTestMode(t *testing.T) {
	clk := clock.NewFake(calendar.Unlock(2026, 1).Add(time.Hour))
	srv := fakeaoc.New(2026, 2, clk)
	fake := httptest.NewServer(srv)
	defer fake.Close()

	sec := secrets.FileStore{Dir: filepath.Join(t.TempDir(), "secrets")}
	if err := sec.Set(secrets.SessionCookie, realCookie); err != nil {
		t.Fatal(err)
	}
	g := newTestGateway(t, fake.URL, clk, sec)
	ctx := context.Background()
	if _, err := g.Puzzle(ctx, 2026, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.Input(ctx, 2026, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Submit(ctx, 2026, 1, 1, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Leaderboard(ctx, 2026, srv.LeaderboardID); err != nil {
		t.Fatal(err)
	}
	reqs := srv.Requests()
	if len(reqs) != 4 {
		t.Fatalf("want 4 requests, got %d", len(reqs))
	}
	for _, r := range reqs {
		if strings.Contains(r.Cookie, realCookie) {
			t.Fatalf("real cookie sent to the fake server: %s %s", r.Method, r.Path)
		}
		if r.Cookie != "session=test-session" {
			t.Fatalf("unexpected cookie header %q", r.Cookie)
		}
		if !strings.Contains(r.UserAgent, RepoURL) {
			t.Fatalf("User-Agent %q lacks the repo URL", r.UserAgent)
		}
	}
	assertTreeLacks(t, g.dataDir, realCookie, "test-session")
}

func TestNothingIsFetchedBeforeUnlock(t *testing.T) {
	clk := clock.NewFake(calendar.Unlock(2026, 2).Add(-time.Second))
	srv := fakeaoc.New(2026, 3, clk)
	fake := httptest.NewServer(srv)
	defer fake.Close()
	g := newTestGateway(t, fake.URL, clk, nil)
	ctx := context.Background()
	if _, err := g.Puzzle(ctx, 2026, 2); !errors.Is(err, ErrLocked) {
		t.Fatalf("puzzle: want ErrLocked, got %v", err)
	}
	if _, _, err := g.Input(ctx, 2026, 2); !errors.Is(err, ErrLocked) {
		t.Fatalf("input: want ErrLocked, got %v", err)
	}
	if _, err := g.Submit(ctx, 2026, 2, 1, "1"); !errors.Is(err, ErrLocked) {
		t.Fatalf("submit: want ErrLocked, got %v", err)
	}
	if _, err := g.Puzzle(ctx, 2026, 4); err == nil {
		t.Fatal("day outside the year accepted")
	}
	if n := len(srv.Requests()); n != 0 {
		t.Fatalf("%d requests made before unlock", n)
	}
}

// assertTreeLacks fails if any file under dir contains any of the needles.
func assertTreeLacks(t *testing.T, dir string, needles ...string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, n := range needles {
			if strings.Contains(string(b), n) {
				t.Errorf("%s contains %q", p, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func newTestGateway(t *testing.T, base string, clk clock.Clock, sec secrets.Secrets) *Gateway {
	t.Helper()
	g, err := New(Options{
		BaseURL: base, Contact: "tests@invalid", DataDir: t.TempDir(),
		Clock: clk, Secrets: sec,
	})
	if err != nil {
		t.Fatal(err)
	}
	return g
}
