package contract

import (
	"testing"
)

// {tags} and {mode} carry the run mode into commands, and each mode is its
// own build: the key holds the expanded command and the mode.
func TestModePlaceholdersAndBuildKeys(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "aoc.toml", `schema = 1
executor = "go"
build = 'go build -tags "{tags}" -o bin/{bin} ./{dir}'
run = "bin/{bin} {part} {input} {mode}"
test = 'go test -tags "{tags}" ./{dir}'
`)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct{ build, run string }{
		"":        {`go build -tags "" -o bin/d01 ./d01`, "bin/d01 1 /in speed"},
		ModeSpeed: {`go build -tags "" -o bin/d01 ./d01`, "bin/d01 1 /in speed"},
		ModeDebug: {`go build -tags "DEBUG" -o bin/d01 ./d01`, "bin/d01 1 /in debug"},
		ModeDraw:  {`go build -tags "DEBUG,DRAW" -o bin/d01 ./d01`, "bin/d01 1 /in draw"},
	}
	keys := map[string]string{}
	for mode, w := range want {
		p, err := c.Resolve(1, 1, "", "/in", mode)
		if err != nil || p.Build != w.build || p.Run != w.run {
			t.Errorf("mode %q: %+v %v", mode, p, err)
		}
		keys[RunMode(mode)] = p.BuildKey
	}
	if keys[ModeSpeed] == keys[ModeDebug] || keys[ModeDebug] == keys[ModeDraw] || keys[ModeSpeed] == keys[ModeDraw] {
		t.Errorf("build keys must differ per mode: %q", keys)
	}
	if p, _ := c.Resolve(1, 1, "", "/in", ""); p.BuildKey != keys[ModeSpeed] {
		t.Errorf("no mode is speed: %q", p.BuildKey)
	}
	if p, _ := c.TestPlan(1, "", ModeDebug); p.Run != `go test -tags "DEBUG" ./d01` {
		t.Errorf("test: %q", p.Run)
	}
}

// A build command without a placeholder keeps working; the mode still
// reaches it as AOC_MODE, so its builds are still keyed per mode.
func TestModeWithoutPlaceholder(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "aoc.toml", "schema = 1\nexecutor = \"go\"\nbuild = \"go build -o bin/x ./d{dd}\"\nrun = \"bin/x {input}\"\n")
	c, _ := Load(dir)
	s, _ := c.Resolve(1, 1, "", "/in", ModeSpeed)
	d, _ := c.Resolve(1, 1, "", "/in", ModeDebug)
	if s.Build != d.Build || s.Build != "go build -o bin/x ./d01" {
		t.Errorf("builds: %q %q", s.Build, d.Build)
	}
	if s.BuildKey == d.BuildKey {
		t.Error("the same command in two modes is two builds (AOC_MODE differs)")
	}
	write(t, dir, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"go run ./d{dd} {input}\"\n")
	c, _ = Load(dir)
	if p, _ := c.Resolve(1, 1, "", "/in", ModeDraw); p.BuildKey != "" {
		t.Errorf("nothing to build has no key: %q", p.BuildKey)
	}
}

func TestModeFor(t *testing.T) {
	cases := []struct {
		choice string
		sample bool
		want   string
	}{
		{"", true, ModeDebug}, {"", false, ModeSpeed},
		{ModeAuto, true, ModeDebug}, {ModeAuto, false, ModeSpeed},
		{ModeSpeed, true, ModeSpeed}, {ModeDebug, false, ModeDebug}, {ModeDraw, true, ModeDraw}, {ModeDraw, false, ModeDraw},
	}
	for _, tc := range cases {
		if got := ModeFor(tc.choice, tc.sample); got != tc.want {
			t.Errorf("ModeFor(%q, %v) = %q, want %q", tc.choice, tc.sample, got, tc.want)
		}
	}
	if CheckMode("fast") == nil || CheckMode("") != nil || CheckMode(ModeAuto) != nil {
		t.Error("CheckMode")
	}
	if Tags(ModeSpeed) != "" || Tags(ModeDebug) != "DEBUG" || Tags(ModeDraw) != "DEBUG,DRAW" {
		t.Error("Tags")
	}
}
