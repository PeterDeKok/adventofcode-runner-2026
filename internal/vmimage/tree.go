package vmimage

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

// Node types.
const (
	TypeReg = iota
	TypeDir
	TypeSymlink
	TypeChar
	TypeBlock
	TypeFIFO
)

// Node is one inode of an image: names that are hard links share a Node.
type Node struct {
	Type         int
	Perm         uint32 // permission bits with setuid, setgid and sticky (07777)
	UID, GID     uint32
	Mtime        int64 // Unix seconds
	Data         []byte
	Target       string // symlink target
	Major, Minor uint32 // device numbers
	Children     map[string]*Node

	layer int // the apply that created it (whiteouts hide lower layers only)
}

// Tree is an image's file tree in memory, merged from tar streams in order.
type Tree struct {
	Root  *Node
	layer int
}

// NewTree returns a tree with an empty root directory (root-owned, 0755).
func NewTree() *Tree {
	return &Tree{Root: &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}}}
}

// ApplyOptions say how a tar stream maps into the tree.
type ApplyOptions struct {
	To        string // directory the entries go under ("" or "/" for the root)
	Strip     int    // leading path components dropped from every name
	Whiteouts bool   // OCI layer: .wh.NAME deletes NAME, .wh..wh..opq empties the directory
}

// ApplyFile applies a tar file, gunzipping it first when gz is set.
func (t *Tree) ApplyFile(p string, gz bool, o ApplyOptions) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if gz {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer zr.Close()
		r = zr
	}
	return t.Apply(r, o)
}

// Apply merges a tar stream into the tree: later entries replace earlier
// ones, directories keep their children and take the new metadata. Owner,
// mode and mtime come from the headers. Nothing goes to disk; /aoc is
// reserved for aoc and skipped.
func (t *Tree) Apply(r io.Reader, o ApplyOptions) error {
	t.layer++
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		p, ok := mapName(h.Name, o)
		if !ok {
			continue
		}
		if err := t.applyEntry(tr, h, p, o); err != nil {
			return fmt.Errorf("%s: %w", h.Name, err)
		}
	}
}

// mapName turns a tar name into an absolute image path: strip, then To.
func mapName(name string, o ApplyOptions) (string, bool) {
	p := strings.Trim(path.Clean("/"+name), "/")
	if o.Strip > 0 {
		parts := strings.Split(p, "/")
		if p == "" || len(parts) <= o.Strip {
			return "", false
		}
		p = strings.Join(parts[o.Strip:], "/")
	}
	p = path.Join("/", o.To, p)
	if p == "/aoc" || strings.HasPrefix(p, "/aoc/") {
		return "", false
	}
	return p, true
}

func (t *Tree) applyEntry(tr *tar.Reader, h *tar.Header, p string, o ApplyOptions) error {
	dir, base := path.Split(p)
	if o.Whiteouts && strings.HasPrefix(base, ".wh.") {
		parent, err := t.lookupDir(dir)
		if err != nil || parent == nil {
			return err // nothing below to hide
		}
		if base == ".wh..wh..opq" {
			for name, c := range parent.Children {
				if c.layer < t.layer {
					delete(parent.Children, name)
				}
			}
			return nil
		}
		if c, ok := parent.Children[strings.TrimPrefix(base, ".wh.")]; ok && c.layer < t.layer {
			delete(parent.Children, strings.TrimPrefix(base, ".wh."))
		}
		return nil
	}
	meta := Node{Perm: uint32(h.Mode) & 0o7777, UID: uint32(h.Uid), GID: uint32(h.Gid), Mtime: h.ModTime.Unix(), layer: t.layer}
	if p == "/" {
		if h.Typeflag == tar.TypeDir {
			t.Root.Perm, t.Root.UID, t.Root.GID, t.Root.Mtime = meta.Perm, meta.UID, meta.GID, meta.Mtime
		}
		return nil
	}
	parent, err := t.mkdirAll(dir)
	if err != nil {
		return err
	}
	var n *Node
	switch h.Typeflag {
	case tar.TypeDir:
		if old, ok := parent.Children[base]; ok && old.Type == TypeDir {
			old.Perm, old.UID, old.GID, old.Mtime, old.layer = meta.Perm, meta.UID, meta.GID, meta.Mtime, t.layer
			return nil
		}
		n = &meta
		n.Type, n.Children = TypeDir, map[string]*Node{}
	case tar.TypeReg, tar.TypeRegA, tar.TypeGNUSparse:
		n = &meta
		n.Type = TypeReg
		if h.Size < 0 || h.Size > MaxFile {
			return fmt.Errorf("file of %d bytes (at most %d)", h.Size, int64(MaxFile))
		}
		n.Data = make([]byte, h.Size)
		if _, err := io.ReadFull(tr, n.Data); err != nil {
			return err
		}
	case tar.TypeSymlink:
		n = &meta
		n.Type, n.Target = TypeSymlink, h.Linkname
		if h.Linkname == "" {
			return errors.New("symlink without a target")
		}
	case tar.TypeLink:
		tp, ok := mapName(h.Linkname, o)
		if !ok {
			return fmt.Errorf("hard link to %q, outside what is unpacked", h.Linkname)
		}
		tdir, tbase := path.Split(tp)
		tparent, err := t.lookupDir(tdir)
		if err != nil {
			return err
		}
		var target *Node
		if tparent != nil {
			target = tparent.Children[tbase]
		}
		if target == nil || target.Type == TypeDir {
			return fmt.Errorf("hard link to %q: no such file", h.Linkname)
		}
		parent.Children[base] = target
		return nil
	case tar.TypeChar, tar.TypeBlock:
		n = &meta
		n.Type, n.Major, n.Minor = TypeChar, uint32(h.Devmajor), uint32(h.Devminor)
		if h.Typeflag == tar.TypeBlock {
			n.Type = TypeBlock
		}
	case tar.TypeFifo:
		n = &meta
		n.Type = TypeFIFO
	case tar.TypeXGlobalHeader:
		return nil
	default:
		return fmt.Errorf("unsupported tar entry type %q", h.Typeflag)
	}
	parent.Children[base] = n
	return nil
}

