package server

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// The daemon keeps the VM images ready: when one is missing or out of date
// (its recipe, the host CA bundle or the image builder changed; a release's
// kernel and agent not fetched yet), it builds them in the background as
// soon as nothing runs, and before the dev VM is warmed for an unlock even
// if something does. Builds share the assets directory's build lock with
// aoc vm build and the first-run step of a command.

// imageBuildLead: within this of an unlock a stale image is built even
// while something runs, so the 2-minute warm-up finds it ready.
const imageBuildLead = 15 * time.Minute

// imageCheckEvery is how often the builder looks (it is also kicked).
const imageCheckEvery = time.Minute

// imageRetryAfter is how long a failed build waits before the builder
// tries again on its own (the prewarm and a kick try sooner).
const imageRetryAfter = 30 * time.Minute

// shouldBuildImages decides whether stale images are built now: forced
// (the prewarm), or nothing runs, or an unlock is near; never again soon
// after a failure unless forced.
func shouldBuildImages(force, busy bool, untilUnlock time.Duration, unlockKnown bool, sinceFailure time.Duration, failed bool) bool {
	switch {
	case force:
		return true
	case failed && sinceFailure < imageRetryAfter:
		return false
	case !busy:
		return true
	}
	return unlockKnown && untilUnlock <= imageBuildLead
}

type vmImageState struct {
	mu       sync.Mutex
	building bool
	stale    string    // what needs building and why ("" none)
	err      string    // the last build's error
	failedAt time.Time // when it failed
}

func (st *vmImageState) set(f func(*vmImageState)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	f(st)
}

// imagesNote is a short line for the views ("" when the images are ready).
func (s *Server) imagesNote() string {
	st := &s.vmImg
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case st.building:
		return "VM images being built: " + st.stale
	case st.err != "":
		return "VM image build failed: " + st.err
	case st.stale != "":
		return "VM images to build when nothing runs: " + st.stale
	}
	return ""
}

// vmImages is the builder's loop.
func (s *Server) vmImages(ctx context.Context, c *cli.Ctx, year int) {
	kick := make(chan struct{}, 1)
	cli.DaemonBuildVM = func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	force := false
	for {
		s.buildImages(ctx, c, year, force)
		force = false
		select {
		case <-ctx.Done():
			return
		case <-kick:
			force = !s.vmBusy() // asked (a watch run): now, unless something runs
		case <-s.App.Clock.After(imageCheckEvery):
		}
	}
}

// vmBusy: a command, a puzzle request or a benchmark is in progress.
func (s *Server) vmBusy() bool {
	if s.Running() != nil || s.runningBench() != "" {
		return true
	}
	gw, err := s.App.Gateway()
	return err == nil && gw.Busy()
}

// buildImages builds what is stale: when nothing runs, near an unlock, or
// when forced (the prewarm).
func (s *Server) buildImages(ctx context.Context, c *cli.Ctx, year int, force bool) {
	a := s.App
	stale, err := cli.VMStale(a)
	if err != nil || len(stale) == 0 {
		// No VMs here, or `make vm` first: nothing the daemon can build.
		s.vmImg.set(func(st *vmImageState) { st.stale = "" })
		return
	}
	text := cli.StaleText(stale)
	s.vmImg.set(func(st *vmImageState) { st.stale = text })
	now := a.Clock.Now()
	_, at, ok := a.Calendar.NextUnlock(year, now)
	s.vmImg.mu.Lock()
	failed, failedAt := s.vmImg.err != "", s.vmImg.failedAt
	s.vmImg.mu.Unlock()
	if !shouldBuildImages(force, s.vmBusy(), at.Sub(now), ok, now.Sub(failedAt), failed) {
		return
	}
	s.vmImg.set(func(st *vmImageState) { st.building, st.err = true, "" })
	a.Log.Info("VM images: building", "why", text)
	dc := *c
	dc.Context = ctx
	dc.Stderr = &lineLog{log: a.Log, msg: "VM images"}
	err = cli.EnsureVM(&dc, a)
	s.vmImg.set(func(st *vmImageState) {
		st.building = false
		if err != nil {
			st.err, st.failedAt = err.Error(), a.Clock.Now()
		} else {
			st.stale = ""
		}
	})
	if err != nil {
		a.Log.Warn("VM images: build failed", "err", err)
	} else {
		a.Log.Info("VM images: ready")
	}
}

// lineLog writes each line to the daemon's log.
type lineLog struct {
	log *slog.Logger
	msg string
	buf bytes.Buffer
}

func (l *lineLog) Write(p []byte) (int, error) {
	l.buf.Write(p)
	for {
		line, err := l.buf.ReadString('\n')
		if err != nil {
			l.buf.WriteString(line) // incomplete: keep for the next write
			return len(p), nil
		}
		if line = strings.TrimSpace(line); line != "" {
			l.log.Info(l.msg, "line", line)
		}
	}
}

// imagesBuilding reports whether a build (here or another aoc) holds the lock.
func (s *Server) imagesBuilding() bool { return vm.Building(s.App.VMAssets()) }
