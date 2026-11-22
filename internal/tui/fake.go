package tui

import (
	"errors"
	"strings"
	"sync"
)

// Fake is a scripted terminal for tests: keys are queued with Type, Press
// and Paste; every frame drawn is kept (plain text, colours removed).
type Fake struct {
	W, H int

	mu     sync.Mutex
	keys   []Key
	Frames []string
}

// NewFake returns an 80x30 fake terminal.
func NewFake() *Fake { return &Fake{W: 80, H: 30} }

// Type queues printable text.
func (f *Fake) Type(s string) *Fake {
	for _, r := range s {
		f.keys = append(f.keys, Key{Kind: KeyRune, Rune: r})
	}
	return f
}

// Press queues keys.
func (f *Fake) Press(ks ...KeyKind) *Fake {
	for _, k := range ks {
		f.keys = append(f.keys, Key{Kind: k})
	}
	return f
}

// Paste queues a bracketed paste.
func (f *Fake) Paste(s string) *Fake {
	f.keys = append(f.keys, Key{Kind: KeyPaste, Text: s})
	return f
}

func (f *Fake) Size() (int, int) { return f.W, f.H }

func (f *Fake) Draw(frame string, row, col int) {
	f.mu.Lock()
	f.Frames = append(f.Frames, StripANSI(frame))
	f.mu.Unlock()
}

// ErrNoMoreKeys ends a scripted session that ran out of keys.
var ErrNoMoreKeys = errors.New("fake terminal: no more keys")

func (f *Fake) Next() (Key, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.keys) == 0 {
		return Key{}, ErrNoMoreKeys
	}
	k := f.keys[0]
	f.keys = f.keys[1:]
	if k.Kind == KeyCtrlC {
		return k, ErrAborted
	}
	return k, nil
}

// Last is the last frame drawn.
func (f *Fake) Last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.Frames) == 0 {
		return ""
	}
	return f.Frames[len(f.Frames)-1]
}

// Saw reports whether any frame contained s.
func (f *Fake) Saw(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, fr := range f.Frames {
		if strings.Contains(fr, s) {
			return true
		}
	}
	return false
}
