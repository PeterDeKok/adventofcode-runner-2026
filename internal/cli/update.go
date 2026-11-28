package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vmimage"
)

func init() {
	register(&Command{
		Name: "update", Summary: "check for a new release and install it (release binaries; asks first)",
		Usage: "[-check] [-rollback] [-yes]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			check := fs.Bool("check", false, "only check and report")
			rollback := fs.Bool("rollback", false, "go back to the previous binary")
			yes := fs.Bool("yes", false, "install without asking")
			return func(args []string) error {
				a, err := c.App()
				if err != nil {
					return err
				}
				u, err := updaterFor(c, a)
				if err != nil {
					return err
				}
				if *rollback {
					if _, err := u.Rollback(); err != nil {
						return err
					}
					c.Printf("rolled back to the previous binary; restart a running daemon (aoc daemon restart)\n")
					return nil
				}
				st, err := u.Check(c, true)
				if err != nil {
					return err
				}
				if !u.Available(st) {
					c.Printf("up to date: %s (latest release %s)\n", version.String(), first(st.Latest, "none"))
					return nil
				}
				c.Printf("%s is available (you have %s)\n", st.Latest, u.Current)
				if *check {
					return nil
				}
				if !u.Release {
					return update.ErrSourceBuild
				}
				if w, ok := u.Policy.Quiet(u.Clock.Now()); ok {
					c.Printf("note: inside quiet window %s; installing anyway because you asked\n", w)
				}
				prompt := fmt.Sprintf("Install %s?", st.Latest)
				if st.Major {
					prompt = fmt.Sprintf("Install %s? It is a new major version: file formats may change.", st.Latest)
				}
				if !*yes {
					if c.Confirm == nil {
						return errors.New("pass -yes to install without a prompt")
					}
					ok, err := c.Confirm(prompt)
					if err != nil || !ok {
						return err
					}
				}
				if _, err := u.Apply(c, st.Latest); err != nil {
					return err
				}
				c.Printf("installed %s (previous binary kept for `aoc update -rollback`); restart a running daemon (aoc daemon restart)\n", st.Latest)
				return nil
			}
		},
	})
	for _, cmd := range commands {
		if cmd.Name != "dev" {
			continue
		}
		cmd.Sub = append(cmd.Sub, &Command{
			Name: "release-key", Summary: "check a release public key (ssh-ed25519) and print the line for internal/update/release.pub",
			Usage: "-pub FILE",
			Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
				pubFile := fs.String("pub", "", "the release key's OpenSSH public key file (e.g. exported from Bitwarden)")
				return func([]string) error {
					if *pubFile == "" {
						return usageErr("-pub is required")
					}
					b, err := os.ReadFile(*pubFile)
					if err != nil {
						return err
					}
					pub, err := update.ParsePublicKey(strings.TrimSpace(string(b)))
					if err != nil {
						return err
					}
					f := strings.Fields(string(b))
					line := update.PublicKeyLine(pub, strings.Join(f[2:], " "))
					c.Printf("key %s\n", update.KeyID(pub))
					trusted := false
					for _, k := range update.TrustedKeys() {
						trusted = trusted || k.Equal(pub)
					}
					if trusted {
						c.Printf("this binary already trusts it\n")
					} else {
						c.Printf("add this line to internal/update/release.pub and commit it:\n%s\n", line)
					}
					switch inAgent(c, line) {
					case "yes":
						c.Printf("your SSH agent holds the private key: make dist can sign\n")
					case "no":
						c.Printf("note: your SSH agent ($SSH_AUTH_SOCK) does not offer this key; unlock it (e.g. in Bitwarden) before make dist\n")
					}
					return nil
				}
			},
		}, &Command{
			Name: "sign-release", Summary: "sign a release's SHA256SUMS with ssh-keygen (writes SHA256SUMS.sig)",
			Usage: "-key FILE SHA256SUMS",
			Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
				keyFile := fs.String("key", "", "the release key: its public key file (private key in your SSH agent), or a private key file")
				return func(args []string) error {
					if *keyFile == "" || len(args) != 1 {
						return usageErr("want -key FILE SHA256SUMS")
					}
					sums, err := os.ReadFile(args[0])
					if err != nil {
						return err
					}
					sigPath := args[0] + ".sig"
					os.Remove(sigPath) // ssh-keygen does not overwrite
					// ssh-keygen talks to the agent (or reads the key file);
					// aoc never sees the private key.
					cmd := exec.CommandContext(c, "ssh-keygen", "-q", "-Y", "sign", "-n", update.Namespace, "-f", *keyFile, args[0])
					cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stderr, c.Stderr
					if err := cmd.Run(); err != nil {
						return fmt.Errorf("ssh-keygen -Y sign: %w", err)
					}
					sig, err := os.ReadFile(sigPath)
					if err != nil {
						return err
					}
					// Installed binaries trust the keys this build embeds; a key
					// they do not know would make the release uninstallable.
					id, err := update.Verify(update.TrustedKeys(), sums, sig)
					if err != nil {
						os.Remove(sigPath)
						return fmt.Errorf("not signed by a key in internal/update/release.pub: %w", err)
					}
					c.Printf("signed %s with key %s\n", args[0], id)
					return nil
				}
			},
		})
	}
}

