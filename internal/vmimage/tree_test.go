package vmimage

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// entry is an invented tar entry.
type entry struct {
	name, link string
	typ        byte
	mode       int64
	uid        int
	data       string
}

func tarOf(t *testing.T, es ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range es {
		h := &tar.Header{Name: e.name, Linkname: e.link, Typeflag: e.typ, Mode: e.mode, Uid: e.uid, Gid: e.uid, ModTime: time.Unix(1700000000, 0), Size: int64(len(e.data))}
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		if h.Typeflag == tar.TypeChar {
			h.Devmajor, h.Devminor = 1, 3
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(e.data))
	}
	tw.Close()
	return buf.Bytes()
}

func mustApply(t *testing.T, tr *Tree, b []byte, o ApplyOptions) {
	t.Helper()
	if err := tr.Apply(bytes.NewReader(b), o); err != nil {
		t.Fatal(err)
	}
}

func wantFile(t *testing.T, tr *Tree, p, data string) *Node {
	t.Helper()
	n := tr.Lookup(p)
	if n == nil || n.Type != TypeReg || string(n.Data) != data {
		t.Fatalf("%s: %+v, want file %q", p, n, data)
	}
	return n
}

func wantNone(t *testing.T, tr *Tree, p string) {
	t.Helper()
	if n := tr.Lookup(p); n != nil {
		t.Fatalf("%s: still there (%+v)", p, n)
	}
}

func TestApplyLayers(t *testing.T) {
	tr := NewTree()
	oci := ApplyOptions{Whiteouts: true}
	mustApply(t, tr, tarOf(t,
		entry{name: "./", typ: tar.TypeDir, mode: 0o755},
		entry{name: "usr/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "usr/lib/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "usr/bin/sh", mode: 0o755, data: "dash"},
		entry{name: "usr/bin/su", mode: 0o4755, data: "setuid", uid: 0},
		entry{name: "usr/bin/sh-again", typ: tar.TypeLink, link: "usr/bin/sh"},
		entry{name: "lib", typ: tar.TypeSymlink, link: "usr/lib"},
		entry{name: "home/user/", typ: tar.TypeDir, mode: 0o700, uid: 1000},
		entry{name: "home/user/.profile", mode: 0o644, uid: 1000, data: "x"},
		entry{name: "tmp/", typ: tar.TypeDir, mode: 0o1777},
		entry{name: "dev/null", typ: tar.TypeChar, mode: 0o666},
		entry{name: "etc/gone", data: "lower"},
		entry{name: "etc/opaque/old", data: "lower"},
		entry{name: "etc/replaced", data: "file"},
		entry{name: "aoc/agent", data: "an image's own /aoc is never used"},
	), oci)

	sh := wantFile(t, tr, "/usr/bin/sh", "dash")
	if tr.Lookup("/usr/bin/sh-again") != sh {
		t.Fatal("hard link is not the same node")
	}
	if su := tr.Lookup("/usr/bin/su"); su.Perm != 0o4755 {
		t.Fatalf("setuid lost: %o", su.Perm)
	}
	if home := tr.Lookup("/home/user"); home.UID != 1000 || home.Perm != 0o700 || home.Mtime != 1700000000 {
		t.Fatalf("owner/mode/mtime: %+v", home)
	}
	if l := tr.Lookup("/lib"); l.Type != TypeSymlink || l.Target != "usr/lib" {
		t.Fatalf("symlink: %+v", l)
	}
	if d := tr.Lookup("/dev/null"); d.Type != TypeChar || d.Major != 1 || d.Minor != 3 {
		t.Fatalf("device: %+v", d)
	}
	if tr.Lookup("/home") == nil || tr.Lookup("/home").Perm != 0o755 {
		t.Fatal("implicit parent directory")
	}
	wantNone(t, tr, "/aoc")

	// The next layer: whiteouts hide lower entries, an opaque directory
	// keeps only this layer's entries, a directory replaces a file, and a
	// directory entry updates metadata but keeps the children.
	mustApply(t, tr, tarOf(t,
		entry{name: "etc/.wh.gone"},
		entry{name: "etc/opaque/new", data: "upper"},
		entry{name: "etc/opaque/.wh..wh..opq"},
		entry{name: "etc/replaced/", typ: tar.TypeDir, mode: 0o750},
		entry{name: "usr/bin/", typ: tar.TypeDir, mode: 0o711},
		entry{name: "lib/libc.so", data: "through the symlink"},
	), oci)
	wantNone(t, tr, "/etc/gone")
	wantNone(t, tr, "/etc/.wh.gone")
	wantNone(t, tr, "/etc/opaque/old")
	wantFile(t, tr, "/etc/opaque/new", "upper")
	if d := tr.Lookup("/etc/replaced"); d.Type != TypeDir || d.Perm != 0o750 {
		t.Fatalf("replaced: %+v", d)
	}
	if d := tr.Lookup("/usr/bin"); d.Perm != 0o711 || d.Children["sh"] == nil {
		t.Fatalf("dir update: %+v", d)
	}
	wantFile(t, tr, "/usr/lib/libc.so", "through the symlink")
}

