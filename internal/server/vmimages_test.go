package server

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestShouldBuildImages(t *testing.T) {
	far, near := 3*time.Hour, 10*time.Minute
	for name, c := range map[string]struct {
		force, busy, known, failed bool
		until, since               time.Duration
		want                       bool
	}{
		"idle":                     {until: far, known: true, want: true},
		"busy, unlock far":         {busy: true, until: far, known: true},
		"busy, no unlock":          {busy: true},
		"busy, unlock near":        {busy: true, until: near, known: true, want: true},
		"prewarm forces":           {force: true, busy: true, failed: true, want: true},
		"just failed":              {failed: true, since: time.Minute},
		"failed a while ago":       {failed: true, since: time.Hour, want: true},
		"just failed, unlock near": {failed: true, since: time.Minute, busy: true, until: near, known: true},
	} {
		if got := shouldBuildImages(c.force, c.busy, c.until, c.known, c.since, c.failed); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestLineLog(t *testing.T) {
	var buf bytes.Buffer
	l := &lineLog{log: slog.New(slog.NewTextHandler(&buf, nil)), msg: "VM images"}
	l.Write([]byte("downloading x\n  x: 25"))
	l.Write([]byte("%\n\n"))
	out := buf.String()
	if strings.Count(out, "VM images") != 2 || !strings.Contains(out, `line="  x: 25%"`) && !strings.Contains(out, `line="x: 25%"`) {
		t.Fatalf("%s", out)
	}
}

func TestImagesNote(t *testing.T) {
	s := &Server{}
	if s.imagesNote() != "" {
		t.Fatal("note without state")
	}
	s.vmImg.set(func(st *vmImageState) { st.stale = "go (its recipe changed)" })
	if !strings.Contains(s.imagesNote(), "to build when nothing runs: go") {
		t.Fatal(s.imagesNote())
	}
	s.vmImg.set(func(st *vmImageState) { st.building = true })
	if !strings.HasPrefix(s.imagesNote(), "VM images being built") {
		t.Fatal(s.imagesNote())
	}
}
