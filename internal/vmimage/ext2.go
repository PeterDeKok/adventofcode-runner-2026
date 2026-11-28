package vmimage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sort"
)

// An ext2 writer (revision 1, no journal): the guest kernel's ext4 driver
// mounts it as is, so the kernel config stays as it is. Features: filetype
// (directory entries carry the type), sparse_super (superblock backups in
// groups 0, 1 and powers of 3, 5, 7) and large_file. No htree directories,
// no extents, no extended attributes: plain block maps and linear
// directories, chosen for being simple to get right. The image is written
// in one pass into a sparse file: unused blocks stay holes.

const (
	ext2BlockSize  = 4096
	ext2InodeSize  = 256
	ext2ExtraISize = 32                // i_extra_isize: the fixed ext4 fields after the 128-byte base
	ext2BPG        = ext2BlockSize * 8 // blocks per group: one bitmap block
	ext2IPB        = ext2BlockSize / ext2InodeSize
	ext2FirstIno   = 11
	ext2RootIno    = 2
	ext2LinkMax    = 32000
	ext2Ptrs       = ext2BlockSize / 4 // block numbers per indirect block
	ext2Direct     = 12
)

// Ext2Options shape an image.
type Ext2Options struct {
	Label string   // volume name (at most 16 bytes)
	UUID  [16]byte // volume UUID; derive it from the content for reproducible images
	Time  int64    // superblock times (Unix seconds)
	// MinBytes makes the image at least this big (a writable image's size);
	// 0 sizes it to the tree.
	MinBytes int64
	// InodeRatio leaves one inode per this many bytes of image (free inodes
	// for a writable image); 0 gives just the tree's.
	InodeRatio int64
}

type ext2Inode struct {
	n     *Node
	ino   uint32
	links int
	data  []byte // file content, directory blocks or a slow symlink's target
	// filled by layout
	blocks   []uint32 // data blocks, logical order
	indirect [3]uint32
	meta     int // indirect blocks
}

type ext2Group struct {
	start, end uint32 // blocks [start, end)
	super      bool
	bbitmap    uint32
	ibitmap    uint32
	itable     uint32
	dataStart  uint32
	used       []byte // block bitmap
	freeBlocks int
	freeInodes int
	dirs       int
}

