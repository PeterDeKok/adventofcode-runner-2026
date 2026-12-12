package server

import (
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// Part 1 accepted, but its part 2 story never fetched (the re-fetch was cut
// short, as when the page was refreshed while the gateway spaced it out):
// opening the day queues it, once.
func TestDayViewFetchesAMissingPart2Story(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 1).Add(time.Minute))
	var res commandResponse
	r.api("POST", "/api/command", map[string]string{"line": "fetch 1"}, &res)
	if res.Code != 0 {
		t.Fatalf("fetch: %+v", res)
	}
	var dv dayView
	r.api("GET", "/api/day/1", nil, &dv)
	if len(dv.Articles) != 1 || dv.Fetch != nil {
		t.Fatalf("before: %d articles, fetch %+v", len(dv.Articles), dv.Fetch)
	}

	r.clk.Advance(time.Minute)
	r.fake.Solve(gateway.DefaultTestCookie, 1, 1)
	r.s.App.Submissions.Append(submissions.Record{Year: 2026, Day: 1, Part: 1, Answer: "x", Outcome: submissions.Accepted, At: r.clk.Now()})
	before := len(r.fake.Requests())
	r.api("GET", "/api/day/1", nil, &dv)
	if dv.Fetch == nil {
		t.Fatal("opening the day did not queue the part 2 story")
	}
	dv = r.waitFor(1, func(dv dayView) bool { return len(dv.Articles) == 2 && dv.Fetch == nil })

	// Fetched once: opening the day again asks nothing more.
	n := len(r.fake.Requests())
	if n != before+1 {
		t.Fatalf("%d requests for the part 2 story, want 1", n-before)
	}
	// The view queues in the request itself: a fetch it queued is in the
	// queue or, done already, among the fake's requests by the time it
	// answers, so nothing has to be waited for.
	r.api("GET", "/api/day/1", nil, &dv)
	r.s.fetches.mu.Lock()
	queued := len(r.s.fetches.order)
	r.s.fetches.mu.Unlock()
	if len(r.fake.Requests()) != n || dv.Fetch != nil || queued != 0 {
		t.Fatalf("asked again: %d requests, fetch %+v, %d queued", len(r.fake.Requests())-n, dv.Fetch, queued)
	}
}
