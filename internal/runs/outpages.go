package runs

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// Reading a recording in pages, for a viewer that shows a few screens of
// it at a time (the dashboard's output views): an index of the text of one
// view (OutputIndex), then pages of it by number, and search, each reading
// only what it needs from the file. Memory stays at a page or two whatever
// the recording's size.
//
// A view's text is what its streams printed, in order; a trim line
// (pruned) is a line of its own; cut lines add nothing. Pages hold whole
// lines of about OutputPageBytes; a line longer than OutputPageMax is
// shown in pieces of that size (a page boundary counts as a line end).

// OutputPageBytes is the size pages aim at; OutputPageMax the most a page
// holds without a newline.
const (
	OutputPageBytes = 256 << 10
	OutputPageMax   = 1 << 20
)

// OutputViews are the views a recording is read in: stdout and stderr
// together, each alone, and the build's output.
var OutputViews = map[string][]string{
	"all":   {StreamOut, StreamErr},
	"out":   {StreamOut},
	"err":   {StreamErr},
	"build": {StreamBuild},
}

// OutputPage is where one page of a view starts and what it holds.
type OutputPage struct {
	Off   int64 // file offset of the recording line the page starts in
	Skip  int   // bytes of that line's text before the page
	NL    bool  // the view's text before the line at Off ends in a newline (or is empty)
	Lines int   // lines in the page
	Bytes int   // text bytes in the page
}

// OutputIndex describes one view of a recording.
type OutputIndex struct {
	Pages    []OutputPage
	Lines    int   // lines in the view
	Bytes    int64 // text bytes in the view
	Recorded int64 // output bytes recorded, every stream (the cap counts these)
	Cut      bool  // recording stopped at its cap
	Trimmed  int64 // bytes pruning left out
	Writes   int   // stdout and stderr writes (a replay needs two or more)
	size     int64
	mod      time.Time
}

// viewText turns recording lines into a view's text, one line at a time.
type viewText struct {
	streams []string
	nl      bool // the text so far ends in a newline, or is empty
}

func (v *viewText) piece(o outLine) string {
	switch {
	case o.stream == StreamTrim:
		s := o.data + "\n"
		if !v.nl {
			s = "\n" + s
		}
		v.nl = true
		return s
	case o.data == "":
		return ""
	}
	for _, s := range v.streams {
		if s == o.stream {
			v.nl = o.data[len(o.data)-1] == '\n'
			return o.data
		}
	}
	return ""
}

// lineCount is the lines of a page's text: its newlines, and one more for
// an unended last line.
func lineCount(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && s[len(s)-1] != '\n' {
		n++
	}
	return n
}