// WriteExt2 writes t as an ext2 image into f, replacing its content.
func WriteExt2(f *os.File, t *Tree, o Ext2Options) error {
	if len(o.Label) > 16 {
		return fmt.Errorf("ext2 label %q: longer than 16 bytes", o.Label)
	}
	if t.Root == nil || t.Root.Type != TypeDir {
		return errors.New("ext2: the root is not a directory")
	}
	if t.Root.Children["lost+found"] == nil {
		t.Root.Children["lost+found"] = &Node{Type: TypeDir, Perm: 0o700, Children: map[string]*Node{}}
	}

	// Inode numbers: the root is 2, lost+found the first ordinary one (as
	// mke2fs makes it), then everything in walk order; hard links share one.
	inodes := []*ext2Inode{}
	byNode := map[*Node]*ext2Inode{}
	add := func(n *Node, ino uint32) *ext2Inode {
		in := &ext2Inode{n: n, ino: ino}
		byNode[n] = in
		inodes = append(inodes, in)
		return in
	}
	add(t.Root, ext2RootIno)
	add(t.Root.Children["lost+found"], ext2FirstIno)
	next := uint32(ext2FirstIno + 1)
	err := t.Walk(func(p string, n *Node) error {
		in, ok := byNode[n]
		if !ok {
			in = add(n, next)
			next++
		} else if n.Type == TypeDir && p != "/" && p != "/lost+found" {
			return fmt.Errorf("ext2: %s: a directory with two names", p)
		}
		if n.Type != TypeDir {
			in.links++
		}
		return nil
	})
	if err != nil {
		return err
	}
	ninodes := next - 1
	for _, in := range inodes {
		n := in.n
		switch n.Type {
		case TypeDir:
			in.links = 2
			for _, c := range n.Children {
				if c.Type == TypeDir {
					in.links++
				}
			}
			if in.links > ext2LinkMax {
				return fmt.Errorf("ext2: a directory with more than %d subdirectories", ext2LinkMax-2)
			}
		case TypeReg:
			if int64(len(n.Data)) > MaxFile {
				return fmt.Errorf("ext2: a file of %d bytes", len(n.Data))
			}
			in.data = n.Data
		case TypeSymlink:
			if len(n.Target) >= 60 {
				in.data = []byte(n.Target)
			}
			if len(n.Target) > ext2BlockSize-1 {
				return fmt.Errorf("ext2: symlink target of %d bytes", len(n.Target))
			}
		}
		if in.links > 65000 {
			return errors.New("ext2: more than 65000 hard links to one file")
		}
	}
	// Directory contents need every inode number: build them now.
	var dirErr error
	t.Walk(func(p string, n *Node) error {
		if n.Type != TypeDir || dirErr != nil {
			return nil
		}
		in := byNode[n]
		parentIno := uint32(ext2RootIno)
		if p != "/" {
			parentIno = byNode[t.Lookup(pathDir(p))].ino
		}
		in.data, dirErr = ext2Dir(n, in.ino, parentIno, byNode)
		return nil
	})
	if dirErr != nil {
		return dirErr
	}

	// Size: data blocks and their indirect blocks, then as few groups as
	// hold them with their metadata.
	var needData int64
	for _, in := range inodes {
		nb := blocksFor(len(in.data))
		in.meta = indirectFor(nb)
		needData += int64(nb + in.meta)
	}
	minBlocks := (o.MinBytes + ext2BlockSize - 1) / ext2BlockSize
	var (
		groups      int
		ipg, itb    int
		gdtBlocks   int
		totalBlocks int64
	)
	for groups = 1; ; groups++ {
		wantInodes := int64(ninodes)
		if o.InodeRatio > 0 {
			size := max(minBlocks, needData) * ext2BlockSize
			wantInodes = max(wantInodes, size/o.InodeRatio)
		}
		ipg = int((wantInodes + int64(groups) - 1) / int64(groups))
		ipg = (ipg + ext2IPB - 1) / ext2IPB * ext2IPB
		if ipg > ext2BPG {
			continue
		}
		itb = ipg * ext2InodeSize / ext2BlockSize
		gdtBlocks = (groups*32 + ext2BlockSize - 1) / ext2BlockSize
		overhead := func(g int) int64 {
			o := int64(2 + itb)
			if hasSuper(g) {
				o += int64(1 + gdtBlocks)
			}
			return o
		}
		var total int64
		for g := 0; g < groups; g++ {
			total += overhead(g)
		}
		totalBlocks = max(minBlocks, needData+total)
		if totalBlocks > int64(groups)*ext2BPG {
			continue
		}
		if last := totalBlocks - int64(groups-1)*ext2BPG; last < overhead(groups-1)+1 {
			totalBlocks = int64(groups-1)*ext2BPG + overhead(groups-1) + 1
		}
		break
	}
	if totalBlocks >= 1<<32 {
		return errors.New("ext2: image too large")
	}

	gs := make([]*ext2Group, groups)
	for g := range gs {
		gr := &ext2Group{start: uint32(g * ext2BPG), super: hasSuper(g)}
		gr.end = uint32(min(int64(g+1)*ext2BPG, totalBlocks))
		b := gr.start
		if gr.super {
			b += uint32(1 + gdtBlocks)
		}
		gr.bbitmap, gr.ibitmap, gr.itable = b, b+1, b+2
		gr.dataStart = b + 2 + uint32(itb)
		gr.used = make([]byte, ext2BlockSize)
		for i := gr.start; i < gr.dataStart; i++ {
			setBit(gr.used, int(i-gr.start))
		}
		for i := int(gr.end - gr.start); i < ext2BPG; i++ {
			setBit(gr.used, i) // past the end of the last group
		}
		gs[g] = gr
	}

	// Allocate: first fit, in inode order, so a file's blocks are mostly
	// contiguous.
	g, cur := 0, gs[0].dataStart
	alloc := func() uint32 {
		for cur >= gs[g].end {
			g++
			cur = gs[g].dataStart
		}
		b := cur
		setBit(gs[g].used, int(b-gs[g].start))
		cur++
		return b
	}
	sort.Slice(inodes, func(i, j int) bool { return inodes[i].ino < inodes[j].ino })
	for _, in := range inodes {
		nb := blocksFor(len(in.data))
		in.blocks = make([]uint32, nb)
		for i := range in.blocks {
			in.blocks[i] = alloc()
		}
	}

	if err := f.Truncate(0); err != nil {
		return err
	}
	if err := f.Truncate(totalBlocks * ext2BlockSize); err != nil {
		return err
	}
	w := &blockWriter{f: f}

	// Data, and indirect blocks after each file's data.
	for _, in := range inodes {
		for i := 0; i < len(in.blocks); {
			j := i + 1
			for j < len(in.blocks) && in.blocks[j] == in.blocks[j-1]+1 {
				j++
			}
			lo, hi := i*ext2BlockSize, min(j*ext2BlockSize, len(in.data))
			w.at(in.blocks[i], in.data[lo:hi])
			i = j
		}
		if err := writeIndirect(in, alloc, w); err != nil {
			return err
		}
	}

	// Inode tables and bitmaps.
	for _, gr := range gs {
		gr.freeInodes = ipg
	}
	inodeUsed := make([][]byte, groups)
	for i := range inodeUsed {
		inodeUsed[i] = make([]byte, ext2BlockSize)
		for b := ipg; b < ext2BlockSize*8; b++ {
			setBit(inodeUsed[i], b)
		}
	}
	markInode := func(ino uint32) {
		gi, idx := int((ino-1)/uint32(ipg)), int((ino-1)%uint32(ipg))
		setBit(inodeUsed[gi], idx)
		gs[gi].freeInodes--
	}
	for ino := uint32(1); ino < ext2FirstIno; ino++ {
		markInode(ino)
	}
	for _, in := range inodes {
		if in.ino != ext2RootIno {
			markInode(in.ino)
		}
		gi := int((in.ino - 1) / uint32(ipg))
		if in.n.Type == TypeDir {
			gs[gi].dirs++
		}
		raw := encodeInode(in)
		gr := gs[gi]
		off := int64(gr.itable)*ext2BlockSize + int64((in.ino-1)%uint32(ipg))*ext2InodeSize
		w.raw(off, raw)
	}
	var freeBlocks, freeInodes int
	for gi, gr := range gs {
		for i := 0; i < int(gr.end-gr.start); i++ {
			if gr.used[i/8]&(1<<(i%8)) == 0 {
				gr.freeBlocks++
			}
		}
		freeBlocks += gr.freeBlocks
		freeInodes += gr.freeInodes
		w.at(gr.bbitmap, gr.used)
		w.at(gr.ibitmap, inodeUsed[gi])
	}

	// Group descriptors and superblocks (the primary at byte 1024, backups at
	// the start of their groups, each naming its group).
	gdt := make([]byte, gdtBlocks*ext2BlockSize)
	for i, gr := range gs {
		d := gdt[i*32:]
		le32(d[0:], gr.bbitmap)
		le32(d[4:], gr.ibitmap)
		le32(d[8:], gr.itable)
		le16(d[12:], uint16(gr.freeBlocks))
		le16(d[14:], uint16(gr.freeInodes))
		le16(d[16:], uint16(gr.dirs))
	}
	for gi, gr := range gs {
		if !gr.super {
			continue
		}
		sb := make([]byte, 1024)
		le32(sb[0:], uint32(groups*ipg))
		le32(sb[4:], uint32(totalBlocks))
		le32(sb[12:], uint32(freeBlocks))
		le32(sb[16:], uint32(freeInodes))
		le32(sb[20:], 0)           // first data block (4 KiB blocks)
		le32(sb[24:], 2)           // log2(block size) - 10
		le32(sb[28:], 2)           // fragment size = block size
		le32(sb[32:], ext2BPG)     // blocks per group
		le32(sb[36:], ext2BPG)     // fragments per group
		le32(sb[40:], uint32(ipg)) // inodes per group
		le32(sb[48:], clampTime(o.Time))
		le16(sb[54:], 0xffff) // max mount count: never forced
		le16(sb[56:], 0xef53) // magic
		le16(sb[58:], 1)      // state: clean
		le16(sb[60:], 1)      // errors: continue
		le32(sb[64:], clampTime(o.Time))
		le32(sb[76:], 1) // revision 1 (dynamic)
		le32(sb[84:], ext2FirstIno)
		le16(sb[88:], ext2InodeSize)
		le16(sb[90:], uint16(gi))
		le32(sb[96:], 0x0002)         // incompat: filetype
		le32(sb[100:], 0x0001|0x0002) // ro_compat: sparse_super, large_file
		copy(sb[104:120], o.UUID[:])
		copy(sb[120:136], o.Label)
		le32(sb[264:], clampTime(o.Time)) // mkfs time
		le16(sb[348:], ext2ExtraISize)    // min extra isize
		le16(sb[350:], ext2ExtraISize)    // want extra isize
		off := int64(gr.start) * ext2BlockSize
		if gi == 0 {
			off = 1024
		}
		w.raw(off, sb)
		w.at(gr.start+1, gdt)
	}
	return w.err
}

