package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

func init() {
	register(&Command{
		Name: "setup", Summary: "write the profile, prepare the solution repo and scaffold a day (asks; every answer is also a flag)",
		Usage: "[-contact ADDR] [-repo DIR] [-level managed|assisted|byo] [-lang go|node] [-day N] [-yes]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			var o setupOpts
			fs.StringVar(&o.contact, "contact", "", "contact address sent in the User-Agent to adventofcode.com (required)")
			fs.StringVar(&o.repo, "repo", "", "solution repo directory (default ~/adventofcode-YEAR; created if missing)")
			fs.StringVar(&o.level, "level", "", "handholding: managed (scaffolded days), assisted (your commands), byo (existing aoc.toml or Makefile)")
			fs.StringVar(&o.lang, "lang", "", "managed: template language, go or node")
			fs.StringVar(&o.layout, "layout", "", "managed: day directory pattern (default d{dd})")
			fs.StringVar(&o.executor, "executor", "", "assisted: executor (go or node)")
			fs.StringVar(&o.build, "build", "", "assisted: build command template")
			fs.StringVar(&o.run, "run", "", "assisted: run command template ({day} {dd} {part} {input})")
			fs.StringVar(&o.test, "test", "", "assisted: test command template ({day} {dd})")
			fs.StringVar(&o.cookieFile, "cookie-file", "", "read the session cookie from this file instead of asking")
			fs.StringVar(&o.store, "secrets", "", "where to keep the cookie: agent (encrypted via your SSH agent), file (plain, readable by you alone), none (no cookie, no requests)")
			fs.StringVar(&o.agentKey, "agent-key", "", "secrets agent: fingerprint (SHA256:...) of the ssh-ed25519 key in your SSH agent")
			fs.IntVar(&o.day, "day", 0, "day to scaffold (default: the latest unlocked day, else day 1)")
			fs.BoolVar(&o.git, "git", true, "git init a new repo")
			fs.BoolVar(&o.yes, "yes", false, "do not ask; use flags, the current profile and defaults")
			fs.BoolVar(&o.force, "force", false, "use -repo even if it has files but no aoc.toml or Makefile")
			fs.BoolVar(&o.autostart, "autostart", false, "start the aoc daemon when you log in (systemd user service)")
			return func(args []string) error {
				if len(args) > 0 {
					return usageErr("unexpected arguments %q", args)
				}
				return setup(c, o)
			}
		},
	})
	register(&Command{
		Name: "new", Summary: "scaffold a day from the templates (managed); never overwrites",
		Usage: "[-year Y] [DAY]",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			repo := fs.String("repo", "", "solution repo (default: profile `repo`)")
			return func(args []string) error {
				a, err := c.App()
				if err != nil {
					return err
				}
				year, day, err := c.optionalDay(args)
				if err != nil {
					return err
				}
				o, err := scaffoldOpts(c, a, *repo, year)
				if err != nil {
					return err
				}
				files, err := scaffold.NewDay(o, day)
				if err != nil {
					return err
				}
				dir := a.Config.Profile.DayDir(day)
				if len(files) == 0 {
					c.Printf("day %d: %s already exists; nothing changed\n", day, dir)
				} else {
					c.Printf("day %d: created %s in %s\n", day, strings.Join(files, ", "), o.Repo)
				}
				c.Printf("next: aoc test %d · aoc run %d\n", day, day)
				return nil
			}
		},
	})
	register(&Command{
		Name: "test", Summary: "run the day's tests (the contract's test command) with its confirmed samples in $PUZZLE_SAMPLES",
		Usage: "[-year Y] [-repo DIR] DAY",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			repo := fs.String("repo", "", "solution repo (default: profile `repo`, else the current directory)")
			timeout := fs.Duration("timeout", 10*time.Minute, "time limit")
			return func(args []string) error {
				year, day, _, err := c.dayArg(0, args)
				if err != nil {
					return err
				}
				return runTests(c, year, day, *repo, *timeout)
			}
		},
	})
	register(&Command{
		Name: "version", Summary: "print the version",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			return func([]string) error {
				c.Printf("%s\n", version.String())
				return nil
			}
		},
	})
}

