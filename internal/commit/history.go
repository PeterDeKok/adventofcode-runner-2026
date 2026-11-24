package commit

import (
	"regexp"
	"strings"
	"time"
)

// Logged is one commit of the repo's history as aoc reads it back: git is
// the source of truth for what was committed (a part's solution commit, its
// last Runtime), so nothing about commits is kept anywhere else.
type Logged struct {
	Hash     string
	Subject  string
	Trailers []Trailer
}

// Trailer returns the value of the commit's last trailer named key.
func (l Logged) Trailer(key string) (string, bool) {
	v, ok := "", false
	for _, t := range l.Trailers {
		if strings.EqualFold(t.Key, key) {
			v, ok = t.Value, true
		}
	}
	return v, ok
}

// Format is what `git log -z --format=…` is asked for: the short hash, the
// subject and the trailers, unfolded, separated by unit separators.
const logFormat = "%h%x1f%s%x1f%(trailers:only,unfold)"

// ParseLog reads `git log -z --format=logFormat` output, newest first.
func ParseLog(out string) []Logged {
	var hist []Logged
	for _, rec := range strings.Split(out, "\x00") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x1f", 3)
		if len(f) < 2 {
			continue
		}
		l := Logged{Hash: f[0], Subject: f[1]}
		if len(f) == 3 {
			for _, line := range strings.Split(f[2], "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok && k != "" && !strings.ContainsAny(k, " \t") {
					l.Trailers = append(l.Trailers, Trailer{k, strings.TrimSpace(v)})
				}
			}
		}
		hist = append(hist, l)
	}
	return hist
}

var subjectRe = regexp.MustCompile(`^([a-z]+)\(([^)]*)\):`)

// typeScope is a subject's type and scope ("", "" when it has neither).
func typeScope(subject string) (string, string) {
	if m := subjectRe.FindStringSubmatch(subject); m != nil {
		return m[1], m[2]
	}
	return "", ""
}

// Committed is the part's solution commit, newest first: "never committed"
// means git history has no `solution(dDD:pN)` commit.
func Committed(hist []Logged, day, part int) (Logged, bool) {
	scope := PartScope(day, part)
	for _, l := range hist {
		if t, s := typeScope(l.Subject); t == TypeSolution && s == scope {
			return l, true
		}
	}
	return Logged{}, false
}

// LastRuntime is the Runtime trailer of the part's newest commit that has
// one, for the same solution ("" or main: no Solution trailer): perf's
// Runtime-Before, and what "faster" is measured against.
func LastRuntime(hist []Logged, day, part int, solution string) (time.Duration, Logged, bool) {
	if solution == "main" {
		solution = ""
	}
	scope := PartScope(day, part)
	for _, l := range hist {
		if _, s := typeScope(l.Subject); s != scope {
			continue
		}
		v, ok := l.Trailer(KeyRuntime)
		if !ok {
			continue
		}
		if sol, _ := l.Trailer(KeySolution); sol != solution && !(sol == "main" && solution == "") {
			continue
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			continue
		}
		return d, l, true
	}
	return 0, Logged{}, false
}
