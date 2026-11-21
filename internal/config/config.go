// Package config loads the user's profile (~/.config/aoc/profile.toml). The
// setup installer writes it from milestone 4 on; until then it is hand-written.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/PeterDeKok/adventofcode-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-2026/internal/paths"
	"github.com/PeterDeKok/adventofcode-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-2026/internal/tomlx"
)

// ProfileSchema is the current profile schema version.
const ProfileSchema = 1

// Profile is the user's configuration.
type Profile struct {
	Schema      int                   `toml:"schema" doc:"format version"`
	Contact     string                `toml:"contact" doc:"contact address sent in the User-Agent to adventofcode.com; required before the tool contacts it"`
	Year        int                   `toml:"year,omitempty" doc:"default event year (default: the current or most recent event)"`
	Leaderboard string                `toml:"leaderboard,omitempty" doc:"private leaderboard id"`
	Years       map[string]YearConfig `toml:"years,omitempty" doc:"per-year overrides, keyed by year"`
	Gateway     GatewayConfig         `toml:"gateway,omitempty" doc:"adventofcode.com gateway settings"`
}

// YearConfig overrides per-year facts.
type YearConfig struct {
	Days int `toml:"days,omitempty" doc:"number of puzzle days"`
}

// GatewayConfig tunes the gateway. Durations use Go syntax ("5s").
type GatewayConfig struct {
	MinInterval string `toml:"min_interval,omitempty" doc:"minimum time between requests to adventofcode.com (default 5s; cannot go lower)"`
	FetchDelay  string `toml:"fetch_delay,omitempty" doc:"how long after unlock the watcher fetches (default 5s)"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "profile",
		Path:     "~/.config/aoc/profile.toml (config dir, not data dir)",
		Encoding: "TOML",
		Schema:   ProfileSchema,
		Doc:      "The user's profile. Hand-written until the setup installer exists.",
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
	if _, err := c.MinInterval(); err != nil {
		return c, err
	}
	if _, err := c.FetchDelay(); err != nil {
		return c, err
	}
	if _, err := c.Calendar(); err != nil {
		return c, err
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

// MinInterval is the gateway throttle; it never goes below MinGatewayInterval.
func (c Config) MinInterval() (time.Duration, error) {
	d, err := duration(c.Profile.Gateway.MinInterval, MinGatewayInterval)
	if err != nil {
		return 0, fmt.Errorf("profile: gateway.min_interval: %w", err)
	}
	return max(d, MinGatewayInterval), nil
}

// FetchDelay is how long after unlock the watcher fetches.
func (c Config) FetchDelay() (time.Duration, error) {
	d, err := duration(c.Profile.Gateway.FetchDelay, 5*time.Second)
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
