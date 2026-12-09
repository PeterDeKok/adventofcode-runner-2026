package cli

// The settings model: one declarative list of fields drives the first-run
// wizard, the settings list (terminal and dashboard) and the plain,
// line-by-line mode. Draft holds the profile being edited plus the pending
// secrets; Apply writes everything at once, after every answer is in.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/config"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/scaffold"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tui"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// Kind is how a field is edited.
type Kind string

// Field kinds.
const (
	KindText   Kind = "text"
	KindChoice Kind = "choice"
	KindSecret Kind = "secret"
	KindBool   Kind = "bool"
)

// Field is one setting.
type Field struct {
	Key, Section, Title, Help string
	Kind                      Kind
	First                     bool // asked in the first-run wizard
	Options                   func(d *Draft) []tui.Option
	Get                       func(d *Draft) string // the value to edit
	Display                   func(d *Draft) string // the value to show (default Get)
	Status                    func(d *Draft) string // live state next to the value
	Set                       func(d *Draft, v string) error
	Says                      func(d *Draft) string           // what the (set) value does
	Show                      func(d *Draft) bool             // relevant now (default yes)
	Confirm                   func(d *Draft, v string) string // a question before accepting v ("" none)
	// CLIOnly settings change what code runs, what is written to the repo,
	// or where your credentials go (the repo and its shape, its commands,
	// the stats repo, benchmarking others' code, a login service): only
	// `aoc setup` changes them, never the dashboard.
	CLIOnly bool
}

// Shown reports whether the field applies to the draft.
func (f Field) Shown(d *Draft) bool { return f.Show == nil || f.Show(d) }

// Value is what to show for the field.
func (f Field) Value(d *Draft) string {
	if f.Display != nil {
		return f.Display(d)
	}
	return f.Get(d)
}

// Draft is a profile being edited, with what Apply has to do besides
// writing it.
type Draft struct {
	c    *Ctx
	a    *app.App
	P    config.Profile // being edited
	Year int

	Cookie       string // pasted, stored by Apply
	cookieStored bool   // a cookie is in the store used before
	oldStore     string
	oldSecrets   secrets.Secrets
	Autostart    bool
	autostartWas bool
	Force        bool // use a repo directory that has foreign files
	Git          bool // git init a new repo
	Day          int  // day to scaffold (0: latest unlocked)
	// AddTags: add -tags "{tags}" to the repo's go build (and go test)
	// command, which predates run modes (scaffold.AddModeTags).
	AddTags bool
	// Shared is the answer to "Shared code folder?": paths, comma-separated,
	// or none ("": not answered). Carry: copy last year's shared code into
	// a new repo ("": the default, yes).
	Shared, Carry string
	FirstRun      bool // no profile existed: scaffold, fetch, explain next steps
	Scaffolded    int  // set by Apply: the day it scaffolded or fetched (0: none)
	// InDaemon: the daemon applies this draft itself (the dashboard), so
	// Apply does not call out to a running daemon.
	InDaemon bool
	orig     config.Profile

	agentKeys    []secrets.AgentKey
	agentKeysErr error
	agentLoaded  bool
}

// NewDraft starts editing the current profile.
func NewDraft(c *Ctx, a *app.App, year int) *Draft {
	d := &Draft{c: c, a: a, P: a.Config.Profile, Year: year, Git: true,
		oldStore: a.Config.SecretStore(), oldSecrets: a.Secrets}
	if d.P.Solution != nil {
		s := *d.P.Solution
		d.P.Solution = &s
	}
	// First run: no profile yet, or one without the one required answer.
	if _, err := os.Stat(a.Config.ProfilePath()); err != nil || d.P.Contact == "" {
		d.FirstRun = true
	}
	d.orig = d.P
	if d.P.Solution != nil {
		s := *d.P.Solution
		d.orig.Solution = &s
	}
	d.cookieStored, _ = secrets.Has(a.Secrets, secrets.SessionCookie)
	d.autostartWas = serviceInstalled(c)
	d.Autostart = d.autostartWas
	return d
}

// ServiceInstalled reports whether the daemon runs as the systemd user
// service (its log is then in the journal, not daemon.log).
func ServiceInstalled(c *Ctx) bool { return serviceInstalled(c) }

func serviceInstalled(c *Ctx) bool {
	cfgHome := c.Getenv("XDG_CONFIG_HOME")
	if cfgHome == "" {
		cfgHome = filepath.Join(c.home(), ".config")
	}
	_, err := os.Stat(filepath.Join(cfgHome, "systemd", "user", DaemonService+".service"))
	return err == nil
}

// cfg is the config with the draft's profile.
func (d *Draft) cfg() config.Config {
	cfg := d.a.Config
	cfg.Profile = d.P
	return cfg
}

// repoAbs is the repo setup works on: the draft year's, resolved the way
// runs resolve it (config.RepoFor).
func (d *Draft) repoAbs() string {
	abs, _ := filepath.Abs(d.cfg().RepoFor(d.Year, "", d.c.home()))
	return abs
}

// RepoSetting is the year's repo as the profile says it: its [years.YYYY]
// repo, the profile repo when it is that year's, else the name RepoFor
// gives (~ for the home directory); the default for a first run.
func (d *Draft) RepoSetting() string {
	if y, ok := d.P.Years[strconv.Itoa(d.Year)]; ok && y.Repo != "" {
		return y.Repo
	}
	if d.P.Repo == "" {
		return fmt.Sprintf("~/adventofcode-%d", d.Year)
	}
	if r := d.cfg().RepoFor(d.Year, "", d.c.home()); filepath.Clean(r) != filepath.Clean(d.cfg().RepoDir("", d.c.home())) {
		return tildeHome(r, d.c.home())
	}
	return d.P.Repo
}

