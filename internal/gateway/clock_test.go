package gateway

import (
	"net/http"
	"testing"
	"time"
)

// The wait after unlock follows the measured clock lead, with a margin,
// bounded, and falls back when there is no recent measurement.
func TestFetchDelayFromClockSkew(t *testing.T) {
	dir := t.TempDir()
	g := &Gateway{Cache: Cache{dataDir: dir}}
	now := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	if d := g.FetchDelay(now); d != DelayUnmeasured {
		t.Fatalf("unmeasured: %v", d)
	}
	for _, c := range []struct {
		serverBehind time.Duration // how far the server's Date is behind our clock at arrival
		want         time.Duration
	}{
		{400 * time.Millisecond, 1400 * time.Millisecond},
		{-2 * time.Second, time.Second}, // our clock is behind: just the margin
		{time.Hour, 30 * time.Second},   // bounded
	} {
		h := http.Header{"Date": {now.Add(-c.serverBehind).Truncate(time.Second).Format(http.TimeFormat)}}
		g.noteDate(h, now)
		if d := g.FetchDelay(now); d < c.want || d > c.want+time.Second {
			t.Errorf("server %v behind: delay %v, want about %v", c.serverBehind, d, c.want)
		}
	}
	if d := g.FetchDelay(now.Add(40 * 24 * time.Hour)); d != DelayUnmeasured {
		t.Errorf("stale measurement: %v", d)
	}
	before := g.FetchDelay(now)
	g.testMode = true // test servers run on fake clocks: never measured
	g.noteDate(http.Header{"Date": {now.Format(http.TimeFormat)}}, now)
	if d := g.FetchDelay(now); d != before {
		t.Errorf("a test server's clock was measured: %v, was %v", d, before)
	}
}
