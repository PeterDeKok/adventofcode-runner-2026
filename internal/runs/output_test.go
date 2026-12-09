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
		for i := 0; i < (20<<20)/len(chunk); i++ {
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
	if OutputMax != 16<<20 {
		t.Fatalf("default %d", OutputMax)
	}
	for mib, want := range map[int]int{0: 16 << 20, 1: 1 << 20, 16: 16 << 20, 64: 64 << 20, 256: 256 << 20, 257: 256 << 20, -3: 1 << 20} {
		if got := OutputCap(mib); got != want {
			t.Errorf("OutputCap(%d) = %d, want %d", mib, got, want)
		}
	}
	for mib, ok := range map[int]bool{0: false, 1: true, 4: true, 65: true, 256: true, 257: false} {
		if err := CheckOutputCap(mib); (err == nil) != ok {
			t.Errorf("CheckOutputCap(%d) = %v", mib, err)
		}
	}
}

// Past the cap, output is still counted per stream (never stored), and the
// moment of the cut is kept: what printing cost, in a line.
func TestRecorderCountsPastItsCap(t *testing.T) {
	r := NewRecorder(t.TempDir(), 2026, 1, "r1", 1<<20)
	r.Write(StreamBuild, 0, []byte("compiling\n"))
	chunk := []byte(strings.Repeat("x", 64<<10))
	for i := 0; i < 100; i++ { // 6.25 MiB on stderr, 1 MiB kept
		r.Write(StreamErr, time.Duration(i)*time.Millisecond, chunk)
	}
	r.Write(StreamOut, time.Second, []byte("42\n"))
	r.Close()
	p := r.Printed()
	if p == nil || p.Err != 100*64<<10 || p.Out != 3 || p.Build != 10 || p.CutAtNS == nil || p.Cap != 1<<20 {
		t.Fatalf("%+v", p)
	}
	if *p.CutAtNS != int64(15*time.Millisecond) { // the build output and 16 chunks cross 1 MiB
		t.Fatalf("cut at %v", time.Duration(*p.CutAtNS))
	}
	rec := Record{Printed: p}
	if got := rec.OutputNote(); got != "output cut at 1 MiB after 15 ms · 6.3 MiB printed" {
		t.Fatalf("%q", got)
	}
	p.More = true
	if got := rec.OutputNote(); !strings.Contains(got, "more than 6.3 MiB printed") {
		t.Fatalf("%q", got)
	}
	// Not cut: nothing to say; nothing printed: nothing counted.
	small := NewRecorder(t.TempDir(), 2026, 1, "r2", 0)
	small.Write(StreamOut, 0, []byte("1\n"))
	if p := small.Printed(); p == nil || p.CutAtNS != nil || (Record{Printed: p}).OutputNote() != "" {
		t.Fatalf("small: %+v", p)
	}
	if NewRecorder(t.TempDir(), 2026, 1, "r3", 0).Printed() != nil {
		t.Fatal("silent run counted")
	}
}

func TestFilesNote(t *testing.T) {
	for _, c := range []struct {
		rec  Record
		want string
	}{
		{Record{}, ""},
		{Record{FilesCut: true}, "some files dropped (over 1000 files or 64 MiB, or links)"},
		{Record{FilesCut: true, FilesDropped: &FilesDropped{Files: 3, Bytes: 3 << 20, Why: []string{"64 MiB limit"}}}, "3 files dropped (64 MiB limit) · 3 MiB"},
		{Record{FilesCut: true, FilesDropped: &FilesDropped{Files: 1, Why: []string{"not regular files"}}}, "1 file dropped (not regular files)"},
	} {
		if got := c.rec.FilesNote(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.rec.FilesDropped, got, c.want)
		}
	}
	for n, want := range map[int64]string{512: "512 B", 1536: "1.5 KiB", 4 << 20: "4 MiB", 2254857830: "2.1 GiB", 150 << 20: "150 MiB"} {
		if got := HumanBytes(n); got != want {
			t.Errorf("HumanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
