package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
)

// runTUI runs a command on a scripted terminal.
func (h *harness) runTUI(term *tui.Fake, args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	code := Run(context.Background(), Env{
		Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return h.env[k] }, Interactive: true,
		TUI: func() (tui.Terminal, func(), error) { return term, func() {}, nil },
	}, args)
	return out.String(), errb.String(), code
}

// The first run is a wizard: one question per screen, esc goes back with the
// answer kept, every answer is shown with what it does, and nothing is
// written before the review is confirmed.
func TestSetupWizard(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	repo := filepath.Join(t.TempDir(), "solutions")
	term := tui.NewFake()
	term.Type("me@example.invalid").Press(tui.KeyEnter). // contact
								Press(tui.KeyEsc).                                         // back from handholding...
								Press(tui.KeyEnter).                                       // ...the contact is kept
								Press(tui.KeyEnter).                                       // managed
								Press(tui.KeyCtrlU).Type(repo).Press(tui.KeyEnter).        // repo
								Press(tui.KeyEnter).                                       // language (default)
								Press(tui.KeyEnter).                                       // shared code: lib
								Press(tui.KeyEnter).                                       // store: file (the test agent is dead)
								Paste("s3cr3t").Press(tui.KeyEnter).                       // not a cookie: stays on the screen
								Press(tui.KeyCtrlU).Paste(testCookie).Press(tui.KeyEnter). // cookie
								Press(tui.KeyEnter).                                       // start at login: no
								Type("w").                                                 // review: write
								Type(" ")                                                  // results: any key
	out, e, code := h.runTUI(term, "setup")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s\n%s", code, out, e, term.Last())
	}
	for _, want := range []string{
		"step 1 of 8", "step 8 of 8", "[shared] paths = lib", "✓ Contact address", "sent in the User-Agent",
		"(hidden: 6 characters)", "✗ a session cookie consists of 0-9 and a-f", "Review", "Nothing is written yet",
		"✓ cookie stored (file store)", "Done", "aoc run 1",
	} {
		if !term.Saw(want) {
			t.Errorf("no frame shows %q; last:\n%s", want, term.Last())
		}
	}
	if term.Saw(testCookie[:16]) || term.Saw("s3cr3t") || strings.Contains(out+e, testCookie[:16]) {
		t.Fatal("cookie shown")
	}
	if p := h.profile(); p.Contact != "me@example.invalid" || p.Repo != repo || p.Level != "managed" {
		t.Fatalf("profile: %+v", p)
	}
	if b, _ := os.ReadFile(filepath.Join(h.env["AOC_CONFIG_DIR"], "secrets", "aoc-session")); strings.TrimSpace(string(b)) != testCookie {
		t.Fatal("cookie not stored")
	}
	if _, err := os.Stat(filepath.Join(repo, "d01")); err != nil {
		t.Fatal("day 1 not scaffolded")
	}
}

// Quitting the review writes nothing.
func TestSetupWizardQuitWritesNothing(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	repo := filepath.Join(t.TempDir(), "solutions")
	term := tui.NewFake()
	term.Type("me@example.invalid").Press(tui.KeyEnter, tui.KeyEnter, tui.KeyCtrlU).Type(repo).
		Press(tui.KeyEnter, tui.KeyEnter, tui.KeyEnter, tui.KeyEnter, tui.KeyEnter, tui.KeyEnter).Type("q")
	if _, e, code := h.runTUI(term, "setup"); code == 0 || !strings.Contains(e, "nothing was written") {
		t.Fatalf("%d %s\n%s", code, e, term.Last())
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatal("repo created")
	}
	if h.profile().Contact != "" {
		t.Fatal("profile written")
	}
	// ctrl-c anywhere also writes nothing.
	term = tui.NewFake()
	term.Type("me@example.invalid").Press(tui.KeyEnter, tui.KeyCtrlC)
	if _, _, code := h.runTUI(term, "setup"); code == 0 || h.profile().Contact != "" {
		t.Fatal("ctrl-c wrote the profile")
	}
}

// Later runs show every setting in one list: move, change, save; quitting
// with unsaved changes asks first.
func TestSetupSettingsList(t *testing.T) {
	h := newHarness(t, calendar.Unlock(2026, 1).Add(-time.Hour))
	repo := filepath.Join(t.TempDir(), "solutions")
	if _, e, code := h.run("setup", "-yes", "-contact", "me@example.invalid", "-repo", repo, "-lang", "go"); code != 0 {
		t.Fatal(e)
	}
	// Language is the fifth row: change it to node and save; then change
	// the contact, quit, and discard that.
	term := tui.NewFake()
	term.Press(tui.KeyDown, tui.KeyDown, tui.KeyDown, tui.KeyDown, tui.KeyEnter). // Language
											Press(tui.KeyDown, tui.KeyEnter). // node
											Type("s").Type(" ").              // save, results
											Press(tui.KeyUp, tui.KeyUp, tui.KeyUp, tui.KeyUp, tui.KeyEnter, tui.KeyCtrlU).Type("other@example.invalid").Press(tui.KeyEnter).
											Type("q").                                    // unsaved: asks
											Press(tui.KeyDown, tui.KeyDown, tui.KeyEnter) // discard
	out, e, code := h.runTUI(term, "setup")
	if code != 0 {
		t.Fatalf("%d\n%s\n%s\n%s", code, out, e, term.Last())
	}
	for _, want := range []string{"aoc settings", "SOLUTIONS", "SESSION COOKIE", "Language", "node", "unsaved changes", "✓ settings written", "Quit without saving them?"} {
		if !term.Saw(want) {
			t.Errorf("no frame shows %q; last:\n%s", want, term.Last())
		}
	}
	if p := h.profile(); p.Lang != "node" || p.Contact != "me@example.invalid" {
		t.Fatalf("profile: lang %q contact %q", p.Lang, p.Contact)
	}
}
