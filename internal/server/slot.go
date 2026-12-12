package server

import (
	"context"
	"fmt"
	"sync"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
)

// The command slot and the benchmark worker. The worker holds the slot for
// each job (benchSlot) and gives it back between jobs. A command that runs
// code, or a watch run, asked for meanwhile waits for the job instead of
// being refused, and goes before the next job (slotWaiting). Commands that
// run no code are not held up by a job.

// benchTurnWaits, if set, is told each time benchTurn waits: for the slot
// to change hands, or for the watch runs in flight once it has the slot
// (tests wait on it instead of sleeping). Nil outside tests.
var benchTurnWaits func()

// slotChangedLocked wakes everything waiting for the slot to change hands.
// The caller holds cmdMu.
func (s *Server) slotChangedLocked() {
	if s.slotCh != nil {
		close(s.slotCh)
		s.slotCh = nil
	}
}

// slotWaitLocked is closed when the slot next changes hands. The caller
// holds cmdMu.
func (s *Server) slotWaitLocked() <-chan struct{} {
	if s.slotCh == nil {
		s.slotCh = make(chan struct{})
	}
	return s.slotCh
}

// waitsForBench reports whether a command waits for a benchmark job
// holding the slot: one that runs code does (a benchmark request only
// queues and follows, so it never waits: the worker would wait for it).
func waitsForBench(args []string) bool {
	return cli.RunsCode(args) && !queuesBench(args)
}

// queuesBench: `aoc bench …` queues a benchmark and follows it; the worker
// takes the slot for the job itself.
func queuesBench(args []string) bool { return len(args) > 0 && args[0] == "bench" }

// benchTurn is the worker's Engine.Turn: it waits until no command holds
// the slot and none waits for it, takes it for one job, lets watch runs in
// progress finish (they are not cancelled for background work), and
// returns the function that gives it back.
func (s *Server) benchTurn(ctx context.Context) (func(), error) {
	for {
		s.cmdMu.Lock()
		if s.running == nil && s.slotWaiting == 0 && !s.benchSlot {
			s.benchSlot = true
			var inFlight []*watchRun
			for r := range s.watchRuns {
				inFlight = append(inFlight, r)
			}
			s.cmdMu.Unlock()
			var once sync.Once
			release := func() {
				once.Do(func() {
					s.cmdMu.Lock()
					s.benchSlot = false
					s.slotChangedLocked()
					s.cmdMu.Unlock()
				})
			}
			if len(inFlight) > 0 && benchTurnWaits != nil {
				benchTurnWaits()
			}
			for _, r := range inFlight {
				select {
				case <-r.done:
				case <-ctx.Done():
					release()
					return nil, ctx.Err()
				}
			}
			return release, nil
		}
		ch := s.slotWaitLocked()
		s.cmdMu.Unlock()
		if benchTurnWaits != nil {
			benchTurnWaits()
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// slotWaiters is the worker's Engine.Waiting: interactive work waits for
// the slot.
func (s *Server) slotWaiters() bool {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	return s.slotWaiting > 0
}

// waitBenchJobLocked waits, with cmdMu held on entry and on return, until
// the benchmark job holding the slot is done and the slot is free. The
// command says so on its stream first. It returns the context's error when
// the command is given up while waiting.
func (s *Server) waitBenchJobLocked(ctx context.Context, cio cmdIO) error {
	s.slotWaiting++
	defer func() { s.slotWaiting-- }()
	if cio.stderr != nil {
		s.cmdMu.Unlock()
		job := s.runningBench()
		if job == "" {
			job = "a benchmark"
		}
		fmt.Fprintf(cio.stderr, "waiting for the benchmark job (%s) to finish; this goes first, before the next job\n", job)
		s.cmdMu.Lock()
	}
	for s.benchSlot || s.running != nil {
		ch := s.slotWaitLocked()
		s.cmdMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			s.cmdMu.Lock()
			return ctx.Err()
		}
		s.cmdMu.Lock()
	}
	return nil
}