// RepoWhere says where the year's repo comes from.
func (d *Draft) RepoWhere() string {
	switch y, ok := d.P.Years[strconv.Itoa(d.Year)]; {
	case ok && y.Repo != "":
		return fmt.Sprintf("[years.%d] repo", d.Year)
	case d.P.Repo == "":
		return "new"
	case filepath.Clean(d.cfg().RepoFor(d.Year, "", d.c.home())) == filepath.Clean(d.cfg().RepoDir("", d.c.home())):
		return "the profile repo"
	}
	return "named after the year, next to the profile repo"
}

// Target is what setup works on, shown before anything is asked.
func (d *Draft) Target() string {
	repo := tildeHome(d.repoAbs(), d.c.home())
	if d.RepoWhere() == "new" {
		repo = d.RepoSetting()
	}
	return fmt.Sprintf("%d's repo %s (%s); default year %s", d.Year, repo, d.RepoWhere(), defaultYearShown(d))
}

func tildeHome(p, home string) string {
	if home != "" && home != "/" {
		if rel, err := filepath.Rel(home, p); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return filepath.Join("~", rel)
		}
	}
	return p
}

// currentYear is the current or upcoming event year (what default year 0
// means).
func (d *Draft) currentYear() int {
	cfg := d.a.Config
	cfg.Profile.Year = 0
	return cfg.DefaultYear(d.a.Clock.Now())
}

func defaultYearShown(d *Draft) string {
	if d.P.Year == 0 {
		return fmt.Sprintf("current (%d)", d.currentYear())
	}
	return strconv.Itoa(d.P.Year)
}

func (d *Draft) agentSocket() string {
	if d.P.Secret.AgentSocket != "" {
		return d.P.Secret.AgentSocket
	}
	return d.c.Getenv("SSH_AUTH_SOCK")
}

// AgentKeys lists the agent's ssh-ed25519 keys (once per draft).
func (d *Draft) AgentKeys() ([]secrets.AgentKey, error) {
	if !d.agentLoaded {
		d.agentLoaded = true
		if s := d.agentSocket(); s == "" {
			d.agentKeysErr = errors.New("no SSH agent (SSH_AUTH_SOCK is not set)")
		} else {
			d.agentKeys, d.agentKeysErr = secrets.AgentKeys(s)
		}
	}
	return d.agentKeys, d.agentKeysErr
}

