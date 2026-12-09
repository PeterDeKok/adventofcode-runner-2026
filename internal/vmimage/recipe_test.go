package vmimage

import (
	"strings"
	"testing"
)

func TestBuiltinRecipes(t *testing.T) {
	rs := Builtin()
	for _, n := range []string{"go", "node"} {
		r, ok := rs[n]
		if !ok {
			t.Fatalf("no built-in %s recipe", n)
		}
		if len(r.Hash()) != 64 || r.Hash() != rs[n].Hash() {
			t.Fatalf("%s hash %q", n, r.Hash())
		}
		if err := r.CheckVersion("v0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	if rs["go"].Hash() == rs["node"].Hash() {
		t.Fatal("go and node share a hash")
	}
	if env := strings.Join(rs["go"].Environ(), " "); !strings.Contains(env, "PATH=/usr/local/go/bin:/usr/local/sbin:") || !strings.Contains(env, "CGO_ENABLED=0") {
		t.Fatalf("go env %s", env)
	}
}

const sampleRecipe = `
schema = 1
[[executor]]
name = "x"
min_aoc = "v1.2.0"
  [[executor.download]]
  kind = "oci"
  url = "oci://registry.example/library/base"
  sha256 = "0000000000000000000000000000000000000000000000000000000000000000"
  [[executor.download]]
  kind = "tar.gz"
  url = "https://example.invalid/t.tar.gz"
  sha256 = "1111111111111111111111111111111111111111111111111111111111111111"
  to = "/opt/t"
  strip = 1
  [executor.env]
  A = "1"
`

func TestRecipeHashFollowsEveryField(t *testing.T) {
	rs, err := ParseRecipes([]byte(sampleRecipe))
	if err != nil {
		t.Fatal(err)
	}
	base := rs.Executors[0].Hash()
	for name, edit := range map[string]func(*Recipe){
		"env":    func(r *Recipe) { r.Env["A"] = "2" },
		"strip":  func(r *Recipe) { r.Download[1].Strip = 0 },
		"sha":    func(r *Recipe) { r.Download[1].SHA256 = strings.Repeat("2", 64) },
		"path":   func(r *Recipe) { r.Path = []string{"/opt/t/bin"} },
		"allow":  func(r *Recipe) { r.Allow = []string{"a:443"} },
		"minaoc": func(r *Recipe) { r.MinAoc = "v1.3.0" },
	} {
		again, _ := ParseRecipes([]byte(sampleRecipe))
		r := again.Executors[0]
		edit(&r)
		if r.Hash() == base {
			t.Errorf("%s: hash unchanged", name)
		}
	}
	again, _ := ParseRecipes([]byte(sampleRecipe))
	if again.Executors[0].Hash() != base {
		t.Fatal("hash is not stable")
	}
}

func TestRecipeVersionGate(t *testing.T) {
	rs, _ := ParseRecipes([]byte(sampleRecipe))
	r := rs.Executors[0]
	if err := r.CheckVersion("v1.1.9"); err == nil || !strings.Contains(err.Error(), "needs aoc >= v1.2.0") || !strings.Contains(err.Error(), "aoc update") {
		t.Fatalf("old aoc: %v", err)
	}
	for _, v := range []string{"v1.2.0", "v2.0.0", "dev", "735117e-dirty"} {
		if err := r.CheckVersion(v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
}

func TestRecipeValidation(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"no schema":    {"schema = 1", "", "missing schema"},
		"newer schema": {"schema = 1", "schema = 9", "newer"},
		"bad name":     {`name = "x"`, `name = "X Y"`, "bad name"},
		"bad version":  {`"v1.2.0"`, `"1.2"`, "min_aoc"},
		"short sha":    {`"1111111111111111111111111111111111111111111111111111111111111111"`, `"abc"`, "sha256"},
		"http":         {"https://example.invalid", "http://example.invalid", "https://"},
		"relative to":  {`"/opt/t"`, `"opt/t"`, "absolute"},
		"aoc dir":      {`"/opt/t"`, `"/aoc"`, "belongs to aoc"},
		"bad kind":     {`kind = "tar.gz"`, `kind = "zip"`, "unknown kind"},
		"tagged oci":   {"library/base", "library/base:1", "oci://"},
		"oci not first": {`kind = "oci"
  url = "oci://registry.example/library/base"`, `kind = "tar.gz"
  url = "https://example.invalid/b.tar.gz"
  to = "/"`, "first download"},
	} {
		src := strings.Replace(sampleRecipe, c.from, c.to, 1)
		if _, err := ParseRecipes([]byte(src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", name, err, c.want)
		}
	}
	dup := sampleRecipe + strings.SplitN(sampleRecipe, "schema = 1", 2)[1]
	if _, err := ParseRecipes([]byte(dup)); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("duplicate: %v", err)
	}
}

// profilers says what `aoc profile` may use for an executor. It is a
// runner capability, not part of the image: the image's hash ignores it,
// so declaring one never forces an image rebuild.
func TestRecipeProfilers(t *testing.T) {
	rs := Builtin()
	if !rs["go"].HasProfiler(ProfilerPprof) {
		t.Fatalf("go profilers %v", rs["go"].Profilers)
	}
	if rs["node"].HasProfiler(ProfilerPprof) || len(rs["node"].Profilers) != 0 {
		t.Fatalf("node profilers %v", rs["node"].Profilers)
	}
	parsed, err := ParseRecipes([]byte(withProfilers(`["pprof", "future-one"]`)))
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := ParseRecipes([]byte(sampleRecipe))
	r := parsed.Executors[0]
	if !r.HasProfiler("pprof") || !r.HasProfiler("future-one") || r.HasProfiler("perf") {
		t.Fatalf("profilers %v", r.Profilers)
	}
	if r.Hash() != plain.Executors[0].Hash() {
		t.Fatal("profilers changed the image hash")
	}
	if _, err := ParseRecipes([]byte(withProfilers(`["Bad Name"]`))); err == nil {
		t.Fatal("a malformed profiler name was accepted")
	}
}

// withProfilers is sampleRecipe with a profilers line in the executor's own table.
func withProfilers(list string) string {
	return strings.Replace(sampleRecipe, "  [[executor.download]]", "profilers = "+list+"\n  [[executor.download]]", 1)
}
