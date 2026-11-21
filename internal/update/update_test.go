package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
)

// fakeBinary is a stand-in for aoc that prints its version.
func fakeBinary(v string) []byte {
	return []byte("#!/bin/sh\necho \"aoc " + v + " (test, x/y, dashboard embedded)\"\n")
}

type releaseServer struct {
	latest   string
	files    map[string]map[string][]byte // tag -> file -> content
	requests atomic.Int32
	url      string
}

func newReleaseServer(t *testing.T) *releaseServer {
	rs := &releaseServer{files: map[string]map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.requests.Add(1)
		if r.URL.Path == "/releases/latest" {
			if rs.latest == "" {
				http.NotFound(w, r)
				return
			}
			http.Redirect(w, r, "/releases/tag/"+rs.latest, http.StatusFound)
			return
		}
		var tag, file string
		if _, err := fmt.Sscanf(strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/releases/download/"), "/", " "), "%s %s", &tag, &file); err == nil {
			if b, ok := rs.files[tag][file]; ok {
				w.Write(b)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	rs.url = srv.URL + "/releases"
	return rs
}

// publish adds a signed release for linux/amd64 with a fake binary.
func (rs *releaseServer) publish(tag string, priv ed25519.PrivateKey, binary []byte) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "aoc", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg})
	tw.Write(binary)
	tw.Close()
	gz.Close()
	sum := sha256.Sum256(buf.Bytes())
	sums := []byte(fmt.Sprintf("%x  aoc_linux_amd64.tar.gz\n", sum))
	rs.files[tag] = map[string][]byte{
		"aoc_linux_amd64.tar.gz": buf.Bytes(),
		"SHA256SUMS":             sums,
		"SHA256SUMS.sig":         Sign(priv, sums),
	}
	rs.latest = tag
}

func key(t *testing.T) (ed25519.PrivateKey, ed25519.PublicKey) {
	privFile, pubLine, err := GenerateKey("test")
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ParsePrivateKey(privFile)
	if err != nil {
		t.Fatal(err)
	}
	pubs, err := ParsePublicKeys(pubLine)
	if err != nil || len(pubs) != 1 {
		t.Fatal(pubs, err)
	}
	return priv, pubs[0]
}

type rig struct {
	u   *Updater
	rs  *releaseServer
	clk *clock.Fake
	exe string
}

func newRig(t *testing.T, current string) (*rig, ed25519.PrivateKey) {
	priv, pub := key(t)
	rs := newReleaseServer(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "aoc")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, fakeBinary(current), 0o755)
	clk := clock.NewFake(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC))
	u := &Updater{
		BaseURL: rs.url, Current: current, Release: true, Keys: []ed25519.PublicKey{pub},
		Exe: exe, DataDir: filepath.Join(dir, "data"), Clock: clk, GOOS: "linux", GOARCH: "amd64",
		Policy: Policy{Mode: ModeAuto, Windows: []Window{UnlockWindow}},
	}
	return &rig{u: u, rs: rs, clk: clk, exe: exe}, priv
}

func (r *rig) installed(t *testing.T) string {
	out, err := exec.Command(r.exe).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(out))[1]
}

func TestAutoInstallsASignedReleaseAndRollsBack(t *testing.T) {
	r, priv := newRig(t, "v0.1.0")
	r.rs.publish("v0.2.0", priv, fakeBinary("v0.2.0"))
	st, installed, err := r.u.Auto(context.Background(), nil)
	if err != nil || !installed || st.AppliedTo != "v0.2.0" || st.AppliedFrom != "v0.1.0" {
		t.Fatalf("auto: %+v %v %v", st, installed, err)
	}
	if got := r.installed(t); got != "v0.2.0" {
		t.Fatalf("installed %s", got)
	}
	if b, _ := os.ReadFile(r.exe + ".prev"); !bytes.Equal(b, fakeBinary("v0.1.0")) {
		t.Fatal("previous binary not kept")
	}
	if entries, _ := os.ReadDir(filepath.Dir(r.exe)); len(entries) != 2 {
		t.Fatalf("leftover files: %v", entries)
	}

	// The new binary rolls back; the version is then skipped automatically.
	r.u.Current = "v0.2.0"
	st, err = r.u.Rollback()
	if err != nil || st.Skip != "v0.2.0" || r.installed(t) != "v0.1.0" {
		t.Fatalf("rollback: %+v %v (installed %s)", st, err, r.installed(t))
	}
	r.u.Current = "v0.1.0"
	if d := r.u.Decide(st, false); d.Install || !strings.Contains(d.Reason, "rolled back") {
		t.Fatalf("rolled-back version reinstalled: %+v", d)
	}
}