type setupOpts struct {
	contact, repo, level, lang, layout string
	executor, build, run, test         string
	cookieFile                         string
	store, agentKey                    string
	force, autostart                   bool
	day                                int
	git, yes                           bool
}

// asker returns answers: from the user when one can answer, else the default.
type asker struct {
	c   *Ctx
	off bool
}

// askThen is ask, then (interactive only) a line saying what the answer
// does.
func (q asker) askThen(prompt, def string, valid func(string) error, says func(string) string) (string, error) {
	v, err := q.ask(prompt, def, valid)
	if err == nil && says != nil && !q.off && q.c.Ask != nil {
		q.c.Printf("  -> %s\n", says(v))
	}
	return v, err
}

func (q asker) ask(prompt, def string, valid func(string) error) (string, error) {
	if q.off || q.c.Ask == nil {
		if valid != nil {
			if err := valid(def); err != nil {
				return "", err
			}
		}
		return def, nil
	}
	for {
		p := prompt
		if def != "" {
			p += " [" + def + "]"
		}
		v, err := q.c.Ask(p+": ", false)
		if err != nil {
			return "", err
		}
		if v == "" {
			v = def
		}
		if valid == nil {
			return v, nil
		}
		if err := valid(v); err != nil {
			fmt.Fprintf(q.c.Stderr, "  %v\n", err)
			continue
		}
		return v, nil
	}
}

func oneOf(opts ...string) func(string) error {
	return func(v string) error {
		for _, o := range opts {
			if v == o {
				return nil
			}
		}
		return fmt.Errorf("choose one of: %s", strings.Join(opts, ", "))
	}
}

func required(what string) func(string) error {
	return func(v string) error {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is required", what)
		}
		return nil
	}
}

