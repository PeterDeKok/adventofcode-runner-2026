package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team/teamtest"
)

func TestTeamCommands(t *testing.T) {
	teamtest.Isolate(t)
	h := newHarness(t, calendar.Unlock(2026, 2).Add(time.Hour))
	if _, e, code := h.run("team", "status"); code == 0 || !strings.Contains(e, "no team configured") {
		t.Fatalf("unconfigured: %d %s", code, e)
	}
	bare := teamtest.NewRepo(t, map[string]string{"team.toml": "schema = 1\nname = \"Invented\"\nleaderboard = \"4242\"\n[[members]]\nhandle = \"tester\"\naoc_id = 1\n"})
	prof := filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml")
	b, _ := os.ReadFile(prof)
	os.WriteFile(prof, append(b, []byte("[team]\nrepo = \""+bare+"\"\n")...), 0o600)

	h.srv.Solve("test-session", 1, 1)
	if out, e, code := h.run("team", "poll"); code != 0 || !strings.Contains(out, "committed and pushed") {
		t.Fatalf("poll: %d %s %s", code, out, e)
	}
	if out, e, code := h.run("team", "sync"); code != 0 || !strings.Contains(out, "tester") || !strings.Contains(out, "1*") {
		t.Fatalf("sync: %d %s %s", code, out, e)
	}
	os.Rename(bare, bare+".x")
	if _, e, code := h.run("team", "sync"); code == 0 || !strings.Contains(e, "no access") {
		t.Fatalf("sync without access: %d %s", code, e)
	}
	if out, _, code := h.run("team", "status"); code != 0 || !strings.Contains(out, "showing data from the last successful sync") || !strings.Contains(out, "1*") {
		t.Fatalf("status without access: %d %s", code, out)
	}

	// The timer: units written to the user's systemd dir, systemctl called.
	if _, e, code := h.run("team", "timer"); code == 0 || !strings.Contains(e, "fake server") {
		t.Fatalf("timer against a fake server: %d %s", code, e)
	}
	if out, _, code := h.run("team", "timer", "-print"); code != 0 || !strings.Contains(out, "team poll") || !strings.Contains(out, "AOC_DATA_DIR=") {
		t.Fatalf("timer -print: %d %s", code, out)
	}
	log := filepath.Join(t.TempDir(), "systemctl.log")
	fake := filepath.Join(t.TempDir(), "systemctl")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755)
	old := Systemctl
	Systemctl = fake
	t.Cleanup(func() { Systemctl = old })
	delete(h.env, "AOC_BASE_URL")
	delete(h.env, "AOC_FAKE_NOW")
	if out, e, code := h.run("team", "timer"); code != 0 || !strings.Contains(out, "installed") {
		t.Fatalf("timer: %d %s %s", code, out, e)
	}
	unit := filepath.Join(h.env["HOME"], ".config", "systemd", "user", "aoc-team-poll.timer")
	if _, err := os.Stat(unit); err != nil {
		t.Fatal(err)
	}
	if _, e, code := h.run("team", "timer", "-remove"); code != 0 {
		t.Fatal(e)
	}
	if _, err := os.Stat(unit); !os.IsNotExist(err) {
		t.Fatal("timer unit not removed")
	}
	calls, _ := os.ReadFile(log)
	if want := "--user daemon-reload\n--user enable --now aoc-team-poll.timer\n--user disable --now aoc-team-poll.timer\n--user daemon-reload\n"; string(calls) != want {
		t.Fatalf("systemctl calls:\n%s", calls)
	}
}