func TestChecksAtMostDaily(t *testing.T) {
	r, priv := newRig(t, "v0.1.0")
	r.u.Policy.Mode = ModeNotify
	r.rs.publish("v0.2.0", priv, fakeBinary("v0.2.0"))
	for range 10 {
		if _, installed, err := r.u.Auto(context.Background(), nil); err != nil || installed {
			t.Fatalf("notify mode installed or failed: %v %v", installed, err)
		}
		r.clk.Advance(time.Hour)
	}
	if n := r.rs.requests.Load(); n != 1 {
		t.Fatalf("%d requests in 10 hours; want 1", n)
	}
	r.clk.Advance(15 * time.Hour)
	r.u.Auto(context.Background(), nil)
	if n := r.rs.requests.Load(); n != 2 {
		t.Fatalf("%d requests after a day; want 2", n)
	}
	st, _ := r.u.Load()
	if !r.u.Available(st) || r.installed(t) != "v0.1.0" {
		t.Fatalf("notify: %+v", st)
	}
	r.u.Policy.Mode = ModeOff
	r.clk.Advance(48 * time.Hour)
	r.u.Auto(context.Background(), nil)
	if n := r.rs.requests.Load(); n != 2 {
		t.Fatal("off mode checked")
	}
}

// Security: nothing is installed unless SHA256SUMS is signed by an embedded
// key and the archive matches it.
func TestRefusesUnsignedOrTamperedReleases(t *testing.T) {
	cases := map[string]func(rs *releaseServer, priv ed25519.PrivateKey){
		"no signature": func(rs *releaseServer, _ ed25519.PrivateKey) { delete(rs.files["v0.2.0"], "SHA256SUMS.sig") },
		"other key": func(rs *releaseServer, _ ed25519.PrivateKey) {
			other, _, _ := GenerateKey("x")
			p, _ := ParsePrivateKey(other)
			rs.files["v0.2.0"]["SHA256SUMS.sig"] = Sign(p, rs.files["v0.2.0"]["SHA256SUMS"])
		},
		"sums changed after signing": func(rs *releaseServer, _ ed25519.PrivateKey) {
			rs.files["v0.2.0"]["SHA256SUMS"] = append(rs.files["v0.2.0"]["SHA256SUMS"], []byte("x  y\n")...)
		},
		"archive tampered": func(rs *releaseServer, _ ed25519.PrivateKey) {
			rs.files["v0.2.0"]["aoc_linux_amd64.tar.gz"] = append(rs.files["v0.2.0"]["aoc_linux_amd64.tar.gz"], 0)
		},
		"wrong binary inside": func(rs *releaseServer, priv ed25519.PrivateKey) {
			rs.publish("v0.2.0", priv, fakeBinary("v0.1.5"))
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			r, priv := newRig(t, "v0.1.0")
			r.rs.publish("v0.2.0", priv, fakeBinary("v0.2.0"))
			spoil(r.rs, priv)
			_, installed, err := r.u.Auto(context.Background(), nil)
			if err == nil || installed || r.installed(t) != "v0.1.0" {
				t.Fatalf("installed despite %s: %v", name, err)
			}
			if _, err := os.Stat(r.exe + ".prev"); err == nil {
				t.Fatal("previous binary moved aside for a refused update")
			}
		})
	}
	// No embedded keys at all: refuse, say why.
	r, priv := newRig(t, "v0.1.0")
	r.u.Keys = nil
	r.rs.publish("v0.2.0", priv, fakeBinary("v0.2.0"))
	if _, err := r.u.Apply(context.Background(), "v0.2.0"); !errors.Is(err, ErrUnsigned) || !strings.Contains(err.Error(), "embeds no release keys") {
		t.Fatalf("no keys: %v", err)
	}
}