func storeOf(d *Draft) string {
	if d.P.Secret.Store == "" {
		return secrets.KindFile
	}
	return d.P.Secret.Store
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// githubName is a GitHub account name.
var githubName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9]|-[A-Za-z0-9]){0,38}$`)

func boolOptions(yes, no string) func(*Draft) []tui.Option {
	return func(*Draft) []tui.Option {
		return []tui.Option{{Value: "yes", Label: "yes", Help: yes}, {Value: "no", Label: "no", Help: no}}
	}
}

// Fields are all settings, in order.
func Fields() []Field {
	return []Field{
		{
			Key: "contact", Section: "You", Title: "Contact address", Kind: KindText, First: true,
			Help: "adventofcode.com asks automated tools to identify themselves: an email address or a URL, sent in the User-Agent of every request.",
			Get:  func(d *Draft) string { return d.P.Contact },
			Set: func(d *Draft, v string) error {
				if err := validContact(v); err != nil {
					return err
				}
				d.P.Contact = strings.TrimSpace(v)
				return nil
			},
			Says: func(d *Draft) string {
				return "sent in the User-Agent"
			},
		},
		{
			Key: "default_year", Section: "You", Title: "Default year", Kind: KindText,
			Help: "The event year commands and the dashboard use without -year: a year, or current for the current or upcoming event (it moves on each November). " +
				"aoc setup -year YEAR only picks which year's repo setup works on; this is the one setting that changes the default.",
			Get: func(d *Draft) string {
				return map[bool]string{true: "current", false: strconv.Itoa(d.P.Year)}[d.P.Year == 0]
			},
			Display: defaultYearShown,
			Set: func(d *Draft, v string) error {
				y, err := parseDefaultYear(v, d.currentYear())
				if err != nil {
					return err
				}
				d.P.Year = y
				return nil
			},
		},
		{
			Key: "level", CLIOnly: true, Section: "Solutions", Title: "Handholding", Kind: KindChoice, First: true,
			Help: "How much aoc does in your solution repo.",
			Options: func(*Draft) []tui.Option {
				return []tui.Option{
					{Value: config.LevelManaged, Label: "managed", Help: "aoc scaffolds each day and owns the build and test commands"},
					{Value: config.LevelAssisted, Label: "assisted", Help: "you give the commands; aoc writes them to aoc.toml"},
					{Value: config.LevelBYO, Label: "byo", Help: "your repo already has an aoc.toml or a Makefile"},
				}
			},
			Get: func(d *Draft) string { return orStr(d.P.Level, config.LevelManaged) },
			Set: func(d *Draft, v string) error {
				if err := oneOf(config.LevelManaged, config.LevelAssisted, config.LevelBYO)(v); err != nil {
					return err
				}
				d.P.Level = v
				return nil
			},
		},
		{
			Key: "repo", CLIOnly: true, Section: "Solutions", Title: "Solution repo", Kind: KindText, First: true,
			Help: "The directory with this year's code (created if missing); one repo per year, so another year's is set with aoc setup -year YEAR and saved as its [years.YEAR] repo. Only code goes there: inputs and puzzle text stay in aoc's data directory.",
			Get:  func(d *Draft) string { return d.RepoSetting() },
			Status: func(d *Draft) string {
				abs := d.repoAbs()
				if c, err := contract.Load(abs); err == nil {
					return string(c.Form)
				}
				if _, err := os.Stat(abs); err != nil {
					return "will be created"
				}
				return "no aoc.toml"
			},
			Set: func(d *Draft, v string) error {
				if err := required("a directory")(v); err != nil {
					return err
				}
				cfg := d.cfg()
				cfg.SetRepoFor(d.Year, strings.TrimSpace(v), d.c.home(), d.a.Clock.Now())
				d.P = cfg.Profile
				if d.P.Level == config.LevelBYO {
					if _, err := contract.Find(d.repoAbs()); err != nil {
						return fmt.Errorf("byo needs an aoc.toml or a Makefile in %s", d.repoAbs())
					}
				}
				return nil
			},
			Confirm: func(d *Draft, v string) string {
				if d.P.Level == config.LevelBYO || d.Force {
					return ""
				}
				abs, _ := filepath.Abs(d.a.Config.RepoDir(strings.TrimSpace(v), d.c.home()))
				if files := foreignFiles(abs); len(files) > 0 {
					return fmt.Sprintf("%s already has files (%s) but no aoc.toml or Makefile: probably not a solutions repo. Use it anyway?", abs, strings.Join(files, ", "))
				}
				return ""
			},
			Says: func(d *Draft) string {
				w := fmt.Sprintf("%d, %s", d.Year, d.RepoWhere())
				if d.repoAbs() == d.RepoSetting() {
					return w
				}
				return w + ": " + d.repoAbs()
			},
		},
		{
			Key: "lang", CLIOnly: true, Section: "Solutions", Title: "Language", Kind: KindChoice, First: true,
			Help: "The templates `aoc new DAY` scaffolds from.",
			Show: func(d *Draft) bool { return orStr(d.P.Level, config.LevelManaged) == config.LevelManaged },
			Options: func(*Draft) []tui.Option {
				var o []tui.Option
				for _, l := range scaffold.Langs {
					o = append(o, tui.Option{Value: l, Label: l})
				}
				return o
			},
			Get: func(d *Draft) string { return orStr(d.P.Lang, defaultLang()) },
			Set: func(d *Draft, v string) error {
				if err := oneOf(scaffold.Langs...)(v); err != nil {
					return err
				}
				d.P.Lang = v
				d.P.Layout = orStr(d.P.Layout, config.DefaultLayout)
				return nil
			},
			Says: func(d *Draft) string { return "days are scaffolded in " + orStr(d.P.Layout, config.DefaultLayout) },
		},
		assistedField("executor", "Executor", "The language runtime (VM executor) your commands need.", true,
			func(s *contract.File) *string { return &s.Executor }, oneOf(executor.Known...)),
		assistedField("build", "Build command", "Optional; placeholders {day} {dd}.", false,
			func(s *contract.File) *string { return &s.Build }, nil),
		assistedField("run", "Run command", "Placeholders {day} {dd} {part} {input}; the answer is the last line on stdout.", false,
			func(s *contract.File) *string { return &s.Run }, required("a run command")),
		assistedField("test", "Test command", "Optional, for aoc test; placeholders {day} {dd}.", false,
			func(s *contract.File) *string { return &s.Test }, nil),
		{
			Key: "github", CLIOnly: true, Section: "Solutions", Title: "GitHub account", Kind: KindText,
			Help: "Optional. New repos get the Go module path github.com/<account>/<repo name> (else a plain name). Nothing is sent to GitHub.",
			Show: func(d *Draft) bool { return d.P.Level == "" || d.P.Level == config.LevelManaged },
			Get:  func(d *Draft) string { return d.P.GitHub },
			Set: func(d *Draft, v string) error {
				v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "@"))
				if v != "" && !githubName.MatchString(v) {
					return errors.New("a GitHub account name: letters, digits and single dashes, at most 39")
				}
				d.P.GitHub = v
				return nil
			},
		},
		{
			Key: "readme_stats", CLIOnly: true, Section: "Solutions", Title: "README table", Kind: KindBool,
			Help:    "Keep a table of stars and benchmark times in each year's README.md, between <!-- aoc:stats --> markers; aoc updates it after an accepted submit and after your benchmarks; when nothing else in the README changed, it rides along in your next solution, fix, perf or measure commit.",
			Options: boolOptions("aoc keeps the table up to date (aoc readme does it by hand too)", "the README is left alone"),
			Get:     func(d *Draft) string { return yesNo(d.P.ReadmeStats) },
			Set:     func(d *Draft, v string) error { d.P.ReadmeStats = v == "yes"; return nil },
		},
		{
			Key: "early_code", CLIOnly: true, Section: "Solutions", Title: "Code before unlock", Kind: KindBool,
			Help: "Create the day's code before unlock: the daemon does what `aoc new DAY` does 5 minutes before each day's unlock " +
				"(missing files only, the year's repo too if needed), announced 30 s ahead so the dashboard can skip it. " +
				"Only on the day itself; nothing is opened. The templates hold nothing from the puzzle.",
			Show:    func(d *Draft) bool { return d.P.Level == "" || d.P.Level == config.LevelManaged },
			Options: boolOptions("the day's code is there when the story is", "you start each day yourself (n, aoc new)"),
			Get:     func(d *Draft) string { return yesNo(d.P.EarlyCode) },
			Set:     func(d *Draft, v string) error { d.P.EarlyCode = v == "yes"; return nil },
		},
		{
			Key: "build_tags", CLIOnly: true, Section: "Solutions", Title: "Mode in builds", Kind: KindBool,
			Help: "Your aoc.toml builds Go code without the run mode. Add -tags \"{tags}\" to its go build (and go test), " +
				"so code behind //go:build DEBUG or DRAW is compiled only in debug and draw runs. Without it the mode " +
				"still reaches your code as $AOC_MODE, at run time.",
			Show: func(d *Draft) bool {
				return (d.P.Level == "" || d.P.Level == config.LevelManaged) && !d.InDaemon && scaffold.NeedsModeTags(d.repoAbs())
			},
			Options: boolOptions(`aoc.toml's go build (and go test) get -tags "{tags}"`, "aoc.toml stays as it is"),
			Get:     func(d *Draft) string { return yesNo(d.AddTags) },
			Set:     func(d *Draft, v string) error { d.AddTags = v == "yes"; return nil },
		},
		{
			Key: "shared", CLIOnly: true, Section: "Solutions", Title: "Shared code", Kind: KindText, First: true,
			Help: "Where code more than one day uses lives: lib, another path, or none. It goes to aoc.toml as [shared], " +
				"so `aoc test shared` can test it and next year's repo can start with a copy. Nothing is created there; none writes nothing.",
			Show: func(d *Draft) bool { return (d.P.Level == "" || d.P.Level == config.LevelManaged) && !d.InDaemon },
			Get: func(d *Draft) string {
				if d.Shared != "" {
					return d.Shared
				}
				return d.sharedDefault()
			},
			Set: func(d *Draft, v string) error {
				v = strings.TrimSpace(v)
				if v == "" || strings.EqualFold(v, "none") {
					d.Shared = "none"
					return nil
				}
				var ps []string
				for _, p := range strings.Split(v, ",") {
					if err := scaffold.CheckSharedPath(p); err != nil {
						return err
					}
					ps = append(ps, path.Clean(filepath.ToSlash(strings.TrimSpace(p))))
				}
				d.Shared = strings.Join(ps, ", ")
				return nil
			},
			Says: func(d *Draft) string {
				if v := orStr(d.Shared, d.sharedDefault()); v != "none" {
					return "[shared] paths = " + v
				}
				return "no [shared] section"
			},
		},
		{
			Key: "carry_shared", CLIOnly: true, Section: "Solutions", Title: "Last year's shared code", Kind: KindBool, First: true,
			Help: "Your previous year's repo declares shared code. Copy it into this new repo: only the files git keeps there, and never over a file that exists.",
			Show: func(d *Draft) bool {
				if (d.P.Level != "" && d.P.Level != config.LevelManaged) || d.InDaemon || !d.freshRepo() {
					return false
				}
				paths, _ := scaffold.PreviousShared(d.prevRepo())
				return len(paths) > 0
			},
			Options: func(d *Draft) []tui.Option {
				paths, _ := scaffold.PreviousShared(d.prevRepo())
				return []tui.Option{
					{Value: "yes", Label: "yes", Help: fmt.Sprintf("copy %s from %s", strings.Join(paths, ", "), d.prevRepo())},
					{Value: "no", Label: "no", Help: "start without it"},
				}
			},
			Get: func(d *Draft) string { return orStr(d.Carry, "yes") },
			Set: func(d *Draft, v string) error {
				if err := oneOf("yes", "no")(v); err != nil {
					return err
				}
				d.Carry = v
				return nil
			},
		},
		{
			Key: "notify_unlock", Section: "Dashboard", Title: "Notify before unlock", Kind: KindBool,
			Help: "One desktop notification 10 minutes before each day's unlock (December, the event's own days), from an open dashboard tab: " +
				"the browser asks for permission once. The strip at the top of the dashboard counts down either way.",
			Options: boolOptions("\"Day N unlocks in 10 min\", once per day, however many tabs are open", "no notification before unlock"),
			Get:     func(d *Draft) string { return yesNo(d.P.NotifyUnlock) },
			Set:     func(d *Draft, v string) error { d.P.NotifyUnlock = v == "yes"; return nil },
		},
		{
			Key: "store", Section: "Session cookie", Title: "Cookie store", Kind: KindChoice, First: true,
			Help: "Where aoc keeps your adventofcode.com session cookie.",
			Options: func(d *Draft) []tui.Option {
				agent := "encrypted; the key comes from your SSH agent (approve once per daemon start)"
				if keys, err := d.AgentKeys(); err != nil {
					agent = "encrypted with an SSH agent key; no agent reachable now"
				} else if len(keys) == 0 {
					agent = "encrypted with an SSH agent key; your agent has no ssh-ed25519 key yet"
				}
				return []tui.Option{
					{Value: secrets.KindAgent, Label: "agent", Help: agent},
					{Value: secrets.KindFile, Label: "file", Help: "plain text readable by you alone; also by your backups"},
					{Value: secrets.KindNone, Label: "none", Help: "no cookie: aoc fetches and submits nothing"},
				}
			},
			Get: func(d *Draft) string {
				if d.P.Secret.Store != "" {
					return d.P.Secret.Store
				}
				if keys, err := d.AgentKeys(); err == nil && len(keys) > 0 {
					return secrets.KindAgent
				}
				return secrets.KindFile
			},
			Display: func(d *Draft) string { return storeOf(d) },
			Set: func(d *Draft, v string) error {
				if err := oneOf(secrets.KindAgent, secrets.KindFile, secrets.KindNone)(v); err != nil {
					return err
				}
				d.P.Secret.Store = v
				if v != secrets.KindAgent {
					d.P.Secret.AgentKey, d.P.Secret.AgentSocket = "", ""
				}
				return nil
			},
			Says: func(d *Draft) string {
				switch storeOf(d) {
				case secrets.KindAgent:
					return "encrypted with a key from an SSH agent signature"
				case secrets.KindNone:
					return "nothing fetched; inputs you add (aoc import) still run"
				}
				return "plain text, readable by you alone"
			},
		},
		{
			Key: "agent_key", Section: "Session cookie", Title: "Agent key", Kind: KindChoice, First: true,
			Help: "aoc asks the agent to sign a fixed message with this key and derives the encryption key from the signature: Ed25519 signs the same way every time, so the same key always opens the vault. Use a dedicated ssh-ed25519 key (e.g. a Bitwarden \"SSH key\" item, or ssh-keygen -t ed25519 && ssh-add), not your git or release key.",
			Show: func(d *Draft) bool { return storeOf(d) == secrets.KindAgent },
			Options: func(d *Draft) []tui.Option {
				keys, _ := d.AgentKeys()
				var o []tui.Option
				for _, k := range keys {
					o = append(o, tui.Option{Value: k.Fingerprint(), Label: orStr(k.Comment, "(no comment)"), Help: k.Fingerprint()})
				}
				return o
			},
			Get:     func(d *Draft) string { return d.P.Secret.AgentKey },
			Display: func(d *Draft) string { return agentKeyName(d) },
			Set: func(d *Draft, v string) error {
				keys, err := d.AgentKeys()
				if err != nil {
					return err
				}
				for _, k := range keys {
					if k.Fingerprint() == v {
						d.P.Secret.AgentKey = v
						// Remember the agent this key came from: the daemon
						// started at login (systemd) may get another
						// SSH_AUTH_SOCK, e.g. the desktop keyring's.
						d.P.Secret.AgentSocket = d.agentSocket()
						return nil
					}
				}
				if len(keys) == 0 {
					return errors.New("your SSH agent offers no ssh-ed25519 key: add one, or choose another store")
				}
				return fmt.Errorf("the agent does not offer %s", v)
			},
		},
		{
			Key: "cookie", Section: "Session cookie", Title: "Session cookie", Kind: KindSecret, First: true,
			Help: "Your login on adventofcode.com: aoc needs it to fetch your input and submit answers.\n" +
				"1. Log in on adventofcode.com in your browser.\n" +
				"2. Press F12 and open Storage (Firefox) or Application (Chrome) › Cookies › adventofcode.com.\n" +
				"3. Copy the Value of the row named \"session\" and paste it here.\n" +
				"A whole Cookie: header works too. Enter keeps the current one.",
			Show: func(d *Draft) bool { return storeOf(d) != secrets.KindNone },
			Get:  func(d *Draft) string { return "" },
			Display: func(d *Draft) string {
				switch {
				case d.Cookie != "":
					return fmt.Sprintf("new, %d characters", len(d.Cookie))
				case d.cookieStored:
					return "stored"
				}
				return "none"
			},
			Status: func(d *Draft) string {
				if d.cookieStored && storeOf(d) != d.oldStore {
					return "moves to the " + storeOf(d) + " store on save"
				}
				return ""
			},
			Set: func(d *Draft, v string) error {
				if strings.TrimSpace(v) == "" {
					return nil // keep
				}
				c, err := ExtractCookie(v)
				if err != nil {
					return err
				}
				d.Cookie = c
				return nil
			},
			Says: func(d *Draft) string {
				if d.Cookie == "" {
					if d.cookieStored {
						return "the stored one is kept"
					}
					return "no cookie yet: nothing is fetched until you add one"
				}
				return "ends ..." + d.Cookie[len(d.Cookie)-4:]
			},
		},
		{
			Key: "autostart", CLIOnly: true, Section: "Daemon", Title: "Start at login", Kind: KindBool, First: true,
			Help:    "The daemon holds the cookie, fetches at unlock, runs scheduled jobs and serves the dashboard. Start it when you log in (systemd user service)?",
			Options: boolOptions("enabled now and started; with the agent store it asks for approval at each login", "start it yourself: aoc daemon start"),
			Get:     func(d *Draft) string { return yesNo(d.Autostart) },
			Status:  func(d *Draft) string { return daemonState(d.c) },
			Set:     func(d *Draft, v string) error { d.Autostart = v == "yes"; return nil },
		},
		{
			Key: "team_repo", CLIOnly: true, Section: "Team", Title: "Stats repo", Kind: KindText,
			Help: "The team's git stats repo (URL or path), read with your own git credentials. Empty: no team.",
			Get:  func(d *Draft) string { return d.P.Team.Repo },
			Set:  func(d *Draft, v string) error { d.P.Team.Repo = strings.TrimSpace(v); return nil },
		},
		{
			Key: "team_poll", Section: "Team", Title: "Leaderboard poller", Kind: KindBool,
			Help:    "Maintainers: the daemon snapshots the private leaderboard into the stats repo (every 15 minutes in December, daily otherwise).",
			Show:    func(d *Draft) bool { return d.P.Team.Repo != "" },
			Options: boolOptions("this daemon polls and pushes", "someone else polls"),
			Get:     func(d *Draft) string { return yesNo(d.P.Team.Poll) },
			Set:     func(d *Draft, v string) error { d.P.Team.Poll = v == "yes"; return nil },
		},
		{
			Key: "bench_schedule", CLIOnly: true, Section: "Team", Title: "Scheduled benchmarks", Kind: KindBool,
			Help:    "The benchmark machine: the daemon benchmarks members' new commits (polled every 30 minutes) and runs a full job daily.",
			Show:    func(d *Draft) bool { return d.P.Team.Repo != "" },
			Options: boolOptions("this machine benchmarks on its own", "benchmarks only when queued by hand"),
			Get:     func(d *Draft) string { return yesNo(d.P.Bench.Schedule) },
			Set:     func(d *Draft, v string) error { d.P.Bench.Schedule = v == "yes"; return nil },
		},
		{
			Key: "run_mode", CLIOnly: true, Section: "Runs", Title: "Run solutions in",
			Help: "Where aoc run and aoc test execute your code. The dev VM (Linux x86-64): a warm VM per repo with the image's toolchain, the board's CPU and memory limits and no network while your code runs; about as fast as native once warm. Native: this machine's toolchain (the opt-in on macOS; not well tested there). -native on a command overrides it once.",
			Options: func(*Draft) []tui.Option {
				return []tui.Option{
					{Value: "vm", Label: "dev VM", Help: "a warm VM per repo; consistent with the team board"},
					{Value: "native", Label: "native", Help: "this machine's toolchain"},
				}
			},
			Get: func(d *Draft) string {
				if d.P.RunMode == "native" {
					return "native"
				}
				return "vm"
			},
			Display: func(d *Draft) string {
				if d.P.RunMode == "native" {
					return "native"
				}
				return "dev VM"
			},
			Set: func(d *Draft, v string) error {
				switch v {
				case "vm":
					d.P.RunMode = ""
				case "native":
					d.P.RunMode = "native"
				default:
					return fmt.Errorf("choose vm or native")
				}
				return nil
			},
		},
		{
			// Not CLIOnly: it changes only how much of a run is kept.
			Key: "output_cap", Section: "Runs", Title: "Run output kept",
			Kind: KindText,
			Help: "How much of what a run prints (stdout, stderr and build output, with timings) is recorded for the dashboard's output and replay views, in MiB, 1 to 256 (default 16). " +
				"Past it, recording stops and the view says so. A solution that animates a large grid may need more than the default. aoc run -output-cap MiB overrides it once.",
			Get: func(d *Draft) string { return strconv.Itoa(runs.OutputCap(d.P.OutputCap) >> 20) },
			Display: func(d *Draft) string {
				return fmt.Sprintf("%d MiB", runs.OutputCap(d.P.OutputCap)>>20)
			},
			Set: func(d *Draft, v string) error {
				mib, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "MiB")))
				if err != nil {
					return fmt.Errorf("a whole number of MiB from %d to %d", runs.OutputCapMinMiB, runs.OutputCapMaxMiB)
				}
				if err := runs.CheckOutputCap(mib); err != nil {
					return err
				}
				if mib == runs.OutputMax>>20 {
					mib = 0 // the default: left out of the profile
				}
				d.P.OutputCap = mib
				return nil
			},
		},
		{
			Key: "update", Section: "Updates", Title: "Self-update", Kind: KindChoice,
			Help: "Release binaries: check GitHub daily and install signed releases outside quiet windows (quiet windows: edit [update.quiet] in the profile).",
			Options: func(*Draft) []tui.Option {
				return []tui.Option{
					{Value: string(update.ModeAuto), Label: "auto", Help: "install by itself"},
					{Value: string(update.ModeNotify), Label: "notify", Help: "only say a new release is out"},
					{Value: string(update.ModeOff), Label: "off", Help: "never check"},
				}
			},
			Get: func(d *Draft) string { return orStr(d.P.Update.Mode, string(update.ModeAuto)) },
			Set: func(d *Draft, v string) error { d.P.Update.Mode = v; return nil },
		},
	}
}