func pathDir(p string) string {
	for i := len(p) - 1; i > 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "/"
}

// hasSuper: sparse_super keeps backups in groups 0, 1 and powers of 3, 5, 7.
func hasSuper(g int) bool {
	if g <= 1 {
		return true
	}
	for _, b := range []int{3, 5, 7} {
		n := b
		for n < g {
			n *= b
		}
		if n == g {
			return true
		}
	}
	return false
}

func blocksFor(size int) int { return (size + ext2BlockSize - 1) / ext2BlockSize }

// indirectFor counts the indirect blocks that map nb data blocks.
func indirectFor(nb int) int {
	n := nb - ext2Direct
	if n <= 0 {
		return 0
	}
	total := 1 // single
	if n -= ext2Ptrs; n <= 0 {
		return total
	}
	d := min(n, ext2Ptrs*ext2Ptrs)
	total += 1 + (d+ext2Ptrs-1)/ext2Ptrs // double
	if n -= d; n <= 0 {
		return total
	}
	// triple
	total += 1 + (n+ext2Ptrs*ext2Ptrs-1)/(ext2Ptrs*ext2Ptrs) + (n+ext2Ptrs-1)/ext2Ptrs
	return total
}

// writeIndirect allocates and writes the indirect blocks of in.
func writeIndirect(in *ext2Inode, alloc func() uint32, w *blockWriter) error {
	rest := in.blocks
	if len(rest) <= ext2Direct {
		return nil
	}
	rest = rest[ext2Direct:]
	used := 0
	// level writes one indirect block of the given depth mapping as much of
	// rest as fits, and returns its block number.
	var level func(depth int) uint32
	level = func(depth int) uint32 {
		b := alloc()
		used++
		buf := make([]byte, ext2BlockSize)
		for i := 0; i < ext2Ptrs && len(rest) > 0; i++ {
			var p uint32
			if depth == 1 {
				p, rest = rest[0], rest[1:]
			} else {
				p = level(depth - 1)
			}
			le32(buf[i*4:], p)
		}
		w.at(b, buf)
		return b
	}
	for d := 1; d <= 3 && len(rest) > 0; d++ {
		in.indirect[d-1] = level(d)
	}
	if len(rest) > 0 {
		return errors.New("ext2: file too large for a block map")
	}
	if used != in.meta {
		return fmt.Errorf("ext2: %d indirect blocks, sized for %d", used, in.meta)
	}
	return nil
}

