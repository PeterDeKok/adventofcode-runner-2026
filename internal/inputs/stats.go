package inputs

import (
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Stats are facts about an input's text only: its shape, the characters in
// it, and what a parser might trip over. Never anything about solving it.
// Lengths count characters (runes), not bytes; a CRLF line's \r is not part
// of its length (CRLF shows up as a trap instead).
type Stats struct {
	Bytes        int  `json:"bytes"`
	Lines        int  `json:"lines"` // a final newline does not start another line
	MinLen       int  `json:"min_len"`
	MaxLen       int  `json:"max_len"`
	FinalNewline bool `json:"final_newline"`
	// Chars are the characters used (\n excluded), most frequent first.
	Chars    []CharCount `json:"chars"`
	Grid     *Grid       `json:"grid,omitempty"`
	Sections *Sections   `json:"sections,omitempty"`
	Numbers  *Numbers    `json:"numbers,omitempty"`
	Traps    []string    `json:"traps"`
}

// CharCount is one character and how often it occurs.
type CharCount struct {
	Char  string `json:"char"`
	Count int    `json:"count"`
}

// Grid is set when every line has the same length (two lines or more).
type Grid struct {
	W int `json:"w"`
	H int `json:"h"`
	// Rare are the characters occurring at most RareMax times, with where
	// (x = column, y = line, both from 0).
	Rare []RareChar `json:"rare"`
}

// RareChar is a rare character in a grid and its positions.
type RareChar struct {
	Char string   `json:"char"`
	At   [][2]int `json:"at"` // [x, y]
}

// Sections are the blank-line separated blocks, when there are two or more.
type Sections struct {
	Count int       `json:"count"`
	List  []Section `json:"list"` // the first MaxSections
}

// Section is one block's shape.
type Section struct {
	Start  int `json:"start"` // line index, from 0
	Lines  int `json:"lines"`
	MinLen int `json:"min_len"`
	MaxLen int `json:"max_len"`
}

// Numbers summarises the integers in the text. A "-" counts as a sign only
// at the start of a line or after a character that is not a letter or digit
// (so 3-5 is two numbers, 3 and 5; x=-5 is -5). Min and Max are strings:
// they can exceed 64 bits.
type Numbers struct {
	Count     int    `json:"count"`
	Min       string `json:"min"`
	Max       string `json:"max"`
	Negatives bool   `json:"negatives"`
	MaxDigits int    `json:"max_digits"`
}

// Limits of what Stats reports.
const (
	RareMax     = 4
	MaxSections = 100
)

// splitLines splits text into lines: a final newline ends the last line
// rather than starting an empty one. Trailing \r stays on the line.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func isBlank(l string) bool { return strings.TrimSpace(l) == "" }

// Analyze computes the stats of a text.
func Analyze(text string) Stats {
	st := Stats{Bytes: len(text), FinalNewline: strings.HasSuffix(text, "\n"), Chars: []CharCount{}, Traps: []string{}}
	lines := splitLines(text)
	st.Lines = len(lines)
	counts := map[rune]int{}
	lens := make([]int, len(lines))
	var tabs, crlf, trailing, nonASCII int
	for i, l := range lines {
		if strings.HasSuffix(l, "\r") {
			crlf++
		}
		body := strings.TrimSuffix(l, "\r")
		lens[i] = utf8.RuneCountInString(body)
		if i == 0 || lens[i] < st.MinLen {
			st.MinLen = lens[i]
		}
		if lens[i] > st.MaxLen {
			st.MaxLen = lens[i]
		}
		if strings.ContainsRune(body, '\t') {
			tabs++
		}
		if body != "" && strings.TrimRight(body, " \t") != body {
			trailing++
		}
		for _, r := range l {
			counts[r]++
			if r > utf8.RuneSelf-1 {
				nonASCII++
			}
		}
	}
	for r, n := range counts {
		st.Chars = append(st.Chars, CharCount{Char: string(r), Count: n})
	}
	sort.Slice(st.Chars, func(i, j int) bool {
		if st.Chars[i].Count != st.Chars[j].Count {
			return st.Chars[i].Count > st.Chars[j].Count
		}
		return st.Chars[i].Char < st.Chars[j].Char
	})

	if len(lines) >= 2 && st.MinLen == st.MaxLen && st.MaxLen > 0 {
		st.Grid = grid(lines, st.MaxLen, counts)
	}
	bl := blocks(lines, lens)
	if len(bl) >= 2 {
		st.Sections = &Sections{Count: len(bl), List: bl[:min(len(bl), MaxSections)]}
	}
	st.Numbers = numbers(lines)

	plural := func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	}
	if tabs > 0 {
		st.Traps = append(st.Traps, itoa(tabs)+plural(tabs, " line has", " lines have")+" tabs")
	}
	if crlf > 0 {
		st.Traps = append(st.Traps, "CRLF line endings ("+itoa(crlf)+plural(crlf, " line", " lines")+")")
	}
	if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\r") {
		st.Traps = append(st.Traps, "a lone \\r (not before \\n)")
	}
	if trailing > 0 {
		st.Traps = append(st.Traps, itoa(trailing)+plural(trailing, " line ends", " lines end")+" in spaces or tabs")
	}
	if nonASCII > 0 {
		st.Traps = append(st.Traps, itoa(nonASCII)+" non-ASCII "+plural(nonASCII, "character", "characters")+" (lengths here count characters, not bytes)")
	}
	if text != "" && !st.FinalNewline {
		st.Traps = append(st.Traps, "no final newline")
	}
	if n := trailingBlank(lines); n > 0 {
		st.Traps = append(st.Traps, "ends with "+itoa(n)+plural(n, " blank line", " blank lines"))
	}
	if len(lines) > 0 && isBlank(lines[0]) {
		st.Traps = append(st.Traps, "starts with a blank line")
	}
	// Per block, so a grid followed by a list is not "uneven".
	odd, widths := 0, map[int]bool{}
	w := 0
	for _, b := range bl {
		if o, bw := unevenGrid(lens[b.Start : b.Start+b.Lines]); o > 0 {
			odd += o
			widths[bw], w = true, bw
		}
	}
	switch {
	case odd > 0 && len(widths) == 1:
		st.Traps = append(st.Traps, "grid-like but uneven: "+itoa(odd)+plural(odd, " line is not ", " lines are not ")+itoa(w)+" long")
	case odd > 0:
		st.Traps = append(st.Traps, "grid-like but uneven: "+itoa(odd)+plural(odd, " line is", " lines are")+" off their block's common length")
	}
	return st
}

