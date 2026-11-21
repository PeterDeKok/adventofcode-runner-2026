// Package submissions is the append-only log of answers submitted to AoC:
// submissions/<year>.jsonl. Submitting itself (confirmation, cooldowns,
// known-wrong refusal) lives with the submit command.
package submissions

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// Schema is the current record schema.
const Schema = 1

// Outcomes.
const (
	Accepted   = "accepted"    // AoC accepted the answer
	Wrong      = "wrong"       // AoC rejected the answer
	TooSoon    = "too_soon"    // still in the wrong-answer cooldown; the answer was not judged
	WrongLevel = "wrong_level" // the part was already solved or is not available
	Unknown    = "unknown"     // the response could not be understood
)

// Record is one submission.
type Record struct {
	Schema   int       `json:"schema" doc:"format version"`
	Year     int       `json:"year" doc:"event year"`
	Day      int       `json:"day" doc:"puzzle day"`
	Part     int       `json:"part" doc:"1 or 2"`
	Answer   string    `json:"answer" doc:"the submitted answer"`
	Outcome  string    `json:"outcome" doc:"accepted | wrong | too_soon | wrong_level | unknown"`
	Hint     string    `json:"hint,omitempty" doc:"too_high | too_low | someone_else (the right answer for another input), when AoC says so"`
	WaitSecs int       `json:"wait_secs,omitempty" doc:"cooldown AoC announced, in seconds"`
	At       time.Time `json:"at" doc:"when the response arrived"`
	Response string    `json:"response,omitempty" doc:"raw response body, relative to the data dir"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "submissions",
		Path:     "submissions/<year>.jsonl",
		Encoding: "JSON Lines",
		Schema:   Schema,
		Doc: `One line per answer submitted to adventofcode.com. The outcome is parsed from the raw
response stored under http/; a better parser can re-derive it from there. Contains answers:
keep it local.`,
		Example: Record{},
	})
}

// Log is rooted at the data dir.
type Log struct{ Root string }

func (l Log) path(year int) string {
	return filepath.Join(l.Root, "submissions", fmt.Sprintf("%d.jsonl", year))
}

// Append adds a record.
func (l Log) Append(r Record) error {
	r.Schema = Schema
	return store.AppendJSON(l.path(r.Year), r)
}

// Read returns every record of a year, oldest first.
func (l Log) Read(year int) ([]Record, []store.Issue, error) {
	return store.ReadJSONL[Record](l.path(year), Schema)
}

// AcceptedAt returns when a part was first accepted.
func AcceptedAt(recs []Record, day, part int) (time.Time, bool) {
	for _, r := range recs {
		if r.Day == day && r.Part == part && r.Outcome == Accepted {
			return r.At, true
		}
	}
	return time.Time{}, false
}
