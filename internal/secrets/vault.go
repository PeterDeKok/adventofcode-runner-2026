package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// AgentStore keeps secrets encrypted with a key derived from an SSH agent:
// the agent signs a fixed challenge with a chosen ssh-ed25519 key, and
// Ed25519 signatures are deterministic, so the same signature (and key)
// comes back every time, but only from whoever holds that private key. The
// key is derived with HKDF and used for AES-256-GCM.
//
// Asking whether a secret exists never signs; the first read or write in a
// process does (one approval in the agent), and the key is then kept in
// memory for the rest of the process.
type AgentStore struct {
	Dir    string // the vault file lives here (0700)
	KeyID  string // fingerprint of the agent key (SHA256:...)
	Socket string // agent socket (the caller resolves $SSH_AUTH_SOCK)
	// Timeout bounds the wait for the agent's approval (default 2 minutes).
	Timeout time.Duration

	mu  sync.Mutex
	key []byte
}

// Derivation constants: fixed for vault schema 1; changing any of them
// changes the key (a new schema with a migration).
const (
	VaultSchema     = 1
	VaultNamespace  = "aoc-secrets-v1@adventofcode-runner"
	vaultChallenge  = "aoc: derive the secrets key, version 1"
	vaultSalt       = "aoc-secrets-v1"
	vaultCheckLabel = "aoc vault check"
)

// ErrAgentChanged means the agent no longer produces the vault's key.
var ErrAgentChanged = errors.New("the SSH agent's signature no longer opens the vault (another key, or an agent that does not sign deterministically): store the cookie again with `aoc cookie set`")

type vaultFile struct {
	Schema    int                   `json:"schema" doc:"format version"`
	KeyID     string                `json:"key_id" doc:"fingerprint of the SSH agent key the vault is encrypted for"`
	Namespace string                `json:"namespace" doc:"SSHSIG namespace of the derivation signature"`
	Check     string                `json:"check" doc:"HMAC proving the derived key is the one the vault was written with"`
	Entries   map[string]vaultEntry `json:"entries" doc:"secret name -> AES-256-GCM nonce and ciphertext (base64)"`
}

