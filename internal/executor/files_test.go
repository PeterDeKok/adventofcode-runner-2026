package executor

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// What a VM run left in AOC_OUT comes out as regular files inside the
// folder, within the limits.
func TestCollectTar(t *testing.T) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	add := func(name string, typ byte, data string) {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: typ, Size: int64(len(data)), Mode: 0o644, Linkname: "/etc/passwd"})
		tw.Write([]byte(data))
	}
	add("ok.txt", tar.TypeReg, "fine")
	add("sub/", tar.TypeDir, "")
	add("sub/x.svg", tar.TypeReg, "<svg/>")
	add("../escape.txt", tar.TypeReg, "no")
	add("link", tar.TypeSymlink, "")
	tw.Close()
	dir := t.TempDir()
	n, cut, err := CollectTar(&b, dir)
	if err != nil || n != 2 || !cut {
		t.Fatalf("n %d cut %v err %v", n, cut, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "sub", "x.svg")); string(got) != "<svg/>" {
		t.Fatalf("svg: %q", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); err == nil {
		t.Fatal("escaped the folder")
	}
}

// Past MaxFilesBytes, files are dropped.
func TestCollectTarLimit(t *testing.T) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	big := bytes.Repeat([]byte("x"), MaxFilesBytes/2+1)
	for _, name := range []string{"a", "b"} {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(big)), Mode: 0o644})
		tw.Write(big)
	}
	tw.Close()
	n, cut, err := CollectTar(&b, t.TempDir())
	if err != nil || n != 1 || !cut {
		t.Fatalf("n %d cut %v err %v", n, cut, err)
	}
}
