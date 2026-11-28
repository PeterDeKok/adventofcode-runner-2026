package vmimage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// ext2Reader is a small, independent ext2 reader for the tests: it reads an
// image back the way the format describes it, not the way the writer lays
// it out.
type ext2Reader struct {
	t     *testing.T
	f     *os.File
	sb    []byte
	bs    int
	ipg   int
	isz   int
	gdt   []byte
	count int
}

func openExt2(t *testing.T, p string) *ext2Reader {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	r := &ext2Reader{t: t, f: f}
	sb := r.read(1024, 1024)
	if binary.LittleEndian.Uint16(sb[56:]) != 0xef53 {
		t.Fatal("no ext2 magic")
	}
	r.sb, r.bs = sb, 1024<<binary.LittleEndian.Uint32(sb[24:])
	r.ipg, r.isz = int(binary.LittleEndian.Uint32(sb[40:])), int(binary.LittleEndian.Uint16(sb[88:]))
	first := int64(binary.LittleEndian.Uint32(sb[20:]))
	groups := (int64(binary.LittleEndian.Uint32(sb[4:])) + int64(r.bs)*8 - 1) / (int64(r.bs) * 8)
	r.gdt = r.read((first+1)*int64(r.bs), int(groups)*32)
	fi, _ := f.Stat()
	if int64(binary.LittleEndian.Uint32(sb[4:]))*int64(r.bs) != fi.Size() {
		t.Fatalf("blocks count %d does not match the file (%d bytes)", binary.LittleEndian.Uint32(sb[4:]), fi.Size())
	}
	return r
}

func (r *ext2Reader) read(off int64, n int) []byte {
	b := make([]byte, n)
	if _, err := r.f.ReadAt(b, off); err != nil {
		r.t.Fatalf("read %d bytes at %d: %v", n, off, err)
	}
	return b
}

func (r *ext2Reader) inode(ino uint32) []byte {
	g, i := int(ino-1)/r.ipg, int(ino-1)%r.ipg
	table := int(binary.LittleEndian.Uint32(r.gdt[g*32+8:]))
	return r.read(int64(table)*int64(r.bs)+int64(i*r.isz), r.isz)
}

func (r *ext2Reader) block(n uint32) []byte { return r.read(int64(n)*int64(r.bs), r.bs) }

// blocks follows the block map: direct, then single, double, triple.
func (r *ext2Reader) blocks(in []byte, count int) []uint32 {
	var out []uint32
	var walk func(b uint32, depth int)
	walk = func(b uint32, depth int) {
		if b == 0 || len(out) >= count {
			return
		}
		if depth == 0 {
			out = append(out, b)
			return
		}
		blk := r.block(b)
		for i := 0; i < r.bs/4 && len(out) < count; i++ {
			walk(binary.LittleEndian.Uint32(blk[i*4:]), depth-1)
		}
	}
	for i := 0; i < 12; i++ {
		walk(binary.LittleEndian.Uint32(in[40+4*i:]), 0)
	}
	for d := 1; d <= 3; d++ {
		walk(binary.LittleEndian.Uint32(in[40+4*(11+d):]), d)
	}
	return out
}

func (r *ext2Reader) size(in []byte) int {
	return int(binary.LittleEndian.Uint32(in[4:])) | int(binary.LittleEndian.Uint32(in[108:]))<<32
}

func (r *ext2Reader) data(in []byte) []byte {
	size := r.size(in)
	out := make([]byte, 0, size+r.bs)
	for _, b := range r.blocks(in, (size+r.bs-1)/r.bs) {
		out = append(out, r.block(b)...)
	}
	if len(out) < size {
		r.t.Fatalf("file data: %d bytes of %d", len(out), size)
	}
	return out[:size]
}

type dirent struct {
	ino uint32
	typ byte
}

func (r *ext2Reader) dir(in []byte) (map[string]dirent, []string) {
	d := r.data(in)
	out := map[string]dirent{}
	var order []string
	for off := 0; off < len(d); {
		rec := int(binary.LittleEndian.Uint16(d[off+4:]))
		if rec < 8 || off%r.bs+rec > r.bs {
			r.t.Fatalf("directory entry at %d: rec_len %d", off, rec)
		}
		if ino := binary.LittleEndian.Uint32(d[off:]); ino != 0 {
			name := string(d[off+8 : off+8+int(d[off+6])])
			out[name] = dirent{ino, d[off+7]}
			order = append(order, name)
		}
		off += rec
	}
	return out, order
}