// inAgent reports whether the SSH agent offers the key: yes, no, or ""
// (no agent, or ssh-add missing).
func inAgent(c *Ctx, line string) string {
	if c.Getenv("SSH_AUTH_SOCK") == "" {
		return ""
	}
	out, err := exec.CommandContext(c, "ssh-add", "-L").Output()
	if err != nil && len(out) == 0 {
		return "no"
	}
	blob := strings.Fields(line)[1]
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[1] == blob {
			return "yes"
		}
	}
	return "no"
}

// updaterFor builds the updater; in a rehearsal (AOC_UPDATE_URL set),
// AOC_UPDATE_EXE names the binary to replace instead of the running one.
func updaterFor(c *Ctx, a *app.App) (*update.Updater, error) {
	u, err := a.Updater()
	if err != nil {
		return nil, err
	}
	if a.UpdateURL != "" {
		u.Exe = c.Getenv("AOC_UPDATE_EXE")
	}
	return u, nil
}

// afterCommand prints update news on stderr, from update.json only (no
// network): a newer release, or this version running for the first time.
func afterCommand(c *Ctx, name string) {
	if c.app == nil || !c.Interactive || name == "update" || name == "version" {
		return
	}
	u, err := updaterFor(c, c.app)
	if err != nil || !u.Release {
		return
	}
	st, err := u.Load()
	if err != nil {
		return
	}
	if st.SeenVersion != u.Current {
		prev := st.SeenVersion
		news := newTemplates(st)
		u.Note(func(s *update.State) { s.SeenVersion, s.Langs = u.Current, scaffold.Langs })
		if prev != "" {
			fmt.Fprintf(c.Stderr, "aoc is now %s (was %s)%s\n", u.Current, prev, news)
		}
		return
	}
	if u.Available(st) && st.Latest != st.Skip {
		how := "it installs automatically outside quiet windows"
		if u.Policy.Mode != update.ModeAuto || st.Major {
			how = "`aoc update` installs it"
		}
		fmt.Fprintf(c.Stderr, "aoc %s is available (you have %s); %s\n", st.Latest, u.Current, how)
	}
}

func newTemplates(st update.State) string {
	if st.Langs == nil {
		return ""
	}
	var added []string
	for _, l := range scaffold.Langs {
		known := false
		for _, k := range st.Langs {
			known = known || k == l
		}
		if !known {
			added = append(added, l)
		}
	}
	if len(added) == 0 {
		return ""
	}
	return fmt.Sprintf("; new templates: %s (aoc setup -lang …, then aoc new)", strings.Join(added, ", "))
}

// updateHint reacts to an error that a newer aoc may fix: a file written by a
// newer version. It checks for a release right away (release builds).
func updateHint(c *Ctx, err error) {
	if !errors.Is(err, store.ErrNewerSchema) {
		return
	}
	fmt.Fprintf(c.Stderr, "hint: a newer aoc wrote this file; `aoc update` installs the latest release\n")
	checkNow(c)
}

// checkNow does a forced check (short timeout) and reports a newer release.
func checkNow(c *Ctx) {
	if c.app == nil {
		return
	}
	u, err := updaterFor(c, c.app)
	if err != nil || !u.Release || u.Policy.Mode == update.ModeOff {
		return
	}
	ctx, cancel := context.WithTimeout(c, 10*time.Second)
	defer cancel()
	if st, err := u.Check(ctx, true); err == nil && u.Available(st) {
		fmt.Fprintf(c.Stderr, "hint: %s is available (you have %s): aoc update\n", st.Latest, u.Current)
	}
}

// AutoUpdate runs the self-updater in the background of a long-running
// command (serve, watch): one pass now, then hourly. Checks happen at most
// daily; installs follow the policy and skip while busy. onInstall is called
// after an install, which takes effect on the next start. Each check also
// looks at the latest release's executor recipes (the same schedule); when
// they change, the daemon's image builder is asked to look.
func AutoUpdate(ctx context.Context, c *Ctx, a *app.App, busy func() bool, onInstall func(update.State)) {
	u, err := updaterFor(c, a)
	if err != nil || !u.Release || u.Policy.Mode == update.ModeOff {
		return
	}
	for {
		before, _ := u.Load()
		st, installed, err := u.Auto(ctx, busy)
		if st.CheckedAt.After(before.CheckedAt) {
			refreshRecipes(ctx, a.DataDir(), a.Clock.Now(), a.Log, u)
		}
		switch {
		case err != nil && ctx.Err() == nil:
			a.Log.Warn("self-update", "err", err)
		case installed:
			a.Log.Info("self-update installed; restart to use it", "version", st.AppliedTo)
			if onInstall != nil {
				onInstall(st)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-a.Clock.After(time.Hour):
		}
	}
}

// refreshRecipes rides along with an update check: the latest release's
// executors.toml, kept when it changed; a changed recipe kicks the
// daemon's image builder (which rebuilds when nothing runs).
func refreshRecipes(ctx context.Context, dataDir string, now time.Time, log *slog.Logger, src vmimage.ReleaseSource) {
	before, _ := vmimage.KeptRelease(dataDir)
	rel, note, err := vmimage.RefreshRelease(ctx, src, dataDir, now)
	switch {
	case err != nil:
		log.Warn("executor recipes", "err", err)
		return
	case note != "":
		log.Info("executor recipes", "note", note)
	}
	if rel != nil && (before == nil || before.Tag != rel.Tag) {
		log.Info("executor recipes: from release", "tag", rel.Tag)
		if DaemonBuildVM != nil {
			DaemonBuildVM()
		}
	}
}