// ext2Dir lays out a directory: ".", "..", then the entries by name, none
// crossing a block; the last entry of a block reaches its end.
func ext2Dir(n *Node, self, parent uint32, byNode map[*Node]*ext2Inode) ([]byte, error) {
	var out []byte
	block := make([]byte, 0, ext2BlockSize)
	lastOff := -1
	put := func(ino uint32, name string, typ byte) error {
		if len(name) == 0 || len(name) > 255 {
			return fmt.Errorf("ext2: entry name %q: 1 to 255 bytes", name)
		}
		size := (8 + len(name) + 3) &^ 3
		if len(block)+size > ext2BlockSize {
			le16(block[lastOff+4:], uint16(ext2BlockSize-lastOff))
			out = append(out, block[:ext2BlockSize]...)
			block, lastOff = block[:0], -1
		}
		e := make([]byte, size)
		le32(e[0:], ino)
		le16(e[4:], uint16(size))
		e[6] = byte(len(name))
		e[7] = typ
		copy(e[8:], name)
		lastOff = len(block)
		block = append(block, e...)
		return nil
	}
	put(self, ".", 2)
	put(parent, "..", 2)
	for _, name := range SortedNames(n) {
		c := n.Children[name]
		if err := put(byNode[c].ino, name, ext2FileType(c.Type)); err != nil {
			return nil, err
		}
	}
	le16(block[lastOff+4:], uint16(ext2BlockSize-lastOff))
	block = block[:ext2BlockSize]
	return append(out, block...), nil
}

