package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadAndThrottleFloor(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "profile.toml"), []byte(`schema = 1
contact = "me@example.invalid"
repo = "~/aoc"
[years.2026]
days = 12
[gateway]
min_interval = "1s"
`), 0o600)
	env := map[string]string{"AOC_CONFIG_DIR": dir, "AOC_DATA_DIR": dir, "HOME": "/h"}
	c, err := Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := c.MinInterval(false); d != 5*time.Second {
		t.Fatalf("real-host throttle below the floor: %v", d)
	}
	if d, _ := c.MinInterval(true); d != time.Second {
		t.Fatalf("fake throttle: %v", d)
	}
	if cal, _ := c.Calendar(); cal.DaysIn(2026) != 12 {
		t.Fatal("years")
	}
	if c.RepoDir("", "/h") != "/h/aoc" || c.RepoDir("x", "/h") != "x" {
		t.Fatal("repo dir")
	}
	os.WriteFile(filepath.Join(dir, "profile.toml"), []byte("schema = 2\n"), 0o600)
	if _, err := Load(func(k string) string { return env[k] }); err == nil {
		t.Fatal("newer profile accepted")
	}
}

// One repo per year: an override, the profile repo for its own year, else
// a sibling named after the year.
func TestRepoFor(t *testing.T) {
	c := Config{Profile: Profile{Repo: "~/aoc/adventofcode-2026", Years: map[string]YearConfig{"2019": {Repo: "/elsewhere/old"}}}}
	for _, tc := range []struct {
		year     int
		explicit string
		want     string
	}{
		{2026, "", "/h/aoc/adventofcode-2026"},
		{2015, "", "/h/aoc/adventofcode-2015"},
		{2019, "", "/elsewhere/old"},
		{2015, "/x", "/x"},
		{0, "", "/h/aoc/adventofcode-2026"},
	} {
		if got := c.RepoFor(tc.year, tc.explicit, "/h"); got != tc.want {
			t.Errorf("RepoFor(%d, %q) = %q, want %q", tc.year, tc.explicit, got, tc.want)
		}
	}
	// A name without a year: the profile year says whose it is.
	c = Config{Profile: Profile{Repo: "/r/solutions", Year: 2026}}
	if got := c.RepoFor(2015, "", "/h"); got != "/r/solutions-2015" {
		t.Errorf("no year in the name: %q", got)
	}
	if got := c.RepoFor(2026, "", "/h"); got != "/r/solutions" {
		t.Errorf("own year: %q", got)
	}
	// Neither: the one repo serves every year, as before.
	c = Config{Profile: Profile{Repo: "/r/solutions"}}
	if got := c.RepoFor(2015, "", "/h"); got != "/r/solutions" {
		t.Errorf("unknown year: %q", got)
	}
}

// SetRepoFor is RepoFor the other way round: another year's repo becomes a
// [years.YYYY] repo, the profile repo only changes for its own year, and
// a repo RepoFor already gives is not written.
func TestSetRepoFor(t *testing.T) {
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	owner := func() Config {
		return Config{Profile: Profile{Repo: "~/aoc/adventofcode-2026", Years: map[string]YearConfig{"2024": {Repo: "/old/2024", Days: 25}}}}
	}
	orig := owner()
	c := owner()
	c.SetRepoFor(2015, "/x/aoc-2015", "/h", now)
	if c.Profile.Repo != "~/aoc/adventofcode-2026" || c.Profile.Years["2015"].Repo != "/x/aoc-2015" {
		t.Fatalf("another year: %+v", c.Profile)
	}
	if len(orig.Profile.Years) != 1 {
		t.Fatal("the original's years map was changed")
	}
	c = owner()
	c.SetRepoFor(2024, "/new/2024", "/h", now)
	if y := c.Profile.Years["2024"]; y.Repo != "/new/2024" || y.Days != 25 || c.Profile.Repo != orig.Profile.Repo {
		t.Fatalf("an override: %+v", c.Profile)
	}
	c = owner()
	c.SetRepoFor(2015, "~/aoc/adventofcode-2015", "/h", now)
	if _, ok := c.Profile.Years["2015"]; ok {
		t.Fatal("the default name was written")
	}
	c = owner()
	c.SetRepoFor(2026, "~/aoc/adventofcode-2026-b", "/h", now)
	if c.Profile.Repo != "~/aoc/adventofcode-2026-b" || len(c.Profile.Years) != 1 {
		t.Fatalf("the profile repo's own year: %+v", c.Profile)
	}
	// A name without a year and no profile year: the default year's.
	c = Config{Profile: Profile{Repo: "/r/solutions"}}
	c.SetRepoFor(2026, "/r/sol", "/h", now)
	if c.Profile.Repo != "/r/sol" {
		t.Fatalf("default year: %+v", c.Profile)
	}
	c = Config{Profile: Profile{Repo: "/r/solutions"}}
	c.SetRepoFor(2015, "/r/sol-2015", "/h", now)
	if c.Profile.Repo != "/r/solutions" || c.Profile.Years["2015"].Repo != "/r/sol-2015" {
		t.Fatalf("another year, no year in the name: %+v", c.Profile)
	}
	// No profile repo yet: it becomes the profile repo.
	c = Config{}
	c.SetRepoFor(2015, "~/adventofcode-2015", "/h", now)
	if c.Profile.Repo != "~/adventofcode-2015" || c.Profile.Years != nil {
		t.Fatalf("first: %+v", c.Profile)
	}
}
