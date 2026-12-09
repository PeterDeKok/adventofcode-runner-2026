package runs

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"
)

// Pruning old recordings: per year, the newest PruneKeep recordings (by
// when they were written) stay whole, and so do the recordings of each
// part's latest run and latest correct run; every other one keeps its first and last PruneEdge
// bytes of output with a trim line between them. The daemon does it in the
// background (hourly), aoc runs prune by hand.
const (
	PruneKeep = 50
	PruneEdge = 1 << 20
	// StreamTrim marks where a pruned recording left output out; its data
	// says how much ("… 1234 bytes trimmed …").
	StreamTrim = "trim"
	// pruneQuiet: a recording written to this recently may still be
	// recording; it is left alone whatever its rank.
	pruneQuiet = 10 * time.Minute
)

// PruneResult says what a prune did.
type PruneResult struct {
	Trimmed int   // recordings trimmed now
	Saved   int64 // bytes of file freed
	Busy    int   // left alone: being viewed or still recording
	Latest  int   // left whole past the newest keep: its part's latest run
	Correct int   // left whole past the newest keep: its part's latest correct run (when that is not the latest run)
}

// PruneOutputs trims the year's recordings past the newest keep (per
// year), except two per (day, part): the recording of its latest run (the
// run log's newest record of that part, whatever its verdict, input,
// solution or variant: profile and cancelled runs count) and of its latest
// correct run (the newest record with verdict Correct). A recording no
// record names (build-only, orphaned) follows the plain newest-keep rule;
// one in a day whose run log can't be read is left alone. busy, when set,
// reports recordings in use (a dashboard viewing one): never trimmed, so a
// reader's offsets stay valid. The mtime of a
// trimmed file is kept, so trimming never makes a recording "newer".
func PruneOutputs(root string, year, keep int, busy func(path string) bool, now time.Time) (PruneResult, error) {
	var res PruneResult
	paths, err := filepath.Glob(filepath.Join(root, "runs", strconv.Itoa(year), "d[0-9][0-9]", "*.out.jsonl"))
	if err != nil {
		return res, err
	}
	type rec struct {
		path string
		mod  time.Time
		size int64
	}
	var all []rec
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		all = append(all, rec{p, st.ModTime(), st.Size()})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].mod.Equal(all[j].mod) {
			return all[i].mod.After(all[j].mod)
		}
		return all[i].path > all[j].path
	})
	kept, readable, err := keptRecordings(root, year)
	var errs []error
	if err != nil {
		errs = append(errs, err)
	}
	for i, r := range all {
		if i < keep || r.size <= 2*PruneEdge {
			continue // newest, or small enough already (file bytes >= output bytes)
		}
		if !readable[filepath.Base(filepath.Dir(r.path))] {
			continue // which run of that day is latest is unknown
		}
		switch kept[r.path] {
		case keptLatest:
			res.Latest++
			continue
		case keptCorrect:
			res.Correct++
			continue
		}
		if now.Sub(r.mod) < pruneQuiet || (busy != nil && busy(r.path)) {
			res.Busy++
			continue
		}
		ok, saved, err := TrimOutput(r.path, PruneEdge)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			res.Trimmed++
			res.Saved += saved
		}
	}
	return res, errors.Join(errs...)
}

