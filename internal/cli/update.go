package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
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
					c.Printf("rolled back to the previous binary; restart a running `aoc serve` or `aoc watch`\n")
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
				c.Printf("installed %s (previous binary kept for `aoc update -rollback`); restart a running `aoc serve` or `aoc watch`\n", st.Latest)
				return nil
			}
		},
	})
	for _, cmd := range commands {
		if cmd.Name != "dev" {
			continue
		}
		cmd.Sub = append(cmd.Sub, &Command{
			Name: "release-key", Summary: "generate the release signing key (keep it off the repo)",
			Usage: "-out FILE",
			Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
				out := fs.String("out", "", "where to write the private key (0600; must not exist)")
				comment := fs.String("comment", "aoc release key", "comment for the public key line")
				return func([]string) error {
					if *out == "" {
						return usageErr("-out is required")
					}
					priv, pub, err := update.GenerateKey(*comment)
					if err != nil {
						return err
					}
					if err := os.MkdirAll(filepath.Dir(*out), 0o700); err != nil {
						return err
					}
					f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
					if err != nil {
						return err
					}
					if _, err := f.Write(priv); err != nil {
						f.Close()
						return err
					}
					if err := f.Close(); err != nil {
						return err
					}
					c.Printf("private key: %s (back it up; never commit it)\nadd this line to internal/update/release.pub:\n%s", *out, pub)
					return nil
				}
			},
		}, &Command{
			Name: "sign-release", Summary: "sign a release's SHA256SUMS (writes SHA256SUMS.sig)",
			Usage: "-key FILE SHA256SUMS",
			Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
				keyFile := fs.String("key", "", "private release key")
				return func(args []string) error {
					if *keyFile == "" || len(args) != 1 {
						return usageErr("want -key FILE SHA256SUMS")
					}
					kb, err := os.ReadFile(*keyFile)
					if err != nil {
						return err
					}
					priv, err := update.ParsePrivateKey(kb)
					if err != nil {
						return err
					}
					sums, err := os.ReadFile(args[0])
					if err != nil {
						return err
					}
					sig := update.Sign(priv, sums)
					// Installed binaries trust the keys this build embeds; a key
					// they do not know would make the release uninstallable.
					if _, err := update.Verify(update.TrustedKeys(), sums, sig); err != nil {
						return fmt.Errorf("this key is not in internal/update/release.pub: %w", err)
					}
					if err := os.WriteFile(args[0]+".sig", sig, 0o644); err != nil {
						return err
					}
					c.Printf("signed %s with key %s\n", args[0], strings.Fields(string(sig))[1])
					return nil
				}
			},
		})
	}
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
// after an install, which takes effect on the next start.
func AutoUpdate(ctx context.Context, c *Ctx, a *app.App, busy func() bool, onInstall func(update.State)) {
	u, err := updaterFor(c, a)
	if err != nil || !u.Release || u.Policy.Mode == update.ModeOff {
		return
	}
	for {
		st, installed, err := u.Auto(ctx, busy)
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
