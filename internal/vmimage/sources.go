package vmimage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// Recipes come from three places: built into aoc, the signed executors.toml
// of the latest release (so a pin can move without a new binary), and the
// user's own local file. Resolve picks one recipe per executor name.

// ReleaseRecipesFile is the release asset, listed in its signed SHA256SUMS.
const ReleaseRecipesFile = "executors.toml"

// maxRecipesFile bounds an executors file.
const maxRecipesFile = 1 << 20

// ReleaseSource is where release recipes come from (update.Updater).
type ReleaseSource interface {
	LatestTag(ctx context.Context) (string, error)
	DownloadVerified(ctx context.Context, tag, file string, w io.Writer) error
}

// ReleaseStateSchema is the current release-recipes state schema.
const ReleaseStateSchema = 1

// ReleaseState is executors/release.json in the data dir, next to the kept
// executors/release.toml.
type ReleaseState struct {
	Schema    int       `json:"schema" doc:"format version"`
	Tag       string    `json:"tag,omitempty" doc:"release whose executors.toml is kept in release.toml"`
	Highest   string    `json:"highest,omitempty" doc:"highest release seen: an older latest release is refused (no rollback)"`
	CheckedAt time.Time `json:"checked_at,omitzero" doc:"last check"`
	Error     string    `json:"error,omitempty" doc:"last check's problem"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "executor-recipes-release",
		Path:     "executors/release.json (with executors/release.toml, the kept executors.toml)",
		Encoding: "JSON",
		Schema:   ReleaseStateSchema,
		Doc: `Which release's executor recipes aoc keeps. Release binaries take executors.toml from the
latest GitHub release only, checked against its signed SHA256SUMS, and never from a release older
than the highest one seen. release.toml is that file as published (format executor-recipes).`,
		Example: ReleaseState{},
	})
}

// ReleaseRecipes are the recipes of one release.
type ReleaseRecipes struct {
	Tag     string
	Recipes []Recipe
}

func releasePaths(dataDir string) (toml, state string) {
	d := filepath.Join(dataDir, "executors")
	return filepath.Join(d, "release.toml"), filepath.Join(d, "release.json")
}

// KeptRelease returns the release recipes kept in dataDir, or nil.
func KeptRelease(dataDir string) (*ReleaseRecipes, error) {
	tp, sp := releasePaths(dataDir)
	st, err := loadReleaseState(sp)
	if err != nil || st.Tag == "" {
		return nil, err
	}
	b, err := os.ReadFile(tp)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rs, err := ParseRecipes(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tp, err)
	}
	return &ReleaseRecipes{Tag: st.Tag, Recipes: rs.Executors}, nil
}

func loadReleaseState(p string) (ReleaseState, error) {
	st := ReleaseState{Schema: ReleaseStateSchema}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s: %w", p, err)
	}
	return st, store.CheckSchema(p, st.Schema, ReleaseStateSchema)
}

// RefreshRelease checks the latest release for an executors.toml and keeps
// it in dataDir. It never takes one from a release older than the highest
// seen. Problems (offline, unsigned, unparsable) leave what was kept and
// come back as the note; the error is for local failures only.
func RefreshRelease(ctx context.Context, src ReleaseSource, dataDir string, now time.Time) (*ReleaseRecipes, string, error) {
	tp, sp := releasePaths(dataDir)
	if err := os.MkdirAll(filepath.Dir(sp), 0o755); err != nil {
		return nil, "", err
	}
	lock, err := store.LockFile(sp)
	if err != nil {
		return nil, "", err
	}
	defer lock.Unlock()
	st, err := loadReleaseState(sp)
	if err != nil {
		return nil, "", err
	}
	note := func() string {
		tag, err := src.LatestTag(ctx)
		if err != nil {
			return "could not check the latest release's executor recipes: " + err.Error()
		}
		lv, err := update.ParseSemver(tag)
		if err != nil {
			return err.Error()
		}
		if st.Highest != "" {
			if hv, err := update.ParseSemver(st.Highest); err == nil && lv.Less(hv) {
				return fmt.Sprintf("the latest release %s is older than %s, seen before: its executor recipes are not used", tag, st.Highest)
			}
		}
		if tag == st.Tag {
			if _, err := os.Stat(tp); err == nil {
				return ""
			}
		}
		var buf bytes.Buffer
		if err := src.DownloadVerified(ctx, tag, ReleaseRecipesFile, &limitWriter{w: &buf, n: maxRecipesFile}); err != nil {
			return fmt.Sprintf("release %s executor recipes: %v", tag, err)
		}
		if _, err := ParseRecipes(buf.Bytes()); err != nil {
			return fmt.Sprintf("release %s executor recipes: %v", tag, err)
		}
		if err := store.WriteFileAtomic(tp, buf.Bytes()); err != nil {
			return err.Error()
		}
		st.Tag, st.Highest = tag, tag
		return ""
	}()
	st.CheckedAt, st.Error = now.UTC(), note
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := store.WriteFileAtomic(sp, append(b, '\n')); err != nil {
		return nil, "", err
	}
	kept, err := KeptRelease(dataDir)
	return kept, note, err
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if len(p) > l.n {
		return 0, fmt.Errorf("larger than %d bytes", maxRecipesFile)
	}
	l.n -= len(p)
	return l.w.Write(p)
}

// Resolved is the recipe aoc uses for an executor, and where it came from.
type Resolved struct {
	Recipe Recipe
	Origin string // "built-in", "release vX.Y.Z", "local"
}

// LocalRecipesFile is the user's own recipes, in the config dir (same
// format, unsigned).
const LocalRecipesFile = "executors.toml"

// LoadLocal reads the user's local recipes from configDir; none is fine.
func LoadLocal(configDir string) ([]Recipe, error) {
	p := filepath.Join(configDir, LocalRecipesFile)
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rs, err := ParseRecipes(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return rs.Executors, nil
}

// Resolve picks one recipe per executor: the built-in one, replaced by the
// release's when the release is not older than this aoc and this aoc is new
// enough for it, plus local recipes under names of their own (a local
// recipe never replaces a built-in or release one: it is passed over with a
// note). Notes say what was passed over and why.
func Resolve(builtin map[string]Recipe, rel *ReleaseRecipes, local []Recipe, current string) (map[string]Resolved, []string) {
	out := map[string]Resolved{}
	for n, r := range builtin {
		out[n] = Resolved{Recipe: r, Origin: "built-in"}
	}
	var notes []string
	if rel != nil {
		tv, terr := update.ParseSemver(rel.Tag)
		cv, cerr := update.ParseSemver(current)
		if terr == nil && (cerr != nil || !tv.Less(cv)) {
			for _, r := range rel.Recipes {
				if err := r.CheckVersion(current); err != nil {
					notes = append(notes, fmt.Sprintf("release %s: %v", rel.Tag, err))
					continue
				}
				out[r.Name] = Resolved{Recipe: r, Origin: "release " + rel.Tag}
			}
		}
	}
	for _, r := range local {
		if have, ok := out[r.Name]; ok {
			notes = append(notes, fmt.Sprintf("local recipe %q is not used: %s has an executor of that name; give yours another name", r.Name, have.Origin))
			continue
		}
		if err := r.CheckVersion(current); err != nil {
			notes = append(notes, fmt.Sprintf("local recipe: %v", err))
			continue
		}
		out[r.Name] = Resolved{Recipe: r, Origin: "local"}
	}
	sort.Strings(notes)
	return out, notes
}