// first returns the first non-empty value.
func first(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func (c *Ctx) home() string {
	if h := c.Getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

func setup(c *Ctx, o setupOpts) error {
	a, err := c.App()
	if err != nil {
		return err
	}
	year, err := c.Year()
	if err != nil {
		return err
	}
	p := a.Config.Profile
	q := asker{c: c, off: o.yes}
	if c.Ask != nil && !o.yes {
		c.Printf("aoc setup for Advent of Code %d. Enter keeps the [default].\n\n", year)
	}

	// Who is asking: AoC wants automated tools to carry a contact address.
	profile := a.Config.ProfilePath()
	if p.Contact, err = q.askThen("Contact address (email or URL; adventofcode.com asks tools to identify themselves)",
		first(o.contact, p.Contact), validContact, func(v string) string {
			return "sent as the contact in the User-Agent of every request to adventofcode.com; stored in " + profile
		}); err != nil {
		return err
	}
	if p.Level, err = q.askThen("Handholding: managed (scaffolded days) | assisted (your commands) | byo (existing contract)",
		first(o.level, p.Level, config.LevelManaged), oneOf(config.LevelManaged, config.LevelAssisted, config.LevelBYO), func(v string) string {
			switch v {
			case config.LevelManaged:
				return "aoc scaffolds each day (a solve stub and a test) and owns the build and test commands"
			case config.LevelAssisted:
				return "you give the build, run and test commands; aoc writes them to the repo's aoc.toml"
			}
			return "your repo already has an aoc.toml or a Makefile; aoc only reads it"
		}); err != nil {
		return err
	}
	repoDef := first(o.repo, p.Repo, fmt.Sprintf("~/adventofcode-%d", year))
	var repo string
	for {
		if p.Repo, err = q.askThen("Solution repo directory", repoDef, required("a directory"), func(v string) string {
			abs, _ := filepath.Abs(a.Config.RepoDir(v, c.home()))
			state := "will be created"
			if st, err := os.Stat(abs); err == nil && st.IsDir() {
				state = "exists"
			}
			return abs + " (" + state + "); only code goes there: inputs and puzzle text stay in " + a.DataDir()
		}); err != nil {
			return err
		}
		if repo, err = filepath.Abs(a.Config.RepoDir(p.Repo, c.home())); err != nil {
			return err
		}
		// A directory with files but no contract is probably not a
		// solutions repo (e.g. another project): scaffolding into it would
		// mix files in. Ask, or refuse without a person to ask.
		files := foreignFiles(repo)
		if p.Level == config.LevelBYO || len(files) == 0 || o.force {
			break
		}
		what := fmt.Sprintf("%s already has files (%s) but no aoc.toml or Makefile, so it does not look like a solutions repo", repo, strings.Join(files, ", "))
		if q.off || c.Ask == nil {
			return errors.New(what + "; choose another -repo, or pass -force to use it anyway")
		}
		ans, err := c.Ask("  "+what+". Use it anyway? [y/N]: ", false)
		if err != nil {
			return err
		}
		if a := strings.ToLower(strings.TrimSpace(ans)); a == "y" || a == "yes" {
			break
		}
		repoDef = fmt.Sprintf("~/adventofcode-%d", year)
	}

	// The rest of the questions; nothing is written until all are answered.
	var assisted contract.File
	switch p.Level {
	case config.LevelManaged:
		if p.Lang, err = q.askThen("Language: go | node", first(o.lang, p.Lang, defaultLang()), oneOf(scaffold.Langs...), func(v string) string {
			return "days are scaffolded from the " + v + " templates (aoc new DAY), in " + first(o.layout, p.Layout, config.DefaultLayout)
		}); err != nil {
			return err
		}
		if p.Layout = first(o.layout, p.Layout, config.DefaultLayout); scaffold.CheckLayout(p.Layout) != nil {
			return scaffold.CheckLayout(p.Layout)
		}
	case config.LevelAssisted:
		if p.Solution != nil {
			assisted = *p.Solution
		}
		s := &assisted
		if s.Executor, err = q.ask("Executor: go | node", first(o.executor, s.Executor, defaultLang()), oneOf(executor.Known...)); err != nil {
			return err
		}
		if s.Build, err = q.ask("Build command (optional; {day} {dd})", first(o.build, s.Build), nil); err != nil {
			return err
		}
		if s.Run, err = q.ask("Run command ({day} {dd} {part} {input})", first(o.run, s.Run), required("a run command")); err != nil {
			return err
		}
		if s.Test, err = q.ask("Test command (optional; {day} {dd})", first(o.test, s.Test), nil); err != nil {
			return err
		}
		p.Solution = &assisted
	case config.LevelBYO:
		if _, err := contract.Find(repo); err != nil {
			return fmt.Errorf("%s: %w; add an aoc.toml or a Makefile (see `aoc formats`), or choose -level managed", repo, err)
		}
	}
	// Where the cookie is kept, then the cookie (none: no cookie at all).
	oldStore, oldSecrets := a.Config.SecretStore(), a.Secrets
	if err := askSecretStore(c, a, o, q, &p); err != nil {
		return err
	}
	var cookieValue string
	cookie := false
	if p.Secret.Store != secrets.KindNone {
		if cookieValue, cookie, err = askSetupCookie(c, a, o, q); err != nil {
			return err
		}
	}

	// The daemon at login (it holds the cookie and fetches at unlock).
	autostart := o.autostart
	if !q.off && c.Ask != nil {
		ans, err := c.Ask("Start the aoc daemon when you log in? It holds the cookie, fetches at unlock and serves the dashboard (systemd user service) [y/N]: ", false)
		if err != nil {
			return err
		}
		a := strings.ToLower(strings.TrimSpace(ans))
		autostart = a == "y" || a == "yes"
		if autostart {
			c.Printf("  -> enabled at the end of setup and started now")
			if p.Secret.Store == secrets.KindAgent {
				c.Printf(" (your SSH agent asks to approve; at login it asks again)")
			}
			c.Printf("\n")
		} else {
			c.Printf("  -> start it yourself: aoc daemon start (or aoc serve)\n")
		}
	}

	// Everything is answered: now write.
	var created []string
	switch p.Level {
	case config.LevelManaged:
		if created, err = scaffold.InitRepo(scaffold.Options{Repo: repo, Lang: p.Lang, Layout: p.Layout, Year: year}); err != nil {
			return err
		}
	case config.LevelAssisted:
		if err := os.MkdirAll(repo, 0o755); err != nil {
			return err
		}
		wrote, err := scaffold.WriteContract(repo, assisted)
		if err != nil {
			return err
		}
		if wrote {
			created = append(created, "aoc.toml")
		} else {
			fmt.Fprintf(c.Stderr, "note: %s/aoc.toml exists and was kept; your commands are in the profile\n", repo)
		}
	}
	gitInit := false
	if o.git && p.Level != config.LevelBYO && !insideGit(repo) {
		if _, err := exec.LookPath("git"); err == nil {
			if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
				fmt.Fprintf(c.Stderr, "warning: git init: %v %s\n", err, out)
			} else {
				gitInit = true
			}
		}
	}
	// The store as chosen; a cookie in the store used before moves over.
	cfg := a.Config
	cfg.Profile = p
	a.Secrets = app.OpenSecrets(cfg, c.Getenv)
	freshCookie := false
	switch {
	case p.Secret.Store == secrets.KindNone:
		if had, _ := secrets.Has(oldSecrets, secrets.SessionCookie); had {
			if err := oldSecrets.Delete(secrets.SessionCookie); err != nil {
				return err
			}
			c.Printf("  -> removed the cookie stored before (%s): no cookie now\n", oldStore)
		}
		cookie = false
	case cookieValue != "":
		if p.Secret.Store == secrets.KindAgent {
			c.Printf("  approve the signature request in your SSH agent...\n")
		}
		if err := storeCookie(c, a, cookieValue); err != nil {
			return err
		}
		cookie, freshCookie = true, true
		if oldStore != p.Secret.Store {
			oldSecrets.Delete(secrets.SessionCookie)
		}
	case cookie && oldStore != p.Secret.Store:
		if p.Secret.Store == secrets.KindAgent || oldStore == secrets.KindAgent {
			c.Printf("  approve the signature request in your SSH agent to move the cookie...\n")
		}
		v, err := oldSecrets.Get(secrets.SessionCookie)
		if err != nil {
			return fmt.Errorf("moving the cookie from the %s store: %w", oldStore, err)
		}
		if err := a.Secrets.Set(secrets.SessionCookie, v); err != nil {
			return err
		}
		if err := oldSecrets.Delete(secrets.SessionCookie); err != nil {
			return err
		}
		c.Printf("  -> moved the cookie from the %s store to the %s store\n", oldStore, p.Secret.Store)
	}

	if c.YearFlag() != 0 {
		p.Year = year
	}
	if err := a.Config.WriteProfile(p); err != nil {
		return err
	}
	a.Config.Profile = p // later steps (the gateway) use the new profile
	if freshCookie && c.Ask != nil && !q.off && a.BaseURL == "" {
		ans, err := c.Ask(fmt.Sprintf("Check the cookie now? One request to adventofcode.com, for your %d day 1 input [Y/n]: ", year-1), false)
		if err != nil {
			return err
		}
		if a := strings.ToLower(strings.TrimSpace(ans)); a == "" || a == "y" || a == "yes" {
			if err := checkCookie(c, c.app, year); err != nil {
				fmt.Fprintf(c.Stderr, "  -> %v\n", err)
			}
		} else {
			c.Printf("  -> not checked; `aoc cookie check` does it later\n")
		}
	}
	c.Printf("\nprofile: %s\n", a.Config.ProfilePath())
	switch {
	case len(created) > 0:
		c.Printf("repo:    %s (created %s)\n", repo, strings.Join(created, ", "))
	default:
		c.Printf("repo:    %s\n", repo)
	}
	if gitInit {
		c.Printf("git:     initialised (commit nothing but code: .gitignore allows only that)\n")
	}

	day := o.day
	if day == 0 {
		day = latestUnlocked(a, year)
	}
	if err := a.Calendar.Check(year, day); err != nil {
		return err
	}
	if p.Level == config.LevelManaged {
		files, err := scaffold.NewDay(scaffold.Options{Repo: repo, Lang: p.Lang, Layout: p.Layout, Year: year}, day)
		if err != nil {
			return err
		}
		if len(files) > 0 {
			c.Printf("day %d:   %s\n", day, strings.Join(files, ", "))
		}
	}
	if calendar.Unlocked(year, day, a.Clock.Now()) && (cookie || a.BaseURL != "") {
		if w, err := a.Watcher(year); err != nil {
			fmt.Fprintf(c.Stderr, "warning: not fetching day %d: %v\n", day, err)
		} else if res, err := w.Sync(c, day); err != nil {
			fmt.Fprintf(c.Stderr, "warning: fetching day %d: %v\n", day, err)
		} else {
			c.Printf("fetched: day %d story and input (%d sample suggestion(s))\n", day, res.Samples)
		}
	}
	if autostart {
		unit, err := DaemonServiceUnit(c)
		if err == nil {
			err = InstallUserService(c, DaemonService, unit, false, false)
		}
		if err == nil {
			err = runSystemctl(c, "start", DaemonService+".service")
		}
		if err != nil {
			fmt.Fprintf(c.Stderr, "warning: the daemon service: %v (aoc daemon enable / aoc daemon start)\n", err)
		} else {
			c.Printf("daemon:  started; aoc daemon status shows whether it holds the cookie\n")
		}
	}
	lang := p.Lang
	if p.Level == config.LevelAssisted {
		lang = p.Solution.Executor
	}
	if lang != "" {
		if _, err := exec.LookPath(lang); err != nil {
			fmt.Fprintf(c.Stderr, "warning: %s is not installed; install it to build and run your solutions\n", lang)
		}
	}
	if !cookie && a.BaseURL == "" {
		c.Printf("\nnext: aoc cookie set (needed to fetch inputs), then aoc run %d\n", day)
	} else {
		c.Printf("\nnext: aoc run %d   (or aoc serve for the dashboard)\n", day)
	}
	return nil
}

// askSetupCookie asks for the cookie (or reads -cookie-file) without
// storing it yet. It returns the new value ("" for none) and whether one is
// already stored.
func askSetupCookie(c *Ctx, a *app.App, o setupOpts, q asker) (value string, stored bool, err error) {
	stored, _ = secrets.Has(a.Secrets, secrets.SessionCookie)
	switch {
	case o.cookieFile != "":
		b, err := os.ReadFile(o.cookieFile)
		if err != nil {
			return "", stored, err
		}
		if value, err = ExtractCookie(string(b)); err != nil {
			return "", stored, fmt.Errorf("%s: %w", o.cookieFile, err)
		}
	case c.Ask != nil && !q.off:
		hint := "hidden; Enter skips: without it nothing is fetched yet"
		if stored {
			hint = "hidden; Enter keeps the one stored"
		}
		if value, err = askCookie(c, a, hint); err != nil {
			return "", stored, err
		}
		if value == "" && stored {
			c.Printf("  -> kept the stored cookie\n")
		}
	}
	return value, stored, nil
}

// agentHelp explains the agent store before choosing a key.
const agentHelp = `
  The cookie is encrypted with a key only your SSH agent can produce: aoc asks
  the agent to sign a fixed message with an ssh-ed25519 key (Ed25519 gives the
  same signature every time) and derives the key from that signature. The
  agent asks you to approve once per aoc process (e.g. when aoc serve starts).

  Use a dedicated ssh-ed25519 key with a running agent (SSH_AUTH_SOCK), e.g. a
  new "SSH key" item (type Ed25519) in Bitwarden's SSH agent, or
    ssh-keygen -t ed25519 -f ~/.ssh/aoc-secrets && ssh-add ~/.ssh/aoc-secrets
  The daemon asks the agent once when it starts and keeps the cookie in memory.
`

// askSecretStore asks where the cookie is kept and, for the agent store,
// which key.
func askSecretStore(c *Ctx, a *app.App, o setupOpts, q asker, p *config.Profile) error {
	sock := p.Secret.AgentSocket
	if sock == "" {
		sock = c.Getenv("SSH_AUTH_SOCK")
	}
	def := first(o.store, p.Secret.Store)
	if def == "" {
		def = secrets.KindFile
		// Offer the agent first only to a person, and only when it has a key.
		if !q.off && c.Ask != nil && sock != "" {
			if keys, err := secrets.AgentKeys(sock); err == nil && len(keys) > 0 {
				def = secrets.KindAgent
			}
		}
	}
	for {
		store, err := q.askThen("Keep the session cookie: agent (encrypted via your SSH agent) | file (plain file only you can read) | none (no cookie: aoc makes no requests)",
			def, oneOf(secrets.KindAgent, secrets.KindFile, secrets.KindNone), func(v string) string {
				switch v {
				case secrets.KindFile:
					return "kept in plain text in " + filepath.Join(a.Config.SecretsDir(), secrets.SessionCookie) + ", readable by you alone (0600): anyone with access to your account or its backups can read it"
				case secrets.KindNone:
					return "no cookie: aoc fetches and submits nothing; solutions still run on inputs you add yourself (aoc import)"
				}
				return "encrypted with a key from your SSH agent (see below)"
			})
		if err != nil {
			return err
		}
		p.Secret.Store = store
		if store != secrets.KindAgent {
			p.Secret.AgentKey = ""
			return nil
		}
		if q.off || c.Ask == nil {
			key := first(o.agentKey, p.Secret.AgentKey)
			if !strings.HasPrefix(key, "SHA256:") {
				return errors.New("-secrets agent needs -agent-key SHA256:... (the key's fingerprint: ssh-add -l)")
			}
			p.Secret.AgentKey = key
			return nil
		}
		c.Printf(agentHelp)
		keys, err := secrets.AgentKeys(sock)
		if err != nil || len(keys) == 0 {
			why := "it offers no ssh-ed25519 key"
			if err != nil {
				why = err.Error()
			}
			fmt.Fprintf(c.Stderr, "  your SSH agent cannot be used: %s. Add a key as above and choose agent again, or choose file or none.\n", why)
			def = secrets.KindFile
			continue
		}
		pick := ""
		for i, k := range keys {
			c.Printf("    %d) %s  %s\n", i+1, k.Fingerprint(), k.Comment)
			if k.Fingerprint() == first(o.agentKey, p.Secret.AgentKey) {
				pick = strconv.Itoa(i + 1)
			}
		}
		n, err := q.askThen("  Which key? (number; a dedicated key is best)", pick, func(v string) error {
			i, err := strconv.Atoi(v)
			if err != nil || i < 1 || i > len(keys) {
				return fmt.Errorf("choose 1-%d", len(keys))
			}
			return nil
		}, func(v string) string {
			i, _ := strconv.Atoi(v)
			return "the cookie will be encrypted for " + keys[i-1].Fingerprint() + " (" + keys[i-1].Comment + ")"
		})
		if err != nil {
			return err
		}
		i, _ := strconv.Atoi(n)
		p.Secret.AgentKey = keys[i-1].Fingerprint()
		return nil
	}
}

// foreignFiles lists (up to five) entries of an existing, non-empty
// directory that has no aoc.toml or Makefile; nil when the directory is
// missing, empty, or already a solutions repo.
func foreignFiles(dir string) []string {
	es, err := os.ReadDir(dir)
	if err != nil || len(es) == 0 {
		return nil
	}
	for _, n := range []string{"aoc.toml", "Makefile"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			return nil
		}
	}
	var out []string
	for _, e := range es {
		if e.Name() == ".git" {
			continue
		}
		if len(out) == 5 {
			out = append(out, "...")
			break
		}
		out = append(out, e.Name())
	}
	return out
}