func itoa(n int) string { return strconv.Itoa(n) }

func grid(lines []string, w int, counts map[rune]int) *Grid {
	g := &Grid{W: w, H: len(lines), Rare: []RareChar{}}
	rare := map[rune]int{} // index into g.Rare
	var keys []rune
	for r, n := range counts {
		if n <= RareMax && r != '\r' {
			keys = append(keys, r)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	// Only when some characters are common: in a grid of all-distinct
	// characters, everything would be "rare".
	if len(keys) == 0 || len(keys) == len(counts) {
		return g
	}
	for _, r := range keys {
		rare[r] = len(g.Rare)
		g.Rare = append(g.Rare, RareChar{Char: string(r), At: [][2]int{}})
	}
	for y, l := range lines {
		x := 0
		for _, r := range strings.TrimSuffix(l, "\r") {
			if i, ok := rare[r]; ok {
				g.Rare[i].At = append(g.Rare[i].At, [2]int{x, y})
			}
			x++
		}
	}
	return g
}

// blocks returns the runs of non-blank lines.
func blocks(lines []string, lens []int) []Section {
	var all []Section
	cur := -1
	for i, l := range lines {
		if isBlank(l) {
			cur = -1
			continue
		}
		if cur < 0 {
			all = append(all, Section{Start: i, MinLen: lens[i], MaxLen: lens[i]})
			cur = len(all) - 1
		}
		s := &all[cur]
		s.Lines++
		s.MinLen = min(s.MinLen, lens[i])
		s.MaxLen = max(s.MaxLen, lens[i])
	}
	return all
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r > utf8.RuneSelf-1
}

func numbers(lines []string) *Numbers {
	var n Numbers
	var lo, hi *big.Int
	for _, l := range lines {
		for i := 0; i < len(l); {
			if !isDigit(l[i]) {
				i++
				continue
			}
			j := i
			for j < len(l) && isDigit(l[j]) {
				j++
			}
			neg := false
			if i > 0 && l[i-1] == '-' {
				prev, _ := utf8.DecodeLastRuneInString(l[:i-1])
				neg = i == 1 || !isAlnum(prev)
			}
			digits := strings.TrimLeft(l[i:j], "0")
			if digits == "" {
				digits = "0"
			}
			v, _ := new(big.Int).SetString(l[i:j], 10)
			if neg {
				v.Neg(v)
				if v.Sign() != 0 {
					n.Negatives = true
				}
			}
			n.Count++
			n.MaxDigits = max(n.MaxDigits, len(digits))
			if lo == nil || v.Cmp(lo) < 0 {
				lo = v
			}
			if hi == nil || v.Cmp(hi) > 0 {
				hi = v
			}
			i = j
		}
	}
	if n.Count == 0 {
		return nil
	}
	n.Min, n.Max = lo.String(), hi.String()
	return &n
}

func trailingBlank(lines []string) int {
	n := 0
	for i := len(lines) - 1; i >= 0 && isBlank(lines[i]); i-- {
		n++
	}
	if n == len(lines) {
		return 0
	}
	return n
}

// unevenGrid reports lines off the common length when at least three
// quarters of the (three or more, non-empty) lines share one length of two or
// more, but not all do: an input that looks like a grid with a ragged line.
// Blank lines are left out, so a grid followed by a list is not "uneven".
func unevenGrid(lens []int) (odd, w int) {
	freq := map[int]int{}
	total := 0
	for _, l := range lens {
		if l > 0 {
			freq[l]++
			total++
		}
	}
	if total < 3 {
		return 0, 0
	}
	best := 0
	for l, n := range freq {
		if n > freq[best] || n == freq[best] && l > best {
			best = l
		}
	}
	if best < 2 || freq[best] == total || freq[best]*4 < total*3 {
		return 0, 0
	}
	return total - freq[best], best
}

// Line is one line of a slice, cut to MaxLineView characters.
type Line struct {
	N    int    `json:"n"`    // line number, from 1
	Text string `json:"text"` // without the \n (and without a trailing \r)
	Len  int    `json:"len"`  // the full line's length in characters
	Cut  bool   `json:"cut,omitempty"`
}

// MaxLineView is where Slice cuts a line.
const MaxLineView = 200

// Slice returns lines [from, from+n) of a text, each cut at MaxLineView
// characters, and the total number of lines.
func Slice(text string, from, n int) ([]Line, int) {
	lines := splitLines(text)
	out := []Line{}
	if from < 0 {
		from = 0
	}
	for i := from; i < len(lines) && i < from+n; i++ {
		l := strings.TrimSuffix(lines[i], "\r")
		ln := Line{N: i + 1, Text: l, Len: utf8.RuneCountInString(l)}
		if ln.Len > MaxLineView {
			k, c := 0, 0
			for k = range l {
				if c == MaxLineView {
					break
				}
				c++
			}
			ln.Text, ln.Cut = l[:k], true
		}
		out = append(out, ln)
	}
	return out, len(lines)
}
