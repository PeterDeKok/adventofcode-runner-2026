package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update/updatetest"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// asRelease makes this test process look like release binary v.
func asRelease(t *testing.T, v string) {
	oldV, oldC := version.Version, version.Channel
	version.Version, version.Channel = v, "release"
	t.Cleanup(func() { version.Version, version.Channel = oldV, oldC })
}

func standInVersion(t *testing.T, exe string) string {
	out, err := exec.Command(exe).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(out))[1]
}

func TestUpdateCommand(t *testing.T) {
	rs := updatetest.New(t)
	rs.Publish("v0.2.0")
	asRelease(t, "v0.1.0")
	h := newHarness(t, calendar.Unlock(2026, 1))
	exe := updatetest.Exe(t, "v0.1.0")
	h.env["AOC_UPDATE_URL"], h.env["AOC_UPDATE_EXE"] = rs.URL, exe

	if out, e, code := h.run("update", "-check"); code != 0 || !strings.Contains(out, "v0.2.0 is available (you have v0.1.0)") {
		t.Fatalf("check: %d\n%s%s", code, out, e)
	}
	if _, e, code := h.run("update"); code == 0 || !strings.Contains(e, "pass -yes") {
		t.Fatalf("installed without confirmation: %d %s", code, e)
	}
	if out, e, code := h.run("update", "-yes"); code != 0 || !strings.Contains(out, "installed v0.2.0") {
		t.Fatalf("install: %d\n%s%s", code, out, e)
	}
	if v := standInVersion(t, exe); v != "v0.2.0" {
		t.Fatalf("binary is %s", v)
	}
	version.Version = "v0.2.0"
	if out, _, code := h.run("update"); code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("after install: %d %s", code, out)
	}
	if _, e, code := h.run("update", "-rollback"); code != 0 {
		t.Fatalf("rollback: %s", e)
	}
	if v := standInVersion(t, exe); v != "v0.1.0" {
		t.Fatalf("after rollback the binary is %s", v)
	}

	// Source builds never replace themselves.
	version.Channel = "source"
	version.Version = "v0.1.0"
	if _, e, code := h.run("update", "-yes"); code == 0 || !strings.Contains(e, "built from source") {
		t.Fatalf("source build: %d %s", code, e)
	}
}

func TestReleaseKeyTools(t *testing.T) {
	updatetest.New(t) // trusts its own key only
	h := newHarness(t, calendar.Unlock(2026, 1))
	key := filepath.Join(t.TempDir(), "k", "release.key")
	out, e, code := h.run("dev", "release-key", "-out", key)
	if code != 0 || !strings.Contains(out, "ed25519 ") {
		t.Fatalf("%d %s %s", code, out, e)
	}
	if st, _ := os.Stat(key); st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", st.Mode().Perm())
	}
	if _, _, code := h.run("dev", "release-key", "-out", key); code == 0 {
		t.Fatal("overwrote an existing key")
	}
	sums := filepath.Join(t.TempDir(), "SHA256SUMS")
	os.WriteFile(sums, []byte("abc  aoc_linux_amd64.tar.gz\n"), 0o644)
	// A key the binaries do not embed would make the release uninstallable.
	if _, e, code := h.run("dev", "sign-release", "-key", key, sums); code == 0 || !strings.Contains(e, "not in internal/update/release.pub") {
		t.Fatalf("signed with an unembedded key: %d %s", code, e)
	}
	if _, err := os.Stat(sums + ".sig"); err == nil {
		t.Fatal("signature written anyway")
	}
}

func TestUpdatePolicyFromProfile(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1))
	cfg := filepath.Join(h.env["AOC_CONFIG_DIR"], "profile.toml")
	os.WriteFile(cfg, []byte(`schema = 1
[update]
mode = "auto"

[[update.quiet]]
from = "19:00"
to = "23:30"
tz = "Europe/Amsterdam"
weekdays = ["mon", "wed"]
note = "climbing"

[[update.quiet]]
from = "08:00"
to = "09:00"
`), 0o600)
	a, err := (&Ctx{Env: Env{Getenv: func(k string) string { return h.env[k] }}}).App()
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Config.UpdatePolicy()
	if err != nil || len(p.Windows) != 3 || p.Windows[1].Note != "climbing" || p.Mode != "auto" {
		t.Fatalf("%+v %v", p, err)
	}
	os.WriteFile(cfg, []byte("schema = 1\n[update]\nmode = \"sometimes\"\n"), 0o600)
	if _, _, code := h.run("status"); code == 0 {
		t.Fatal("bad update.mode accepted")
	}
	os.WriteFile(cfg, []byte("schema = 1\n[update]\nunlock_quiet = false\n[[update.quiet]]\nfrom = \"25:00\"\nto = \"01:00\"\n"), 0o600)
	if _, e, code := h.run("status"); code == 0 || !strings.Contains(e, "update.quiet[0]") {
		t.Fatalf("bad window accepted: %s", e)
	}
}