// compare checks that the image holds exactly the tree.
func (r *ext2Reader) compare(t *testing.T, tr *Tree) {
	t.Helper()
	seen := map[*Node]uint32{}
	var walk func(p string, n *Node, ino uint32)
	walk = func(p string, n *Node, ino uint32) {
		if prev, ok := seen[n]; ok && prev != ino {
			t.Fatalf("%s: hard link has inode %d, its other name %d", p, ino, prev)
		}
		seen[n] = ino
		in := r.inode(ino)
		mode := binary.LittleEndian.Uint16(in[0:])
		uid := uint32(binary.LittleEndian.Uint16(in[2:])) | uint32(binary.LittleEndian.Uint16(in[120:]))<<16
		gid := uint32(binary.LittleEndian.Uint16(in[24:])) | uint32(binary.LittleEndian.Uint16(in[122:]))<<16
		if uint32(mode&0o7777) != n.Perm || uid != n.UID || gid != n.GID || int64(binary.LittleEndian.Uint32(in[16:])) != n.Mtime {
			t.Fatalf("%s: mode %o uid %d gid %d mtime %d, want %o %d %d %d", p, mode, uid, gid, binary.LittleEndian.Uint32(in[16:]), n.Perm, n.UID, n.GID, n.Mtime)
		}
		switch n.Type {
		case TypeReg:
			if mode&0xf000 != 0x8000 || !bytes.Equal(r.data(in), n.Data) {
				t.Fatalf("%s: file content differs (mode %o)", p, mode)
			}
		case TypeSymlink:
			var target string
			if r.size(in) < 60 {
				if binary.LittleEndian.Uint32(in[28:]) != 0 {
					t.Fatalf("%s: a fast symlink with blocks", p)
				}
				target = string(in[40 : 40+r.size(in)])
			} else {
				target = string(r.data(in))
			}
			if mode&0xf000 != 0xa000 || target != n.Target {
				t.Fatalf("%s: symlink %q, want %q", p, target, n.Target)
			}
		case TypeChar:
			if mode&0xf000 != 0x2000 || binary.LittleEndian.Uint32(in[40:]) != n.Major<<8|n.Minor {
				t.Fatalf("%s: device", p)
			}
		case TypeDir:
			ents, order := r.dir(in)
			if order[0] != "." || order[1] != ".." || ents["."].ino != ino {
				t.Fatalf("%s: . and .. first: %v", p, order[:2])
			}
			subdirs := 0
			for name, c := range n.Children {
				e, ok := ents[name]
				if !ok {
					t.Fatalf("%s: %s missing", p, name)
				}
				if c.Type == TypeDir {
					subdirs++
					if pe, _ := r.dir(r.inode(e.ino)); pe[".."].ino != ino {
						t.Fatalf("%s/%s: .. is %d, want %d", p, name, pe[".."].ino, ino)
					}
				}
				if e.typ != ext2FileType(c.Type) {
					t.Fatalf("%s/%s: entry type %d", p, name, e.typ)
				}
				walk(path.Join(p, name), c, e.ino)
			}
			if len(ents) != len(n.Children)+2 {
				t.Fatalf("%s: %d entries, want %d", p, len(ents)-2, len(n.Children))
			}
			if links := int(binary.LittleEndian.Uint16(in[26:])); links != 2+subdirs {
				t.Fatalf("%s: %d links, want %d", p, links, 2+subdirs)
			}
		}
	}
	walk("/", tr.Root, ext2RootIno)
}

// fsck runs e2fsck -fn on the image when the host has it.
func fsck(t *testing.T, p string) {
	t.Helper()
	bin, err := exec.LookPath("e2fsck")
	if err != nil {
		for _, c := range []string{"/sbin/e2fsck", "/usr/sbin/e2fsck"} {
			if _, err := os.Stat(c); err == nil {
				bin = c
			}
		}
	}
	if bin == "" {
		t.Log("e2fsck not found: skipping the fsck check")
		return
	}
	out, err := exec.Command(bin, "-fn", p).CombinedOutput()
	if err != nil {
		t.Fatalf("e2fsck -fn: %v\n%s", err, out)
	}
}

