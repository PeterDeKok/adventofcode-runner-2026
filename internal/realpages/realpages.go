// Package realpages feeds opt-in regression tests with real adventofcode.com
// pages from the owner's own response cache. Nothing here contacts anything:
// it only reads files.
//
// Real pages are never committed (they are puzzle text). Copy your cache in:
//
//	cp -r ~/.local/share/aoc/http testdata/real/
//
// or point AOC_REAL_PAGES at a data dir's http/ directory. Without either,
// the tests that use this package skip.
package realpages

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Page is one cached response body.
type Page struct {
	Path string // for messages
	Kind string // puzzle | answer
	Body []byte
}

// Dir is where the pages are: $AOC_REAL_PAGES, else <repo>/testdata/real.
func Dir() string {
	if d := os.Getenv("AOC_REAL_PAGES"); d != "" {
		return d
	}
	wd, _ := os.Getwd()
	for d := wd; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return filepath.Join(d, "testdata", "real")
		}
		if filepath.Dir(d) == d {
			return filepath.Join(wd, "testdata", "real")
		}
	}
}

// Load returns every cached response of kind, found by the gateway's file
// naming (<timestamp>-<kind>.html). It skips the test when there are none.
func Load(t *testing.T, kind string) []Page {
	t.Helper()
	root := Dir()
	var out []Page
	suffix := "-" + kind + ".html"
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), suffix) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, Page{Path: rel, Kind: kind, Body: b})
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Skipf("no real %s pages in %s (opt-in; see internal/realpages)", kind, root)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
