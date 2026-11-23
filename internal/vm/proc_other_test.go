//go:build !linux

package vm

import (
	"testing"
	"time"
)

// reaped waits for p's reaper (VM tests need Linux; see proc_linux_test.go).
func reaped(t *testing.T, p *proc) {
	t.Helper()
	select {
	case <-p.exited:
	case <-time.After(30 * time.Second):
		t.Fatal("never reaped")
	}
}
