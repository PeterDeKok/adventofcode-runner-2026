package update

// Release signatures are OpenSSH signatures (PROTOCOL.sshsig) made with
// `ssh-keygen -Y sign -n aoc-release`, so the release key can live anywhere
// that makes SSH signatures: an SSH agent such as Bitwarden's, a
// passphrase-protected key file, a CI secret. Only ssh-ed25519 keys are
// accepted. Verification uses the standard library only.

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
)

//go:embed release.pub
var releasePub []byte

// Namespace is the signature namespace (ssh-keygen -Y sign -n): a signature
// made for anything else (git commits, other tools) never verifies here.
const Namespace = "aoc-release"

// TrustedKeys are the embedded release keys.
func TrustedKeys() []ed25519.PublicKey {
	if testKeys != nil {
		return testKeys
	}
	keys, _ := ParsePublicKeys(releasePub)
	return keys
}

var testKeys []ed25519.PublicKey

// SetTestKeys replaces the trusted keys; it only works under `go test`.
func SetTestKeys(keys []ed25519.PublicKey) {
	if !testing.Testing() {
		panic("update.SetTestKeys outside tests")
	}
	testKeys = keys
}

// ErrUnsigned means no trusted key signed the release.
var ErrUnsigned = errors.New("release signature not valid for any trusted key")

const keyType = "ssh-ed25519"

// wire encodes SSH strings (uint32 length + bytes).
func wire(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = binary.BigEndian.AppendUint32(b, uint32(len(p)))
		b = append(b, p...)
	}
	return b
}

// readString reads one SSH string.
func readString(b []byte) ([]byte, []byte, bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(len(b)-4) < uint64(n) {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}

// keyBlob is a public key in SSH wire format.
func keyBlob(pub ed25519.PublicKey) []byte { return wire([]byte(keyType), pub) }

// parseKeyBlob decodes an ssh-ed25519 public key blob.
func parseKeyBlob(b []byte) (ed25519.PublicKey, error) {
	t, rest, ok := readString(b)
	if !ok || string(t) != keyType {
		return nil, fmt.Errorf("not an %s key", keyType)
	}
	k, rest, ok := readString(rest)
	if !ok || len(k) != ed25519.PublicKeySize || len(rest) != 0 {
		return nil, errors.New("malformed ssh-ed25519 key")
	}
	return ed25519.PublicKey(k), nil
}

// KeyID is the key's SSH fingerprint, as `ssh-keygen -l` prints it.
func KeyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(keyBlob(pub))
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(h[:])
}

// ParsePublicKey reads one OpenSSH public key line ("ssh-ed25519 AAAA… comment").
func ParsePublicKey(line string) (ed25519.PublicKey, error) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != keyType {
		return nil, fmt.Errorf("want an OpenSSH line \"%s AAAA… [comment]\"", keyType)
	}
	b, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		return nil, errors.New("bad base64 in the key")
	}
	return parseKeyBlob(b)
}

// PublicKeyLine renders a key as an OpenSSH public key line.
func PublicKeyLine(pub ed25519.PublicKey, comment string) string {
	return strings.TrimSpace(keyType + " " + base64.StdEncoding.EncodeToString(keyBlob(pub)) + " " + comment)
}

