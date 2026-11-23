package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// The template hash is the day's code hash of a day nobody has touched:
// equal right after NewDay, different after an edit, equal again after
// undoing it, and unaffected by what lies outside the day (shared files
// count on both sides, other days on neither).
func TestTemplateDayHash(t *testing.T) {
	for _, lang := range []string{"go", "node"} {
		t.Run(lang, func(t *testing.T) {
			dir := t.TempDir()
			env := map[string]string{"AOC_DATA_DIR": dir + "/d", "AOC_CONFIG_DIR": dir + "/c", "AOC_CACHE_DIR": dir + "/x", "HOME": dir}
			a, err := Open(Options{Getenv: func(k string) string { return env[k] }})
			if err != nil {
				t.Fatal(err)
			}
			repo := filepath.Join(dir, "adventofcode-2026")
			a.Config.Profile.Lang, a.Config.Profile.Repo = lang, repo
			res, err := a.NewDay(2026, 3, "", dir)
			if err != nil || len(res.Files) == 0 {
				t.Fatalf("NewDay: %+v %v", res, err)
			}
			tmpl := func() string { return a.TemplateDayHash(2026, 3, "", dir) }
			if h := tmpl(); h == "" || h != repofiles.DayHash(repo, 3) {
				t.Fatalf("fresh day: template %q, code %q", h, repofiles.DayHash(repo, 3))
			}
			main := filepath.Join(repo, filepath.FromSlash(res.Files[0]))
			orig, _ := os.ReadFile(main)
			os.WriteFile(main, append(append([]byte{}, orig...), "// edited\n"...), 0o644)
			if tmpl() == repofiles.DayHash(repo, 3) {
				t.Fatal("an edited day still counts as the template")
			}
			os.WriteFile(main, orig, 0o644)
			toml, _ := os.ReadFile(filepath.Join(repo, "aoc.toml"))
			os.WriteFile(filepath.Join(repo, "aoc.toml"), append(toml, "# a shared change\n"...), 0o644)
			a.NewDay(2026, 4, "", dir)
			os.WriteFile(filepath.Join(repo, "d04", "extra.go"), []byte("package main\n"), 0o644)
			if h := tmpl(); h == "" || h != repofiles.DayHash(repo, 3) {
				t.Fatalf("undone, with changes elsewhere: template %q, code %q", h, repofiles.DayHash(repo, 3))
			}
		})
	}
}