// scanRecording calls f with each recording line's file offset and
// content, after checking the header.
func scanRecording(path string, from int64, f func(off int64, o outLine) bool) error {
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	r := bufio.NewReaderSize(fh, 64<<10)
	off := int64(0)
	if from > 0 {
		if _, err := fh.Seek(from, io.SeekStart); err != nil {
			return err
		}
		off = from
	} else {
		h, err := r.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return err
		}
		off += int64(len(h))
	}
	for {
		l, err := r.ReadBytes('\n')
		if len(l) > 0 {
			if o, ok := decodeOutLine(trimNL(l)); ok {
				if !f(off, o) {
					return nil
				}
			}
			off += int64(len(l))
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// IndexOutput reads a recording once and indexes one view of it.
func IndexOutput(path, view string) (*OutputIndex, error) {
	streams, ok := OutputViews[view]
	if !ok {
		return nil, fmt.Errorf("no output view %q", view)
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	idx := &OutputIndex{size: st.Size(), mod: st.ModTime()}
	vt := viewText{streams: streams, nl: true}
	var cur OutputPage
	started, nls, last := false, 0, byte('\n')
	finish := func() {
		cur.Lines = nls
		if last != '\n' {
			cur.Lines++
		}
		idx.Pages = append(idx.Pages, cur)
		idx.Lines += cur.Lines
		started, nls = false, 0
	}
	err = scanRecording(path, 0, func(off int64, o outLine) bool {
		switch o.stream {
		case "cut":
			idx.Cut = true
		case StreamTrim:
			var n int64
			fmt.Sscanf(o.data, "… %d bytes", &n)
			idx.Trimmed += n
		case StreamOut, StreamErr:
			idx.Writes++
			idx.Recorded += int64(len(o.data))
		default:
			idx.Recorded += int64(len(o.data))
		}
		before := vt.nl
		p := vt.piece(o)
		idx.Bytes += int64(len(p))
		for base := 0; base < len(p); {
			if !started {
				cur, started = OutputPage{Off: off, Skip: base, NL: before}, true
			}
			rest := p[base:]
			var take int
			closing := false
			if cur.Bytes < OutputPageBytes {
				take = min(len(rest), OutputPageBytes-cur.Bytes)
			} else if i := strings.IndexByte(rest, '\n'); i >= 0 && cur.Bytes+i+1 <= OutputPageMax {
				take, closing = i+1, true
			} else {
				take = min(len(rest), OutputPageMax-cur.Bytes)
				closing = cur.Bytes+take == OutputPageMax
			}
			nls += strings.Count(rest[:take], "\n")
			last = rest[take-1]
			cur.Bytes += take
			base += take
			if closing {
				finish()
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if started {
		finish()
	}
	return idx, nil
}

// ReadOutputPage returns page k of a view's text.
func ReadOutputPage(path, view string, idx *OutputIndex, k int) (string, error) {
	if k < 0 || k >= len(idx.Pages) {
		return "", fmt.Errorf("no page %d (of %d)", k, len(idx.Pages))
	}
	pg := idx.Pages[k]
	vt := viewText{streams: OutputViews[view], nl: pg.NL}
	var b strings.Builder
	b.Grow(pg.Bytes)
	skip := pg.Skip
	err := scanRecording(path, pg.Off, func(_ int64, o outLine) bool {
		p := vt.piece(o)
		if skip > 0 {
			p = p[min(skip, len(p)):]
			skip = 0
		}
		b.WriteString(p[:min(len(p), pg.Bytes-b.Len())])
		return b.Len() < pg.Bytes
	})
	return b.String(), err
}

// Version names the file the index describes (size and mtime): a page or
// search asked for by an older version is of a file that changed since.
func (idx *OutputIndex) Version() string {
	return fmt.Sprintf("%d-%d", idx.size, idx.mod.UnixNano())
}

// FirstLine is the view's line number page k starts at.
func (idx *OutputIndex) FirstLine(k int) int {
	n := 0
	for i := 0; i < k && i < len(idx.Pages); i++ {
		n += idx.Pages[i].Lines
	}
	return n
}

// PageLines are the lines of a page's text.
func PageLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// stripANSI leaves out escape sequences (CSI, OSC, two-byte ones); never
// a newline, so a page keeps its lines.
func stripANSI(s string) string {
	i := strings.IndexByte(s, 0x1b)
	if i < 0 {
		return s
	}
	b := make([]byte, 0, len(s))
	for i >= 0 {
		b = append(b, s[:i]...)
		s = s[i+1:]
		j := 0
		switch {
		case j < len(s) && s[j] == '[':
			j++
			for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
				j++
			}
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
				j++
			}
		case j < len(s) && s[j] == ']':
			j++
			for j < len(s) && s[j] != 0x07 && s[j] != 0x1b && s[j] != '\n' {
				j++
			}
			if j < len(s) && s[j] == 0x07 {
				j++
			} else if j+1 < len(s) && s[j] == 0x1b && s[j+1] == '\\' {
				j += 2
			}
		case j < len(s) && s[j] >= 0x40 && s[j] <= 0x5f:
			j++
		}
		s = s[j:]
		i = strings.IndexByte(s, 0x1b)
	}
	return string(append(b, s...))
}

// SearchOutput finds the next line after from (back: before from) whose
// text, colours left out, contains q: ignoring case unless q has capitals.
// -1 when there is none.
func SearchOutput(path, view string, idx *OutputIndex, q string, from int, back bool) (int, error) {
	if q == "" || len(idx.Pages) == 0 {
		return -1, nil
	}
	fold := strings.ToLower(q) == q
	// The page holding from, then onwards (or back).
	first, k := 0, 0
	for k < len(idx.Pages)-1 && first+idx.Pages[k].Lines <= from {
		first += idx.Pages[k].Lines
		k++
	}
	if from < 0 {
		k, first = 0, 0
	}
	for k >= 0 && k < len(idx.Pages) {
		text, err := ReadOutputPage(path, view, idx, k)
		if err != nil {
			return -1, err
		}
		// Colours out and case folded on the whole page (lines stay lines);
		// most pages hold no match and cost one Contains.
		text = stripANSI(text)
		if fold {
			text = strings.ToLower(text)
		}
		var lines []string
		if strings.Contains(text, q) {
			lines = PageLines(text)
		}
		if back {
			for i := len(lines) - 1; i >= 0; i-- {
				if n := first + i; n < from && strings.Contains(lines[i], q) {
					return n, nil
				}
			}
			k--
			if k >= 0 {
				first -= idx.Pages[k].Lines
			}
		} else {
			for i, l := range lines {
				if n := first + i; n > from && strings.Contains(l, q) {
					return n, nil
				}
			}
			first += idx.Pages[k].Lines
			k++
		}
	}
	return -1, nil
}

// OutputIndexes caches indexes of recordings' views, each checked against
// its file (size, mtime) before use, so a page read costs one seek.
type OutputIndexes struct {
	mu    sync.Mutex
	items map[string]*OutputIndex
	order []string
}

// outputIndexCache is how many views' indexes are kept.
const outputIndexCache = 16

// Get returns the index of path's view, from the cache when the file is
// unchanged. A missing recording is fs.ErrNotExist.
func (c *OutputIndexes) Get(path, view string) (*OutputIndex, error) {
	key := view + "\x00" + path
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if idx, ok := c.items[key]; ok && idx.size == st.Size() && idx.mod.Equal(st.ModTime()) {
		c.mu.Unlock()
		return idx, nil
	}
	c.mu.Unlock()
	idx, err := IndexOutput(path, view)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]*OutputIndex{}
	}
	if _, ok := c.items[key]; !ok {
		c.order = append(c.order, key)
	}
	c.items[key] = idx
	for len(c.order) > outputIndexCache {
		delete(c.items, c.order[0])
		c.order = c.order[1:]
	}
	return idx, nil
}

// EachChunk calls f with each chunk of a recording, in order, reading it
// as it goes (the whole-recording answer for the replay, without holding
// it). A missing recording calls f never.
func EachChunk(path string, f func(Chunk) error) error {
	fh, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer fh.Close()
	r := bufio.NewReaderSize(fh, 64<<10)
	h, err := r.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return err
	}
	var hdr OutputHeader
	if err := json.Unmarshal(trimNL(h), &hdr); err != nil {
		return fmt.Errorf("output recording: %w", err)
	}
	if err := store.CheckSchema(path, hdr.Schema, OutputSchema); err != nil {
		return err
	}
	return readLines(r, func(l []byte) error {
		o, ok := decodeOutLine(l)
		if !ok {
			return nil // a torn last line
		}
		return f(Chunk{AtNS: o.at, Stream: o.stream, Data: o.data})
	})
}
