package vmimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// FormatVersion changes when the builder lays out images differently, so
// images are rebuilt even though their inputs did not change. 2: the guest
// agent is no longer in the image (it boots from its own disk).
const FormatVersion = 2

// ImageKey identifies an image by everything it is built from: the recipe,
// the host's CA bundle (its sha256, CAHash) and the builder's format. The
// guest agent is not part of it, so an aoc update rebuilds nothing.
func ImageKey(recipeHash, caHash string) string {
	h := sha256.New()
	fmt.Fprintf(h, "aoc-vm-image %d\nrecipe %s\nca %s\n", FormatVersion, recipeHash, caHash)
	return hex.EncodeToString(h.Sum(nil))
}

// CAHash identifies a CA bundle.
func CAHash(ca []byte) string { return sum256(ca) }

func sum256(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// BuildOptions configure Build.
type BuildOptions struct {
	Cache  *Cache
	Recipe Recipe
	CA     []byte // the host's CA bundle (HostCABundle)
	Out    string // image file to write (via a temporary file next to it)
	Log    io.Writer
}

// Build makes one executor image: downloads (cached, verified), the base
// layers and tarballs merged in memory, aoc's files injected, then ext2.
// It returns the image key.
func Build(ctx context.Context, o BuildOptions) (string, error) {
	r := o.Recipe
	log := o.Log
	if log == nil {
		log = io.Discard
	}
	key := ImageKey(r.Hash(), CAHash(o.CA))
	t := NewTree()
	for i, d := range r.Download {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		switch d.Kind {
		case KindOCI:
			layers, err := o.Cache.BaseLayers(ctx, d)
			if err != nil {
				return "", err
			}
			for _, l := range layers {
				if err := t.ApplyFile(l.Path, l.Gzip, ApplyOptions{Whiteouts: true}); err != nil {
					return "", fmt.Errorf("%s: layer %s: %w", d.URL, filepath.Base(l.Path), err)
				}
			}
		case KindTarGz:
			p, err := o.Cache.Get(ctx, d.URL, d.SHA256)
			if err != nil {
				return "", err
			}
			if err := t.ApplyFile(p, true, ApplyOptions{To: d.To, Strip: d.Strip}); err != nil {
				return "", fmt.Errorf("%s: %w", d.URL, err)
			}
		case KindDeb:
			p, err := o.Cache.Get(ctx, d.URL, d.SHA256)
			if err != nil {
				return "", err
			}
			if err := t.ApplyDeb(p); err != nil {
				return "", fmt.Errorf("%s: %w", d.URL, err)
			}
		default:
			return "", fmt.Errorf("download %d: unknown kind %q", i+1, d.Kind)
		}
	}
	if err := Inject(t, r, o.CA); err != nil {
		return "", err
	}
	fmt.Fprintf(log, "image %s: writing ext2\n", r.Name)
	if err := os.MkdirAll(filepath.Dir(o.Out), 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(o.Out), ".image-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name()) // a no-op once renamed
	var uuid [16]byte
	k, _ := hex.DecodeString(key)
	copy(uuid[:], k)
	uuid[6] = uuid[6]&0x0f | 0x40 // a version 4 UUID, from the key: equal inputs, equal images
	uuid[8] = uuid[8]&0x3f | 0x80
	err = WriteExt2(f, t, Ext2Options{Label: "aoc", UUID: uuid, Time: buildTime})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), o.Out)
	}
	if err != nil {
		return "", fmt.Errorf("image %s: %w", r.Name, err)
	}
	return key, nil
}

// buildTime stamps the superblocks: fixed, so equal inputs give equal images.
var buildTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

// WriteEmpty writes an empty writable ext2 image of size bytes (the build
// VMs' dependency cache), sparse on disk.
func WriteEmpty(out, label string, size int64) error {
	f, err := os.CreateTemp(filepath.Dir(out), ".image-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var uuid [16]byte
	h := sha256.Sum256([]byte(fmt.Sprintf("aoc-empty-image %s %d", label, size)))
	copy(uuid[:], h[:])
	uuid[6] = uuid[6]&0x0f | 0x40
	uuid[8] = uuid[8]&0x3f | 0x80
	err = WriteExt2(f, NewTree(), Ext2Options{Label: label, UUID: uuid, Time: buildTime, MinBytes: size, InodeRatio: 16384})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), out)
	}
	return err
}

// AgentDiskLabel names the guest agent's boot disk; the agent finds the
// executor image ("aoc") and the cache ("aoc-cache") by their labels.
const AgentDiskLabel = "aoc-agent"

// WriteAgentDisk writes the guest agent's boot disk: a small read-only
// ext2 with /aoc/agent (the kernel's init) and the directories it mounts
// before it switches to the executor image as its root.
func WriteAgentDisk(out string, agentBin []byte) error {
	if len(agentBin) == 0 {
		return errors.New("no agent binary")
	}
	t := NewTree()
	if err := t.Put("/aoc/agent", 0o755, agentBin); err != nil {
		return err
	}
	for _, d := range []string{"/dev", "/image"} {
		if err := t.Mkdir(d, 0o755); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(out), ".image-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.Sum256(agentBin)
	var uuid [16]byte
	copy(uuid[:], h[:])
	uuid[6] = uuid[6]&0x0f | 0x40
	uuid[8] = uuid[8]&0x3f | 0x80
	err = WriteExt2(f, t, Ext2Options{Label: AgentDiskLabel, UUID: uuid, Time: buildTime})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), out)
	}
	return err
}
