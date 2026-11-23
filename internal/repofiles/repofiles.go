// Package repofiles says which files of a solution repo count as its code:
// the files a VM gets (git's tracked and untracked-but-not-ignored files,
// else every file outside .git), and a cheap, deterministic hash of the part
// of them one day's runs depend on. Runs record that hash, so "the answer of
// the current code" can be told from "an answer of code that changed since".
package repofiles

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
)

// List returns the repo's files, relative and slash-separated, sorted: what
// git would commit (tracked, plus untracked files .gitignore does not
// exclude), or, outside a git repo, every file except .git. Directories are
// never listed; files that vanish while listing are left out.
func List(dir string) ([]string, error) {
	var files []string
	if out, err := exec.Command("git", "-C", dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output(); err == nil {
		for _, f := range strings.Split(string(out), "\x00") {
			if f == "" {
				continue
			}
			if st, err := os.Lstat(filepath.Join(dir, f)); err == nil && !st.IsDir() {
				files = append(files, filepath.ToSlash(f))
			}
		}
	} else {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

// MaxDays bounds the day directories DayScope leaves out (no event has more).
const MaxDays = 25

// DayScope keeps the files one day's runs depend on: everything except other
// days' directories and the repo's top-level Markdown (the README, whose
// stats table aoc rewrites after benchmarks and submits). Shared code and the
// module files stay in, because a change there changes what the day's
// solutions do.
func DayScope(c *contract.Contract, day int, files []string) []string {
	mine := map[string]bool{}
	dirs := []string{filepath.ToSlash(c.DayDir(day))}
	if sols, err := c.Solutions(day); err == nil {
		for _, s := range sols {
			dirs = append(dirs, filepath.ToSlash(c.SolutionDir(day, s)))
		}
	}
	for _, d := range dirs {
		mine[d] = true
	}
	var other []string
	for d := 1; d <= MaxDays; d++ {
		if dd := filepath.ToSlash(c.DayDir(d)); d != day && !mine[dd] {
			other = append(other, dd)
		}
	}
	var out []string
	for _, f := range files {
		if !strings.Contains(f, "/") && strings.EqualFold(path.Ext(f), ".md") {
			continue
		}
		if under(f, other) && !under(f, dirs) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func under(f string, dirs []string) bool {
	for _, d := range dirs {
		if d != "" && d != "." && strings.HasPrefix(f, d+"/") {
			return true
		}
	}
	return false
}

// Hash is a short, deterministic hash of files under dir: each file's name,
// content and executable bit (a link's target instead of content). The same
// tree gives the same hash on every machine; files that cannot be read are
// hashed as missing rather than failing the run that asked.
func Hash(dir string, files []string) string { return HashOverlay(dir, files, nil) }

// HashOverlay is Hash with some files' content given instead of read:
// overlay names files (slash-separated, relative to dir) that need not
// exist, hashed as regular, non-executable files with that content, the
// way the templates write them. A file in both is hashed from the overlay.
// The watcher hashes "the day as aoc new would leave it" with it, through
// the same code as the runs' hash, so the two cannot drift apart.
func HashOverlay(dir string, files []string, overlay map[string][]byte) string {
	all := map[string]bool{}
	for _, f := range files {
		all[f] = true
	}
	for f := range overlay {
		all[f] = true
	}
	sorted := make([]string, 0, len(all))
	for f := range all {
		sorted = append(sorted, f)
	}
	sort.Strings(sorted)
	h := sha256.New()
	for _, f := range sorted {
		var sum [32]byte
		var mode fs.FileMode
		if b, ok := overlay[f]; ok {
			sum = sha256.Sum256(b)
			fmt.Fprintf(h, "%s\x00%x\x00%o\n", f, sum, mode)
			continue
		}
		p := filepath.Join(dir, filepath.FromSlash(f))
		st, err := os.Lstat(p)
		switch {
		case err != nil:
			sum = sha256.Sum256([]byte("missing"))
		case st.Mode()&fs.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			sum = sha256.Sum256([]byte("link:" + l))
		default:
			sum = fileSum(p)
			mode = st.Mode().Perm() & 0o111
		}
		fmt.Fprintf(h, "%s\x00%x\x00%o\n", f, sum, mode)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func fileSum(p string) [32]byte {
	var sum [32]byte
	f, err := os.Open(p)
	if err != nil {
		return sha256.Sum256([]byte("unreadable"))
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	copy(sum[:], h.Sum(nil))
	return sum
}

// FileSum is one file's content hash ("" when it cannot be read): the watcher
// uses it to tell a save that changed something from one that did not.
func FileSum(p string) string {
	st, err := os.Lstat(p)
	if err != nil || st.IsDir() {
		return ""
	}
	if st.Mode()&fs.ModeSymlink != 0 {
		l, _ := os.Readlink(p)
		return "link:" + l
	}
	s := fileSum(p)
	return hex.EncodeToString(s[:])
}

// DayHash is the hash of the code one day's runs see in the repo at dir
// (List, then DayScope, then Hash): "" when there is no contract.
func DayHash(dir string, day int) string {
	c, err := contract.Find(dir)
	if err != nil {
		return ""
	}
	return ContractDayHash(c, day)
}

// ContractDayHash is DayHash for a contract already found.
func ContractDayHash(c *contract.Contract, day int) string {
	files, err := List(c.Dir)
	if err != nil {
		return ""
	}
	return Hash(c.Dir, DayScope(c, day, files))
}

// TemplateDayHash is ContractDayHash for the repo as it is now, except that
// the day's directories (the day's and its solutions') hold exactly files:
// what `aoc new DAY` writes, relative to the repo. Before a day's first run
// the watcher compares the code with it, so the untouched template is not
// run.
func TemplateDayHash(c *contract.Contract, day int, files map[string][]byte) string {
	all, err := List(c.Dir)
	if err != nil {
		return ""
	}
	dirs := []string{filepath.ToSlash(c.DayDir(day))}
	if sols, err := c.Solutions(day); err == nil {
		for _, s := range sols {
			dirs = append(dirs, filepath.ToSlash(c.SolutionDir(day, s)))
		}
	}
	var rest []string
	for _, f := range DayScope(c, day, all) {
		if !under(f, dirs) {
			rest = append(rest, f)
		}
	}
	return HashOverlay(c.Dir, rest, files)
}
