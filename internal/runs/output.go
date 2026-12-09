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

// OutputMax is the default bound of a recording (profile output_cap):
// past it, output is only counted. Enough for logs and a few thousand
// redrawn screens; a solution that animates a large grid needs more, hence
// the setting.
const OutputMax = 16 << 20

// OutputCapMiB bounds the setting (profile output_cap, aoc run
// -output-cap), in MiB. The ceiling is what one stream may send (the
// executors' 256 MiB per stream); the dashboard reads a recording in
// pages, so its size no longer has to fit a browser tab.
const (
	OutputCapMinMiB = 1
	OutputCapMaxMiB = 256
)

// CheckOutputCap validates a cap in MiB (the setting, the flag).
func CheckOutputCap(mib int) error {
	if mib < OutputCapMinMiB || mib > OutputCapMaxMiB {
		return fmt.Errorf("MiB from %d to %d (default %d)", OutputCapMinMiB, OutputCapMaxMiB, OutputMax>>20)
	}
	return nil
}

// OutputCap is the profile's cap in bytes: the default when unset, and a
// hand-edited value out of range is brought into it rather than failing
// every run.
func OutputCap(mib int) int {
	if mib == 0 {
		return OutputMax
	}
	return min(max(mib, OutputCapMinMiB), OutputCapMaxMiB) << 20
}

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
	Stream string `json:"stream"` // out | err | build | cut (the cap was reached; nothing after it) | trim (pruned: output left out here, Data says how much)
	Data   string `json:"data"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "run-output",
		Path:     "runs/<year>/d<DD>/<run id>.out.jsonl",
		Encoding: "JSON Lines",
		Schema:   OutputSchema,
		Doc: "What a run printed, as it printed it: a header line, then one [at_ns, stream, data] array per write (stream out, err or build; " +
			"at_ns since the phase started), so logs can be read and redrawn screens replayed. At most 16 MiB of output per run by default " +
			"(profile output_cap, aoc run -output-cap: 1 to 256 MiB): a [at_ns, \"cut\", \"\"] line marks where recording stopped. " +
			"Past the newest 50 recordings of a year (aoc runs prune, and the daemon hourly) a recording that is not its part's latest run or latest correct run keeps its first and last 1 MiB of output, with a [at_ns, \"trim\", \"… N bytes trimmed (…) …\"] line between them. " +
			"Benchmark runs are never recorded.",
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
	max      int // bytes of output kept
	n        int
	cut      bool
	err      error
	// Counted whether kept or not: what printing cost.
	counts map[string]int64
	cutAt  time.Duration
}

// NewRecorder returns a recorder for a run that keeps up to max bytes of
// output (0: OutputMax).
func NewRecorder(root string, year, day int, id string, limit int) *Recorder {
	if limit <= 0 {
		limit = OutputMax
	}
	return &Recorder{path: OutputPath(root, year, day, id), id: id, max: limit, counts: map[string]int64{}}
}

// Write records one chunk; past the cap it only counts it.
func (r *Recorder) Write(stream string, at time.Duration, p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counts[stream] += int64(len(p))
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
	if room := r.max - r.n; len(p) > room {
		p, r.cut = p[:max(room, 0)], true
	}
	if len(p) > 0 {
		line, _ := json.Marshal([]any{int64(at), stream, strings.ToValidUTF8(string(p), "�")})
		r.w.Write(append(line, '\n'))
		r.n += len(p)
	}
	if r.cut {
		r.cutAt = at
		line, _ := json.Marshal([]any{int64(at), "cut", ""})
		r.w.Write(append(line, '\n'))
	}
}

// Printed is what was written to the recorder, kept or not; nil when
// nothing was.
func (r *Recorder) Printed() *OutputCost {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := &OutputCost{Out: r.counts[StreamOut], Err: r.counts[StreamErr], Build: r.counts[StreamBuild]}
	if r.cut {
		at := int64(r.cutAt)
		p.CutAtNS, p.Cap = &at, int64(r.max)
	}
	if p.Total() == 0 {
		return nil
	}
	return p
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
