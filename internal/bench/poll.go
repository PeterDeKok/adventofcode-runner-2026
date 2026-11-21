package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

// SeenSchema is the current bench/seen.json schema.
const SeenSchema = 1

// Seen is <data>/bench/seen.json: the commit last seen on each member's repo
// (commit polling), and when the last scheduled full job was queued.
type Seen struct {
	Schema    int               `json:"schema" doc:"format version"`
	Heads     map[string]string `json:"heads" doc:"member handle -> commit of the repo's default branch when last polled"`
	LastTimer time.Time         `json:"last_timer,omitzero" doc:"when the last scheduled full job was queued"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "bench-seen",
		Path:     "bench/seen.json",
		Encoding: "JSON",
		Schema:   SeenSchema,
		Doc:      "Commit polling state: the head last seen per member repo, and when the daily full job was last queued.",
		Example:  Seen{},
	})
}

func seenPath(dataDir string) string { return filepath.Join(dataDir, "bench", "seen.json") }

// LoadSeen reads the polling state (empty when there is none).
func LoadSeen(dataDir string) Seen {
	s := Seen{Schema: SeenSchema, Heads: map[string]string{}}
	if b, err := os.ReadFile(seenPath(dataDir)); err == nil {
		var x Seen
		if json.Unmarshal(b, &x) == nil && x.Schema >= 1 && x.Schema <= SeenSchema {
			s = x
			if s.Heads == nil {
				s.Heads = map[string]string{}
			}
		}
	}
	return s
}

// Save writes the polling state.
func (s Seen) Save(dataDir string) error {
	s.Schema = SeenSchema
	b, _ := json.MarshalIndent(s, "", "  ")
	return store.WriteFileAtomic(seenPath(dataDir), append(b, '\n'))
}

// PollCommits asks each member repo for its head (git ls-remote, no
// checkout) and returns the members whose head changed since the last poll,
// updating seen. Repos that cannot be reached are reported, not fatal.
func PollCommits(ctx context.Context, members []team.Member, seen *Seen, env []string) (changed []string, problems []string) {
	for _, m := range members {
		if m.Repo == "" {
			continue
		}
		r := &team.Repo{URL: m.Repo, Env: env, Untrusted: true, Timeout: time.Minute}
		out, err := r.Git(ctx, "", "ls-remote", "--", m.Repo, "HEAD")
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: cannot reach the repo", m.Handle))
			continue
		}
		head, _, _ := strings.Cut(strings.TrimSpace(out), "\t")
		if len(head) < 40 {
			problems = append(problems, fmt.Sprintf("%s: the repo has no HEAD", m.Handle))
			continue
		}
		if seen.Heads[m.Handle] != head {
			changed = append(changed, m.Handle)
			seen.Heads[m.Handle] = head
		}
	}
	return changed, problems
}
