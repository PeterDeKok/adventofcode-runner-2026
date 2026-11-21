package update

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

//go:embed release.pub
var releasePub []byte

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

const (
	privHeader = "aoc-release-key-v1"
	sigHeader  = "aoc-release-sig-v1"
)

// ErrUnsigned means no trusted key signed the release.
var ErrUnsigned = errors.New("release signature not valid for any trusted key")

// KeyID is a short fingerprint of a public key.
func KeyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

// GenerateKey returns a new private key file and its public key line.
func GenerateKey(comment string) (privFile, pubLine []byte, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	privFile = fmt.Appendf(nil, "%s %s\n", privHeader, base64.StdEncoding.EncodeToString(priv.Seed()))
	pubLine = fmt.Appendf(nil, "ed25519 %s %s\n", base64.StdEncoding.EncodeToString(pub), strings.TrimSpace(comment))
	return privFile, pubLine, nil
}

// ParsePrivateKey reads a private key file.
func ParsePrivateKey(b []byte) (ed25519.PrivateKey, error) {
	f := strings.Fields(string(b))
	if len(f) != 2 || f[0] != privHeader {
		return nil, errors.New("not an aoc release key file")
	}
	seed, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("corrupt release key file")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// ParsePublicKeys reads "ed25519 <base64> [comment]" lines; # starts a comment.
func ParsePublicKeys(b []byte) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	sc := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "ed25519" {
			return keys, fmt.Errorf("line %d: want \"ed25519 <base64> [comment]\"", n)
		}
		k, err := base64.StdEncoding.DecodeString(f[1])
		if err != nil || len(k) != ed25519.PublicKeySize {
			return keys, fmt.Errorf("line %d: bad public key", n)
		}
		keys = append(keys, ed25519.PublicKey(k))
	}
	return keys, nil
}

// Sign returns the signature file for msg (SHA256SUMS).
func Sign(priv ed25519.PrivateKey, msg []byte) []byte {
	pub := priv.Public().(ed25519.PublicKey)
	return fmt.Appendf(nil, "%s %s %s\n", sigHeader, KeyID(pub), base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg)))
}

// Verify checks a signature file over msg against the trusted keys and
// returns the signing key's id.
func Verify(keys []ed25519.PublicKey, msg, sigFile []byte) (string, error) {
	f := strings.Fields(string(sigFile))
	if len(f) != 3 || f[0] != sigHeader {
		return "", fmt.Errorf("%w: malformed signature file", ErrUnsigned)
	}
	sig, err := base64.StdEncoding.DecodeString(f[2])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return "", fmt.Errorf("%w: malformed signature", ErrUnsigned)
	}
	for _, k := range keys {
		if KeyID(k) == f[1] && ed25519.Verify(k, msg, sig) {
			return f[1], nil
		}
	}
	if len(keys) == 0 {
		return "", fmt.Errorf("%w: this binary embeds no release keys", ErrUnsigned)
	}
	return "", ErrUnsigned
}
