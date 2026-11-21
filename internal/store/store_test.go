package store

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type rec struct {
	Schema int    `json:"schema"`
	N      int    `json:"n"`
	S      string `json:"s,omitempty"`
}

func TestAppendAndRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "log.jsonl")
	for i := range 3 {
		if err := AppendJSON(p, rec{Schema: 1, N: i}); err != nil {
			t.Fatal(err)
		}
	}
	got, issues, err := ReadJSONL[rec](p, 1)
	if err != nil || len(issues) != 0 || len(got) != 3 || got[2].N != 2 {
		t.Fatalf("got %v %v %v", got, issues, err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != FilePerm {
		t.Fatalf("perm %v", st.Mode().Perm())
	}
}

func TestTornLastLineSkippedAndRepaired(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	if err := AppendJSON(p, rec{Schema: 1, N: 1}); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"schema":1,"n":`) // crash mid-write
	f.Close()

	got, issues, _ := ReadJSONL[rec](p, 1)
	if len(got) != 1 || len(issues) != 1 || !strings.Contains(issues[0].Reason, "torn") {
		t.Fatalf("got %v issues %v", got, issues)
	}
	if err := AppendJSON(p, rec{Schema: 1, N: 2}); err != nil {
		t.Fatal(err)
	}
	got, issues, _ = ReadJSONL[rec](p, 1)
	if len(got) != 2 || got[1].N != 2 || len(issues) != 1 {
		t.Fatalf("after repair got %v issues %v", got, issues)
	}
}

func TestNewerAndUnversionedSkipped(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	os.WriteFile(p, []byte("{\"schema\":1,\"n\":1}\n{\"schema\":9,\"n\":2}\n{\"n\":3}\n"), 0o600)
	got, issues, _ := ReadJSONL[rec](p, 1)
	if len(got) != 1 || len(issues) != 2 || !strings.Contains(issues[0].Reason, "update your tool") {
		t.Fatalf("got %v issues %v", got, issues)
	}
}

func TestConcurrentAppends(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if err := AppendJSON(p, rec{Schema: 1, N: i, S: strings.Repeat("x", 5000)}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, issues, _ := ReadJSONL[rec](p, 1)
	if len(got) != 50 || len(issues) != 0 {
		t.Fatalf("got %d issues %v", len(got), issues)
	}
}

func TestWriteFileAtomicAndOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "f.toml")
	if err := WriteFileAtomic(p, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("b")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "b" {
		t.Fatalf("content %q", b)
	}
	wrote, err := WriteFileOnce(p, []byte("c"))
	if err != nil || wrote {
		t.Fatalf("WriteFileOnce overwrote: %v %v", wrote, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestLockFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	l, err := LockFile(p)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		l2, err := LockFile(p)
		if err == nil {
			l2.Unlock()
		}
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("second lock acquired while first held")
	default:
	}
	l.Unlock()
	<-done
}
