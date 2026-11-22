package secrets

// A minimal SSH agent client (draft-miller-ssh-agent): list keys and sign.
// Standard library only.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	agentFailure          = 5
	agentRequestIdentites = 11
	agentIdentitiesAnswer = 12
	agentSignRequest      = 13
	agentSignResponse     = 14
)

// AgentKey is an ssh-ed25519 key the agent holds.
type AgentKey struct {
	Blob    []byte
	Comment string
	Pub     ed25519.PublicKey
}

// Fingerprint is the key's SSH fingerprint, as `ssh-keygen -l` prints it.
func (k AgentKey) Fingerprint() string { return Fingerprint(k.Blob) }

// Fingerprint of an SSH public key blob.
func Fingerprint(blob []byte) string {
	h := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(h[:])
}

func sshString(b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
}

func readSSHString(b []byte) ([]byte, []byte, bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(len(b)-4) < uint64(n) {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}

// agentCall sends one request and returns the reply's type and payload.
// timeout bounds the whole exchange (a sign request waits for the user).
func agentCall(sock string, typ byte, payload []byte, timeout time.Duration) (byte, []byte, error) {
	if sock == "" {
		return 0, nil, errors.New("no SSH agent: SSH_AUTH_SOCK is not set")
	}
	c, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return 0, nil, fmt.Errorf("SSH agent at %s: %w", sock, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	msg := append(binary.BigEndian.AppendUint32(nil, uint32(len(payload)+1)), typ)
	if _, err := c.Write(append(msg, payload...)); err != nil {
		return 0, nil, err
	}
	var hdr [4]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return 0, nil, fmt.Errorf("SSH agent: %w", err)
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > 256<<10 {
		return 0, nil, errors.New("SSH agent: bad reply")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c, body); err != nil {
		return 0, nil, fmt.Errorf("SSH agent: %w", err)
	}
	return body[0], body[1:], nil
}

// AgentKeys lists the agent's ssh-ed25519 keys (others cannot sign
// deterministically and are left out).
func AgentKeys(sock string) ([]AgentKey, error) {
	typ, body, err := agentCall(sock, agentRequestIdentites, nil, 10*time.Second)
	if err != nil {
		return nil, err
	}
	if typ != agentIdentitiesAnswer || len(body) < 4 {
		return nil, errors.New("SSH agent: unexpected reply to the key list")
	}
	n := binary.BigEndian.Uint32(body)
	rest := body[4:]
	var out []AgentKey
	for i := uint32(0); i < n; i++ {
		var blob, comment []byte
		var ok bool
		if blob, rest, ok = readSSHString(rest); !ok {
			return nil, errors.New("SSH agent: malformed key list")
		}
		if comment, rest, ok = readSSHString(rest); !ok {
			return nil, errors.New("SSH agent: malformed key list")
		}
		t, kr, ok := readSSHString(blob)
		if !ok || string(t) != "ssh-ed25519" {
			continue
		}
		k, _, ok := readSSHString(kr)
		if !ok || len(k) != ed25519.PublicKeySize {
			continue
		}
		out = append(out, AgentKey{Blob: blob, Comment: string(comment), Pub: ed25519.PublicKey(k)})
	}
	return out, nil
}

// sshsigData is what an SSH signature over msg in namespace covers
// (PROTOCOL.sshsig); agents such as Bitwarden's recognise it and show the
// namespace when asking for approval.
func sshsigData(namespace string, msg []byte) []byte {
	h := sha512.Sum512(msg)
	return append([]byte("SSHSIG"), append(append(append(sshString([]byte(namespace)), sshString(nil)...), sshString([]byte("sha512"))...), sshString(h[:])...)...)
}

// agentSign asks the agent to sign data with the key and returns the raw
// ed25519 signature, checked against the key.
func agentSign(sock string, k AgentKey, data []byte, timeout time.Duration) ([]byte, error) {
	payload := append(append(sshString(k.Blob), sshString(data)...), 0, 0, 0, 0)
	typ, body, err := agentCall(sock, agentSignRequest, payload, timeout)
	if err != nil {
		return nil, err
	}
	if typ == agentFailure {
		return nil, errors.New("the SSH agent refused to sign (not approved in time, or locked?)")
	}
	if typ != agentSignResponse {
		return nil, errors.New("SSH agent: unexpected reply to the sign request")
	}
	sigBlob, _, ok := readSSHString(body)
	if !ok {
		return nil, errors.New("SSH agent: malformed signature")
	}
	t, rest, ok := readSSHString(sigBlob)
	if !ok || string(t) != "ssh-ed25519" {
		return nil, errors.New("SSH agent: not an ssh-ed25519 signature")
	}
	sig, _, ok := readSSHString(rest)
	if !ok || len(sig) != ed25519.SignatureSize || !ed25519.Verify(k.Pub, data, sig) {
		return nil, errors.New("SSH agent: the signature does not verify")
	}
	return sig, nil
}
