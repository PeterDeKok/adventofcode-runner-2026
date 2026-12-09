// Package agent is the protocol between the host and the guest agent that
// runs as PID 1 in executor VMs, plus the agent's side of it (Serve).
//
// The transport is one byte stream (a virtio-serial port). It carries frames:
// a type byte, a big-endian uint32 length and the payload. Control messages
// are JSON; files travel as tar streams in data frames ended by an end frame.
// The host speaks first only after the agent's hello; every request gets
// exactly one reply (put: ok; get: a tar stream; exec: result; shutdown: ok).
// An exec with Stream set also sends output frames before its result.
package agent

import (
	"archive/tar"
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Version identifies the protocol; host and agent must agree.
const Version = 3

// Frame types.
const (
	FrameJSON byte = 1
	FrameData byte = 2
	FrameEnd  byte = 3
	// FrameOutput carries output of a streaming exec: one byte for the
	// stream (1 stdout, 2 stderr), the time since the process started as a
	// big-endian uint64 of nanoseconds, then the bytes.
	FrameOutput byte = 4
)

// StreamMax bounds how much of each stream a streaming exec sends; the
// rest is only counted (Result.OutputCut). It is also the default stdout
// limit (Exec.StdoutMax 0). Agents without CapStream256 stop at 16 MiB
// (StreamMaxOld) for both.
const StreamMax = 256 << 20

// StreamMaxOld is what agents from before CapStream256 send per stream
// and allow on stdout.
const StreamMaxOld = 16 << 20

// ResultStdoutMax is how much of stdout's end a Result carries: the result
// must fit one frame (base64 in JSON), and only the last line matters.
const ResultStdoutMax = 1 << 20

const (
	maxFrame = 4 << 20
	// MaxTree bounds a tar stream (a repo, an input, a build workspace).
	MaxTree = 1 << 30
)

// Msg is a control message. Exactly one payload field matches Kind.
type Msg struct {
	Kind   string  `json:"kind"` // hello put get exec result ok error shutdown
	Hello  *Hello  `json:"hello,omitempty"`
	Dir    string  `json:"dir,omitempty"` // put, get
	Exec   *Exec   `json:"exec,omitempty"`
	Result *Result `json:"result,omitempty"`
	Error  string  `json:"error,omitempty"`
}

// Hello is the agent's first message.
type Hello struct {
	Protocol int    `json:"protocol"`
	Kernel   string `json:"kernel"`
	CPUs     int    `json:"cpus"`
	MemoryKB int64  `json:"memory_kb"`
	Perf     bool   `json:"perf"`               // instruction counting works
	PerfErr  string `json:"perf_err,omitempty"` // why not
	// Caps are what the agent can do beyond its protocol version (Cap...).
	// A feature an older agent merely lacks is a capability, not a new
	// Version: the host checks for it and says plainly when it is missing,
	// instead of inferring it from what does not come back. Agents from
	// before capabilities send none.
	Caps []string `json:"caps,omitempty"`
	// Build is the aoc the agent was built from (version.Runner: "aoc
	// v1.2.0", "aoc 61984d0"); "" from agents before it.
	Build string `json:"build,omitempty"`
}

// Capabilities (Hello.Caps).
const (
	// CapReport: the agent honours Exec.Report (the timing harness's
	// report channel) and returns Result.Report.
	CapReport = "report"
	// CapStream256: the agent sends up to StreamMax (256 MiB) of each
	// stream and allows as much stdout by default, keeping only stdout's
	// end in memory; agents without it stop at StreamMaxOld.
	CapStream256 = "stream256"
)

// Caps are this agent's capabilities.
var Caps = []string{CapReport, CapStream256}

// StreamLimit is how much of each stream the agent sends, and its default
// stdout limit.
func (h Hello) StreamLimit() int {
	if h.Has(CapStream256) {
		return StreamMax
	}
	return StreamMaxOld
}

// Has reports whether the agent said it has capability c.
func (h Hello) Has(c string) bool {
	for _, x := range h.Caps {
		if x == c {
			return true
		}
	}
	return false
}

// BuildName is the agent's build for messages ("an older aoc" when it
// does not say).
func (h Hello) BuildName() string {
	if h.Build == "" {
		return "an older aoc"
	}
	return h.Build
}

// Exec runs one phase: a shell command in a fresh cgroup.
type Exec struct {
	Command   string   `json:"command"`
	Dir       string   `json:"dir"`
	Env       []string `json:"env"` // added to the image's environment
	TimeoutNS int64    `json:"timeout_ns"`
	StdoutMax int      `json:"stdout_max"`
	// Fresh runs in a fresh copy of Dir, after emptying the scratch
	// directories (/tmp, /dev/shm) and every file in the input directory but
	// input.txt: nothing an earlier run wrote is visible (benchmarks).
	Fresh bool `json:"fresh,omitempty"`
	// Stream sends stdout and stderr as output frames while the command
	// runs (never for benchmarks).
	Stream bool `json:"stream,omitempty"`
	// OutDir is created empty before the command (after Fresh) and named in
	// AOC_OUT: files the run makes for its author (images, pages, data);
	// the host fetches it afterwards. Never for benchmarks.
	OutDir string `json:"out_dir,omitempty"`
	// Report, when set, is the run's token for the timing harness's report
	// channel (package harness/report): the command gets a report file as
	// descriptor 3 and report.Env names it with the token; what it wrote
	// there comes back in Result.Report. Agents from before it ignore it,
	// and the host then has no solve time (the run is process-timed).
	Report string `json:"report,omitempty"`
}

// Result of an Exec. Metrics are nil when unavailable.
type Result struct {
	ExitCode       int    `json:"exit_code"`
	Err            string `json:"err,omitempty"` // the phase did not run or did not exit 0
	TimedOut       bool   `json:"timed_out,omitempty"`
	StdoutOverflow bool   `json:"stdout_overflow,omitempty"`
	Stdout         []byte `json:"stdout"`            // the last ResultStdoutMax bytes
	Stderr         []byte `json:"stderr"`            // tail
	WallNS         *int64 `json:"wall_ns,omitempty"` // the process, start to exit, measured in the guest
	UserNS         *int64 `json:"user_ns,omitempty"`
	SysNS          *int64 `json:"sys_ns,omitempty"`
	PeakMemory     *int64 `json:"peak_memory,omitempty"` // bytes, cgroup memory.peak
	Instructions   *int64 `json:"instructions,omitempty"`
	MetricsErr     string `json:"metrics_err,omitempty"`
	OutputCut      bool   `json:"output_cut,omitempty"` // a stream went past StreamMax; the rest was not sent
	Report         []byte `json:"report,omitempty"`     // Exec.Report: what the run wrote to its report file (at most report.Max bytes)
}

// Conn is one end of the stream.
type Conn struct {
	r  *bufio.Reader
	w  io.Writer
	mu sync.Mutex // writes
}

// NewConn wraps a stream.
func NewConn(rw io.ReadWriter) *Conn {
	return &Conn{r: bufio.NewReaderSize(rw, 64<<10), w: rw}
}

func (c *Conn) frame(t byte, p []byte) error {
	if len(p) > maxFrame {
		return fmt.Errorf("frame too large: %d", len(p))
	}
	var h [5]byte
	h[0] = t
	binary.BigEndian.PutUint32(h[1:], uint32(len(p)))
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.w.Write(append(h[:], p...)); err != nil {
		return err
	}
	return nil
}

func (c *Conn) next() (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(c.r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > maxFrame {
		return 0, nil, fmt.Errorf("frame too large: %d", n)
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(c.r, p); err != nil {
		return 0, nil, err
	}
	return h[0], p, nil
}

// Send writes a control message.
func (c *Conn) Send(m Msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.frame(FrameJSON, b)
}

// Recv reads a control message.
func (c *Conn) Recv() (Msg, error) {
	var m Msg
	t, p, err := c.next()
	if err != nil {
		return m, err
	}
	if t != FrameJSON {
		return m, fmt.Errorf("protocol: want a message, got frame type %d", t)
	}
	return m, json.Unmarshal(p, &m)
}

// SendOutput sends one output frame.
func (c *Conn) SendOutput(stream byte, at time.Duration, p []byte) error {
	b := make([]byte, 9+len(p))
	b[0] = stream
	binary.BigEndian.PutUint64(b[1:9], uint64(at))
	copy(b[9:], p)
	return c.frame(FrameOutput, b)
}

// RecvResult reads the reply to an exec, passing output frames that come
// before it to fn (which may be nil).
func (c *Conn) RecvResult(fn func(stream byte, at time.Duration, p []byte)) (Msg, error) {
	for {
		t, p, err := c.next()
		if err != nil {
			return Msg{}, err
		}
		switch t {
		case FrameOutput:
			if len(p) < 9 {
				return Msg{}, errors.New("protocol: short output frame")
			}
			if fn != nil {
				fn(p[0], time.Duration(binary.BigEndian.Uint64(p[1:9])), p[9:])
			}
		case FrameJSON:
			var m Msg
			return m, json.Unmarshal(p, &m)
		default:
			return Msg{}, fmt.Errorf("protocol: want a result, got frame type %d", t)
		}
	}
}

// dataWriter turns writes into data frames.
type dataWriter struct{ c *Conn }

func (d dataWriter) Write(p []byte) (int, error) {
	for off := 0; off < len(p); off += maxFrame {
		end := min(off+maxFrame, len(p))
		if err := d.c.frame(FrameData, p[off:end]); err != nil {
			return off, err
		}
	}
	return len(p), nil
}

// dataReader reads data frames until the end frame.
type dataReader struct {
	c    *Conn
	buf  []byte
	done bool
	n    int64
}

func (d *dataReader) Read(p []byte) (int, error) {
	for len(d.buf) == 0 {
		if d.done {
			return 0, io.EOF
		}
		t, b, err := d.c.next()
		if err != nil {
			return 0, err
		}
		switch t {
		case FrameData:
			d.buf = b
		case FrameEnd:
			d.done = true
		default:
			return 0, fmt.Errorf("protocol: want data, got frame type %d", t)
		}
	}
	n := copy(p, d.buf)
	d.buf = d.buf[n:]
	if d.n += int64(n); d.n > MaxTree {
		return n, errors.New("tar stream too large")
	}
	return n, nil
}

// drain consumes the rest of a stream so the connection stays in sync.
func (d *dataReader) drain() { io.Copy(io.Discard, d) }

// SendTree streams a tar written by fn, then the end frame.
func (c *Conn) SendTree(fn func(tw *tar.Writer) error) error {
	bw := bufio.NewWriterSize(dataWriter{c}, maxFrame)
	tw := tar.NewWriter(bw)
	if err := fn(tw); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return c.frame(FrameEnd, nil)
}

// RecvTree reads one tar stream and extracts it under dir.
func (c *Conn) RecvTree(dir string) error {
	d := &dataReader{c: c}
	defer d.drain()
	return Extract(tar.NewReader(d), dir)
}

// RecvTreeRaw returns one tar stream unparsed (the host keeps build
// workspaces as tar bytes to send into run VMs).
func (c *Conn) RecvTreeRaw(w io.Writer) error {
	d := &dataReader{c: c}
	defer d.drain()
	_, err := io.Copy(w, d)
	return err
}

// SendRaw streams prepared tar bytes.
func (c *Conn) SendRaw(r io.Reader) error {
	bw := bufio.NewWriterSize(dataWriter{c}, maxFrame)
	if _, err := io.Copy(bw, r); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return c.frame(FrameEnd, nil)
}

// Extract unpacks regular files, directories and symlinks under dir,
// refusing anything that would land outside it.
func Extract(tr *tar.Reader, dir string) error {
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean("/" + h.Name)
		if name == "/" {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fs.FileMode(h.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			t := h.Linkname
			res := path.Clean(path.Join(path.Dir(strings.TrimPrefix(name, "/")), t))
			if path.IsAbs(t) || res == ".." || strings.HasPrefix(res, "../") {
				return fmt.Errorf("refusing symlink %s -> %s", h.Name, t)
			}
			os.MkdirAll(filepath.Dir(dst), 0o755)
			if err := os.Symlink(t, dst); err != nil {
				return err
			}
		default:
			// devices, fifos, hard links: not part of a solution
		}
	}
}

// AddTree adds the files under root (relative names in files, or every file
// when files is nil) to tw.
func AddTree(tw *tar.Writer, root string, files []string) error {
	add := func(rel string) error {
		p := filepath.Join(root, rel)
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		h, err := tar.FileInfoHeader(st, "")
		if err != nil {
			return nil // sockets and the like: skip
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			if h.Linkname, err = os.Readlink(p); err != nil {
				return err
			}
		}
		h.Name = filepath.ToSlash(rel)
		h.Uname, h.Gname, h.Uid, h.Gid = "", "", 0, 0
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if st.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(tw, f)
			return err
		}
		return nil
	}
	if files != nil {
		for _, f := range files {
			if err := add(f); err != nil {
				return err
			}
		}
		return nil
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." {
			return nil
		}
		return add(rel)
	})
}
