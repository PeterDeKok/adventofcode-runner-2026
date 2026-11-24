package executor

import (
	"archive/tar"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	n, d, err := CollectTar(&b, dir)
	if err != nil || n != 2 || d.Files != 2 || strings.Join(d.Why, ",") != WhyIrregul {
		t.Fatalf("n %d dropped %+v err %v", n, d, err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "sub", "x.svg")); string(got) != "<svg/>" {
		t.Fatalf("svg: %q", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); err == nil {
		t.Fatal("escaped the folder")
	}
}

// Past MaxFilesBytes, files are dropped, and counted: every one of them,
// with their bytes, however far past the limit they go.
func TestCollectTarLimit(t *testing.T) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	big := bytes.Repeat([]byte("x"), MaxFilesBytes/2+1)
	for _, name := range []string{"a", "b", "c", "d"} {
		tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(big)), Mode: 0o644})
		tw.Write(big)
	}
	tw.Close()
	n, d, err := CollectTar(&b, t.TempDir())
	if err != nil || n != 1 || d.Files != 3 || d.Bytes != 3*int64(len(big)) || strings.Join(d.Why, ",") != WhySize {
		t.Fatalf("n %d dropped %+v err %v", n, d, err)
	}
}

// A native run's folder: past 1000 files the rest go, counted, and links
// go too; the reasons come in a fixed order.
func TestTrimFilesCounts(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < MaxFiles+3; i++ {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%04d.txt", i)), []byte("ab"), 0o644)
	}
	os.Symlink("/etc/passwd", filepath.Join(dir, "link"))
	n, d := TrimFiles(dir)
	if n != MaxFiles || d.Files != 4 || d.Bytes != 6 || strings.Join(d.Why, ",") != WhyCount+","+WhyIrregul {
		t.Fatalf("kept %d, dropped %+v", n, d)
	}
	if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("f%04d.txt", MaxFiles))); err == nil {
		t.Fatal("a file past the limit was kept")
	}
}