func TestPolicyBlocksInstalling(t *testing.T) {
	r, priv := newRig(t, "v1.4.0")
	r.rs.publish("v1.5.0", priv, fakeBinary("v1.5.0"))
	st, _ := r.u.Check(context.Background(), true)

	to := func(at time.Time) { r.clk.Advance(at.Sub(r.clk.Now())) }
	// A user window crossing midnight in another zone, Fridays only.
	r.u.Policy.Windows = append(r.u.Policy.Windows, Window{From: "22:00", To: "02:00", TZ: "Europe/Amsterdam", Weekdays: []string{"fri"}, Note: "gaming"})
	to(time.Date(2026, 12, 5, 0, 30, 0, 0, time.UTC)) // Sat 01:30 Amsterdam: Friday's window
	if d := r.u.Decide(st, false); d.Install || !strings.Contains(d.Reason, "gaming") {
		t.Fatalf("friday night window: %+v", d)
	}
	// The unlock window (December, 04:30-07:00 UTC).
	to(time.Date(2026, 12, 5, 5, 0, 3, 0, time.UTC))
	if d := r.u.Decide(st, false); d.Install || !strings.Contains(d.Reason, "puzzle unlock") {
		t.Fatalf("unlock window: %+v", d)
	}
	to(time.Date(2026, 12, 6, 0, 30, 0, 0, time.UTC)) // Sun 01:30: Saturday's, not listed
	if d := r.u.Decide(st, false); !d.Install {
		t.Fatalf("saturday night blocked: %+v", d)
	}
	if d := r.u.Decide(st, true); d.Install || d.Reason != "a command is running" {
		t.Fatalf("busy: %+v", d)
	}
	// Major versions wait for confirmation; source builds never install.
	r.rs.publish("v2.0.0", priv, fakeBinary("v2.0.0"))
	st, _ = r.u.Check(context.Background(), true)
	if d := r.u.Decide(st, false); d.Install || !st.Major {
		t.Fatalf("major: %+v %+v", d, st)
	}
	if st, err := r.u.Apply(context.Background(), "v2.0.0"); err != nil || st.AppliedTo != "v2.0.0" {
		t.Fatalf("confirmed major: %+v %v", st, err)
	}
	r.u.Release = false
	if _, err := r.u.Apply(context.Background(), "v2.0.0"); !errors.Is(err, ErrSourceBuild) {
		t.Fatalf("source build: %v", err)
	}
}

func TestSemverAndWindows(t *testing.T) {
	less := [][2]string{{"v0.9.9", "v0.10.0"}, {"v1.0.0-rc.1", "v1.0.0"}, {"v1.2.3", "v2.0.0"}}
	for _, p := range less {
		a, _ := ParseSemver(p[0])
		b, _ := ParseSemver(p[1])
		if !a.Less(b) || b.Less(a) {
			t.Errorf("%s < %s", p[0], p[1])
		}
	}
	for _, bad := range []string{"1.2.3", "v1.2", "v01.2.3", "a9ecf8d-dirty", "v1.2.3.4"} {
		if _, err := ParseSemver(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	for _, w := range []Window{{From: "25:00", To: "01:00"}, {From: "01:00", To: "02:00", TZ: "Mars/Base"}, {From: "01:00", To: "02:00", Months: []int{13}}, {From: "01:00", To: "02:00", Weekdays: []string{"someday"}}} {
		if w.Check() == nil {
			t.Errorf("%+v accepted", w)
		}
	}
	w := UnlockWindow
	if !w.Contains(time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC)) || w.Contains(time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)) || w.Contains(time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)) {
		t.Error("unlock window bounds")
	}
}

// Tests never reach GitHub.
func TestOnlyLoopbackUnderTest(t *testing.T) {
	u := &Updater{BaseURL: ReleasesURL, Current: "v0.1.0", Release: true, DataDir: t.TempDir()}
	if _, err := u.Check(context.Background(), true); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("reached for github.com under go test: %v", err)
	}
}

// A release that fails to install is not retried every hour.
func TestFailedInstallWaitsADay(t *testing.T) {
	r, priv := newRig(t, "v0.1.0")
	r.rs.publish("v0.2.0", priv, fakeBinary("v0.2.0"))
	delete(r.rs.files["v0.2.0"], "SHA256SUMS")
	if _, _, err := r.u.Auto(context.Background(), nil); err == nil {
		t.Fatal("install of a broken release succeeded")
	}
	n := r.rs.requests.Load()
	for range 23 {
		r.clk.Advance(time.Hour)
		if _, installed, err := r.u.Auto(context.Background(), nil); installed || err != nil {
			t.Fatalf("retried within a day: %v %v", installed, err)
		}
	}
	if r.rs.requests.Load() != n {
		t.Fatalf("%d requests while waiting", r.rs.requests.Load()-n)
	}
	r.rs.publish("v0.2.0", priv, fakeBinary("v0.2.0")) // fixed upstream
	r.clk.Advance(time.Hour)
	if _, installed, err := r.u.Auto(context.Background(), nil); !installed || err != nil {
		t.Fatalf("not retried after a day: %v %v", installed, err)
	}
}
