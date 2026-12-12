package formats

import (
	"strings"
	"testing"
)

type sample struct {
	Schema int    `toml:"schema" doc:"format version"`
	Name   string `toml:"name,omitempty" doc:"a name"`
	Inner  struct {
		X int `toml:"x" doc:"nested"`
	} `toml:"inner"`
}

func TestFieldsAndMarkdown(t *testing.T) {
	fs := Fields(sample{})
	if len(fs) != 4 || fs[3].Key != "inner.x" || fs[1].Doc != "a name" {
		t.Fatalf("fields %+v", fs)
	}
	Register(Format{Name: "zz-test", Path: "x.toml", Encoding: "TOML", Schema: 1, Doc: "test", Example: sample{}})
	t.Cleanup(func() { // the registry is global: leave it as found, for -count
		mu.Lock()
		defer mu.Unlock()
		delete(registry, "zz-test")
	})
	md := Markdown()
	if !strings.Contains(md, "## zz-test") || !strings.Contains(md, "`inner.x`") {
		t.Fatal(md)
	}
}