type vaultEntry struct {
	Nonce string `json:"nonce"`
	Data  string `json:"data"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "secrets-vault",
		Path:     "~/.config/aoc/secrets/vault.json (config dir, 0600)",
		Encoding: "JSON",
		Schema:   VaultSchema,
		Doc:      "Secrets encrypted (AES-256-GCM) with a key derived (HKDF-SHA256) from an SSH agent's deterministic ssh-ed25519 signature over a fixed challenge. Holds no plaintext; without the agent key it cannot be opened. There is no recovery: a new session cookie comes from the website.",
		Example:  vaultFile{Entries: map[string]vaultEntry{"aoc-session": {}}},
	})
}

func (s *AgentStore) path() string { return filepath.Join(s.Dir, "vault.json") }

func (s *AgentStore) socket() string { return s.Socket }

func (s *AgentStore) load() (vaultFile, error) {
	var v vaultFile
	b, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return vaultFile{Schema: VaultSchema, KeyID: s.KeyID, Namespace: VaultNamespace, Entries: map[string]vaultEntry{}}, nil
	}
	if err != nil {
		return v, err
	}
	if st, err := os.Stat(s.path()); err == nil && st.Mode().Perm()&0o077 != 0 {
		return v, fmt.Errorf("secrets: %s is accessible by other users; chmod 600 it", s.path())
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, fmt.Errorf("secrets: %s: %w", s.path(), err)
	}
	if err := store.CheckSchema(s.path(), v.Schema, VaultSchema); err != nil {
		return v, err
	}
	if v.Entries == nil {
		v.Entries = map[string]vaultEntry{}
	}
	return v, nil
}

// derive gets the key from the agent (once per process).
// Offered reports whether the agent lists the vault's key: a key list,
// nothing to approve. An error means the agent is not reachable.
func (s *AgentStore) Offered() (bool, error) {
	keys, err := AgentKeys(s.socket())
	if err != nil {
		return false, err
	}
	for i := range keys {
		if keys[i].Fingerprint() == s.KeyID {
			return true, nil
		}
	}
	return false, nil
}

func (s *AgentStore) derive() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != nil {
		return s.key, nil
	}
	keys, err := AgentKeys(s.socket())
	if err != nil {
		return nil, err
	}
	var k *AgentKey
	for i := range keys {
		if keys[i].Fingerprint() == s.KeyID {
			k = &keys[i]
		}
	}
	if k == nil {
		return nil, fmt.Errorf("the SSH agent does not offer the key %s (locked, not loaded, or another agent? socket %s)", s.KeyID, orNone(s.Socket))
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	sig, err := agentSign(s.socket(), *k, sshsigData(VaultNamespace, []byte(vaultChallenge)), timeout)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, sig, []byte(vaultSalt), "aoc secrets key "+s.KeyID, 32)
	if err != nil {
		return nil, err
	}
	s.key = key
	return key, nil
}

func check(key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(vaultCheckLabel))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func gcm(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// Has reports whether a secret is stored, without asking the agent.
func (s *AgentStore) Has(name string) (bool, error) {
	if !validName.MatchString(name) {
		return false, fmt.Errorf("secrets: invalid name %q", name)
	}
	v, err := s.load()
	if err != nil {
		return false, err
	}
	_, ok := v.Entries[name]
	return ok && v.KeyID == s.KeyID, nil
}

func (s *AgentStore) Get(name string) (string, error) {
	if ok, err := s.Has(name); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return "", err
	}
	v, _ := s.load()
	key, err := s.derive()
	if err != nil {
		return "", err
	}
	if !hmac.Equal([]byte(check(key)), []byte(v.Check)) {
		return "", ErrAgentChanged
	}
	a, err := gcm(key)
	if err != nil {
		return "", err
	}
	e := v.Entries[name]
	nonce, err1 := base64.StdEncoding.DecodeString(e.Nonce)
	data, err2 := base64.StdEncoding.DecodeString(e.Data)
	if err1 != nil || err2 != nil {
		return "", fmt.Errorf("secrets: %s: corrupt entry %q", s.path(), name)
	}
	plain, err := a.Open(nil, nonce, data, []byte(name+"\x00"+s.KeyID))
	if err != nil {
		return "", fmt.Errorf("secrets: %s: entry %q does not decrypt", s.path(), name)
	}
	return string(plain), nil
}

func (s *AgentStore) Set(name, value string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("secrets: invalid name %q", name)
	}
	if value == "" {
		return errors.New("secrets: empty value")
	}
	key, err := s.derive()
	if err != nil {
		return err
	}
	v, err := s.load()
	if err != nil {
		return err
	}
	if v.KeyID != s.KeyID || (v.Check != "" && v.Check != check(key)) {
		// Written for another key (or a changed agent): start over; the
		// old entries could not be opened anyway.
		v = vaultFile{Schema: VaultSchema, KeyID: s.KeyID, Namespace: VaultNamespace, Entries: map[string]vaultEntry{}}
	}
	v.Check = check(key)
	a, err := gcm(key)
	if err != nil {
		return err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	v.Entries[name] = vaultEntry{
		Nonce: base64.StdEncoding.EncodeToString(nonce),
		Data:  base64.StdEncoding.EncodeToString(a.Seal(nil, nonce, []byte(value), []byte(name+"\x00"+s.KeyID))),
	}
	return s.write(v)
}

func (s *AgentStore) write(v vaultFile) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		return err
	}
	return store.WriteFileAtomic(s.path(), append(b, '\n'))
}

func (s *AgentStore) Delete(name string) error {
	v, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := v.Entries[name]; !ok {
		return nil
	}
	delete(v.Entries, name)
	return s.write(v)
}

// Unlock asks the agent now (e.g. when a long-running process starts, so
// the approval prompt comes while someone is there).
func (s *AgentStore) Unlock() error {
	_, err := s.derive()
	return err
}

func orNone(v string) string {
	if v == "" {
		return "unset"
	}
	return v
}
