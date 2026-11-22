// Package tui is a small terminal UI on the standard library and x/sys:
// raw mode, key decoding (arrows, editing keys, bracketed paste), ANSI
// styles that switch off for NO_COLOR or dumb terminals, and the few widgets
// setup needs (select, text and secret input, a navigable list). Screens are
// small, so every change redraws the whole screen on the alternate buffer.
package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Terminal is what the widgets draw on and read keys from.
type Terminal interface {
	Size() (w, h int)
	// Draw replaces the screen; cursor is the (row, col) to show the
	// cursor at, or row < 0 to hide it.
	Draw(frame string, cursorRow, cursorCol int)
	// Next blocks for the next key (KeyResize when the size changed).
	Next() (Key, error)
}

// ErrAborted means the person pressed ctrl-c.
var ErrAborted = errors.New("aborted")

// Usable reports whether a real terminal UI can run: both ends are
// terminals and the terminal is not dumb.
func Usable(in, out *os.File, getenv func(string) string) bool {
	if getenv("TERM") == "dumb" || getenv("AOC_PLAIN") != "" {
		return false
	}
	_, e1 := unix.IoctlGetTermios(int(in.Fd()), ioctlGetTermios)
	_, e2 := unix.IoctlGetTermios(int(out.Fd()), ioctlGetTermios)
	return e1 == nil && e2 == nil
}

// Real is the process's terminal.
type Real struct {
	in, out *os.File
	old     *unix.Termios
	keys    chan Key
	errs    chan error
	winch   chan os.Signal
}

// Open puts the terminal in raw mode on the alternate screen. Close
// restores it; always call it (also on errors and panics).
func Open(in, out *os.File) (*Real, error) {
	fd := int(in.Fd())
	old, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return nil, err
	}
	raw := *old
	raw.Lflag &^= unix.ICANON | unix.ECHO | unix.ISIG | unix.IEXTEN
	raw.Iflag &^= unix.IXON | unix.ICRNL | unix.INLCR | unix.ISTRIP
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &raw); err != nil {
		return nil, err
	}
	t := &Real{in: in, out: out, old: old, keys: make(chan Key, 64), errs: make(chan error, 1), winch: make(chan os.Signal, 1)}
	// Alternate screen, bracketed paste on.
	io.WriteString(out, "\x1b[?1049h\x1b[?2004h")
	signal.Notify(t.winch, syscall.SIGWINCH)
	go t.read()
	return t, nil
}

// Close restores the terminal.
func (t *Real) Close() {
	signal.Stop(t.winch)
	io.WriteString(t.out, "\x1b[?2004l\x1b[?25h\x1b[?1049l")
	unix.IoctlSetTermios(int(t.in.Fd()), ioctlSetTermios, t.old)
}

func (t *Real) read() {
	var d decoder
	buf := make([]byte, 4096)
	in := make(chan []byte)
	go func() {
		for {
			n, err := t.in.Read(buf)
			if err != nil {
				t.errs <- err
				close(in)
				return
			}
			b := make([]byte, n)
			copy(b, buf[:n])
			in <- b
		}
	}()
	for {
		var timeout <-chan time.Time
		if d.pending() {
			timeout = time.After(40 * time.Millisecond) // a lone ESC
		}
		select {
		case b, ok := <-in:
			if !ok {
				return
			}
			for _, k := range d.feed(b) {
				t.keys <- k
			}
		case <-timeout:
			for _, k := range d.flush() {
				t.keys <- k
			}
		}
	}
}

// Size is the terminal size (80x24 when unknown).
func (t *Real) Size() (int, int) {
	ws, err := unix.IoctlGetWinsize(int(t.out.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 {
		return 80, 24
	}
	return int(ws.Col), int(ws.Row)
}

// Draw redraws the screen.
func (t *Real) Draw(frame string, row, col int) {
	var b strings.Builder
	b.WriteString("\x1b[?25l\x1b[H\x1b[2J")
	b.WriteString(strings.ReplaceAll(frame, "\n", "\r\n"))
	if row >= 0 {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", row+1, col+1)
	}
	io.WriteString(t.out, b.String())
}

// Next returns the next key.
func (t *Real) Next() (Key, error) {
	select {
	case k := <-t.keys:
		if k.Kind == KeyCtrlC {
			return k, ErrAborted
		}
		return k, nil
	case <-t.winch:
		return Key{Kind: KeyResize}, nil
	case err := <-t.errs:
		return Key{}, err
	}
}