// PruneYears runs PruneOutputs for every year with recordings.
func PruneYears(root string, keep int, busy func(path string) bool, now time.Time) (PruneResult, error) {
	var total PruneResult
	dirs, err := os.ReadDir(filepath.Join(root, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return total, nil
	}
	if err != nil {
		return total, err
	}
	var errs []error
	for _, d := range dirs {
		y, err := strconv.Atoi(d.Name())
		if err != nil || !d.IsDir() {
			continue
		}
		r, err := PruneOutputs(root, y, keep, busy, now)
		total.Trimmed += r.Trimmed
		total.Saved += r.Saved
		total.Busy += r.Busy
		total.Latest += r.Latest
		total.Correct += r.Correct
		if err != nil {
			errs = append(errs, err)
		}
	}
	return total, errors.Join(errs...)
}

// Why keptRecordings keeps a recording whole.
const (
	keptLatest  = 1 // its part's latest run
	keptCorrect = 2 // its part's latest correct run, not also the latest
)

// keptRecordings maps the recording path of each (day, part)'s latest run
// and latest correct run in the year's run logs (the newest At; on a tie
// the later record) to why it is kept, and lists the day directories (dDD)
// whose run log could be read (a missing log is read: no records, so every
// recording there is orphaned).
func keptRecordings(root string, year int) (kept map[string]int, readable map[string]bool, err error) {
	kept, readable = map[string]int{}, map[string]bool{}
	var errs []error
	for day := 1; day <= 25; day++ {
		recs, _, err := Log{Root: root}.Read(year, day)
		if err != nil {
			errs = append(errs, fmt.Errorf("day %d run log: %w", day, err))
			continue
		}
		readable[fmt.Sprintf("d%02d", day)] = true
		latest, correct := map[int]Record{}, map[int]Record{}
		newer := func(m map[int]Record, r Record) { // oldest first, so a later record wins a tie
			if n, ok := m[r.Part]; !ok || !r.At.Before(n.At) {
				m[r.Part] = r
			}
		}
		for _, r := range recs {
			newer(latest, r)
			if r.Verdict == Correct {
				newer(correct, r)
			}
		}
		for _, r := range correct {
			if r.ID != "" {
				kept[OutputPath(root, year, day, r.ID)] = keptCorrect
			}
		}
		for _, r := range latest { // the latest wins when it is also correct
			if r.ID != "" {
				kept[OutputPath(root, year, day, r.ID)] = keptLatest
			}
		}
	}
	return kept, readable, errors.Join(errs...)
}

// outLine is one decoded recording line.
type outLine struct {
	at     int64
	stream string
	data   string
}

func decodeOutLine(l []byte) (outLine, bool) {
	var a []json.RawMessage
	var o outLine
	if json.Unmarshal(l, &a) != nil || len(a) != 3 {
		return o, false
	}
	if json.Unmarshal(a[0], &o.at) != nil || json.Unmarshal(a[1], &o.stream) != nil || json.Unmarshal(a[2], &o.data) != nil {
		return o, false
	}
	return o, true
}

func encodeOutLine(o outLine) []byte {
	b, _ := json.Marshal([]any{o.at, o.stream, o.data})
	return append(b, '\n')
}

// readLines calls f for each line of r (without its newline); a line may
// be any length.
func readLines(r *bufio.Reader, f func(l []byte) error) error {
	for {
		l, err := r.ReadBytes('\n')
		if len(l) > 0 {
			if ferr := f(trimNL(l)); ferr != nil {
				return ferr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func trimNL(l []byte) []byte {
	if n := len(l); n > 0 && l[n-1] == '\n' {
		return l[:n-1]
	}
	return l
}

// TrimOutput keeps a recording's first and last edge bytes of output with
// a trim line between them (in two streaming passes: nothing is held
// whole). false when there was nothing to trim (small enough, or trimmed
// already); saved is the file bytes freed. The file is replaced
// atomically and keeps its mtime.
func TrimOutput(path string, edge int) (bool, int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return false, 0, err
	}
	f, err := os.Open(path)
	if err != nil {
		return false, 0, err
	}
	defer f.Close()
	// Pass 1: how much output there is, and whether it was trimmed before.
	var total int64
	trimmed := false
	first := true
	err = readLines(bufio.NewReaderSize(f, 64<<10), func(l []byte) error {
		if first {
			first = false
			return nil
		}
		if o, ok := decodeOutLine(l); ok {
			total += int64(len(o.data))
			trimmed = trimmed || o.stream == StreamTrim
		}
		return nil
	})
	if err != nil {
		return false, 0, fmt.Errorf("prune %s: %w", path, err)
	}
	if trimmed || total <= 2*int64(edge) {
		return false, 0, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".prune-*")
	if err != nil {
		return false, 0, err
	}
	defer os.Remove(tmp.Name())
	w := bufio.NewWriterSize(tmp, 64<<10)
	// Pass 2: the header, the head up to edge, the trim line, the tail from
	// total-edge. Cuts fall on character boundaries; a cut line (the
	// recording's own cap) is kept wherever it is.
	head, tailFrom := int64(edge), total-int64(edge)
	var pos, headKept int64
	marked := false
	mark := func(at, tailStart int64) {
		if !marked {
			w.Write(encodeOutLine(outLine{at, StreamTrim, trimNote(tailStart - headKept)}))
			marked = true
		}
	}
	put := func(o outLine, d string) {
		if d != "" {
			o.data = d
			w.Write(encodeOutLine(o))
		}
	}
	first = true
	err = readLines(bufio.NewReaderSize(f, 64<<10), func(l []byte) error {
		if first {
			first = false
			w.Write(append(l, '\n'))
			return nil
		}
		o, ok := decodeOutLine(l)
		if !ok {
			return nil // a torn line
		}
		d := o.data
		start, end := pos, pos+int64(len(d))
		pos = end
		if d == "" { // a cut line: kept where it is
			switch {
			case marked || start >= tailFrom:
				mark(o.at, start)
				w.Write(encodeOutLine(o))
			case start <= headKept || o.stream == "cut":
				w.Write(encodeOutLine(o))
			}
			return nil
		}
		if start < head {
			k := len(d)
			if end > head {
				k = runeCut(d, int(head-start), false)
			}
			put(o, d[:k])
			headKept = start + int64(k)
		}
		if end > tailFrom {
			k := 0
			if start < tailFrom {
				k = runeCut(d, int(tailFrom-start), true)
			}
			mark(o.at, start+int64(k))
			put(o, d[k:])
		}
		return nil
	})
	if err != nil {
		tmp.Close()
		return false, 0, fmt.Errorf("prune %s: %w", path, err)
	}
	if err := errors.Join(w.Flush(), tmp.Chmod(st.Mode().Perm()), tmp.Close()); err != nil {
		return false, 0, err
	}
	nst, err := os.Stat(tmp.Name())
	if err != nil {
		return false, 0, err
	}
	if err := os.Chtimes(tmp.Name(), st.ModTime(), st.ModTime()); err != nil {
		return false, 0, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return false, 0, err
	}
	return true, st.Size() - nst.Size(), nil
}

// trimNote is a trim line's text.
func trimNote(n int64) string {
	return fmt.Sprintf("… %d bytes trimmed (%s) …", n, HumanBytes(n))
}

// runeCut moves byte offset k of s to a character boundary: down, or up
// when up is set.
func runeCut(s string, k int, up bool) int {
	k = min(max(k, 0), len(s))
	for k > 0 && k < len(s) && !utf8.RuneStart(s[k]) {
		if up {
			k++
		} else {
			k--
		}
	}
	return k
}