func ext2FileType(t int) byte {
	switch t {
	case TypeReg:
		return 1
	case TypeDir:
		return 2
	case TypeChar:
		return 3
	case TypeBlock:
		return 4
	case TypeFIFO:
		return 5
	case TypeSymlink:
		return 7
	}
	return 0
}

func encodeInode(in *ext2Inode) []byte {
	n := in.n
	b := make([]byte, ext2InodeSize)
	var typ uint16
	switch n.Type {
	case TypeReg:
		typ = 0x8000
	case TypeDir:
		typ = 0x4000
	case TypeSymlink:
		typ = 0xa000
	case TypeChar:
		typ = 0x2000
	case TypeBlock:
		typ = 0x6000
	case TypeFIFO:
		typ = 0x1000
	}
	size := uint64(len(in.data))
	if n.Type == TypeSymlink {
		size = uint64(len(n.Target))
	}
	t := clampTime(n.Mtime)
	le16(b[0:], typ|uint16(n.Perm&0o7777))
	le16(b[2:], uint16(n.UID))
	le32(b[4:], uint32(size))
	le32(b[8:], t)  // atime
	le32(b[12:], t) // ctime
	le32(b[16:], t) // mtime
	le16(b[24:], uint16(n.GID))
	le16(b[26:], uint16(in.links))
	le32(b[28:], uint32((len(in.blocks)+in.meta)*(ext2BlockSize/512)))
	switch {
	case n.Type == TypeSymlink && len(in.data) == 0:
		copy(b[40:100], n.Target) // fast symlink: the target in i_block
	case n.Type == TypeChar || n.Type == TypeBlock:
		if n.Major < 256 && n.Minor < 256 {
			le32(b[40:], n.Major<<8|n.Minor)
		} else {
			le32(b[44:], n.Minor&0xff|n.Major<<8|(n.Minor&^0xff)<<12)
		}
	default:
		for i := 0; i < ext2Direct && i < len(in.blocks); i++ {
			le32(b[40+4*i:], in.blocks[i])
		}
		for i, p := range in.indirect {
			le32(b[40+4*(ext2Direct+i):], p)
		}
	}
	le32(b[108:], uint32(size>>32))
	le16(b[120:], uint16(n.UID>>16))
	le16(b[122:], uint16(n.GID>>16))
	le16(b[128:], ext2ExtraISize)
	return b
}

func clampTime(t int64) uint32 {
	if t < 0 {
		return 0
	}
	if t > 0xffffffff {
		return 0xffffffff
	}
	return uint32(t)
}

func setBit(b []byte, i int)  { b[i/8] |= 1 << (i % 8) }
func le16(b []byte, v uint16) { binary.LittleEndian.PutUint16(b, v) }
func le32(b []byte, v uint32) { binary.LittleEndian.PutUint32(b, v) }

// blockWriter writes at block or byte offsets, keeping the first error.
type blockWriter struct {
	f   *os.File
	err error
}

func (w *blockWriter) at(block uint32, b []byte) { w.raw(int64(block)*ext2BlockSize, b) }

func (w *blockWriter) raw(off int64, b []byte) {
	if w.err == nil {
		_, w.err = w.f.WriteAt(b, off)
	}
}
