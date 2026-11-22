package runs

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// OutputSchema is the current output-recording schema.
const OutputSchema = 1

// OutputMax bounds a recording: past it, output is only counted.
const OutputMax = 4 << 20

// Output stream names in recordings.
const (
	StreamOut   = "out"   // the solution's stdout
	StreamErr   = "err"   // its stderr
	StreamBuild = "build" // the build's output (stdout and stderr), before the run
)

// OutputHeader is the first line of a recording.
type OutputHeader struct {
	Schema int    `json:"schema" doc:"format version"`
	Run    string `json:"run" doc:"the run's id (runs log)"`
}

// Chunk is one piece of recorded output. On disk it is a JSON array
// [at_ns, stream, data] per line, after the header.
type Chunk struct {
	AtNS   int64  `json:"at_ns"`  // since the phase started
	Stream string `json:"stream"` // out | err | build | cut (the cap was reached; nothing after it)
	Data   string `json:"data"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "run-output",
		Path:     "runs/<year>/d<DD>/<run id>.out.jsonl",
		Encoding: "JSON Lines",
		Schema:   OutputSchema,
		Doc: "What a run printed, as it printed it: a header line, then one [at_ns, stream, data] array per write (stream out, err or build; " +
			"at_ns since the phase started), so logs can be read and redrawn screens replayed. At most 4 MiB per run: a [at_ns, \"cut\", \"\"] line " +
			"marks where recording stopped. Benchmark runs are never recorded.",
		Example: OutputHeader{},
	})
}

// OutputPath is where a run's recording lives.
func OutputPath(root string, year, day int, id string) string {
	return filepath.Join(root, "runs", fmt.Sprint(year), fmt.Sprintf("d%02d", day), id+".out.jsonl")
}

// FilesDir is where a run's AOC_OUT files are kept.
func FilesDir(root string, year, day int, id string) string {
	return filepath.Join(root, "runs", fmt.Sprint(year), fmt.Sprintf("d%02d", day), id+".files")
}

// Recorder writes one run's recording. The file is created on the first
// output, so runs that print nothing leave nothing.
type Recorder struct {
	path, id string
	mu       sync.Mutex
	f        *os.File
	w        *bufio.Writer
	n        int
	cut      bool
	err      error
}

// NewRecorder returns a recorder for a run.
func NewRecorder(root string, year, day int, id string) *Recorder {
	return &Recorder{path: OutputPath(root, year, day, id), id: id}
}

// Write records one chunk.
func (r *Recorder) Write(stream string, at time.Duration, p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil || r.cut || len(p) == 0 {
		return
	}
	if r.f == nil {
		if r.err = os.MkdirAll(filepath.Dir(r.path), 0o700); r.err != nil {
			return
		}
		if r.f, r.err = os.OpenFile(r.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); r.err != nil {
			return
		}
		r.w = bufio.NewWriterSize(r.f, 64<<10)
		h, _ := json.Marshal(OutputHeader{Schema: OutputSchema, Run: r.id})
		r.w.Write(append(h, '\n'))
	}
	if room := OutputMax - r.n; len(p) > room {
		p, r.cut = p[:max(room, 0)], true
	}
	if len(p) > 0 {
		line, _ := json.Marshal([]any{int64(at), stream, strings.ToValidUTF8(string(p), "�")})
		r.w.Write(append(line, '\n'))
		r.n += len(p)
	}
	if r.cut {
		line, _ := json.Marshal([]any{int64(at), "cut", ""})
		r.w.Write(append(line, '\n'))
	}
}

// Close finishes the recording and reports whether there is one.
func (r *Recorder) Close() (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return false, r.err
	}
	err := errors.Join(r.err, r.w.Flush(), r.f.Close())
	r.f = nil
	return err == nil, err
}

// ReadOutput reads a run's recording (none: an empty list).
func ReadOutput(root string, year, day int, id string) ([]Chunk, error) {
	b, err := os.ReadFile(OutputPath(root, year, day, id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	var h OutputHeader
	if err := json.Unmarshal([]byte(lines[0]), &h); err != nil {
		return nil, fmt.Errorf("output recording: %w", err)
	}
	if err := store.CheckSchema(OutputPath(root, year, day, id), h.Schema, OutputSchema); err != nil {
		return nil, err
	}
	var out []Chunk
	for _, l := range lines[1:] {
		var a []json.RawMessage
		if json.Unmarshal([]byte(l), &a) != nil || len(a) != 3 {
			continue // a torn last line
		}
		var c Chunk
		if json.Unmarshal(a[0], &c.AtNS) != nil || json.Unmarshal(a[1], &c.Stream) != nil || json.Unmarshal(a[2], &c.Data) != nil {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}
