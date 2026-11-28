package vmimage

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// A Debian package is an ar archive (debian-binary, control.tar.*,
// data.tar.*). aoc unpacks data.tar.* into the tree as dpkg would, without
// running maintainer scripts: fine for packages that need none (make).

// ApplyDeb applies a .deb's data.tar.* at the root of the tree.
func (t *Tree) ApplyDeb(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	name, data, err := debData(bufio.NewReader(f))
	if err != nil {
		return err
	}
	rc, err := decompress(name, data)
	if err != nil {
		return err
	}
	aerr := t.Apply(rc, ApplyOptions{})
	cerr := rc.Close()
	if aerr != nil {
		return aerr
	}
	return cerr
}

// debData finds the data.tar.* member of an ar archive and returns its name
// and a reader of exactly its bytes.
func debData(r io.Reader) (string, io.Reader, error) {
	magic := make([]byte, 8)
	if _, err := io.ReadFull(r, magic); err != nil || string(magic) != "!<arch>\n" {
		return "", nil, errors.New("not a Debian package (no ar header)")
	}
	hdr := make([]byte, 60)
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return "", nil, errors.New("Debian package without data.tar")
			}
			return "", nil, err
		}
		if string(hdr[58:60]) != "`\n" {
			return "", nil, errors.New("Debian package: bad ar member header")
		}
		name := strings.TrimSuffix(strings.TrimSpace(string(hdr[0:16])), "/")
		size, err := strconv.ParseInt(strings.TrimSpace(string(hdr[48:58])), 10, 64)
		if err != nil || size < 0 {
			return "", nil, errors.New("Debian package: bad ar member size")
		}
		if strings.HasPrefix(name, "data.tar") {
			return name, io.LimitReader(r, size), nil
		}
		if _, err := io.CopyN(io.Discard, r, size+size%2); err != nil { // members are 2-byte aligned
			return "", nil, err
		}
	}
}

// decompress reads a data.tar member by its name's suffix. xz goes through
// the host's xz program (no Go dependency; like the CA bundle, taken from
// the host); a Go decoder could replace it here alone.
func decompress(name string, r io.Reader) (io.ReadCloser, error) {
	switch {
	case name == "data.tar":
		return io.NopCloser(r), nil
	case strings.HasSuffix(name, ".gz"):
		return gzip.NewReader(r)
	case strings.HasSuffix(name, ".xz"):
		return xzReader(r)
	}
	return nil, fmt.Errorf("Debian package: %s is compressed in a way aoc does not read (gzip or xz)", name)
}

// xzBin is the host's xz program.
var xzBin = "xz"

func xzReader(r io.Reader) (io.ReadCloser, error) {
	bin, err := exec.LookPath(xzBin)
	if err != nil {
		return nil, fmt.Errorf("no xz program on this host (Debian packages in VM images are xz-compressed): install xz-utils")
	}
	cmd := exec.Command(bin, "-dc")
	cmd.Stdin = r
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &xzProc{cmd: cmd, out: out, stderr: &stderr}, nil
}

type xzProc struct {
	cmd    *exec.Cmd
	out    io.ReadCloser
	stderr *bytes.Buffer
}

func (x *xzProc) Read(p []byte) (int, error) { return x.out.Read(p) }

// Close reads what is left (so xz is never stuck writing) and reports how
// xz ended.
func (x *xzProc) Close() error {
	io.Copy(io.Discard, x.out)
	if err := x.cmd.Wait(); err != nil {
		return fmt.Errorf("xz -dc: %v: %s", err, strings.TrimSpace(x.stderr.String()))
	}
	return nil
}
