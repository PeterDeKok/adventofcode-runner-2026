package unlock

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// failRig is a watcher for 3 unlocked days whose fake server can be told to
// fail input requests; it counts every request and records input attempts.
type failRig struct {
	clk      *clock.Fake
	dir      string
	url      string
	cal      calendar.Calendar
	fail     atomic.Bool
	requests atomic.Int32
	mu       sync.Mutex
	inputsAt []time.Time
}

func newFailRig(t *testing.T) *failRig {
	r := &failRig{
		clk: clock.NewFake(calendar.Unlock(2026, 3).Add(10 * time.Second)),
		dir: t.TempDir(),
		cal: calendar.Calendar{Days: map[int]int{2026: 3}},
	}
	srv := fakeaoc.New(2026, 3, r.clk)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.requests.Add(1)
		if strings.HasSuffix(req.URL.Path, "/input") {
			r.mu.Lock()
			r.inputsAt = append(r.inputsAt, r.clk.Now())
			r.mu.Unlock()
			if r.fail.Load() {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}
		srv.ServeHTTP(w, req)
	}))
	t.Cleanup(fake.Close)
	r.url = fake.URL
	return r
}

func (r *failRig) watcher(t *testing.T, cookie string) *Watcher {
	gw, err := gateway.New(gateway.Options{BaseURL: r.url, DataDir: r.dir, Clock: r.clk, Calendar: r.cal, TestCookie: cookie})
	if err != nil {
		t.Fatal(err)
	}
	return &Watcher{Year: 2026, Calendar: r.cal, Clock: r.clk, Gateway: gw,
		Inputs: inputs.Store{Root: r.dir}, Submissions: submissions.Log{Root: r.dir}}
}

// tickFor drives Tick for d of fake time, jumping straight to each wake-up.
func (r *failRig) tickFor(w *Watcher, d time.Duration) {
	end := r.clk.Now().Add(d)
	for r.clk.Now().Before(end) {
		next := w.Tick(context.Background())
		if !next.After(r.clk.Now()) {
			next = r.clk.Now().Add(time.Second)
		}
		if next.After(end) {
			next = end
		}
		r.clk.Advance(next.Sub(r.clk.Now()))
	}
}

// Review item 2: an expired cookie used to cost 183 requests an hour with 3
// days unlocked. A rejected cookie now pauses auto-fetch for every day.
func TestExpiredCookiePausesAutoFetch(t *testing.T) {
	r := newFailRig(t)
	w := r.watcher(t, "expired-cookie")
	r.tickFor(w, time.Hour)
	if n := r.requests.Load(); n > 3 {
		t.Fatalf("%d requests in one hour with a rejected cookie; want at most 3", n)
	}
	if _, bad := w.Gateway.AuthRejected(); !bad {
		t.Fatal("rejection not recorded")
	}
	if _, _, err := w.Gateway.Input(context.Background(), 2026, 1); !errors.Is(err, gateway.ErrAuth) {
		t.Fatalf("manual fetch: want ErrAuth, got %v", err)
	}

	// A new cookie (aoc cookie set) resumes without restarting the watcher's
	// process: the rejection belongs to the old cookie only.
	before := r.requests.Load()
	w2 := r.watcher(t, gateway.DefaultTestCookie)
	r.tickFor(w2, 2*time.Minute)
	for d := 1; d <= 3; d++ {
		if _, ok, _ := w2.Inputs.Personal(2026, d); !ok {
			t.Fatalf("day %d input not fetched after the cookie changed", d)
		}
	}
	if _, ok, _ := w2.Gateway.AuthRejection(); ok {
		t.Fatal("successful input fetch did not clear the rejection")
	}
	if n := r.requests.Load() - before; n > 5 { // day 1 input; days 2-3 story + input
		t.Fatalf("%d requests to catch up 3 days", n)
	}
}

// Review item 2: other failures back off per day, exponentially, capped.
func TestFailedFetchesBackOff(t *testing.T) {
	r := newFailRig(t)
	r.fail.Store(true)
	w := r.watcher(t, gateway.DefaultTestCookie)
	r.tickFor(w, time.Hour)
	// Per day: attempts at 0, 1, 3, 7, 15, 31 minutes (then the 30m cap).
	if n := r.requests.Load(); n > 3+3*6 {
		t.Fatalf("%d requests in one hour of failures; want at most %d", n, 3+3*6)
	}
	r.mu.Lock()
	var day1 []time.Time
	for i, at := range r.inputsAt {
		if i%3 == 0 { // days are tried in order within each tick
			day1 = append(day1, at)
		}
	}
	r.mu.Unlock()
	for i := 2; i < len(day1); i++ {
		if gap, prev := day1[i].Sub(day1[i-1]), day1[i-1].Sub(day1[i-2]); gap < prev {
			t.Fatalf("retry gaps shrank: %v then %v", prev, gap)
		}
	}
	r.tickFor(w, 3*time.Hour)
	if n := r.requests.Load(); n > 3+3*12 {
		t.Fatalf("%d requests in four hours; the cap is not holding", n)
	}

	// Recovery: the next retry succeeds and resets the backoff.
	r.fail.Store(false)
	r.tickFor(w, 31*time.Minute)
	for d := 1; d <= 3; d++ {
		if _, ok, _ := w.Inputs.Personal(2026, d); !ok {
			t.Fatalf("day %d not fetched after recovery", d)
		}
	}
	if len(w.fails) != 0 || len(w.retryAt) != 0 {
		t.Fatalf("backoff not reset: %v %v", w.fails, w.retryAt)
	}
}

func TestBackoffSchedule(t *testing.T) {
	w := &Watcher{}
	w.defaults()
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute}
	for i, d := range want {
		if got := w.backoff(i + 1); got != d {
			t.Fatalf("backoff(%d) = %v, want %v", i+1, got, d)
		}
	}
}