// MaxFile bounds one file in an image (ext2 here addresses at most 4 GiB).
const MaxFile = 2 << 30

// maxLinks bounds symlinks followed while resolving one path.
const maxLinks = 40

// resolveDir walks to directory p, following symlinks in its components
// inside the tree (as a layer is applied under a root, never escaping it).
// With create, missing directories are made (root-owned, 0755); otherwise
// a missing one gives nil.
func (t *Tree) resolveDir(p string, create bool) (*Node, error) {
	links := 0
	var walk func(p string) (*Node, error)
	walk = func(p string) (*Node, error) {
		cur := t.Root
		curPath := "/"
		for _, name := range strings.Split(strings.Trim(path.Clean("/"+p), "/"), "/") {
			if name == "" {
				continue
			}
			next, ok := cur.Children[name]
			switch {
			case !ok && create:
				next = &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}, layer: t.layer}
				cur.Children[name] = next
			case !ok:
				return nil, nil
			case next.Type == TypeSymlink:
				if links++; links > maxLinks {
					return nil, fmt.Errorf("%s: too many levels of symbolic links", path.Join(curPath, name))
				}
				target := next.Target
				if !path.IsAbs(target) {
					target = path.Join(curPath, target)
				}
				var err error
				if next, err = walk(target); err != nil || next == nil {
					return next, err
				}
			case next.Type != TypeDir && create:
				// A file where a directory must be: the new entry replaces it
				// (as unpacking a layer over it does).
				next = &Node{Type: TypeDir, Perm: 0o755, Children: map[string]*Node{}, layer: t.layer}
				cur.Children[name] = next
			}
			if next.Type != TypeDir {
				return nil, fmt.Errorf("%s: not a directory", path.Join(curPath, name))
			}
			cur, curPath = next, path.Join(curPath, name)
		}
		return cur, nil
	}
	return walk(p)
}

func (t *Tree) mkdirAll(p string) (*Node, error)  { return t.resolveDir(p, true) }
func (t *Tree) lookupDir(p string) (*Node, error) { return t.resolveDir(p, false) }

// Lookup returns the node at p without following a symlink in its last
// component, or nil.
func (t *Tree) Lookup(p string) *Node {
	p = path.Clean("/" + p)
	if p == "/" {
		return t.Root
	}
	dir, base := path.Split(p)
	parent, err := t.lookupDir(dir)
	if err != nil || parent == nil {
		return nil
	}
	return parent.Children[base]
}

// Put adds or replaces a root-owned regular file, making its directories.
func (t *Tree) Put(p string, perm uint32, data []byte) error {
	dir, base := path.Split(path.Clean("/" + p))
	parent, err := t.mkdirAll(dir)
	if err != nil {
		return err
	}
	parent.Children[base] = &Node{Type: TypeReg, Perm: perm, Data: data, layer: t.layer}
	return nil
}

// Mkdir makes a root-owned directory (and its parents) unless one exists.
func (t *Tree) Mkdir(p string, perm uint32) error {
	dir, base := path.Split(path.Clean("/" + p))
	parent, err := t.mkdirAll(dir)
	if err != nil {
		return err
	}
	if old, ok := parent.Children[base]; ok && (old.Type == TypeDir || old.Type == TypeSymlink) {
		return nil
	}
	parent.Children[base] = &Node{Type: TypeDir, Perm: perm, Children: map[string]*Node{}, layer: t.layer}
	return nil
}

// Walk visits every name in the tree, parents before children and children
// in name order; a hard-linked node is visited once per name.
func (t *Tree) Walk(fn func(p string, n *Node) error) error {
	var walk func(p string, n *Node) error
	walk = func(p string, n *Node) error {
		if err := fn(p, n); err != nil {
			return err
		}
		if n.Type != TypeDir {
			return nil
		}
		for _, name := range SortedNames(n) {
			if err := walk(path.Join(p, name), n.Children[name]); err != nil {
				return err
			}
		}
		return nil
	}
	return walk("/", t.Root)
}

// SortedNames lists a directory's entries in name order.
func SortedNames(n *Node) []string {
	names := make([]string, 0, len(n.Children))
	for name := range n.Children {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
