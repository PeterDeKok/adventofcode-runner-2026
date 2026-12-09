// Package config loads the user's profile (~/.config/aoc/profile.toml), which
// `aoc setup` writes (hand-editing it is fine too).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/paths"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// ProfileSchema is the current profile schema version.
const ProfileSchema = 1

// Profile is the user's configuration.
type Profile struct {
	Schema      int                   `toml:"schema" doc:"format version"`
	Contact     string                `toml:"contact" doc:"contact address sent in the User-Agent to adventofcode.com; required before the tool contacts it"`
	Year        int                   `toml:"year,omitempty" doc:"default event year (default: the current or most recent event)"`
	Leaderboard string                `toml:"leaderboard,omitempty" doc:"private leaderboard id"`
	Repo        string                `toml:"repo,omitempty" doc:"default solution repo for aoc run (default: the current directory); ~ is expanded"`
	Years       map[string]YearConfig `toml:"years,omitempty" doc:"per-year overrides, keyed by year"`
	Gateway     GatewayConfig         `toml:"gateway,omitempty" doc:"adventofcode.com gateway settings"`

	// Handholding (written by aoc setup).
	Level       string         `toml:"level,omitempty" doc:"managed | assisted | byo: how much the tool does in the solution repo"`
	Lang        string         `toml:"lang,omitempty" doc:"go | node: language of the scaffolded templates (managed)"`
	Layout      string         `toml:"layout,omitempty" doc:"directory of a day's code, with placeholders {day} {dd} (managed; default d{dd})"`
	Solution    *contract.File `toml:"solution,omitempty" doc:"command templates in aoc.toml form (assisted); aoc setup writes them to the repo's aoc.toml"`
	GitHub      string         `toml:"github,omitempty" doc:"your GitHub account: new repos get the Go module path github.com/<account>/<repo name> (managed)"`
	ReadmeStats bool           `toml:"readme_stats,omitempty" doc:"keep a stars and benchmark table in each year's README (between aoc:stats markers), updated after an accepted submit and after your benchmarks"`
	EarlyCode   bool           `toml:"early_code,omitempty" doc:"the daemon creates the day's code (as aoc new DAY) 5 minutes before the day's own unlock, announced 30 s ahead so the dashboard can skip it; the game day only (managed)"`
	// NotifyUnlock is an opt-in because a notification is an interruption:
	// the dashboard's strip counts down either way.
	NotifyUnlock bool `toml:"notify_unlock,omitempty" doc:"the dashboard sends one desktop notification 10 minutes before each game day's unlock (with the browser's permission)"`

	Update UpdateConfig `toml:"update,omitempty" doc:"self-update of release binaries"`
	Team   TeamConfig   `toml:"team,omitempty" doc:"the team's stats repo (Team view)"`
	Bench  BenchConfig  `toml:"bench,omitempty" doc:"benchmark machine settings (maintainers)"`
	Secret SecretConfig `toml:"secrets,omitempty" doc:"where the session cookie is kept"`
	// RunMode picks the executor for aoc run and aoc test: "" (the dev VM,
	// Linux x86-64) or "native" (the host's toolchain; the opt-in on macOS).
	RunMode string `toml:"run_mode,omitempty" doc:"executor for aoc run/test: empty for the dev VM (Linux x86-64), native for the host toolchain (explicit opt-in, e.g. macOS)"`
	// OutputCap is in MiB so the file stays readable; the bounds and the
	// default live with the recording (runs.OutputCap).
	OutputCap int `toml:"output_cap,omitempty" doc:"how much of what a run prints (stdout, stderr, build output) its recording keeps, in MiB: 1 to 256 (default 16); aoc run -output-cap overrides it once"`
}

// SecretConfig is the [secrets] section.
type SecretConfig struct {
	Store       string `toml:"store,omitempty" doc:"agent (encrypted with a key from your SSH agent) | file (plain, readable by you alone) | none (no cookie: no requests); default file"`
	AgentKey    string `toml:"agent_key,omitempty" doc:"agent: fingerprint (SHA256:...) of the ssh-ed25519 key in your SSH agent"`
	AgentSocket string `toml:"agent_socket,omitempty" doc:"agent: the agent's socket (default $SSH_AUTH_SOCK)"`
}

