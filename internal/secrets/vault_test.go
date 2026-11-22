package secrets

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAgent is an SSH agent holding one ed25519 key; it counts sign
// requests and can be told to refuse them.
type fakeAgent struct {
	sock   string
	priv   ed25519.PrivateKey
	signs  atomic.Int32
	refuse atomic.Bool
}

func keyBlob(pub ed25519.PublicKey) []byte {
	return append(sshString([]byte("ssh-ed25519")), sshString(pub)...)
}

func newFakeAgent(t *testing.T) *fakeAgent {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	a := &fakeAgent{sock: filepath.Join(t.TempDir(), "agent.sock"), priv: priv}
	ln, err := net.Listen("unix", a.sock)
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

func (a *fakeAgent) blob() []byte { return keyBlob(a.priv.Public().(ed25519.PublicKey)) }

func (a *fakeAgent) serve(c net.Conn) {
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
	case agentRequestIdentites:
		// An RSA-looking key first (skipped), then ours.
		rsa := append(sshString([]byte("ssh-rsa")), sshString([]byte{1, 2, 3})...)
		p := binary.BigEndian.AppendUint32(nil, 2)
		p = append(p, sshString(rsa)...)
		p = append(p, sshString([]byte("rsa key"))...)
		p = append(p, sshString(a.blob())...)
		p = append(p, sshString([]byte("aoc secrets"))...)
		reply(agentIdentitiesAnswer, p)
	case agentSignRequest:
		a.signs.Add(1)
		if a.refuse.Load() {
			reply(agentFailure, nil)
			return
		}
		_, rest, _ := readSSHString(body[1:])
		data, _, _ := readSSHString(rest)
		sig := append(sshString([]byte("ssh-ed25519")), sshString(ed25519.Sign(a.priv, data))...)
		reply(agentSignResponse, sshString(sig))
	default:
		reply(agentFailure, nil)
	}
}

func TestAgentVault(t *testing.T) {
	ag := newFakeAgent(t)
	dir := filepath.Join(t.TempDir(), "secrets")
	keys, err := AgentKeys(ag.sock)
	if err != nil || len(keys) != 1 || keys[0].Comment != "aoc secrets" {
		t.Fatalf("keys: %+v %v", keys, err)
	}
	s := &AgentStore{Dir: dir, KeyID: keys[0].Fingerprint(), Socket: ag.sock}
	if ok, _ := s.Has(SessionCookie); ok {
		t.Fatal("has a cookie before any was stored")
	}
	if _, err := s.Get(SessionCookie); err != ErrNotFound {
		t.Fatalf("get before set: %v", err)
	}
	if ag.signs.Load() != 0 {
		t.Fatal("asked the agent for a missing secret")
	}
	const cookie = "53616c7465645f5f53616c7465645f5f"
	if err := s.Set(SessionCookie, cookie); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "vault.json"))
	if strings.Contains(string(b), cookie) {
		t.Fatal("plaintext in the vault")
	}
	if st, _ := os.Stat(filepath.Join(dir, "vault.json")); st.Mode().Perm() != 0o600 {
		t.Fatalf("vault mode %v", st.Mode().Perm())
	}
	// The same process asks the agent once.
	if v, err := s.Get(SessionCookie); err != nil || v != cookie || ag.signs.Load() != 1 {
		t.Fatalf("get: %q %v (%d signs)", v, err, ag.signs.Load())
	}
	// Another process (a fresh store) asks again and gets the same key.
	s2 := &AgentStore{Dir: dir, KeyID: s.KeyID, Socket: ag.sock}
	if ok, _ := s2.Has(SessionCookie); !ok || ag.signs.Load() != 1 {
		t.Fatal("Has signed or failed")
	}
	if v, err := s2.Get(SessionCookie); err != nil || v != cookie || ag.signs.Load() != 2 {
		t.Fatalf("second process: %q %v", v, err)
	}
	// A refused approval is an error, not a crash.
	ag.refuse.Store(true)
	if _, err := (&AgentStore{Dir: dir, KeyID: s.KeyID, Socket: ag.sock}).Get(SessionCookie); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refused: %v", err)
	}
	ag.refuse.Store(false)
	// A different key in the agent with the same fingerprint cannot happen;
	// a different agent (other key) is reported as such.
	other := newFakeAgent(t)
	if _, err := (&AgentStore{Dir: dir, KeyID: s.KeyID, Socket: other.sock}).Get(SessionCookie); err == nil || !strings.Contains(err.Error(), "does not offer the key") {
		t.Fatalf("other agent: %v", err)
	}
	// A tampered check (as if the agent signed differently) is detected.
	v, _ := s.load()
	v.Check = "AAAA"
	s.write(v)
	if _, err := (&AgentStore{Dir: dir, KeyID: s.KeyID, Socket: ag.sock}).Get(SessionCookie); err != ErrAgentChanged {
		t.Fatalf("changed agent: %v", err)
	}
	if err := s.Delete(SessionCookie); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Has(SessionCookie); ok {
		t.Fatal("not deleted")
	}
}

func TestNoneStoresNothing(t *testing.T) {
	var s Secrets = None{}
	if _, err := s.Get(SessionCookie); err != ErrDisabled {
		t.Fatal(err)
	}
	if err := s.Set(SessionCookie, "x"); err != ErrDisabled {
		t.Fatal(err)
	}
	if ok, err := Has(s, SessionCookie); ok || err != nil {
		t.Fatal(ok, err)
	}
}

// With a real ssh-agent (as Bitwarden's, but scriptable): the vault opens
// with the agent's key and nothing else.
func TestAgentVaultWithRealSSHAgent(t *testing.T) {
	for _, tool := range []string{"ssh-agent", "ssh-add", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not available")
		}
	}
	dir := t.TempDir()
	key, sock := filepath.Join(dir, "k"), filepath.Join(dir, "agent.sock")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "aoc secrets", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	agent := exec.Command("ssh-agent", "-D", "-a", sock)
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { agent.Process.Kill(); agent.Wait() })
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	add := exec.Command("ssh-add", "-q", key)
	add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("ssh-add: %v %s", err, out)
	}
	keys, err := AgentKeys(sock)
	if err != nil || len(keys) != 1 {
		t.Fatalf("%+v %v", keys, err)
	}
	// The fingerprint is the one ssh-keygen shows.
	out, _ := exec.Command("ssh-keygen", "-l", "-f", key+".pub").Output()
	if !strings.Contains(string(out), keys[0].Fingerprint()) {
		t.Fatalf("fingerprint %s not in %q", keys[0].Fingerprint(), out)
	}
	s := &AgentStore{Dir: filepath.Join(dir, "secrets"), KeyID: keys[0].Fingerprint(), Socket: sock}
	if err := s.Set(SessionCookie, "abc123"); err != nil {
		t.Fatal(err)
	}
	if v, err := (&AgentStore{Dir: s.Dir, KeyID: s.KeyID, Socket: sock}).Get(SessionCookie); err != nil || v != "abc123" {
		t.Fatalf("%q %v", v, err)
	}
}
