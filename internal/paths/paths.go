// Package paths resolves the tool's local directories following the XDG base
// directory spec. Puzzle data lives under the data dir and never inside a repo.
package paths

import (
	"errors"
	"os"
	"path/filepath"
)

// Dirs holds the directories the tool reads and writes.
type Dirs struct {
	Data   string // inputs, raw AoC responses, logs: ~/.local/share/aoc
	Config string // profile and secrets: ~/.config/aoc
	Cache  string // rebuildable: VM kernel and images: ~/.cache/aoc
}

// Resolve returns the directories, honouring AOC_DATA_DIR / AOC_CONFIG_DIR /
// AOC_CACHE_DIR first, then the XDG_*_HOME variables, then the XDG defaults.
func Resolve(getenv func(string) string) (Dirs, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	home := getenv("HOME")
	pick := func(override, xdg, fallback string) (string, error) {
		if v := getenv(override); v != "" {
			return filepath.Abs(v)
		}
		if v := getenv(xdg); v != "" && filepath.IsAbs(v) {
			return filepath.Join(v, "aoc"), nil
		}
		if home == "" {
			return "", errors.New("cannot resolve directories: HOME is not set")
		}
		return filepath.Join(home, fallback, "aoc"), nil
	}
	data, err := pick("AOC_DATA_DIR", "XDG_DATA_HOME", filepath.Join(".local", "share"))
	if err != nil {
		return Dirs{}, err
	}
	cfg, err := pick("AOC_CONFIG_DIR", "XDG_CONFIG_HOME", ".config")
	if err != nil {
		return Dirs{}, err
	}
	cache, err := pick("AOC_CACHE_DIR", "XDG_CACHE_HOME", ".cache")
	if err != nil {
		return Dirs{}, err
	}
	return Dirs{Data: data, Config: cfg, Cache: cache}, nil
}
