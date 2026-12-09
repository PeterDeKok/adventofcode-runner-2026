package runs

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// viewOf is a view's text built the simple way, from the whole recording.
func viewOf(t *testing.T, root, view string) string {
	t.Helper()
	cs, err := ReadOutput(root, 2026, 1, "r1")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, c := range cs {
		switch {
		case c.Stream == StreamTrim:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
				b.WriteString("\n")
			}
			b.WriteString(c.Data + "\n")
		case strings.Contains(" "+strings.Join(OutputViews[view], " ")+" ", " "+c.Stream+" "):
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// Pages of a view put together are the view's text; each holds whole
// lines (a line longer than OutputPageMax in pieces); line numbers add
// up; the counts describe the recording.
func TestOutputPages(t *testing.T) {
	root := t.TempDir()
	var cs []Chunk
	for i := range 30000 { // ~1 MiB of log lines over both streams
		s := StreamErr
		if i%4 == 0 {
			s = StreamOut
		}
		cs = append(cs, Chunk{int64(i), s, fmt.Sprintf("\x1b[32mline %05d\x1b[0m of the log ±\n", i)})
	}
	cs = append(cs, Chunk{1, StreamBuild, "compiling\n"})
	cs = append(cs, Chunk{2, StreamOut, strings.Repeat("ab", OutputPageMax+300)}) // 2 MiB and more, no newline
	cs = append(cs, Chunk{3, StreamErr, "after\n"})
	cs = append(cs, Chunk{4, StreamTrim, "… 12345 bytes trimmed (12.1 KiB) …"})
	cs = append(cs, Chunk{5, StreamErr, "the end\nno newline"})
	p := record(t, root, 2026, 1, "r1", time.Now(), cs...)

	for _, view := range []string{"all", "out", "err", "build"} {
		t.Run(view, func(t *testing.T) {
			want := viewOf(t, root, view)
			idx, err := IndexOutput(p, view)
			if err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			lines := 0
			for k, pg := range idx.Pages {
				text, err := ReadOutputPage(p, view, idx, k)
				if err != nil {
					t.Fatal(err)
				}
				if len(text) != pg.Bytes || pg.Bytes > OutputPageMax || lineCount(text) != pg.Lines || len(PageLines(text)) != pg.Lines {
					t.Fatalf("page %d: %d bytes (index %d), %d lines (index %d)", k, len(text), pg.Bytes, lineCount(text), pg.Lines)
				}
				if k < len(idx.Pages)-1 && !strings.HasSuffix(text, "\n") && pg.Bytes != OutputPageMax {
					t.Fatalf("page %d ends mid-line at %d bytes", k, pg.Bytes)
				}
				if idx.FirstLine(k) != lines {
					t.Fatalf("page %d first line %d, want %d", k, idx.FirstLine(k), lines)
				}
				lines += pg.Lines
				got.WriteString(text)
			}
			if got.String() != want || idx.Bytes != int64(len(want)) || idx.Lines != lines {
				t.Fatalf("pages give %d bytes, want %d (index %d); lines %d/%d", got.Len(), len(want), idx.Bytes, idx.Lines, lines)
			}
			if view == "all" && (len(idx.Pages) < 4 || !strings.Contains(want, "\n… 12345 bytes trimmed (12.1 KiB) …\n")) {
				t.Fatalf("%d pages; trim line in its own line: %v", len(idx.Pages), strings.Contains(want, "\n… 12345"))
			}
			if idx.Trimmed != 12345 || idx.Writes != 30003 || idx.Cut {
				t.Fatalf("trimmed %d writes %d cut %v", idx.Trimmed, idx.Writes, idx.Cut)
			}
		})
	}
}

// Search finds lines after (or before) a line, colours left out, ignoring
// case unless the query has capitals, across pages; -1 past the last.
func TestSearchOutput(t *testing.T) {
	root := t.TempDir()
	var cs []Chunk
	for i := range 40000 {
		cs = append(cs, Chunk{int64(i), StreamErr, fmt.Sprintf("row %05d \x1b[1m%s\x1b[0m\n", i, map[bool]string{true: "Needle", false: "hay"}[i%9973 == 5])})
	}
	p := record(t, root, 2026, 1, "r1", time.Now(), cs...)
	idx, err := IndexOutput(p, "all")
	if err != nil || len(idx.Pages) < 2 {
		t.Fatalf("%v %d pages", err, len(idx.Pages))
	}
	for _, c := range []struct {
		q    string
		from int
		back bool
		want int
	}{
		{"needle", -1, false, 5}, {"needle", 5, false, 9978}, {"Needle", 9978, false, 19951},
		{"NEEDLE", -1, false, -1}, {"needle", 39999, false, -1}, {"needle", 39999, true, 39897},
		{"needle", 9978, true, 5}, {"needle", 5, true, -1}, {"1mNeedle", -1, false, -1},
		{"row 39999 hay", -1, false, 39999}, {"", 0, false, -1},
	} {
		got, err := SearchOutput(p, "all", idx, c.q, c.from, c.back)
		if err != nil || got != c.want {
			t.Errorf("search %q from %d back %v: %d %v, want %d", c.q, c.from, c.back, got, err, c.want)
		}
	}
}

// The cache gives the same index while the file is unchanged, and a new
// one once it changes (pruned, rewritten).
func TestOutputIndexCache(t *testing.T) {
	root := t.TempDir()
	p := record(t, root, 2026, 1, "r1", time.Now().Add(-time.Hour), Chunk{1, StreamOut, "one\n"})
	var c OutputIndexes
	a, err := c.Get(p, "all")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := c.Get(p, "all"); b != a {
		t.Fatal("not cached")
	}
	record(t, root, 2026, 1, "r1", time.Now(), Chunk{1, StreamOut, "one\ntwo\n"})
	if b, _ := c.Get(p, "all"); b == a || b.Lines != 2 {
		t.Fatalf("stale: %+v", b)
	}
	if _, err := c.Get(p+"x", "all"); !os.IsNotExist(err) {
		t.Fatalf("missing: %v", err)
	}
}

// What indexing, a page and a search cost on a recording at the cap
// (256 MiB of coloured log lines in 32 KiB writes, as a pipe delivers
// them): go test -run x -bench Pages ./internal/runs (not in make test).
func BenchmarkOutputPages(b *testing.B) {
	root := b.TempDir()
	r := NewRecorder(root, 2026, 1, "r1", OutputCapMaxMiB<<20)
	var w strings.Builder
	for i := 0; w.Len() < 32<<10; i++ {
		fmt.Fprintf(&w, "\x1b[2m%06d\x1b[0m step %d of the search, frontier %d\n", i, i*7, i%977)
	}
	chunk := []byte(w.String())
	for n := 0; n < OutputCapMaxMiB<<20; n += len(chunk) {
		r.Write(StreamErr, time.Duration(n), chunk)
	}
	r.Close()
	p := OutputPath(root, 2026, 1, "r1")
	b.ResetTimer()
	for range b.N {
		start := time.Now()
		idx, err := IndexOutput(p, "all")
		if err != nil {
			b.Fatal(err)
		}
		indexed := time.Since(start)
		start = time.Now()
		if _, err := ReadOutputPage(p, "all", idx, len(idx.Pages)/2); err != nil {
			b.Fatal(err)
		}
		paged := time.Since(start)
		start = time.Now()
		if _, err := SearchOutput(p, "all", idx, "not there", -1, false); err != nil {
			b.Fatal(err)
		}
		b.Logf("%d lines, %d pages: index %v, a page %v, a search through all %v", idx.Lines, len(idx.Pages), indexed, paged, time.Since(start))
	}
}
