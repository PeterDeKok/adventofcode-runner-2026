// Package vmimage builds VM executor images from recipes: pinned upstream
// downloads (a base userland from an OCI registry, toolchain tarballs),
// streamed and merged in memory, plus the guest agent and aoc's settings,
// written as a read-only ext2 image. No Docker, no root, nothing extracted
// to disk; aoc fetches the parts from upstream itself, so nothing third-party
// is redistributed with aoc.
package vmimage

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/tomlx"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
)

// ProfilerPprof is the Go profiler: runtime/pprof through the timing
// harness, read with go tool pprof (aoc profile).
const ProfilerPprof = "pprof"

// RecipesSchema is the current executor recipes schema.
const RecipesSchema = 1

// DefaultPath is the base userland's PATH; a recipe's path entries go first.
const DefaultPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Download kinds.
const (
	KindOCI   = "oci"    // an image's root filesystem: its layers, in order, from an OCI registry
	KindTarGz = "tar.gz" // a gzip tarball unpacked at To
	KindDeb   = "deb"    // a Debian package: its data.tar.* unpacked at the root
)

// Recipes is an executors file: the built-in one, later the signed
// executors.toml of a release or the user's local recipes.
type Recipes struct {
	Schema    int      `toml:"schema" json:"schema" doc:"format version"`
	Executors []Recipe `toml:"executor" json:"executor" doc:"the recipes ([[executor]] tables, fields below)"`
}

// Recipe is one executor: how to build its image, and what its VMs may do.
type Recipe struct {
	Name     string            `toml:"name" json:"name" doc:"executor name (lowercase letters, digits, -)"`
	MinAoc   string            `toml:"min_aoc" json:"min_aoc" doc:"oldest aoc release that can build it (vMAJOR.MINOR.PATCH)"`
	Download []Download        `toml:"download" json:"download" doc:"what the image is made of, applied in order; the first is the oci base"`
	Env      map[string]string `toml:"env" json:"env,omitempty" doc:"image environment (every phase)"`
	Path     []string          `toml:"path" json:"path,omitempty" doc:"directories put before the default PATH"`
	Allow    []string          `toml:"allow" json:"allow,omitempty" doc:"host:port the build VM may reach through the host's proxy"`
	BuildEnv map[string]string `toml:"build_env" json:"build_env,omitempty" doc:"build phase environment"`
	RunEnv   map[string]string `toml:"run_env" json:"run_env,omitempty" doc:"run phase environment"`
	// Profilers are what `aoc profile` may use for this executor (native
	// runs use the same table). A runner capability, not part of the image:
	// Hash leaves it out. Unknown names are kept (a newer release may list
	// one this aoc does not know) and simply not used.
	Profilers []string `toml:"profilers" json:"profilers,omitempty" doc:"profilers aoc profile may use for this executor: pprof (Go, through the timing harness); absent: none, aoc profile refuses"`
}

// Download is one pinned part of an image.
type Download struct {
	Kind   string `toml:"kind" json:"kind"`
	URL    string `toml:"url" json:"url"`
	SHA256 string `toml:"sha256" json:"sha256"`
	To     string `toml:"to" json:"to,omitempty"`
	Strip  int    `toml:"strip" json:"strip,omitempty"`
}

//go:embed executors.toml
var builtinTOML []byte

func init() {
	formats.Register(formats.Format{
		Name:     "executor-recipes",
		Path:     "built into aoc (internal/vmimage/executors.toml); executors.toml of a release; executors.toml in the config dir (your local recipes)",
		Encoding: "TOML",
		Schema:   RecipesSchema,
		Doc: `Executor recipes: how aoc builds each VM executor image itself, from pinned upstream
downloads (no Docker). Each [[executor]] has [[executor.download]] entries, applied in order:
kind "oci" (first, exactly once: url oci://REGISTRY/REPOSITORY, sha256 the image index digest;
its linux/amd64 layers form the base userland) and kind "tar.gz" (url https://…, sha256 of the
file, unpacked at "to" after dropping "strip" leading path components) and kind "deb" (a
Debian package, url https://… on snapshot.debian.org, sha256 of the .deb; its data.tar.* is
unpacked at the root, without maintainer scripts; xz data goes through the host's xz). Every download is
checked against its sha256. aoc adds the guest agent, its settings and the host's CA bundle.
A recipe's hash (sha256 of its canonical JSON with the file's schema) names its image.
Local recipes (the config dir's executors.toml) are unsigned, shown as local, and only add
executors: a local recipe with a built-in or release executor's name is not used.`,
		Example: Recipes{},
	})
}

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	hexRE  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ParseRecipes decodes and validates an executors file.
func ParseRecipes(b []byte) (Recipes, error) {
	var rs Recipes
	if err := tomlx.Unmarshal(b, &rs); err != nil {
		return rs, err
	}
	switch {
	case rs.Schema < 1:
		return rs, fmt.Errorf("executor recipes: missing schema field")
	case rs.Schema > RecipesSchema:
		return rs, fmt.Errorf("executor recipes: schema %d is newer than this aoc understands (%d): run aoc update", rs.Schema, RecipesSchema)
	}
	seen := map[string]bool{}
	for i := range rs.Executors {
		r := &rs.Executors[i]
		if err := r.validate(); err != nil {
			return rs, fmt.Errorf("executor %q: %w", r.Name, err)
		}
		if seen[r.Name] {
			return rs, fmt.Errorf("executor %q: defined twice", r.Name)
		}
		seen[r.Name] = true
	}
	return rs, nil
}

