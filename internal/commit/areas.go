package commit

import (
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
)

// Classify says where each changed path belongs: under a [shared] path, or
// under one day's directories (its own and its solutions', as
// repofiles.DayDirs has them: the same "day's code" the hash and the
// watcher use). Anything else is the repo's own (go.mod, the README) and
// goes into no commit. A [shared] path wins over a day directory.
func Classify(c *contract.Contract, changes []Change) map[string]Area {
	shared := c.SharedPaths()
	var dirs [repofiles.MaxDays + 1][]string
	for d := 1; d <= repofiles.MaxDays; d++ {
		dirs[d] = repofiles.DayDirs(c, d)
	}
	out := map[string]Area{}
	for _, ch := range changes {
		if ch.Outside {
			continue
		}
		a := Area{Shared: within(ch.Path, shared)}
		if !a.Shared {
			// The deepest match: a solution directory of day 3 may sit
			// anywhere, even inside another day's.
			best := -1
			for d := 1; d <= repofiles.MaxDays; d++ {
				for _, dir := range dirs[d] {
					if dir != "" && dir != "." && strings.HasPrefix(ch.Path, dir+"/") && len(dir) > best {
						a.Day, best = d, len(dir)
					}
				}
			}
		}
		out[ch.Path] = a
	}
	return out
}

// within reports whether p is one of paths or under one of them (a
// [shared] path of "." would make everything shared, and means nothing).
func within(p string, paths []string) bool {
	for _, s := range paths {
		if s != "." && s != "" && (p == s || strings.HasPrefix(p, s+"/")) {
			return true
		}
	}
	return false
}
