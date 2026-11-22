package tui

import (
	"bytes"
	"unicode/utf8"
)

// KeyKind is what was pressed.
type KeyKind int

// Keys.
const (
	KeyRune  KeyKind = iota // a printable character (Rune)
	KeyPaste                // bracketed paste (Text)
	KeyEnter
	KeyEsc
	KeyBackspace
	KeyDelete
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyTab
	KeyBackTab
	KeyCtrlC
	KeyCtrlU // clear the line
	KeyResize
	KeyUnknown
)

// Key is one key press (or a paste).
type Key struct {
	Kind KeyKind
	Rune rune
	Text string
}

// decoder turns terminal input bytes into keys.
type decoder struct {
	buf     []byte
	pasting bool
	paste   []byte
}

func (d *decoder) pending() bool { return len(d.buf) > 0 && !d.pasting }

var csi = map[string]KeyKind{
	"\x1b[A": KeyUp, "\x1b[B": KeyDown, "\x1b[C": KeyRight, "\x1b[D": KeyLeft,
	"\x1bOA": KeyUp, "\x1bOB": KeyDown, "\x1bOC": KeyRight, "\x1bOD": KeyLeft,
	"\x1b[H": KeyHome, "\x1b[F": KeyEnd, "\x1bOH": KeyHome, "\x1bOF": KeyEnd,
	"\x1b[1~": KeyHome, "\x1b[4~": KeyEnd, "\x1b[7~": KeyHome, "\x1b[8~": KeyEnd,
	"\x1b[3~": KeyDelete, "\x1b[Z": KeyBackTab,
}

const pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"

// feed decodes what it can; an incomplete escape sequence waits for more
// bytes (or flush, after a short pause: a lone ESC).
func (d *decoder) feed(b []byte) []Key {
	d.buf = append(d.buf, b...)
	var out []Key
	for len(d.buf) > 0 {
		if d.pasting {
			i := bytes.Index(d.buf, []byte(pasteEnd))
			if i < 0 {
				// keep a possible partial end marker
				keep := min(len(d.buf), len(pasteEnd)-1)
				d.paste = append(d.paste, d.buf[:len(d.buf)-keep]...)
				d.buf = d.buf[len(d.buf)-keep:]
				return out
			}
			d.paste = append(d.paste, d.buf[:i]...)
			out = append(out, Key{Kind: KeyPaste, Text: string(d.paste)})
			d.paste, d.pasting = nil, false
			d.buf = d.buf[i+len(pasteEnd):]
			continue
		}
		c := d.buf[0]
		if c == 0x1b {
			if bytes.HasPrefix(d.buf, []byte(pasteStart)) {
				d.pasting = true
				d.buf = d.buf[len(pasteStart):]
				continue
			}
			if len(d.buf) == 1 {
				return out // ESC alone: wait
			}
			if d.buf[1] != '[' && d.buf[1] != 'O' {
				out = append(out, Key{Kind: KeyEsc}) // ESC then something: alt-key, treated as ESC
				d.buf = d.buf[1:]
				continue
			}
			// CSI/SS3: ends with a byte in 0x40-0x7e (after the introducer)
			end := -1
			for i := 2; i < len(d.buf); i++ {
				if d.buf[i] >= 0x40 && d.buf[i] <= 0x7e {
					end = i
					break
				}
			}
			if end < 0 {
				if bytes.HasPrefix([]byte(pasteStart), d.buf) {
					return out // the start of a paste marker
				}
				return out // incomplete
			}
			seq := string(d.buf[:end+1])
			if k, ok := csi[seq]; ok {
				out = append(out, Key{Kind: k})
			} else {
				out = append(out, Key{Kind: KeyUnknown})
			}
			d.buf = d.buf[end+1:]
			continue
		}
		switch c {
		case '\r', '\n':
			out = append(out, Key{Kind: KeyEnter})
		case 0x7f, 0x08:
			out = append(out, Key{Kind: KeyBackspace})
		case '\t':
			out = append(out, Key{Kind: KeyTab})
		case 0x03:
			out = append(out, Key{Kind: KeyCtrlC})
		case 0x15:
			out = append(out, Key{Kind: KeyCtrlU})
		default:
			if c < 0x20 {
				out = append(out, Key{Kind: KeyUnknown})
				break
			}
			if !utf8.FullRune(d.buf) {
				return out
			}
			r, n := utf8.DecodeRune(d.buf)
			out = append(out, Key{Kind: KeyRune, Rune: r})
			d.buf = d.buf[n:]
			continue
		}
		d.buf = d.buf[1:]
	}
	return out
}

// flush ends a pause: a pending ESC (or partial sequence) is an ESC.
func (d *decoder) flush() []Key {
	if !d.pending() {
		return nil
	}
	d.buf = d.buf[1:]
	return append([]Key{{Kind: KeyEsc}}, d.feed(nil)...)
}