// validContact accepts an email address or a URL.
func validContact(v string) error {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return errors.New("a contact address is required: adventofcode.com asks automated tools for one")
	case strings.Contains(v, "@") && !strings.ContainsAny(v, " \t"):
		return nil
	case strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://"):
		return nil
	}
	return errors.New("give an email address or a URL (https://...)")
}

func defaultLang() string {
	if _, err := exec.LookPath("go"); err != nil {
		if _, err := exec.LookPath("node"); err == nil {
			return "node"
		}
	}
	return "go"
}

func insideGit(dir string) bool {
	if _, err := exec.LookPath("git"); err != nil {
		return false
	}
	return exec.Command("git", "-C", dir, "rev-parse", "--git-dir").Run() == nil
}

// latestUnlocked is the newest unlocked day, else day 1.
func latestUnlocked(a *app.App, year int) int {
	now := a.Clock.Now()
	for d := a.Calendar.DaysIn(year); d >= 1; d-- {
		if calendar.Unlocked(year, d, now) {
			return d
		}
	}
	return 1
}

// optionalDay is the positional day, else the latest unlocked day.
func (c *Ctx) optionalDay(args []string) (int, int, error) {
	if len(args) > 0 {
		y, d, _, err := c.dayArg(0, args)
		return y, d, err
	}
	y, err := c.Year()
	if err != nil {
		return 0, 0, err
	}
	a, _ := c.App()
	return y, latestUnlocked(a, y), nil
}

