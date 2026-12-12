// Package agenttest is a fake SSH agent for tests: one ssh-ed25519 key, a
// count of sign requests, and a switch to refuse them. It never reaches a
// real agent.
package agenttest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// Agent is a fake SSH agent listening on Sock.
type Agent struct {
	Sock   string
	Priv   ed25519.PrivateKey
	Signs  atomic.Int32
	Refuse atomic.Bool
	// Hide leaves the key out of the key list, as an agent whose vault is
	// locked does.
	Hide atomic.Bool
	// Hold, when set, holds each signature back until the channel is
	// closed: someone taking their time to approve.
	Hold atomic.Pointer[chan struct{}]
}

func sshString(b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
}

func readString(b []byte) ([]byte, []byte) {
	if len(b) < 4 {
		return nil, nil
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(len(b)-4) < uint64(n) {
		return nil, nil
	}
	return b[4 : 4+n], b[4+n:]
}

// Blob is the key's SSH wire form.
func (a *Agent) Blob() []byte {
	return append(sshString([]byte("ssh-ed25519")), sshString(a.Priv.Public().(ed25519.PublicKey))...)
}

// New starts a fake agent in a temp dir.
func New(t *testing.T) *Agent {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	a := &Agent{Sock: filepath.Join(t.TempDir(), "agent.sock"), Priv: priv}
	ln, err := net.Listen("unix", a.Sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go a.serve(c)
		}
	}()
	return a
}

func (a *Agent) serve(c net.Conn) {
	defer c.Close()
	var hdr [4]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return
	}
	body := make([]byte, binary.BigEndian.Uint32(hdr[:]))
	if _, err := io.ReadFull(c, body); err != nil {
		return
	}
	reply := func(typ byte, payload []byte) {
		c.Write(append(append(binary.BigEndian.AppendUint32(nil, uint32(len(payload)+1)), typ), payload...))
	}
	switch body[0] {
	case 11: // request identities
		rsa := append(sshString([]byte("ssh-rsa")), sshString([]byte{1, 2, 3})...)
		n := uint32(2)
		if a.Hide.Load() {
			n = 1
		}
		p := binary.BigEndian.AppendUint32(nil, n)
		p = append(p, sshString(rsa)...)
		p = append(p, sshString([]byte("rsa key"))...)
		if !a.Hide.Load() {
			p = append(p, sshString(a.Blob())...)
			p = append(p, sshString([]byte("aoc secrets"))...)
		}
		reply(12, p)
	case 13: // sign
		a.Signs.Add(1)
		if h := a.Hold.Load(); h != nil {
			<-*h
		}
		if a.Refuse.Load() {
			reply(5, nil)
			return
		}
		_, rest := readString(body[1:])
		data, _ := readString(rest)
		sig := append(sshString([]byte("ssh-ed25519")), sshString(ed25519.Sign(a.Priv, data))...)
		reply(14, sshString(sig))
	default:
		reply(5, nil)
	}
}
