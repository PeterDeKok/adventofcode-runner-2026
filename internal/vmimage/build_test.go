package vmimage

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An image from an invented recipe: a two-layer base from the fake
// registry and a toolchain tarball from the fake download server, read back
// from the ext2 image.
func TestBuildImage(t *testing.T) {
	reg := newFakeRegistry(t)
	l1 := gzipBytes(t, tarOf(t,
		entry{name: "bin/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "bin/sh", mode: 0o755, data: "#!dash"},
		entry{name: "usr/local/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "etc/old", data: "removed by the next layer"},
	))
	l2 := gzipBytes(t, tarOf(t, entry{name: "etc/.wh.old"}, entry{name: "etc/os-release", data: "invented"}))
	index := reg.image([]ociDescriptor{{MediaType: mtOCILayerGz, Digest: reg.add(l1)}, {MediaType: mtOCILayerGz, Digest: reg.add(l2)}})
	tool := gzipBytes(t, tarOf(t,
		entry{name: "tool/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "tool/bin/tool", mode: 0o755, data: "tool binary"},
	))
	files, _ := fakeFiles(t, map[string][]byte{"/tool.tar.gz": tool})
	r := Recipe{Name: "tool", MinAoc: "v0.0.0", Path: []string{"/opt/tool/bin"}, Env: map[string]string{"TOOL": "1"},
		Download: []Download{reg.download(index), {Kind: KindTarGz, URL: files.URL + "/tool.tar.gz", SHA256: sum(tool), To: "/opt/tool", Strip: 1}}}
	ca := []byte("-----BEGIN CERTIFICATE-----\ninvented\n-----END CERTIFICATE-----\n")
	out := filepath.Join(t.TempDir(), "img.ext2")
	cache := &Cache{Dir: t.TempDir(), registryScheme: "http"}
	key, err := Build(context.Background(), BuildOptions{Cache: cache, Recipe: r, CA: ca, Out: out})
	if err != nil {
		t.Fatal(err)
	}
	if key != ImageKey(r.Hash(), CAHash(ca)) || key == ImageKey(r.Hash(), CAHash(append(ca, '\n'))) {
		t.Fatal("the key does not follow the CA bundle")
	}
	fsck(t, out)

	img := openExt2(t, out)
	read := func(p string) string {
		t.Helper()
		ino := uint32(ext2RootIno)
		for _, name := range strings.Split(strings.Trim(p, "/"), "/") {
			ents, _ := img.dir(img.inode(ino))
			e, ok := ents[name]
			if !ok {
				return "<missing>"
			}
			ino = e.ino
		}
		return string(img.data(img.inode(ino)))
	}
	for p, want := range map[string]string{
		"/bin/sh":            "#!dash",
		"/etc/os-release":    "invented",
		"/etc/old":           "<missing>",
		"/opt/tool/bin/tool": "tool binary",
		"/aoc/agent":         "<missing>",
		"/aoc/executor":      "tool\n",
		GuestCAFile:          string(ca),
	} {
		if got := read(p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
	var env []string
	json.Unmarshal([]byte(read("/aoc/env.json")), &env)
	if strings.Join(env, " ") != "PATH=/opt/tool/bin:"+DefaultPath+" TOOL=1" {
		t.Fatalf("env %v", env)
	}

	// Equal inputs give an equal image.
	again := filepath.Join(t.TempDir(), "img.ext2")
	if _, err := Build(context.Background(), BuildOptions{Cache: cache, Recipe: r, CA: ca, Out: again}); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(out)
	b, _ := os.ReadFile(again)
	if sum(a) != sum(b) {
		t.Fatal("the same inputs built a different image")
	}
}

func TestWriteEmpty(t *testing.T) {
	out := filepath.Join(t.TempDir(), "cache.ext4")
	if err := WriteEmpty(out, "aoc-cache", 256<<20); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(out); fi.Size() != 256<<20 {
		t.Fatalf("size %d", fi.Size())
	}
	fsck(t, out)
}

// The agent's boot disk: /aoc/agent and the directories it mounts first.
func TestWriteAgentDisk(t *testing.T) {
	out := filepath.Join(t.TempDir(), "agent.ext2")
	if err := WriteAgentDisk(out, []byte("a static agent")); err != nil {
		t.Fatal(err)
	}
	fsck(t, out)
	img := openExt2(t, out)
	if label := string(bytes.TrimRight(img.sb[120:136], "\x00")); label != AgentDiskLabel {
		t.Fatalf("label %q", label)
	}
	root, _ := img.dir(img.inode(ext2RootIno))
	for _, d := range []string{"dev", "image", "aoc"} {
		if root[d].typ != 2 {
			t.Fatalf("no /%s directory", d)
		}
	}
	aoc, _ := img.dir(img.inode(root["aoc"].ino))
	in := img.inode(aoc["agent"].ino)
	if string(img.data(in)) != "a static agent" || in[0]&0o111 == 0 {
		t.Fatal("agent missing or not executable")
	}
}
