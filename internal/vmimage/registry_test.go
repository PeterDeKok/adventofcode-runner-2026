package vmimage

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeRegistry serves one repository the way Docker Hub does: 401 with a
// bearer challenge, an anonymous token from the realm, then manifests and
// blobs by digest. All content is invented.
type fakeRegistry struct {
	srv      *httptest.Server
	blobs    map[string][]byte // "sha256:…" -> content
	override map[string][]byte // served instead of the real content (tampering)
	hits     atomic.Int64
	tokens   atomic.Int64
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{blobs: map[string][]byte{}, override: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if r.URL.Path == "/token" {
			if r.URL.Query().Get("scope") != "repository:library/base:pull" || r.URL.Query().Get("service") != "fake.registry" {
				http.Error(w, "bad scope", http.StatusBadRequest)
				return
			}
			f.tokens.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"token": "anon-token", "expires_in": 300})
			return
		}
		if r.Header.Get("Authorization") != "Bearer anon-token" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+f.srv.URL+`/token",service="fake.registry",scope="repository:library/base:pull"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/v2/library/base/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, digest, _ := strings.Cut(rest, "/")
		b, ok := f.override[digest]
		if !ok {
			b, ok = f.blobs[digest]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRegistry) add(b []byte) string {
	d := "sha256:" + sum(b)
	f.blobs[d] = b
	return d
}

func (f *fakeRegistry) addJSON(v any) string {
	b, _ := json.Marshal(v)
	return f.add(b)
}

func gzipBytes(t *testing.T, b []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

// image publishes an index with an arm64 and an amd64 image of the given
// layers and returns the index digest's hex.
func (f *fakeRegistry) image(layers []ociDescriptor) string {
	amd := f.addJSON(ociManifest{MediaType: mtOCIManifest, Layers: layers})
	arm := f.addJSON(ociManifest{MediaType: mtOCIManifest, Layers: layers[:1]})
	plat := func(arch string) *ociPlatform { return &ociPlatform{OS: "linux", Architecture: arch} }
	idx := f.addJSON(ociManifest{MediaType: mtOCIIndex, Manifests: []ociDescriptor{
		{MediaType: mtOCIManifest, Digest: arm, Platform: plat("arm64")},
		{MediaType: mtOCIManifest, Digest: amd, Platform: plat("amd64")},
	}})
	return strings.TrimPrefix(idx, "sha256:")
}

func (f *fakeRegistry) download(index string) Download {
	return Download{Kind: KindOCI, URL: "oci://" + strings.TrimPrefix(f.srv.URL, "http://") + "/library/base", SHA256: index}
}

func TestBaseLayersFromARegistry(t *testing.T) {
	f := newFakeRegistry(t)
	l1 := gzipBytes(t, []byte("layer one (an invented tar)"))
	l2 := gzipBytes(t, []byte("layer two"))
	d1, d2 := f.add(l1), f.add(l2)
	index := f.image([]ociDescriptor{{MediaType: mtOCILayerGz, Digest: d1}, {MediaType: mtDockerLayer, Digest: d2}})

	c := &Cache{Dir: t.TempDir(), registryScheme: "http"}
	ctx := context.Background()
	layers, err := c.BaseLayers(ctx, f.download(index))
	if err != nil {
		t.Fatal(err)
	}
	if len(layers) != 2 || !layers[0].Gzip || !layers[1].Gzip {
		t.Fatalf("layers %+v", layers)
	}
	for i, want := range [][]byte{l1, l2} {
		if got, _ := os.ReadFile(layers[i].Path); !bytes.Equal(got, want) {
			t.Fatalf("layer %d: wrong content", i)
		}
	}
	if f.tokens.Load() != 1 {
		t.Fatalf("%d token requests, want 1", f.tokens.Load())
	}
	// Everything is cached by digest: a rebuild needs no network.
	before := f.hits.Load()
	if _, err := c.BaseLayers(ctx, f.download(index)); err != nil || f.hits.Load() != before {
		t.Fatalf("second fetch: %v, %d requests", err, f.hits.Load()-before)
	}
}

func TestBaseLayersRefuseWhatTheyCannotUse(t *testing.T) {
	f := newFakeRegistry(t)
	l := gzipBytes(t, []byte("layer"))
	d := f.add(l)
	ctx := context.Background()
	newCache := func() *Cache { return &Cache{Dir: t.TempDir(), registryScheme: "http"} }

	// A layer whose bytes do not match its digest.
	index := f.image([]ociDescriptor{{MediaType: mtOCILayerGz, Digest: d}})
	f.override[d] = gzipBytes(t, []byte("tampered"))
	if _, err := newCache().BaseLayers(ctx, f.download(index)); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("tampered layer: %v", err)
	}
	delete(f.override, d)

	// An index digest that is not what the registry serves.
	if _, err := newCache().BaseLayers(ctx, f.download(strings.Repeat("ab", 32))); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("unknown index: %v", err)
	}

	// No linux/amd64 image.
	arm := f.addJSON(ociManifest{MediaType: mtOCIManifest, Layers: []ociDescriptor{{MediaType: mtOCILayerGz, Digest: d}}})
	idx := f.addJSON(map[string]any{"mediaType": mtOCIIndex, "manifests": []any{
		map[string]any{"digest": arm, "platform": map[string]string{"os": "linux", "architecture": "arm64"}},
	}})
	if _, err := newCache().BaseLayers(ctx, f.download(strings.TrimPrefix(idx, "sha256:"))); err == nil || !strings.Contains(err.Error(), "linux/amd64") {
		t.Fatalf("no amd64: %v", err)
	}

	// A compression aoc does not read.
	index = f.image([]ociDescriptor{{MediaType: "application/vnd.oci.image.layer.v1.tar+zstd", Digest: d}})
	if _, err := newCache().BaseLayers(ctx, f.download(index)); err == nil || !strings.Contains(err.Error(), "zstd") {
		t.Fatalf("zstd: %v", err)
	}
}

func TestParseChallenge(t *testing.T) {
	p := parseChallenge(`realm="https://auth.example/token",service="registry.example",scope="repository:a/b:pull,push"`)
	if p["realm"] != "https://auth.example/token" || p["service"] != "registry.example" || p["scope"] != "repository:a/b:pull,push" {
		t.Fatalf("%v", p)
	}
}
