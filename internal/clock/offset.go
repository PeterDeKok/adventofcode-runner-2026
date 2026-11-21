package clock

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Offset is the wall clock shifted by a fixed amount. Used by the dev fake
// server and AOC_FAKE_NOW to rehearse unlocks without waiting for December.
type Offset struct{ By time.Duration }

func (o Offset) Now() time.Time                         { return time.Now().Add(o.By) }
func (o Offset) After(d time.Duration) <-chan time.Time { return time.After(d) }

// ParseFakeNow parses "TIME" or "TIME@UNIX": the fake time TIME (RFC 3339)
// corresponded to the real Unix time UNIX. Without an anchor, TIME is "now" at
// process start; with one, separate processes agree on the fake time.
func ParseFakeNow(s string) (Offset, string, error) {
	ts, anchor, anchored := strings.Cut(s, "@")
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return Offset{}, "", err
	}
	real := time.Now()
	if anchored {
		sec, err := strconv.ParseInt(anchor, 10, 64)
		if err != nil {
			return Offset{}, "", fmt.Errorf("anchor %q: %w", anchor, err)
		}
		real = time.Unix(sec, 0)
	}
	return Offset{By: t.Sub(real)}, fmt.Sprintf("%s@%d", t.Format(time.RFC3339), real.Unix()), nil
}
