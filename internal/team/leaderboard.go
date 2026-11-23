package team

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// SnapshotSchema is the current leaderboard snapshot schema.
const SnapshotSchema = 1

// Snapshot is leaderboard/<year>.json in the stats repo: the private
// leaderboard as the poller last saw it, normalised from AoC's JSON.
type Snapshot struct {
	Schema      int           `json:"schema" doc:"format version"`
	Year        int           `json:"year" doc:"event year"`
	Leaderboard string        `json:"leaderboard" doc:"private leaderboard id"`
	FetchedAt   time.Time     `json:"fetched_at" doc:"when adventofcode.com returned this data"`
	Members     []BoardMember `json:"members" doc:"everyone on the leaderboard, by AoC id"`
}

// BoardMember is one leaderboard member.
type BoardMember struct {
	AocID      int                         `json:"aoc_id" doc:"adventofcode.com user id"`
	Name       string                      `json:"name,omitempty" doc:"name on adventofcode.com (absent for anonymous users)"`
	Stars      int                         `json:"stars" doc:"stars this year"`
	LocalScore int                         `json:"local_score" doc:"AoC's local score"`
	Days       map[string]map[string]int64 `json:"days,omitempty" doc:"day -> part -> unix time the star was earned"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "leaderboard-snapshot",
		Path:     "<stats repo>/leaderboard/<year>.json",
		Encoding: "JSON",
		Schema:   SnapshotSchema,
		Doc:      "The private leaderboard, normalised from adventofcode.com's JSON by the leaderboard poller (a maintainer's daemon with [team] poll, or aoc team poll). Rewritten (in git history) only when it changes.",
		Example:  Snapshot{Members: []BoardMember{{}}},
	})
}

// aocBoard is adventofcode.com's private leaderboard JSON (the parts used).
type aocBoard struct {
	Event   string `json:"event"`
	Members map[string]struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		Stars      int    `json:"stars"`
		LocalScore int    `json:"local_score"`
		Days       map[string]map[string]struct {
			GetStarTS int64 `json:"get_star_ts"`
		} `json:"completion_day_level"`
	} `json:"members"`
}

// Normalise converts AoC's leaderboard JSON into a snapshot.
func Normalise(raw []byte, year int, id string, fetched time.Time) (Snapshot, error) {
	var b aocBoard
	if err := json.Unmarshal(raw, &b); err != nil {
		return Snapshot{}, fmt.Errorf("leaderboard JSON: %w", err)
	}
	if b.Event != "" && b.Event != strconv.Itoa(year) {
		return Snapshot{}, fmt.Errorf("leaderboard JSON is for %s, not %d", b.Event, year)
	}
	s := Snapshot{Schema: SnapshotSchema, Year: year, Leaderboard: id, FetchedAt: fetched.UTC(), Members: []BoardMember{}}
	for _, m := range b.Members {
		bm := BoardMember{AocID: m.ID, Name: m.Name, Stars: m.Stars, LocalScore: m.LocalScore}
		for d, parts := range m.Days {
			if _, err := strconv.Atoi(d); err != nil {
				continue
			}
			for p, st := range parts {
				if p != "1" && p != "2" {
					continue
				}
				if bm.Days == nil {
					bm.Days = map[string]map[string]int64{}
				}
				if bm.Days[d] == nil {
					bm.Days[d] = map[string]int64{}
				}
				bm.Days[d][p] = st.GetStarTS
			}
		}
		s.Members = append(s.Members, bm)
	}
	sort.Slice(s.Members, func(i, j int) bool { return s.Members[i].AocID < s.Members[j].AocID })
	return s, nil
}

// SameData reports whether two snapshots differ only in fetch time.
func (s Snapshot) SameData(o Snapshot) bool {
	s.FetchedAt, o.FetchedAt = time.Time{}, time.Time{}
	a, _ := json.Marshal(s)
	b, _ := json.Marshal(o)
	return bytes.Equal(a, b)
}

// Encode renders the snapshot as committed: indented, one trailing newline.
func (s Snapshot) Encode() []byte {
	b, _ := json.MarshalIndent(s, "", "  ")
	return append(b, '\n')
}

// SnapshotPath is a year's snapshot inside the stats repo.
func SnapshotPath(dir string, year int) string {
	return filepath.Join(dir, "leaderboard", strconv.Itoa(year)+".json")
}

// ReadSnapshot reads a year's snapshot; ok is false when there is none.
func ReadSnapshot(dir string, year int) (Snapshot, bool, error) {
	p := SnapshotPath(dir, year)
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return s, false, fmt.Errorf("leaderboard/%d.json: %w", year, err)
	}
	if err := store.CheckSchema(fmt.Sprintf("leaderboard/%d.json", year), s.Schema, SnapshotSchema); err != nil {
		return s, false, err
	}
	return s, true, nil
}

// Ranks is a member's place per star on the private leaderboard: for each
// day ([0]) and part ([1]) they have, 1 plus the number of members who got
// that star strictly earlier (equal times share a place). False when the
// member is not on it. Members only: anything else would mean fetching
// more than the snapshot holds.
func (s Snapshot) Ranks(aocID int) (map[[2]int]int, bool) {
	var me *BoardMember
	for i := range s.Members {
		if s.Members[i].AocID == aocID {
			me = &s.Members[i]
		}
	}
	if me == nil {
		return nil, false
	}
	out := map[[2]int]int{}
	for ds, parts := range me.Days {
		d, err := strconv.Atoi(ds)
		if err != nil {
			continue
		}
		for ps, ts := range parts {
			p, err := strconv.Atoi(ps)
			if err != nil {
				continue
			}
			rank := 1
			for _, o := range s.Members {
				if ots, ok := o.Days[ds][ps]; ok && ots < ts {
					rank++
				}
			}
			out[[2]int{d, p}] = rank
		}
	}
	return out, true
}
