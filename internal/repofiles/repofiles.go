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
	"slices"
	"sort"
	"strings"
	"sync"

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
		// A symlinked dir is followed (WalkDir would list the link itself
		// as the only file); symlinks below it are files.
		root := dir
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			root = r
		}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(root, p)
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
// days' directories and Markdown at any depth (Doc: the README, whose stats
// table aoc rewrites after benchmarks and submits, and docs such as a
// lib/README.md). Shared code and the module files stay in, because a change
// there changes what the day's solutions do. It is the one definition of
// "this day's code": the hash runs record, the dashboard's "other code" and
// "changed since" marks, and what the watcher looks at (WatchSkip).
func DayScope(c *contract.Contract, day int, files []string) []string {
	dirs := DayDirs(c, day)
	other := otherDays(c, day, dirs)
	var out []string
	for _, f := range files {
		if Doc(f) {
			continue
		}
		if under(f, other) && !under(f, dirs) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// OwnScope keeps the day's own files: those under its directories
// (DayDirs), Markdown excluded. Their hash (OwnHash) tells a change of the
// day's own code from a change of shared code only: DayScope minus the
// shared files.
func OwnScope(c *contract.Contract, day int, files []string) []string {
	dirs := DayDirs(c, day)
	var out []string
	for _, f := range files {
		if !Doc(f) && under(f, dirs) {
			out = append(out, f)
		}
	}
	return out
}

// ContractOwnHash is the hash of the day's own files in the repo as it is
// now (List, then OwnScope, then Hash): what a benchmark records as its
// own_code. "" when the repo's files cannot be listed.
func ContractOwnHash(c *contract.Contract, day int) string {
	files, err := List(c.Dir)
	if err != nil {
		return ""
	}
	return Hash(c.Dir, OwnScope(c, day, files))
}

// ChangedSince lists the files (relative to dir, slash-separated) that
// differ between rev and the working tree: tracked files changed, added or
// deleted since rev, and untracked files git does not ignore. err: git
// cannot tell.
func ChangedSince(dir, rev string) ([]string, error) {
	diff, err := exec.Command("git", "-C", dir, "diff", "--name-only", "-z", "--no-renames", "--relative", rev, "--", ".").Output()
	if err != nil {
		return nil, fmt.Errorf("git diff %s: %w", rev, err)
	}
	others, err := exec.Command("git", "-C", dir, "ls-files", "-z", "--others", "--exclude-standard", "--", ".").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var out []string
	for _, f := range strings.Split(string(diff)+"\x00"+string(others), "\x00") {
		if f != "" {
			out = append(out, f)
		}
	}
	return out, nil
}

// OwnChangedSince reports whether the day's own files (OwnScope: its
// directories, Markdown excluded) in the working tree differ from those at
// rev: a tracked file changed, added or deleted since rev, or an untracked
// file that git does not ignore. err: git cannot tell (no repo, an unknown
// rev).
func OwnChangedSince(c *contract.Contract, day int, rev string) (bool, error) {
	dirs := DayDirs(c, day)
	spec := make([]string, 0, len(dirs)+2)
	spec = append(spec, "--")
	for _, d := range dirs {
		spec = append(spec, ":(literal)"+d)
	}
	diff, err := exec.Command("git", append([]string{"-C", c.Dir, "diff", "--name-only", "-z", "--no-renames", rev}, spec...)...).Output()
	if err != nil {
		return false, fmt.Errorf("git diff %s: %w", rev, err)
	}
	others, err := exec.Command("git", append([]string{"-C", c.Dir, "ls-files", "-z", "--others", "--exclude-standard"}, spec...)...).Output()
	if err != nil {
		return false, fmt.Errorf("git ls-files: %w", err)
	}
	for _, f := range strings.Split(string(diff)+"\x00"+string(others), "\x00") {
		if f != "" && !Doc(f) {
			return true, nil
		}
	}
	return false, nil
}

// Doc reports whether f (slash-separated) is documentation, which no run
// depends on: a Markdown file, at any depth.
func Doc(f string) bool { return strings.EqualFold(path.Ext(f), ".md") }

// DayDirs are the day's own directories, relative and slash-separated: its
// directory, then its solutions' that are not inside it.
func DayDirs(c *contract.Contract, day int) []string {
	out := []string{filepath.ToSlash(filepath.Clean(c.DayDir(day)))}
	if sols, err := c.Solutions(day); err == nil {
		for _, s := range sols {
			d := filepath.ToSlash(filepath.Clean(c.SolutionDir(day, s)))
			if d != "." && !slices.Contains(out, d) && !under(d, out) {
				out = append(out, d)
			}
		}
	}
	return out
}

// otherDays are the other days' directories that are not one of the day's
// own (mine).
func otherDays(c *contract.Contract, day int, mine []string) []string {
	var other []string
	for d := 1; d <= MaxDays; d++ {
		if dd := filepath.ToSlash(c.DayDir(d)); d != day && !slices.Contains(mine, dd) {
			other = append(other, dd)
		}
	}
	return other
}

// WatchSkip says which directories hold nothing of the day's code
// (DayScope), so a watcher need not look inside them: other days'
// directories (unless one of the day's own is inside), and directories git
// ignores (build output). Directories with code are known from List at the
// start; any other one, such as a directory created later, is asked of git
// once. rel is relative and slash-separated.
func WatchSkip(c *contract.Contract, day int) func(rel string) bool {
	mine := DayDirs(c, day)
	other := otherDays(c, day, mine)
	live := map[string]bool{}
	if files, err := List(c.Dir); err == nil {
		for _, f := range files {
			for d := path.Dir(f); d != "." && !live[d]; d = path.Dir(d) {
				live[d] = true
			}
		}
	}
	var mu sync.Mutex
	ignored := map[string]bool{}
	return func(rel string) bool {
		if rel == "" || rel == "." {
			return false
		}
		// The day's own directories, and any directory that holds one.
		holdsMine := slices.Contains(mine, rel) || under(rel, mine)
		for _, m := range mine {
			holdsMine = holdsMine || strings.HasPrefix(m, rel+"/")
		}
		if !holdsMine && (slices.Contains(other, rel) || under(rel, other)) {
			return true
		}
		mu.Lock()
		defer mu.Unlock()
		if live[rel] {
			return false
		}
		ig, ok := ignored[rel]
		if !ok {
			// Exit 0: ignored; 1: not; anything else (no git): not.
			ig = exec.Command("git", "-C", c.Dir, "check-ignore", "-q", "--", rel+"/").Run() == nil
			ignored[rel] = ig
		}
		return ig
	}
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
	sums := make([]Sum, 0, len(all))
	for f := range all {
		if b, ok := overlay[f]; ok {
			sums = append(sums, Sum{Name: f, Sum: sha256.Sum256(b)})
			continue
		}
		sums = append(sums, SumOf(dir, f))
	}
	return HashSums(sums)
}

// SumOf is one file under dir as Hash sees it (f slash-separated, relative
// to dir): its content, a link's target, or "missing".
func SumOf(dir, f string) Sum {
	s := Sum{Name: f}
	p := filepath.Join(dir, filepath.FromSlash(f))
	st, err := os.Lstat(p)
	switch {
	case err != nil:
		s.Sum = sha256.Sum256([]byte("missing"))
	case st.Mode()&fs.ModeSymlink != 0:
		l, _ := os.Readlink(p)
		s.Sum = sha256.Sum256([]byte("link:" + l))
	default:
		s.Sum = fileSum(p)
		s.Mode = st.Mode().Perm() & 0o111
	}
	return s
}

// Sum is one file as Hash sees it: its name (slash-separated, relative to
// the repo), its content's sha256 (a link's "link:<target>" instead) and
// its executable bits (0 for a link).
type Sum struct {
	Name string
	Sum  [32]byte
	Mode fs.FileMode
}

// HashSums is Hash for files already read: a benchmark hashes the copy it
// unpacked from a tar with it, from the tar's own modes, so a umask on the
// copy cannot make the same code hash differently from its runs.
func HashSums(files []Sum) string {
	sorted := append([]Sum(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	h := sha256.New()
	for _, f := range sorted {
		fmt.Fprintf(h, "%s\x00%x\x00%o\n", f.Name, f.Sum, f.Mode&0o111)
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
	dirs := DayDirs(c, day)
	var rest []string
	for _, f := range DayScope(c, day, all) {
		if !under(f, dirs) {
			rest = append(rest, f)
		}
	}
	tmpl := map[string][]byte{}
	for f, b := range files {
		if !Doc(f) {
			tmpl[f] = b
		}
	}
	return HashOverlay(c.Dir, rest, tmpl)
}