// SecretStore is the configured store kind.
func (c Config) SecretStore() string {
	if c.Profile.Secret.Store == "" {
		return "file"
	}
	return c.Profile.Secret.Store
}

// BenchConfig is the [bench] section.
type BenchConfig struct {
	Machine  string `toml:"machine,omitempty" doc:"name of this benchmark machine in the stats repo (default \"bench\"); a hardware hash is appended"`
	Schedule bool   `toml:"schedule,omitempty" doc:"the daemon benchmarks on its own: members' new commits (polled every 30 minutes) and a full job daily"`
}

// TeamConfig is the [team] section.
type TeamConfig struct {
	Repo   string `toml:"repo,omitempty" doc:"stats repo, as git understands it (URL or path); read with your own git credentials"`
	Branch string `toml:"branch,omitempty" doc:"branch to follow (default: the remote's default branch)"`
	Sync   string `toml:"sync,omitempty" doc:"how often the daemon syncs the stats repo, Go duration (default 10m; \"off\" for only on demand)"`
	Poll   bool   `toml:"poll,omitempty" doc:"maintainers: the daemon snapshots the private leaderboard into the stats repo (every 15 minutes in December, daily otherwise)"`
}

// DefaultTeamSync is how often aoc serve syncs the stats repo.
const DefaultTeamSync = 10 * time.Minute

// TeamSync is the stats repo sync interval (0: off).
func (c Config) TeamSync() (time.Duration, error) {
	if c.Profile.Team.Sync == "off" {
		return 0, nil
	}
	d, err := duration(c.Profile.Team.Sync, DefaultTeamSync)
	if err == nil && d > 0 && d < time.Minute {
		err = errors.New("at least 1m")
	}
	if err != nil {
		return 0, fmt.Errorf("profile: team.sync: %w", err)
	}
	return d, nil
}

// UpdateConfig is the [update] section. Quiet windows are [[update.quiet]].
type UpdateConfig struct {
	Mode        string          `toml:"mode,omitempty" doc:"auto (default): check daily and install; notify: check and tell; off"`
	UnlockQuiet *bool           `toml:"unlock_quiet,omitempty" doc:"keep December's unlock (04:30-07:00 UTC) free of updates (default true)"`
	Quiet       []update.Window `toml:"quiet,omitempty" doc:"more quiet windows: from/to HH:MM, tz, months, weekdays, note"`
}

// UpdatePolicy resolves the [update] section.
func (c Config) UpdatePolicy() (update.Policy, error) {
	u := c.Profile.Update
	p := update.Policy{Mode: update.Mode(u.Mode)}
	switch p.Mode {
	case "":
		p.Mode = update.ModeAuto
	case update.ModeAuto, update.ModeNotify, update.ModeOff:
	default:
		return p, fmt.Errorf("update.mode %q: want auto, notify or off", u.Mode)
	}
	if u.UnlockQuiet == nil || *u.UnlockQuiet {
		p.Windows = append(p.Windows, update.UnlockWindow)
	}
	for i, w := range u.Quiet {
		if err := w.Check(); err != nil {
			return p, fmt.Errorf("update.quiet[%d]: %w", i, err)
		}
		p.Windows = append(p.Windows, w)
	}
	return p, nil
}

// Handholding levels.
const (
	LevelManaged  = "managed"  // the tool scaffolds days and owns build and test commands
	LevelAssisted = "assisted" // the developer's command templates; the tool handles the rest
	LevelBYO      = "byo"      // bring your own: an existing aoc.toml or Makefile
)

// DefaultLayout is where a managed day's code lives.
const DefaultLayout = "d{dd}"

// DayDir expands the layout for a day.
func (p Profile) DayDir(day int) string {
	l := p.Layout
	if l == "" {
		l = DefaultLayout
	}
	return strings.NewReplacer("{day}", strconv.Itoa(day), "{dd}", fmt.Sprintf("%02d", day)).Replace(l)
}

// WriteProfile writes the profile (0600, in a 0700 directory).
func (c Config) WriteProfile(p Profile) error {
	p.Schema = ProfileSchema
	b, err := tomlx.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.Dirs.Config, 0o700); err != nil {
		return err
	}
	return store.WriteFileAtomic(c.ProfilePath(), b) // store.FilePerm: 0600
}

