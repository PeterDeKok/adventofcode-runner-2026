package puzzle

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/realpages"
)

// snapshotFile lists, per cached real page, a hash of every sample Samples()
// suggested for it when the snapshot was taken: "<page path> <sha256>". It
// is derived from real pages, so it lives in the repo's git-ignored
// testdata/real/ and is never committed, not even as hashes (short samples
// can be brute-forced from one). It is never written next to AOC_REAL_PAGES.
func snapshotFile() string {
	wd, _ := os.Getwd()
	for d := wd; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return filepath.Join(d, "testdata", "real", "samples.snapshot")
		}
		if filepath.Dir(d) == d {
			return filepath.Join(wd, "testdata", "real", "samples.snapshot")
		}
	}
}

// sampleHash identifies a suggestion by everything that matters about it:
// year, day, part, input and answer.
func sampleHash(page string, s Sample) string {
	year, day := pageDay(page)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s", year, day, s.Part, s.Input, s.Answer)))
	return hex.EncodeToString(sum[:])
}

// pageDay is a cached page's year and day directory ("2015", "d01").
func pageDay(page string) (string, string) {
	parts := strings.Split(filepath.ToSlash(page), "/")
	if len(parts) < 3 {
		return "", ""
	}
	return parts[len(parts)-3], parts[len(parts)-2]
}

// Every sample suggested when the snapshot was taken is still suggested, with
// the same part, input and answer (opt-in: real pages, see internal/realpages,
// and a snapshot; skips without either). Suggestions may be added, never
// changed or lost. A page that is no longer cached is skipped.
//
// Take the snapshot before changing the parser, and again only to record
// additions:
//
//	AOC_REAL_PAGES=~/.local/share/aoc/http AOC_UPDATE_SNAPSHOT=1 go test -run Snapshot ./internal/puzzle
func TestRealSamplesSnapshot(t *testing.T) {
	snap := snapshotFile()
	update := os.Getenv("AOC_UPDATE_SNAPSHOT") != ""
	if _, err := os.Stat(snap); err != nil && !update {
		t.Skipf("no sample snapshot at %s (opt-in; AOC_UPDATE_SNAPSHOT=1 takes one)", snap)
	}
	pages := realpages.Load(t, "puzzle")
	now := map[string]map[string]bool{}
	var lines []string
	for _, pg := range pages {
		path := filepath.ToSlash(pg.Path)
		now[path] = map[string]bool{}
		for _, s := range Parse(pg.Body).Samples() {
			h := sampleHash(path, s)
			now[path][h] = true
			lines = append(lines, path+" "+h)
		}
	}
	if update {
		sort.Strings(lines)
		if err := os.MkdirAll(filepath.Dir(snap), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(snap, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d sample hashes for %d pages to %s", len(lines), len(pages), snap)
		return
	}
	f, err := os.Open(snap)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	kept, skipped, total := 0, 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		path, h, ok := strings.Cut(sc.Text(), " ")
		if !ok {
			continue
		}
		total++
		got, cached := now[path]
		switch {
		case !cached:
			skipped++
		case got[h]:
			kept++
		default:
			t.Errorf("%s: a sample suggested when the snapshot was taken is no longer suggested as it was (%s)", path, h[:12])
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d of %d snapshot samples still suggested (%d on pages no longer cached); %d suggestions now, %d beyond the snapshot",
		kept, total, skipped, len(lines), len(lines)-kept)
}
