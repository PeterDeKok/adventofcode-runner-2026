package commit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"unicode"
	"unicode/utf8"
)

// Secret is something that must never be committed: your input or an
// accepted answer. Kind names it in a refusal or warning ("your input for
// day 3", "your accepted answer to day 3 part 1"), since the value itself
// is never printed.
type Secret struct {
	Kind  string
	Value []byte
}

// MinToken is the shortest answer (or single-line input) looked for. An
// answer is matched as a whole token, so 1234 is not found in 51234 or
// x1234; below four characters even a whole token is too common to mean
// anything (a 42 in code is just a 42), and such answers are not looked for.
const MinToken = 4

// MinVerbatim is from what length an input is looked for anywhere in a
// line rather than as a token: long enough that a match cannot be chance.
const MinVerbatim = 32

// Found is one secret found in one file. Verbatim: a long input found as
// it is (MinVerbatim and up), which cannot be chance, so it refuses the
// commit; otherwise it is a token equal to an answer or a short input,
// which can be (a constant that happens to equal the answer), so it is a
// warning the user can acknowledge.
type Found struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Kind     string `json:"kind"`
	Verbatim bool   `json:"verbatim,omitempty"`
}

func (f Found) String() string {
	return fmt.Sprintf("%s:%d contains %s", f.File, f.Line, f.Kind)
}

// Scan looks for secrets, verbatim, in files (relative to dir); deleted or
// unreadable files hold nothing to commit. Inputs are compared with line
// endings normalised and surrounding whitespace trimmed, so a copy saved by
// an editor with or without the final newline is still a copy.
func Scan(dir string, files []string, secrets []Secret) []Found {
	var out []Found
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		out = append(out, ScanContent(f, b, secrets)...)
	}
	return out
}

// ScanContent is Scan for one file's content: each secret at most once
// per file, at its first line.
func ScanContent(name string, content []byte, secrets []Secret) []Found {
	text := normalise(content)
	var out []Found
	for _, s := range secrets {
		v := normalise(s.Value)
		if len(v) < MinToken {
			continue
		}
		var at int
		verbatim := len(v) >= MinVerbatim
		if verbatim {
			at = bytes.Index(text, v)
		} else {
			at = tokenIndex(text, v)
		}
		if at >= 0 {
			out = append(out, Found{File: name, Line: 1 + bytes.Count(text[:at], []byte("\n")), Kind: s.Kind, Verbatim: verbatim})
		}
	}
	return out
}

func normalise(b []byte) []byte {
	return bytes.TrimSpace(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")))
}

// tokenIndex finds v in text where it is not part of a longer word: the
// characters on either side are not letters, digits or underscores.
func tokenIndex(text, v []byte) int {
	for off := 0; ; {
		i := bytes.Index(text[off:], v)
		if i < 0 {
			return -1
		}
		i += off
		before, _ := utf8.DecodeLastRune(text[:i])
		after, _ := utf8.DecodeRune(text[i+len(v):])
		if !wordRune(before) && !wordRune(after) {
			return i
		}
		off = i + 1
	}
}

func wordRune(r rune) bool {
	return r != utf8.RuneError && (r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r))
}
