// Package solvetime is how long a day's stars took. Two clocks:
//
//   - official: from the day's unlock to each accepted answer, what
//     adventofcode.com's personal stats show;
//   - yours: from the moment you started the day to each accepted answer,
//     which is the honest number for anyone who does not sit up at
//     midnight US Eastern.
//
// The start is recorded, never guessed, and only from signs that a person
// is working on the unlocked day: a run, a command naming the day, a
// submit, a sample added or confirmed, a key press, click or scroll on the
// day in the dashboard, or the day's code changed from the untouched
// template (noticed by the daemon, see Edits). The first of these writes
// starts/<year>/dDD.json, once. Nothing before the unlock counts: there is
// nothing to solve yet. File times are no evidence: a checkout, an editor
// or the daemon's code before unlock touch them without you starting
// anything, so a day from before the record existed simply has no "yours".
package solvetime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// Triggers: what started a day.
const (
	Dashboard = "dashboard" // a key press, click or scroll on the unlocked day in the dashboard
	New       = "new"       // aoc new, or n in the dashboard
	Run       = "run"       // a run of the day: aoc run, r, t, watch
	Submit    = "submit"    // aoc submit, or the dashboard's submit box (which runs it)
	Sample    = "sample"    // a sample added or confirmed (aoc samples add|confirm, the dashboard)
	Edit      = "edit"      // the day's code changed from the untouched template (the daemon noticed)
	Command   = "command"   // another aoc command about the day (story, samples, input, ...)
)

// Schema is the current Record schema.
const Schema = 1

// Record is a day's start, in starts/<year>/dDD.json.
type Record struct {
	Schema  int       `json:"schema" doc:"format version"`
	Year    int       `json:"year" doc:"event year"`
	Day     int       `json:"day" doc:"puzzle day"`
	At      time.Time `json:"at" doc:"the start: when the first action happened (or was noticed, for edit), never before the unlock"`
	Trigger string    `json:"trigger" doc:"dashboard | new | run | submit | sample | edit | command: what the first action was"`
	Command string    `json:"command,omitempty" doc:"the aoc command that started it, when one did (e.g. story, samples confirm)"`
}

func init() {
	formats.Register(formats.Format{
		Name: "day-start", Path: "starts/<year>/d<DD>.json", Encoding: "JSON", Schema: Schema,
		Doc: "When you started a day, for the \"yours\" solve time (from here to each accepted star; the official time runs from " +
			"the unlock). Written once, by the first sign of you working on the day at or after its unlock: a run of the day, " +
			"aoc new / n, a submit, a sample added or confirmed, another aoc command naming it, a key press, click or scroll " +
			"on the day in the dashboard, or the daemon noticing the day's code changed from the untouched template (at the " +
			"moment it noticed, never from file times). Anything before the unlock is ignored. No file for a day that " +
			"already had an accepted answer when this was first recorded: its start is unknown, and never guessed.",
		Example: Record{},
	})
}

// Path is a day's start file.
func Path(dataDir string, year, day int) string {
	return filepath.Join(dataDir, "starts", fmt.Sprint(year), fmt.Sprintf("d%02d.json", day))
}

// Read reads a day's start (false: none).
func Read(dataDir string, year, day int) (Record, bool, error) {
	p := Path(dataDir, year, day)
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return Record{}, false, fmt.Errorf("%s: %w", p, err)
	}
	if err := store.CheckSchema(p, r.Schema, Schema); err != nil {
		return Record{}, false, err
	}
	return r, true, nil
}

// Start records that the day started now, by trigger (command: the aoc
// command, when one did it), unless it has a start already: the first one
// wins, across every process (the CLI and the daemon both call it), under a
// lock. It returns the day's start and whether this call wrote it; false
// and no record when it does not count (before the day's unlock: there is
// nothing to work on, and preparing early is not solving) or the day has
// an accepted answer already (its start is unknown).
func Start(dataDir string, year, day int, trigger, command string, now time.Time) (Record, bool, error) {
	if r, ok, err := Read(dataDir, year, day); ok || err != nil {
		return r, false, err
	}
	at := now.UTC()
	if at.Before(calendar.Unlock(year, day)) {
		return Record{}, false, nil
	}
	p := Path(dataDir, year, day)
	lock, err := store.LockFile(p)
	if err != nil {
		return Record{}, false, err
	}
	defer lock.Unlock()
	if r, ok, err := Read(dataDir, year, day); ok || err != nil {
		return r, false, err
	}
	// A day solved before starts were recorded (this tool's older
	// versions): starting it now would make "yours" negative or nonsense.
	if solved, err := solved(dataDir, year, day); solved || err != nil {
		return Record{}, false, err
	}
	r := Record{Schema: Schema, Year: year, Day: day, At: at, Trigger: trigger, Command: command}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return Record{}, false, err
	}
	if err := store.WriteFileAtomic(p, append(b, '\n')); err != nil {
		return Record{}, false, err
	}
	return r, true, nil
}

// solved reports whether the day has an accepted answer in the
// submissions log.
func solved(dataDir string, year, day int) (bool, error) {
	subs, _, err := submissions.Log{Root: dataDir}.Read(year)
	if err != nil {
		return false, err
	}
	for part := 1; part <= 2; part++ {
		if _, ok := submissions.AcceptedAt(subs, day, part); ok {
			return true, nil
		}
	}
	return false, nil
}

// Waiting reports whether Start would still record a start for the day
// now: it is unlocked, has none, and no accepted answer. Watching for a
// day's first edit is worth something only while it is waiting.
func Waiting(dataDir string, year, day int, now time.Time) bool {
	if !calendar.Unlocked(year, day, now) {
		return false
	}
	if _, ok, err := Read(dataDir, year, day); ok || err != nil {
		return false
	}
	s, err := solved(dataDir, year, day)
	return err == nil && !s
}

// Star is one accepted part and how long it took.
type Star struct {
	Part int
	// At is when the accepted answer's response arrived (the submissions
	// log), this tool's nearest record of adventofcode.com's star time.
	At       time.Time
	Official time.Duration
	// Yours is nil without a start, or with one after the star (a start
	// recorded by hand, or a clock that jumped): no number beats a wrong one.
	Yours *time.Duration
}

// Stars returns a day's accepted parts with their times, part 1 first.
// subs is the year's submissions log; start the day's start, if it has one.
func Stars(subs []submissions.Record, year, day int, start *Record) []Star {
	unlock := calendar.Unlock(year, day)
	var out []Star
	for p := 1; p <= 2; p++ {
		at, ok := submissions.AcceptedAt(subs, day, p)
		if !ok {
			continue
		}
		s := Star{Part: p, At: at, Official: max(at.Sub(unlock), 0)}
		if start != nil && !start.At.After(at) {
			y := at.Sub(start.At)
			s.Yours = &y
		}
		out = append(out, s)
	}
	return out
}

// None is shown where a time is unknown.
const None = "—"

// Format is a solve time as adventofcode.com's personal stats show it:
// h:mm:ss, and ">24h" from a full day on (the seconds stop meaning much,
// and one format serves every year). Seconds are truncated, never rounded
// up: 0:59:59.9 has not reached the hour.
func Format(d time.Duration) string {
	if d >= 24*time.Hour {
		return ">24h"
	}
	if d < 0 {
		return None
	}
	s := int64(d / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// FormatPtr is Format, or None for nil.
func FormatPtr(d *time.Duration) string {
	if d == nil {
		return None
	}
	return Format(*d)
}