// ParsePublicKeys reads OpenSSH public key lines; # starts a comment.
func ParsePublicKeys(b []byte) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	sc := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, err := ParsePublicKey(line)
		if err != nil {
			return keys, fmt.Errorf("line %d: %w", n, err)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

const (
	sigMagic   = "SSHSIG"
	sigVersion = 1
	armorBegin = "-----BEGIN SSH SIGNATURE-----"
	armorEnd   = "-----END SSH SIGNATURE-----"
)

// signedData is what an SSH signature covers.
func signedData(namespace, hashAlg string, msg []byte) ([]byte, error) {
	var h []byte
	switch hashAlg {
	case "sha512":
		s := sha512.Sum512(msg)
		h = s[:]
	case "sha256":
		s := sha256.Sum256(msg)
		h = s[:]
	default:
		return nil, fmt.Errorf("hash %q not supported", hashAlg)
	}
	return append([]byte(sigMagic), wire([]byte(namespace), nil, []byte(hashAlg), h)...), nil
}

// Verify checks an armored SSH signature over msg against the trusted keys
// (namespace aoc-release) and returns the signing key's fingerprint.
func Verify(keys []ed25519.PublicKey, msg, sigFile []byte) (string, error) {
	if len(keys) == 0 {
		return "", fmt.Errorf("%w: this binary embeds no release keys", ErrUnsigned)
	}
	bad := func(what string) (string, error) { return "", fmt.Errorf("%w: %s", ErrUnsigned, what) }
	s := strings.TrimSpace(string(sigFile))
	if !strings.HasPrefix(s, armorBegin) || !strings.HasSuffix(s, armorEnd) {
		return bad("not an SSH signature")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s[len(armorBegin):len(s)-len(armorEnd)]), ""))
	if err != nil || !bytes.HasPrefix(blob, []byte(sigMagic)) || len(blob) < len(sigMagic)+4 {
		return bad("malformed SSH signature")
	}
	rest := blob[len(sigMagic):]
	if binary.BigEndian.Uint32(rest) != sigVersion {
		return bad("unknown SSH signature version")
	}
	rest = rest[4:]
	var fields [5][]byte // public key, namespace, reserved, hash, signature
	for i := range fields {
		var ok bool
		if fields[i], rest, ok = readString(rest); !ok {
			return bad("truncated SSH signature")
		}
	}
	if len(rest) != 0 {
		return bad("trailing data in the SSH signature")
	}
	pub, err := parseKeyBlob(fields[0])
	if err != nil {
		return bad(err.Error())
	}
	if string(fields[1]) != Namespace {
		return bad(fmt.Sprintf("signed for %q, not %q", fields[1], Namespace))
	}
	st, srest, ok := readString(fields[4])
	if !ok || string(st) != keyType {
		return bad("not an ssh-ed25519 signature")
	}
	sig, srest, ok := readString(srest)
	if !ok || len(srest) != 0 || len(sig) != ed25519.SignatureSize {
		return bad("malformed ssh-ed25519 signature")
	}
	data, err := signedData(string(fields[1]), string(fields[3]), msg)
	if err != nil {
		return bad(err.Error())
	}
	trusted := false
	for _, k := range keys {
		trusted = trusted || k.Equal(pub)
	}
	if !trusted {
		return bad("signed by " + KeyID(pub) + ", which this binary does not trust")
	}
	if !ed25519.Verify(pub, data, sig) {
		return bad("the signature does not match")
	}
	return KeyID(pub), nil
}

// Sign makes an armored SSH signature (namespace aoc-release, sha512), as
// `ssh-keygen -Y sign` does. Releases are signed with ssh-keygen; this is for
// tests and rehearsals.
func Sign(priv ed25519.PrivateKey, msg []byte) []byte {
	data, _ := signedData(Namespace, "sha512", msg)
	sig := wire([]byte(keyType), ed25519.Sign(priv, data))
	blob := append([]byte(sigMagic), binary.BigEndian.AppendUint32(nil, sigVersion)...)
	blob = append(blob, wire(keyBlob(priv.Public().(ed25519.PublicKey)), []byte(Namespace), nil, []byte("sha512"), sig)...)
	enc := base64.StdEncoding.EncodeToString(blob)
	var b strings.Builder
	b.WriteString(armorBegin + "\n")
	for len(enc) > 70 {
		b.WriteString(enc[:70] + "\n")
		enc = enc[70:]
	}
	b.WriteString(enc + "\n" + armorEnd + "\n")
	return []byte(b.String())
}

// GenerateKey returns a new key and its OpenSSH public key line (tests and
// rehearsals; real release keys come from ssh-keygen or an SSH agent).
func GenerateKey(comment string) (ed25519.PrivateKey, string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	return priv, PublicKeyLine(pub, comment), nil
}
