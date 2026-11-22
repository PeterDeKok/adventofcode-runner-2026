package tui

import (
	"strings"
	"unicode/utf8"
)

// Style colours text; with colour off it returns the text unchanged.
type Style struct{ on bool }

// NewStyle enables colour unless NO_COLOR is set.
func NewStyle(getenv func(string) string) Style { return Style{on: getenv("NO_COLOR") == ""} }

func (s Style) wrap(code, t string) string {
	if !s.on || t == "" {
		return t
	}
	return "\x1b[" + code + "m" + t + "\x1b[0m"
}

func (s Style) Bold(t string) string    { return s.wrap("1", t) }
func (s Style) Dim(t string) string     { return s.wrap("2", t) }
func (s Style) Green(t string) string   { return s.wrap("32", t) }
func (s Style) Red(t string) string     { return s.wrap("31", t) }
func (s Style) Yellow(t string) string  { return s.wrap("33", t) }
func (s Style) Cyan(t string) string    { return s.wrap("36", t) }
func (s Style) Reverse(t string) string { return s.wrap("7", t) }

// Width is the printed width of t (ANSI codes do not count; runes count
// one each: the UI's text is narrow).
func Width(t string) int { return utf8.RuneCountInString(StripANSI(t)) }

// StripANSI removes colour codes.
func StripANSI(t string) string {
	var b strings.Builder
	for i := 0; i < len(t); i++ {
		if t[i] == 0x1b && i+1 < len(t) && t[i+1] == '[' {
			j := i + 2
			for j < len(t) && !(t[j] >= 0x40 && t[j] <= 0x7e) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(t[i])
	}
	return b.String()
}

// Truncate cuts a plain string to w columns with an ellipsis.
func Truncate(t string, w int) string {
	if w <= 0 {
		return ""
	}
	if Width(t) <= w {
		return t
	}
	// Copy escape sequences whole (they take no columns); cut the text at
	// w-1 columns and close any style with a reset.
	var b strings.Builder
	cols, styled := 0, false
	for i := 0; i < len(t); {
		if t[i] == 0x1b {
			j := i + 1
			if j < len(t) && t[j] == '[' {
				j++
				for j < len(t) && (t[j] < 0x40 || t[j] > 0x7e) {
					j++
				}
				j++
			}
			j = min(j, len(t))
			b.WriteString(t[i:j])
			styled = true
			i = j
			continue
		}
		if cols == w-1 {
			break
		}
		r, n := utf8.DecodeRuneInString(t[i:])
		b.WriteRune(r)
		cols++
		i += n
	}
	b.WriteString("…")
	if styled {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// Wrap breaks plain text into lines of at most w columns, at spaces.
func Wrap(t string, w int) []string {
	if w < 10 {
		w = 10
	}
	var out []string
	for _, para := range strings.Split(t, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			if line == "" {
				line = word
			} else if utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= w {
				line += " " + word
			} else {
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}
