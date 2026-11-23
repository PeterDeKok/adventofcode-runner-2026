// Package solvetime is how long a day's stars took. Two clocks:
//
//   - official: from the day's unlock to each accepted answer, what
//     adventofcode.com's personal stats show;
//   - yours: from the moment you started the day to each accepted answer,
//     which is the honest number for anyone who does not sit up at
//     midnight US Eastern.
//
// The start is recorded, never guessed. The first thing you do about a day
// (open it in the dashboard, aoc new or n, a run, a CLI command about the
// day) writes starts/<year>/dDD.json, once. File times are no evidence: a
// checkout, an editor or the daemon's code before unlock touch them without
// you starting anything, so a day from before the record existed simply has
// no "yours".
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
	Dashboard = "dashboard" // the dashboard showed the unlocked day
	New       = "new"       // aoc new, or n in the dashboard
	Run       = "run"       // a run of the day: aoc run, r, t, watch
	Command   = "command"   // another aoc command about the day (story, samples, submit, ...)
)

// clamps says which triggers count before the day's unlock, as the unlock
// itself. Making the code or running it is preparing to solve, so the
// start is the moment there is something to solve. Looking (the dashboard,
// a command) before unlock is not starting: a locked day is browsed, its
// countdown watched, without the clock running.
func clamps(trigger string) bool { return trigger == New || trigger == Run }

// Schema is the current Record schema.
const Schema = 1

// Record is a day's start, in starts/<year>/dDD.json.
type Record struct {
	Schema  int       `json:"schema" doc:"format version"`
	Year    int       `json:"year" doc:"event year"`
	Day     int       `json:"day" doc:"puzzle day"`
	At      time.Time `json:"at" doc:"the start: when the first action happened, or the day's unlock if that was later"`
	Trigger string    `json:"trigger" doc:"dashboard | new | run | command: what the first action was"`
	Command string    `json:"command,omitempty" doc:"command: which aoc command (e.g. story, samples confirm)"`
	// ActionAt keeps the truth when At was clamped, so the record never
	// claims something happened at a moment it did not.
	ActionAt *time.Time `json:"action_at,omitempty" doc:"when the action happened, if that was before unlock (new or run; at is then the unlock)"`
}

func init() {
	formats.Register(formats.Format{
		Name: "day-start", Path: "starts/<year>/d<DD>.json", Encoding: "JSON", Schema: Schema,
		Doc: "When you started a day, for the \"yours\" solve time (from here to each accepted star; the official time runs from " +
			"the unlock). Written once, by the first action about the day at or after its unlock: the dashboard showing it, " +
			"aoc new / n, a run of the day, or another aoc command naming it. Making or running the code before unlock " +
			"counts as starting at the unlock; looking before unlock does not count. The daemon's code before unlock is " +
			"not you starting. No file for a day that already had an accepted answer when this was first recorded: its " +
			"start is unknown, and never guessed from file times.",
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

// Start records that the day started now, by trigger (command: which aoc
// command, for Command), unless it has a start already: the first one wins,
// across every process (the CLI and the daemon both call it), under a lock.
// It returns the day's start and whether this call wrote it; false and no
// record when it does not count (looking before unlock) or the day has an
// accepted answer already (its start is unknown).
func Start(dataDir string, year, day int, trigger, command string, now time.Time) (Record, bool, error) {
	if r, ok, err := Read(dataDir, year, day); ok || err != nil {
		return r, false, err
	}
	at := now.UTC()
	var actionAt *time.Time
	if unlock := calendar.Unlock(year, day); at.Before(unlock) {
		if !clamps(trigger) {
			return Record{}, false, nil
		}
		action := at
		actionAt, at = &action, unlock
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
	subs, _, err := submissions.Log{Root: dataDir}.Read(year)
	if err != nil {
		return Record{}, false, err
	}
	for part := 1; part <= 2; part++ {
		if _, ok := submissions.AcceptedAt(subs, day, part); ok {
			return Record{}, false, nil
		}
	}
	r := Record{Schema: Schema, Year: year, Day: day, At: at, Trigger: trigger, ActionAt: actionAt}
	if trigger == Command {
		r.Command = command
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return Record{}, false, err
	}
	if err := store.WriteFileAtomic(p, append(b, '\n')); err != nil {
		return Record{}, false, err
	}
	return r, true, nil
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
