package vmimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// A local fake download server: never the real upstream in tests.
func fakeFiles(t *testing.T, files map[string][]byte) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestCacheDownloadsOnceAndVerifies(t *testing.T) {
	body := []byte("an invented toolchain tarball")
	srv, hits := fakeFiles(t, map[string][]byte{"/t.tar.gz": body, "/other": []byte("tampered")})
	var log strings.Builder
	c := &Cache{Dir: t.TempDir(), Log: &log}
	ctx := context.Background()

	p, err := c.Get(ctx, srv.URL+"/t.tar.gz", sum(body))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != string(body) || p != c.Path(sum(body)) || !c.Has(sum(body)) {
		t.Fatalf("cached %q at %s", got, p)
	}
	if !strings.Contains(log.String(), "downloading "+srv.URL+"/t.tar.gz") {
		t.Fatalf("log %q", log.String())
	}
	// A hit needs no network.
	if _, err := c.Get(ctx, srv.URL+"/t.tar.gz", sum(body)); err != nil || hits.Load() != 1 {
		t.Fatalf("second get: %v, %d requests", err, hits.Load())
	}

	// Content that does not match its pin is refused and leaves nothing.
	want := sum([]byte("what the pin says"))
	if _, err := c.Get(ctx, srv.URL+"/other", want); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("tampered: %v", err)
	}
	if c.Has(want) {
		t.Fatal("a mismatching download was kept")
	}
	left, _ := filepath.Glob(filepath.Join(c.Dir, "sha256", ".download-*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}

	if _, err := c.Get(ctx, srv.URL+"/missing", want); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("missing: %v", err)
	}
	if _, err := c.Get(ctx, srv.URL+"/t.tar.gz", "nothex"); err == nil {
		t.Fatal("bad sum accepted")
	}
}
