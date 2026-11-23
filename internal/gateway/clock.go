package gateway

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// How far this machine's clock runs ahead of adventofcode.com, from the
// Date header of its responses: the unlock watcher waits that long (plus a
// margin) after unlock, so it never asks before the puzzle is out.

// ClockSchema is the current clock-skew file schema.
const ClockSchema = 1

// ClockSkew is the last measurement.
type ClockSkew struct {
	Schema  int       `json:"schema" doc:"format version"`
	AheadNS int64     `json:"ahead_ns" doc:"local clock minus adventofcode.com's (Date header, whole seconds: up to 1 s too high), at the response's arrival"`
	At      time.Time `json:"at" doc:"when it was measured"`
}

func init() {
	formats.Register(formats.Format{
		Name: "clock-skew", Path: "clock.json", Encoding: "JSON", Schema: ClockSchema,
		Doc:     "How far this machine's clock runs ahead of adventofcode.com, measured from its responses' Date header; the unlock watcher waits that much plus a margin after unlock.",
		Example: ClockSkew{},
	})
}

const (
	// DelayMargin is added to the measured skew.
	DelayMargin = time.Second
	// DelayUnmeasured is the wait without a recent measurement.
	DelayUnmeasured = 3 * time.Second
	maxDelay        = 30 * time.Second
	skewFresh       = 30 * 24 * time.Hour
)

func (g Cache) clockPath() string { return filepath.Join(g.dataDir, "clock.json") }

// noteDate records the skew from a real response's Date header.
func (g *Gateway) noteDate(h http.Header, arrived time.Time) {
	if g.testMode {
		return // test servers run on fake clocks
	}
	d, err := http.ParseTime(h.Get("Date"))
	if err != nil {
		return
	}
	b, _ := json.Marshal(ClockSkew{Schema: ClockSchema, AheadNS: int64(arrived.Sub(d)), At: arrived.UTC()})
	store.WriteFileAtomic(g.clockPath(), b)
}

// FetchDelay is how long after unlock to wait before fetching: the measured
// lead of this clock over adventofcode.com plus DelayMargin (at least the
// margin, at most 30 s), else DelayUnmeasured.
func (g Cache) FetchDelay(now time.Time) time.Duration {
	c, ok := g.skew(now)
	if !ok {
		return DelayUnmeasured
	}
	return min(maxDelay, DelayMargin+max(0, time.Duration(c.AheadNS)))
}

// ClockMeasured reports whether FetchDelay has a recent measurement to go
// by (else it waits DelayUnmeasured; the pre-unlock check says so).
func (g Cache) ClockMeasured(now time.Time) bool {
	_, ok := g.skew(now)
	return ok
}

func (g Cache) skew(now time.Time) (ClockSkew, bool) {
	var c ClockSkew
	b, err := os.ReadFile(g.clockPath())
	if err != nil || json.Unmarshal(b, &c) != nil || c.Schema != ClockSchema || now.Sub(c.At) > skewFresh {
		return ClockSkew{}, false
	}
	return c, true
}