func writeImage(t *testing.T, tr *Tree, o Ext2Options) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "img.ext2")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := WriteExt2(f, tr, o); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExt2SmallTree(t *testing.T) {
	tr := NewTree()
	tr.Root.Mtime = 1700000000
	mk := func(p string, n *Node) {
		parent := tr.Lookup(path.Dir(p))
		parent.Children[path.Base(p)] = n
	}
	mk("/etc", &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}, Mtime: 1})
	mk("/etc/empty", &Node{Type: TypeReg, Perm: 0o600, UID: 70000, GID: 70001})
	mk("/etc/small", &Node{Type: TypeReg, Perm: 0o644, Data: []byte("hello\n"), Mtime: 1700000001})
	exact := &Node{Type: TypeReg, Perm: 0o4755, Data: bytes.Repeat([]byte{7}, ext2BlockSize)}
	mk("/etc/exact", exact)
	mk("/etc/exact-link", exact)
	mk("/etc/fast", &Node{Type: TypeSymlink, Perm: 0o777, Target: "small"})
	mk("/etc/slow", &Node{Type: TypeSymlink, Perm: 0o777, Target: strings.Repeat("long/", 30) + "target"})
	mk("/etc/edge", &Node{Type: TypeSymlink, Perm: 0o777, Target: strings.Repeat("x", 59)})
	mk("/null", &Node{Type: TypeChar, Perm: 0o666, Major: 1, Minor: 3})
	mk("/tmp", &Node{Type: TypeDir, Perm: 0o1777, Children: map[string]*Node{}})
	p := writeImage(t, tr, Ext2Options{Label: "aoc", Time: 1700000000})
	r := openExt2(t, p)
	r.compare(t, tr)
	fsck(t, p)
	if ln := r.inode(ext2RootIno); binary.LittleEndian.Uint16(ln[26:]) != 5 { // ., .., etc, tmp, lost+found
		t.Fatalf("root links %d", binary.LittleEndian.Uint16(ln[26:]))
	}
}

// Big files through single and double indirect blocks, a directory of
// thousands of entries over many blocks, deep paths, and enough of it to
// span several block groups.
func TestExt2LargeTree(t *testing.T) {
	if testing.Short() {
		t.Skip("large image")
	}
	rng := rand.New(rand.NewSource(1))
	random := func(n int) []byte {
		b := make([]byte, n)
		rng.Read(b)
		return b
	}
	tr := NewTree()
	big := &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}}
	tr.Root.Children["big"] = big
	for _, n := range []int{12*ext2BlockSize + 1, (12+1024)*ext2BlockSize + 5, (12+1024+3*1024)*ext2BlockSize + 100} {
		big.Children[fmt.Sprintf("f%d", n)] = &Node{Type: TypeReg, Perm: 0o644, Data: random(n)}
	}
	many := &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}}
	tr.Root.Children["many"] = many
	for i := 0; i < 15000; i++ {
		many.Children[fmt.Sprintf("file-with-a-longer-name-%05d.go", i)] = &Node{Type: TypeReg, Perm: 0o644, Data: random(rng.Intn(2 * ext2BlockSize))}
	}
	for i := 0; i < 300; i++ {
		many.Children[fmt.Sprintf("d%03d", i)] = &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{
			"x": {Type: TypeSymlink, Perm: 0o777, Target: "../file-with-a-longer-name-00001.go"},
		}}
	}
	// Spread over block groups (128 MiB each): about 160 MB of data.
	fill := &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}}
	tr.Root.Children["fill"] = fill
	chunk := random(40 << 20)
	for i := 0; i < 4; i++ {
		fill.Children[fmt.Sprint(i)] = &Node{Type: TypeReg, Perm: 0o644, Data: chunk}
	}
	p := writeImage(t, tr, Ext2Options{Label: "aoc"})
	r := openExt2(t, p)
	if fi, _ := os.Stat(p); fi.Size() < 160<<20 {
		t.Fatalf("image of %d bytes", fi.Size())
	}
	r.compare(t, tr)
	fsck(t, p)
}

// A writable image of a given size: an empty tree, free blocks and inodes
// counted right (e2fsck checks them), sparse on disk.
func TestExt2EmptyWritable(t *testing.T) {
	tr := NewTree()
	p := writeImage(t, tr, Ext2Options{Label: "aoc-cache", MinBytes: 600 << 20, InodeRatio: 16384})
	r := openExt2(t, p)
	r.compare(t, tr)
	fsck(t, p)
	sb := r.sb
	if free := binary.LittleEndian.Uint32(sb[16:]); free < (600<<20)/16384-20 {
		t.Fatalf("free inodes %d", free)
	}
}

func TestHasSuper(t *testing.T) {
	var got []int
	for g := 0; g < 130; g++ {
		if hasSuper(g) {
			got = append(got, g)
		}
	}
	if fmt.Sprint(got) != "[0 1 3 5 7 9 25 27 49 81 125]" {
		t.Fatal(got)
	}
}

func TestIndirectFor(t *testing.T) {
	for _, c := range [][2]int{{0, 0}, {12, 0}, {13, 1}, {12 + 1024, 1}, {12 + 1025, 3}, {12 + 1024 + 2048, 4}, {12 + 1024 + 1024*1024, 1 + 1 + 1024}, {12 + 1024 + 1024*1024 + 1, 1 + 1 + 1024 + 3}} {
		if got := indirectFor(c[0]); got != c[1] {
			t.Errorf("indirectFor(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}
