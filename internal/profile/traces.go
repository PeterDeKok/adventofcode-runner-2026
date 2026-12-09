package profile

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Trace is one call stack and its value: CPU nanoseconds, allocated
// objects or bytes, depending on the profile. Frames go from the root
// (runtime.main) to the leaf, inlined frames included as frames of their
// own (without go tool pprof's "(inline)" mark).
type Trace struct {
	Frames []string
	Value  int64
}

// Traces is a parsed `go tool pprof -traces` output.
type Traces struct {
	Type   string // cpu, alloc_objects, alloc_space
	Total  int64  // CPU: the header's total samples (ns); else the sum of the values
	Traces []Trace
}

// ParseTraces reads `go tool pprof -symbolize=none -traces` output, with
// -unit=ns for a CPU profile and -unit=B for alloc_space (so every value
// is a plain number with a unit suffix). Stacks that differ only in
// addresses (pprof prints them separately) are merged.
func ParseTraces(r io.Reader) (*Traces, error) {
	t := &Traces{}
	idx := map[string]int{}
	var cur *Trace
	var sum int64
	flush := func() {
		if cur == nil || len(cur.Frames) == 0 {
			cur = nil
			return
		}
		// pprof prints the leaf first.
		for i, j := 0, len(cur.Frames)-1; i < j; i, j = i+1, j-1 {
			cur.Frames[i], cur.Frames[j] = cur.Frames[j], cur.Frames[i]
		}
		k := strings.Join(cur.Frames, "\x00")
		if i, ok := idx[k]; ok {
			t.Traces[i].Value += cur.Value
		} else {
			idx[k] = len(t.Traces)
			t.Traces = append(t.Traces, *cur)
		}
		sum += cur.Value
		cur = nil
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	inBody := false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \r")
		if strings.HasPrefix(line, "-----------+") {
			flush()
			inBody = true
			cur = &Trace{}
			continue
		}
		if !inBody {
			if v, ok := strings.CutPrefix(line, "Type: "); ok {
				t.Type = strings.TrimSpace(v)
			}
			if _, rest, ok := strings.Cut(line, "Total samples = "); ok {
				f := strings.Fields(rest)
				if len(f) > 0 {
					if n, err := parseValue(f[0]); err == nil {
						t.Total = n
					}
				}
			}
			continue
		}
		if cur == nil || strings.TrimSpace(line) == "" {
			continue
		}
		lead := len(line) - len(strings.TrimLeft(line, " "))
		if lead > 10 { // a further frame of the stack
			cur.Frames = append(cur.Frames, frameName(line))
			continue
		}
		f := strings.Fields(line)
		if strings.HasSuffix(f[0], ":") {
			continue // a label line ("bytes:  12kB")
		}
		v, err := parseValue(f[0])
		if err != nil {
			return nil, fmt.Errorf("pprof traces: %q: %w", line, err)
		}
		cur.Value += v
		cur.Frames = append(cur.Frames, frameName(strings.TrimSpace(line)[len(f[0]):]))
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	flush()
	if t.Total == 0 {
		t.Total = sum
	}
	return t, nil
}

func frameName(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSpace(strings.TrimSuffix(s, "(inline)"))
}

// parseValue reads a pprof value: a number with an optional unit (ns, B),
// which -unit keeps to one per profile.
func parseValue(s string) (int64, error) {
	s = strings.TrimSuffix(strings.TrimSuffix(s, "ns"), "B")
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return int64(f), nil
}
