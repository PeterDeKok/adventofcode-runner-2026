package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
)

const settingsCookie = "53616c7465645f5f" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func field(p cli.SettingsPage, key string) (cli.FieldView, bool) {
	for _, f := range p.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return cli.FieldView{}, false
}

// The dashboard edits the settings `aoc setup` edits, except the ones that
// change which code runs or where credentials go; a save restarts the
// daemon (the cookie travels through the hand-over).
func TestDashboardSettings(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "no-agent-in-tests.sock"))
	r := newRig(t, calendar.Unlock(2026, 1))
	restarted := make(chan string, 1)
	r.s.ReExec = func(tok string) error { restarted <- tok; return nil }

	var page cli.SettingsPage
	r.api("GET", "/api/settings", nil, &page)
	for key, cliOnly := range map[string]bool{"contact": false, "repo": true, "level": true, "lang": true, "store": false, "cookie": false, "autostart": true, "update": false, "notify_unlock": false, "output_cap": false} {
		f, ok := field(page, key)
		if !ok || f.CLIOnly != cliOnly {
			t.Errorf("%s: shown %v, cliOnly %v", key, ok, f.CLIOnly)
		}
	}
	if f, _ := field(page, "cookie"); f.Value != "" || f.Kind != "secret" {
		t.Fatalf("cookie field: %+v", f)
	}

	// CLI-only settings are refused (an unchanged value is fine); nothing is written.
	repo, _ := field(page, "repo")
	before, _ := os.ReadDir(repo.Value)
	repoEntries := len(before)
	for _, body := range []map[string]string{{"repo": "/tmp/elsewhere"}, {"run": "sh -c evil"}, {"bogus": "1"}} {
		w := r.do("PUT", "/api/settings", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]any{"values": body})
		if w.Code != http.StatusBadRequest {
			t.Errorf("%v: %d %s", body, w.Code, w.Body)
		}
	}
	// Not from a foreign origin.
	if w := r.do("PUT", "/api/settings", "127.0.0.1:8026", "https://evil.example", r.s.Token, map[string]any{"values": map[string]string{"contact": "x@evil.example"}}); w.Code != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", w.Code)
	}

	var resp struct {
		Results    []cli.Result     `json:"results"`
		Error      string           `json:"error"`
		Restarting bool             `json:"restarting"`
		Settings   cli.SettingsPage `json:"settings"`
	}
	r.api("PUT", "/api/settings", map[string]any{"values": map[string]string{
		"contact": "me@example.invalid", "repo": repo.Value, "store": "file", "cookie": settingsCookie, "update": "notify",
		"notify_unlock": "yes", "output_cap": "64",
	}}, &resp)
	if resp.Error != "" || !resp.Restarting {
		t.Fatalf("save: %+v", resp)
	}
	select {
	case tok := <-restarted:
		if tok != r.s.Token {
			t.Fatal("restart with another token")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no restart after the save")
	}
	var p config.Profile
	b, _ := os.ReadFile(r.s.App.Config.ProfilePath())
	if err := tomlx.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	if p.Contact != "me@example.invalid" || p.Update.Mode != "notify" || p.Secret.Store != "file" || !p.NotifyUnlock || p.OutputCap != 64 {
		t.Fatalf("profile: %+v", p)
	}
	// The default year changes only as its own setting, never as a side
	// effect of a save.
	if p.Year != 2026 || p.Years != nil {
		t.Fatalf("a save changed the default year or a year's repo: %+v", p)
	}
	if st, _, _, _ := r.s.keeper.snapshot(); st != CookieUnlocked {
		t.Fatalf("keeper: %s", st)
	}
	if v, _ := r.s.keeper.Get("aoc-session"); v != settingsCookie {
		t.Fatal("the daemon does not hold the new cookie (the hand-over would lose it)")
	}
	if entries, _ := os.ReadDir(repo.Value); len(entries) != repoEntries {
		t.Fatal("the dashboard wrote to the solution repo")
	}
	stored, _ := os.ReadFile(filepath.Join(r.s.App.Config.SecretsDir(), "aoc-session"))
	if strings.TrimSpace(string(stored)) != settingsCookie {
		t.Fatal("cookie not stored")
	}
	if strings.Contains(r.do("GET", "/api/settings", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, nil).Body.String(), settingsCookie[:20]) {
		t.Fatal("the cookie is served back")
	}

	r.api("PUT", "/api/settings", map[string]any{"values": map[string]string{"default_year": "current"}}, &resp)
	if resp.Error != "" || !resp.Restarting {
		t.Fatalf("default year: %+v", resp)
	}
	select {
	case <-restarted:
	case <-time.After(10 * time.Second):
		t.Fatal("no restart after the default year changed")
	}
	b, _ = os.ReadFile(r.s.App.Config.ProfilePath())
	if p = (config.Profile{}); tomlx.Unmarshal(b, &p) != nil || p.Year != 0 || p.Contact != "me@example.invalid" {
		t.Fatalf("default year current: %+v", p)
	}
	if w := r.do("PUT", "/api/settings", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]any{"values": map[string]string{"default_year": "1999"}}); w.Code != http.StatusBadRequest {
		t.Fatalf("default year 1999: %d", w.Code)
	}

	// Not while a command runs.
	r.s.claim([]string{"run", "1"})
	if w := r.do("PUT", "/api/settings", "127.0.0.1:8026", "http://127.0.0.1:8026", r.s.Token, map[string]any{"values": map[string]string{"update": "off"}}); w.Code != http.StatusConflict {
		t.Fatalf("saved while busy: %d", w.Code)
	}
	r.s.release()
}
