package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// ErrAuth means adventofcode.com rejected the session cookie (it expired or
// was revoked). Automatic fetching stops until the cookie changes or a manual
// request succeeds.
var ErrAuth = errors.New("gateway: adventofcode.com rejected the session cookie (expired?); run `aoc cookie set`")

// AuthSchema is the current AuthState schema version.
const AuthSchema = 1

// AuthState records that adventofcode.com rejected a session cookie.
type AuthState struct {
	Schema     int       `json:"schema" doc:"format version"`
	RejectedAt time.Time `json:"rejected_at" doc:"when the rejection arrived"`
	Status     int       `json:"status" doc:"HTTP status of the rejecting response"`
	URL        string    `json:"url" doc:"request that was rejected"`
	Cookie     string    `json:"cookie" doc:"truncated SHA-256 of the rejected cookie (not the cookie); a different cookie resumes fetching"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "gateway-auth",
		Path:     "http/auth.json",
		Encoding: "JSON",
		Schema:   AuthSchema,
		Doc: `Present while adventofcode.com rejects the stored session cookie. Automatic fetching
(aoc watch, aoc serve) pauses while it matches the current cookie; aoc cookie set or any
successful authenticated request removes it.`,
		Example: AuthState{},
	})
}

func (g Cache) authPath() string { return filepath.Join(g.dataDir, "http", "auth.json") }

// AuthRejection returns the recorded cookie rejection, if any.
func (g Cache) AuthRejection() (AuthState, bool, error) {
	var st AuthState
	b, err := os.ReadFile(g.authPath())
	if errors.Is(err, fs.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	if err := json.Unmarshal(b, &st); err != nil || st.Schema < 1 || st.Schema > AuthSchema {
		return st, false, nil // torn or newer: ignore
	}
	return st, true, nil
}

// ClearAuth forgets a recorded rejection (after `aoc cookie set`).
func (g Cache) ClearAuth() error {
	err := os.Remove(g.authPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// AuthRejected reports whether the cookie the gateway would send now is the
// one adventofcode.com last rejected.
func (g *Gateway) AuthRejected() (AuthState, bool) {
	st, ok, err := g.AuthRejection()
	if err != nil || !ok {
		return st, false
	}
	c, err := g.cookie()
	if err != nil {
		return st, false
	}
	return st, st.Cookie == fingerprint(c)
}

func fingerprint(cookie string) string {
	h := sha256.Sum256([]byte(cookie))
	return hex.EncodeToString(h[:6])
}

// authenticated kinds prove the cookie works when they succeed; the puzzle
// page is public and proves nothing.
func authenticated(kind string) bool {
	return kind == "input" || kind == "answer" || strings.HasPrefix(kind, "leaderboard")
}

// isAuthFailure recognises AoC's responses to a missing or expired cookie:
// HTTP 400 on the input and answer endpoints ("Please log in to get your
// puzzle input", "please identify yourself"), and any non-200 page asking
// to log in.
func isAuthFailure(kind string, status int, body []byte) bool {
	if status == http.StatusOK || status == 0 {
		return false
	}
	if status == http.StatusBadRequest && (kind == "input" || kind == "answer") {
		return true
	}
	b := strings.ToLower(string(body))
	return strings.Contains(b, "please log in") || strings.Contains(b, "identify yourself")
}

// noteAuth records a rejection or, after an authenticated success, clears it.
func (g *Gateway) noteAuth(m Meta, cookie string, body []byte) error {
	switch {
	case isAuthFailure(m.Kind, m.Status, body):
		st := AuthState{Schema: AuthSchema, RejectedAt: m.FetchedAt, Status: m.Status, URL: m.URL, Cookie: fingerprint(cookie)}
		b, _ := json.MarshalIndent(st, "", "  ")
		if err := store.WriteFileAtomic(g.authPath(), append(b, '\n')); err != nil {
			return err
		}
		return fmt.Errorf("%w (HTTP %d from %s)", ErrAuth, m.Status, m.URL)
	case m.Status == http.StatusOK && authenticated(m.Kind):
		return g.ClearAuth()
	}
	return nil
}