func assistedField(key, title, help string, choice bool, ptr func(*contract.File) *string, valid func(string) error) Field {
	f := Field{
		Key: key, Section: "Solutions", Title: title, Help: help, Kind: KindText, First: true, CLIOnly: true,
		Show: func(d *Draft) bool { return d.P.Level == config.LevelAssisted },
		Get: func(d *Draft) string {
			if d.P.Solution == nil {
				if key == "executor" {
					return defaultLang()
				}
				return ""
			}
			return *ptr(d.P.Solution)
		},
		Set: func(d *Draft, v string) error {
			if valid != nil {
				if err := valid(v); err != nil {
					return err
				}
			}
			if d.P.Solution == nil {
				d.P.Solution = &contract.File{}
			}
			*ptr(d.P.Solution) = strings.TrimSpace(v)
			return nil
		},
	}
	if choice {
		f.Kind = KindChoice
		f.Options = func(*Draft) []tui.Option {
			var o []tui.Option
			for _, e := range executor.Known {
				o = append(o, tui.Option{Value: e, Label: e})
			}
			return o
		}
	}
	return f
}

// freshRepo: the repo has no aoc.toml yet (setup is about to start it).
func (d *Draft) freshRepo() bool {
	_, err := os.Stat(filepath.Join(d.repoAbs(), "aoc.toml"))
	return err != nil
}

