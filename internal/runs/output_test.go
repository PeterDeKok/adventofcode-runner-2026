package runs

import (
	"strings"
	"testing"
	"time"
)

// The recording keeps output up to its cap, then one cut line and nothing
// after; the cap is the recorder's own (profile output_cap).
func TestRecorderStopsAtItsCap(t *testing.T) {
	root := t.TempDir()
	for _, c := range []struct {
		limit, want int
	}{{0, OutputMax}, {1 << 20, 1 << 20}, {6 << 20, 6 << 20}} {
		r := NewRecorder(root, 2026, 1, "r1", c.limit)
		chunk := []byte(strings.Repeat("x", 64<<10))
		for i := 0; i < (8<<20)/len(chunk); i++ {
			r.Write(StreamOut, time.Duration(i), chunk)
		}
		r.Write(StreamErr, time.Hour, []byte("after the cut"))
		if ok, err := r.Close(); !ok || err != nil {
			t.Fatal(ok, err)
		}
		cs, err := ReadOutput(root, 2026, 1, "r1")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, ch := range cs[:len(cs)-1] {
			n += len(ch.Data)
		}
		if n != c.want || cs[len(cs)-1].Stream != "cut" {
			t.Errorf("limit %d: kept %d bytes, last %q; want %d then cut", c.limit, n, cs[len(cs)-1].Stream, c.want)
		}
	}
}

func TestOutputCapSetting(t *testing.T) {
	for mib, want := range map[int]int{0: 4 << 20, 1: 1 << 20, 16: 16 << 20, 64: 64 << 20, 65: 64 << 20, -3: 1 << 20} {
		if got := OutputCap(mib); got != want {
			t.Errorf("OutputCap(%d) = %d, want %d", mib, got, want)
		}
	}
	for mib, ok := range map[int]bool{0: false, 1: true, 4: true, 64: true, 65: false} {
		if err := CheckOutputCap(mib); (err == nil) != ok {
			t.Errorf("CheckOutputCap(%d) = %v", mib, err)
		}
	}
}
