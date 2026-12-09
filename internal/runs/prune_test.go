package runs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// record writes a recording of chunks for run id and dates it at mod.
func record(t *testing.T, root string, year, day int, id string, mod time.Time, chunks ...Chunk) string {
	t.Helper()
	r := NewRecorder(root, year, day, id, OutputCapMaxMiB<<20)
	for _, c := range chunks {
		if c.Stream == "cut" {
			continue
		}
		r.Write(c.Stream, time.Duration(c.AtNS), []byte(c.Data))
	}
	if _, err := r.Close(); err != nil {
		t.Fatal(err)
	}
	p := OutputPath(root, year, day, id)
	for _, c := range chunks {
		if c.Stream == "cut" { // as the recorder writes it at its cap
			f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
			fmt.Fprintf(f, "[%d,\"cut\",\"\"]\n", c.AtNS)
			f.Close()
		}
	}
	os.Chtimes(p, mod, mod)
	return p
}

var trimRe = regexp.MustCompile(`^… (\d+) bytes trimmed \(.*\) …$`)

// A trimmed recording is the original's first and last edge bytes (on
// character boundaries) with one trim line saying how much is missing in
// between; a cut line survives; trimming twice changes nothing; the mtime
// stays.
func TestTrimOutput(t *testing.T) {
	const edge = 1000
	mod := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name   string
		chunks []Chunk
		trim   bool
	}{
		{"small", []Chunk{{1, StreamOut, strings.Repeat("a", 2*edge)}}, false},
		{"one big chunk", []Chunk{{1, StreamErr, strings.Repeat("0123456789", 500)}}, true},
		{"many chunks", func() []Chunk {
			var cs []Chunk
			for i := range 400 {
				cs = append(cs, Chunk{int64(i), []string{StreamOut, StreamErr, StreamBuild}[i%3], fmt.Sprintf("line %03d ±é\n", i)})
			}
			return cs
		}(), true},
		{"multibyte at the edges", []Chunk{{1, StreamOut, strings.Repeat("€", 1500)}}, true},
		{"cut at the end", []Chunk{{1, StreamOut, strings.Repeat("x", 5000)}, {2, "cut", ""}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			p := record(t, root, 2026, 1, "r1", mod, c.chunks...)
			before, _ := ReadOutput(root, 2026, 1, "r1")
			ok, saved, err := TrimOutput(p, edge)
			if err != nil || ok != c.trim {
				t.Fatalf("trimmed %v %v, want %v", ok, err, c.trim)
			}
			after, err := ReadOutput(root, 2026, 1, "r1")
			if err != nil {
				t.Fatal(err)
			}
			if !c.trim {
				if len(after) != len(before) {
					t.Fatal("changed")
				}
				return
			}
			var all, head, tail strings.Builder
			for _, ch := range before {
				all.WriteString(ch.Data)
			}
			marks, dropped, cuts := 0, 0, 0
			for _, ch := range after {
				switch {
				case ch.Stream == StreamTrim:
					marks++
					m := trimRe.FindStringSubmatch(ch.Data)
					if m == nil {
						t.Fatalf("trim line %q", ch.Data)
					}
					dropped, _ = strconv.Atoi(m[1])
				case ch.Stream == "cut":
					cuts++
				case marks == 0:
					head.WriteString(ch.Data)
				default:
					tail.WriteString(ch.Data)
				}
			}
			s := all.String()
			if marks != 1 || head.Len() > edge || head.Len() < edge-3 || tail.Len() > edge || tail.Len() < edge-3 {
				t.Fatalf("marks %d head %d tail %d", marks, head.Len(), tail.Len())
			}
			if !strings.HasPrefix(s, head.String()) || !strings.HasSuffix(s, tail.String()) || head.Len()+dropped+tail.Len() != len(s) {
				t.Fatalf("head/tail not the original's, or %d dropped of %d", dropped, len(s))
			}
			if want := c.chunks[len(c.chunks)-1].Stream == "cut"; want != (cuts == 1) || after[len(after)-1].Stream != before[len(before)-1].Stream {
				t.Fatalf("cut lines %d, last %q", cuts, after[len(after)-1].Stream)
			}
			if st, _ := os.Stat(p); !st.ModTime().Equal(mod) || saved <= 0 {
				t.Fatalf("mtime %v, saved %d", st.ModTime(), saved)
			}
			if ok, _, err := TrimOutput(p, edge); ok || err != nil {
				t.Fatalf("trimmed twice: %v %v", ok, err)
			}
		})
	}
}

// Per year, the newest PruneKeep recordings stay whole whatever their
// day; older ones are trimmed, except one in use (busy) and one written
// to very recently; other years are untouched.
func TestPruneOutputs(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	big := strings.Repeat("y", 3*PruneEdge)
	paths := map[int]string{}
	for i := range PruneKeep + 4 { // i 0 is the newest
		paths[i] = record(t, root, 2026, 1+i%3, fmt.Sprintf("r%02d", i), now.Add(-time.Hour*time.Duration(i+1)), Chunk{1, StreamOut, big})
	}
	other := record(t, root, 2025, 1, "old", now.AddDate(-1, 0, 0), Chunk{1, StreamOut, big})
	recent := record(t, root, 2026, 4, "recent", now.Add(-time.Hour*1000), Chunk{1, StreamOut, big})
	os.Chtimes(recent, now.Add(-time.Minute), now.Add(-time.Minute))
	busy := paths[PruneKeep+3]
	res, err := PruneOutputs(root, 2026, PruneKeep, func(p string) bool { return p == busy }, now)
	if err != nil {
		t.Fatal(err)
	}
	size := func(p string) int64 { st, _ := os.Stat(p); return st.Size() }
	// recent is the newest by mtime, so it pushes r49 out of the newest 50.
	for i, p := range paths {
		trimmed := size(p) < 3*PruneEdge
		if want := i >= PruneKeep-1 && p != busy; trimmed != want {
			t.Errorf("r%02d trimmed %v, want %v", i, trimmed, want)
		}
	}
	if res.Trimmed != 4 || res.Busy != 1 || res.Saved < 4*(PruneEdge-1<<10) {
		t.Fatalf("%+v", res)
	}
	if size(other) < 3*PruneEdge || size(recent) < 3*PruneEdge {
		t.Fatal("another year or the newest was trimmed")
	}
	// Being written right now protects a recording even past the newest 50.
	os.Chtimes(busy, now.Add(-time.Minute), now.Add(-time.Minute))
	all, _ := filepath.Glob(filepath.Join(root, "runs", "2026", "*", "*.out.jsonl"))
	if res, err := PruneOutputs(root, 2026, 0, nil, now); err != nil || res.Busy != 2 || res.Trimmed != len(all)-2-4 {
		t.Fatalf("keep 0: %+v %v (of %d)", res, err, len(all))
	}
	if res, err := PruneYears(root, 0, nil, now); err != nil || res.Trimmed != 1 || res.Busy != 2 || size(other) >= 3*PruneEdge {
		t.Fatalf("all years: %+v %v", res, err)
	}
}
