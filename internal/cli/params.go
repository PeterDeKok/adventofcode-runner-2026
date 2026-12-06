package cli

import (
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
)

// paramArg is one NAME=VALUE from the command line, for part Part (0: the
// parts the command is about), with an optional p1: or p2: in front.
type paramArg struct {
	Part        int
	Name, Value string
}

// parseParamArg reads "steps=6", "p2:steps=10" or "steps=" (an empty value:
// remove it, where the command allows that).
func parseParamArg(s string) (paramArg, error) {
	var a paramArg
	switch {
	case strings.HasPrefix(s, "p1:"):
		a.Part, s = 1, s[3:]
	case strings.HasPrefix(s, "p2:"):
		a.Part, s = 2, s[3:]
	}
	name, value, ok := strings.Cut(s, "=")
	if !ok {
		return a, usageErr("%q: want NAME=VALUE (p1: or p2: in front for one part)", s)
	}
	if err := inputs.CheckParamName(name); err != nil {
		return a, usageErr("%s", err)
	}
	if err := inputs.CheckParamValue(name, value); err != nil {
		return a, usageErr("%s", err)
	}
	a.Name, a.Value = name, value
	return a, nil
}

// addParams is samples add's -param list as the added part's params.
func addParams(args []string, part int) (map[string]string, error) {
	out := map[string]string{}
	for _, s := range args {
		a, err := parseParamArg(s)
		if err != nil {
			return nil, err
		}
		if a.Part != 0 && a.Part != part {
			return nil, usageErr("-param %s is for part %d, but this adds part %d (aoc samples params gives another part its own)", s, a.Part, part)
		}
		if a.Value == "" {
			return nil, usageErr("-param %s has no value", s)
		}
		out[a.Name] = a.Value
	}
	if err := inputs.ValidateParams(out); err != nil {
		return nil, usageErr("%s", err)
	}
	return out, nil
}

func paramsLine(p map[string]string) string {
	if len(p) == 0 {
		return "no params"
	}
	return inputs.ParamsText(p)
}

// samplesParamsCommand is aoc samples params: list, set, remove or clear a
// sample part's params.
func samplesParamsCommand() *Command {
	return &Command{
		Name: "params", Summary: "list or set a sample's params (the example's own constants, passed to its runs as AOC_PARAM_<NAME>)",
		Usage: "[-year Y] [-day D] [-part P] [-clear] DAY ID [NAME=VALUE | NAME= | p2:NAME=VALUE]...",
		Flags: func(fs *flag.FlagSet, c *Ctx) func([]string) error {
			day := fs.Int("day", 0, "puzzle day")
			part := fs.Int("part", 0, "only this part (default: every part with an answer)")
			clear := fs.Bool("clear", false, "remove all of the part's params")
			return func(args []string) error {
				if *part != 0 && *part != 1 && *part != 2 {
					return usageErr("-part must be 1 or 2")
				}
				year, d, rest, err := c.dayArg(*day, args)
				if err != nil {
					return err
				}
				if len(rest) == 0 {
					return usageErr("which sample? pass its ID")
				}
				var sets []paramArg
				for _, s := range rest[1:] {
					a, err := parseParamArg(s)
					if err != nil {
						return err
					}
					if *part != 0 && a.Part != 0 && a.Part != *part {
						return usageErr("%s is for part %d, but -part is %d", s, a.Part, *part)
					}
					sets = append(sets, a)
				}
				if *clear && len(sets) > 0 {
					return usageErr("-clear takes no NAME=VALUE")
				}
				a, _ := c.App()
				e, err := a.Inputs.Find(year, d, rest[0])
				if err != nil {
					return err
				}
				if e.Answers.Kind != inputs.KindSample {
					return fmt.Errorf("%s is not a sample: real inputs run with the solution's own values", e.Short())
				}
				// The parts this is about: -part, else every part with an answer.
				var parts []int
				for p := 1; p <= 2; p++ {
					if (*part == 0 && e.Answers.Part(p) != nil) || *part == p {
						parts = append(parts, p)
					}
				}
				if len(parts) == 0 {
					return fmt.Errorf("sample %s has no answer in play (aoc samples restore brings one back)", e.Short())
				}
				if !*clear && len(sets) == 0 {
					for _, p := range parts {
						var cur map[string]string
						if x := e.Answers.Part(p); x != nil {
							cur = x.Params
						}
						c.Printf("sample %s part %d: %s\n", e.Short(), p, paramsLine(cur))
					}
					return nil
				}
				// Every part's new params first, so one bad assignment changes nothing.
				next := map[int]map[string]string{}
				for p := 1; p <= 2; p++ {
					x := e.Answers.Part(p)
					var mine []paramArg
					for _, s := range sets {
						if s.Part == p || (s.Part == 0 && slices.Contains(parts, p)) {
							mine = append(mine, s)
						}
					}
					if !*clear && len(mine) == 0 || *clear && !slices.Contains(parts, p) {
						continue
					}
					if x == nil {
						return fmt.Errorf("sample %s has no part %d answer to give params to", e.Short(), p)
					}
					m := maps.Clone(x.Params)
					if m == nil || *clear {
						m = map[string]string{}
					}
					for _, s := range mine {
						if s.Value != "" {
							m[s.Name] = s.Value
						} else if _, ok := m[s.Name]; ok {
							delete(m, s.Name)
						} else {
							return fmt.Errorf("sample %s part %d has no param %s", e.Short(), p, s.Name)
						}
					}
					if err := inputs.ValidateParams(m); err != nil {
						return fmt.Errorf("part %d: %w", p, err)
					}
					next[p] = m
				}
				for p := 1; p <= 2; p++ {
					m, ok := next[p]
					if !ok {
						continue
					}
					if err := a.Inputs.SetParams(e, p, m); err != nil {
						return err
					}
					c.Printf("sample %s part %d: %s\n", e.Short(), p, paramsLine(m))
				}
				c.Printf("earlier runs with other params show as stale; the next run uses these\n")
				return nil
			}
		},
	}
}