// prevRepo is the previous year's repo, by the draft's own repo setting.
func (d *Draft) prevRepo() string {
	cfg := d.a.Config
	cfg.Profile = d.P
	return cfg.RepoFor(d.Year-1, "", d.c.home())
}

// sharedDefault is the shared code answer nobody gave: what the repo
// declares; none for an existing repo without [shared] (it is not changed
// unasked); for a new repo, last year's paths when it had any, else lib.
func (d *Draft) sharedDefault() string {
	if c, err := contract.Load(d.repoAbs()); err == nil {
		if ps := c.SharedPaths(); len(ps) > 0 {
			return strings.Join(ps, ", ")
		}
		return "none"
	}
	if ps, _ := scaffold.PreviousShared(d.prevRepo()); len(ps) > 0 {
		return strings.Join(ps, ", ")
	}
	return "lib"
}

// sharedChange reports whether Apply has [shared] work to do.
func (d *Draft) sharedChange() bool {
	return d.Shared != "" && d.Shared != d.sharedDefault() || d.Carry == "no"
}

// applyShared writes the shared code answer to aoc.toml (none: nothing),
// lets git keep it, and in a fresh repo copies last year's shared code
// when asked (the default).
func (d *Draft) applyShared(repo, lang string, fresh bool, ok, warn func(string, ...any)) {
	prevPaths, prevTest := scaffold.PreviousShared(d.prevRepo())
	v := orStr(d.Shared, d.sharedDefault())
	if v != "none" {
		var paths []string
		for _, x := range strings.Split(v, ",") {
			paths = append(paths, strings.TrimSpace(x))
		}
		test := scaffold.SharedTest(lang, paths)
		if slices.Equal(paths, prevPaths) && prevTest != "" {
			test = prevTest // last year's own command for the same code
		}
		changed, err := scaffold.WriteShared(repo, paths, test)
		if err != nil {
			warn("[shared] in %s/aoc.toml: %v", repo, err)
		} else if changed {
			ok("%s/aoc.toml: [shared] paths = %s", repo, strings.Join(paths, ", "))
			// Only with a new declaration: an existing repo's .gitignore
			// is not touched on every setup.
			if allowed, err := scaffold.AllowShared(repo, lang, paths); err != nil {
				warn(".gitignore: %v", err)
			} else if len(allowed) > 0 {
				ok(".gitignore keeps the source files in %s", strings.Join(allowed, ", "))
			}
		}
	}
	if !fresh || len(prevPaths) == 0 || orStr(d.Carry, "yes") != "yes" || filepath.Clean(d.prevRepo()) == filepath.Clean(repo) {
		return
	}
	copied, kept, err := scaffold.CopyShared(d.prevRepo(), repo, prevPaths)
	if err != nil {
		warn("copying shared code from %s: %v", d.prevRepo(), err)
	}
	if len(copied) > 0 {
		ok("copied %d file(s) of shared code (%s) from %s", len(copied), strings.Join(prevPaths, ", "), d.prevRepo())
	}
	if len(kept) > 0 {
		ok("kept %d file(s) that were there already: %s", len(kept), strings.Join(kept, ", "))
	}
}