func (r *Recipe) validate() error {
	if !nameRE.MatchString(r.Name) {
		return fmt.Errorf("bad name (want lowercase letters, digits, -)")
	}
	if _, err := update.ParseSemver(r.MinAoc); err != nil {
		return fmt.Errorf("min_aoc: %w", err)
	}
	if len(r.Download) == 0 || r.Download[0].Kind != KindOCI {
		return fmt.Errorf("the first download must be the oci base")
	}
	for i, d := range r.Download {
		if !hexRE.MatchString(d.SHA256) {
			return fmt.Errorf("download %d: sha256 must be 64 lowercase hex digits", i+1)
		}
		switch d.Kind {
		case KindOCI:
			if i != 0 {
				return fmt.Errorf("download %d: only the first download may be oci", i+1)
			}
			if _, _, err := d.OCIRef(); err != nil {
				return fmt.Errorf("download %d: %w", i+1, err)
			}
			if d.To != "" || d.Strip != 0 {
				return fmt.Errorf("download %d: an oci base has no to or strip", i+1)
			}
		case KindTarGz:
			if !strings.HasPrefix(d.URL, "https://") {
				return fmt.Errorf("download %d: url must be https://", i+1)
			}
			if !path.IsAbs(d.To) || path.Clean(d.To) != d.To {
				return fmt.Errorf("download %d: to must be a clean absolute path", i+1)
			}
			if d.To == "/aoc" || strings.HasPrefix(d.To, "/aoc/") {
				return fmt.Errorf("download %d: /aoc belongs to aoc", i+1)
			}
			if d.Strip < 0 {
				return fmt.Errorf("download %d: negative strip", i+1)
			}
		case KindDeb:
			if !strings.HasPrefix(d.URL, "https://") {
				return fmt.Errorf("download %d: url must be https://", i+1)
			}
			if d.To != "" || d.Strip != 0 {
				return fmt.Errorf("download %d: a deb unpacks at the root (no to or strip)", i+1)
			}
		default:
			return fmt.Errorf("download %d: unknown kind %q (want %s, %s or %s)", i+1, d.Kind, KindOCI, KindTarGz, KindDeb)
		}
	}
	for _, p := range r.Path {
		if !path.IsAbs(p) || strings.Contains(p, ":") {
			return fmt.Errorf("path %q: want absolute directories without ':'", p)
		}
	}
	for _, p := range r.Profilers {
		if !nameRE.MatchString(p) {
			return fmt.Errorf("profilers: bad name %q (want lowercase letters, digits, -)", p)
		}
	}
	for k := range r.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") || k == "PATH" {
			return fmt.Errorf("env %q: bad name (PATH comes from path)", k)
		}
	}
	return nil
}

// OCIRef splits an oci download's url into registry host and repository.
func (d Download) OCIRef() (host, repo string, err error) {
	rest, ok := strings.CutPrefix(d.URL, "oci://")
	host, repo, _ = strings.Cut(rest, "/")
	if !ok || host == "" || repo == "" || strings.ContainsAny(repo, ":@") || path.Clean(repo) != repo {
		return "", "", fmt.Errorf("url %q: want oci://REGISTRY/REPOSITORY (the digest goes in sha256)", d.URL)
	}
	return host, repo, nil
}

// HasProfiler reports whether the recipe declares the profiler name.
func (r Recipe) HasProfiler(name string) bool { return slices.Contains(r.Profilers, name) }

// Hash identifies the recipe: sha256 of its canonical JSON (keys sorted, the
// file schema included), so any change to what it says gives a new hash.
func (r Recipe) Hash() string {
	r.Profilers = nil // what aoc may do with the executor, not what its image is
	b, err := json.Marshal(struct {
		Schema int    `json:"schema"`
		Recipe Recipe `json:"recipe"`
	}{RecipesSchema, r})
	if err != nil {
		panic(err) // plain strings, ints and maps: cannot fail
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Environ is the image environment as KEY=VALUE, PATH first, the rest sorted.
func (r Recipe) Environ() []string {
	p := DefaultPath
	if len(r.Path) > 0 {
		p = strings.Join(r.Path, ":") + ":" + p
	}
	out := []string{"PATH=" + p}
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+r.Env[k])
	}
	return out
}

// CheckVersion reports whether aoc version v can build the recipe. Source
// builds (no release version) are taken to be new enough.
func (r Recipe) CheckVersion(v string) error {
	have, err := update.ParseSemver(v)
	if err != nil {
		return nil
	}
	need, err := update.ParseSemver(r.MinAoc)
	if err != nil {
		return err
	}
	if have.Less(need) {
		return fmt.Errorf("executor %s needs aoc >= %s (this is %s): run aoc update", r.Name, need, have)
	}
	return nil
}

// Builtin returns the recipes built into this aoc, by name.
func Builtin() map[string]Recipe {
	rs, err := ParseRecipes(builtinTOML)
	if err != nil {
		panic("built-in executor recipes: " + err.Error()) // a test keeps this from shipping
	}
	out := map[string]Recipe{}
	for _, r := range rs.Executors {
		out[r.Name] = r
	}
	return out
}