func scaffoldOpts(c *Ctx, a *app.App, explicitRepo string, year int) (scaffold.Options, error) {
	p := a.Config.Profile
	if p.Level != "" && p.Level != config.LevelManaged {
		return scaffold.Options{}, fmt.Errorf("aoc new scaffolds managed repos; your profile says level = %q", p.Level)
	}
	if p.Lang == "" {
		return scaffold.Options{}, errors.New("no template language in the profile; run `aoc setup`")
	}
	repo, err := filepath.Abs(a.Config.RepoDir(explicitRepo, c.home()))
	if err != nil {
		return scaffold.Options{}, err
	}
	return scaffold.Options{Repo: repo, Lang: p.Lang, Layout: first(p.Layout, config.DefaultLayout), Year: year}, nil
}

// testSample is one $PUZZLE_SAMPLES entry.
type testSample struct {
	Part   int    `json:"part"`
	Input  string `json:"input"`
	Answer string `json:"answer"`
}

func runTests(c *Ctx, year, day int, explicitRepo string, timeout time.Duration) error {
	a, _ := c.App()
	ct, err := contract.Find(a.Config.RepoDir(explicitRepo, c.home()))
	if err != nil {
		return err
	}
	plan, err := ct.TestPlan(day)
	if err != nil {
		return err
	}
	list, err := a.Inputs.Samples(year, day)
	if err != nil {
		return err
	}
	samples := []testSample{}
	unconfirmed := 0
	for _, e := range list {
		for part := 1; part <= 2; part++ {
			x := e.Answers.Part(part)
			switch {
			case x == nil:
			case x.Provenance == inputs.Confirmed:
				samples = append(samples, testSample{Part: part, Input: e.InputPath(), Answer: x.Value})
			default:
				unconfirmed++
			}
		}
	}
	b, _ := json.MarshalIndent(samples, "", "  ")
	tmp := filepath.Join(a.DataDir(), "tmp", fmt.Sprintf("samples-%d-d%02d-%d.json", year, day, os.Getpid()))
	if err := store.WriteFileAtomic(tmp, b); err != nil {
		return err
	}
	defer os.Remove(tmp)
	c.Printf("test: %s (%d confirmed sample(s))\n", plan.Run, len(samples))
	if unconfirmed > 0 {
		c.Printf("note: %d suggested sample answer(s) not confirmed yet: aoc samples %d\n", unconfirmed, day)
	}
	res := executor.Native{}.Run(c, executor.Spec{
		Executor: plan.Executor, Dir: ct.Dir, Command: plan.Run, Timeout: timeout,
		Env: []string{"PUZZLE_SAMPLES=" + tmp},
	})
	c.Stdout.Write(res.Stdout)
	c.Stderr.Write(res.Stderr)
	if res.Err != nil {
		return fmt.Errorf("tests failed: %v", res.Err)
	}
	return nil
}