// parseDefaultYear reads a default year: current (or 0) is 0, the current
// or upcoming event; else an event year up to that one.
func parseDefaultYear(v string, current int) (int, error) {
	v = strings.TrimSpace(v)
	if v == "current" || v == "0" {
		return 0, nil
	}
	y, err := strconv.Atoi(v)
	if err != nil || y < 2015 || y > current {
		return 0, fmt.Errorf("an event year, 2015 to %d, or current", current)
	}
	return y, nil
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func agentKeyName(d *Draft) string {
	if d.P.Secret.AgentKey == "" {
		return "-"
	}
	if keys, err := d.AgentKeys(); err == nil {
		for _, k := range keys {
			if k.Fingerprint() == d.P.Secret.AgentKey {
				return orStr(k.Comment, d.P.Secret.AgentKey)
			}
		}
	}
	return d.P.Secret.AgentKey + " (not in the agent now)"
}

func daemonState(c *Ctx) string {
	var st struct {
		Cookie string `json:"cookie"`
	}
	ok, err := DaemonCall(c.Getenv, "GET", "/api/daemon", nil, &st, time.Second)
	switch {
	case !ok:
		return "daemon not running"
	case err != nil:
		return "daemon: " + err.Error()
	}
	return "daemon running, cookie " + st.Cookie
}

// Result is one line of what Apply did.
type Result struct {
	Level string `json:"level"` // ok | warn | info
	Text  string `json:"text"`
}

// Apply writes the draft: repo files, the cookie (stored, moved or
// removed), the profile, the first day (first run), the login service, and
// tells a running daemon. It returns what it did, line by line.
func Apply(ctx context.Context, d *Draft) ([]Result, error) {
	var out []Result
	ok := func(f string, a ...any) { out = append(out, Result{"ok", fmt.Sprintf(f, a...)}) }
	warn := func(f string, a ...any) { out = append(out, Result{"warn", fmt.Sprintf(f, a...)}) }
	info := func(f string, a ...any) { out = append(out, Result{"info", fmt.Sprintf(f, a...)}) }
	a, p := d.a, d.P
	repo := d.repoAbs()

	if p.Level == "" || p.Level == config.LevelManaged {
		p.Level = config.LevelManaged
		p.Lang = orStr(p.Lang, defaultLang())
		p.Layout = orStr(p.Layout, config.DefaultLayout)
	}
	// The CLI makes sure the repo has its files (missing ones only); the
	// dashboard never writes to the repo.
	level := p.Level
	if d.InDaemon {
		level = "untouched"
	}
	fresh := d.freshRepo() // before the templates give it an aoc.toml
	switch level {
	case config.LevelManaged:
		created, err := scaffold.InitRepo(scaffold.Options{Repo: repo, Lang: p.Lang, Layout: p.Layout, Year: d.Year, GitHub: p.GitHub})
		if err != nil {
			return out, err
		}
		if len(created) > 0 {
			ok("repo %s: created %s", repo, strings.Join(created, ", "))
		}
	case config.LevelAssisted:
		if err := os.MkdirAll(repo, 0o755); err != nil {
			return out, err
		}
		wrote, err := scaffold.WriteContract(repo, *p.Solution)
		if err != nil {
			return out, err
		}
		if wrote {
			ok("repo %s: wrote aoc.toml", repo)
		} else {
			info("%s/aoc.toml exists and was kept; your commands are in the profile", repo)
		}
	}
	if level == config.LevelManaged && d.AddTags {
		if changed, err := scaffold.AddModeTags(repo); err != nil {
			warn("adding {tags} to %s/aoc.toml: %v", repo, err)
		} else if changed {
			ok(`%s/aoc.toml: go build (and go test) take -tags "{tags}"`, repo)
		}
	}
	if level != "untouched" && d.Git && p.Level != config.LevelBYO && !app.InsideGit(repo) {
		if _, err := exec.LookPath("git"); err == nil {
			if o, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
				warn("git init: %v %s", err, o)
			} else {
				ok("git initialised (its .gitignore allows only code)")
			}
		}
	}
	if level == config.LevelManaged {
		d.applyShared(repo, p.Lang, fresh, ok, warn)
	}

	// The cookie: stored, moved to the new store, or removed.
	cfg := a.Config
	cfg.Profile = p
	newSecrets := app.OpenSecrets(cfg, d.c.Getenv)
	newStore := cfg.SecretStore()
	cookie := d.cookieStored
	switch {
	case newStore == secrets.KindNone:
		if d.cookieStored {
			if err := d.oldSecrets.Delete(secrets.SessionCookie); err != nil {
				return out, err
			}
			ok("removed the stored cookie (store: none)")
		}
		cookie = false
	case d.Cookie != "":
		if err := newSecrets.Set(secrets.SessionCookie, d.Cookie); err != nil {
			return out, fmt.Errorf("storing the cookie: %w", err)
		}
		if d.oldStore != newStore && d.cookieStored {
			d.oldSecrets.Delete(secrets.SessionCookie)
		}
		a.Cache().ClearAuth()
		ok("cookie stored (%s store)", newStore)
		cookie = true
	case d.cookieStored && d.oldStore != newStore:
		v, err := d.oldSecrets.Get(secrets.SessionCookie)
		if err != nil {
			return out, fmt.Errorf("moving the cookie from the %s store: %w", d.oldStore, err)
		}
		if err := newSecrets.Set(secrets.SessionCookie, v); err != nil {
			return out, err
		}
		if err := d.oldSecrets.Delete(secrets.SessionCookie); err != nil {
			return out, err
		}
		ok("cookie moved from the %s store to the %s store", d.oldStore, newStore)
	case d.cookieStored && newStore == secrets.KindAgent && d.orig.Secret.AgentKey != "" && d.orig.Secret.AgentKey != p.Secret.AgentKey:
		// Another key, same vault file: read with the old key, write with
		// the new one (the write replaces the vault, so nothing to delete).
		v, err := d.oldSecrets.Get(secrets.SessionCookie)
		if err != nil {
			return out, fmt.Errorf("re-encrypting the cookie for the new key: reading it with the old key: %w (paste the cookie again instead)", err)
		}
		if err := newSecrets.Set(secrets.SessionCookie, v); err != nil {
			return out, err
		}
		ok("cookie re-encrypted for the new agent key")
	}

	// -year only picks the repo; the default year is its own setting.
	before := a.Config.Profile
	beforeRepo, _ := filepath.Abs(a.Config.RepoFor(d.Year, "", d.c.home()))
	if err := a.Config.WriteProfile(p); err != nil {
		return out, err
	}
	a.Config.Profile = p
	a.Secrets = newSecrets
	ok("settings written to %s", a.Config.ProfilePath())

	if (d.FirstRun || beforeRepo != repo) && !d.InDaemon {
		day := d.Day
		if day == 0 {
			day = latestUnlocked(a, d.Year)
		}
		if a.Calendar.Check(d.Year, day) == nil {
			if p.Level == config.LevelManaged {
				files, err := scaffold.NewDay(scaffold.Options{Repo: repo, Lang: p.Lang, Layout: p.Layout, Year: d.Year}, day)
				if err != nil {
					return out, err
				}
				if len(files) > 0 {
					ok("day %d scaffolded: %s", day, strings.Join(files, ", "))
				}
				d.Scaffolded = day
			}
			if calendar.Unlocked(d.Year, day, a.Clock.Now()) && (cookie || a.BaseURL != "") {
				if w, err := a.Watcher(d.Year); err != nil {
					warn("not fetching day %d: %v", day, err)
				} else if res, err := w.Sync(ctx, day); err != nil {
					warn("fetching day %d: %v", day, err)
				} else {
					ok("fetched: day %d story and input (%d sample suggestions)", day, res.Samples)
					d.Scaffolded = day
				}
			}
		}
	}

	switch {
	case d.Autostart && !d.autostartWas:
		unit, err := DaemonServiceUnit(d.c)
		if err == nil {
			err = installService(d.c, unit)
		}
		if err == nil {
			err = runSystemctl(d.c, "start", DaemonService+".service")
		}
		if err != nil {
			warn("starting the daemon at login: %v (aoc daemon enable)", err)
		} else {
			ok("the daemon starts at login, and was started now")
		}
	case !d.Autostart && d.autostartWas:
		if err := removeService(d.c); err != nil {
			warn("removing the login service: %v", err)
		} else {
			ok("the daemon no longer starts at login")
		}
	}

	// A running daemon picks up the change.
	if d.InDaemon {
		// The daemon restarts itself with the new settings.
	} else if running, _ := DaemonCall(d.c.Getenv, "GET", "/api/daemon", nil, nil, time.Second); running {
		if d.Cookie != "" || d.oldStore != newStore || before.Secret.AgentKey != p.Secret.AgentKey {
			if _, err := DaemonCall(d.c.Getenv, "POST", "/api/daemon/unlock", nil, nil, 3*time.Minute); err != nil {
				warn("the daemon could not read the cookie: %v (aoc daemon unlock)", err)
			} else {
				ok("the running daemon read the cookie again")
			}
		}
		if before.Team != p.Team || before.Bench != p.Bench || !reflect.DeepEqual(before.Update, p.Update) || before.EarlyCode != p.EarlyCode {
			info("restart the daemon to apply team, benchmark, update or code-before-unlock settings: aoc daemon restart")
		}
	}

	lang := p.Lang
	if p.Level == config.LevelAssisted && p.Solution != nil {
		lang = p.Solution.Executor
	}
	if lang != "" {
		if _, err := exec.LookPath(lang); err != nil {
			warn("%s is not installed; install it to build and run your solutions", lang)
		}
	}
	return out, nil
}