// YearConfig overrides per-year facts.
type YearConfig struct {
	Days int    `toml:"days,omitempty" doc:"number of puzzle days"`
	Repo string `toml:"repo,omitempty" doc:"solution repo for that year (default: next to repo, named after the year: adventofcode-2026 -> adventofcode-2015); ~ is expanded"`
}

// GatewayConfig tunes the gateway. Durations use Go syntax ("5s").
type GatewayConfig struct {
	MinInterval string `toml:"min_interval,omitempty" doc:"minimum time between requests (default 5s; cannot go lower against adventofcode.com)"`
	FetchDelay  string `toml:"fetch_delay,omitempty" doc:"how long after unlock the watcher fetches (default: how far this clock runs ahead of adventofcode.com plus 1s, measured from its responses; 3s before a measurement)"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "profile",
		Path:     "~/.config/aoc/profile.toml (config dir, not data dir)",
		Encoding: "TOML",
		Schema:   ProfileSchema,
		Doc:      "The user's profile, written by aoc setup (and fine to edit by hand). [solution] has the aoc.toml structure.",
		Example:  Profile{},
	})
}

// Config is the loaded profile plus resolved directories.
type Config struct {
	Dirs    paths.Dirs
	Profile Profile
}

// ProfilePath returns the profile location.
func (c Config) ProfilePath() string { return filepath.Join(c.Dirs.Config, "profile.toml") }

// SecretsDir returns where the dev secret store keeps its files.
func (c Config) SecretsDir() string { return filepath.Join(c.Dirs.Config, "secrets") }

// Load resolves directories and reads the profile. A missing profile yields
// defaults.
func Load(getenv func(string) string) (Config, error) {
	dirs, err := paths.Resolve(getenv)
	if err != nil {
		return Config{}, err
	}
	c := Config{Dirs: dirs, Profile: Profile{Schema: ProfileSchema}}
	b, err := os.ReadFile(c.ProfilePath())
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var p Profile
	if err := tomlx.Unmarshal(b, &p); err != nil {
		return c, fmt.Errorf("%s: %w", c.ProfilePath(), err)
	}
	if err := store.CheckSchema(c.ProfilePath(), p.Schema, ProfileSchema); err != nil {
		return c, err
	}
	c.Profile = p
	if _, err := c.MinInterval(false); err != nil {
		return c, err
	}
	if _, err := c.FetchDelay(); err != nil {
		return c, err
	}
	if _, err := c.Calendar(); err != nil {
		return c, err
	}
	if _, err := c.TeamSync(); err != nil {
		return c, err
	}
	switch s := c.Profile.Secret; s.Store {
	case "", "file", "none":
	case "agent":
		if !strings.HasPrefix(s.AgentKey, "SHA256:") {
			return c, fmt.Errorf("%s: [secrets] store = \"agent\" needs agent_key = \"SHA256:...\" (run aoc setup)", c.ProfilePath())
		}
	default:
		return c, fmt.Errorf("%s: [secrets] store %q: want agent, file or none", c.ProfilePath(), s.Store)
	}
	if _, err := c.UpdatePolicy(); err != nil {
		return c, fmt.Errorf("%s: %w", c.ProfilePath(), err)
	}
	return c, nil
}

// Calendar builds the calendar from per-year overrides.
func (c Config) Calendar() (calendar.Calendar, error) {
	cal := calendar.Calendar{Days: map[int]int{}}
	for k, y := range c.Profile.Years {
		year, err := strconv.Atoi(k)
		if err != nil {
			return cal, fmt.Errorf("profile: years.%s: not a year", k)
		}
		if y.Days > 0 {
			cal.Days[year] = y.Days
		}
	}
	return cal, nil
}

// MinGatewayInterval is the floor for the throttle.
const MinGatewayInterval = 5 * time.Second

// MinInterval is the gateway throttle. Against adventofcode.com it never goes
// below MinGatewayInterval; against a fake server (fake=true) any value is
// allowed, so tests and rehearsals can run fast.
func (c Config) MinInterval(fake bool) (time.Duration, error) {
	d, err := duration(c.Profile.Gateway.MinInterval, MinGatewayInterval)
	if err != nil {
		return 0, fmt.Errorf("profile: gateway.min_interval: %w", err)
	}
	if fake {
		return d, nil
	}
	return max(d, MinGatewayInterval), nil
}

// FetchDelay is how long after unlock the watcher fetches when the profile
// says (0: measured from the clock skew, see gateway.FetchDelay).
func (c Config) FetchDelay() (time.Duration, error) {
	d, err := duration(c.Profile.Gateway.FetchDelay, 0)
	if err != nil {
		return 0, fmt.Errorf("profile: gateway.fetch_delay: %w", err)
	}
	return d, nil
}

func duration(s string, def time.Duration) (time.Duration, error) {
	if s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err == nil && d < 0 {
		err = errors.New("negative duration")
	}
	return d, err
}

// DefaultYear is the profile year, else the current or upcoming event year:
// from November on that is this year's event, before that last year's.
func (c Config) DefaultYear(now time.Time) int {
	if c.Profile.Year != 0 {
		return c.Profile.Year
	}
	now = now.UTC()
	if now.Month() >= time.November {
		return now.Year()
	}
	return now.Year() - 1
}

// RepoFor is the solution repo for a year: one repo per year. An explicit
// repo wins, then [years.YYYY] repo, then the profile repo when it is that
// year's (its name holds the year, else the profile year, else it serves
// every year), else a sibling named after the year: adventofcode-2026 ->
// adventofcode-2015, solutions -> solutions-2015.
func (c Config) RepoFor(year int, explicit, home string) string {
	if explicit != "" {
		return c.RepoDir(explicit, home)
	}
	if y, ok := c.Profile.Years[strconv.Itoa(year)]; ok && y.Repo != "" {
		return c.RepoDir(y.Repo, home)
	}
	base := c.RepoDir("", home)
	if year == 0 || c.Profile.Repo == "" {
		return base
	}
	name := filepath.Base(filepath.Clean(base))
	switch own := c.RepoYear(); {
	case own == 0 || own == year:
		return base
	case yearInName.MatchString(name):
		return filepath.Join(filepath.Dir(base), yearInName.ReplaceAllLiteralString(name, strconv.Itoa(year)))
	}
	return filepath.Join(filepath.Dir(base), name+"-"+strconv.Itoa(year))
}

// RepoYear is the year whose repo the profile repo is: the year in its name,
// else the profile year; 0 when it has neither (it then serves every year
// without a [years.YYYY] repo).
func (c Config) RepoYear() int {
	if c.Profile.Repo == "" {
		return 0
	}
	if m := yearInName.FindString(filepath.Base(filepath.Clean(c.Profile.Repo))); m != "" {
		y, _ := strconv.Atoi(m)
		return y
	}
	return c.Profile.Year
}

// SetRepoFor records repo as the year's solution repo in the profile, the
// other way round from RepoFor: a [years.YYYY] repo is replaced; the
// profile repo is set when there is none yet, or when it is that year's
// (RepoYear, else the default year at now); any other year gets a
// [years.YYYY] repo, so the profile repo and every other year's stay as
// they are. A repo RepoFor already resolves to is not written.
func (c *Config) SetRepoFor(year int, repo, home string, now time.Time) {
	key := strconv.Itoa(year)
	yc, has := c.Profile.Years[key]
	switch {
	case has && yc.Repo != "":
	case c.Profile.Repo == "":
		c.Profile.Repo = repo
		return
	case filepath.Clean(c.RepoDir(repo, home)) == filepath.Clean(c.RepoFor(year, "", home)):
		return
	case orInt(c.RepoYear(), c.DefaultYear(now)) == year:
		c.Profile.Repo = repo
		return
	}
	years := make(map[string]YearConfig, len(c.Profile.Years)+1)
	for k, v := range c.Profile.Years {
		years[k] = v
	}
	yc.Repo = repo
	years[key] = yc
	c.Profile.Years = years
}

func orInt(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

// yearInName finds an event year in a repo's name.
var yearInName = regexp.MustCompile(`20[1-9][0-9]`)

// RepoDir resolves a repo setting (~ expanded); "" is the profile repo. For
// a year's repo use RepoFor.
func (c Config) RepoDir(explicit, home string) string {
	r := explicit
	if r == "" {
		r = c.Profile.Repo
	}
	if r == "" {
		return "."
	}
	if r == "~" || strings.HasPrefix(r, "~/") {
		r = filepath.Join(home, strings.TrimPrefix(r, "~"))
	}
	return r
}
