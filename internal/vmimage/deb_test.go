package vmimage

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// arOf builds an invented ar archive (a .deb when the members are right).
func arOf(members ...[2]string) []byte {
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	for _, m := range members {
		fmt.Fprintf(&b, "%-16s%-12s%-6s%-6s%-8s%-10d`\n", m[0], "0", "0", "0", "100644", len(m[1]))
		b.WriteString(m[1])
		if len(m[1])%2 == 1 {
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

func debOf(dataName string, data []byte) []byte {
	return arOf([2]string{"debian-binary", "2.0\n"}, [2]string{"control.tar.gz", "odd"}, [2]string{dataName, string(data)})
}

func makeTar(t *testing.T) []byte {
	return tarOf(t,
		entry{name: "./", typ: tar.TypeDir, mode: 0o755},
		entry{name: "./usr/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "./usr/bin/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "./usr/bin/make", mode: 0o755, data: "invented make"},
	)
}

func applyDebBytes(t *testing.T, tr *Tree, deb []byte) error {
	p := filepath.Join(t.TempDir(), "x.deb")
	os.WriteFile(p, deb, 0o644)
	return tr.ApplyDeb(p)
}

func TestApplyDeb(t *testing.T) {
	tr := NewTree()
	if err := applyDebBytes(t, tr, debOf("data.tar.gz", gzipBytes(t, makeTar(t)))); err != nil {
		t.Fatal(err)
	}
	wantFile(t, tr, "/usr/bin/make", "invented make")

	plain := NewTree()
	if err := applyDebBytes(t, plain, debOf("data.tar/", makeTar(t))); err != nil {
		t.Fatal(err)
	}
	wantFile(t, plain, "/usr/bin/make", "invented make")

	for name, c := range map[string]struct {
		deb  []byte
		want string
	}{
		"not ar":  {[]byte("hello"), "no ar header"},
		"no data": {arOf([2]string{"debian-binary", "2.0\n"}), "without data.tar"},
		"zstd":    {debOf("data.tar.zst", []byte("x")), "gzip or xz"},
	} {
		if err := applyDebBytes(t, NewTree(), c.deb); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", name, err, c.want)
		}
	}

	old := xzBin
	xzBin = "aoc-test-no-such-xz"
	err := applyDebBytes(t, NewTree(), debOf("data.tar.xz", []byte("x")))
	xzBin = old
	if err == nil || !strings.Contains(err.Error(), "install xz-utils") {
		t.Fatalf("no xz: %v", err)
	}
}

// With the host's xz (skipped without it): the usual .deb.
func TestApplyDebXZ(t *testing.T) {
	if _, err := exec.LookPath("xz"); err != nil {
		t.Skip("no xz on this host")
	}
	cmd := exec.Command("xz", "-zc")
	cmd.Stdin = bytes.NewReader(makeTar(t))
	xzData, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTree()
	if err := applyDebBytes(t, tr, debOf("data.tar.xz", xzData)); err != nil {
		t.Fatal(err)
	}
	wantFile(t, tr, "/usr/bin/make", "invented make")
	if err := applyDebBytes(t, NewTree(), debOf("data.tar.xz", []byte("not xz at all"))); err == nil || !strings.Contains(err.Error(), "xz") {
		t.Fatalf("corrupt xz: %v", err)
	}
}

// A deb download in a build, from the fake server.
func TestBuildWithDeb(t *testing.T) {
	reg := newFakeRegistry(t)
	base := gzipBytes(t, tarOf(t, entry{name: "bin/sh", mode: 0o755, data: "#!dash"}))
	index := reg.image([]ociDescriptor{{MediaType: mtOCILayerGz, Digest: reg.add(base)}})
	deb := debOf("data.tar.gz", gzipBytes(t, makeTar(t)))
	files, _ := fakeFiles(t, map[string][]byte{"/make.deb": deb})
	r := Recipe{Name: "m", MinAoc: "v0.0.0", Download: []Download{reg.download(index), {Kind: KindDeb, URL: files.URL + "/make.deb", SHA256: sum(deb)}}}
	out := filepath.Join(t.TempDir(), "img.ext2")
	cache := &Cache{Dir: t.TempDir(), registryScheme: "http"}
	if _, err := Build(context.Background(), BuildOptions{Cache: cache, Recipe: r, Agent: []byte("a"), CA: []byte("ca"), Out: out}); err != nil {
		t.Fatal(err)
	}
	img := openExt2(t, out)
	ino := uint32(ext2RootIno)
	for _, name := range []string{"usr", "bin", "make"} {
		ents, _ := img.dir(img.inode(ino))
		ino = ents[name].ino
	}
	if ino == 0 || string(img.data(img.inode(ino))) != "invented make" {
		t.Fatal("make missing from the image")
	}
}