// ProfileChanged reports whether the draft differs from the profile it
// started from.
func (d *Draft) ProfileChanged() bool { return !reflect.DeepEqual(d.orig, d.P) }

// Step is one suggested next command.
type Step struct{ Cmd, Why string }

// NextSteps are the commands worth running after a first setup.
func NextSteps(d *Draft) []Step {
	var out []Step
	managed := d.P.Level == config.LevelManaged || d.P.Level == ""
	if d.Scaffolded > 0 {
		out = append(out, Step{fmt.Sprintf("aoc run %d", d.Scaffolded), "run your solution on the input"},
			Step{fmt.Sprintf("aoc test %d", d.Scaffolded), "run it on the confirmed samples"})
	}
	if !d.Autostart {
		out = append(out, Step{"aoc daemon start", "fetches at unlock and serves the dashboard"})
	}
	out = append(out, Step{"aoc daemon status", "whether it holds the cookie, and the dashboard address"})
	if managed {
		out = append(out, Step{"aoc new DAY", "scaffold another day"})
	}
	return append(out, Step{"aoc setup", "change any of this later"})
}

func installService(c *Ctx, unit string) error {
	quiet := *c
	quiet.Env.Stdout = discard{}
	return InstallUserService(&quiet, DaemonService, unit, false, false)
}

func removeService(c *Ctx) error {
	quiet := *c
	quiet.Env.Stdout = discard{}
	return InstallUserService(&quiet, DaemonService, "", true, false)
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