func TestApplyTarballWithStripAndTo(t *testing.T) {
	tr := NewTree()
	mustApply(t, tr, tarOf(t, entry{name: "usr/local/", typ: tar.TypeDir, mode: 0o755}), ApplyOptions{Whiteouts: true})
	mustApply(t, tr, tarOf(t,
		entry{name: "node-v1/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "node-v1/bin/node", mode: 0o755, data: "elf", uid: 1001},
		entry{name: "node-v1/bin/nodejs", typ: tar.TypeLink, link: "node-v1/bin/node"},
		entry{name: "node-v1/bin/npm", typ: tar.TypeSymlink, link: "../lib/npm-cli.js"},
		entry{name: "node-v1/.wh.not-an-oci-layer", data: "kept"},
		entry{name: "../../escape", data: "stays inside"},
	), ApplyOptions{To: "/usr/local", Strip: 1})
	node := wantFile(t, tr, "/usr/local/bin/node", "elf")
	if node.UID != 1001 || tr.Lookup("/usr/local/bin/nodejs") != node {
		t.Fatalf("node %+v", node)
	}
	if l := tr.Lookup("/usr/local/bin/npm"); l == nil || l.Target != "../lib/npm-cli.js" {
		t.Fatalf("npm %+v", l)
	}
	wantFile(t, tr, "/usr/local/.wh.not-an-oci-layer", "kept")
	wantNone(t, tr, "/node-v1")
	// "../../escape" strips to nothing: one component, dropped by strip 1.
	wantNone(t, tr, "/escape")
	wantNone(t, tr, "/usr/escape")

	bad := tarOf(t, entry{name: "x/link", typ: tar.TypeLink, link: "x/missing"})
	if err := tr.Apply(bytes.NewReader(bad), ApplyOptions{To: "/opt"}); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("dangling hard link: %v", err)
	}
	loop := NewTree()
	mustApply(t, loop, tarOf(t, entry{name: "a", typ: tar.TypeSymlink, link: "b"}, entry{name: "b", typ: tar.TypeSymlink, link: "a"}), ApplyOptions{})
	if err := loop.Apply(bytes.NewReader(tarOf(t, entry{name: "a/x", data: "?"})), ApplyOptions{}); err == nil || !strings.Contains(err.Error(), "symbolic links") {
		t.Fatalf("symlink loop: %v", err)
	}
}

func TestInject(t *testing.T) {
	tr := NewTree()
	mustApply(t, tr, tarOf(t, entry{name: "tmp/", typ: tar.TypeDir, mode: 0o1777}, entry{name: "etc/", typ: tar.TypeDir, mode: 0o755}), ApplyOptions{Whiteouts: true})
	r := Builtin()["go"]
	if err := Inject(tr, []byte("agent"), r, []byte("-----BEGIN CERTIFICATE-----\n")); err != nil {
		t.Fatal(err)
	}
	if a := wantFile(t, tr, "/aoc/agent", "agent"); a.Perm != 0o755 || a.UID != 0 {
		t.Fatalf("agent %+v", a)
	}
	wantFile(t, tr, "/aoc/executor", "go\n")
	wantFile(t, tr, GuestCAFile, "-----BEGIN CERTIFICATE-----\n")
	var env []string
	if err := json.Unmarshal(tr.Lookup("/aoc/env.json").Data, &env); err != nil || env[0] != "PATH=/usr/local/go/bin:"+DefaultPath {
		t.Fatalf("env %v %v", env, err)
	}
	for _, d := range mountPoints {
		if n := tr.Lookup(d); n == nil || n.Type != TypeDir {
			t.Fatalf("mount point %s missing", d)
		}
	}
	if tr.Lookup("/tmp").Perm != 0o1777 {
		t.Fatal("/tmp lost its sticky bit")
	}
}

func TestHostCABundle(t *testing.T) {
	dir := t.TempDir()
	pem := []byte("-----BEGIN CERTIFICATE-----\ninvented\n-----END CERTIFICATE-----\n")
	a, b := filepath.Join(dir, "a.pem"), filepath.Join(dir, "b.pem")
	os.WriteFile(b, pem, 0o644)
	if p, got, err := hostCABundle("", []string{a, b}); err != nil || p != b || !bytes.Equal(got, pem) {
		t.Fatalf("fallback: %s %v", p, err)
	}
	if p, _, err := hostCABundle(b, []string{a}); err != nil || p != b {
		t.Fatalf("SSL_CERT_FILE: %s %v", p, err)
	}
	if _, _, err := hostCABundle(a, []string{b}); err == nil || !strings.Contains(err.Error(), "SSL_CERT_FILE") {
		t.Fatalf("missing SSL_CERT_FILE: %v", err)
	}
	if _, _, err := hostCABundle("", []string{a}); err == nil || !strings.Contains(err.Error(), "set SSL_CERT_FILE") {
		t.Fatalf("none: %v", err)
	}
	os.WriteFile(a, []byte("not a bundle"), 0o644)
	if _, _, err := hostCABundle("", []string{a, b}); err == nil || !strings.Contains(err.Error(), "no PEM") {
		t.Fatalf("not PEM: %v", err)
	}
}
