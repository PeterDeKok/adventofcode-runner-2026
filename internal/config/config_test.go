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
