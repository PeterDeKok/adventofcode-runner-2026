package vm

import (
	"testing"
	"time"
)

// The idle sweep never waits for a VM that is running something: it holds
// the pool's lock meanwhile, and a long run blocked the dashboard's state
// (which asks the pool whether a VM is warm) for as long as it ran.
func TestIdleSkipsBusyVMs(t *testing.T) {
	busy := &devVM{executor: "go", last: time.Now().Add(-time.Hour)}
	stale := &devVM{executor: "node", last: time.Now().Add(-time.Hour)}
	fresh := &devVM{executor: "python", last: time.Now()}
	d := &Dev{Idle: time.Minute, vms: map[string]*devVM{"go": busy, "node": stale, "python": fresh}}
	busy.mu.Lock() // a run in progress
	defer busy.mu.Unlock()

	done := make(chan []*devVM, 1)
	go func() { done <- d.idle() }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0] != stale {
			t.Fatalf("idle: %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep waited for a busy VM")
	}
	if _, ok := d.vms["go"]; !ok {
		t.Fatal("the busy VM left the pool")
	}
	if _, ok := d.vms["python"]; !ok {
		t.Fatal("a fresh VM left the pool")
	}
}
